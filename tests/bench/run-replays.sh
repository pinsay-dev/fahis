#!/bin/sh
# Replay one benchmark flow n times and summarise the run records for the report generator.
# Usage: run-replays.sh <app> <n> <outdir>      (FAHIS_BIN=<binary> to use a built fahis instead of `go run`)
# Writes <outdir>/runs/<app>/<i>/ (the run records) and <outdir>/replays/<app>.json:
#   passed, total, resolutions (steps with a selector), ambiguous (AMBIGUOUS* codes), stale (STALE_REFERENCE),
#   unicodeExact / unicodeAttempts (the fill-arabic + assert-arabic pair of every flow).
set -eu

[ $# -eq 3 ] || { echo "usage: run-replays.sh <app> <n> <outdir>" >&2; exit 2; }
APP=$1
N=$2
OUT=$3
case "$APP" in *[!a-z0-9]* | "") echo "run-replays: bad app name" >&2; exit 2 ;; esac
case "$N" in *[!0-9]* | "" | 0) echo "run-replays: n must be a positive integer" >&2; exit 2 ;; esac

HERE=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
ROOT=$(CDPATH= cd -- "$HERE/../.." && pwd)
FLOW="$HERE/flows/$APP.fahis.yaml"
CONFIG="$HERE/fahis.json"
[ -f "$FLOW" ] || { echo "run-replays: no flow $FLOW" >&2; exit 2; }
mkdir -p "$OUT/runs/$APP" "$OUT/replays"
OUT=$(CDPATH= cd -- "$OUT" && pwd)

i=1
while [ "$i" -le "$N" ]; do
	dir="$OUT/runs/$APP/$i"
	rm -rf "$dir"
	mkdir -p "$dir"
	if [ -n "${FAHIS_BIN:-}" ]; then
		"$FAHIS_BIN" run "$FLOW" --config "$CONFIG" --target "$APP" --report json --output "$dir" >"$dir/stdout.log" 2>&1 || true
	else
		(cd "$ROOT" && go run ./cmd/fahis run "$FLOW" --config "$CONFIG" --target "$APP" --report json --output "$dir") >"$dir/stdout.log" 2>&1 || true
	fi
	i=$((i + 1))
done

python3 -I - "$OUT" "$APP" "$N" <<'PY'
import glob, json, os, sys

out, app, n = sys.argv[1], sys.argv[2], int(sys.argv[3])
SELECTOR_OPS = {"tap", "long_press", "fill", "wait", "assert"}
passed = resolutions = ambiguous = stale = exact = attempts = 0
for i in range(1, n + 1):
    files = glob.glob(os.path.join(out, "runs", app, str(i), "*", "run.json"))
    if not files:
        continue
    with open(files[0], encoding="utf-8") as f:
        run = json.load(f)
    for t in run.get("tests", []):
        if t.get("result") == "passed":
            passed += 1
        for a in t.get("attempts", []):
            for s in a.get("steps", []):
                code = s.get("errorCode") or ""
                if s.get("op") in SELECTOR_OPS and s.get("status") != "not_run":
                    resolutions += 1
                if code.startswith("AMBIGUOUS"):
                    ambiguous += 1
                if code == "STALE_REFERENCE":
                    stale += 1
                if s.get("id") == "fill-arabic" and s.get("status") != "not_run":
                    attempts += 1
                if s.get("id") == "assert-arabic" and s.get("status") == "passed":
                    exact += 1
rec = {"passed": passed, "total": n, "resolutions": resolutions, "ambiguous": ambiguous,
       "stale": stale, "unicodeExact": exact, "unicodeAttempts": attempts}
with open(os.path.join(out, "replays", app + ".json"), "w", encoding="utf-8") as f:
    json.dump(rec, f, ensure_ascii=False)
    f.write("\n")
print(json.dumps(rec))
PY

# clear_data (the flows' reset) drops the per-app locale: put Arabic back for the benchmark that follows.
TARGET=$(python3 -I -c '
import json, sys
t = json.load(open(sys.argv[1]))["targets"][sys.argv[2]]
print(t["device"], t["app"])
' "$CONFIG" "$APP")
set -- $TARGET
adb -s "$1" shell cmd locale set-app-locales "$2" --locales ar </dev/null >/dev/null 2>&1 || true
