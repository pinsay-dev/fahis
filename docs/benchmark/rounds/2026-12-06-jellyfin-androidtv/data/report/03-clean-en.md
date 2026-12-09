Seconds are medians over PASS attempts; `total_hi` / `tool_hi` are the maximum over PASS attempts when n < 20 (per scenario) and the nearest-rank p95 otherwise. Every value below is stats.py's own.

## (a) ALL (common PASS), 9 scenarios where all four tools have a PASS

Scenarios used: S01, S02, S03, S04, S05, S06, S08, S09, S10

Scenarios left out because a tool has no PASS in them: S07.

| tool | n | pass | fail | infra | flaky | pass_rate | total_med | total_hi | tool_med | tool_hi | fail_total_med | load1_med | rss_mb_med | host_cpu_s_med | adb_cpu_s_med | dev_cpu_s_med | artifact_kb_med | client_server_rss_mb_med | client_server_cpu_s_med |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| espresso | 90 | 90 | 0 | 0 | 0 (attempt FAILs 0) | 100% | 7.8 | 10.0 | 7.5 | 9.6 | - | 4.8 | 9.9 | 0.00 | 0.00 | 4.07 | 4 | - | - |
| fahis | 90 | 85 | 5 | 0 | 1 (attempt FAILs 5) | 94% | 10.0 | 18.5 | 9.6 | 18.0 | 15.4 | 4.9 | 29.1 | 0.46 | 0.03 | 7.44 | 20 | - | - |
| appium | 90 | 84 | 6 | 0 | 1 (attempt FAILs 6) | 93% | 9.5 | 17.2 | 9.1 | 16.8 | 13.4 | 4.8 | 38.0 | 0.19 | 0.05 | 5.83 | 64 | 164.9 | 0.31 |
| maestro | 90 | 90 | 0 | 0 | 0 (attempt FAILs 0) | 100% | 15.6 | 30.5 | 15.1 | 30.1 | - | 4.8 | 386.6 | 6.81 | 0.07 | 7.87 | 148 | - | - |

## (b) Overall per tool, all 10 scenarios (first-try attempts)

| tool | n | pass | fail | infra | flaky | pass_rate | total_med | total_hi | tool_med | tool_hi | fail_total_med | load1_med | rss_mb_med | host_cpu_s_med | adb_cpu_s_med | dev_cpu_s_med | artifact_kb_med | client_server_rss_mb_med | client_server_cpu_s_med |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| espresso | 100 | 100 | 0 | 0 | 0 (attempt FAILs 0) | 100% | 8.0 | 10.9 | 7.6 | 10.6 | - | 4.9 | 9.9 | 0.00 | 0.00 | 4.11 | 4 | - | - |
| fahis | 100 | 85 | 15 | 0 | 1 (attempt FAILs 15) | 85% | 10.0 | 18.5 | 9.6 | 18.0 | 11.5 | 4.9 | 29.1 | 0.46 | 0.03 | 7.44 | 20 | - | - |
| appium | 100 | 94 | 6 | 0 | 1 (attempt FAILs 6) | 94% | 9.8 | 17.2 | 9.3 | 16.8 | 13.4 | 4.9 | 38.0 | 0.19 | 0.05 | 5.75 | 60 | 165.0 | 0.31 |
| maestro | 100 | 100 | 0 | 0 | 0 (attempt FAILs 0) | 100% | 15.9 | 30.4 | 15.6 | 30.1 | - | 4.8 | 386.6 | 6.85 | 0.07 | 8.02 | 152 | - | - |

## (c) Helper swaps and load-gate timeouts

| tool | artifact_kb_med_all | artifact_kb_med_fail | helper_swaps |
|---|---|---|---|
| espresso | 4 | - | 0 |
| fahis | 20 | 124 | 98 |
| appium | 62 | 80 | 97 |
| maestro | 152 | - | 0 |

Rows with load_gate=timeout: espresso 0, fahis 0, appium 0, maestro 0

## (d) Median total_s per scenario and tool (PASS attempts only; `-` = no PASS; `(k/10)` = PASS count)

| scenario | Espresso | Fahis | Appium | Maestro |
|---|---|---|---|---|
| S01 | 7.2 | 5.0 | 5.2 | 8.9 |
| S02 | 7.8 | 13.5 | 11.0 | 16.4 |
| S03 | 8.0 | 11.3 | 10.0 | 14.7 |
| S04 | 8.4 | 12.3 | 11.2 | 16.5 |
| S05 | 10.0 | 18.5 | 17.2 | 30.4 |
| S06 | 8.6 | 10.0 | 8.8 | 14.8 |
| S07 | 10.9 | - (0/10) | 10.1 | 19.4 |
| S08 | 3.2 | 9.4 | 8.5 | 16.4 |
| S09 | 3.9 | 9.7 (5/10) | 8.7 (4/10) | 14.6 |
| S10 | 8.5 | 9.8 | 9.5 | 15.4 |

## (e) Every non-PASS attempt (first-try attempts; fail_check from fail_checks.tsv, `?` = the tool's output names no check)

| iter | scenario | tool | result | fail_step | fail_check | fail_msg (first 120 chars) |
|---|---|---|---|---|---|---|
| 1 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 1 | S09 | fahis | FAIL | s09-5 | S09.5 | WAIT_TIMEOUT exists not satisfied within 7s; last: not_found |
| 2 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 2 | S09 | appium | FAIL | test_s09 | S09.5 | selenium.common.exceptions.TimeoutException: Message: |
| 2 | S09 | fahis | FAIL | s09-5 | S09.5 | WAIT_TIMEOUT exists not satisfied within 7s; last: not_found |
| 3 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 3 | S09 | appium | FAIL | test_s09 | S09.5 | selenium.common.exceptions.TimeoutException: Message: |
| 4 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 4 | S09 | appium | FAIL | test_s09 | S09.5 | selenium.common.exceptions.TimeoutException: Message: |
| 5 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 5 | S09 | fahis | FAIL | s09-5 | S09.5 | WAIT_TIMEOUT exists not satisfied within 7s; last: not_found |
| 6 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 7 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 7 | S09 | appium | FAIL | test_s09 | S09.5 | selenium.common.exceptions.TimeoutException: Message: |
| 8 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 8 | S09 | appium | FAIL | test_s09 | S09.5 | selenium.common.exceptions.TimeoutException: Message: |
| 9 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 9 | S09 | fahis | FAIL | s09-5 | S09.5 | WAIT_TIMEOUT exists not satisfied within 7s; last: not_found |
| 10 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 10 | S09 | appium | FAIL | test_s09 | S09.5 | selenium.common.exceptions.TimeoutException: Message: |
| 10 | S09 | fahis | FAIL | s09-5 | S09.5 | WAIT_TIMEOUT exists not satisfied within 7s; last: not_found |

Non-PASS attempts: 21 (Espresso 0, Fahis 15, Appium 6, Maestro 0).

## Full per-scenario table (stats.py)

| tool | test | n | pass | fail | infra | flaky | pass_rate | total_med | total_hi | tool_med | tool_hi | fail_total_med | load1_med | rss_mb_med | host_cpu_s_med | adb_cpu_s_med | dev_cpu_s_med | artifact_kb_med | client_server_rss_mb_med | client_server_cpu_s_med |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| espresso | S01 | 10 | 10 | 0 | 0 | - | 100% | 7.2 | 7.5 | 6.8 | 7.1 | - | 4.5 | 9.9 | 0.00 | 0.00 | 3.23 | 4 | - | - |
| espresso | S02 | 10 | 10 | 0 | 0 | - | 100% | 7.8 | 8.3 | 7.5 | 7.9 | - | 5.3 | 9.9 | 0.00 | 0.00 | 3.76 | 4 | - | - |
| espresso | S03 | 10 | 10 | 0 | 0 | - | 100% | 8.0 | 8.5 | 7.5 | 8.1 | - | 4.7 | 9.9 | 0.00 | 0.00 | 3.97 | 4 | - | - |
| espresso | S04 | 10 | 10 | 0 | 0 | - | 100% | 8.4 | 9.0 | 8.1 | 8.6 | - | 4.3 | 9.9 | 0.00 | 0.00 | 4.29 | 4 | - | - |
| espresso | S05 | 10 | 10 | 0 | 0 | - | 100% | 10.0 | 10.2 | 9.6 | 9.8 | - | 4.1 | 9.9 | 0.00 | 0.01 | 5.97 | 4 | - | - |
| espresso | S06 | 10 | 10 | 0 | 0 | - | 100% | 8.6 | 9.0 | 8.2 | 8.6 | - | 5.1 | 9.9 | 0.00 | 0.00 | 4.48 | 4 | - | - |
| espresso | S07 | 10 | 10 | 0 | 0 | - | 100% | 10.9 | 11.3 | 10.6 | 10.9 | - | 5.6 | 9.9 | 0.00 | 0.00 | 4.29 | 4 | - | - |
| espresso | S08 | 10 | 10 | 0 | 0 | - | 100% | 3.2 | 3.6 | 2.8 | 3.3 | - | 5.4 | 9.9 | 0.00 | 0.00 | 2.93 | 4 | - | - |
| espresso | S09 | 10 | 10 | 0 | 0 | - | 100% | 3.9 | 4.0 | 3.5 | 3.6 | - | 5.2 | 9.9 | 0.00 | 0.00 | 4.06 | 4 | - | - |
| espresso | S10 | 10 | 10 | 0 | 0 | - | 100% | 8.5 | 9.0 | 8.1 | 8.6 | - | 4.7 | 9.9 | 0.00 | 0.00 | 4.21 | 4 | - | - |
| fahis | S01 | 10 | 10 | 0 | 0 | - | 100% | 5.0 | 5.1 | 4.5 | 4.6 | - | 4.5 | 27.6 | 0.39 | 0.02 | 4.50 | 20 | - | - |
| fahis | S02 | 10 | 10 | 0 | 0 | - | 100% | 13.5 | 13.6 | 13.0 | 13.2 | - | 4.9 | 30.3 | 0.51 | 0.04 | 9.48 | 24 | - | - |
| fahis | S03 | 10 | 10 | 0 | 0 | - | 100% | 11.3 | 11.6 | 10.9 | 11.2 | - | 4.8 | 29.2 | 0.45 | 0.03 | 7.54 | 20 | - | - |
| fahis | S04 | 10 | 10 | 0 | 0 | - | 100% | 12.3 | 12.5 | 11.8 | 12.1 | - | 4.2 | 29.2 | 0.46 | 0.03 | 8.31 | 20 | - | - |
| fahis | S05 | 10 | 10 | 0 | 0 | - | 100% | 18.5 | 18.9 | 18.0 | 18.4 | - | 4.7 | 30.9 | 0.46 | 0.03 | 10.79 | 20 | - | - |
| fahis | S06 | 10 | 10 | 0 | 0 | - | 100% | 10.0 | 10.1 | 9.5 | 9.6 | - | 4.4 | 29.1 | 0.45 | 0.03 | 7.41 | 20 | - | - |
| fahis | S07 | 10 | 0 | 10 | 0 | - | 0% | - | - | - | - | 11.4 | 4.7 | - | - | - | - | - | - | - |
| fahis | S08 | 10 | 10 | 0 | 0 | - | 100% | 9.4 | 9.5 | 8.9 | 9.0 | - | 5.4 | 28.0 | 0.43 | 0.04 | 5.08 | 20 | - | - |
| fahis | S09 | 10 | 5 | 5 | 0 | FLAKY | 50% | 9.7 | 9.7 | 9.2 | 9.3 | 15.4 | 5.6 | 28.4 | 0.42 | 0.03 | 5.99 | 20 | - | - |
| fahis | S10 | 10 | 10 | 0 | 0 | - | 100% | 9.8 | 10.0 | 9.3 | 9.5 | - | 4.8 | 29.1 | 0.47 | 0.04 | 7.38 | 24 | - | - |
| appium | S01 | 10 | 10 | 0 | 0 | - | 100% | 5.2 | 5.2 | 4.8 | 4.9 | - | 5.0 | 37.9 | 0.18 | 0.04 | 4.23 | 40 | 165.9 | 0.27 |
| appium | S02 | 10 | 10 | 0 | 0 | - | 100% | 11.0 | 11.2 | 10.6 | 10.8 | - | 5.1 | 38.0 | 0.20 | 0.04 | 6.08 | 64 | 165.3 | 0.33 |
| appium | S03 | 10 | 10 | 0 | 0 | - | 100% | 10.0 | 10.1 | 9.5 | 9.7 | - | 4.8 | 38.0 | 0.19 | 0.04 | 5.85 | 54 | 164.9 | 0.29 |
| appium | S04 | 10 | 10 | 0 | 0 | - | 100% | 11.2 | 11.3 | 10.8 | 10.8 | - | 4.7 | 38.0 | 0.19 | 0.05 | 6.08 | 52 | 165.5 | 0.31 |
| appium | S05 | 10 | 10 | 0 | 0 | - | 100% | 17.2 | 17.3 | 16.8 | 16.9 | - | 4.7 | 38.0 | 0.19 | 0.05 | 8.54 | 64 | 160.8 | 0.32 |
| appium | S06 | 10 | 10 | 0 | 0 | - | 100% | 8.8 | 8.8 | 8.3 | 8.4 | - | 4.2 | 38.2 | 0.19 | 0.05 | 5.83 | 60 | 165.7 | 0.32 |
| appium | S07 | 10 | 10 | 0 | 0 | - | 100% | 10.1 | 10.4 | 9.7 | 9.9 | - | 5.2 | 38.0 | 0.19 | 0.04 | 5.05 | 48 | 165.6 | 0.32 |
| appium | S08 | 10 | 10 | 0 | 0 | - | 100% | 8.5 | 9.2 | 8.1 | 8.5 | - | 5.4 | 38.0 | 0.20 | 0.05 | 3.70 | 68 | 164.9 | 0.34 |
| appium | S09 | 10 | 4 | 6 | 0 | FLAKY | 40% | 8.7 | 8.8 | 8.3 | 8.4 | 13.4 | 4.9 | 37.9 | 0.19 | 0.04 | 4.88 | 64 | 165.3 | 0.30 |
| appium | S10 | 10 | 10 | 0 | 0 | - | 100% | 9.5 | 9.6 | 9.1 | 9.2 | - | 4.8 | 38.0 | 0.20 | 0.05 | 5.48 | 72 | 165.2 | 0.33 |
| maestro | S01 | 10 | 10 | 0 | 0 | - | 100% | 8.9 | 9.1 | 8.5 | 8.7 | - | 4.8 | 381.4 | 6.42 | 0.05 | 5.67 | 84 | - | - |
| maestro | S02 | 10 | 10 | 0 | 0 | - | 100% | 16.4 | 17.7 | 16.1 | 17.3 | - | 4.9 | 382.8 | 7.14 | 0.07 | 8.30 | 152 | - | - |
| maestro | S03 | 10 | 10 | 0 | 0 | - | 100% | 14.7 | 16.2 | 14.3 | 15.8 | - | 4.7 | 393.1 | 6.83 | 0.07 | 7.78 | 136 | - | - |
| maestro | S04 | 10 | 10 | 0 | 0 | - | 100% | 16.5 | 18.2 | 16.0 | 17.7 | - | 4.5 | 387.4 | 7.03 | 0.07 | 8.78 | 144 | - | - |
| maestro | S05 | 10 | 10 | 0 | 0 | - | 100% | 30.4 | 31.9 | 30.1 | 31.5 | - | 4.4 | 400.6 | 7.29 | 0.08 | 13.64 | 172 | - | - |
| maestro | S06 | 10 | 10 | 0 | 0 | - | 100% | 14.8 | 16.0 | 14.4 | 15.6 | - | 5.2 | 384.5 | 6.88 | 0.06 | 8.32 | 178 | - | - |
| maestro | S07 | 10 | 10 | 0 | 0 | - | 100% | 19.4 | 21.7 | 19.0 | 21.0 | - | 5.3 | 380.1 | 7.41 | 0.10 | 9.45 | 212 | - | - |
| maestro | S08 | 10 | 10 | 0 | 0 | - | 100% | 16.4 | 16.8 | 16.1 | 16.4 | - | 5.3 | 367.8 | 6.58 | 0.07 | 6.21 | 156 | - | - |
| maestro | S09 | 10 | 10 | 0 | 0 | - | 100% | 14.6 | 15.8 | 14.2 | 15.4 | - | 4.8 | 370.0 | 6.72 | 0.05 | 5.98 | 148 | - | - |
| maestro | S10 | 10 | 10 | 0 | 0 | - | 100% | 15.4 | 16.0 | 14.9 | 15.6 | - | 4.8 | 397.4 | 6.92 | 0.08 | 7.68 | 140 | - | - |
