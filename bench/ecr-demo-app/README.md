# Maestro vs Fahis on mobile-agent-testers' demo-app traces

A re-runnable GitHub Actions measurement. It takes the Explore-Compile-Replay (ECR) traces that
[mobile-agent-testers](https://github.com/pierridotite/mobile-agent-testers) keeps for its own demo app
(`traces/demo-app/`) and replays each one with no model:

- on one Android emulator, with **Maestro** (mobile-agent-testers' own replay, through
  [Explore-Compile-Replay](https://github.com/pierridotite/explore-compile-replay)'s Maestro adapter) and with
  **Fahis** (`fahis ecr replay`), interleaved and repeated;
- on one iOS Simulator, with **Fahis** only.

Nothing of mobile-agent-testers or ECR is committed here: the workflow checks both out, read-only, at pinned commits.

The Android job also builds the Fahis Unicode IME, because secret parameters (the password) are typed through it.

## What one attempt is

One engine replaying one trace end to end, as a mobile-agent-testers user runs it:

- Maestro: `node packages/cli/src/main.ts replay <trace> --adapter packages/adapter-maestro/src/index.ts` inside the ECR
  checkout. This is the command `scripts/replay_set.py` and `scripts/ecr_replay.py` of mobile-agent-testers run. It
  compiles the trace with ECR's Maestro adapter, runs `maestro test` and prints ECR result lines.
- Fahis: `fahis ecr replay <trace> --target <platform> --platform <platform> --params params.json --out … --report …`,
  from a project folder holding `fahis.config.<platform>.json` as `fahis.config.json`.

Each attempt is wrapped in GNU `time -v` (Linux) or BSD `time -l` (macOS). A row of `runs.tsv` has:

`run_id platform iter order engine trace exit verdict expected agree wall_s host_cpu_s peak_rss_mb load1 started_at`

- `verdict`: the outcome word of the first ECR result line (`pass`, `bug`, `fixed`, `FAIL`), read by the same parser for
  both engines; `error` when there is none.
- `expected`: from mobile-agent-testers' `demo-app/BUGS.md`, a fixed map in `loop.sh`: `tiny-todo-first-task` → `pass`,
  `tiny-todo-one-tasks` → `bug` (Bug #8, "1 tasks"). Any other trace is `unknown` and its `agree` is `n/a`.
- `wall_s`: elapsed time. `host_cpu_s`: user + system CPU. `peak_rss_mb`: the largest resident set of one process.
- `load1`: the one-minute load average just before the attempt.

`compile.tsv` has the compile step alone, 3 times per trace and engine, so a reader can see what the end-to-end time
includes.

**Interleaving.** Iteration 1 runs Fahis then Maestro, iteration 2 Maestro then Fahis, and so on (`order` is 1 or 2).
One attempt at a time, never two engines at once. The app is force-stopped between attempts; each trace's own
`launchApp` decides whether the data is cleared, the same for both engines. Before the loop each engine replays the
first trace once, not recorded: the first use of a tool installs its device driver.

**Traces.** Every `mat/traces/demo-app/**/*.trace.json`. A trace with no oracle (`visible` / `notVisible`) is listed in the
summary as skipped and replayed by neither engine. The typed values are mobile-agent-testers' own public test values,
written by `loop.sh` to `$RUNNER_TEMP/params.json`. The password is a secret parameter: it is passed to the tools and never
printed, and the workflow fails the upload if it finds it in the files.

## iOS

mobile-agent-testers replays only on Android (`docs/replay.md`), so there is **no Maestro iOS row**. Fahis drives only
`fahis-*` simulators (`docs/en/apple-setup.md`), so the iOS job lets Fahis create and boot `fahis-iphone` on the newest
iOS runtime of the image, builds WebDriverAgent with `fahis doctor --fix --platform ios`, and installs the app with
`fahis app install`.

## How to re-run it

```sh
gh workflow run measure-ecr-demo-app.yml -f iterations=10
```

Inputs: `iterations` (default 10), `upstream_ref` (mobile-agent-testers commit), `ecr_ref` (ECR commit),
`maestro_version` (default 2.13.0). A pull request that changes this folder or the workflow runs a smoke measurement
with 2 iterations. Fahis is built from the checked-out commit.

loop.sh refuses to run outside GitHub Actions.

Each job uploads an artifact `measure-<platform>-<run id>-<attempt>` (90 days) with `runs.tsv`, `compile.tsv`,
`expected.tsv`, `spec.json`, `summary.md`, `summary.json` and `logs/` (one log per attempt), and writes `summary.md` to the
job summary. `spec.json` records the runner image, CPU, memory, tool versions, the emulator profile or simulator, the
pinned commits and the run.

To redo the numbers from the rows: `python3 stats.py runs.tsv compile.tsv spec.json expected.tsv --out DIR`
(Python 3 standard library only; `python3 -m unittest stats_test.py` checks it on `testdata/runs-sample.tsv`).
`summary.md` gives, per platform × engine × trace and overall, the attempts, passes, verdict counts, agreements and the
median (with minimum and maximum) of time, CPU and memory, over all attempts and over the agreeing ones.

## Limits

One demo app (mobile-agent-testers' Tiny Todo at the pinned commit), GitHub-hosted runners (shared hardware; numbers
move between runs and runner images), one emulator profile and one simulator. Host memory and CPU are the measured
command's process tree on the runner (for Maestro that includes its JVM; GNU/BSD time reports the largest single
process's resident memory, not a sum). Work done on the device is not measured. Maestro is not measured on iOS because
mobile-agent-testers replays only on Android. Fahis is made by the people who run this measurement.
