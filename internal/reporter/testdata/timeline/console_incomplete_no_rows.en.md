# Fahis run run_20261203T100000Z_abcd
0 passed · 1 failed · 0 flaky · 0 infrastructure error · 0 skipped (9s)

| Test | Result | Duration |
|---|---|---|
| incomplete_no_rows | failed | 1.5s |

## incomplete_no_rows
Step s4: assert — title is not visible

## Before the failure: incomplete_no_rows (Attempt 1)

Keys sent: 1; not confirmed: 0

- Page errors: 0; console lines: 0
- Not every line could be masked in time: counts and first times may be incomplete.
- The browser holds no console messages from this test.
- The browser keeps only its last lines (about 1,000, fewer when they are long); older ones, errors included, may be missing.

```text
15:04:05.704  -0.500 s  s1  step started: press_dpad
15:04:05.904  -0.300 s  s1  key sent: RIGHT, the browser replied in 5 ms
15:04:06.000  -0.204 s  s4  step started: assert
```

"Sent" means that Fahis sent the key and the browser or device replied. Whether the page or app received or handled it is unknown.
