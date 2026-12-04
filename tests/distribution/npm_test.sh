#!/bin/sh
# End-to-end check of the npm packages: macOS, linux/amd64, linux/arm64 (Docker) and the Windows ARM64 VM.
# Run from the repo root on macOS.
set -eu
cd "$(dirname "$0")/../.."

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT INT TERM
fail() { echo "npm_test: FAIL: $*" >&2; exit 1; }

if command -v syft >/dev/null 2>&1; then
	goreleaser release --snapshot --clean --skip=publish
else
	goreleaser release --snapshot --clean --skip=publish,sbom
fi
V=$(node -p 'require("./dist/metadata.json").version')
[ -n "$V" ] || fail "no version in dist/metadata.json"

sh scripts/npm-pack.sh dist "$V"
n=$(ls dist/npm/*.tgz | wc -l | tr -d ' ')
[ "$n" -eq 7 ] || fail "expected 7 tarballs, got $n"
WRAP="pinsay-fahis-$V.tgz"
for f in "$WRAP" "pinsay-fahis-darwin-arm64-$V.tgz" "pinsay-fahis-linux-x64-$V.tgz" "pinsay-fahis-linux-arm64-$V.tgz" "pinsay-fahis-win32-arm64-$V.tgz"; do
	[ -f "dist/npm/$f" ] || fail "missing dist/npm/$f"
done

# Packed package.json files: exact versions, exact optional dependency pins, exact os/cpu, no bin on platform packages.
tar -xzOf "dist/npm/$WRAP" package/package.json >"$TMP/wrapper.json"
node -e '
const [file, v] = process.argv.slice(1);
const p = JSON.parse(require("fs").readFileSync(file, "utf8"));
const want = ["darwin-arm64", "linux-x64", "linux-arm64", "win32-x64", "win32-arm64", "darwin-x64"].map((k) => "@pinsay/fahis-" + k).sort();
if (p.version !== v) throw new Error("wrapper version " + p.version);
const got = Object.keys(p.optionalDependencies || {}).sort();
if (JSON.stringify(got) !== JSON.stringify(want)) throw new Error("optionalDependencies names: " + got);
for (const k of got) if (p.optionalDependencies[k] !== v) throw new Error(k + " pinned to " + p.optionalDependencies[k]);
' "$TMP/wrapper.json" "$V" || fail "wrapper package.json"
for e in darwin-arm64:darwin:arm64 darwin-x64:darwin:x64 linux-x64:linux:x64 linux-arm64:linux:arm64 win32-x64:win32:x64 win32-arm64:win32:arm64; do
	key=${e%%:*}
	rest=${e#*:}
	os=${rest%%:*}
	cpu=${rest##*:}
	tar -xzOf "dist/npm/pinsay-fahis-$key-$V.tgz" package/package.json >"$TMP/plat.json" || fail "cannot unpack $key"
	node -e '
const [file, v, os, cpu] = process.argv.slice(1);
const p = JSON.parse(require("fs").readFileSync(file, "utf8"));
if (p.version !== v) throw new Error("version " + p.version);
if (JSON.stringify(p.os) !== JSON.stringify([os])) throw new Error("os " + JSON.stringify(p.os));
if (JSON.stringify(p.cpu) !== JSON.stringify([cpu])) throw new Error("cpu " + JSON.stringify(p.cpu));
if ("bin" in p) throw new Error("bin field present");
' "$TMP/plat.json" "$V" "$os" "$cpu" || fail "$key package.json"
done

# install <dir> <tgz...>: the other optional platform packages are not published; try online first, then --offline.
npm_install() {
	if npm install --no-audit --no-fund "$@" >"$TMP/install.log" 2>&1; then
		echo "npm_test: npm install worked online" >&2
	elif npm install --no-audit --no-fund --offline "$@" >>"$TMP/install.log" 2>&1; then
		echo "npm_test: npm install needed --offline" >&2
	else
		cat "$TMP/install.log" >&2
		fail "npm install"
	fi
}

# 3. macOS
ROOT=$PWD
M="$TMP/mac"
mkdir "$M"
cd "$M"
npm init -y >/dev/null
npm_install "$ROOT/dist/npm/$WRAP" "$ROOT/dist/npm/pinsay-fahis-darwin-arm64-$V.tgz"
out=$(npx --no-install fahis version) || fail "macOS: fahis version"
echo "macOS: $out"
case "$out" in *"$V"*) ;; *) fail "macOS version output lacks $V" ;; esac
set +e
npx --no-install fahis --definitely-not-a-flag >/dev/null 2>&1
via=$?
./node_modules/@pinsay/fahis-darwin-arm64/bin/fahis --definitely-not-a-flag >/dev/null 2>&1
direct=$?
set -e
[ "$via" -eq "$direct" ] || fail "exit code via npx $via differs from binary $direct"
[ "$via" -ne 0 ] || fail "unknown flag exited 0"
cd "$ROOT"

# 4. Linux via Docker
for p in amd64:x64 arm64:arm64; do
	arch=${p%%:*}
	cpu=${p##*:}
	out=$(docker run --rm --platform "linux/$arch" -v "$PWD/dist/npm:/pkgs:ro" node:24-bookworm-slim sh -c \
		"mkdir /t && cd /t && npm init -y >/dev/null && (npm install --no-audit --no-fund /pkgs/$WRAP /pkgs/pinsay-fahis-linux-$cpu-$V.tgz >/dev/null 2>&1 || npm install --no-audit --no-fund --offline /pkgs/$WRAP /pkgs/pinsay-fahis-linux-$cpu-$V.tgz >/dev/null) && npx --no-install fahis version") \
		|| fail "linux/$arch"
	echo "linux/$arch: $out"
	case "$out" in *"$V"*) ;; *) fail "linux/$arch output lacks $V" ;; esac
done

# 5. Windows ARM64 VM
SSHOPT="-i $HOME/.ssh/winvm_ed25519 -o BatchMode=yes"
VM=moamen@192.168.64.2
# shellcheck disable=SC2086
ssh $SSHOPT $VM 'if not exist C:\Users\moamen\fahis-test\npm mkdir C:\Users\moamen\fahis-test\npm' >/dev/null
# shellcheck disable=SC2086
scp $SSHOPT "dist/npm/$WRAP" "dist/npm/pinsay-fahis-win32-arm64-$V.tgz" "$VM:C:/Users/moamen/fahis-test/npm/" >/dev/null
WIN='set PATH=C:\Users\moamen\fahis-test\node;%PATH% && cd /d C:\Users\moamen\fahis-test\npm && (if exist t rmdir /s /q t) && mkdir t && cd t && npm init -y >NUL'
# shellcheck disable=SC2086
out=$(ssh $SSHOPT $VM "$WIN && (npm install --no-audit --no-fund ..\\$WRAP ..\\pinsay-fahis-win32-arm64-$V.tgz >NUL 2>&1 || npm install --no-audit --no-fund --offline ..\\$WRAP ..\\pinsay-fahis-win32-arm64-$V.tgz >NUL) && npx --no-install fahis version") \
	|| fail "windows/arm64"
echo "windows/arm64: $out"
case "$out" in *"$V"*) ;; *) fail "windows/arm64 output lacks $V" ;; esac

echo "npm_test: ok"
