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
- page loads (browser TV target): rows with `kind` `page_start` (the page started loading) and `page_loaded` (the page finished loading).
- console lines (browser TV target, `privacy.failureConsole`): rows with `kind` `console`, `level`, `source`, the masked `text`, `places` (up to three in the page's code), `shortened` when cut at 500 characters, and `orderUncertain`. A line that came more than once is one row: see below.

The attempt keeps the last 200 key, text and measure rows and the last 200 step starts. `cut` (`keyRows`, `stepRows`) says how many older rows were left out and is left out itself when nothing was cut. `counts` covers the whole attempt, cut rows included: `keys` adds up the repeats of the confirmed key commands, and `notConfirmed` counts key commands that failed or got no reply (left out when it is 0); the presses of a `measure_response` are in its row only. `keys` is `on`, `off` (only the page's console is recorded) or `unavailable` (a worker target). With `privacy.failureKeys: "off"` the attempt has no key, text or measure rows, only the step starts and what the page's console adds; with `privacy.failureConsole` off too it has no `evidence`.

`run.json` holds all of it in `attempts[].evidence`. HTML shows it in a row of its own under the failed step. Markdown has a section at the end for the last attempt with evidence of each test: the counts, the cut lines, and the last 10 rows (with how many rows there are; a joined console row counts by its last line). When errors that repeat push out the last key or text sent, or the first error that began after it (one that also came before the key does not count), those one or two rows come before the 10, and a line says how many rows between them are not shown. JUnit prints only the counts, in one line of the failed step's text, or in `system-out` when the failure was expected.

### The page's console

On a browser TV target, `privacy.failureConsole` adds the page's console to the same timeline after a failed step. It is read only after the failure, on a second connection to the page, so a passing test and its speed are unchanged, and a failed attempt takes at most 2 seconds longer. A line logged after the failure is not shown, except within the measured clock error (usually 1 or 2 ms), where before and after cannot be told apart.

`privacy.failureConsole` is `off` (default), `errors` or `all`. `errors` keeps only error lines: `console.error`, `assert`, uncaught errors, unhandled promise rejections and the browser's own error lines. `all` keeps every level: error, warning, info, log and debug. The attempt keeps the last 100 rows and up to 20 older error rows; the rest are counted, not shown. A line over 1 MB is counted and not read. An object logged as an argument shows only its type (`Object`, `Array(3)`), and an error shows its message and up to three places.

Lines that the report would show alike (the same level, source, masked text and places) are one row, at the time of the first of them, with how many there were and when the last came. The lines are compared only after masking, so two lines that differ only in a hidden part are one row, and the report never says that the hidden parts differed. The limits of 100 and 20 count rows, while the counts (`counts.consoleLines`, `counts.pageErrors`) count lines. A joined row does not show which keys the lines in the middle came between. Markdown chooses its last 10 rows by the time of each row's last line, so an error that still repeats is among them, and prints them in the usual order, a joined row at the time of its first line. Joined rows do not push out the rows of the failed step. "Order uncertain" also looks at the last line of a joined row. A line that came once looks as before. Only the first 16 KiB of a line are read: a longer line is marked `shortened`, and is a row of its own beside a shorter line that looks the same. Reading and masking share 1.8 seconds: the lines not masked by then are only counted, and the report says that counts and first times may be incomplete.

In `run.json`, all of it is in `attempts[].evidence`: `counts.pageErrors` and `counts.consoleLines` (the whole attempt, lines not shown included); `cut.consoleLines`, `cut.earlierLines`, `cut.earlierErrors` and `cut.tooLong`; `console` (`status` `off`, `read`, `failed` or `unsupported`; `mode` `errors` or `all`; `reason` `no_answer`, `refused`, `no_command`, `closed` or `too_many_values` when failed; `clockErrorMs`; `approximate`; `reloaded`; `browserFull`); and rows with `kind` `console`, `page_start` or `page_loaded`, and for a console row `level`, `source` (`console`, `exception`, `rejection` or `browser`), `text`, `places`, `shortened` and `orderUncertain`. A joined row also has `count` (how many lines, always over 1), `lastAt` (when the last came, in UTC) and `lastBeforeFailureMs`; a row of a line that came once has none of the three, and a run without repeats has the fields of 0.1.22. `console.incomplete` is there only when not every line could be masked in time. `console` is left out on another target when the setting is off. An older Fahis refuses a `run.json` that has these fields. `fahis report` does not join the rows of an old record.

The report words its rows and notes like this:

| Text in the report | Meaning |
|---|---|
| `console, %s` | a console line, with its level |
| `uncaught error` | an uncaught error |
| `unhandled promise rejection` | an unhandled promise rejection |
| `browser message, %s` | a line from the browser itself, such as a failed request, with its level |
| `the page started loading` | the time the page started loading, when the browser gives it |
| `the page finished loading` | the time the page finished loading, when the browser gives it |
| `shortened` | the text was cut at 500 characters, after masking; shown in parentheses |
| `%s, last at %s, %s s before the failure` | a joined row, in parentheses after the text: how many lines (`×118`), when the last came (UTC) and how long before the failure |
| `order uncertain` | the line and a key are closer together than the measured clock error, or the clock could not be measured; shown in parentheses |
| `Page errors: %d; console lines: %d` | the page errors and console lines of this attempt, lines not shown included |
| `The page's console is not recorded. To record it after a failure, set "privacy": {"failureConsole": "errors"} in fahis.config.json.` | a failed browser TV attempt with `failureConsole` set to `off` |
| `The browser holds no console messages from this test.` | the console was read and the attempt has no lines |
| `The browser holds no errors from this test (only errors are recorded).` | the console was read in `errors` mode and the attempt has no error lines |
| `The console could not be read: %s.` | the console could not be read, with one of the five reasons below |
| `the page or the browser did not answer in time` | reason: no answer within 1.2 seconds |
| `the browser refused a second connection to the page` | reason: a second connection was refused |
| `this browser does not have the commands` | reason: the browser lacks the commands |
| `the connection ended early` | reason: the connection ended while the console was read |
| `there were too many private values to mask` | reason: more than 5,000 values in one run, 1 MB of them, or too many forms to mask |
| `The console is recorded only on browser TV targets.` | the setting is on for another target |
| `The browser keeps only its last lines (about 1,000, fewer when they are long); older ones, errors included, may be missing.` | shown after a successful read: the browser keeps about 1,000 lines and does not say when it dropped any |
| `The browser's list was full: older lines, errors included, are missing or may be.` | the browser's list reached its limit |
| `The page loaded during this test: lines from before that are lost.` | the page reloaded during the attempt |
| `Page times are exact to ±%d ms.` | the measured error between the page's clock and this computer's |
| `Page times are approximate.` | the clock could not be measured, or the error is over 50 ms |
| `%d older lines not shown` | lines read but left out beyond the last 100 rows and the older error rows |
| `%d earlier lines, %d of them errors, not shown: they may belong to another test` | lines from before this attempt began |
| `%d lines longer than 1 MB were not read` | lines over 1 MB, counted and not read |
| `Fahis masked what it knows to be private. It cannot recognise every name, token or encoded value: read these lines before you share them.` | shown beside the lines when any console line is shown |
| `"Order uncertain" means that the line may have come before or after the key next to it.` | shown when a row is marked `order uncertain` |
| `Not every line could be masked in time: counts and first times may be incomplete.` | shown under the counts when `console.incomplete` is set |

After a crash or a hang the report says the console could not be read, with its reason; it never says there were no messages. The page's times are on the clock of the computer running Fahis: the console rows and page load times say the measured error, or that they are approximate.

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

- "Sent" means that the browser or device replied. Whether the page or app received or handled the key is unknown. With the focus inside an embedded frame, for example, the browser replies and the page's own listener sees nothing. On TestingBot's iPhone Duo the phone replies to `enter`, but an app that listens for hardware key presses receives nothing ([TestingBot](testingbot.md#9-capability-differences-from-a-local-emulator)).
- A slow reply can be a sign that the page was busy. On a cloud device the connection adds to it.
- On a worker target the keys are not available.
- The timeline shows what happened around a key, not the cause.
- Lines from before a reload, before `console.clear()` or before the browser's limit are lost; the browser keeps only about its last 1,000 lines, fewer when they are long.
- An app that logs nothing leaves no console lines.
- What happens inside an embedded frame from another site was not measured.
- A line logged after the failure is not shown (a request that fails later, for example), except within the measured clock error.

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
