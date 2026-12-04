#!/bin/sh
# Clean-host distribution matrix: builds snapshot artifacts, serves them, installs Fahis through every channel on every
# clean host, and writes <out>/matrix.jsonl plus <out>/distribution-matrix.{en,ar}.md. Run from anywhere on macOS.
# Usage: sh tests/distribution/matrix.sh <out dir>
# Needs: goreleaser, go, node, npm, python3, docker (OrbStack), brew, and the Windows ARM64 VM (FAHIS_WIN_HOST/KEY).
# syft is optional: without it the snapshot is built with --skip=sbom and the JSON says so.
set -eu

if [ "$#" -ne 1 ]; then
	echo "usage: sh tests/distribution/matrix.sh <out dir>" >&2
	exit 2
fi
mkdir -p "$1"
OUT=$(cd "$1" && pwd)
HERE=$(cd "$(dirname "$0")" && pwd)
ROOT=$(cd "$HERE/../.." && pwd)
cd "$ROOT"
export PATH="$HOME/go/bin:/opt/homebrew/bin:/usr/local/bin:$PATH"

KEY_PATH="${FAHIS_DEV_SIGNING_KEY:-$HOME/tmp/fahis-dev-signing.key}"
WIN_HOST="${FAHIS_WIN_HOST:-moamen@192.168.64.2}"
WIN_KEY="${FAHIS_WIN_KEY:-$HOME/.ssh/winvm_ed25519}"
WIN_DIR='C:\Users\moamen\fahis-test\matrix'
WIN_DIR_SCP='C:/Users/moamen/fahis-test/matrix'
VM_GATEWAY="192.168.64.1"
DOCKER_HOST_NAME="host.docker.internal"

SERVER_PID=""
TUNNEL_PID=""
cleanup() {
	[ -z "$TUNNEL_PID" ] || kill "$TUNNEL_PID" 2>/dev/null || true
	if [ -n "$SERVER_PID" ]; then
		kill "$SERVER_PID" 2>/dev/null || true
		wait "$SERVER_PID" 2>/dev/null || true
	fi
}
trap cleanup EXIT INT TERM
fail() { echo "matrix: BLOCKED: $*" >&2; exit 1; }

win_ssh() { ssh -i "$WIN_KEY" -o BatchMode=yes -o ConnectTimeout=10 "$WIN_HOST" "$@"; }
win_scp() { scp -i "$WIN_KEY" -o BatchMode=yes -o ConnectTimeout=10 -r "$@"; }

[ -f "$KEY_PATH" ] || fail "dev signing key not found at $KEY_PATH"
command -v goreleaser >/dev/null 2>&1 || fail "goreleaser not found"
win_ssh "ver" >/dev/null 2>&1 || fail "the Windows VM $WIN_HOST is unreachable"

rm -rf "$OUT/matrix.jsonl" "$OUT/serve" "$OUT/pkg" "$OUT/logs" "$OUT/build.json"
mkdir -p "$OUT/logs"
: >"$OUT/matrix.jsonl"

# 1. Snapshot build (one retry: the before-hook runs go test ./..., which has known wall-clock flakes).
if command -v syft >/dev/null 2>&1; then
	SKIP="publish"
	SBOM="syft present: SBOMs built"
else
	SKIP="publish,sbom"
	SBOM="syft absent: goreleaser ran with --skip=sbom"
fi
echo "matrix: $SBOM"
if ! goreleaser release --snapshot --clean --skip="$SKIP" >"$OUT/logs/goreleaser.log" 2>&1; then
	echo "matrix: goreleaser failed once, retrying (see logs/goreleaser.log)" >&2
	goreleaser release --snapshot --clean --skip="$SKIP" >>"$OUT/logs/goreleaser.log" 2>&1 || fail "goreleaser snapshot failed (logs/goreleaser.log)"
fi
VERSION=$(python3 -I -c 'import json; print(json.load(open("dist/metadata.json"))["version"])')
[ -n "$VERSION" ] || fail "no version in dist/metadata.json"

# 2. Sign exactly as scripts/install_test.sh does (writes manifest.json, .sig and .sshsig into dist/).
go run ./release/signmanifest --key "$KEY_PATH" --dist dist --version "$VERSION" >"$OUT/logs/signmanifest.log" 2>&1 \
	|| fail "the snapshot manifest could not be signed (logs/signmanifest.log)"

# 2b. Installer copies that trust the dev key (the real ones embed the release key).
sh "$HERE/test-installers.sh" "$KEY_PATH" "$OUT/installers" >"$OUT/logs/test-installers.log" 2>&1 \
	|| fail "test installer copies could not be written (logs/test-installers.log)"

# 3. npm tarballs.
sh scripts/npm-pack.sh dist "$VERSION" >"$OUT/logs/npm-pack.log" 2>&1 || fail "npm-pack failed (logs/npm-pack.log)"

# 4. Serve directory: install.sh and install.ps1 read <base>/v<version>/<files>.
SERVE="$OUT/serve"
mkdir -p "$SERVE/v$VERSION"
cp dist/manifest.json dist/manifest.json.sig dist/manifest.json.sshsig dist/checksums.txt dist/*.tar.gz dist/*.zip "$SERVE/v$VERSION/"

PORT=$(python3 -I -c 'import socket; s=socket.socket(); s.bind(("0.0.0.0",0)); print(s.getsockname()[1]); s.close()')
python3 -m http.server "$PORT" --bind 0.0.0.0 --directory "$SERVE" >"$OUT/logs/http.log" 2>&1 &
SERVER_PID=$!
ready=0
for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15; do
	if curl -fsS "http://127.0.0.1:$PORT/v$VERSION/manifest.json" >/dev/null 2>&1; then
		ready=1
		break
	fi
	sleep 0.2
done
[ "$ready" -eq 1 ] || fail "the local HTTP server did not start on port $PORT"

# 5. Package manifests rendered from checksums.txt, then pointed at the local server.
sh scripts/render-pkg-manifests.sh dist "$VERSION" "$OUT/pkg" >"$OUT/logs/render.log" 2>&1 || fail "render-pkg-manifests failed (logs/render.log)"
mkdir -p "$OUT/pkg/cask"
cp dist/homebrew/Casks/fahis.rb "$OUT/pkg/cask/fahis.rb"
repoint() { # <base> <file...>: the GitHub release URL prefix becomes <base>/v<version>/
	base=$1
	shift
	for f in "$@"; do
		sed -i.bak "s|https://github.com/pinsay-dev/fahis/releases/download/v[^/]*/|$base/v$VERSION/|g" "$f"
		rm -f "$f.bak"
	done
}
repoint "http://127.0.0.1:$PORT" "$OUT/pkg/cask/fahis.rb"
repoint "http://$VM_GATEWAY:$PORT" "$OUT/pkg/scoop/fahis.json" "$OUT"/pkg/winget/manifests/p/PinSay/Fahis/"$VERSION"/*.yaml

HEADER="{\"version\":\"$VERSION\",\"sbom\":\"$SBOM\",\"port\":$PORT}"
printf '%s\n' "$HEADER" >"$OUT/build.json"

PY=$(command -v python3)
export MATRIX_OUT="$OUT" MATRIX_VERSION="$VERSION" MATRIX_PORT="$PORT" MATRIX_DIST="$ROOT/dist" MATRIX_PY="$PY" \
	MATRIX_INSTALLERS="$OUT/installers" MATRIX_ROOT="$ROOT" MATRIX_DOCKER_HOST="$DOCKER_HOST_NAME"

# 6. macOS cells.
echo "matrix: macOS cells"
sh "$HERE/matrix-mac.sh" || echo "matrix: matrix-mac.sh exited non-zero" >&2

# 7. Linux cells.
for platform in linux/amd64 linux/arm64; do
	for image in debian:12 alpine:3.20 node:22-bookworm node:22-alpine; do
		echo "matrix: $image $platform"
		sh "$HERE/matrix-linux.sh" "$image" "$platform" || echo "matrix: matrix-linux.sh $image $platform exited non-zero" >&2
	done
done

# 8. Windows cells (reverse tunnel: install.ps1 accepts plain HTTP only on the VM's loopback).
echo "matrix: Windows cells"
win_ssh "if not exist $WIN_DIR mkdir $WIN_DIR" >/dev/null
win_ssh "if exist $WIN_DIR\\pkg rmdir /s /q $WIN_DIR\\pkg" >/dev/null 2>&1 || true
win_scp "$HERE/matrix-windows.ps1" "$HERE/judge_doctor.ps1" "$OUT/installers/install.ps1" "$WIN_HOST:$WIN_DIR_SCP/" >/dev/null
win_scp "$OUT/pkg" "$WIN_HOST:$WIN_DIR_SCP/" >/dev/null
win_scp "dist/npm/pinsay-fahis-$VERSION.tgz" "dist/npm/pinsay-fahis-win32-arm64-$VERSION.tgz" "$WIN_HOST:$WIN_DIR_SCP/" >/dev/null
ssh -i "$WIN_KEY" -o BatchMode=yes -o ExitOnForwardFailure=yes -N -R "$PORT:127.0.0.1:$PORT" "$WIN_HOST" &
TUNNEL_PID=$!
sleep 4
if kill -0 "$TUNNEL_PID" 2>/dev/null; then
	win_ssh "powershell -NoProfile -ExecutionPolicy Bypass -File $WIN_DIR\\matrix-windows.ps1 -Version $VERSION -Port $PORT -Dir $WIN_DIR" >"$OUT/logs/windows.log" 2>&1 || echo "matrix: matrix-windows.ps1 exited non-zero" >&2
	tr -d '\r' <"$OUT/logs/windows.log" | sed -n 's/^MATRIXCELL //p' >>"$OUT/matrix.jsonl"
else
	TUNNEL_PID=""
	echo "matrix: the reverse tunnel to the VM could not be opened" >&2
	for spec in "install.ps1 arm64" "install.ps1 amd64" "npm arm64" "scoop arm64" "winget arm64"; do
		# shellcheck disable=SC2086
		set -- $spec
		"$PY" -I -c 'import json,sys; print(json.dumps(dict(zip(("host","arch","channel","result","version","reason","doctor"),sys.argv[1:])), ensure_ascii=False))' \
			windows "$2" "$1" fail "" "reverse tunnel to the VM could not be opened" bad >>"$OUT/matrix.jsonl"
	done
fi

# 9. Markdown.
python3 -I "$HERE/matrix_render.py" "$OUT/matrix.jsonl" en >"$OUT/distribution-matrix.en.md"
python3 -I "$HERE/matrix_render.py" "$OUT/matrix.jsonl" ar >"$OUT/distribution-matrix.ar.md"

total=$(wc -l <"$OUT/matrix.jsonl" | tr -d ' ')
echo "matrix: $total cells; $SBOM"
cat "$OUT/distribution-matrix.en.md"
