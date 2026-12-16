#!/bin/sh
# Compiles and replays the two Tiny Todo traces of mobile-agent-testers with an installed `fahis`, and checks each result.
# Usage: sh replay.sh <mobile-agent-testers folder> <Tiny Todo APK>
# The emulator is the "device" in fahis.config.json. Everything Fahis writes goes to .fahis/ in this folder.
set -eu
[ "$#" -eq 2 ] || { echo "usage: sh replay.sh <mobile-agent-testers folder> <Tiny Todo APK>" >&2; exit 2; }
traces=$(cd "$1/traces/demo-app/malik" && pwd)
apk=$(cd "$(dirname "$2")" && pwd)/$(basename "$2")
cd "$(dirname "$0")"
serial=$(sed -n 's/.*"device": *"\([^"]*\)".*/\1/p' fahis.config.json)

fahis version
adb -s "$serial" install -r "$apk"
rm -rf .fahis
mkdir .fahis
failed=0

# --config: a FAHIS_CONFIG in the environment must not send the replay to another device than the one the app is on.
# replay <trace name> <expected result>
replay() {
	fahis ecr compile "$traces/$1.trace.json" --config fahis.config.json --platform android --out .fahis/compiled
	code=0
	fahis ecr replay "$traces/$1.trace.json" --config fahis.config.json --platform android --target android \
		--params "$traces/$1.params.json" \
		--timeout 5m >".fahis/$1.log" 2>&1 || code=$?
	cat ".fahis/$1.log"
	result=$(awk -v id="$1" '$2 == id && $1 ~ /^(pass|bug|fixed|FAIL)$/ { print $1; exit }' ".fahis/$1.log")
	if [ "$code" -eq 0 ] && [ "$result" = "$2" ]; then
		echo "ok: $1: $result, as expected"
		return
	fi
	echo "NOT OK: $1: expected $2, got ${result:-no result} (exit $code)" >&2
	# The replay prints only the error code; the message of the failed step is in run.json.
	grep -rhE '"(message|errorCode)"' .fahis/runs --include=run.json | sort -u >&2 || true
	failed=1
}

replay tiny-todo-first-task pass
# Bug 8 of the demo app: it says "1 tasks". The trace recorded that check as failed, so the result is "bug", not "FAIL".
replay tiny-todo-one-tasks bug
exit "$failed"
