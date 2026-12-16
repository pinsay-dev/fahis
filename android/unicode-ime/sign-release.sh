#!/bin/sh
# Builds the Fahis Unicode IME, signs it with the release key and puts it where every Fahis binary embeds it:
#   internal/imeapk/apk/fahis-ime.apk, SOURCE.sha256 (the source it was built from), CERT.sha256 (the certificate)
# Run it only when android/unicode-ime changed, then commit the three files. It never creates a key.
#
#   <command that prints the password> | FAHIS_IME_KEYSTORE=<PKCS12 file, outside every git work tree> \
#   sh android/unicode-ime/sign-release.sh [--rotate]
#
# The keystore must have mode 0600. The password comes on standard input and only apksigner reads it: it is never an
# argument, never in a file and never printed. --rotate accepts a certificate other than the one in CERT.sha256 (a lost
# or leaked key).
set -eu
die() { echo "sign-release.sh: $*" >&2; exit 1; }

rotate=0
case "$#:${1:-}" in
	0:) ;;
	1:--rotate) rotate=1 ;;
	*) die "usage: sign-release.sh [--rotate]" ;;
esac

ks=${FAHIS_IME_KEYSTORE:-}
[ -n "$ks" ] || die "set FAHIS_IME_KEYSTORE"
[ ! -t 0 ] || die "pipe the keystore password to standard input"
# Keep the password for apksigner alone: every other command gets an empty standard input and no descriptor 3.
exec 3<&0 </dev/null
[ -f "$ks" ] && [ ! -L "$ks" ] || die "not a regular file: $ks"
[ -n "$(find "$ks" -prune -perm 600 3<&-)" ] || die "mode must be 0600: $ks"
# An absolute path: the script changes folder below.
dir=$(cd "$(dirname "$ks")" && pwd -P)
ks=$dir/$(basename "$ks")
[ "$(git -C "$dir" rev-parse --is-inside-work-tree 2>/dev/null 3<&- || true)" != "true" ] || die "inside a git work tree: $ks"

cd "$(dirname "$0")/../.."
sdk=${ANDROID_HOME:-${ANDROID_SDK_ROOT:-}}
if [ -z "$sdk" ]; then
	if [ -d "$HOME/Library/Android/sdk" ]; then sdk=$HOME/Library/Android/sdk; else sdk=$HOME/Android/Sdk; fi
fi
signer=$sdk/build-tools/36.0.0/apksigner

source_hash=$(go run ./android/unicode-ime/sourcehash 3<&-)
sh android/unicode-ime/build.sh 3<&-
[ "$(go run ./android/unicode-ime/sourcehash 3<&-)" = "$source_hash" ] || die "the source changed during the build; run it again"

work=android/unicode-ime/build/fahis-ime.work
signed=$work/release.apk
"$signer" sign --ks "$ks" --ks-pass stdin --v4-signing-enabled false --out "$signed" "$work/aligned.apk" <&3
exec 3<&-
certs=$("$signer" verify --print-certs "$signed") || die "the signed APK does not verify"
printf '%s\n' "$certs" | grep -Eq 'certificate DN: CN=Fahis Unicode IME(,|$)' || die "not the release key: its name must be CN=Fahis Unicode IME"
cert=$(printf '%s\n' "$certs" | sed -n 's/.*certificate SHA-256 digest: *\([0-9a-f]\{64\}\).*/\1/p' | sort -u)
[ "${#cert}" -eq 64 ] || die "expected one signing certificate"

out=internal/imeapk/apk
if [ -f "$out/CERT.sha256" ] && [ "$(cat "$out/CERT.sha256")" != "$cert" ] && [ "$rotate" -eq 0 ]; then
	die "another certificate than $out/CERT.sha256 (use --rotate only to replace a lost or leaked key)"
fi
mv "$signed" "$out/fahis-ime.apk"
printf '%s\n' "$source_hash" >"$out/SOURCE.sha256"
printf '%s\n' "$cert" >"$out/CERT.sha256"
echo "sign-release.sh: $out/fahis-ime.apk (certificate $cert)"
