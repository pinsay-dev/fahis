#!/bin/sh
# Runs scripts/release-readiness.sh in a temporary clone with a seeded empty hash and
# checks that the gate FAILs and the exit status is 1, then the fail-closed cases. Run from anywhere; needs git
# and the Go toolchain.
set -eu
cd "$(dirname "$0")/../.."
ROOT=$(pwd)
TMP=$(mktemp -d "${TMPDIR:-/tmp}/fahis-readiness-test.XXXXXX")
trap 'rm -rf "$TMP"' EXIT
trap 'exit 130' INT TERM
fail() { echo "release_readiness_test: FAIL: $*" >&2; exit 1; }

git clone --quiet --no-hardlinks "$ROOT" "$TMP/clone"
cd "$TMP/clone"

# The clone holds the committed state; take the script and deny list from the working tree under test.
cp "$ROOT/scripts/release-readiness.sh" scripts/release-readiness.sh
mkdir -p release
cp "$ROOT/release/deny-vendors.txt" release/deny-vendors.txt

# Seed an empty hash.
awk '!done && /"sha256": "[0-9a-f]+"/ { sub(/"sha256": "[0-9a-f]+"/, "\"sha256\": \"\""); done = 1 } { print }' drivers.lock.json >drivers.lock.json.new
mv drivers.lock.json.new drivers.lock.json
grep -q '"sha256": ""' drivers.lock.json || fail "could not seed an empty hash"

set +e
sh scripts/release-readiness.sh --skip-tests >"$TMP/out.txt" 2>"$TMP/err.txt"
code=$?
set -e

grep -q '^FAIL locks-hashes$' "$TMP/out.txt" || { cat "$TMP/out.txt"; fail "no 'FAIL locks-hashes' line"; }
[ "$code" -eq 1 ] || fail "exit status $code, want 1"
grep -q '^PASS legal-files$' "$TMP/out.txt" || fail "legal-files should pass in the clone"

# Fail-closed cases. SRC is a two-commit repo built from the tracked files, so shallow and full clones of it can be
# compared.
SRC="$TMP/src"
mkdir "$SRC"
(cd "$ROOT" && git ls-files -z | tar -cf - --null -T -) | (cd "$SRC" && tar -xf -)
cp "$ROOT/scripts/release-readiness.sh" "$SRC/scripts/release-readiness.sh"
cp "$ROOT/release/deny-vendors.txt" "$SRC/release/deny-vendors.txt"

# The ime-apk gate needs an APK and apksigner. Here the APK is a text file with the certificate lines that a fake
# apksigner prints, so the test needs no Android SDK and no key.
export ANDROID_HOME="$TMP/sdk"
mkdir -p "$ANDROID_HOME/build-tools/36.0.0"
printf '#!/bin/sh\n[ "$1 $2" = "verify --print-certs" ] && cat "$3"\n' >"$ANDROID_HOME/build-tools/36.0.0/apksigner"
chmod +x "$ANDROID_HOME/build-tools/36.0.0/apksigner"
CERT=$(printf '%064d' 1)
# fake_apk <file> <certificate name> <certificate hash>
fake_apk() { printf 'Signer #1 certificate DN: CN=%s\nSigner #1 certificate SHA-256 digest: %s\n' "$2" "$3" >"$1"; }
IME=internal/imeapk/apk
fake_apk "$SRC/$IME/fahis-ime.apk" "Fahis Unicode IME, O=PinSay" "$CERT"
echo "$CERT" >"$SRC/$IME/CERT.sha256"
(cd "$SRC" && go run ./android/unicode-ime/sourcehash) >"$SRC/$IME/SOURCE.sha256"

git -C "$SRC" init --quiet
git -C "$SRC" config user.email test@example.invalid
git -C "$SRC" config user.name test
echo seeded >"$SRC/seed.txt"
git -C "$SRC" add -A
git -C "$SRC" commit --quiet -m "first"
git -C "$SRC" rm --quiet seed.txt
git -C "$SRC" commit --quiet -m "second"

# expect_fail <dir> <gate> <label>: the script exits 1 in <dir> and prints "FAIL <gate>".
expect_fail() {
	set +e
	(cd "$1" && sh scripts/release-readiness.sh --skip-tests) >"$TMP/out.txt" 2>"$TMP/err.txt"
	code=$?
	set -e
	grep -q "^FAIL $2\$" "$TMP/out.txt" || { cat "$TMP/out.txt"; fail "$3: no 'FAIL $2' line"; }
	[ "$code" -eq 1 ] || fail "$3: exit status $code, want 1"
}

# expect_pass <dir> <label>: the script exits 0 in <dir> and prints no "FAIL " line.
expect_pass() {
	set +e
	(cd "$1" && sh scripts/release-readiness.sh --skip-tests) >"$TMP/out.txt" 2>"$TMP/err.txt"
	code=$?
	set -e
	! grep -q '^FAIL ' "$TMP/out.txt" || { cat "$TMP/out.txt"; fail "$2: unexpected FAIL line"; }
	[ "$code" -eq 0 ] || { cat "$TMP/out.txt" "$TMP/err.txt"; fail "$2: exit status $code, want 0"; }
}

git clone --quiet --no-hardlinks "file://$SRC" "$TMP/full"
expect_pass "$TMP/full" "full clone"
grep -q '^PASS repo$' "$TMP/out.txt" || { cat "$TMP/out.txt"; fail "full clone: no 'PASS repo' line"; }

git clone --quiet --no-hardlinks "file://$SRC" "$TMP/lockgone"
rm "$TMP/lockgone/drivers.lock.json"
expect_fail "$TMP/lockgone" locks-hashes "lock file removed"

git clone --quiet --no-hardlinks "file://$SRC" "$TMP/lockabc"
awk '!done && /"sha256": "[0-9a-f]+"/ { sub(/"sha256": "[0-9a-f]+"/, "\"sha256\": \"abc\""); done = 1 } { print }' "$TMP/lockabc/drivers.lock.json" >"$TMP/lockabc/drivers.lock.json.new"
mv "$TMP/lockabc/drivers.lock.json.new" "$TMP/lockabc/drivers.lock.json"
grep -q '"sha256": "abc"' "$TMP/lockabc/drivers.lock.json" || fail "could not seed a short hash"
expect_fail "$TMP/lockabc" locks-hashes "short sha256"

mkdir "$TMP/nogit"
(cd "$SRC" && git ls-files -z | tar -cf - --null -T -) | (cd "$TMP/nogit" && tar -xf -)
[ ! -e "$TMP/nogit/.git" ] || fail "scratch tree should have no .git"
expect_fail "$TMP/nogit" repo "tree without .git"

git clone --quiet --no-hardlinks --depth 1 "file://$SRC" "$TMP/shallow"
expect_fail "$TMP/shallow" repo "shallow clone"

# The Android keyboard. variant <name>: a clone of SRC to change; commit_all <name> commits the change.
variant() { git clone --quiet --no-hardlinks "file://$SRC" "$TMP/$1"; }
commit_all() {
	git -C "$TMP/$1" add -A
	git -C "$TMP/$1" -c user.email=test@example.invalid -c user.name=test commit --quiet -m change
}

variant noapk
git -C "$TMP/noapk" rm --quiet "$IME/fahis-ime.apk"
commit_all noapk
expect_fail "$TMP/noapk" ime-apk "no keyboard APK"

variant debugapk
fake_apk "$TMP/debugapk/$IME/fahis-ime.apk" "Fahis Debug" "$CERT"
commit_all debugapk
expect_fail "$TMP/debugapk" ime-apk "debug-signed APK"

variant androiddebug
fake_apk "$TMP/androiddebug/$IME/fahis-ime.apk" "Android Debug, O=Android, C=US" "$CERT"
commit_all androiddebug
expect_fail "$TMP/androiddebug" ime-apk "APK signed with Android Studio's debug key"

variant othercert
fake_apk "$TMP/othercert/$IME/fahis-ime.apk" "Fahis Unicode IME, O=PinSay" "$(printf '%064d' 2)"
commit_all othercert
expect_fail "$TMP/othercert" ime-apk "APK with another certificate"

variant uncommitted
echo changed >>"$TMP/uncommitted/$IME/fahis-ime.apk"
expect_fail "$TMP/uncommitted" ime-apk "APK changed after the commit"

variant oldsource
echo "// changed" >>"$TMP/oldsource/android/unicode-ime/src/dev/pinsay/fahis/ime/Wire.java"
commit_all oldsource
expect_fail "$TMP/oldsource" ime-apk "keyboard source changed after signing"

variant otherpath
echo x >"$TMP/otherpath/docs/other.apk"
commit_all otherpath
expect_fail "$TMP/otherpath" no-binary-media "APK at another path"

# With --dist the keyboard must be inside every platform binary, in the npm packages and in the GitHub archives. Only
# the ime-apk line is checked: these files are made here and have no signed manifest.
DISTDIR="$TMP/dist"
mkdir -p "$DISTDIR/npm"
# pack <platform> <file that the binary contains>
pack() {
	bin=fahis
	case "$1" in win32-*) bin=fahis.exe ;; esac
	rm -rf "$TMP/pack"
	mkdir -p "$TMP/pack/package/bin"
	{ echo before; cat "$2"; echo after; } >"$TMP/pack/package/bin/$bin"
	tar -czf "$DISTDIR/npm/pinsay-fahis-$1-0.0.0.tgz" -C "$TMP/pack" package
}
# archive <os> <arch> <file that the binary contains>
archive() {
	rm -rf "$TMP/pack"
	mkdir -p "$TMP/pack"
	out="$DISTDIR/fahis_0.0.0_$1_$2"
	if [ "$1" = windows ]; then
		{ echo before; cat "$3"; echo after; } >"$TMP/pack/fahis.exe"
		python3 -I -c 'import sys, zipfile
with zipfile.ZipFile(sys.argv[1], "w") as z: z.write(sys.argv[2], "fahis.exe")' "$out.zip" "$TMP/pack/fahis.exe"
	else
		{ echo before; cat "$3"; echo after; } >"$TMP/pack/fahis"
		tar -czf "$out.tar.gz" -C "$TMP/pack" fahis
	fi
}
# dist_gate <PASS or FAIL> <label>
dist_gate() {
	(cd "$TMP/full" && sh scripts/release-readiness.sh --skip-tests --dist "$DISTDIR") >"$TMP/out.txt" 2>"$TMP/err.txt" || true
	grep -q "^$1 ime-apk\$" "$TMP/out.txt" || { cat "$TMP/out.txt" "$TMP/err.txt"; fail "$2: no '$1 ime-apk' line"; }
}
for p in darwin-arm64 darwin-x64 linux-arm64 linux-x64 win32-arm64 win32-x64; do pack "$p" "$SRC/$IME/fahis-ime.apk"; done
for o in darwin linux windows; do for a in arm64 amd64; do archive "$o" "$a" "$SRC/$IME/fahis-ime.apk"; done; done
dist_gate PASS "keyboard in all six packages and archives"
archive linux amd64 "$SRC/LICENSE"
dist_gate FAIL "one tar.gz archive without the keyboard"
archive linux amd64 "$SRC/$IME/fahis-ime.apk"
archive windows arm64 "$SRC/LICENSE"
dist_gate FAIL "one zip archive without the keyboard"
rm "$DISTDIR/fahis_0.0.0_windows_arm64.zip"
dist_gate FAIL "one archive missing"
archive windows arm64 "$SRC/$IME/fahis-ime.apk"
dist_gate PASS "archives restored"
pack win32-arm64 "$SRC/LICENSE"
dist_gate FAIL "one package without the keyboard"
rm "$DISTDIR/npm/pinsay-fahis-win32-arm64-0.0.0.tgz"
dist_gate FAIL "one package missing"

echo "release_readiness_test: ok"
