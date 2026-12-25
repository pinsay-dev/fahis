# Fahis run run_20261203T100000Z_abcd
0 passed · 1 failed · 0 flaky · 0 infrastructure error · 0 skipped (9s)

| Test | Result | Duration |
|---|---|---|
| failed_refused | failed | 1.5s |

## failed_refused
Step s4: assert — title is not visible

## Before the failure: failed_refused (Attempt 1)

Keys sent: 8; not confirmed: 1

- The console could not be read: the browser refused a second connection to the page.

```text
15:04:05.904  -0.300 s  s3  key sent: SELECT, the browser replied in 5 ms
```

"Sent" means that Fahis sent the key and the browser or device replied. Whether the page or app received or handled it is unknown.
