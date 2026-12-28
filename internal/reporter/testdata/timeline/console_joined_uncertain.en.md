# Fahis run run_20261203T100000Z_abcd
0 passed · 1 failed · 0 flaky · 0 infrastructure error · 0 skipped (9s)

| Test | Result | Duration |
|---|---|---|
| joined_uncertain | failed | 1.5s |

## joined_uncertain
Step s4: assert — title is not visible

## Before the failure: joined_uncertain (Attempt 1)

Keys sent: 1; not confirmed: 0

- Page errors: 3; console lines: 3
- Page times are exact to ±2 ms.
- "Order uncertain" means that the line may have come before or after the key next to it.
- The browser keeps only its last lines (about 1,000, fewer when they are long); older ones, errors included, may be missing.

Fahis masked what it knows to be private. It cannot recognise every name, token or encoded value: read these lines before you share them.

```text
15:04:05.004  -1.200 s  s3  key sent: LEFT, the browser replied in 5 ms (order uncertain)
15:04:05.904  -0.300 s    console, error: retry failed (×3, last at 15:04:06.104, 0.100 s before the failure) (order uncertain)
```

"Sent" means that Fahis sent the key and the browser or device replied. Whether the page or app received or handled it is unknown.
