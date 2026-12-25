---
topic: reports
title: Reports
---

# Reports

Every run writes its results in one or more report formats. The JSON report is the canonical record. JUnit XML and an offline HTML page are views of the same record. 

## Formats

| Format | File in the run directory | Use |
|---|---|---|
| `json` | `run.json` | The canonical record. It holds the run, its tests, attempts, steps, scheduling and repair fields. Other formats are rendered from it. |
| `junit` | `junit.xml` | For CI systems that read JUnit XML. |
| `html` | `report.html` | A single offline page for people to read. |
| `md` | `report.md` | A short Markdown summary: the counts, a table of tests, and each failure with its step and screenshot link. Paste it into a message or an issue. |

The run directory is `<output>/<runId>/`, where `<output>` defaults to `.fahis/runs`.

## Writing reports from a run

```
fahis run tests/
fahis run tests/ --report json,junit,html,md
```

The default is `json,junit,html`: the HTML page is written with every run, and the command prints its path (`report: .fahis/runs/<runId>/report.html`). Add `md` to write `report.md` too; the command then prints `summary: <path>`. Send the tester `report.html`: it is one file with the failure screenshots inside. Reports are written once: an existing report file is refused and nothing is overwritten. Run records are immutable.

`--report` chooses which reports are written next to `run.json`; `run.json` itself (`.fahis/runs/<runId>/run.json`, its path is on the summary line) is always written, even with `--report html`. `--report` does not switch the terminal between text and JSON: the terminal shows the text summary (with the `report:` or `summary:` line above when `html` or `md` is chosen). To get the JSON on standard output, use `fahis run tests/ --json`: it prints the same record as `run.json` instead of the text summary.

## Rendering a report later

```
fahis report RUN_ID --format html --out report.html
```

- `--format` is `html`, `md`, `json` or `junit`. The default is `html`.
- `--out` is required, and the output file is never overwritten.
- `--output DIR` sets the runs directory.
- `--open` is not available yet. It returns `UNAVAILABLE_FEATURE` (exit code `3`).

An unknown format is refused with `INVALID_INPUT`.

## Language and direction

The HTML page and the Markdown summary are available in Arabic and English. The language comes from the global `--lang` flag, then from the configuration, then from the default `ar`. The Arabic page is right-to-left (`dir="rtl"`). The English page is left-to-right. In the Arabic page the values shown to people (a test's result, an outcome, a repair status, the privacy setting, `none`, `confirmed`, `off` and the like) are in Arabic too. Machine fields, identifiers and error codes stay in English in every format.

## Response time and layers

Measured in a browser on a computer, not on a TV. The numbers compare two builds of your app; they are not the TV's speed.

A `measure_response` or `measure_layers` step ([Measuring speed on TV web](yaml-tests.md#measuring-speed-on-tv-web)) adds a block to the step in `run.json` (`response`, `layers`) and shows it in a row of its own under the step in HTML, and in a section of its own at the end of the Markdown report. Other steps and tests are unchanged.

- Response time: the browser, the watched element (`in`), the presses, the limit, and the CPU slowdown asked and measured. For each key of each round: the median, the fastest to the slowest, the middle 80%, and how many presses had no response.
- A round with any press that had no response shows no times for any key, only the counts: `run.json` leaves the five times out, and HTML and Markdown show `–`.
- Layers: all layers, layers that draw, estimated memory, the maximum, and the 10 largest with their size, the browser's reasons, tag, id and classes. No page text is stored.
- Layer counts belong to the browser version in the report; the report says so.
- JUnit has no table: a failed step's text there holds the message with the medians or the counts, the CPU slowdown asked and measured, and the browser. When the layer list itself could not be read, the text does not name the browser.

## Before the failure

A failed attempt records what Fahis did up to the failed step. An attempt has this evidence when a step failed (including `pass-rule` and `end-check`), also when a retry later passed or the failure was expected (`expect`). It has none when the attempt passed, was cancelled, failed before the first step (`preflight`, `setup`), or failed only in `finally`.

Every row has its time (`at`) and how long before the failure it was (`beforeFailureMs`). The rows are, oldest first:

- step starts: the step's id and operation.
- key commands (`press_dpad`, `press_key`): the step, the key, `repeat` when it is over 1, `confirmed`, and `replyMs` when confirmed. A reply under one millisecond reads `under 1 ms` in the reports.
- a `fill` or `erase_text` as one row, without the text or its length.
- a `measure_response` step as one row: its keys and the number of presses measured. This row and the text row replace the step's own start row.
- a `hide_keyboard` step has only its start row; the key or tap it uses is not listed.

The attempt keeps the last 200 key, text and measure rows and the last 200 step starts. `cut` (`keyRows`, `stepRows`) says how many older rows were left out and is left out itself when nothing was cut. `counts` covers the whole attempt, cut rows included: `keys` adds up the repeats of the confirmed key commands, and `notConfirmed` counts key commands that failed or got no reply (left out when it is 0); the presses of a `measure_response` are in its row only. `keys` is `on` or `unavailable` (a worker target). With `privacy.failureKeys: "off"` the attempt has no `evidence`.

`run.json` holds all of it in `attempts[].evidence`. HTML shows it in a row of its own under the failed step. Markdown has a section at the end for the last attempt with evidence of each test: the counts, the cut lines, and the last 10 rows (with how many rows there are). JUnit prints only the counts, in one line of the failed step's text, or in `system-out` when the failure was expected.

An example from a run of `examples/demo-web` on Chrome 159: a `press_dpad RIGHT`, a `press_dpad LEFT` with `repeat: 2`, then a failing `assert`. The first two `step` rows are not shown here:

```json
"evidence": {
  "stepId": "s3",
  "failedAt": "2026-12-25T00:01:17.856Z",
  "keys": "on",
  "counts": {"keys": 3},
  "rows": [
    {"kind": "key", "at": "2026-12-25T00:01:17.836Z", "beforeFailureMs": 19, "step": "s1", "key": "RIGHT", "confirmed": true, "replyMs": 6},
    {"kind": "key", "at": "2026-12-25T00:01:17.849Z", "beforeFailureMs": 6, "step": "s2", "key": "LEFT", "repeat": 2, "confirmed": true, "replyMs": 1},
    {"kind": "step", "at": "2026-12-25T00:01:17.853Z", "beforeFailureMs": 2, "step": "s3", "op": "assert"}
  ]
}
```

Checked on Chrome 159 and Chromium 63 (browser TV targets) and, with `fill` and `press_key`, on a Galaxy S24 (Android 14) and on iPhone 17 (iOS 26.0 and 27.0) in TestingBot. Not run on a TV. Android TV is covered by unit tests only.

**What it cannot tell**

- "Sent" means that the browser or device replied. Whether the page or app received or handled the key is unknown. With the focus inside an embedded frame, for example, the browser replies and the page's own listener sees nothing. In the iPhone runs above the device replied to `backspace`, and the field kept its text.
- A slow reply can be a sign that the page was busy. On a cloud device the connection adds to it.
- On a worker target the keys are not available.

## Categories

The HTML page groups each test under one or more of eight categories, in this order. A test appears under every category that applies to it.

| Category | Set when |
|---|---|
| `assertion_failure` | An assertion failed, or a wait or assert step timed out. |
| `selector_failure` | A selector did not find a single element (`ELEMENT_NOT_FOUND`, `AMBIGUOUS_SELECTOR`, `STALE_REFERENCE`), or an action timed out. |
| `capability_omission` | A step failed because the platform does not support it (`UNSUPPORTED_CAPABILITY`). |
| `infrastructure_failure` | The test ended with an infrastructure error. |
| `optional_skip` | An optional step or a whole test was skipped. |
| `flaky_pass` | The test passed only after a retry. |
| `unapplied_repair` | A repair was proposed and it was not applied to the test. |
| `baseline_candidate` | A `visual_match` step failed with `BASELINE_NOT_FOUND`, or an artifact of the test has kind `baseline_candidate` (written by `--record-baselines`, also for mismatching and passing steps). |

See [Repair](repair.md) and [Visual Baselines](baselines.md) for the last two.

## Offline and safe by design

The HTML page works without a network connection and does not load anything from the outside:

- It contains no scripts.
- Its Content Security Policy is strict: `default-src 'none'`, and the page's own stylesheet is allowed by its hash only. Images are allowed only as `data:` URLs. Forms and base URLs are not allowed.
- Text from the app, including text that looks like markup, is escaped. It is shown as text.

## Images

Screenshots are shown inline only when the run's privacy policy allows it, that is when `privacy.screenshots` is `masked` or `explicit`. Otherwise the page says `image not shown (privacy policy)`.

An inline image must be a PNG, at most 10 MiB, whose bytes match the SHA-256 recorded for it. An image that fails these checks is shown as `image failed integrity checks and is not shown`. A rendered report that has no image data shows the image as `artifact listed only`.

## Expired artifacts

An artifact older than `privacy.retentionDays` (7 days by default) is expired. The page shows a pruned artifact as `artifact expired and was pruned (retention policy)`; an artifact whose file is missing or cannot be read is shown as unavailable, and the run record itself stays as it was. `fahis cache prune` is what deletes expired files. See [Privacy](privacy.md) for the retention rules.

## See also

- [CLI Reference](cli.md) for the `run` and `report` flags.
- [CI](ci.md) for using JUnit and JSON in a pipeline.
- [Scheduling and Resources](scheduling.md) for the `scheduling` object that each run record holds.
