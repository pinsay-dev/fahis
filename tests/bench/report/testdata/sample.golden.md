# Fahis benchmark report

- Host: Darwin arm64
- Go: go version go1.27.4 darwin/arm64
- Fahis: fahis 0.0.0-test
- Device: sdk_gphone64_arm64
- Android: 16
- UIA2 server: 10.6.6
- Tokenizer: o200k_base (tiktoken 0.9.0)
- App flutter: 1.0.0 (1)
- App native: 1.0.0 (1)

## flutter

| Size | Raw median | Raw p95 | Distilled median | Distilled p95 | Median reduction |
|---|---|---|---|---|---|
| bytes | 4200.0 | 9100.0 | 840.0 | 1820.0 | 80.0 % |
| tokens | 1050.0 | 2275.0 | 262.0 | 1137.0 | 75.0 % |

| Measure | Median | p95 | Detail |
|---|---|---|---|
| get_screen latency (ms) | 55.0 | 65.0 | n=4 |
| action latency (ms) | 120.0 | 300.0 | success 2/2 |
| core RSS (MiB) | 48.2 | max 61.5 | |
| cold start (ms) | 2500.0 | | UIA2 already installed |

## native

| Size | Raw median | Raw p95 | Distilled median | Distilled p95 | Median reduction |
|---|---|---|---|---|---|
| bytes | 3000.0 | 3100.0 | 600.0 | 620.0 | 80.0 % |
| tokens | 750.0 | 775.0 | 150.0 | 155.0 | 80.0 % |

| Measure | Median | p95 | Detail |
|---|---|---|---|
| get_screen latency (ms) | 50.0 | 60.0 | n=2 |
| action latency (ms) | 90.0 | 90.0 | success 0/1 |
| core RSS (MiB) | 47.0 | max 50.0 | |
| cold start (ms) | 9000.0 | | first install |

## Targets

| App | Median token reduction (target >= 70 %) | Replays (target >= 99/100) | Ambiguity | Stale refs | Unicode exact |
|---|---|---|---|---|---|
| flutter | 75.0 % (met) | 99/100 (met) | 2/400 (0.5 %) | 1/400 (0.2 %) | 19/20 (95.0 %) |
| native | 80.0 % (met) | not measured | not measured | not measured | not measured |
