#!/bin/sh
# Tests for judge_doctor.py: sh tests/distribution/judge_doctor_test.sh
set -u
HERE=$(cd "$(dirname "$0")" && pwd)
T=$(mktemp -d "${TMPDIR:-/tmp}/judge-doctor-test.XXXXXX")
trap 'rm -rf "$T"' EXIT INT TERM
fails=0

# case <name> <expected exit> <expected output prefix> <json> [judge args...]
case_() {
	name=$1 want_rc=$2 want_out=$3 json=$4
	shift 4
	printf '%s' "$json" >"$T/d.json"
	out=$(python3 -I "$HERE/judge_doctor.py" "$T/d.json" "$@")
	rc=$?
	case "$out" in
	"$want_out"*) ok=1 ;;
	*) ok=0 ;;
	esac
	if [ "$rc" -eq "$want_rc" ] && [ "$ok" -eq 1 ]; then
		echo "ok   $name"
	else
		echo "FAIL $name: rc=$rc out=$out"
		fails=$((fails + 1))
	fi
}

case_ valid 0 "" '{"checks":[{"id":"host.gatekeeper","status":"pass"},{"id":"a","status":"fail","fix":"do x"},{"id":"b","status":"warn","fix":"y"}]}' --require-pass host.gatekeeper
case_ empty-object 1 "doctor: no checks" '{}'
case_ empty-checks 1 "doctor: no checks" '{"checks":[]}'
case_ null-fix 1 "doctor: bad check entry 0" '{"checks":[{"id":"a","status":"pass","fix":null}]}'
case_ blank-fix 1 "doctor: failing check without fix: a" '{"checks":[{"id":"a","status":"fail","fix":"  "}]}'
case_ missing-required 1 "doctor: required check host.gatekeeper missing" '{"checks":[{"id":"a","status":"pass"}]}' --require-pass host.gatekeeper
case_ required-warn 1 "doctor: required check host.gatekeeper is warn" '{"checks":[{"id":"host.gatekeeper","status":"warn"}]}' --require-pass host.gatekeeper
case_ not-json 1 "doctor: not JSON" 'not json at all'

if [ "$fails" -ne 0 ]; then
	echo "judge_doctor_test: $fails failed" >&2
	exit 1
fi
echo "judge_doctor_test: ok"
