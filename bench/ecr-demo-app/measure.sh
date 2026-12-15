#!/usr/bin/env bash
# One engine x one trace x one attempt -> one TSV row on stdout (nothing else goes to stdout).
#
#   measure.sh <engine> <trace file> <platform> <iter> <order>      a replay attempt, prints the runs.tsv row
#   measure.sh --compile <engine> <trace file> <platform> <n>       a compile-only run, prints the compile.tsv row
#
# engine: fahis | maestro. platform: android | ios.
# Environment (set by loop.sh): OUT_DIR, RUN_ID, ECR_DIR, PROJECT_DIR, PARAMS_FILE, EXPECTED_FILE.
# Test hooks: TIME_BIN (default /usr/bin/time), TIME_STYLE (gnu on Linux, bsd on macOS).
# A failing attempt never fails this script: the exit code of the command goes into the row.
set -euo pipefail

compile_only=0
if [ "${1:-}" = "--compile" ]; then
  compile_only=1
  shift
fi
if [ "$#" -lt 4 ]; then
  echo "usage: measure.sh [--compile] <engine> <trace file> <platform> <iter|n> [<order>]" >&2
  exit 2
fi
engine=$1
trace_file=$2
platform=$3
iter=$4
order=${5:-1}

: "${OUT_DIR:?OUT_DIR is not set}"
: "${PARAMS_FILE:?PARAMS_FILE is not set}"
RUN_ID=${RUN_ID:-local}
ECR_DIR=${ECR_DIR:-}
PROJECT_DIR=${PROJECT_DIR:-$OUT_DIR/project}
EXPECTED_FILE=${EXPECTED_FILE:-$OUT_DIR/expected.tsv}
TIME_BIN=${TIME_BIN:-/usr/bin/time}
if [ -z "${TIME_STYLE:-}" ]; then
  if [ "$(uname -s)" = "Darwin" ]; then TIME_STYLE=bsd; else TIME_STYLE=gnu; fi
fi
ADAPTER=packages/adapter-maestro/src/index.ts
ECR_CLI=packages/cli/src/main.ts

trace=$(basename "$trace_file" .trace.json)
trace_abs=$(cd "$(dirname "$trace_file")" && pwd)/$(basename "$trace_file")

if [ "$compile_only" = 1 ]; then
  tag="compile-$platform-$engine-$trace-$iter"
else
  tag="$platform-$(printf '%02d' "$iter")-$order-$engine-$trace"
fi
mkdir -p "$OUT_DIR/logs" "$OUT_DIR/attempts/$tag"
attempt=$OUT_DIR/attempts/$tag
log=$OUT_DIR/logs/$tag.log
time_file=$attempt/time.txt
: >"$log"
rm -f "$time_file"

# Parameter values as ECR_PARAM_<NAME>=<value> words, for Maestro (it reads them from the environment).
# Never printed: they go straight into the environment of the command.
param_env=()
while IFS= read -r -d '' word; do
  param_env+=("$word")
done < <(python3 -c '
import json, sys
for name, value in json.load(open(sys.argv[1])).items():
    sys.stdout.write("ECR_PARAM_%s=%s\0" % (name, value))
' "$PARAMS_FILE")

# The command, run in the folder the engine expects.
if [ "$engine" = "maestro" ]; then
  workdir=$ECR_DIR
  if [ "$compile_only" = 1 ]; then
    cmd=(node "$ECR_CLI" compile "$trace_abs" --adapter "$ADAPTER" --out "$attempt/compiled")
  else
    cmd=(node "$ECR_CLI" replay "$trace_abs" --adapter "$ADAPTER")
  fi
elif [ "$engine" = "fahis" ]; then
  workdir=$PROJECT_DIR
  if [ "$compile_only" = 1 ]; then
    cmd=(fahis ecr compile "$trace_abs" --platform "$platform" --out "$attempt/compiled")
  else
    # --timeout: the per-test deadline (default 2 min) covers the session start (about a minute on a CI simulator)
    # and an app reset that can take up to 2 min more on a busy runner (T37).
    cmd=(fahis ecr replay "$trace_abs" --target "$platform" --platform "$platform" --timeout 10m
      --params "$PARAMS_FILE" --out "$attempt/compiled" --report "$attempt/report.json")
  fi
else
  echo "measure.sh: unknown engine '$engine'" >&2
  exit 2
fi

if [ "$TIME_STYLE" = "gnu" ]; then
  time_flags=(-v)
else
  time_flags=(-l)
fi

started_at=$(date -u +%Y-%m-%dT%H:%M:%SZ)
if [ -r /proc/loadavg ]; then
  load1=$(cut -d' ' -f1 /proc/loadavg)
else
  load1=$(sysctl -n vm.loadavg 2>/dev/null | awk '{print $2}')
fi
load1=${load1:-NA}

# Maestro reads the parameter values from the environment; Fahis reads them from the params file.
# The values go into the environment of the subshell, never onto time's command line (GNU time -v prints it).
# bash 3.2 (macOS) rejects an empty array under set -u, hence the length test and the ${arr[@]+...} form.
code=0
if [ "$engine" = "maestro" ]; then
  (cd "$workdir" && { [ "${#param_env[@]}" -eq 0 ] || export ${param_env[@]+"${param_env[@]}"}; } && "$TIME_BIN" "${time_flags[@]}" -o "$time_file" "${cmd[@]}") >"$log" 2>&1 || code=$?
else
  (cd "$workdir" && "$TIME_BIN" "${time_flags[@]}" -o "$time_file" "${cmd[@]}") >"$log" 2>&1 || code=$?
fi

# wall_s, host_cpu_s (user + sys), peak_rss_mb from the time file; NA when it cannot be read.
if [ -s "$time_file" ]; then
  stats=$(awk -v style="$TIME_STYLE" '
    function secs(t,   n, p) {            # h:mm:ss or m:ss.ss -> seconds
      n = split(t, p, ":")
      if (n == 3) return p[1] * 3600 + p[2] * 60 + p[3]
      if (n == 2) return p[1] * 60 + p[2]
      return t + 0
    }
    style == "gnu" && /Elapsed \(wall clock\) time/ { wall = secs($NF) }
    style == "gnu" && /User time \(seconds\)/ { user = $NF }
    style == "gnu" && /System time \(seconds\)/ { sys = $NF }
    style == "gnu" && /Maximum resident set size \(kbytes\)/ { rss = $NF / 1024 }
    style == "bsd" && / real / { wall = $1; user = $3; sys = $5 }
    style == "bsd" && /maximum resident set size/ { rss = $1 / 1048576 }
    END {
      if (wall == "") { print "NA\tNA\tNA"; exit }
      printf "%.2f\t%.2f\t%.1f\n", wall, user + sys, rss
    }' "$time_file")
else
  stats=$(printf 'NA\tNA\tNA')
fi
wall_s=$(printf '%s' "$stats" | cut -f1)

if [ "$compile_only" = 1 ]; then
  printf '%s\t%s\t%s\t%s\n' "$engine" "$trace" "$iter" "$wall_s"
  exit 0
fi

host_cpu_s=$(printf '%s' "$stats" | cut -f2)
peak_rss_mb=$(printf '%s' "$stats" | cut -f3)

# The first ECR result line: <outcome> <trace id> (<engine>, <ms> ms). Both engines print the same lines.
verdict=$(awk '/^(pass|bug|fixed|FAIL|diverged)[ \t]+[^ \t]+ \(/ { print $1; exit }' "$log")
verdict=${verdict:-error}

# A Fahis failure: the replay's lines name only the error code (they never print app text). This bench's app is the
# public demo app, so its log also gets the failed step's message from run.json (secret values are already scrubbed
# there), so a CI log shows why without the run folder.
if [ "$engine" = "fahis" ] && [ "$verdict" = "FAIL" ]; then
  run_json=$(awk '/^run: / { print $2 }' "$log" | tail -n 1)
  case $run_json in
    "") ;;
    /*) ;;
    *) run_json=$workdir/$run_json ;;
  esac
  if [ -n "$run_json" ] && [ -r "$run_json" ]; then
    python3 - "$run_json" >>"$log" 2>&1 <<'PY' || true
import json, sys
doc = json.load(open(sys.argv[1]))
for t in doc.get("tests", []):
    attempts = t.get("attempts") or []
    if not attempts:
        continue
    last = attempts[-1]
    for w in last.get("warnings") or []:
        print("      warning: %s" % w)
    failed = [s for s in last.get("steps") or [] if s.get("status") == "failed" and not s.get("cleanup")]
    if failed:
        s = failed[0]
        print("      fahis step %s (%s): %s: %s" % (s.get("id"), s.get("op"), s.get("errorCode"), s.get("message", "")))
    elif last.get("errorCode"):
        print("      attempt: %s" % last.get("errorCode"))
PY
  fi
fi

expected=$(awk -F'\t' -v t="$trace" 'NR > 1 && $1 == t { print $2; exit }' "$EXPECTED_FILE" 2>/dev/null || true)
expected=${expected:-unknown}
if [ "$expected" = "unknown" ]; then
  agree=n/a
elif [ "$verdict" = "$expected" ]; then
  agree=yes
else
  agree=no
fi

printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' \
  "$RUN_ID" "$platform" "$iter" "$order" "$engine" "$trace" "$code" "$verdict" "$expected" "$agree" \
  "$wall_s" "$host_cpu_s" "$peak_rss_mb" "$load1" "$started_at"
