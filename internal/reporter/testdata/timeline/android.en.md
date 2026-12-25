# Fahis run run_20261203T100000Z_abcd
0 passed · 1 failed · 0 flaky · 0 infrastructure error · 0 skipped (9s)

| Test | Result | Duration |
|---|---|---|
| phone | failed | 1.5s |

## phone
Step s4: assert — title is not visible

## Before the failure: phone (Attempt 1)

Keys sent: 4; not confirmed: 1

```text
15:04:03.800  -2.404 s  s1  step started: press_dpad
15:04:03.900  -2.304 s  s1  key sent: RIGHT ×3, the device replied in 12 ms
15:04:04.500  -1.704 s  s2  text sent (not shown), the device replied in 7 ms
15:04:04.700  -1.504 s  s2b  erase sent, the device replied in under 1 ms
15:04:05.000  -1.204 s  s3  key sent: SELECT, the device replied in 5 ms
15:04:05.300  -0.904 s  s3  key LEFT: not confirmed
15:04:05.500  -0.704 s  speed  measure_response: RIGHT, SELECT, 10 measured presses
15:04:05.700  -0.504 s  speed2  measure_response: UP
15:04:06.000  -0.204 s  s4  step started: assert
```

"Sent" means that Fahis sent the key and the browser or device replied. Whether the page or app received or handled it is unknown.
