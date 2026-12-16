#!/bin/sh
# Builds the Fahis Unicode IME, signs it with the release key and puts it where every Fahis binary embeds it:
#   internal/imeapk/apk/fahis-ime.apk, SOURCE.sha256 (the source it was built from), CERT.sha256 (the certificate)
# Run it only when android/unicode-ime changed, then commit the three files. It never creates a key.
#
#   FAHIS_IME_KEYSTORE=<PKCS12 file, outside every git work tree> \
#   FAHIS_IME_KS_PASS_FILE=<file with the password on its first line> \
#   sh android/unicode-ime/sign-release.sh [--rotate]
#
# Both files must have mode 0600. The password is only ever read from the file: it is never an argument and never
# printed. --rotate accepts a certificate other than the one in CERT.sha256 (a lost or leaked key).
set -eu
die() { echo "sign-release.sh: $*" >&2; exit 1; }

rotate=0
case "$#:${1:-}" in
	0:) ;;
	1:--rotate) rotate=1 ;;
	*) die "usage: sign-release.sh [--rotate]" ;;
esac

ks=${FAHIS_IME_KEYSTORE:-}
pass=${FAHIS_IME_KS_PASS_FILE:-}
[ -n "$ks" ] && [ -n "$pass" ] || die "set FAHIS_IME_KEYSTORE and FAHIS_IME_KS_PASS_FILE"
for f in "$ks" "$pass"; do
	[ -f "$f" ] && [ ! -L "$f" ] || die "not a regular file: $f"
	[ -n "$(find "$f" -prune -perm 600)" ] || die "mode must be 0600: $f"
	dir=$(cd "$(dirname "$f")" && pwd -P)
	[ "$(git -C "$dir" rev-parse --is-inside-work-tree 2>/dev/null || true)" != "true" ] || die "inside a git work tree: $f"
done
# Absolute paths: the script changes folder below.
ks=$(cd "$(dirname "$ks")" && pwd -P)/$(basename "$ks")
pass=$(cd "$(dirname "$pass")" && pwd -P)/$(basename "$pass")

cd "$(dirname "$0")/../.."
sdk=${ANDROID_HOME:-${ANDROID_SDK_ROOT:-}}
if [ -z "$sdk" ]; then
	if [ -d "$HOME/Library/Android/sdk" ]; then sdk=$HOME/Library/Android/sdk; else sdk=$HOME/Android/Sdk; fi
fi
signer=$sdk/build-tools/36.0.0/apksigner

source_hash=$(go run ./android/unicode-ime/sourcehash)
sh android/unicode-ime/build.sh
[ "$(go run ./android/unicode-ime/sourcehash)" = "$source_hash" ] || die "the source changed during the build; run it again"

work=android/unicode-ime/build/fahis-ime.work
signed=$work/release.apk
"$signer" sign --ks "$ks" --ks-pass "file:$pass" --v4-signing-enabled false --out "$signed" "$work/aligned.apk"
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
