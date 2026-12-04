---
topic: yaml-tests
title: YAML Tests
---

# YAML Tests

A Fahis test is one YAML file named `*.fahis.yaml` or `*.fahis.yml`. It is a fixed list of steps that `fahis run` replays deterministically: no LLM call, no hidden fallback, no automatic coordinate recovery, and a mutation whose outcome is uncertain is never repeated. You can write the file by hand, or let an agent explore through [MCP](mcp.md) and export it with `save_test` or `fahis save`.

The three commands:

```sh
fahis validate tests/                      # parse and check, touches no device
fahis run tests/ --target android-dev      # replay on a device
fahis save SESSION_ID --out tests/login.fahis.yaml
```

A directory argument is searched recursively for `*.fahis.yaml` and `*.fahis.yml`.

## A Complete Example

Every block marked `yaml fahis` in these docs is validated by the documentation tests with the same parser as `fahis validate`. This example starts from a cold launch of the Flutter demo app, opens the login form from Home, and is replayed on a device by the end-to-end suite.

<!-- fahis:example login -->
```yaml fahis
schemaVersion: 1
name: Arabic login
status: validated
tags: [smoke, arabic]
platforms: [android]

app:
  android: dev.pinsay.fahis.demo

requires: [tree, tap, fill, unicode_input]

variables:
  userName: "مستخدم تجريبي"

secrets:
  password: FAHIS_DEMO_PASSWORD

defaults:
  actionTimeoutMs: 10000
  waitTimeoutMs: 10000
  pollMs: 200
  match: exact

setup:
  reset: none
  launch: true

steps:
  # A cold launch opens Home. The nav and submit buttons reach the UIA2 tree by role and name only
  # (the Flutter Semantics wrapper that carries the identifier is dropped), so they are selected that way.
  - id: open-login
    tap:
      target:
        selector:
          role: button
          name:
            value: "تسجيل الدخول"

  - id: login-visible
    wait:
      predicate:
        kind: visible
        selector:
          accessibilityId: login-form

  - id: fill-name
    fill:
      target:
        selector:
          accessibilityId: user-name
      text: "${userName}"
      inputMode: auto
      replace: true

  - id: fill-password
    fill:
      target:
        selector:
          accessibilityId: password
      secret: password

  - id: submit
    tap:
      target:
        selector:
          role: button
          name:
            value: "دخول"

  - id: home-ready
    wait:
      predicate:
        kind: visible
        selector:
          accessibilityId: home-title
      stableForMs: 300

  # Flutter leaves the text of a Semantics label empty: the welcome title is checked by its accessible name.
  - id: verify-welcome
    assert:
      predicate:
        kind: exists
        selector:
          accessibilityId: home-title
          name:
            value: "مرحبًا"
            match: exact

finally:
  - id: stop-app
    terminate:
      appId: "$app"
```


## File Rules

The parser is strict. It rejects, with `INVALID_INPUT` (exit code `2`) and the line and column where it can:

- a file over 1 MiB, invalid UTF-8 (a leading byte-order mark is accepted and removed), an empty file, more than one YAML document, a top level that is not a mapping, nesting deeper than 64, and more than 2000 steps in `steps` and `finally` together;
- anchors, aliases, merge keys (`<<`), custom tags, duplicate keys and non-scalar keys (quote a value such as `"2025"` or `"no"` when you need a string);
- unknown fields at any level, and case-confusable names.

## Top-Level Fields

| Field | Required | Meaning |
|---|---|---|
| `schemaVersion` | yes | Must be `1`. |
| `name` | yes | Non-empty test name. |
| `status` | yes | `draft` or `validated` (see below). |
| `tags` | no | Unique non-empty strings; `fahis run --tag` selects by them. |
| `platforms` | yes | Non-empty list of unique platforms: `android`, `android-tv`, `ios`, `tvos`, `tizen`, `webos`. |
| `app` | yes | Exactly one app ID for each declared platform, and no other. |
| `requires` | no | Capabilities the test needs: `tree`, `tap`, `long_press`, `fill`, `unicode_input`, `physical_swipe`, `logical_navigation`, `dpad`, `focus`, `screenshot`, `video`, `layout_direction`, `dom`, `app_install`, `app_reset`. The run fails before any step if the target reports one as unsupported. |
| `variables` | no | Name to string value. |
| `secrets` | no | Secret name to environment variable name. |
| `defaults` | no | `actionTimeoutMs`, `waitTimeoutMs` (each 0 to 120000, default 10000), `pollMs` (50 to 5000, default 200), `match` (default `exact`). |
| `setup` | no | `reset` (`none` default, or `clear_data`) and `launch` (default `true`). |
| `steps` | yes | Non-empty list of steps. |
| `finally` | no | Cleanup steps. |
| `fingerprints` | no | Evidence the exporter records per step; keys must be step IDs. |

This version of Fahis only replays `android` and `android-tv` targets; the other platform names are valid in a file but belong to later phases (see the [Support Matrix](support-matrix.md)).

## Variables and Secrets

- `${name}` is replaced in one pass in `fill` text, selector `text` and `name` values, and the `expected` string of a predicate. Replaced text is never scanned again, `$${` gives a literal `${`, and an undeclared or malformed name is an error. Variable and secret names match `[A-Za-z_][A-Za-z0-9_]*`; `app` is reserved. An expanded value may not exceed 65536 bytes.
- `$app` stands for the platform's `app` ID. It is valid only as the whole `appId` of `launch` and `terminate`.
- A secret is never a value in the file. Declare `secrets: { password: FAHIS_DEMO_PASSWORD }` and use `secret: password` in `fill`. The variable must be set when you run the test (otherwise that attempt fails before it starts, with `INVALID_INPUT`) and its name must be in `allowedSecretEnv` in `fahis.config.json` (otherwise `POLICY_DENIED`). Secret values are removed from the run record.

## Steps

Every step has an `id` (`[A-Za-z0-9][A-Za-z0-9_.-]{0,63}`, unique across `steps` and `finally`) and exactly one action key. Optional fields: `description`, `platforms` (a non-empty subset of the declared platforms; omitted means all), and `optional`.

| Action | Fields |
|---|---|
| `tap` | `target` |
| `long_press` | `target`, `durationMs` (100 to 5000, default 600) |
| `fill` | `target`, exactly one of `text` or `secret`, `replace` (default `true`), `inputMode` (`auto` default, `set_text`, `ime`) |
| `swipe` | `direction` (`left`, `right`, `up`, `down`), optional `target`, `distance` (0.1 to 0.9, default 0.6), `durationMs` (50 to 5000, default 300) |
| `navigate` | `target`, `direction` (`next` or `back`), optional `forwardSwipe` (`left` or `right`) |
| `press_dpad` | `key` (`UP`, `DOWN`, `LEFT`, `RIGHT`, `SELECT`, `BACK`, `HOME`), `repeat` (1 to 20, default 1) |
| `launch`, `terminate` | `appId` (an `allowedApps` entry, or `$app`) |
| `wait` | `predicate`, `timeoutMs`, `pollMs`, `stableForMs` (see [Waits and Assertions](waits-assertions.md)) |
| `assert` | `predicate` |

A `target` is `selector:` only in a file (a `ref` belongs to one session and is rejected). A selector needs at least one of `resourceId`, `accessibilityId`, `role`, `text` or `name`:

```yaml
selector:
  role: button
  text:
    value: "تسجيل الدخول"
    match: ar-search       # exact (default), nfc, ar-search or ar-legacy
  state:
    enabled: true          # checked, enabled, focused, selected, visible
  within:
    accessibilityId: login-form
```

Valid `role` values are `button`, `input`, `text`, `heading`, `link`, `checkbox`, `radio`, `switch`, `image`, `list`, `list_item`, `scroll_container` and `container`.

`defaults.match` applies to every `text` and `name` value and every `text` predicate that does not set `match`. See [Arabic Matching Profiles](arabic-profiles.md).

### Cleanup (`finally`)

`finally` accepts only `terminate` and `press_dpad`. These steps run after every attempt, whatever happened, on their own 15-second budget, and they never replace an earlier failure. If one of them fails and the attempt had passed, the attempt becomes an `infrastructure_error`.

## Draft and Validated

`status: validated` is a promise: static validation must find nothing, or the file is rejected. The static rules are:

1. Every declared platform needs at least one required assertion: an `assert` step that is not `optional` and applies to that platform. Waits never count as assertions.
2. `setup.reset: clear_data` is not supported on `ios` or `tvos`.

`status: draft` parses even when these rules find something, so an exporter can hand you a file to finish:

```yaml fahis
schemaVersion: 1
name: Checkout, exported draft
status: draft
platforms: [android]
app:
  android: dev.pinsay.fahis.demo
steps:
  - id: step-001
    tap:
      target:
        selector:
          accessibilityId: add-to-cart
```

`fahis validate` is strict by default (`--strict=true`): a draft fails with the message `the test is a draft`, exit code `2`. With `--strict=false` a draft is reported and does not fail. `fahis run` accepts only validated tests: a draft or invalid file is refused with `INVALID_INPUT` (exit code `2`), and if any file is refused nothing runs.

```sh
fahis validate --strict=false tests/
```

`fahis validate` prints `ok`, `draft` or `invalid` per file with each finding (`--json` gives `{"files": [...]}` with `path`, `status`, `valid` and `issues`).

## What an Export Produces

`save_test` and `fahis save` turn the session journal into YAML. The journal is redacted: text typed into a sensitive element is never recorded.

- Steps are named `step-001`, `step-002`, and so on, in the order they ran.
- The exporter never adds an assertion. If the session had none, the result is a draft with the warning `no assertion step survived; add one before validating`.
- Calls that never started, and waits or assertions that failed, are left out with a warning. A mutation that failed or whose outcome was uncertain is kept and makes the file a draft.
- Consecutive waits that differ only in their timeout collapse into one, keeping the longest.
- A target gets the first persistent selector that matched a single element: `accessibilityId`, then `resourceId`, then `role` with `name` or `text`. When none is unique the file is a draft.
- A `fill` that used `secretEnv` becomes a `secret` entry named after the lower-cased variable; a variable outside `allowedSecretEnv`, or a fill whose secret could not be resolved, makes a draft. Literal text containing `${` is escaped to `$${`.
- If the export would fail static validation, it is written as a draft with the reason in the warnings.

The output file must end in `.fahis.yaml` or `.fahis.yml` (or in `.fahis.ts` with `--format typescript`) and be inside the project. It is written whole or not at all. An existing file is refused unless `--overwrite` is given. `--format typescript` writes a `.fahis.ts` file instead ([TypeScript SDK](typescript.md)). The command prints the path, the status and the warnings.

## Running Tests

```sh
fahis run tests/ --target android-dev --retries 1 --report json,junit
```

All files are parsed and validated before any device is touched. A test runs on each selected target whose platform it declares. Without `--target`, the single configured `android` or `android-tv` target is used; with several, `--target` is required (`INVALID_INPUT`). A test that no selected target can run is a failure (exit code `3`), never a skip.

| Flag | Default | Meaning |
|---|---|---|
| `--target NAME` | the only compatible target | Repeatable. |
| `--timeout DURATION` | `2m` | Deadline of one attempt. |
| `--retries N` | `0` | Retries after a failed attempt, 0 to 5. |
| `--tag TAG` | all | Repeatable; a test with any of the tags runs. |
| `--fail-fast` | `false` | Admit no new test after the first non-passing one. |
| `--allow-optional` | `false` | Skip `optional` steps whose capability is unsupported. |
| `--report FORMAT` | `json,junit` | `json`, `junit`, `html` ([Reports](reports.md)). |
| `--output DIR` | `.fahis/runs` | Run records go to `DIR/<runId>/`. |

`--headed` returns `UNAVAILABLE_FEATURE` (exit code `3`); it arrives in a later phase. `--workers`, `--record-baselines`, `--healing` and `--report html` are described in [scheduling](scheduling.md), [baselines](baselines.md), [repair](repair.md) and [reports](reports.md).

### How a Step Runs

- A `wait` or `assert` step observes the screen and evaluates the predicate; it never changes the app.
- A mutating step with a selector first waits until the selector resolves to exactly one element whose bounds are identical in two consecutive observations (bounded by `defaults.actionTimeoutMs`), then dispatches the action exactly once.
- A failed step stops the attempt; the remaining steps are recorded as `not_run`. Cleanup still runs.
- A step whose capability the target does not support fails the attempt before any step runs, unless it is `optional` and `--allow-optional` is given: then it is skipped.

### The Pass Rule

An attempt passes only when every step passed and at least one required assertion was executed (an `assert` step that is not `optional` and not in `finally`). A test with no executed assertion fails with `ASSERTION_FAILED` and the step `pass-rule`. Waits are synchronization, not proof.

### Results

| Result | Meaning | Exit code |
|---|---|---|
| `passed` | The first attempt passed. | `0` |
| `flaky` | An earlier attempt failed and a later one passed. Never reported as a plain pass. | `1` |
| `failed` | The test or the app failed: assertion, wait timeout, element not found, ambiguous selector, policy, unsupported capability and similar. | `1` |
| `infrastructure_error` | The device, driver or session failed, or a mutation's outcome is unknown. | `4` |
| `skipped` | Not run, because `--fail-fast` stopped admission or the run was cancelled. A skip is never coverage. | `0` |

A failure whose error is invalid input, a missing prerequisite or a security refusal keeps that class's exit code (`2`, `3`, `5`). A test whose mutation outcome is `unknown` is never retried. The run's exit code is the aggregate described in [CLI Reference](cli.md#exit-codes). Cancelling with Ctrl+C gives `130`.

## Reports

`fahis run` always writes `run.json`, the canonical run record, and adds `junit.xml` unless you pass `--report json`. The folder `DIR/<runId>/` is created with mode `0700` and files with `0600`; a run record is immutable and an existing file is never overwritten. Secret values are removed from every text.

`run.json` holds `schemaVersion`, `runId`, `fahisVersion`, `startedAt`, `durationMs`, `exitCode`, `privacy`, a `summary` (`total`, `passed`, `failed`, `flaky`, `skipped`, `infrastructureError`) and the `tests`, each with its target, device, app, result, exit code, `requiredAssertionsExecuted`, capabilities, attempts with every step (`status`, `errorCode`, `outcome`, `check`), and artifacts.

`junit.xml` has one `testsuite` per target. A flaky test is a `failure` of type `FLAKY`, an infrastructure error is an `error`, and a skipped test stays `skipped`; each case carries the properties `fahis.result`, `fahis.attempts` and `fahis.requiredAssertionsExecuted`.

To render a finished run again:

```sh
fahis report RUN_ID --format junit --out report.xml
```

`--format` is `html` (default), `json` or `junit`; `--out` is required and never overwritten. `--open` is not available yet (`UNAVAILABLE_FEATURE`). See [Reports](reports.md).
