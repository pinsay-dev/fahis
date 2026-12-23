# Evidence: the response-time limit does not fail at random

## What it shows

A limit chosen by the rule in `docs/en/yaml-tests.md` § Choosing a limit, repeated 50 times on an unchanged page and
20 times on a page whose key work takes limit + 40 ms instead of 30 ms.

## What it does not show

No television; one demo page, one Mac; the limit belongs to the browser and machine it was measured on.

## The page and the test

The page is `examples/tv-speed` (a static page opened by `file://`), unchanged with `mode=work&ms=30&spin=1`; the
slowed page runs the same mode with `ms` = limit + 40. Each run measures response with
`measure_response: {keys: [RIGHT], presses: 10, in: {resourceId: grid}, limitMs: <limit>}`

| Part | Runs | Page | Expected |
|---|---|---|---|
| 0 | 3, no limit | unchanged | saves `<label>-limit`: M = the median of the 3 medians; limit = the larger of M + 17 and M x 1.2, rounded up, at least 50 |
| 1 to 5 | 10 each | unchanged | 10 pass |
| 6, 7 | 10 each | `ms` = limit + 40 | 10 fail with `ASSERTION_FAILED` |

Each part starts a new browser with its own temporary profile, stopped when the part ends. A part does not start when
the 1-minute load average is above 8.

## Run TO BE FILLED BY THE LEAD

- Browsers and versions: `TO BE FILLED BY THE LEAD`
- Commit: `TO BE FILLED BY THE LEAD`
- Machine: `TO BE FILLED BY THE LEAD`

```sh
go build -o /tmp/fahis ./cmd/fahis
for part in 0 1 2 3 4 5 6 7; do
  sh qualification/tv-speed/run.sh chrome "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" $part /tmp/fahis /tmp/tv-speed || break
done
# the same with the label chromium63 and qualification/tizen-browser-chromium63/chrome63-wrapper.sh
```

| Browser | Median without a limit | Limit | Unchanged runs that passed | Slowed runs that failed | Runs that needed a second round | Load average |
|---|---|---|---|---|---|---|
| Google Chrome, headless | TO BE FILLED BY THE LEAD | TO BE FILLED BY THE LEAD | TO BE FILLED BY THE LEAD | TO BE FILLED BY THE LEAD | TO BE FILLED BY THE LEAD | TO BE FILLED BY THE LEAD |
| Chromium 63, headless, in a Linux x86_64 container | TO BE FILLED BY THE LEAD | TO BE FILLED BY THE LEAD | TO BE FILLED BY THE LEAD | TO BE FILLED BY THE LEAD | TO BE FILLED BY THE LEAD | TO BE FILLED BY THE LEAD |

## Limits

`TO BE FILLED BY THE LEAD`
