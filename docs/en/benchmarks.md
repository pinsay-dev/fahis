---
topic: benchmarks
title: Benchmarks
---

# Benchmarks

This page reports what Fahis measured: the bytes and tokens of a screen in the raw accessibility tree compared with the distilled `get_screen` result, call latency, the memory of the Fahis process, and replay success. Every figure comes from one run. The tables are copied unchanged from the generated report.

## What was measured

Five apps were driven through fixed flows on an Android emulator:

- `native`: the native Android demo app of the Fahis project (`examples/demo-native-android`).
- `flutter`: the Flutter demo app of the Fahis project (`examples/demo-app`).
- `webview`: the WebView screen of the native demo app (same APK as `native`).
- `markor`: Markor, an Apache-2.0 licensed notes app.
- `catima`: Catima, a GPL-3.0-or-later licensed loyalty-card app.

Owners, licences, versions and how the third-party APKs are fetched are in the [provenance and consent record](../../tests/bench/PROVENANCE.md).

React Native apps were not benchmarked.

## Method

- **Raw** is the UIA2 accessibility source XML of each screen, as the device reports it.
- **Distilled** is the result of the MCP `get_screen` call on the same screen.
- **Tokenizer**: token counts use the tokenizer and version listed in the environment block below (`o200k_base`, tiktoken 0.9.0).
- **N**: the size and token rows cover every screen in the app's screen list. The `n=` value in the `get_screen` latency row gives that count for each app. The action row shows how many measured actions succeeded. Each app's replays were run 100 times. Cold start is one value per app; the generator prints no repeat count.
- **Median** and **p95** are taken over the values of each row.
- The runs used the Fahis IME installed from the default cache.
- Results are committed in `tests/bench/results/2026-12-04`. Run records there replace local paths with `<repo>` and `~`.

## Results

The environment block and every table below are the generated report, unchanged apart from the heading levels.

> Measured on an Apple-silicon Mac running other builds at the same time; latency figures are an upper bound.

- Host: Darwin arm64
- Go: go version go1.27.4 darwin/arm64
- Fahis: fahis 0.0.0-dev (darwin/arm64, go1.27.4)
- Device: sdk_gphone64_arm64
- Android: 17
- UIA2 server: v10.6.6
- Tokenizer: o200k_base (tiktoken 0.9.0)
- App catima: 2.46.1 (1010)
- App flutter: 0.1.0 (1)
- App markor: 2026.10.0 (164)
- App native: 1.0 (1)
- App webview: 1.0 (1)

### catima

| Size | Raw median | Raw p95 | Distilled median | Distilled p95 | Median reduction |
|---|---|---|---|---|---|
| bytes | 18590.0 | 38870.0 | 11216.0 | 19396.0 | 39.7 % |
| tokens | 4809.0 | 9813.0 | 3321.0 | 5728.0 | 30.9 % |

| Measure | Median | p95 | Detail |
|---|---|---|---|
| get_screen latency (ms) | 133.9 | 500.7 | n=60 |
| action latency (ms) | 1638.0 | 2490.0 | success 5/5 |
| core RSS (MiB) | 27.6 | max 30.5 | |
| cold start (ms) | 5466.4 | | UIA2 already installed |

### flutter

| Size | Raw median | Raw p95 | Distilled median | Distilled p95 | Median reduction |
|---|---|---|---|---|---|
| bytes | 11722.0 | 29026.0 | 6506.0 | 13678.0 | 44.5 % |
| tokens | 3058.0 | 7573.0 | 2000.0 | 4231.0 | 34.6 % |

| Measure | Median | p95 | Detail |
|---|---|---|---|
| get_screen latency (ms) | 114.5 | 193.5 | n=80 |
| action latency (ms) | 1338.0 | 1506.0 | success 8/8 |
| core RSS (MiB) | 27.6 | max 30.6 | |
| cold start (ms) | 5982.0 | | UIA2 already installed |

### markor

| Size | Raw median | Raw p95 | Distilled median | Distilled p95 | Median reduction |
|---|---|---|---|---|---|
| bytes | 25569.0 | 44579.0 | 18204.0 | 28416.0 | 28.8 % |
| tokens | 6523.0 | 11231.0 | 5377.0 | 8232.0 | 17.6 % |

| Measure | Median | p95 | Detail |
|---|---|---|---|
| get_screen latency (ms) | 116.6 | 166.5 | n=60 |
| action latency (ms) | 1150.0 | 2408.0 | success 10/10 |
| core RSS (MiB) | 26.8 | max 31.7 | |
| cold start (ms) | 8448.8 | | UIA2 already installed |

### native

| Size | Raw median | Raw p95 | Distilled median | Distilled p95 | Median reduction |
|---|---|---|---|---|---|
| bytes | 16369.0 | 17058.0 | 14666.0 | 15350.0 | 10.4 % |
| tokens | 4399.0 | 4583.0 | 4463.0 | 4676.0 | -1.5 % |

| Measure | Median | p95 | Detail |
|---|---|---|---|
| get_screen latency (ms) | 101.7 | 215.4 | n=60 |
| action latency (ms) | 329.0 | 2358.0 | success 2/2 |
| core RSS (MiB) | 28.4 | max 30.3 | |
| cold start (ms) | 4179.5 | | UIA2 already installed |

### webview

| Size | Raw median | Raw p95 | Distilled median | Distilled p95 | Median reduction |
|---|---|---|---|---|---|
| bytes | 6118.0 | 6170.0 | 3386.0 | 4202.0 | 44.7 % |
| tokens | 1611.0 | 1633.0 | 1021.0 | 1269.0 | 36.6 % |

| Measure | Median | p95 | Detail |
|---|---|---|---|
| get_screen latency (ms) | 161.2 | 446.0 | n=40 |
| action latency (ms) | 972.0 | 2762.0 | success 2/2 |
| core RSS (MiB) | 25.7 | max 28.5 | |
| cold start (ms) | 5487.7 | | UIA2 already installed |

### Targets

| App | Median token reduction (target >= 70 %) | Replays (target >= 99/100) | Ambiguity | Stale refs | Unicode exact |
|---|---|---|---|---|---|
| catima | 30.9 % (not met) | 100/100 (met) | 0/1200 (0.0 %) | 0/1200 (0.0 %) | 100/100 (100.0 %) |
| flutter | 34.6 % (not met) | 100/100 (met) | 0/800 (0.0 %) | 0/800 (0.0 %) | 100/100 (100.0 %) |
| markor | 17.6 % (not met) | 100/100 (met) | 0/1700 (0.0 %) | 0/1700 (0.0 %) | 100/100 (100.0 %) |
| native | -1.5 % (not met) | 100/100 (met) | 0/600 (0.0 %) | 0/600 (0.0 %) | 100/100 (100.0 %) |
| webview | 36.6 % (not met) | 100/100 (met) | 0/700 (0.0 %) | 0/700 (0.0 %) | 100/100 (100.0 %) |

## Targets

The initial targets and how this run measured against them:

- **Median token reduction of at least 70 %.** Not met for any app. Medians: `catima` 30.9 %, `flutter` 34.6 %, `markor` 17.6 %, `native` -1.5 %, `webview` 36.6 %. The `native` result is negative: its distilled output has more tokens than its raw XML.
- **At least 99 of 100 successful deterministic local replays per qualified flow.** Met for all five apps, with 100/100 replays each.
- **No loss of required benchmark actions or assertion evidence.** The generator does not compute this target and this run reports no separate figure. The action success counts are in the tables: `catima` 5/5, `flutter` 8/8, `markor` 10/10, `native` 2/2, `webview` 2/2.
- **Zero false passes in seeded wrong-target and assertion regressions.** Not measured in this run. No figure is reported.

Ambiguity and stale-reference rates were 0 across the measured screens of all five apps (see the Targets table).

## Limits

- The figure of approximately 300 tokens applies only to simple screens. Large screens may need thousands of tokens or paging.
- The measurements ran on an emulator, not on hardware.
- Core RSS is the memory of the Fahis process only. Helper processes and the emulator are not included.
- Cold-start runs had UIA2 already installed (see the cold start rows).
- Latency figures are an upper bound because other builds ran on the host at the same time.

## Reproduce

The commands are those in [`tests/bench/README.md`](../../tests/bench/README.md). The APKs of the third-party apps are downloaded, not committed.

```sh
sh tests/bench/fetch-apps.sh emulator-5580
go build -tags bench -o ~/tmp/fahis-bench-bin ./cmd/fahis
python3 -m venv ~/tmp/fahis-bench-venv && ~/tmp/fahis-bench-venv/bin/pip install tiktoken==0.9.0
go run ./tests/bench/cmd/fahis-bench --fahis ~/tmp/fahis-bench-bin --config fahis.json --app <name> --screens screens.json --out <dir>
~/tmp/fahis-bench-venv/bin/python tests/bench/tokens.py <dir>
sh tests/bench/run-replays.sh <app> <n> <outdir>
go run ./tests/bench/report <dir>
```

Use `emulator-5580` only, and take the lock directory `/tmp/fahis-5580.lock` (`mkdir` to take it, `rmdir` to release it). Before a cold-start run, stop the app with `adb -s emulator-5580 shell am force-stop <package>`. The README gives the per-app steps, including `--first-install` after UIA2 is uninstalled.
