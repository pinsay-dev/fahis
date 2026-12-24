# Evidence: a response-time limit, repeated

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
| 6, 7 | 10 each | `ms` = limit + 40 | 10 fail with `ASSERTION_FAILED`, both medians over the limit |

Each part starts a new browser with its own temporary profile, stopped when the part ends. A part does not start when
the 1-minute load average is above 8.

## Run 2026-12-24, task/fahis-response-time at de1c8f0

- Browsers: Google Chrome 159.0.8154.113, headless; Chromium 63.0.3239.0, headless, in a Linux x86_64 container under
  emulation ([tizen-browser-chromium63.md](tizen-browser-chromium63.md)).
- Machine: macOS 27.2.1 arm64, Apple M5 Pro. One browser at a time, no CPU slowdown.

```sh
go build -o /tmp/fahis ./cmd/fahis
for part in 0 1 2 3 4 5 6 7; do
  sh qualification/tv-speed/run.sh chrome "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" $part /tmp/fahis /tmp/tv-speed || break
done
# the same with the label chromium63 and the browser qualification/tizen-browser-chromium63/chrome63-wrapper.sh
```

| | Chrome 159 | Chromium 63 |
|---|---|---|
| Medians of the 3 runs without a limit | 30.7, 30.7, 30.9 ms | 31.9, 31.6, 31.5 ms |
| Limit from the rule | 50 ms | 50 ms |
| Unchanged page: passed | 50 of 50; part 3 was run twice, see below | 50 of 50 |
| Unchanged page: failed on the limit | 0 | 0 |
| Unchanged page: lowest and highest median | 30.4, 31.1 ms | 31.8, 32.6 ms |
| Unchanged page: runs that needed a second round | 0 | 0 |
| Slowed page (90 ms of work): failed with `ASSERTION_FAILED` | 20 of 20 | 20 of 20 |
| Slowed page: lowest and highest median, both rounds | 90.5, 90.8 ms | 91.5, 92.2 ms |
| 1-minute load average before the runs | 1.1 to 10.1 | 0.6 to 4.0 |

**Part 3 on Chrome 159 was run twice.** In the first try, runs 1 to 5 passed (medians 30.5 to 30.7 ms) and the browser
died during run 6: `DRIVER_ERROR`, "CDP connection failed" (exit code 4). Runs 7 to 10 use the same browser and ended with
"the DevTools endpoint does not answer" (exit code 3). In the same second another Chrome on the machine exited and helper
processes of other apps started anew, so something outside the test probably ended them; which program did it was not
found. Fahis reported an infrastructure error, not a slow page. With 5 runs not measured, the whole part was repeated
once, about an hour and a half later, with the same limit and the same Fahis code: 10 of 10 passed (medians 30.5 to
30.8 ms). It had been decided beforehand that the second try would stand, whatever it gave. The table holds the second
try; counting both, 60 runs were started on the unchanged page, 55 were measured, and all 55 passed.

## Limits

- The unchanged medians stayed at least 17 ms under the limit, because the rule never goes under 50 ms. A page with a
  larger median gets a margin of 17 ms or 20%; that was not repeated here.
- One key, one kind of work (script that blocks the page) and no `cpuSlowdown`. The slowed page is 40 ms over the limit;
  a page just over it was not tried.
- The load average was read before each run. Runs beside heavy work on the same machine were not tried on purpose.
