# Fahis run run_20261203T100000Z_abcd
0 passed · 1 failed · 0 flaky · 0 infrastructure error · 0 skipped (9s)

| Test | Result | Duration |
|---|---|---|
| off | failed | 1.5s |

## off
Step s4: assert — title is not visible

## Before the failure: off (Attempt 1)

Keys sent: 1; not confirmed: 0

- The page's console is not recorded. To record it after a failure, set "privacy": {"failureConsole": "errors"} in fahis.config.json.

```text
15:04:05.704  -0.500 s  s1  step started: press_dpad
15:04:05.904  -0.300 s  s1  key sent: RIGHT, the browser replied in 5 ms
15:04:06.000  -0.204 s  s4  step started: assert
```

"Sent" means that Fahis sent the key and the browser or device replied. Whether the page or app received or handled it is unknown.
