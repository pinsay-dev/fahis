#!/usr/bin/env bash
# The interleaved measurement loop for one platform.
#
#   loop.sh <android|ios> <iterations>
#
# Replays every demo-app trace of mobile-agent-testers (mat/traces/demo-app/**/*.trace.json) with
# Fahis (both platforms) and with Maestro (Android only), one attempt at a time:
# iteration odd -> Fahis then Maestro, iteration even -> Maestro then Fahis.
# Writes into $OUT_DIR (default $RUNNER_TEMP/measure-<platform>): runs.tsv, compile.tsv, expected.tsv,
# spec.json, summary.md, summary.json, logs/.
#
# Environment: GITHUB_WORKSPACE (this repo; default: the repo of this script), RUNNER_TEMP, MAT_DIR (default
# $GITHUB_WORKSPACE/mat), ECR_DIR (default $GITHUB_WORKSPACE/ecr, Android only), APK_PATH (Android: installed before
# the loop), SIM_NAME (iOS: the Fahis simulator, default fahis-iphone), plus the GITHUB_* variables a runner sets.
# A failing attempt never stops the loop; a setup failure does.
set -euo pipefail

platform=${1:-}
iterations=${2:-}
case "$platform" in android | ios) ;; *)
  echo "usage: loop.sh <android|ios> <iterations>" >&2
  exit 2
  ;;
esac
case "$iterations" in '' | *[!0-9]*)
  echo "loop.sh: iterations must be a whole number" >&2
  exit 2
  ;;
esac
if [ "$iterations" -lt 1 ] || [ "$iterations" -gt 100 ]; then
  echo "loop.sh: iterations must be between 1 and 100" >&2
  exit 2
fi
if [ "${GITHUB_ACTIONS:-}" != "true" ]; then
  echo "loop.sh: runs only on GitHub Actions (it drives the runner's own emulator-5554 / simulator)" >&2
  exit 2
fi

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
GITHUB_WORKSPACE=${GITHUB_WORKSPACE:-$(cd "$here/../.." && pwd)}
RUNNER_TEMP=${RUNNER_TEMP:-$(mktemp -d)}
MAT_DIR=${MAT_DIR:-$GITHUB_WORKSPACE/mat}
ECR_DIR=${ECR_DIR:-$GITHUB_WORKSPACE/ecr}
SIM_NAME=${SIM_NAME:-fahis-iphone}
OUT_DIR=${OUT_DIR:-$RUNNER_TEMP/measure-$platform}
PROJECT_DIR=$RUNNER_TEMP/project-$platform
PARAMS_FILE=$RUNNER_TEMP/params.json
EXPECTED_FILE=$OUT_DIR/expected.tsv
RUN_ID=${GITHUB_RUN_ID:-local}-${GITHUB_RUN_ATTEMPT:-1}
export OUT_DIR PROJECT_DIR PARAMS_FILE EXPECTED_FILE RUN_ID ECR_DIR MAESTRO_CLI_NO_ANALYTICS=1

if [ "$platform" = "android" ]; then engines="fahis maestro"; else engines="fahis"; fi

mkdir -p "$OUT_DIR/logs" "$PROJECT_DIR"
cp "$here/fahis.config.$platform.json" "$PROJECT_DIR/fahis.config.json"

# mobile-agent-testers' own public test values (traces/demo-app/*/NAME.params.json). Passed, and the secret one is never
# printed; a failed Fahis step's message appended to its log (measure.sh) can quote the ordinary ones (NAME, EMAIL).
printf '%s\n' '{"NAME": "Anna", "EMAIL": "anna@example.com", "PASSWORD": "only-for-this-test"}' >"$PARAMS_FILE"
chmod 600 "$PARAMS_FILE"

# The app's ids, from the demo app's own app.json.
read -r android_pkg ios_bundle < <(python3 -c '
import json, sys
e = json.load(open(sys.argv[1]))["expo"]
print(e["android"]["package"], e["ios"]["bundleIdentifier"])
' "$MAT_DIR/demo-app/app.json")

# Traces: every demo-app trace; one with no oracle (visible / notVisible) is skipped by both engines.
traces=()
skipped=()
while IFS= read -r file; do
  if python3 -c '
import json, sys
t = json.load(open(sys.argv[1]))
checks = [c.get("check", {}) for s in t.get("steps", []) for c in s.get("checkpoints", [])]
checks += [i.get("check", {}) for i in t.get("invariants", [])]
sys.exit(0 if any(c.get("kind") in ("visible", "notVisible") for c in checks) else 1)
' "$file"; then
    traces+=("$file")
  else
    skipped+=("$(basename "$file" .trace.json)")
  fi
done < <(find "$MAT_DIR/traces/demo-app" -name '*.trace.json' | LC_ALL=C sort)
if [ "${#traces[@]}" -eq 0 ]; then
  echo "loop.sh: no demo-app trace with an oracle in $MAT_DIR/traces/demo-app" >&2
  exit 1
fi

# Expected verdicts from mat/demo-app/BUGS.md (fixed map; T15 fills any other trace by hand).
{
  printf 'trace\texpected\tbug_ref\n'
  for file in "${traces[@]}"; do
    name=$(basename "$file" .trace.json)
    case "$name" in
      tiny-todo-first-task) printf '%s\tpass\t-\n' "$name" ;;
      tiny-todo-one-tasks) printf '%s\tbug\tBug #8\n' "$name" ;;
      *) printf '%s\tunknown\t-\n' "$name" ;;
    esac
  done
} >"$EXPECTED_FILE"

# ---- setup, then the run spec ----
force_stop() {
  if [ "$platform" = "android" ]; then
    adb shell am force-stop "$android_pkg" >/dev/null 2>&1 || true
  else
    xcrun simctl terminate booted "$ios_bundle" >/dev/null 2>&1 || true
  fi
}

if [ "$platform" = "android" ] && [ -n "${APK_PATH:-}" ]; then
  adb install -r "$APK_PATH" >/dev/null
fi

first_line() { "$@" 2>&1 | head -n 1 || true; }

if [ "$(uname -s)" = "Darwin" ]; then
  cpu_model=$(sysctl -n machdep.cpu.brand_string 2>/dev/null || echo unknown)
  cpu_count=$(sysctl -n hw.ncpu 2>/dev/null || echo unknown)
  mem=$(sysctl -n hw.memsize 2>/dev/null | awk '{printf "%d MiB", $1 / 1048576}')
  xcode=$(xcodebuild -version 2>/dev/null | tr '\n' ' ' || echo unknown)
else
  cpu_model=$(lscpu 2>/dev/null | awk -F: '/^Model name/ { gsub(/^[ \t]+/, "", $2); print $2; exit }')
  cpu_count=$(lscpu 2>/dev/null | awk -F: '/^CPU\(s\)/ { gsub(/^[ \t]+/, "", $2); print $2; exit }')
  mem=$(free -m 2>/dev/null | awk '/^Mem:/ { print $2 " MiB" }')
  xcode=n/a
fi
export SPEC_CPU_MODEL=${cpu_model:-unknown} SPEC_CPU_COUNT=${cpu_count:-unknown} SPEC_MEM=${mem:-unknown} SPEC_XCODE=$xcode
SPEC_FAHIS_COMMIT=${FAHIS_COMMIT:-$(git -C "$GITHUB_WORKSPACE" rev-parse HEAD 2>/dev/null || echo unknown)}
SPEC_FAHIS_VERSION=$(first_line fahis version)
if [ "$platform" = "android" ]; then
  SPEC_MAESTRO=$(first_line maestro --version)
  SPEC_JAVA=$(first_line java -version)
  SPEC_DEVICE="Android sdk $(adb shell getprop ro.build.version.sdk | tr -d '\r'), model $(adb shell getprop ro.product.model | tr -d '\r'), abi $(adb shell getprop ro.product.cpu.abi | tr -d '\r')"
else
  SPEC_MAESTRO="not used on iOS"
  SPEC_JAVA="n/a"
  SPEC_DEVICE=$(xcrun simctl list devices -j | python3 -c '
import json, sys
name = sys.argv[1]
for runtime, devices in json.load(sys.stdin)["devices"].items():
    for d in devices:
        if d["name"] == name:
            print("simulator %s, runtime %s, udid %s" % (name, runtime.rsplit(".", 1)[-1], d["udid"]))
            sys.exit(0)
print("simulator %s (not found)" % name)
' "$SIM_NAME")
fi
SPEC_NODE=$(first_line node --version)
export SPEC_FAHIS_COMMIT SPEC_FAHIS_VERSION SPEC_MAESTRO SPEC_JAVA SPEC_DEVICE SPEC_NODE
export SPEC_TRACES="${traces[*]##*/}"
export SPEC_SKIPPED="${skipped[*]-}"
export SPEC_ITERATIONS=$iterations SPEC_PLATFORM=$platform
python3 - "$OUT_DIR/spec.json" <<'PY'
import json, os, sys

e = os.environ
server = e.get("GITHUB_SERVER_URL", "https://github.com")
repo = e.get("GITHUB_REPOSITORY", "")
run = e.get("GITHUB_RUN_ID", "")
spec = {
    "platform": e["SPEC_PLATFORM"],
    "ImageOS": e.get("ImageOS", ""),
    "ImageVersion": e.get("ImageVersion", ""),
    "RUNNER_OS": e.get("RUNNER_OS", ""),
    "RUNNER_ARCH": e.get("RUNNER_ARCH", ""),
    "cpu_model": e["SPEC_CPU_MODEL"],
    "cpu_count": e["SPEC_CPU_COUNT"],
    "memory": e["SPEC_MEM"],
    "fahis_commit": e["SPEC_FAHIS_COMMIT"],
    "fahis_version": e["SPEC_FAHIS_VERSION"],
    "maestro_version": e["SPEC_MAESTRO"],
    "java": e["SPEC_JAVA"],
    "node": e["SPEC_NODE"],
    "xcode": e["SPEC_XCODE"],
    "device": e["SPEC_DEVICE"],
    "upstream_ref": e.get("UPSTREAM_REF", ""),
    "ecr_ref": e.get("ECR_REF", ""),
    "iterations": int(e["SPEC_ITERATIONS"]),
    "traces": e["SPEC_TRACES"].replace(".trace.json", "").split(),
    "skipped_no_oracle": e["SPEC_SKIPPED"].split(),
    "GITHUB_RUN_ID": run,
    "GITHUB_RUN_ATTEMPT": e.get("GITHUB_RUN_ATTEMPT", ""),
    "workflow_url": "%s/%s/actions/runs/%s" % (server, repo, run) if run and repo else "",
}
json.dump(spec, open(sys.argv[1], "w"), indent=2)
PY

# ---- warm-up: one replay per engine, not recorded (first use installs each tool's device driver) ----
force_stop
for engine in $engines; do
  echo "warm-up: $engine" >&2
  OUT_DIR=$OUT_DIR/warmup bash "$here/measure.sh" "$engine" "${traces[0]}" "$platform" 0 0 >/dev/null || true
  force_stop
done
# Keep the warm-up logs (not its rows): a warm-up that breaks the device explains every row after it.
mkdir -p "$OUT_DIR/logs/warmup"
cp "$OUT_DIR/warmup/logs/"*.log "$OUT_DIR/logs/warmup/" 2>/dev/null || true
rm -rf "$OUT_DIR/warmup"

# ---- compile-only time, 3 times per trace and engine ----
printf 'engine\ttrace\tn\twall_s\n' >"$OUT_DIR/compile.tsv"
for file in "${traces[@]}"; do
  for engine in $engines; do
    for n in 1 2 3; do
      bash "$here/measure.sh" --compile "$engine" "$file" "$platform" "$n" >>"$OUT_DIR/compile.tsv" || true
    done
  done
done

# ---- the loop ----
printf 'run_id\tplatform\titer\torder\tengine\ttrace\texit\tverdict\texpected\tagree\twall_s\thost_cpu_s\tpeak_rss_mb\tload1\tstarted_at\n' >"$OUT_DIR/runs.tsv"
i=1
while [ "$i" -le "$iterations" ]; do
  for file in "${traces[@]}"; do
    if [ $((i % 2)) -eq 1 ]; then sequence="fahis maestro"; else sequence="maestro fahis"; fi
    order=1
    for engine in $sequence; do
      case " $engines " in *" $engine "*) ;; *) continue ;; esac
      force_stop
      echo "iteration $i: $engine $(basename "$file" .trace.json) (order $order)" >&2
      bash "$here/measure.sh" "$engine" "$file" "$platform" "$i" "$order" >>"$OUT_DIR/runs.tsv" || true
      order=$((order + 1))
    done
  done
  i=$((i + 1))
done
force_stop

python3 "$here/stats.py" "$OUT_DIR/runs.tsv" "$OUT_DIR/compile.tsv" "$OUT_DIR/spec.json" "$EXPECTED_FILE" --out "$OUT_DIR"
echo "done: $OUT_DIR" >&2
