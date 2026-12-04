#!/bin/sh
# One Linux cell of the distribution matrix: matrix-linux.sh <image> <platform>, e.g. debian:12 linux/amd64.
# debian:12 and alpine:3.20 run scripts/install.sh; node:22-bookworm and node:22-alpine run npm. Started by matrix.sh,
# which exports MATRIX_OUT, MATRIX_VERSION, MATRIX_PORT, MATRIX_DIST, MATRIX_PY and MATRIX_DOCKER_HOST.
set -u

if [ "$#" -ne 2 ]; then
	echo "usage: sh tests/distribution/matrix-linux.sh <image> <platform>" >&2
	exit 2
fi
IMAGE=$1
PLATFORM=$2
OUT=$MATRIX_OUT
V=$MATRIX_VERSION
PORT=$MATRIX_PORT
DIST=$MATRIX_DIST
PY=$MATRIX_PY
ROOT=$MATRIX_ROOT
DOCKER_HOST_NAME=$MATRIX_DOCKER_HOST
export PATH="/usr/local/bin:/opt/homebrew/bin:$PATH"

case "$PLATFORM" in
linux/amd64) ARCH=amd64; NPM_KEY=linux-x64 ;;
linux/arm64) ARCH=arm64; NPM_KEY=linux-arm64 ;;
*) echo "matrix-linux: unsupported platform $PLATFORM" >&2; exit 2 ;;
esac
case "$IMAGE" in
debian:12) CHANNEL=install.sh; PKG='apt-get update -qq && apt-get install -y --no-install-recommends ca-certificates curl openssh-client openssl socat >/dev/null'
	ADDUSER='useradd -m fahis' ;;
alpine:3.20) CHANNEL=install.sh; PKG='apk add --no-cache curl openssh-keygen openssl socat >/dev/null'
	ADDUSER='adduser -D fahis' ;;
node:22-bookworm) CHANNEL=npm; PKG=true; ADDUSER='useradd -m fahis' ;;
node:22-alpine) CHANNEL=npm; PKG=true; ADDUSER='adduser -D fahis' ;;
*) echo "matrix-linux: unsupported image $IMAGE" >&2; exit 2 ;;
esac

SAFE=$(printf '%s-%s' "$IMAGE" "$ARCH" | tr ':/' '--')
LOG="$OUT/logs/linux-$SAFE.log"
WORK=$(mktemp -d "${TMPDIR:-/tmp}/fahis-matrix-linux.XXXXXX")
trap 'rm -rf "$WORK"' EXIT INT TERM
chmod 777 "$WORK"

emit() { # result version reason doctor
	"$PY" -I -c 'import json,sys; print(json.dumps(dict(zip(("host","arch","channel","result","version","reason","doctor"),sys.argv[1:])), ensure_ascii=False))' \
		"$IMAGE" "$ARCH" "$CHANNEL" "$@" >>"$OUT/matrix.jsonl"
}

# Runs as root in the container; the install itself runs as the non-root user "fahis" (user.sh).
{
	echo 'export HOME=/home/fahis'
	if [ "$CHANNEL" = install.sh ]; then
		# install.sh accepts plain HTTP only on loopback, so socat bridges the container's loopback to the Mac.
		cat <<SCRIPT
socat TCP-LISTEN:$PORT,fork,reuseaddr,bind=127.0.0.1 TCP:$DOCKER_HOST_NAME:$PORT &
sleep 1
FAHIS_INSTALL_BASE_URL=http://127.0.0.1:$PORT sh /scripts/install.sh --version $V --dir \$HOME/bin || exit 11
BIN=\$HOME/bin/fahis
SCRIPT
	else
		cat <<SCRIPT
npm install --no-audit --no-fund --prefix \$HOME/p /npm/pinsay-fahis-$V.tgz /npm/pinsay-fahis-$NPM_KEY-$V.tgz ||
	npm install --no-audit --no-fund --offline --prefix \$HOME/p /npm/pinsay-fahis-$V.tgz /npm/pinsay-fahis-$NPM_KEY-$V.tgz || exit 11
BIN=\$HOME/p/node_modules/.bin/fahis
SCRIPT
	fi
	cat <<'SCRIPT'
"$BIN" version >/out/version.txt 2>&1
echo $? >/out/version.rc
"$BIN" doctor --json >/out/doctor.json 2>/out/doctor.err || true
SCRIPT
} >"$WORK/user.sh"
chmod 644 "$WORK/user.sh"

if docker run --rm --platform "$PLATFORM" \
	-v "$MATRIX_INSTALLERS/install.sh:/scripts/install.sh:ro" -v "$DIST/npm:/npm:ro" -v "$WORK:/out" \
	"$IMAGE" sh -c "set -e; $PKG; $ADDUSER; su -s /bin/sh fahis -c 'sh /out/user.sh'" >"$LOG" 2>&1; then
	:
else
	emit fail "" "container run failed: $(tail -n 1 "$LOG")" bad
	exit 0
fi

result=fail
reason=""
doctor=bad
if jr=$("$PY" -I "$ROOT/tests/distribution/judge_doctor.py" "$WORK/doctor.json"); then
	doctor=ok
else
	reason=$jr
fi
if [ "$(cat "$WORK/version.rc" 2>/dev/null)" != 0 ]; then
	reason="fahis version exited $(cat "$WORK/version.rc" 2>/dev/null)"
elif ! grep -qF "$V" "$WORK/version.txt" 2>/dev/null; then
	reason="fahis version does not contain $V: $(head -c 200 "$WORK/version.txt" 2>/dev/null)"
elif [ "$doctor" = ok ]; then
	result=pass
fi
emit "$result" "$V" "$reason" "$doctor"
exit 0
