# Fahis run run_20261203T100000Z_abcd
0 passed · 1 failed · 0 flaky · 0 infrastructure error · 0 skipped (9s)

| Test | Result | Duration |
|---|---|---|
| twice | failed | 1.5s |

## twice
Step m1: measure_response — step m1: RIGHT: median 120.5 ms, then 131.0 ms; the limit is 100 ms

## Response time — twice · m1

- Browser: Chrome/63.0.3239.0
- Limit: 100 ms
- CPU slowdown: asked 4x, measured 3.9x

| Round | Key | Median | Fastest to slowest | Middle 80% | No response |
|---|---|---|---|---|---|
| 1 | RIGHT | 120.5 ms | 110.0–140.2 ms | 111.0–135.0 ms | 0 of 5 |

| Round | Key | Median | Fastest to slowest | Middle 80% | No response |
|---|---|---|---|---|---|
| 2 | RIGHT | 131.0 ms | 120.0–150.0 ms | 121.0–148.0 ms | 0 of 5 |

Measured in a desktop browser. Use it to compare builds; it is not the TV's speed.
