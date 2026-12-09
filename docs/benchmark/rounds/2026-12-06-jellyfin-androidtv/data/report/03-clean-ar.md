Seconds are medians over PASS attempts; `total_hi` / `tool_hi` are the maximum over PASS attempts when n < 20 (per scenario) and the nearest-rank p95 otherwise. Every value below is stats.py's own.

## (a) ALL (common PASS), 9 scenarios where all four tools have a PASS

Scenarios used: S01, S02, S03, S04, S05, S06, S08, S09, S10

Scenarios left out because a tool has no PASS in them: S07.

| tool | n | pass | fail | infra | flaky | pass_rate | total_med | total_hi | tool_med | tool_hi | fail_total_med | load1_med | rss_mb_med | host_cpu_s_med | adb_cpu_s_med | dev_cpu_s_med | artifact_kb_med | client_server_rss_mb_med | client_server_cpu_s_med |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| espresso | 90 | 90 | 0 | 0 | 0 (attempt FAILs 0) | 100% | 7.9 | 9.9 | 7.5 | 9.5 | - | 6.0 | 9.9 | 0.00 | 0.00 | 4.19 | 4 | - | - |
| fahis | 90 | 85 | 5 | 0 | 1 (attempt FAILs 5) | 94% | 10.4 | 18.7 | 9.9 | 18.3 | 15.5 | 5.9 | 29.0 | 0.46 | 0.03 | 7.61 | 20 | - | - |
| appium | 90 | 84 | 6 | 0 | 1 (attempt FAILs 6) | 93% | 9.5 | 17.2 | 9.1 | 16.8 | 13.4 | 5.9 | 38.0 | 0.20 | 0.05 | 5.78 | 64 | 160.9 | 0.33 |
| maestro | 90 | 89 | 1 | 0 | 1 (attempt FAILs 1) | 99% | 15.1 | 30.7 | 14.7 | 30.3 | 21.0 | 5.9 | 393.4 | 7.08 | 0.06 | 7.97 | 152 | - | - |

## (b) Overall per tool, all 10 scenarios (first-try attempts)

| tool | n | pass | fail | infra | flaky | pass_rate | total_med | total_hi | tool_med | tool_hi | fail_total_med | load1_med | rss_mb_med | host_cpu_s_med | adb_cpu_s_med | dev_cpu_s_med | artifact_kb_med | client_server_rss_mb_med | client_server_cpu_s_med |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| espresso | 100 | 100 | 0 | 0 | 0 (attempt FAILs 0) | 100% | 8.0 | 10.8 | 7.6 | 10.4 | - | 5.9 | 9.9 | 0.00 | 0.00 | 4.17 | 4 | - | - |
| fahis | 100 | 85 | 15 | 0 | 1 (attempt FAILs 15) | 85% | 10.4 | 18.7 | 9.9 | 18.3 | 11.3 | 5.8 | 29.0 | 0.46 | 0.03 | 7.61 | 20 | - | - |
| appium | 100 | 94 | 6 | 0 | 1 (attempt FAILs 6) | 94% | 9.5 | 17.2 | 9.0 | 16.8 | 13.4 | 5.7 | 38.0 | 0.20 | 0.05 | 5.70 | 60 | 161.0 | 0.32 |
| maestro | 100 | 99 | 1 | 0 | 1 (attempt FAILs 1) | 99% | 16.1 | 30.7 | 15.7 | 30.3 | 21.0 | 5.7 | 393.0 | 7.09 | 0.06 | 8.11 | 152 | - | - |

## (c) Helper swaps and load-gate timeouts

| tool | artifact_kb_med_all | artifact_kb_med_fail | helper_swaps |
|---|---|---|---|
| espresso | 4 | - | 0 |
| fahis | 20 | 120 | 97 |
| appium | 62 | 84 | 97 |
| maestro | 152 | 0 | 0 |

Rows with load_gate=timeout: espresso 0, fahis 0, appium 0, maestro 0

## (d) Median total_s per scenario and tool (PASS attempts only; `-` = no PASS; `(k/10)` = PASS count)

| scenario | Espresso | Fahis | Appium | Maestro |
|---|---|---|---|---|
| S01 | 7.2 | 5.2 | 5.3 | 9.0 |
| S02 | 8.0 | 13.6 | 11.1 | 16.5 |
| S03 | 7.8 | 11.4 | 10.1 | 14.6 |
| S04 | 8.4 | 12.3 | 11.4 | 16.4 |
| S05 | 9.9 | 18.7 | 17.2 | 30.6 |
| S06 | 8.8 | 9.7 | 8.1 | 14.1 (9/10) |
| S07 | 10.8 | - (0/10) | 9.5 | 18.3 |
| S08 | 3.1 | 9.4 | 8.6 | 16.3 |
| S09 | 4.0 | 9.9 (5/10) | 8.9 (4/10) | 14.9 |
| S10 | 8.6 | 9.9 | 9.1 | 14.9 |

## (e) Every non-PASS attempt (first-try attempts; fail_check from fail_checks.tsv, `?` = the tool's output names no check)

| iter | scenario | tool | result | fail_step | fail_check | fail_msg (first 120 chars) |
|---|---|---|---|---|---|---|
| 1 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 1 | S09 | fahis | FAIL | s09-5 | S09.5 | WAIT_TIMEOUT exists not satisfied within 7s; last: not_found |
| 2 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 2 | S09 | fahis | FAIL | s09-5 | S09.5 | WAIT_TIMEOUT exists not satisfied within 7s; last: not_found |
| 3 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 3 | S09 | fahis | FAIL | s09-5 | S09.5 | WAIT_TIMEOUT exists not satisfied within 7s; last: not_found |
| 3 | S09 | appium | FAIL | test_s09 | S09.5 | selenium.common.exceptions.TimeoutException: Message: |
| 4 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 5 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 5 | S09 | fahis | FAIL | s09-5 | S09.5 | WAIT_TIMEOUT exists not satisfied within 7s; last: not_found |
| 5 | S09 | appium | FAIL | test_s09 | S09.5 | selenium.common.exceptions.TimeoutException: Message: |
| 6 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 6 | S09 | appium | FAIL | test_s09 | S09.5 | selenium.common.exceptions.TimeoutException: Message: |
| 7 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 7 | S09 | appium | FAIL | test_s09 | S09.5 | selenium.common.exceptions.TimeoutException: Message: |
| 8 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 9 | S06 | maestro | FAIL | maestro | ? | exit 1:  Maestro Android driver did not start up in time on emulator [ emulator-5584 ] (driver port 49710)  The stack tr |
| 9 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 9 | S09 | appium | FAIL | test_s09 | S09.5 | selenium.common.exceptions.TimeoutException: Message: |
| 10 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 10 | S09 | appium | FAIL | test_s09 | S09.5 | selenium.common.exceptions.TimeoutException: Message: |
| 10 | S09 | fahis | FAIL | s09-5 | S09.5 | WAIT_TIMEOUT exists not satisfied within 7s; last: not_found |

Non-PASS attempts: 22 (Espresso 0, Fahis 15, Appium 6, Maestro 1).

## Full per-scenario table (stats.py)

| tool | test | n | pass | fail | infra | flaky | pass_rate | total_med | total_hi | tool_med | tool_hi | fail_total_med | load1_med | rss_mb_med | host_cpu_s_med | adb_cpu_s_med | dev_cpu_s_med | artifact_kb_med | client_server_rss_mb_med | client_server_cpu_s_med |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| espresso | S01 | 10 | 10 | 0 | 0 | - | 100% | 7.2 | 8.1 | 6.8 | 7.7 | - | 6.0 | 9.9 | 0.00 | 0.00 | 3.32 | 4 | - | - |
| espresso | S02 | 10 | 10 | 0 | 0 | - | 100% | 8.0 | 8.5 | 7.6 | 8.1 | - | 6.9 | 9.9 | 0.00 | 0.00 | 4.01 | 4 | - | - |
| espresso | S03 | 10 | 10 | 0 | 0 | - | 100% | 7.8 | 8.3 | 7.4 | 8.0 | - | 6.2 | 9.9 | 0.00 | 0.00 | 4.06 | 4 | - | - |
| espresso | S04 | 10 | 10 | 0 | 0 | - | 100% | 8.4 | 9.3 | 8.1 | 8.8 | - | 6.5 | 9.9 | 0.00 | 0.00 | 4.30 | 4 | - | - |
| espresso | S05 | 10 | 10 | 0 | 0 | - | 100% | 9.9 | 11.0 | 9.4 | 10.5 | - | 4.9 | 9.9 | 0.00 | 0.01 | 6.09 | 4 | - | - |
| espresso | S06 | 10 | 10 | 0 | 0 | - | 100% | 8.8 | 9.1 | 8.4 | 8.7 | - | 5.5 | 9.9 | 0.00 | 0.00 | 4.54 | 4 | - | - |
| espresso | S07 | 10 | 10 | 0 | 0 | - | 100% | 10.8 | 11.3 | 10.4 | 10.9 | - | 5.4 | 9.9 | 0.00 | 0.00 | 4.17 | 4 | - | - |
| espresso | S08 | 10 | 10 | 0 | 0 | - | 100% | 3.1 | 3.3 | 2.7 | 2.9 | - | 5.7 | 9.9 | 0.00 | 0.00 | 2.92 | 4 | - | - |
| espresso | S09 | 10 | 10 | 0 | 0 | - | 100% | 4.0 | 4.9 | 3.6 | 4.4 | - | 5.9 | 9.9 | 0.00 | 0.00 | 4.19 | 4 | - | - |
| espresso | S10 | 10 | 10 | 0 | 0 | - | 100% | 8.6 | 9.5 | 8.2 | 9.0 | - | 6.4 | 9.9 | 0.00 | 0.00 | 4.37 | 4 | - | - |
| fahis | S01 | 10 | 10 | 0 | 0 | - | 100% | 5.2 | 6.3 | 4.7 | 5.6 | - | 5.9 | 27.6 | 0.40 | 0.02 | 4.58 | 20 | - | - |
| fahis | S02 | 10 | 10 | 0 | 0 | - | 100% | 13.6 | 14.5 | 13.1 | 13.9 | - | 7.0 | 30.2 | 0.52 | 0.04 | 9.60 | 24 | - | - |
| fahis | S03 | 10 | 10 | 0 | 0 | - | 100% | 11.4 | 12.5 | 10.9 | 11.8 | - | 7.3 | 29.0 | 0.46 | 0.03 | 7.80 | 20 | - | - |
| fahis | S04 | 10 | 10 | 0 | 0 | - | 100% | 12.3 | 12.5 | 11.8 | 12.0 | - | 5.9 | 29.4 | 0.47 | 0.03 | 8.32 | 20 | - | - |
| fahis | S05 | 10 | 10 | 0 | 0 | - | 100% | 18.7 | 20.6 | 18.2 | 19.9 | - | 5.4 | 30.9 | 0.47 | 0.03 | 11.11 | 20 | - | - |
| fahis | S06 | 10 | 10 | 0 | 0 | - | 100% | 9.7 | 9.9 | 9.2 | 9.4 | - | 5.0 | 29.0 | 0.44 | 0.03 | 7.01 | 20 | - | - |
| fahis | S07 | 10 | 0 | 10 | 0 | - | 0% | - | - | - | - | 11.1 | 5.4 | - | - | - | - | - | - | - |
| fahis | S08 | 10 | 10 | 0 | 0 | - | 100% | 9.4 | 9.9 | 9.0 | 9.3 | - | 5.9 | 27.9 | 0.44 | 0.04 | 5.11 | 20 | - | - |
| fahis | S09 | 10 | 5 | 5 | 0 | FLAKY | 50% | 9.9 | 10.7 | 9.5 | 10.1 | 15.5 | 5.7 | 28.6 | 0.42 | 0.03 | 6.16 | 20 | - | - |
| fahis | S10 | 10 | 10 | 0 | 0 | - | 100% | 9.9 | 10.7 | 9.5 | 10.0 | - | 5.7 | 29.1 | 0.47 | 0.04 | 7.50 | 24 | - | - |
| appium | S01 | 10 | 10 | 0 | 0 | - | 100% | 5.3 | 6.0 | 4.8 | 5.4 | - | 5.9 | 38.0 | 0.19 | 0.04 | 4.23 | 40 | 161.7 | 0.30 |
| appium | S02 | 10 | 10 | 0 | 0 | - | 100% | 11.1 | 11.9 | 10.6 | 11.4 | - | 6.5 | 38.0 | 0.20 | 0.05 | 6.12 | 66 | 162.1 | 0.34 |
| appium | S03 | 10 | 10 | 0 | 0 | - | 100% | 10.1 | 10.6 | 9.6 | 10.1 | - | 6.6 | 38.1 | 0.21 | 0.05 | 5.81 | 56 | 162.0 | 0.32 |
| appium | S04 | 10 | 10 | 0 | 0 | - | 100% | 11.4 | 11.9 | 10.9 | 11.4 | - | 5.5 | 38.0 | 0.20 | 0.05 | 6.33 | 52 | 160.2 | 0.33 |
| appium | S05 | 10 | 10 | 0 | 0 | - | 100% | 17.2 | 17.5 | 16.8 | 17.0 | - | 5.9 | 38.0 | 0.20 | 0.05 | 8.34 | 64 | 156.4 | 0.32 |
| appium | S06 | 10 | 10 | 0 | 0 | - | 100% | 8.1 | 8.3 | 7.6 | 7.8 | - | 5.1 | 38.1 | 0.20 | 0.05 | 5.70 | 60 | 161.4 | 0.33 |
| appium | S07 | 10 | 10 | 0 | 0 | - | 100% | 9.5 | 9.5 | 9.0 | 9.1 | - | 5.0 | 38.2 | 0.19 | 0.05 | 4.90 | 48 | 161.6 | 0.32 |
| appium | S08 | 10 | 10 | 0 | 0 | - | 100% | 8.6 | 9.3 | 8.2 | 8.7 | - | 5.6 | 38.0 | 0.20 | 0.05 | 3.69 | 68 | 161.5 | 0.33 |
| appium | S09 | 10 | 4 | 6 | 0 | FLAKY | 40% | 8.9 | 9.6 | 8.4 | 9.0 | 13.4 | 5.9 | 38.0 | 0.20 | 0.05 | 5.17 | 64 | 161.8 | 0.34 |
| appium | S10 | 10 | 10 | 0 | 0 | - | 100% | 9.1 | 10.5 | 8.6 | 10.0 | - | 6.5 | 38.0 | 0.21 | 0.05 | 5.45 | 72 | 160.9 | 0.33 |
| maestro | S01 | 10 | 10 | 0 | 0 | - | 100% | 9.0 | 10.0 | 8.6 | 9.5 | - | 6.2 | 381.0 | 6.91 | 0.05 | 5.62 | 86 | - | - |
| maestro | S02 | 10 | 10 | 0 | 0 | - | 100% | 16.5 | 19.2 | 16.1 | 18.7 | - | 5.9 | 393.6 | 7.41 | 0.06 | 8.28 | 152 | - | - |
| maestro | S03 | 10 | 10 | 0 | 0 | - | 100% | 14.6 | 16.7 | 14.2 | 16.3 | - | 5.9 | 397.9 | 7.05 | 0.06 | 8.02 | 136 | - | - |
| maestro | S04 | 10 | 10 | 0 | 0 | - | 100% | 16.4 | 19.1 | 16.0 | 18.6 | - | 6.8 | 390.5 | 7.25 | 0.06 | 8.69 | 144 | - | - |
| maestro | S05 | 10 | 10 | 0 | 0 | - | 100% | 30.6 | 37.2 | 30.2 | 36.8 | - | 6.2 | 396.9 | 7.56 | 0.08 | 13.54 | 172 | - | - |
| maestro | S06 | 10 | 9 | 1 | 0 | FLAKY | 90% | 14.1 | 14.9 | 13.7 | 14.4 | 21.0 | 5.1 | 406.5 | 7.03 | 0.05 | 8.11 | 180 | - | - |
| maestro | S07 | 10 | 10 | 0 | 0 | - | 100% | 18.3 | 19.4 | 17.9 | 19.0 | - | 5.4 | 385.1 | 7.45 | 0.10 | 9.07 | 212 | - | - |
| maestro | S08 | 10 | 10 | 0 | 0 | - | 100% | 16.3 | 19.4 | 15.9 | 18.9 | - | 5.3 | 387.2 | 6.69 | 0.06 | 6.14 | 156 | - | - |
| maestro | S09 | 10 | 10 | 0 | 0 | - | 100% | 14.9 | 15.1 | 14.5 | 14.7 | - | 5.6 | 364.3 | 6.70 | 0.06 | 6.04 | 152 | - | - |
| maestro | S10 | 10 | 10 | 0 | 0 | - | 100% | 14.9 | 16.6 | 14.5 | 16.1 | - | 6.3 | 393.2 | 7.06 | 0.07 | 7.64 | 130 | - | - |
