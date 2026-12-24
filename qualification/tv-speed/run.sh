#!/bin/sh
# Repeats one response-time test against examples/tv-speed, 10 runs at a time, to show that a limit chosen as the docs
# say does not fail at random, and that a slower page always fails it. See ../tv-speed.md.
#   run.sh <label> <browser> <part> <fahis> <results dir>
# Part 0 chooses the limit (3 runs without one); parts 1 to 5 are the unchanged page; parts 6 and 7 the slowed page.
# Exit 0: every run came out as expected. Exit 1: at least one did not. Exit 2: the part did not run or did not finish.
set -u
die() { echo "run.sh: $*" >&2; exit 2; }
[ $# -eq 5 ] || die "usage: run.sh <label> <browser> <part 0-7> <fahis> <results dir>"
label=$1 browser=$2 part=$3 fahis=$4 results=$5
case "$label" in '' | *[!a-z0-9]*) die "the label takes only a-z and 0-9" ;; esac
case "$part" in [0-7]) ;; *) die "the part is 0 to 7" ;; esac
case "$fahis" in /*) ;; *) fahis="$PWD/$fahis" ;; esac
[ -x "$browser" ] || die "no browser at $browser"
[ -x "$fahis" ] || die "no fahis at $fahis"
root=$(cd "$(dirname "$0")/../.." && pwd) || exit 2
mkdir -p "$results" && results=$(cd "$results" && pwd) || exit 2
tsv="$results/$label.tsv"
limitfile="$results/$label-limit"

load() { uptime | sed 's/.*load average[s]*: *//; s/[, ].*//'; }
now=$(load)
awk -v l="$now" 'BEGIN { exit !(l + 0 > 8) }' && die "the load average is $now, above 8: try later"

runs=10 ms=30 want=pass limit=-
if [ "$part" = 0 ]; then
  runs=3
else
  [ -s "$limitfile" ] || die "no $limitfile: run part 0 first"
  limit=$(cat "$limitfile")
  if [ "$part" -ge 6 ]; then want=fail ms=$((limit + 40)); fi
fi

work=$(mktemp -d "${TMPDIR:-/tmp}/fahis-tv-speed.XXXXXX") || exit 2
pid=
cleanup() {
  trap - EXIT INT TERM
  if [ -n "$pid" ]; then
    kill "$pid" 2>/dev/null
    i=0
    while kill -0 "$pid" 2>/dev/null && [ $i -lt 200 ]; do i=$((i + 1)); sleep 0.1; done
    kill -9 "$pid" 2>/dev/null
    wait "$pid" 2>/dev/null
  fi
  i=0
  until rm -rf "$work" 2>/dev/null || [ $i -ge 50 ]; do i=$((i + 1)); sleep 0.1; done
}
trap cleanup EXIT
trap 'cleanup; exit 2' INT TERM

page=$(python3 -c 'import pathlib,sys; print(pathlib.Path(sys.argv[1]).as_uri())' "$root/examples/tv-speed/index.html") || exit 2
"$browser" --headless=new --remote-debugging-port=0 "--user-data-dir=$work/profile" --window-size=1920,1080 \
  --force-device-scale-factor=1 --no-first-run --no-default-browser-check --disable-gpu \
  "$page?mode=work&ms=$ms&spin=1" >"$work/browser.log" 2>&1 &
pid=$!
port=
end=$(($(date +%s) + 60))
left=60
# The page sets its title when it is ready.
until [ -n "$port" ] && curl -fsS --max-time "$left" --noproxy '*' "http://127.0.0.1:$port/json/list" 2>/dev/null | grep -q '"tv-speed work"'; do
  sleep 0.2
  [ -f "$work/profile/DevToolsActivePort" ] && port=$(head -n 1 "$work/profile/DevToolsActivePort")
  left=$((end - $(date +%s))) # last, just before the next request
  [ $left -gt 0 ] || die "the page did not load in 60 s"
done

mkdir "$work/project" "$work/home"
cat >"$work/project/fahis.config.json" <<JSON
{"schemaVersion":1,"language":"en","allowedApps":["FahisDemo0.demoweb"],
 "privacy":{"failureScreenshots":"masked","screenshots":"masked"},
 "targets":{"tv":{"platform":"tizen","app":"FahisDemo0.demoweb","devtools":"http://127.0.0.1:$port","page":"tv-speed"}}}
JSON
measure="keys: [RIGHT], presses: 10, in: {resourceId: grid}"
[ "$limit" = - ] || measure="$measure, limitMs: $limit"
cat >"$work/project/speed.fahis.yaml" <<YAML
schemaVersion: 1
status: validated
name: speed
platforms: [tizen]
app:
  tizen: FahisDemo0.demoweb
setup:
  reset: none
  launch: true
steps:
  - id: measure
    measure_response: {$measure}
  - id: grid
    assert: {predicate: {kind: exists, selector: {resourceId: grid}}}
YAML

[ -f "$tsv" ] || printf 'part\trun\texit\terror\tmedian1\tmedian2\tlimit\tload\n' >"$tsv"
awk -F '\t' -v p="$part" '$1 != p' "$tsv" >"$work/tsv" && cat "$work/tsv" >"$tsv" || exit 2

bad=0 n=1
while [ $n -le $runs ]; do
  now=$(load)
  out="$work/out-$n"
  (cd "$work/project" && env -u FAHIS_CONFIG FAHIS_HOME="$work/home" "$fahis" run speed.fahis.yaml --target tv \
    --timeout 4m --report json --output "$out") >"$work/run.log" 2>&1
  code=$?
  json=$(find "$out" -name run.json 2>/dev/null | head -n 1)
  if [ -n "$json" ]; then
    cp "$json" "$results/$label-part$part-run$n.json"
    row=$(python3 - "$json" <<'PY'
import json, sys
steps = json.load(open(sys.argv[1]))["tests"][0]["attempts"][-1]["steps"]
s = next((s for s in steps if s["id"] == "measure"), {})
meds = [str(r["keys"][0].get("medianMs", "-")) if r["keys"] else "-" for r in (s.get("response") or {}).get("rounds", [])]
print("\t".join([s.get("errorCode") or "-"] + (meds + ["-", "-"])[:2]))
PY
) || row="NO_RESULT	-	-"
  else
    cat "$work/run.log" >&2
    row="NO_RESULT	-	-"
  fi
  line="$part	$n	$code	$row	$limit	$now"
  printf '%s\n' "$line" | tee -a "$tsv"
  err=${row%%	*}
  if [ "$want" = pass ]; then
    [ "$code" -eq 0 ] && [ "$err" = - ] || bad=$((bad + 1))
  else
    # Failed on the limit: two medians, both over it. A key with no response has none and is not that.
    [ "$code" -eq 1 ] && [ "$err" = ASSERTION_FAILED ] &&
      printf '%s\n' "$row" | awk -F '\t' -v l="$limit" '{ exit !($2 + 0 > l + 0 && $3 + 0 > l + 0) }' || bad=$((bad + 1))
  fi
  n=$((n + 1))
done
[ $bad -eq 0 ] || { echo "run.sh: $bad of $runs runs were not a $want" >&2; exit 1; }

if [ "$part" = 0 ]; then
  # The rule of docs/en/yaml-tests.md: the usual median plus 17 ms or plus 20%, whichever is larger, at least 50 ms.
  awk -F '\t' '$1 == "0" { print $5 }' "$tsv" | sort -n | sed -n 2p |
    awk '{ a = $1 + 17; b = $1 * 1.2; l = a > b ? a : b; c = int(l); if (c < l) c++; if (c < 50) c = 50; print c }' >"$limitfile"
  echo "limit $(cat "$limitfile") ms"
fi
echo "part $part: $runs of $runs as expected ($want)"
