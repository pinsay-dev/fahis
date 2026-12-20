#!/bin/sh
# Stands in for a Chrome binary (FAHIS_CHROME) in Fahis's live tests: starts Chromium 63 (fahis-c63 image) headless in a
# linux/amd64 container on a Docker --internal network (no route out), plus a relay container that is the only path in,
# published on host loopback. Writes DevToolsActivePort into --user-data-dir like Chrome does, then waits until killed.
set -u
IMAGE="${FAHIS_C63_IMAGE:-fahis-c63:508578}"
NET=fahis-c63-int
profile="" size="1920,1080" page=""
for a in "$@"; do
  case "$a" in
    --user-data-dir=*) profile="${a#--user-data-dir=}" ;;
    --window-size=*) size="${a#--window-size=}" ;;
    --*) ;;
    *) page="$a" ;;
  esac
done
[ -n "$profile" ] && [ -n "$page" ] || { echo "chrome63-wrapper: need --user-data-dir and a page" >&2; exit 2; }
mkdir -p "$profile"
path="$(python3 -c 'import sys,urllib.parse;print(urllib.parse.unquote(urllib.parse.urlsplit(sys.argv[1]).path))' "$page")"; demo="$(dirname "$path")"
port="$(python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1])')"
name="fahis-c63-$$-$port"
cleanup() { docker rm -f "$name" "$name-relay" >/dev/null 2>&1; exit "${1:-0}"; }
trap 'cleanup 0' TERM INT HUP
docker network inspect "$NET" >/dev/null 2>&1 || docker network create --internal "$NET" >/dev/null || exit 1
docker run -d --rm --platform linux/amd64 --label fahis-c63=1 --name "$name" --network "$NET" \
  -v "$demo:$demo:ro" --shm-size=512m "$IMAGE" \
  --headless --no-sandbox --disable-gpu --hide-scrollbars --force-device-scale-factor=1 \
  --remote-debugging-address=0.0.0.0 --remote-debugging-port=9222 --window-size="$size" \
  --user-data-dir=/tmp/profile "$page" >/dev/null || exit 1
docker run -d --rm --platform linux/amd64 --label fahis-c63=1 --name "$name-relay" -p "127.0.0.1:$port:9222" \
  --entrypoint socat "$IMAGE" TCP-LISTEN:9222,fork,reuseaddr "TCP:$name:9222" >/dev/null || { cleanup 1; }
docker network connect "$NET" "$name-relay" || cleanup 1
i=0
until curl -fsS "http://127.0.0.1:$port/json/version" >/dev/null 2>&1; do
  i=$((i+1)); [ $i -gt 600 ] && { echo "chrome63-wrapper: endpoint never answered" >&2; cleanup 1; }
  sleep 0.05
done
printf '%s\n/devtools/browser/c63\n' "$port" > "$profile/DevToolsActivePort"
while :; do sleep 1; done
