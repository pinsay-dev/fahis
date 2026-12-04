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

echo "release_readiness_test: ok"
