---
topic: tv-compatibility
title: TV Compatibility
---

# TV Compatibility

This table shows the status of the two TV paths in Phase 5: Samsung Tizen and LG webOS. For the setup steps see [TV Setup](tv-setup.md),
and for the meaning of each status see [Release Policy](release-policy.md).

## Table by vendor

| Item | Samsung Tizen | LG webOS |
|---|---|---|
| Target TV OS | Tizen 7.0 | webOS TV 6.0 (SPEC §5.5) |
| Host tools | `sdb` and `tizen` from Tizen Studio CLI; the lock entry `tizen-studio-cli` records 6.1 as the baseline (unqualified: the TV Extension build is not recorded). Fahis has version-probe functions, but connections and reports do not record tool versions yet (pending integration work). `tizen.bat` on Windows is not qualified | `@webos-tools/cli` 3.2.6: `ares-install`, `ares-launch`, `ares-inspect`, `ares-setup-device`, `ares-device`. On Windows, `.cmd` shims run through Node and the package's JavaScript entry point (not yet run on Windows) |
| Status | Unqualified on hardware (D49) | Unqualified on hardware (D49). webOS automation is not available: the stock 3.2.6 inspector tunnel listens on all network interfaces, so Fahis refuses it (`PolicyDenied`) until a loopback-bound transport is qualified |
| What is tested | Fake-CLI tests for `sdb` and `tizen` commands, `.wgt` parsing, and session tests | Fake-CLI tests for tool commands, recorded `--help` and `--version` output from 3.2.6, recorded `ares-setup-device --list` table, refusal of the inspector tunnel (`PolicyDenied`), and `.ipk` parsing |
| BACK key | `XF86Back` (10009) | `GoBack` (461) |
| Browser test | `demo-web` in headless Chrome over CDP when `FAHIS_CHROME` is set | `demo-web` in headless Chrome over CDP when `FAHIS_CHROME` is set |
| Browser target | `fahis run` and MCP on headless Chrome 159 and Chromium 63.0.3239.0 (qualified, no TV) | Not available |

Neither path has been run on a real TV or vendor tool. The fake-CLI tests check how Fahis behaves when the tools run;
they do not check how the tools themselves behave.

`fahis run` and MCP drive a `tizen` target with `devtools` (a browser target): see [Tizen browser, headless Chrome](../../qualification/tizen-browser-headless.md) and [Tizen browser, Chromium 63](../../qualification/tizen-browser-chromium63.md). They refuse a `tizen` target with `device` (a TV through `sdb`) with `UNSUPPORTED_CAPABILITY` ("tizen TV targets (a device through sdb) are not supported yet; …"). `fahis app install|launch|stop` refuse a browser target with `UNSUPPORTED_CAPABILITY`; on a `device` target they and `fahis device start --platform tizen` fail with `UNAVAILABLE_FEATURE`, and `fahis devices --platform tizen` lists no devices. The fake-CLI and driver tests above are Fahis's own Go tests, not runs on a TV.

## Capabilities as Fahis detects them

Fahis runs real tests against the web app (SPEC §5.6) and does not rely on the system version alone. The table below
describes the result the probe returns in the code. It is shared by both vendors.

| Capability | Result when the feature is present | Note |
|---|---|---|
| `tree` | Supported | Needs `Runtime.evaluate`; unsupported when it is missing |
| `dom` | Supported | Needs `Runtime.evaluate` |
| `focus` | Supported | Needs `Runtime.evaluate` |
| `layout_direction` | Supported | Needs `Runtime.evaluate` |
| `fill` | Supported | Editing field values through the DOM |
| `unicode_input` | Limited | DOM value editing only; no full keyboard simulation |
| `dpad` | Supported | Needs `Input.dispatchKeyEvent` and a configured BACK key; limited when BACK is not configured |
| `key_press` | Limited | Enter, back, backspace and tab only; needs `Input.dispatchKeyEvent`, unsupported when it is missing |
| `screenshot` | Supported | Needs `Page.captureScreenshot` |
| `tap` and `long_press` | Unsupported | Touch is not supported on TV web |
| `physical_swipe` and `logical_navigation` | Unsupported | Swipes and navigation by swiping are not supported |
| `video` | Unsupported | Not available on TV web |
| `app_install` and `app_reset` | Unsupported | App lifecycle is handled by the vendor tool |

## Tizen browser targets: keys, text and focus

These rules apply to a `tizen` target with `devtools` ([TV Setup](tv-setup.md#samsung-tizen-in-a-browser)).

`press_dpad` (YAML and MCP) also sends the color keys below. They work on Tizen browser targets, Android and Android TV (`KEYCODE_PROG_RED` … `KEYCODE_PROG_BLUE`). On Android, most apps ignore them unless they handle these keys. On a real Samsung TV an app gets a color key only after `tizen.tvinputdevice.registerKey`; a browser run does not check that.

| `press_dpad` key | Key code | `key` |
|---|---|---|
| `RED` | 403 | `ColorF0Red` |
| `GREEN` | 404 | `ColorF1Green` |
| `YELLOW` | 405 | `ColorF2Yellow` |
| `BLUE` | 406 | `ColorF3Blue` |

`press_dpad` (YAML and MCP) adds the media keys below, for Tizen only; other platforms refuse them with `UNSUPPORTED_CAPABILITY`.

| `press_dpad` key | Key code | `key` |
|---|---|---|
| `MEDIA_PLAY` | 415 | `MediaPlay` |
| `MEDIA_PAUSE` | 19 | `MediaPause` |
| `MEDIA_PLAY_PAUSE` | 10252 | `MediaPlayPause` |
| `MEDIA_STOP` | 413 | `MediaStop` |
| `MEDIA_FAST_FORWARD` | 417 | `MediaFastForward` |
| `MEDIA_REWIND` | 412 | `MediaRewind` |
| `MEDIA_NEXT` | 10233 | `MediaTrackNext` |
| `MEDIA_PREVIOUS` | 10232 | `MediaTrackPrevious` |

- `HOME` is refused on Tizen.
- `press_key` on Tizen accepts only `enter`, `back`, `backspace` and `tab`; `home` and `search` are refused.
- `erase_text` works on DOM fields; `chars: 0` clears the field.
- `fill` with `inputMode: ime` is refused.
- Focus: `<html>` and a `<body>` without `tabindex` never count as focused. With `focusClass` set, the elements with that class are the focused ones ([TV Setup](tv-setup.md#focus-shown-with-a-css-class)).
- Page language: a screen's `locale` and `layoutDirection` are read at `<body>` (inherited from `<html>`). When neither states a direction, they are read at the closest element that holds all the visible text. If an app sets them from its own script after loading, the first screen of `start_session` with `launch: true` may still show the page's initial values. Read the screen again after a `wait_for`.
- Zero-size boxes: an element is judged by itself, so contents that overflow a wrapper with no height or width are found. Contents that a box with `overflow: hidden` and no size clips away are not. A wrapper with an `id` stays in the tree for `within`, with `visible: false` and no text: check its contents, not the wrapper.
- `label:` matches an accessible name (`aria-label`, a `<label for>`, `alt` or `title`) or the element's own text; `name:` matches only the accessible name. For words shown on the page use `text: {value: "…"}`. An element's text is the text directly in it, not in its children.
- Timing: when an app reacts within a second or two (for example it opens its own keyboard when nothing is typed), send the key and the typing in one `execute_batch`: `{"actions": [{"op": "press_dpad", "key": "SELECT"}, {"op": "fill", "target": {"selector": {"resourceId": "search"}}, "text": "Fahis"}]}`. Separate MCP calls add the agent's own thinking time between them. In a YAML test the steps already follow each other at once.
- Keys right after a screen change: some apps ignore OK or Back for a short time after a screen opens, and Fahis presses within milliseconds. Wait until focus has been still for longer than that time, then press. `stableForMs` is a field of `wait`, beside `predicate`; MCP `wait_for` takes it too ([Waits and Assertions](waits-assertions.md#wait-timing)).

  ```yaml
  - id: ready
    wait: {predicate: {kind: focused, selector: {resourceId: card-1}}, stableForMs: 500}
  - id: open
    press_dpad: {key: SELECT}
  ```
- `no_overflow` uses the page's DOM metrics.

**Limits of a browser target:**

- Headless Chrome and Chromium 63 runs qualify the browser path only, never a Samsung TV. Physical TVs stay `unqualified on hardware` until a suite runs on one and its evidence is in `qualification/`.
- A browser is not a TV: Samsung's JavaScript APIs (`tizen.*`, `webapis.*`, AVPlay, `tvinputdevice`) are absent, so an app that needs them needs a stub for browser runs ([`initScript`](tv-setup.md#a-script-before-the-app-loads)); DRM and AVPlay video, memory limits and TV performance are not represented.
- Key events are synthetic DevTools events sent to the page; they do not prove the app registered the key with `tizen.tvinputdevice.registerKey`.
- Chromium 63 on a desktop approximates a TV engine of that version; it is not the TV's browser build.
- A slowed desktop is not a TV. `cpuSlowdown` slows the page's script only, not timers, network, graphics or memory.
- The measured slowdown can be lower **or higher** than the one asked for; Fahis does not promise an exact one. 4x gave 2.0x to 2.5x in an emulated Chromium 63 container. On Chrome 159 and in the Chromium 63 container the number was close to a second, separate measurement and never went over 4.2x for 4x. When it is much higher on another setup, the cause is not known. The report shows both.
- Numbers from different machines, browsers or slowdowns do not compare.
- Layer counts differ between browser versions, and between a desktop and a TV. A high count is a place to look, not proof.
- On Chromium 63 a layout change that looks the same can count as the first change, so a whole-page time can come too early. Use `in`.
- Read [Measuring speed on TV web](yaml-tests.md#measuring-speed-on-tv-web) before you trust a response time.
- Not supported: native Tizen apps, Smart Hub and system overlays, `HOME`, touch and swipes, video capture, app reset (`clear_data`), `.wgt` install and launch on a browser target, and `tizen.bat` on Windows. `unicode_input` is limited: Fahis edits the DOM value, not the TV's on-screen keyboard.
- The `sdb shell 0 debug` / `sdb forward` forms are still from Samsung's documentation and synthetic test data.

### Samsung TV keyboard: Done and Cancel

`press_dpad` (YAML and MCP) also sends the Done and Cancel keys of the Samsung TV keyboard, for Tizen browser targets only.

| `press_dpad` key | Key code | `key` |
|---|---|---|
| `IME_DONE` | 65376 | `Unidentified` |
| `IME_CANCEL` | 65385 | `Unidentified` |

Samsung documents the key codes only, in [Samsung's keyboard guide](https://developer.samsung.com/smarttv/develop/guides/user-interaction/keyboardime.html) (checked 2026-12-28). So the browser page reads `Unidentified`, the standard's name for a key with no name, in `event.key`.

- Tizen only. Every other platform refuses these keys with `UNSUPPORTED_CAPABILITY` and names the key, and no key is sent. `press_key` does not take them.
- **What it proves:** how your app reacts to that key code.
- **What it does not prove:** that a TV's keyboard opens, closes or sends the key; what the TV itself does to the text; or what `event.key` holds on a TV (Samsung does not document it). Read `keyCode` in your app, as Samsung's sample does.
- TVs from 2021 (Tizen 6.0) show no Cancel key, but some actions, such as Back, still arrive as Cancel.

## Coverage limits

- Native overlays, system UI, and TV system dialogs are never covered, by tests or by this description.
- HOME is not supported on TV web.
- The table describes the code and its tests. It is not proof of a run on a device. Physical TVs stay unqualified until the tests run on them.
