---
topic: android-tv
title: Android TV
---

# Android TV

Fahis drives Android TV on the emulator with the same `adb`, UIA2 and MCP tools as a phone. Input is the remote's directional pad (DPAD) and the focused element instead of touch. Only the API 34 emulator is qualified; see [Qualification](#qualification).

## Install the TV Image and AVD

`fahis doctor --fix` installs the locked API 34 Android TV image and the AVD `fahis-tv-34` into the managed SDK ([doctor --fix and SDK Licences](doctor-licenses.md) explains the plan and licences):

```sh
fahis doctor --fix --platform android --yes \
  --image 'system-images;android-34;android-tv;arm64-v8a' \
  --avd fahis-tv-34 \
  --accept-license android-sdk-license=<sha256-from-the-plan> \
  --accept-license android-sdk-arm-dbt-license=<sha256-from-the-plan>
```

Take each licence ID and hash from the plan Fahis prints for your host, not from this page. Fahis never accepts a licence for you. The locked TV image is the `arm64-v8a` one; the TV AVD has a 1920x1080 screen and a DPAD. The image is large: it unpacks to about 8.7 GB. The plan's disk estimate counts the archives, the unpacked packages and the AVD's data partition, about 15.6 GB for the TV install on macOS arm64, so keep at least 16 GB free.

`--image` and `--avd` work only with `--fix` (otherwise `INVALID_INPUT`) and only with names in `drivers.lock.json`: the AVDs `fahis-api-35` (the default) and `fahis-tv-34`, and a system image of the same API level and tag as the AVD.

## Start the Emulator

```sh
fahis device start fahis-tv-34 --platform android-tv
```

Add `--headed` to see the emulator window. `fahis devices --platform android-tv` lists the running devices.

## A TV Target

Set `"platform": "android-tv"` on a target in `fahis.config.json`:

```json
{
  "targets": {
    "tv-dev": {
      "platform": "android-tv",
      "device": "emulator-5554",
      "app": "dev.pinsay.fahis.demo"
    }
  }
}
```

## How the Platform Is Detected

When a session opens, Fahis reads the device's `ro.build.characteristics`. If the list contains `tv`, the device is Android TV. The Google Android TV emulator images report only `emulator` there, so Fahis then checks `pm list features` for `android.hardware.type.television`; a device that declares it is Android TV. Anything else is a phone or tablet.

- A target that says `android-tv` on a device that is not a TV fails with `PREREQUISITE_MISSING`.
- A target that says `android` on a TV opens as `android-tv` and prints a warning.

## Capabilities on TV

| Capability | Android TV |
|---|---|
| `dpad` | Supported. |
| `focus` | Supported. |
| `tap`, `long_press` | Limited: touch exists only on emulators; use the DPAD. |
| `physical_swipe` | Unsupported: no touch screen on a TV. |
| `logical_navigation` | Unsupported: use the DPAD. |

The other capabilities are the same as on Android. A test that lists an unsupported capability under `requires` fails before any step.

## Moving and Reading Focus

- `press_dpad` presses `UP`, `DOWN`, `LEFT`, `RIGHT`, `SELECT`, `BACK` or `HOME`, with `repeat` from 1 to 20 (one key event per press). The same step exists in [YAML tests](yaml-tests.md) and in `execute_batch` ([MCP Server](mcp.md)).
- `get_focused_element` returns the one focused element (`ELEMENT_NOT_FOUND` when none is focused) and `texts`, the visible texts of that element and of what is inside it (an element with no text gives its accessible name; at most 20).
- `press_dpad` also sends the color keys `RED`, `GREEN`, `YELLOW` and `BLUE` (`KEYCODE_PROG_RED` … `KEYCODE_PROG_BLUE`). Most apps ignore them unless they handle these keys.
- The `focused` predicate in `wait` and `assert` checks the same state ([Waits and Assertions](waits-assertions.md)).
- After filling a form on a TV emulator, `tap` its button instead of pressing Enter: [Enter can submit twice](yaml-tests.md#enter-submits-twice-on-android).

### The Focus Rule on TV

UIA2 reports every view on the focus path as focused: a container stays focused while a card inside it owns the focus. On Android TV Fahis keeps only the deepest one: an element that has a focused descendant is not itself reported focused. When nothing deeper is focused, the container is the focus subject. If more than one element is still focused after that, `get_focused_element` fails with `DRIVER_ERROR` (`multiple focused elements`). Phones keep every reported focus.

### Right-to-Left Layouts

In an RTL layout (such as Arabic) focus search follows the layout direction, so `RIGHT` may not move focus where it does in an LTR layout. Check the layout direction first, or press `LEFT` for the next item in RTL.

## Example

The example starts from a cold launch of the Flutter demo app: it opens in Arabic (RTL), so it first chooses English (LTR) and opens Cards, then moves the focus with DOWN and RIGHT. The end-to-end suite replays it on the TV emulator.

<!-- fahis:example tv -->
```yaml fahis
schemaVersion: 1
name: TV focus moves to the next card
status: validated
platforms: [android-tv]

app:
  android-tv: dev.pinsay.fahis.demo

requires: [dpad, focus]

setup:
  reset: none
  launch: true

steps:
  # A cold launch opens Home in Arabic (RTL). Choose English (LTR) first, then open Cards: in an RTL layout
  # RIGHT does not reach the next card. Touch works on the emulator only; the buttons are selected by role and name.
  - id: choose-english
    tap:
      target:
        selector:
          role: button
          name:
            value: "EN"

  - id: open-cards
    tap:
      target:
        selector:
          role: button
          name:
            value: "Cards"

  - id: cards-visible
    wait:
      predicate:
        kind: exists
        selector:
          resourceId: card-1

  # Focus starts on the host view: DOWN reaches Back, the second DOWN reaches card-1.
  - id: focus-first-card
    press_dpad:
      key: DOWN
      repeat: 2

  - id: focus-next-card
    press_dpad:
      key: RIGHT

  - id: next-card-focused
    assert:
      predicate:
        kind: focused
        selector:
          resourceId: card-2
```


## Qualification

Android TV is qualified on the API 34 emulator only (`system-images;android-34;android-tv;arm64-v8a` on a macOS arm64 host). API 30 is a qualification target and is not yet qualified. Real TV hardware is unqualified on hardware: it needs a physical Android TV qualification before any stable claim. See the [Support Matrix](support-matrix.md).
