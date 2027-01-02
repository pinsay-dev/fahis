---
topic: privacy
title: Privacy and Redaction
---

# Privacy and Redaction

Fahis is designed so sensitive application data does not leak into logs, snapshots, journals, reports, or persisted artifacts. There is no default telemetry.

## Redaction

Redaction runs before any output is written to logs, MCP responses, journals, reports, fixtures, or persisted trees.

Sensitive content is identified from:

- Platform secure/password metadata.
- Project-configured `privacy.sensitiveIds` and `privacy.sensitiveLabels`.
- Explicit secret values and `allowedSecretEnv` references.
- Optional conservative email and phone detectors. They run on what the CLI writes to stderr and on the error message of `--json`: a number of 8 digits or more is masked, in Arabic digits too. A date written as `2026-12-20` stays, unless another number is next to it.

Redacted values are replaced with `[REDACTED]` without revealing original length or a hash. Sensitive status propagates through duplicate labels and known descendant exposures. If an element ID itself contains sensitive data, it is redacted and cannot be exported as a locator.

Automatic detection is imperfect; configure `sensitiveIds` and `sensitiveLabels` explicitly in [Configuration](configuration.md).

## Screenshots and Video (Defaults Off)

Both screenshots and video are **off by default**.

Screenshot policies (`privacy.screenshots`):

| Policy | Behavior |
|---|---|
| `off` (default) | Rejects screenshot captures. |
| `masked` | Captures with fresh sensitive-region evidence; fails closed if masking cannot be established. |
| `explicit` | Project-authorized unmasked capture where permitted. |

An MCP argument cannot elevate the configured screenshot policy. Masked capture is not a guarantee against unknown PII.

`masked` paints the sensitive elements and those that show a secret value. It does not paint other text that Fahis typed: an agent that takes a picture through MCP typed that text itself and reads it in `get_screen`, and painting it would change approved [baselines](baselines.md). For a value that must not show there, type it with `secretEnv` (MCP) or `secret` (YAML), or list its field in `sensitiveIds`.

A failed step in `fahis run` is an exception to "off": `privacy.failureScreenshots` (default `masked`) takes a masked screenshot of the failure. It also hides the text the run typed, in its field and wherever else the screen shows it. It stays in the local run folder and never changes a test's result. Set it to `off` to take none. See [Negative Tests and Failure Evidence](negative-tests.md#the-failure-screenshot).

Keys sent before a failed step are recorded by default (`privacy.failureKeys`, `on`; see [Before the failure](reports.md#before-the-failure)). The report has the name of each key. For `press_dpad` it is the name written in the test; for `press_key` it is Fahis's own name (`enter` is `ENTER`, `backspace` is `DEL`). The typed text is never recorded, nor its length; the masked failure screenshot hides it too, with the limits listed in [The failure screenshot](negative-tests.md#the-failure-screenshot). The order of keys on an on-screen keyboard can reveal a PIN or a password: set `"failureKeys": "off"` for a project that types one that way.

On a browser target, `measure_response` without `in` and `measure_layers` make the browser send images of the page (at most 64 x 36 pixels, or one full-size screenshot when the browser does not send its layer list). They only tell Fahis that something was drawn: Fahis does not look at them, keep them or report them, so `privacy.screenshots` does not turn them off. Fahis only connects to a DevTools port on your own computer. `measure_layers` reports the tag, id and classes of an element, without its text. Secret values are removed from them; `sensitiveIds` and `sensitiveLabels` do not hide the names themselves.

Video (`privacy.video`) defaults to `false` and requires explicit opt-in (qualified optional video is planned for Phase 6). Video is never described as reliably redacted.

## The page's console

On a browser TV target, `privacy.failureConsole` is `off` by default. It is off because no masking can find every private value: the page's console can hold names, addresses, typed text and tokens, and Fahis cannot know which of them are secret. Set it to `errors` or `all` for a project that wants the lines in a failed attempt's report ([Before the failure](reports.md#before-the-failure)).

When it is on, Fahis masks a line before it stores or shows it. It removes:

- the configured secret values (`allowedSecretEnv` and the values a step resolves from `secretEnv`), the text any test of this run typed, and the texts of sensitive elements any test of this run read (the page can still hold them in a later attempt or test);
- those values URL-encoded (up to three times), JSON-escaped once or twice (including `\uXXXX`), and with other white space than the original;
- control and direction characters;
- web addresses: the query, the fragment and the user name are removed; a `file:` address keeps only the file's name, and a `data:` address keeps only its kind;
- the value after a secret name such as `token`, `password`, `secret`, `authorization`, `api_key`, `session_id`, `cookie`, `otp` or `pin_code` (`name=value`, `name: value` or a quoted JSON value), `Bearer`/`Basic` tokens and JWT-shaped values. After `Authorization` or `Cookie` without quotes, the rest of the line is removed;
- emails and phone numbers. Any number of 8 digits or more counts as a phone number, so a time stamp or a long id is masked too; with dots it is masked after `+` or `0`, or when written as `415.555.2671`; a duration such as `0.0439453125 ms` stays.

Then the line is cut at 500 characters. A value of 1 or 2 characters is replaced only where it stands alone. Over 5,000 values to remember in one run or 1 MB of them, or too many forms of the known values to mask, no console text is recorded and the report says why.

What it cannot mask:

- A name, an address or a token that is not a known value and does not have one of the shapes above, such as a token the server issued without a known name.
- A known value in Base64, in hexadecimal, reversed, split over two lines, changed in case, written with HTML entities (`&amp;`), with an accented letter in its other Unicode form, or with an invisible character inside it.
- A part of a known value: what is left after `erase_text`, or a value the page cut or logs letter by letter.
- A query inside an address that is itself encoded (`next=https%3A%2F%2F…%3Fcode%3D…`), when it holds a value Fahis does not know.
- The words after a space the page did not encode in an address (`?name=two words`): `words` stays when Fahis does not know it and no `&name=` follows.

Fahis never reads the value of a password field on a web page. If the test did not type it, Fahis does not know it.

Read the console lines before you share a report. JUnit holds only the counts, because CI servers show it widely. MCP never returns console text.

## TestingBot (cloud devices)

On a [TestingBot](testingbot.md) target, whatever TestingBot records stays in TestingBot's cloud, outside Fahis's redaction. Fahis sends `public: false`, `screenrecorder: false`, `screenshot: false` and `recordLogs: false` by default. The opt-ins are `testingbot.cloudVideo`, `testingbot.cloudScreenshots` and `testingbot.cloudLogs` (`strip-parameters` or `full`; `strip-parameters` still leaves Appium logs that carry typed text). Each one prints a warning: `TestingBot cloud <video|screenshots|logs> is on: what TestingBot records is outside Fahis's redaction`. Fahis's own screenshots, failure screenshots and video follow `privacy.*` as on a local device.

The credentials are `TESTINGBOT_KEY` and `TESTINGBOT_SECRET` (aliases `TB_KEY` and `TB_SECRET`), read from the environment only. A config that contains them is refused, and both values are redacted from all output.

## Artifact Retention

`privacy.retentionDays` is an integer from 1 to 365, and its default is 7. It sets the age after which a managed artifact is expired. Reports show an expired artifact as expired ([Reports](reports.md)). Fahis deletes an expired file only when you run the prune command.

### Listing and Pruning

```
fahis cache list [--older-than DURATION] [--json]
fahis cache prune [--older-than DURATION] [--dry-run] [--json]
```

- `cache list` shows the managed files with their state: `kept`, `expired`, `active` or `protected`.
- `cache prune` deletes the expired files. With `--dry-run` it reports what it would delete and deletes nothing.
- `--older-than` sets the age. Its default is `privacy.retentionDays`. Durations use Go syntax, such as `168h`.
- `--json` prints the result as JSON.

### What Prune Deletes

- Screenshots and videos of sessions that are no longer active: `sessions/<id>/art_*.png` and `art_*.mp4` under the artifacts directory.
- Baseline candidates: the `candidates/**/*.png` files of a run. See [Visual Baselines](baselines.md).

Before a file is removed, Fahis writes a tombstone beside it. The tombstone is named after the file with the suffix `.expired.json`. It records the path, the SHA-256 and the size of the removed file, the time it expired, and the reason `retention`.

### What Prune Never Deletes

- Run journals (`journal.jsonl`) and `run.json` files.
- JUnit reports.
- Sidecar `.json` files.
- Approved baselines in the baselines directory.
- The tool cache, which holds downloaded tools.

### Active Sessions

A session is active while it holds a lease, or while its journal has no `session_end` line and was modified in the last 24 hours. Files of an active session are never pruned, even when they are older than the retention age.
