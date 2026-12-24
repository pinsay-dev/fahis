---
topic: ecr-replay
title: Replay Explore-Compile-Replay Traces
---

# Replay Explore-Compile-Replay Traces

[Explore-Compile-Replay](https://github.com/pierridotite/explore-compile-replay) (ECR) records what an AI agent did in an app as a `trace.json` file: the steps it took and the checks it made. Traces from [mobile-agent-testers](https://github.com/pierridotite/mobile-agent-testers), for example, are ECR traces. Fahis turns such a trace into a Fahis test with `fahis ecr compile`, and `fahis ecr replay` runs it on an Android or iOS target with no model at all. You pay for the exploration once, and every replay after it is a plain, repeatable test run.

## Compile

```sh
fahis ecr compile traces/anna-first-item-mobile.trace.json --out tests/ecr
```

`fahis ecr compile TRACE...` takes one or more trace files.

| Flag | Meaning |
|---|---|
| `--out DIR` | Where the two files go. Default: the trace's own folder. |
| `--platform android,ios` | The platforms to compile for. Default: `persona.context.platform` when it is `android` or `ios`, otherwise both. |
| `--app-android ID` | The Android application ID. Default: the `appId` of the trace's `launchApp` step. |
| `--app-ios ID` | The iOS bundle ID. Default: the same `appId`. |
| `--match PROFILE` | The text match profile: `ar`, `exact`, `nfc`, `ar-search` or `ar-legacy` ([Arabic Matching Profiles](arabic-profiles.md)). Default: `ar` for an Arabic persona, otherwise `exact`. |
| `--locale TAG` | An app locale (for example `ar-SA`) that the test sets before it launches the app. Never guessed: without the flag, no locale is set. |

Each trace gives two files: `<name>.fahis.yaml`, the test, and `<name>.fahis.map.json`, the source map. `<name>` is the trace `id`. The output is a pure function of the trace and the flags: the same input gives the same bytes, so you can commit both files and compare them in review. The YAML header records the trace `id` and its SHA-256 hash, the same hash ECR computes. The map links every compiled step back to the ECR step (and oracle) it came from, so a failure is reported in the trace's terms. A file that already holds the same bytes is not touched. Fahis prints `compiled <trace id> -> <path> (<n> steps, <m> oracles)` for each trace, and a `note:` line for each diagnostic. With `--json`, Fahis prints one JSON object instead: `{"ok", "compiled": [...], "refused": [{"trace", "code", "message"}]}`.

## Replay

```sh
fahis ecr replay traces/anna-first-item-mobile.trace.json --target android-dev --params params.json
```

`fahis ecr replay TRACE --target NAME` compiles the trace into `.fahis/ecr` and runs it on the target, once: no retries and no repair. It takes the compile flags above (`--out` defaults to `.fahis/ecr` here), and these:

| Flag | Meaning |
|---|---|
| `--target NAME` | The target from `fahis.config.json` (required). |
| `--params FILE` | A JSON object of parameter values, name to string. |
| `--output DIR` | The runs folder. Default: `.fahis/runs`. |
| `--timeout DURATION` | The deadline for the test. Default: `2m`. |
| `--report FILE` | Also write the result as JSON to this file. |

**Parameters.** A trace can declare parameters, such as an item title or a password. Fahis reads each value from the environment variable `ECR_PARAM_<NAME>` first, then from `--params`. A non-empty environment value wins; an empty one counts as not set, so the `--params` value is used. A declared parameter with no value stops the replay with `INVALID_INPUT` (exit 2) and names the parameter. Values are never printed. An ordinary parameter whose value comes from `ECR_PARAM_<NAME>` while that variable is listed in `allowedSecretEnv` is refused with `POLICY_DENIED`: that value is passed only as a secret. On Windows the name matches without regard to case, as Windows reads it. An ordinary parameter whose value comes from `--params` is not refused by this rule. A parameter marked `secret` reaches the app through the environment variable only, so it must be listed in `allowedSecretEnv` in `fahis.config.json`, or Fahis refuses it with `POLICY_DENIED`:

```json fahis-config
{"schemaVersion": 1, "allowedApps": ["com.example.tinytodo"], "allowedSecretEnv": ["ECR_PARAM_PASSWORD"]}
```

**Results.** Fahis compares what happened with what the exploration saw, and prints the same lines as `ecr replay`, so tools that read them work unchanged.

| Line | Exit code | Meaning |
|---|---|---|
| `pass  <id> (fahis, <ms> ms)` | 0 | Every step and every oracle held. |
| `bug   <id> (fahis, <ms> ms)` | 0 | An oracle recorded as a bug (`"observed": "failed"`) failed again (its wait timed out or its assertion failed) and the teardown succeeded. The bug is still there. The steps after it did not run. Any other failure at that step, or a failed teardown, is `FAIL`. |
| `fixed <id> (fahis, <ms> ms)` | 0 | The trace records a bug, and the test passes now. Remove `"observed": "failed"` from the trace to keep it as a guard. |
| `FAIL  <id> (fahis, <ms> ms)` | 1 (a test failure), 3 (a missing prerequisite or an unsupported capability), 4 (device or infrastructure) | Anything else: an oracle failed that was recorded as held, or a step could not run. See [Exit Codes](cli.md#exit-codes). |

A line after the result says where it diverged, as `<type>  step <ECR step id>[  oracle <id>]: <error code> (fahis step <compiled id>)`. It never prints text from the app. The type is `oracle_failed`, `target_not_found`, `timeout`, `unexpected_state` or `action_failed`. A crash of the app after the last step is `unexpected_state` on the last ECR step, with `(after the last step)` in place of the Fahis step id (`timeout` when the test's time ended before the app could be checked). When Fahis could not look at the app once more after the last step, a `warning:` line follows `pass` or `fixed`, and the JSON result has it under `result.warnings`; the result and the exit code stay the same. A final `run: <path>` line gives the `run.json`. Refused input exits with 2 ([Command-Line Reference](cli.md#exit-codes)).

## How a Trace Maps to Fahis

Every ECR step becomes one or more Fahis steps, then its checkpoints, then every invariant, in that order.

| ECR | Fahis |
|---|---|
| `launchApp` | `terminate`, then `launch`. With `clearState`, `launch` gets `clearState: true`. |
| Target `{text: T}` | Selector `label: {value: T}`. `label` matches the element's text or its accessibility label, as ECR does. |
| Target `{id: I}` | Android: `resourceIdRegex` that accepts the ID with or without its package prefix. iOS: `accessibilityId`. With both platforms the step is written twice, once for each. |
| `tapOn` / `longPressOn` | `tap` / `long_press` |
| `inputText` | `fill` on the field of the `tapOn` before it, with `replace: false`. A secret parameter uses `secret:`. |
| `eraseText` | `erase_text`, with `chars` when the trace gives a count |
| `pressKey` | `press_key` for Enter, Backspace, Home, Back and Tab |
| `swipe` | `swipe` with the same direction. With `from` and `to`, the distance is taken from them. |
| `scrollUntilVisible` | `swipe` in the opposite direction, with `until` and the target |
| `hideKeyboard` | `hide_keyboard: {}` |
| Oracle `visible` | `wait`, then `assert`, both with `kind: exists` and `state: {visible: true}` |
| Oracle `notVisible` | The same two steps with `kind: absent` |

Each compiled step carries a `description` that names its ECR step or oracle. Step IDs follow the ECR numbering (`s01`, `s01-c1`, `s01-i1`).

## What Is Refused, and Why

Fahis refuses a trace it cannot replay faithfully. It writes nothing for that trace and exits with 2, and the message names the file and the step. It never drops a step silently.

- **A point target, or any `index`.** Fahis does not tap coordinates and never picks the n-th of several matches. Give the element a name or an ID.
- **`tapOn` with `at`.** Fahis cannot tap an offset inside an element. The one exception is a tap that comes right before `eraseText` with an `x` of 90% or more (the trailing end of the field): Fahis taps the element and `erase_text` deletes from the end of the field. Fahis notes this as `tap_offset_dropped_before_erase`. Any other offset before `eraseText` is refused, because a cursor placed inside the text cannot be replayed.
- **A field found by its text, edited twice.** When an `inputText` or `eraseText` follows an earlier edit of the same field and the `tapOn` that chose the field finds it by `text`, Fahis refuses: the first edit changed the text, so the label may no longer find the field. Give the field an id (resource id or accessibility id) in the trace.
- **Keys with no Fahis key.** `Escape`, `Power`, `Lock`, `Volume Up` and `Volume Down`.
- **`Back` on iOS.** iOS has no Back key. Compile with `--platform android`.
- **A secret on the screen.** A secret parameter in a selector or an oracle would put the secret in the test and the reports.
- **A second app.** Every `launchApp` must name the same app as the first one.
- **A trace with no check.** A trace with no checkpoint and no invariant (a raw agent path) compiles to `status: draft`, and `fahis ecr replay` refuses it with `INVALID_INPUT` and writes nothing. Fahis replays only a test that checks something, and it does not invent a check.

A `swipe` with `from` and `to` keeps its direction and its length, but not the start point. Fahis notes this as `swipe_start_not_kept`.

## Arabic and RTL

When the trace's `persona.locale` is `ar` or starts with `ar-`, `--match` defaults to `ar`, so the checks ignore diacritics and tatweel and treat Arabic-Indic and Latin digits as equal. Pass `--locale ar-SA` if the app should start in Arabic. Fahis types Arabic text through its own keyboard ([Unicode Input](unicode-input.md)) and never through `adb shell input text`, which cannot type Arabic.

## A Compiled Example

This is a short trace written for this page: it launches the app, taps a field, types, taps Add and makes two checks.

```json
{
  "schema": "ecr.trace/0",
  "id": "first-task-short",
  "adapter": {
    "id": "mobile-maestro"
  },
  "persona": {
    "id": "anna",
    "profile": "First-time user of a to-do app.",
    "goal": "Add her first task."
  },
  "steps": [
    {
      "id": "open",
      "action": {
        "kind": "launchApp",
        "appId": "com.example.tinytodo",
        "clearState": true
      },
      "checkpoints": [
        {
          "id": "empty-list",
          "check": {
            "kind": "visible",
            "target": {
              "text": "No tasks yet"
            }
          },
          "observed": "held"
        }
      ]
    },
    {
      "id": "field",
      "action": {
        "kind": "tapOn",
        "target": {
          "text": "New task"
        }
      }
    },
    {
      "id": "type",
      "action": {
        "kind": "inputText",
        "text": "Buy milk"
      }
    },
    {
      "id": "add",
      "action": {
        "kind": "tapOn",
        "target": {
          "text": "Add"
        }
      },
      "checkpoints": [
        {
          "id": "task-listed",
          "check": {
            "kind": "visible",
            "target": {
              "text": "Buy milk"
            }
          },
          "observed": "held"
        }
      ]
    }
  ],
  "provenance": {
    "exploredAt": "2026-12-15T00:00:00.000Z",
    "agent": "written by hand for the docs"
  }
}
```

`fahis ecr compile first-task-short.trace.json --platform android` writes this test, copied here unchanged:

```yaml fahis
# Compiled by Fahis from an Explore-Compile-Replay trace: https://github.com/pierridotite/explore-compile-replay
# Trace: first-task-short
# Trace hash: sha256:891ad215ee5ad63ab69afff207094c6ed4514c67bff5b1781a43478195865684
# Do not edit by hand. Change the trace and compile again.
# Replay: fahis ecr replay <trace file> --target <target>
schemaVersion: 1
name: "anna: Add her first task."
status: validated
tags: ["ecr"]
platforms: ["android"]
app:
  android: "com.example.tinytodo"
defaults:
  match: "exact"
setup:
  reset: "none"
  launch: false
steps:
  # ECR step open
  - id: "s01-terminate"
    description: "ECR step open"
    terminate:
      appId: "$app"
  - id: "s01"
    description: "ECR step open"
    launch:
      appId: "$app"
      clearState: true
  # ECR oracle empty-list
  - id: "s01-c1-wait"
    description: "ECR oracle empty-list"
    wait:
      predicate:
        kind: "exists"
        selector:
          label:
            value: "No tasks yet"
          state:
            visible: true
  - id: "s01-c1"
    description: "ECR oracle empty-list"
    assert:
      predicate:
        kind: "exists"
        selector:
          label:
            value: "No tasks yet"
          state:
            visible: true
  # ECR step field
  - id: "s02"
    description: "ECR step field"
    tap:
      target:
        selector:
          label:
            value: "New task"
  # ECR step type
  - id: "s03"
    description: "ECR step type"
    fill:
      target:
        selector:
          label:
            value: "New task"
      text: "Buy milk"
      replace: false
  # ECR step add
  - id: "s04"
    description: "ECR step add"
    tap:
      target:
        selector:
          label:
            value: "Add"
  # ECR oracle task-listed
  - id: "s04-c1-wait"
    description: "ECR oracle task-listed"
    wait:
      predicate:
        kind: "exists"
        selector:
          label:
            value: "Buy milk"
          state:
            visible: true
  - id: "s04-c1"
    description: "ECR oracle task-listed"
    assert:
      predicate:
        kind: "exists"
        selector:
          label:
            value: "Buy milk"
          state:
            visible: true
```

## Limits

- There is no TypeScript ECR target yet. The Python tools that read `ecr replay` output read `fahis ecr replay` output as it is.
- ECR laws L5 and L6 are not claimed.
- On an iOS simulator, `clear_state` reinstalls the installed app. Keychain items survive, as they do after a real uninstall.
- On iOS, a keyboard with no Done or Hide key, on it or in the bar above it, stays on screen after `hideKeyboard`: Fahis never presses Return, which can submit a form. A button under that keyboard is not in the accessibility tree, so the next `tap`, `long_press`, `fill` or `erase_text` on it fails with `ELEMENT_NOT_FOUND`, and the message says the keyboard may cover the target. The sign-up screen of mobile-agent-testers' Tiny Todo app is such a case (its `Continue` button sits under the keyboard): its traces replay on Android but not on iOS.
- One compile or replay per `--out` folder at a time: two runs that share it can replace each other's compiled test.
- On Android a secret parameter is typed through the Fahis Unicode IME (a protected field is never read back); without it the step fails with `UNSUPPORTED_CAPABILITY`. Fahis 0.1.9 and earlier do not contain this keyboard ([Unicode Input](unicode-input.md#which-releases-contain-the-keyboard)).
