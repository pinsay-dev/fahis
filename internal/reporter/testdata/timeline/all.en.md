# Fahis run run_20261203T100000Z_abcd
0 passed · 1 failed · 0 flaky · 0 infrastructure error · 0 skipped (9s)

| Test | Result | Duration |
|---|---|---|
| all | failed | 1.5s |

## all
Step s4: assert — title is not visible

## Before the failure: all (Attempt 1)

Keys sent: 8; not confirmed: 1

- Page errors: 3; console lines: 10
- Page times are exact to ±2 ms.
- The browser keeps only its last lines (about 1,000, fewer when they are long); older ones, errors included, may be missing.

Fahis masked what it knows to be private. It cannot recognise every name, token or encoded value: read these lines before you share them.

```text
15:04:04.704  -1.500 s    console, error: Boom at main (main.js:12:3)
15:04:04.804  -1.400 s    console, warning: careful
15:04:04.904  -1.300 s    console, info: info line
15:04:05.004  -1.200 s    console, log: log line (shortened)
15:04:05.104  -1.100 s    console, debug: debug line
15:04:05.204  -1.000 s    console, trace: unknown level
15:04:05.304  -0.900 s    uncaught error: Uncaught TypeError: x is undefined at run (page.js:4:9)
15:04:05.404  -0.800 s    unhandled promise rejection: Unhandled rejection: nope
15:04:05.504  -0.700 s    browser message, warning: Resource blocked
15:04:05.604  -0.600 s    console, debug: unknown source
```

"Sent" means that Fahis sent the key and the browser or device replied. Whether the page or app received or handled it is unknown.
