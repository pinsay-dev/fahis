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
  # A cold launch opens Home. The nav and submit buttons are selected by role and name, which works on
  # every platform (on Android the identifier sits on the Flutter Semantics wrapper around the button).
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

- a file over 1 MiB, invalid UTF-8 (a leading byte-order mark is accepted and removed), an empty file, more than one YAML document, a top level that is not a mapping, nesting deeper than 64, and more than 2000 steps in `steps` and `finally` together (steps inside `run_flow` and `repeat` blocks count too);
- anchors, aliases, merge keys (`<<`), custom tags, duplicate keys and non-scalar keys (quote a value such as `"2025"` or `"no"` when you need a string);
- unknown fields at any level, and case-confusable names.

## Top-Level Fields

| Field | Required | Meaning |
|---|---|---|
| `schemaVersion` | yes | Must be `1`. |
| `name` | yes | Non-empty test name. |
| `status` | yes | `draft` or `validated` (see below). |
| `tags` | no | Unique non-empty strings; `fahis run --tag` selects by them ([CLI Reference](cli.md#fahis-run---tag)). |
| `platforms` | yes | Non-empty list of unique platforms: `android`, `android-tv`, `ios`, `tvos`, `tizen`, `webos`. |
| `app` | yes | Exactly one app ID for each declared platform, and no other. |
| `requires` | no | Capabilities the test needs: `tree`, `tap`, `long_press`, `fill`, `unicode_input`, `physical_swipe`, `logical_navigation`, `dpad`, `focus`, `screenshot`, `video`, `layout_direction`, `dom`, `app_install`, `app_reset`, `deep_link` (`open_link`), `key_press` (`press_key`, `hide_keyboard`), `media_push` (`add_media`), `permissions` (`launch` with `permissions`). The run fails before any step if the target reports one as unsupported. |
| `variables` | no | Name to string value. |
| `secrets` | no | Secret name to environment variable name. |
| `defaults` | no | `actionTimeoutMs`, `waitTimeoutMs` (each 0 to 120000, default 10000), `pollMs` (50 to 5000, default 200), `match` (default: the project's `textMatch`, which defaults to `ar`), `foregroundGuardMs` (0 or 1000 to 60000, default 3000; see [Negative Tests](negative-tests.md#the-foreground-guard)). |
| `setup` | no | `reset` (`none` default, or `clear_data`), `launch` (default `true`) and `locale` (see [App language](#app-language-setuplocale)). |
| `steps` | yes | Non-empty list of steps. |
| `finally` | no | Cleanup steps. |
| `fingerprints` | no | Evidence the exporter records per step; keys must be step IDs. |
| `captures` | no | Names of runtime captures that `copy_text` fills (see [Captures](#copy_text-and-captures)). Unique, `[A-Za-z_][A-Za-z0-9_]*`, not `app`, and not also a variable or secret. |
| `expect` | no | Declares a negative test that must fail (see [Negative Tests](negative-tests.md#the-expect-block)): `result: failed`, optional `step`, `errorCode`, `messageContains`. |

Tests run on targets of these platforms: `android`, `android-tv`, `ios` and `tizen`, through `fahis run` and MCP sessions. Each has its limits:

- `android`: emulators and devices through adb, and real phones on TestingBot ([TestingBot](testingbot.md)).
- `android-tv`: emulators and devices through adb; TestingBot has no Android TV targets.
- `ios`: simulators whose names start with `fahis-`, on a macOS host ([Apple Setup](apple-setup.md)), and real iPhones on TestingBot. An iPhone on USB is not a target. Some keyboards cannot be closed by `hide_keyboard` ([iOS keyboards that stay](#ios-keyboards-that-stay)).
- `tizen`: only a browser target, a `tizen` target with `devtools`: the web app runs in Chrome or Chromium, never on a TV ([TV Setup](tv-setup.md#samsung-tizen-in-a-browser)). Samsung's TV APIs (`tizen.*`, `webapis.*`) are absent in a browser; stub them with `initScript`. A local `tizen` target without `devtools` (a TV through `sdb`) is refused with `UNSUPPORTED_CAPABILITY`.

`fahis ecr replay` compiles a trace for Android and iOS only, so it runs on Android and iOS targets ([Replay Explore-Compile-Replay Traces](ecr-replay.md)). A remote worker (`fahis worker serve`) drives Android and Android TV devices only; `fahis run` and `fahis ecr replay` can use its targets, MCP refuses them with `UNAVAILABLE_FEATURE` ([Remote Workers](workers.md)).

Not run yet: `tvos` and `webos` are valid platform names in a file, but `fahis run` and MCP refuse a local target of either with `UNSUPPORTED_CAPABILITY` (exit code `3`): the tvOS driver is not wired to them yet, and webOS automation stays off until its inspector binds to loopback only ([Support Matrix](support-matrix.md)).

## Variables and Secrets

- `${name}` is replaced in one pass in `fill` text, selector `text` and `name` values (`value`, `contains` and `regex`), `resourceId`, `accessibilityId`, `resourceIdRegex` and `accessibilityIdRegex`, the `expected`, `contains` and `regex` strings of a predicate, and `open_link` `url`, `appId`, `add_media` `files` and `launch` `arguments` string values. `fahis run --var name=value` overrides a declared variable ([CLI Reference](cli.md#fahis-run---var)). Replaced text is never scanned again, `$${` gives a literal `${`, and an undeclared or malformed name is an error. Variable and secret names match `[A-Za-z_][A-Za-z0-9_]*`; `app` is reserved. An expanded value may not exceed 65536 bytes. A `${}` in an argument gives a string; write integers and booleans literally.
- `$app` stands for the platform's `app` ID. It is valid only as the whole `appId` of `launch`, `terminate`, `open_link` and `clear_state`; `open_link` and `clear_state` use it when `appId` is omitted.
- A secret is never a value in the file. Declare `secrets: { password: FAHIS_DEMO_PASSWORD }` and use `secret: password` in `fill`. The variable must be set when you run the test (otherwise that attempt fails before it starts, with `INVALID_INPUT`) and its name must be in `allowedSecretEnv` in `fahis.config.json` (otherwise `POLICY_DENIED`). Secret values are removed from the run record. A secret can also be a launch argument: `arguments: { token: { secret: apiToken } }`.

## Steps

Every step has an `id` (`[A-Za-z0-9][A-Za-z0-9_.-]{0,63}`, unique across `steps` and `finally`) and exactly one action key. Optional fields: `description`, `platforms` (a non-empty subset of the declared platforms; omitted means all), and `optional`.

| Action | Fields |
|---|---|
| `tap` | `target` |
| `long_press` | `target`, `durationMs` (100 to 5000, default 600) |
| `fill` | `target`, exactly one of `text` or `secret`, `replace` (default `true`), `inputMode` (`auto` default, `set_text`, `ime`) |
| `swipe` | `direction` (`left`, `right`, `up`, `down`), optional `target`, `distance` (0.1 to 0.9, default 0.6), `durationMs` (50 to 5000, default 300) |
| `navigate` | `target`, `direction` (`next` or `back`), optional `forwardSwipe` (`left` or `right`) |
| `press_dpad` | `key` (`UP`, `DOWN`, `LEFT`, `RIGHT`, `SELECT`, `BACK`, `HOME`; the color keys `RED`, `GREEN`, `YELLOW`, `BLUE` on TV web, Android and Android TV; and, Tizen only, `MEDIA_PLAY`, `MEDIA_PAUSE`, `MEDIA_PLAY_PAUSE`, `MEDIA_STOP`, `MEDIA_FAST_FORWARD`, `MEDIA_REWIND`, `MEDIA_NEXT`, `MEDIA_PREVIOUS`, `IME_DONE`, `IME_CANCEL`; `HOME` is refused on Tizen), `repeat` (1 to 20, default 1) |
| `launch` | `appId` (an `allowedApps` entry, or `$app`), `clearState` (boolean), `permissions` (map), `arguments` (map, see [Launch Arguments](#launch-arguments)) |
| `terminate` | `appId` (an `allowedApps` entry, or `$app`); the Maestro `stopApp` |
| `open_link` | `url`, `appId` (default `$app`) |
| `press_key` | `key` (`enter`, `back`, `home`, `backspace`, `tab`, `search`), `repeat` (1 to 20, default 1) |
| `hide_keyboard` | none |
| `erase_text` | `target`, `chars` (1 to 1000, optional) |
| `clear_state` | `appId` (default `$app`) |
| `add_media` | `files` (1 to 10 paths) |
| `wait` | `predicate`, `timeoutMs`, `pollMs`, `stableForMs` (see [Waits and Assertions](waits-assertions.md)) |
| `assert` | `predicate` |
| `run_flow`, `repeat` | Blocks of steps (see [Control Flow](#control-flow)) |
| `copy_text` | `target`, `from` (`text` or `name`), `into` (a declared capture) |
| `measure_response` | `keys`, `presses`, `cpuSlowdown`, `limitMs`, `in` (see [Measuring speed on TV web](#measuring-speed-on-tv-web)) |
| `measure_layers` | `maxLayers` (see [Measuring speed on TV web](#measuring-speed-on-tv-web)) |

Any `tap`, `long_press`, `fill`, `erase_text`, `copy_text` or `wait` step, and a `swipe` that has a `target`, also accepts `skipIfAbsent` and `absentTimeoutMs`. A `swipe` also accepts `until` and `maxSwipes` ([Waits and Assertions](waits-assertions.md#swipe-until-visible)). Each step has exactly one action key; the block keys, `copy_text`, `measure_response` and `measure_layers` are exclusive with the action keys.

A `target` is `selector:` only in a file (a `ref` belongs to one session and is rejected). A selector needs at least one of `resourceId`, `resourceIdRegex`, `accessibilityId`, `accessibilityIdRegex`, `role`, `text`, `name` or `label`:

```yaml
selector:
  role: button
  text:
    value: "تسجيل الدخول"  # or contains: "..." or regex: "..." (one of the three)
    match: exact           # ar (default), exact, nfc, ar-search or ar-legacy
  state:
    enabled: true          # checked, enabled, focused, selected, visible
  within:
    accessibilityId: login-form
```

`label` matches an element whose text **or** name (its accessibility label, or an input's hint) matches, like Maestro's `text`. When every element it matches is one control and its own label (each inside the one before), the deepest one is used; matches side by side stay ambiguous.

Valid `role` values are `button`, `input`, `text`, `heading`, `link`, `checkbox`, `radio`, `switch`, `image`, `list`, `list_item`, `scroll_container` and `container`.

`defaults.match` applies to every `text` and `name` value and every `text` predicate that does not set `match`; without it the project's `textMatch` applies, and without that `ar`. `resourceIdRegex` and `accessibilityIdRegex` are anchored RE2 patterns for the IDs and cannot be combined with `resourceId` or `accessibilityId` in the same selector. See [Arabic Matching Profiles](arabic-profiles.md).

### Tizen media keys

On a Tizen target `press_dpad` also sends the media keys (`MEDIA_PLAY` is key code 415 and `key` `MediaPlay`; the full table is in [TV Compatibility](tv-compatibility.md#tizen-browser-targets-keys-text-and-focus)). Other platforms refuse them with `UNSUPPORTED_CAPABILITY`. On Tizen `press_key` accepts only `enter`, `back`, `backspace` and `tab`. The Done and Cancel keys of the Samsung TV keyboard (`IME_DONE`, `IME_CANCEL`) are described in [TV Compatibility](tv-compatibility.md#samsung-tv-keyboard-done-and-cancel).

```yaml fahis
schemaVersion: 1
status: validated
name: Tizen media keys
platforms: [tizen]
app:
  tizen: FahisDemo0.demoweb
setup:
  reset: none
  launch: true
steps:
  - id: focus
    wait: {predicate: {kind: focused, selector: {resourceId: card-1}}}
  - id: play
    press_dpad: {key: MEDIA_PLAY}
  - id: check
    assert: {predicate: {kind: text, selector: {resourceId: last-key-name}, expected: MediaPlay, match: exact}}
```

### Measuring speed on TV web

**Measured in a browser, not on a TV.** The numbers are measured in a browser on a computer, not on a TV. They compare two builds of your app; they are not the TV's speed.

Two steps measure it. `measure_response` presses keys and reports how long the page takes to answer each one. `measure_layers` reads the browser's layers, the surfaces it composes into the picture, and counts them. They run only on a `tizen` target with `devtools`; any other target fails with `UNSUPPORTED_CAPABILITY` before the first step. They are YAML only, never MCP, and `skipIfAbsent` and `finally` refuse them. With `optional: true` and `--allow-optional` they are skipped on a target that cannot measure.

| Step | Field | Rule |
|---|---|---|
| `measure_response` | `keys` | Required. 1 to 4 `press_dpad` keys, no duplicates, `HOME` excluded. |
| | `presses` | 5 to 50, default 10. Presses recorded for each key in a round. |
| | `cpuSlowdown` | Whole number 1 to 10, default 1. |
| | `limitMs` | Whole number 50 to 2000, optional. Under 50 is refused because one frame is about 17 ms; 2000 is the time after which a press counts as "no response". |
| | `in` | Optional selector: watch one element instead of the whole page. |
| `measure_layers` | `maxLayers` | Whole number 1 to 10000, optional. `measure_layers: {}` is valid. |

```yaml fahis
schemaVersion: 1
status: validated
name: Speed of the card row
platforms: [tizen]
app:
  tizen: FahisDemo0.demoweb
setup:
  reset: none
  launch: true
steps:
  - id: move-speed
    measure_response:
      keys: [LEFT, RIGHT]
      presses: 10
      cpuSlowdown: 4
      limitMs: 150
      in: {resourceId: cards}
  - id: home-layers
    measure_layers: {maxLayers: 40}
```

**What the number is.** The time runs from the moment the key reaches the page, including the time the key waits while the page is busy, to the end of the page's work on the first frame that shows a change. It is not the final drawing on the screen, and it does not include content that loads later. Each key reports a median, the fastest and the slowest press, and the middle 80%.

**What to know before you trust a number:**

- **Measured in a browser, not on a TV.** Chrome or Chromium on a computer, with the CPU slowed on request. Use the numbers to compare builds measured the same way.
- **A page that changes by itself gets no number.** Before the first press of each key, and before the press that follows a "no response", Fahis waits for 3 s without a change, at most 10 s. Before the other presses it waits for 500 ms without a change, at most 5 s. If that stillness is not reached, the step fails with `PRECONDITION_FAILED` and shows no number. A clock that shows seconds is refused for this reason: use `in` on the part of the page that answers the key.
- **A round with any "no response" shows no times for any key**, only the counts. `run.json` leaves the five times out, and HTML and Markdown show `–`, because a late change could belong to another press.
- **A press with no response** is 2 s without a change. The first press of each key is not recorded; when it has no response, it counts too. The step fails with `ASSERTION_FAILED` naming the key, for example "LEFT: no response within 2 s in 3 of 3 presses", and after 3 for one key the round stops.
- **A change that happens once, by chance, within 2 s after a press can be taken for the answer to that press.** The median of the presses hides one such case; a dead key would need it on every press. The same happens when a key answers in the warm-up and then goes dead, next to a key whose content arrives 0.5 to 2 s late. `in` narrows both.
- **Use `in` on a page that changes by itself:** a clock, a carousel, a spinner, a blinking text cursor.

#### Choosing a limit

1. Run the step without `limitMs` and read the median of each key.
2. Set the limit to the usual median plus 17 ms or plus 20%, whichever is larger, and never under 50 ms.
3. Measure the same way every time: the same machine, the same browser and the same `cpuSlowdown`. Numbers from different setups do not compare.

A median at or under `limitMs` passes. If a key is over, Fahis presses the whole round once more and judges only the keys that were over. Over twice fails the step with `ASSERTION_FAILED` (`RIGHT: median 132.4 ms, then 129.8 ms; the limit is 100 ms`). Over once passes with the warning "close to the limit". A limit set at the median itself will warn often; keep the margin above.

#### Slowing the CPU

`cpuSlowdown` slows the page's script. Fahis checks the real slowdown in the page, and the report shows both: "asked 4x, measured 2.3x". Under 1.25x measured, twice, the step fails with `UNSUPPORTED_CAPABILITY`. Under 75% of what was asked, the step goes on with a warning. Over 125% of what was asked (over 5x for 4x), the step goes on with a warning too: the times are longer than at the asked slowdown. `cpuSlowdown: 1` slows nothing.

#### `in`: watching one element

`in` takes a selector. Fahis then asks whether that element, or something inside it, changed. Things to know:

- `in` finds only an element Fahis lists. A container without text, a name (`aria-label`) or a list role gives `ELEMENT_NOT_FOUND`. Name one, or use a parent that Fahis lists.
- It is refused with `UNSUPPORTED_CAPABILITY` when the element is or holds a canvas, video, iframe, object or embed, and with `PRECONDITION_FAILED` over 500 elements.
- It cannot see a change made only by a stylesheet rule or `element.animate()`: that gives "no response". Moving the focus is seen, also when only a `:focus` rule changes the look.

#### Other rules for `measure_response`

- **A key must reach the page's own window.** It is refused when a frame has the focus, or when the page stops the key before Fahis can time it, because the wait is then unknown.
- **Keys alternate** (the first key, the second, the first, …). Pair a key with its opposite, so focus does not reach the end of a row: a key that cannot move anything reads as "no response". The first key in `keys` is pressed first, so start with one that can move from where the focus is (in a right-to-left row that starts on its first card: `[LEFT, RIGHT]`).
- **Length:** about 0.75 s for each press of each key, plus 3 s for each key, doubled when a second round runs. Four keys with 50 presses go past the default 2 minutes, so raise `--timeout` ([CLI Reference](cli.md)).

#### Layers: `measure_layers`

`measure_layers` presses no key. It counts all layers and the layers that draw, and lists the 10 largest with their size, estimated memory, the browser's reasons, tag, id and classes. No page text is stored. Memory is the browser's size times 4 bytes, an estimate. A layer with no size that the browser says draws is counted but not listed among the 10 largest. `maxLayers` compares the layers that draw, and **belongs to one browser version**: the same page gives other counts in other versions, so set it again when the browser changes.

Checked on Chrome 159 and Chromium 63, not on a TV. What a report shows for these steps is in [Reports](reports.md#response-time-and-layers); the limits of browser targets are in [TV Compatibility](tv-compatibility.md#tizen-browser-targets-keys-text-and-focus).

### Cleanup (`finally`)

`finally` accepts only `terminate` and `press_dpad`. These steps run after every attempt, whatever happened, on their own 15-second budget, and they never replace an earlier failure. If one of them fails and the attempt had passed, the attempt becomes an `infrastructure_error`.

### New Actions

| Action | What it does | Android | iOS simulator |
|---|---|---|---|
| `open_link` | Opens a URL in the app `appId` (an allowed app). The URL is at most 2048 bytes, has a scheme and no whitespace; the schemes `file`, `content`, `javascript`, `intent` and `data` are refused. | `am start -W -a android.intent.action.VIEW -d URL APP`; an `Error:` line is `DRIVER_ERROR` | `xcrun simctl openurl` |
| `press_key` | Presses a system key, `repeat` times. On Android, [Enter can submit a form twice](#enter-submits-twice-on-android). | `enter`, `back`, `home`, `backspace`, `tab`, `search` | `home`, `enter`, `backspace`, `tab` (on TestingBot real iPhones, `backspace` needs a focused text field, otherwise `PRECONDITION_FAILED`; see [TestingBot](testingbot.md#9-capability-differences-from-a-local-emulator)); `back` and `search` are `UNSUPPORTED_CAPABILITY` |
| `hide_keyboard` | Hides the on-screen keyboard if one is shown; does nothing when none is, so it never leaves the screen. On Android it fails when the keyboard stays after Back. On iOS it uses the one Done or Hide keyboard button of the bar an app attaches above the keyboard (a SwiftUI keyboard toolbar or a UIKit `inputAccessoryView`), else the keyboard's own Done or Hide key, so whatever the app does on that button happens. A Done button of the page itself is never tapped. [A keyboard with no such key stays](#ios-keyboards-that-stay) (Return is never pressed): the step passes with the warning `keyboard still shown` in `run.json` and the report, and a later `tap` or `long_press` on a point under the keyboard fails with `PRECONDITION_FAILED`. An element under that keyboard is often missing from the accessibility tree: a later `tap`, `long_press`, `fill` or `erase_text` whose target is not found then fails with `ELEMENT_NOT_FOUND`, and its message adds that an on-screen keyboard is shown and the target may be under it. | One Back, only while a keyboard is shown | A tap on Done or Hide keyboard in the bar above the keyboard, else WDA keyboard dismiss with those keys (never Return) |
| `erase_text` | Without `chars`, clears the field; with `chars`, taps it, moves to the end and deletes that many characters. Needs the `fill` capability. | element clear / delete key | element clear / backspace |
| `clear_state` | Clears the app's data (`pm clear`). Needs `app_reset`; the app must be in `allowedApps`. | Supported | Supported: reinstalls the app (data, defaults and permissions reset; keychain items stay) |
| `launch` with `clearState: true` | Clears the data first, then launches. | Supported | Supported (as `clear_state`) |
| `launch` with `permissions` | Grants (`allow`), revokes (`deny`) or resets to "not asked" (`unset`) before launching: `location`, `camera`, `microphone`, `photos`, `notifications`, `contacts`, `calendar`. A permission the app never declared is ignored and recorded as a warning. | `pm grant` / `pm revoke`; `unset`: `pm revoke` and `pm clear-permission-flags … user-set user-fixed` | `simctl privacy grant\|revoke\|reset`; `notifications` is `UNSUPPORTED_CAPABILITY` |
| `launch` with `arguments` | Passes 1 to 32 values to the app: strings, integers, booleans or secrets. The app is always started fresh. | Intent extras on the launcher activity: `am start -W -S` with `--es` / `--ei` (or `--el` beyond 32 bits) / `--ez` | `simctl launch --terminate-running-process`, arguments `-key value` |
| `add_media` | Copies 1 to 10 files (`jpg`, `jpeg`, `png`, `gif`, `webp`, `mp4`, `mov`; each at most 50 MiB) into the device's gallery. Paths are relative to the test file's folder and cannot leave it; each file must exist when the file is validated. | `adb push` to `/sdcard/Pictures/Fahis/` and a media scan | `xcrun simctl addmedia` |

A step whose capability the target lacks fails the attempt before any step runs, like every other step, unless it is `optional` and `--allow-optional` is given. Every mutating action obeys the `allowedApps` policy. `terminate` is the Maestro `stopApp`.

```yaml
- id: add-photo
  add_media:
    files: [fixtures/shirt.jpg]
```

The same operations exist in [MCP](mcp.md#new-actions) with the same fields (`add_media` paths there are relative to the project folder).

#### iOS keyboards that stay

Most iPhone keyboards, such as the number pad, have no key that only closes them. `hide_keyboard` leaves the keyboard on screen, with the warning `keyboard still shown`, when:

- there is no Done or Hide keyboard key on the keyboard or in the bar above it;
- the key in the bar has another label: only `Done`, `Hide keyboard`, `تم` and `إخفاء لوحة المفاتيح` are recognised (letter case does not matter), because a button such as `Next` or `Submit` may do more than close the keyboard;
- the bar has two such keys with the same meaning, or the app draws the bar itself as part of the page.

What you can do: `tap` the app's own button if its label is different, or, in the app, add a Done button to the keyboard bar or place the next button above the keyboard. When Return is safe in that form, press it yourself with `press_key: {key: enter}`; a number pad has no Return key.

#### The Return key of the iPhone keyboard

Many forms are sent only by the blue or gray key at the bottom of the iPhone keyboard. Its name follows the field: Done, Go, Search, Send or Return. While the keyboard is up, `tap` that key by its id, which starts with a capital letter:

```yaml
- id: type-query
  fill: {target: {selector: {accessibilityId: search-field}}, text: "shoes"}
- id: send-query
  tap: {target: {selector: {accessibilityId: Search}}}
```

- The ids are `Done`, `Go`, `Search`, `Send` and `Return`. Do not use the label: the keyboard's label is in small letters (`done`), so `{role: button, label: {value: Done}}` does not find the key and ends with `ELEMENT_NOT_FOUND`. That selector finds the app's own Done button, also while the keyboard is up.
- If an element of the app has the same id, the selector fits both. Give the app's element another id, or use `press_key`.
- Do not put `hide_keyboard` before the tap. If it closes the keyboard, the key is gone. If the keyboard stays, as it usually does with Go, Search, Send and Return, the tap is refused with `PRECONDITION_FAILED`. In a field whose key is Done, `hide_keyboard` may press that key itself.
- When the app is laid out right to left (Arabic, for example), iOS can leave the key out of what it reports, although it is on the screen. It then lists the key at the other end of the row (id `more`) twice. It happens with an English and with an Arabic keyboard. The step fails with `ELEMENT_NOT_FOUND`, and the message names `press_key` with `enter`, unless an element of the app has the same id: then that element is tapped. In right-to-left apps use `press_key: {key: enter}`, and follow it with a check of what the key should change.
- `press_key: {key: enter}` is the other way, and the first one to try: it does not have to find the key. On TestingBot's iPhone Duo it works in fields and web forms, but an app that listens for hardware key presses does not receive it ([TestingBot](testingbot.md#9-capability-differences-from-a-local-emulator)).

Proven on TestingBot with an app that counts what it receives: all five keys on iPhone 16 (iOS 26.5), iPhone SE 2022 (17.5) and iPhone Air (27.2), with an app's own Done button on the screen too. In left-to-right apps the key was always reported, also on iPhone 18 Pro (27.2). With an Arabic keyboard the ids stay the same (`Done`, `Go`) and only the labels change (`تم`, `اذهب`): a tap by id worked on iPhone 13 Pro (27.0) in English. With the app in Arabic (`testingbot.locale: ar`), when the focus moved between fields by taps, the key was missing in every test on iPhone 17 (27.0), iPhone 17e and iPhone Air (27.2), with an English or an Arabic keyboard; `press_key: {key: enter}` reached the app each time. When the fields were filled one after the other, the taps by id worked on iPhone Air and iPhone 15 Pro Max (26.6), and one tap failed on iPhone 16 (26.5). On iPhone SE 2022 (17.5) the key was reported in Arabic too. Simulators and iOS 18 were not checked.

#### Enter submits twice on Android

On Android, `press_key: {key: enter}` presses the Enter key, as a physical keyboard does. It is not the action button (Done, Search, Go) of an on-screen keyboard. In a text field Android calls the app's `OnEditorActionListener` when the key goes down and, if the listener returned `true`, again when it goes up. An app that submits on every call then submits twice, for example two sign-in requests, and the second can make the sign-in fail. Android's own `SearchView` does the same. It happens without Fahis too; hiding or showing the phone's keyboard and `inputMode` do not prevent it.

- In the test: `tap` the form's own button instead of pressing Enter. If an on-screen keyboard covers the button, use `hide_keyboard` first.
- In the app: keep your check of the listener's `actionId`, so that Next still moves to the next field. For the actions that submit, do it only when `event` is `null` (an on-screen keyboard's button) or is the first key down (`event.getAction() == KeyEvent.ACTION_DOWN && event.getRepeatCount() == 0`; holding Enter repeats the key down), and return `true` for the other Enter events too. This also fixes it for people with a physical keyboard. `SearchView` gives its query listener no `event`, so use `tap` there; its submit button is shown only if the app calls `setSubmitButtonEnabled(true)`.

Fahis does not send the field's action instead of the key: some apps that listen for the Enter key itself, and web forms with several fields, would then not get their Enter.

### Launch Arguments

Maestro's `launchApp: arguments` starts the app with a map of values it can read at startup. The Fahis `launch` step takes the same map:

- Keys match `[A-Za-z_][A-Za-z0-9_.]*` and are at most 128 bytes, so `com.example.EXTRA_ID` works. There are 1 to 32 entries.
- A value is a string (at most 4096 bytes, no control characters), an integer (64-bit, no fraction), a boolean, or `{secret: name}`.
- `${}` is replaced in string values.
- A running app is stopped first (Maestro's `launchApp` stops it too), so the values always reach a fresh start.
- Android passes them as intent extras. Read them with `getIntent().getStringExtra(key)`, `getIntExtra` (or `getLongExtra` for values beyond 32 bits) and `getBooleanExtra`.
- iOS simulators pass them as launch arguments. Read them with `UserDefaults.standard.string(forKey:)`, `integer(forKey:)` and `bool(forKey:)`, or from `ProcessInfo.processInfo.arguments` (`-key`, `value`).

Fahis always opens the app's launcher activity: naming another Android activity is not supported, because `allowedApps` allows apps, not activities, and iOS has no counterpart.

`setup` has no `arguments`: write `setup: { launch: false }` and start with a `launch` step.

Values never appear in `run.json`, logs or error messages; a secret is read when the step runs and is removed from the run record. On the device and the host, the values are command arguments (`adb shell`, `xcrun simctl`) while the launch runs.

```yaml fahis
schemaVersion: 1
name: Open a feed by id
status: validated
platforms: [android, ios]
app:
  android: com.example.podcasts
  ios: com.example.podcasts
variables:
  feedId: "42"
secrets:
  apiToken: PODCASTS_API_TOKEN
setup:
  launch: false
steps:
  - id: open-feed
    launch:
      appId: "$app"
      arguments:
        com.example.EXTRA_FEED_ID: "${feedId}"
        page: 2
        offline: true
        token:
          secret: apiToken
  - id: feed-title
    assert:
      predicate:
        kind: visible
        selector:
          accessibilityId: feed-title
```

## App Language (`setup.locale`)

`setup.locale` sets the app's language (a BCP-47 tag such as `ar`, `ar-SA` or `en`) before the app launches. Fahis applies it after `setup.reset: clear_data` and before `launch`, so a cleared app still starts in that language. It works on `android` (Android 13 / API 33 or newer, by the per-app language setting) and on `ios` simulators; on an older Android it fails with `UNSUPPORTED_CAPABILITY` and a message naming the API level, and `validate` refuses it for any other platform.

On Android the language stays set for the app after the test (use `locale: en` to go back); on iOS it applies to that launch only. With MCP `start_session` and `launch: false`, the locale applies to the next launch.

The same check in English and in Arabic, one file each:

```yaml fahis
schemaVersion: 1
name: Settings title in English
status: validated
platforms: [android]
app:
  android: de.danoeh.antennapod.debug
setup:
  reset: clear_data
  locale: en
steps:
  - id: open-settings
    tap:
      target:
        selector:
          text:
            value: "Settings"
  - id: settings-title
    assert:
      predicate:
        kind: text
        selector:
          resourceId: toolbar-title
        expected: "Settings"
```

```yaml fahis
schemaVersion: 1
name: Settings title in Arabic
status: validated
platforms: [android]
app:
  android: de.danoeh.antennapod.debug
setup:
  reset: clear_data
  locale: ar
steps:
  - id: open-settings
    tap:
      target:
        selector:
          text:
            value: "الإعدادات"
  - id: settings-title
    assert:
      predicate:
        kind: text
        selector:
          resourceId: toolbar-title
        expected: "الإعدادات"
```

Over MCP the same language comes from `start_session` with `locale` ([MCP Server](mcp.md)).

## Control Flow

Control flow is available in YAML tests only, never in MCP: a session is one agent's exploration, while a file must stay checkable before it runs. Every block is bounded, and what it does is recorded step by step.

### Flows (`run_flow`)

`run_flow` runs a list of steps, either inline (`steps`) or from a flow file (`file`, with `params`). Exactly one of `file` and `steps`. A `when` condition makes the block conditional.

A flow file is named `*.fahis-flow.yaml` (or `.yml`). It is parsed as strictly as a test and is never collected as a test by `fahis run`:

```yaml
schemaVersion: 1
kind: flow
name: Log in
params:
  user: {}                 # required
  password: {default: ""}  # optional, with a default
steps:
  - id: type-user
    fill:
      target:
        selector:
          accessibilityId: user-name
      text: "${user}"
```

and a test calls it:

```yaml
- id: login
  run_flow:
    file: flows/login.fahis-flow.yaml
    params:
      user: "${userName}"
    when:
      absent:
        resourceId: home-title
```

- `file` is relative to the calling file and must stay inside the project folder (symbolic links and `..` cannot leave it). A file may call another; a cycle is refused with the chain of names. At most 100 flow files per test.
- `params` are strings. A parameter without `default` is required; a name the flow does not declare is refused. Inside the flow, `${name}` is the parameter first, then the test's variables and captures. A parameter may not reuse the name of a variable, a capture or `app`. `params` are not allowed with inline `steps`.
- `when` has exactly one key: `visible: <selector>` (the element is on screen now), `absent: <selector>` (no element matches now) or `platform: [android]` (the test runs on one of these platforms). The condition is checked once, on a fresh observation, without waiting. A false condition makes the block `skipped` (reason `when_false`).
- Step IDs are unique inside each list, not across the file.

### `repeat`

```yaml
- id: open-closet
  repeat:
    times: 5                 # required, 1 to 100
    while:                   # optional predicate, checked before each pass
      kind: absent
      selector:
        resourceId: closet-fab
    steps:
      - id: tap-tab
        tap:
          target:
            selector:
              text:
                value: "دولابي"
```

`repeat` runs its steps up to `times` times. With `while`, it checks the predicate on a fresh observation before every pass and stops when it no longer holds. A failed step inside ends the block as failed. The block's result records `iterations` and `stopReason` (`while_false` or `times`). Running out of `times` while the condition still holds is not an error: add an assertion afterwards to prove the outcome.

### `skipIfAbsent`: Tolerating an Absent Element

```yaml
- id: dismiss-sheet
  tap:
    target:
      selector:
        text:
          regex: "Cancel|إلغاء"
  skipIfAbsent: true
  absentTimeoutMs: 1500
```

With `skipIfAbsent: true` a step whose selector matches nothing for `absentTimeoutMs` (0 to 120000, default 3000) ends as `skipped` (reason `absent`) and the test goes on. Anything else still fails normally: an ambiguous selector, a disabled target, a timeout while the element is present. A `state` in the selector is part of the match: a selector with `state: {enabled: false}` that finds only enabled elements matches nothing, so the step is skipped. A `wait` uses its own `timeoutMs` ([Waits and Assertions](waits-assertions.md#skipping-a-wait-that-finds-nothing)). While the foreground guard is on (the default), another app's screen is never the element's absence: a step that would be skipped but whose window ends with an app in front that is neither the app under test nor in `allowedApps` fails with `PRECONDITION_FAILED` ([Negative Tests](negative-tests.md#the-foreground-guard)). With `defaults.foregroundGuardMs: 0` such a step is skipped as before. It is not allowed on `assert` or on other actions.

`optional` is unchanged: it skips a step only when the target lacks the capability and `--allow-optional` is given, and never ignores a runtime failure. `skipIfAbsent` tolerates only a selector (its `state` included) that matches no element.

### `copy_text` and Captures

```yaml
captures: [workOutfit]
steps:
  - id: remember-work-outfit
    copy_text:
      target:
        selector:
          resourceId: piece-top
      from: text           # or name
      into: workOutfit
  - id: outfit-changed
    assert:
      predicate:
        kind: text
        selector:
          resourceId: piece-top
        expected: "${workOutfit}"
        negate: true
```

`copy_text` waits for its target to be one stable element, as an action does, and stores its full text (or name) in the declared capture. `${workOutfit}` can then be used in later steps, in every place `${}` works. A sensitive element is never read (`POLICY_DENIED`). A capture used before it is set fails that step with `INVALID_INPUT` (`capture ${workOutfit} is not set yet`). The captured value is recorded in the step's `value` in `run.json`, so do not capture text that should not appear in a report.

### Expansion

Variables, secrets and flow parameters are expanded when the file is loaded, in one pass, as before. A `${name}` that names a capture is left in place, and the step is marked as holding a capture; just before the step is dispatched the same single-pass expansion runs with the capture values, and only then are regular expressions compiled and selectors validated. `$${` stays a literal `${`.

### Results and IDs

Children of a block have the ID `parent/child`; each pass of a `repeat` is `parent[2]/child` (counting from 1); a flow inside a flow gives `a/b/c`. `expect.step` and the reports use these IDs. The block step has a result of its own: `passed`, `skipped` (`when_false`) or `failed` (a child failed), with `iterations` and `stopReason` for `repeat`. A `skipIfAbsent` step that found nothing is `skipped` with the reason `absent`.

### Counting Assertions

- Statically (`status: validated`, `fahis validate`): an `assert` inside an unconditional `run_flow` counts as the platform's required assertion. An `assert` inside a `when` block or a `repeat` does not, because it may never run.
- At run time: every executed, required `assert` counts, wherever it is. This is the [pass rule](#the-pass-rule).
- A `measure_response` step with `limitMs`, or a `measure_layers` step with `maxLayers`, counts as a required assertion, like an `assert`, unless the step is `optional`. Without that field it does not count.

### Limits

| Limit | Value |
|---|---|
| Nesting of `run_flow` and `repeat` | 8 levels |
| `repeat.times` | 1 to 100 |
| Steps executed in one attempt | 10 000 (then `INVALID_INPUT`: `step limit 10000 reached`) |
| Flow files per test | 100 |
| Flow file location | inside the project folder |

Fingerprints and `fahis heal` cover top-level steps only; a step inside a block is not repaired.

### Control Flow Example

This test starts the app from clean data with the location permission, opens a link, picks a city only when the pill is missing, taps a tab until a button shows, dismisses a sheet if there is one, and compares two outfits through a capture.

```yaml fahis
schemaVersion: 1
name: Closet with a loop, a skippable tap and a capture
status: validated
platforms: [android]
app:
  android: com.example.closet
variables:
  city: jeddah
captures: [workOutfit]
steps:
  - id: start
    launch:
      appId: "$app"
      clearState: true
      permissions:
        location: allow

  - id: open-city-link
    open_link:
      url: "https://example.com/app/city/${city}"

  - id: pick-city
    run_flow:
      when:
        absent:
          resourceId: city-pill
      steps:
        - id: tap-city
          tap:
            target:
              selector:
                resourceId: "city-${city}"

  - id: open-closet
    repeat:
      times: 5
      while:
        kind: absent
        selector:
          resourceId: closet-fab
      steps:
        - id: tap-tab
          tap:
            target:
              selector:
                text:
                  value: "دولابي"
        - id: settle
          wait:
            predicate:
              kind: visible
              selector:
                resourceId: closet-grid
            timeoutMs: 1000
          skipIfAbsent: true

  - id: dismiss-sheet
    tap:
      target:
        selector:
          text:
            regex: "Cancel|إلغاء"
    skipIfAbsent: true
    absentTimeoutMs: 1500

  - id: remember-work-outfit
    copy_text:
      target:
        selector:
          resourceId: piece-top
      from: text
      into: workOutfit

  - id: pick-sport
    tap:
      target:
        selector:
          resourceId: occ-sport

  - id: outfit-changed
    assert:
      predicate:
        kind: text
        selector:
          resourceId: piece-top
        expected: "${workOutfit}"
        negate: true
```


## Draft and Validated

`status: validated` is a promise: static validation must find nothing, or the file is rejected. The static rules are:

1. Every declared platform needs at least one required assertion: an `assert` step that is not `optional` and applies to that platform. Waits never count as assertions. A platform without one is reported as `platform android has no required assertion: add an assert step that always runs on android and is not optional (a wait does not count)`.
2. `setup.reset: clear_data` is not supported on `tvos`.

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

A draft with no finding becomes validated with `fahis validate --promote tests/`, which changes only its `status: draft` line (and prints `promoted: <file>`); review its assertions first. `fahis validate` prints `ok`, `draft` or `invalid` per file with each finding (`--json` gives `{"files": [...]}` with `path`, `status`, `valid` and `issues`).

## What an Export Produces

`save_test` and `fahis save` turn the session journal into YAML. The journal is redacted: text typed into a sensitive element is never recorded. The plain text of a fill is written in the file, by design: it is what the test types. To keep a value out, fill with `secretEnv`: the file then names only the variable.

- Steps are named `step-001`, `step-002`, and so on, in the order they ran.
- The exporter never adds an assertion. If the session had none, the result is a draft with the warning `no assertion step survived; add one before validating`.
- Calls that never started, and waits or assertions that failed, are left out with a warning. A mutation that failed or whose outcome was uncertain is kept and makes the file a draft.
- Consecutive waits that differ only in their timeout collapse into one, keeping the longest.
- A target gets the first persistent selector that matched a single element: `accessibilityId`, then `resourceId`, then `role` with `name`, then `role` with `text`; an input field never gets its text, which changes with what is typed: it gets its place instead (`role` alone, or `role` `within` the nearest ancestor with an id). When none is unique the file is a draft, and the warning says why.
- A `fill` that used `secretEnv` becomes a `secret` entry named after the lower-cased variable; a variable outside `allowedSecretEnv`, or a fill whose secret could not be resolved, makes a draft. Literal text containing `${` is escaped to `$${`.
- If the export would fail static validation, it is written as a draft with the reason in the warnings.

The output file must end in `.fahis.yaml` or `.fahis.yml` (or in `.fahis.ts` with `--format typescript`) and be inside the project. It is written whole or not at all. An existing file is refused unless `--overwrite` is given. `--format typescript` writes a `.fahis.ts` file instead ([TypeScript SDK](typescript.md)). The command prints the path, the status and the warnings.

## Running Tests

```sh
fahis run tests/ --target android-dev --retries 1 --report json,junit
```

All files are parsed and validated before any device is touched. A test runs on each selected target whose platform it declares. Without `--target`, the single configured `android`, `android-tv`, `ios` or `tizen` target is used; with several, `--target` is required (`INVALID_INPUT`). A test that no selected target can run is a failure (exit code `3`), never a skip.

| Flag | Default | Meaning |
|---|---|---|
| `--target NAME` | the only compatible target | Repeatable. |
| `--timeout DURATION` | `2m` | Deadline of one attempt. |
| `--retries N` | `0` | Retries after a failed attempt, 0 to 5. |
| `--tag TAG` | all | Repeatable; a test with any of the tags runs. No test selected: `INVALID_INPUT` (exit code `2`); a tag that selects nothing while another does: a warning. |
| `--var NAME=VALUE` | none | Repeatable; overrides a declared variable ([CLI Reference](cli.md#fahis-run---var)). |
| `--fail-fast` | `false` | Admit no new test after the first non-passing one. |
| `--allow-optional` | `false` | Skip `optional` steps whose capability is unsupported. |
| `--report FORMAT` | `json,junit` | `json`, `junit`, `html` ([Reports](reports.md)). |
| `--output DIR` | `.fahis/runs` | Run records go to `DIR/<runId>/`. |

`--headed` returns `UNAVAILABLE_FEATURE` (exit code `3`); it arrives in a later phase. `--workers`, `--record-baselines`, `--healing` and `--report html` are described in [scheduling](scheduling.md), [baselines](baselines.md), [repair](repair.md) and [reports](reports.md).

### How a Step Runs

- A `wait` or `assert` step observes the screen and evaluates the predicate; it never changes the app.
- A mutating step with a selector first waits until the selector resolves to exactly one element whose bounds are identical in two consecutive observations (bounded by `defaults.actionTimeoutMs`), then dispatches the action exactly once.
- On iOS, a `tap` on an element after which the app's tree does not change within about 1 second passes with the warning `the screen did not change within about 1 s of the tap`: a touchable layer that is not in the accessibility tree may have taken it ([Accessibility Limits](accessibility-limits.md)).
- A failed step stops the attempt; the remaining steps are recorded as `not_run`. Cleanup still runs.
- A step whose capability the target does not support fails the attempt before any step runs, unless it is `optional` and `--allow-optional` is given: then it is skipped.

### The Pass Rule

An attempt passes only when every step passed and at least one required assertion was executed (an `assert` step that is not `optional` and not in `finally`). A test with no executed assertion fails with `ASSERTION_FAILED` and the step `pass-rule`. Waits are synchronization, not proof. After the last step Fahis also checks once more that the app under test did not crash; a crash fails the test at the step `end-check` ([The Foreground Guard](negative-tests.md#the-foreground-guard)).

### Results

| Result | Meaning | Exit code |
|---|---|---|
| `passed` | The first attempt passed, or the test declares `expect` and failed exactly as declared (the console says `passed (expected failure at STEP: CODE)`). | `0` |
| `flaky` | An earlier attempt failed and a later one passed. Never reported as a plain pass. | `1` |
| `failed` | The test or the app failed: assertion, wait timeout, element not found, ambiguous selector, policy, unsupported capability and similar. | `1` |
| `infrastructure_error` | The device, driver or session failed, or a mutation's outcome is unknown. | `4` |
| `skipped` | Not run, because `--fail-fast` stopped admission or the run was cancelled. A skip is never coverage. | `0` |

A failure whose error is invalid input, a missing prerequisite or a security refusal keeps that class's exit code (`2`, `3`, `5`). A test whose mutation outcome is `unknown` is never retried. The run's exit code is the aggregate described in [CLI Reference](cli.md#exit-codes). Cancelling with Ctrl+C gives `130`.

### Negative Tests (`expect`)

A test with an `expect` block must fail, at the step and with the error code it names. It is how you prove that a seeded break is caught, without the test passing for the wrong reason. `result: failed` is required; `step` (a step ID, or `parent/child` inside a block), `errorCode` and `messageContains` narrow it. The test is attempted once, whatever `--retries` says. A test that passes, or fails somewhere else, fails. See [Negative Tests and Failure Evidence](negative-tests.md) for every field, the allowed codes, what never counts as an expected failure, the failure screenshot and the foreground guard.

## Reports

`fahis run` always writes `run.json`, the canonical run record, and by default also `junit.xml` and `report.html` (`--report json,junit,html,md` chooses the formats; `md` adds a short `report.md`). The folder `DIR/<runId>/` is created with mode `0700` and files with `0600`; a run record is immutable and an existing file is never overwritten. Secret values are removed from every text.

`run.json` holds `schemaVersion`, `runId`, `fahisVersion`, `startedAt`, `durationMs`, `exitCode`, `privacy`, a `summary` (`total`, `passed`, `failed`, `flaky`, `skipped`, `infrastructureError`) and the `tests`, each with its target, device, app, result, exit code, `requiredAssertionsExecuted`, capabilities, attempts with every step (`status`, `errorCode`, `outcome`, `check`), and artifacts.

`junit.xml` has one `testsuite` per target. A flaky test is a `failure` of type `FLAKY`, an infrastructure error is an `error`, and a skipped test stays `skipped`; each case carries the properties `fahis.result`, `fahis.attempts` and `fahis.requiredAssertionsExecuted`.

To render a finished run again:

```sh
fahis report RUN_ID --format junit --out report.xml
```

`--format` is `html` (default), `md`, `json` or `junit`; `--out` is required and never overwritten. `--open` is not available yet (`UNAVAILABLE_FEATURE`). See [Reports](reports.md).
