# Fahis benchmark report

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

## catima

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

## flutter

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

## markor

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

## native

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

## webview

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

## Targets

| App | Median token reduction (target >= 70 %) | Replays (target >= 99/100) | Ambiguity | Stale refs | Unicode exact |
|---|---|---|---|---|---|
| catima | 30.9 % (not met) | 100/100 (met) | 0/1200 (0.0 %) | 0/1200 (0.0 %) | 100/100 (100.0 %) |
| flutter | 34.6 % (not met) | 100/100 (met) | 0/800 (0.0 %) | 0/800 (0.0 %) | 100/100 (100.0 %) |
| markor | 17.6 % (not met) | 100/100 (met) | 0/1700 (0.0 %) | 0/1700 (0.0 %) | 100/100 (100.0 %) |
| native | -1.5 % (not met) | 100/100 (met) | 0/600 (0.0 %) | 0/600 (0.0 %) | 100/100 (100.0 %) |
| webview | 36.6 % (not met) | 100/100 (met) | 0/700 (0.0 %) | 0/700 (0.0 %) | 100/100 (100.0 %) |
