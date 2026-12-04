# Fahis benchmark harness

Build a bench binary (the raw-XML tee exists only under `-tags bench`):

    go build -tags bench -o ~/tmp/fahis-bench-bin ./cmd/fahis

Token script venv (dev only, not shipped):

    python3 -m venv ~/tmp/fahis-bench-venv && ~/tmp/fahis-bench-venv/bin/pip install tiktoken==0.9.0

Run order, per app:

1. `go run ./tests/bench/cmd/fahis-bench --fahis ~/tmp/fahis-bench-bin --config fahis.json --app <name> --screens screens.json --out <dir>` (set `FAHIS_BENCH_SERIAL` for device and app versions; add `--first-install` after uninstalling UIA2).
2. `~/tmp/fahis-bench-venv/bin/python tests/bench/tokens.py <dir>`
3. Optionally write `<dir>/replays/<app>.json`.
4. `go run ./tests/bench/report <dir>` prints the Markdown tables.

The nth `screen` record of an app matches `distilled/<app>/<n>.json`.

Emulator rule: use emulator-5580 only, under the lock directory `/tmp/fahis-5580.lock` (mkdir to take, rmdir to release).

## Apps, flows and start states (T68b)

- `sh tests/bench/fetch-apps.sh emulator-5580` downloads and verifies the two F-Droid APKs (`apps.lock.json`),
  installs them and the two demos, and sets the per-app locale `ar`. Provenance: `PROVENANCE.md`.
- `screens/<app>.json` and `flows/<app>.fahis.yaml` use `--config tests/bench/fahis.json` (targets `native`,
  `flutter`, `webview`, `markor`, `catima`). A flow file must end in `.fahis.yaml`.
- `sh tests/bench/run-replays.sh <app> <n> <outdir>` runs the flow `n` times and writes `<outdir>/replays/<app>.json`.
  The flows reset with `clear_data` (catima: a forced cold start), which drops the per-app locale; the script puts
  `ar` back afterwards.
- Start state of `fahis-bench --screens`: a cold app. Run `adb -s emulator-5580 shell am force-stop <package>` first;
  for markor run `pm clear net.gsantner.markor` and set the `ar` locale again, because its first screen walks the
  first-start intro.
