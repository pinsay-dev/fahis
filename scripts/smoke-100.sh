#!/bin/sh
# Builds the e2e test binary once and runs ArabicRoundTripNative + DriftIsStale
# 100 times in a row against the same emulator. Prints "smoke: N/100" and exits
# non-zero unless N == 100.
set -eu
cd "$(dirname "$0")/.."

export PATH="/opt/homebrew/bin:$HOME/go/bin:$HOME/Library/Android/sdk/platform-tools:$PATH"
export FAHIS_E2E_SERIAL="${FAHIS_E2E_SERIAL:-emulator-5580}"

bin="$(mktemp "${TMPDIR:-/tmp}/fahis.test.XXXXXX")"
runlog="$(mktemp "${TMPDIR:-/tmp}/fahis.smoke.XXXXXX")"
trap 'rm -f "$bin" "$runlog"' EXIT INT TERM

go test -c -tags e2e -o "$bin" ./tests/e2e

pass=0
i=1
while [ "$i" -le 100 ]; do
	if "$bin" -test.run 'TestPhase1(ArabicRoundTripNative|DriftIsStale)' >"$runlog" 2>&1; then
		pass=$((pass + 1))
	else
		echo "smoke: run $i failed:" >&2
		cat "$runlog" >&2
	fi
	i=$((i + 1))
done

echo "smoke: $pass/100"
[ "$pass" -eq 100 ]
