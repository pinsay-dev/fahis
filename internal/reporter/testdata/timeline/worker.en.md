# Fahis run run_20261203T100000Z_abcd
0 passed · 1 failed · 0 flaky · 0 infrastructure error · 0 skipped (9s)

| Test | Result | Duration |
|---|---|---|
| worker | failed | 1.5s |

## worker
Step s3: assert — title is not visible

## Before the failure: worker (Attempt 1)

Sent keys are not available on a worker target.

```text
15:04:04.700  -1.504 s  s2  step started: assert
15:04:06.000  -0.204 s  s3  step started: assert
```

"Sent" means that Fahis sent the key and the browser or device replied. Whether the page or app received or handled it is unknown.
