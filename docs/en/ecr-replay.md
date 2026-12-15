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

Each trace gives two files: `<name>.fahis.yaml`, the test, and `<name>.fahis.map.json`, the source map. `<name>` is the trace `id`. The output is a pure function of the trace and the flags: the same input gives the same bytes, so you can commit both files and compare them in review. The YAML header records the trace `id` and its SHA-256 hash, the same hash ECR computes. The map links every compiled step back to the ECR step (and oracle) it came from, so a failure is reported in the trace's terms. A file that already holds the same bytes is not touched. Fahis prints `compiled <trace id> -> <path> (<n> steps, <m> oracles)` for each trace, and a `note:` line for each diagnostic.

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

**Parameters.** A trace can declare parameters, such as an item title or a password. Fahis reads each value from the environment variable `ECR_PARAM_<NAME>` first, then from `--params`. The environment wins. A declared parameter with no value stops the replay with `INVALID_INPUT` (exit 2) and names the parameter. Values are never printed. A parameter marked `secret` reaches the app through the environment variable only, so it must be listed in `allowedSecretEnv` in `fahis.config.json`, or Fahis refuses it with `POLICY_DENIED`:

```json fahis-config
{"schemaVersion": 1, "allowedApps": ["com.example.tinytodo"], "allowedSecretEnv": ["ECR_PARAM_PASSWORD"]}
```

**Results.** Fahis compares what happened with what the exploration saw, and prints the same lines as `ecr replay`, so tools that read them work unchanged.

| Line | Exit code | Meaning |
|---|---|---|
| `pass  <id> (fahis, <ms> ms)` | 0 | Every step and every oracle held. |
| `bug   <id> (fahis, <ms> ms)` | 0 | An oracle recorded as a bug (`"observed": "failed"`) failed again. The bug is still there. The steps after it did not run. |
| `fixed <id> (fahis, <ms> ms)` | 0 | The trace records a bug, and the test passes now. Remove `"observed": "failed"` from the trace to keep it as a guard. |
| `FAIL  <id> (fahis, <ms> ms)` | 1 | Anything else: an oracle failed that was recorded as held, or a step could not run. |

A line after the result says where it diverged, as `<type>  step <ECR step id>[  oracle <id>]: <error code> (fahis step <compiled id>)`. It never prints text from the app. The type is `oracle_failed`, `target_not_found`, `timeout`, `unexpected_state` or `action_failed`. A final `run: <path>` line gives the `run.json`. Refused input exits with 2, and a device or infrastructure failure exits with 4 ([Command-Line Reference](cli.md#exit-codes)).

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
- **`tapOn` with `at`.** Fahis cannot tap an offset inside an element. The one exception is a tap that comes right before `eraseText`: Fahis taps the element and `erase_text` moves to the end of the field itself. Fahis notes this as `tap_offset_dropped_before_erase`.
- **Keys with no Fahis key.** `Escape`, `Power`, `Lock`, `Volume Up` and `Volume Down`.
- **`Back` on iOS.** iOS has no Back key. Compile with `--platform android`.
- **A secret on the screen.** A secret parameter in a selector or an oracle would put the secret in the test and the reports.
- **A second app.** Every `launchApp` must name the same app as the first one.
- **A trace with no check.** A trace with no checkpoint and no invariant (a raw agent path) compiles to `status: draft`, and `fahis ecr replay` refuses it with `INVALID_INPUT`. Fahis replays only a test that checks something, and it does not invent a check.

A `swipe` with `from` and `to` keeps its direction and its length, but not the start point. Fahis notes this as `swipe_start_not_kept`.

## Arabic and RTL

When the trace's `persona.locale` is `ar` or starts with `ar-`, `--match` defaults to `ar`, so the checks ignore diacritics and tatweel and treat Arabic-Indic and Latin digits as equal. Pass `--locale ar-SA` if the app should start in Arabic. Fahis types Arabic text through its own keyboard ([Unicode Input](unicode-input.md)) and never through `adb shell input text`, which cannot type Arabic.

## A Compiled Example

This is the test `fahis ecr compile` writes for the trace `anna-first-item-mobile`, from ECR's own examples. It is a real compile, copied unchanged. The `${ITEM_TITLE}` variable is a trace parameter, and `ACCOUNT_PASSWORD` is a secret.

```yaml fahis
# Compiled by Fahis from an Explore-Compile-Replay trace: https://github.com/pierridotite/explore-compile-replay
# Trace: anna-first-item-mobile
# Trace hash: sha256:fba3d6dd9cad86745d143810879e070472f838020ab38c614c25dd0b0891e77c
# Do not edit by hand. Change the trace and compile again.
# Replay: fahis ecr replay <trace file> --target <target>
schemaVersion: 1
name: "anna: Add her first item without help."
status: validated
tags: ["ecr"]
platforms: ["android"]
app:
  android: "com.example.todo"
variables:
  ITEM_TITLE: ""
secrets:
  ACCOUNT_PASSWORD: "ECR_PARAM_ACCOUNT_PASSWORD"
defaults:
  match: "exact"
setup:
  reset: "none"
  launch: false
steps:
  # ECR step s1: She opens the app for the first time.
  - id: "s01-terminate"
    description: "ECR step s1"
    terminate:
      appId: "$app"
  - id: "s01"
    description: "ECR step s1"
    launch:
      appId: "$app"
      clearState: true
  # ECR oracle sign-in-shown
  - id: "s01-c1-wait"
    description: "ECR oracle sign-in-shown"
    wait:
      predicate:
        kind: "exists"
        selector:
          label:
            value: "Sign in"
          state:
            visible: true
  - id: "s01-c1"
    description: "ECR oracle sign-in-shown"
    assert:
      predicate:
        kind: "exists"
        selector:
          label:
            value: "Sign in"
          state:
            visible: true
  # ECR oracle no-crash-dialog
  - id: "s01-i1-wait"
    description: "ECR oracle no-crash-dialog"
    wait:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  - id: "s01-i1"
    description: "ECR oracle no-crash-dialog"
    assert:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  # ECR step s2: She taps the password field. It has no label, only an id.
  - id: "s02"
    description: "ECR step s2"
    tap:
      target:
        selector:
          resourceIdRegex: "(?:[A-Za-z0-9._]+:id/)?password_field"
  # ECR oracle no-crash-dialog
  - id: "s02-i1-wait"
    description: "ECR oracle no-crash-dialog"
    wait:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  - id: "s02-i1"
    description: "ECR oracle no-crash-dialog"
    assert:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  # ECR step s3
  - id: "s03"
    description: "ECR step s3"
    fill:
      target:
        selector:
          resourceIdRegex: "(?:[A-Za-z0-9._]+:id/)?password_field"
      secret: "ACCOUNT_PASSWORD"
      replace: false
  # ECR oracle no-crash-dialog
  - id: "s03-i1-wait"
    description: "ECR oracle no-crash-dialog"
    wait:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  - id: "s03-i1"
    description: "ECR oracle no-crash-dialog"
    assert:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  # ECR step s4
  - id: "s04"
    description: "ECR step s4"
    tap:
      target:
        selector:
          label:
            value: "Sign in"
  # ECR oracle list-empty
  - id: "s04-c1-wait"
    description: "ECR oracle list-empty"
    wait:
      predicate:
        kind: "exists"
        selector:
          label:
            value: "Nothing here yet (0 items)"
          state:
            visible: true
  - id: "s04-c1"
    description: "ECR oracle list-empty"
    assert:
      predicate:
        kind: "exists"
        selector:
          label:
            value: "Nothing here yet (0 items)"
          state:
            visible: true
  # ECR oracle no-crash-dialog
  - id: "s04-i1-wait"
    description: "ECR oracle no-crash-dialog"
    wait:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  - id: "s04-i1"
    description: "ECR oracle no-crash-dialog"
    assert:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  # ECR step s5: The list is empty, so she looks for a way to add something.
  - id: "s05"
    description: "ECR step s5"
    tap:
      target:
        selector:
          label:
            value: "Add item"
  # ECR oracle no-crash-dialog
  - id: "s05-i1-wait"
    description: "ECR oracle no-crash-dialog"
    wait:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  - id: "s05-i1"
    description: "ECR oracle no-crash-dialog"
    assert:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  # ECR step s6
  - id: "s06"
    description: "ECR step s6"
    fill:
      target:
        selector:
          label:
            value: "Add item"
      text: "${ITEM_TITLE}"
      replace: false
  # ECR oracle no-crash-dialog
  - id: "s06-i1-wait"
    description: "ECR oracle no-crash-dialog"
    wait:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  - id: "s06-i1"
    description: "ECR oracle no-crash-dialog"
    assert:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  # ECR step s7: The keyboard hides the Save button, so she closes it.
  - id: "s07"
    description: "ECR step s7"
    hide_keyboard: {}
  # ECR oracle no-crash-dialog
  - id: "s07-i1-wait"
    description: "ECR oracle no-crash-dialog"
    wait:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  - id: "s07-i1"
    description: "ECR oracle no-crash-dialog"
    assert:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  # ECR step s8
  - id: "s08"
    description: "ECR step s8"
    tap:
      target:
        selector:
          label:
            value: "Save"
  # ECR oracle item-listed
  - id: "s08-c1-wait"
    description: "ECR oracle item-listed"
    wait:
      predicate:
        kind: "exists"
        selector:
          label:
            value: "${ITEM_TITLE}"
          state:
            visible: true
  - id: "s08-c1"
    description: "ECR oracle item-listed"
    assert:
      predicate:
        kind: "exists"
        selector:
          label:
            value: "${ITEM_TITLE}"
          state:
            visible: true
  # ECR oracle empty-message-gone
  - id: "s08-c2-wait"
    description: "ECR oracle empty-message-gone"
    wait:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "Nothing here yet (0 items)"
          state:
            visible: true
  - id: "s08-c2"
    description: "ECR oracle empty-message-gone"
    assert:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "Nothing here yet (0 items)"
          state:
            visible: true
  # ECR oracle no-crash-dialog
  - id: "s08-i1-wait"
    description: "ECR oracle no-crash-dialog"
    wait:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
  - id: "s08-i1"
    description: "ECR oracle no-crash-dialog"
    assert:
      predicate:
        kind: "absent"
        selector:
          label:
            value: "App keeps stopping"
          state:
            visible: true
```

## Limits

- There is no TypeScript ECR target yet. The Python tools that read `ecr replay` output read `fahis ecr replay` output as it is.
- ECR laws L5 and L6 are not claimed.
- On an iOS simulator, `clear_state` reinstalls the installed app. Keychain items survive, as they do after a real uninstall.
