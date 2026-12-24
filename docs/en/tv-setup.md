---
topic: tv-setup
title: TV Setup
---

# TV Setup

> **Status:** No path has been tested on a physical TV (D49). Samsung Tizen web apps run through `fahis run` and MCP in a browser (headless Chrome and Chromium 63, see [Support Matrix](support-matrix.md)); a TV through `sdb` is not wired yet. See [TV Compatibility](tv-compatibility.md).

This guide describes preparing the host for two paths: Samsung Tizen and LG webOS. Fahis connects to the TV web app over CDP,
and installation and launch are done with the vendor tool you install on your machine.

## General rules

- Fahis does not bundle or download vendor tools. Install the tools yourself and make them available on `PATH`.
- The CDP connection is restricted to loopback. Fahis rejects any non-loopback address.
- The reference test app is `examples/demo-web`; see its [README](../../examples/demo-web/README.md).

## Samsung Tizen in a browser

A `tizen` target with `devtools` is a **browser target**: Fahis drives the web app in a Chromium-based browser through its DevTools port, and `fahis run` and MCP run on it. No television is involved. Use it in CI and when you have no TV. TVs ship old browser engines, so you can also run the same suite on an old Chromium.

Start the browser with a DevTools port on loopback and the app's URL:

```text
chrome --headless=new --remote-debugging-port=9222 <app URL>
```

Then write the target in `fahis.config.json`:

```json fahis-config
{
  "schemaVersion": 1,
  "language": "en",
  "targets": {
    "tv": {
      "platform": "tizen",
      "app": "FahisDemo0.demoweb",
      "devtools": "http://127.0.0.1:9222",
      "page": "demo-web"
    }
  },
  "allowedApps": ["FahisDemo0.demoweb"]
}
```

or let Fahis write it:

```sh
fahis target add tv --platform tizen --app FahisDemo0.demoweb --devtools http://127.0.0.1:9222 --page demo-web
```

Set exactly one of `device` and `devtools` on a `tizen` target; `devtools` is refused with `worker`.

**Page selection.** `page` (optional) picks the page: a path segment or an http(s) URL prefix. Without it Fahis matches the path segment from the app id: a Tizen app id `<package>.<name>` (a 10-character package) matches `/<package>/` (`FahisDemo0.demoweb` matches `/FahisDemo0/`); any other `app` value is matched as `/<app>/`. When no page matches, the run fails with `PREREQUISITE_MISSING` and names the open pages (without query, fragment or user info); when more than one matches, with `AMBIGUOUS_SELECTOR`. One session drives one page: a second session on it gets `SESSION_BUSY`.

**Errors.** When the endpoint is down: `PREREQUISITE_MISSING`, "the DevTools endpoint http://127.0.0.1:9222 does not answer; start the browser with --remote-debugging-port=9222". A non-loopback endpoint or page WebSocket is `POLICY_DENIED`.

**Launch and reset.** `setup.launch: true` attaches to the open page with the warning "browser DevTools targets do not launch a .wgt: Fahis attached to the open page". With `initScript` set it reloads the page instead ([below](#a-script-before-the-app-loads)). `reset: clear_data`, the locale option and `launch` actions fail with `UNSUPPORTED_CAPABILITY`. `fahis app install|launch|stop` also refuse a browser target (`UNSUPPORTED_CAPABILITY`).

**Doctor.** `fahis doctor --platform tizen` checks each browser target's endpoint (`tizen.devtools.NAME`, see [Doctor checks](#doctor-checks)). A report from `fahis run --report json` names the browser: a test's `device` has `mode` (`devtools`) and `engine` (the browser's `/json/version` Browser string, for example `HeadlessChrome/63.0.3239.0`).

**An old engine.** [Tizen browser, Chromium 63](../../qualification/tizen-browser-chromium63.md) has the Dockerfile and the Chrome stand-in wrapper that ran the suite on Chromium 63.0.3239.0. A 2017 browser has known security holes: run it only in a container with no network, and only on the app under test.

**Limits of a browser target:**

- Headless Chrome and Chromium 63 runs qualify the browser path only, never a Samsung TV. Physical TVs stay `unqualified on hardware` until a suite runs on one and its evidence is in `qualification/`.
- A browser is not a TV: Samsung's JavaScript APIs (`tizen.*`, `webapis.*`, AVPlay, `tvinputdevice`) are absent, so an app that needs them needs a stub for browser runs ([`initScript`](tv-setup.md#a-script-before-the-app-loads)); DRM and AVPlay video, memory limits and TV performance are not represented.
- Key events are synthetic DevTools events sent to the page; they do not prove the app registered the key with `tizen.tvinputdevice.registerKey`.
- Chromium 63 on a desktop approximates a TV engine of that version; it is not the TV's browser build.
- Not supported: native Tizen apps, Smart Hub and system overlays, `HOME`, touch and swipes, video capture, app reset (`clear_data`), `.wgt` install and launch on a browser target, and `tizen.bat` on Windows. `unicode_input` is limited: Fahis edits the DOM value, not the TV's on-screen keyboard.
- The `sdb shell 0 debug` / `sdb forward` forms are still from Samsung's documentation and synthetic test data.

### Focus shown with a CSS class

Many TV web apps never move the browser's focus: they put a class on the lit element. Name that class in `focusClass`, without the dot:

```json
"tv": {
  "platform": "tizen",
  "app": "FahisDemo0.demoweb",
  "devtools": "http://127.0.0.1:9222",
  "page": "demo-web",
  "focusClass": "f"
}
```

The `focused` predicate, `state: {focused: true}` and `get_focused_element` then follow the class, and the browser's own focus is ignored. Hidden elements that keep the class do not count. When a row and a card inside it both have the class, the card is the focused one. When a dialog opens over a card that keeps the class, two elements are focused: [name the dialog with `within`](waits-assertions.md#two-focused-elements). The card's label is often in a child element, not on the card. `focused` with `text` then fails on the label, and the failure says that the label is inside the focused element and does not have focus itself. Fahis does not count it as focused: a focused row or list holds many labels, so a check for the wrong card would pass. To check a lit card that has no `id`, check that its title lies inside the focused element:

```yaml
assert: {predicate: {kind: within_bounds, selector: {text: {value: "Movies"}}, other: {resourceIdRegex: ".*", state: {focused: true}}}}
```

### A script before the app loads

An app that needs `window.tizen` or `webapis` finds neither in a browser. Put a stand-in in a file and name it in `initScript` (`"initScript": "stubs/tizen-stub.js"`):

```js
// stubs/tizen-stub.js: only what your app calls
window.tizen = {
  application: {
    getCurrentApplication: function () {
      return { appInfo: { id: 'FahisDemo0.demoweb' }, exit: function () {} };
    }
  },
  tvinputdevice: { registerKey: function () {}, unregisterKey: function () {} }
};
```

With `launch: true` (in YAML `setup.launch`, in MCP `start_session`) Fahis reloads the open page, and the file runs before the app's own scripts, in every document the page loads during that session and in frames that share the page's process; a cross-origin frame that runs in its own process does not get it. The reload restarts the app, so its state in memory is lost. With `launch: false` the page is left as it is and a warning says the script did not run. A missing or empty file, a file over 1 MiB, or a script this browser cannot parse fails with `INVALID_INPUT` and the page is not touched; write the stub in the JavaScript of the oldest engine you test on. An error thrown while the stub runs shows only in the browser's console. While `initScript` is in use, `alert`, `confirm` and `prompt` dialogs are dismissed, and a prompt to leave the page is refused (the page stays) except during Fahis's own reload. If the reloaded page is not the target's `page` (a redirect, for example), the session does not start: `PRECONDITION_FAILED`.

## Samsung Tizen

A TV through `sdb` (a target with `device`) is not wired yet: `fahis run` and MCP refuse it with `UNSUPPORTED_CAPABILITY`. The steps below describe what that path will use.

1. Install Tizen Studio CLI on the host so that `sdb` and `tizen` are available on `PATH`.
2. Turn on developer mode on the TV as Samsung documents, and connect the TV to the same network as the host.
3. Find the TV's serial with `sdb devices`.
4. Install the `.wgt` package. Fahis runs the command in this form:

   ```text
   tizen install -n <package-file-name>.wgt -s <serial> -- <package-file-directory>
   ```

   Fahis requires the package file to end in `.wgt`.
5. Launch the app in debug mode: `sdb -s <serial> shell 0 debug <appid>`. Fahis reads the debug port from the output
   (the pattern `port: N`).
6. Forward a local port to the TV port: `sdb -s <serial> forward tcp:<local> tcp:<tv-port>`. Fahis removes this
   forward when the session closes.
7. The Tizen BACK key is `XF86Back` with code `10009`.

> **Caution:** the `sdb shell 0 debug` and `sdb forward` forms and the debug-port output are based on Samsung's public
> documentation and on synthetic examples in the tests. They have not been checked against a real `sdb` tool (see T65 in
> the work log).

**CDP page selection:** Fahis selects the CDP page by the app's package id. If no page matches, or more than one page
matches, Fahis returns an error and does not guess a page.

**Windows:** `tizen.bat` is not qualified for use with Fahis on Windows.

## LG webOS

> **Current status:** webOS automation is not available. The stock `ares-inspect` 3.2.6 inspector tunnel listens on all
> network interfaces, not only on loopback. Fahis refuses that tunnel (`PolicyDenied`) before it runs any command, so
> step 6 below does not work until a loopback-bound transport is qualified.

1. Install `@webos-tools/cli` version `3.2.6` on the host. Fahis needs these five tools:
   `ares-install`, `ares-launch`, `ares-inspect`, `ares-setup-device`, and `ares-device`.
   Fahis has version-probe functions for the five tools (expected version `3.2.6`), but connections and reports do not call them yet; this is pending integration work.
2. Add the TV yourself with `ares-setup-device`. Fahis lists devices from `ares-setup-device --list` and never adds one.
3. Turn on developer mode on the TV as LG documents.
4. Install the `.ipk` package:

   ```text
   ares-install -d <device-name> <file>.ipk
   ```

   Before calling the tool, Fahis reads the `.ipk` file and checks the `Package` field in `control`. If the package ID does
   not match the requested app ID, Fahis refuses the operation before running any command on the device.
5. Launch the app with `ares-launch -d <device-name> <appid>`, and close it with `ares-launch -d <device-name> --close <appid>`.
6. Inspector tunnel: `ares-inspect -d <device-name> --app <appid>`. The tool picks a local port and prints it. Fahis reads
   the address from the output and accepts only `localhost` or `127.0.0.1`. Version `3.2.6` has a hidden option to set
   the port, `--host-port` (or `-P`), but Fahis does not use it: it lets the inspector choose the port. This step is
   currently disabled (see Current status above).
7. The webOS BACK key is `GoBack` with code `461`.

**Windows:** the `.cmd` shims that npm creates run through Node and the package's JavaScript entry point. This path has
not yet been run on Windows.

## Doctor checks

`fahis doctor` runs the TV checks only when you ask for the platform (`--platform tizen` or `--platform webos`);
otherwise they report `not_applicable`.

- `tizen.devtools.NAME` (with `--platform tizen`): one check per browser target. It passes when the DevTools endpoint answers (the evidence names the Browser string) and fails when it does not.

- `tizen.tools` (with `--platform tizen`): runs `sdb version` and `tizen version`. It fails if a tool is missing from
  PATH or prints no version. When both work it still warns, because Tizen TV 7.0 is unqualified on hardware (D49). It reports `not_applicable` when every `tizen` target is a browser target. Before you add a browser target it fails when `sdb` or `tizen` is missing; a browser-only setup does not need them: add the target first.
- `webos.tools` (with `--platform webos`): runs `--version` on the five `ares-*` tools. It fails if one is missing,
  warns if any is not 3.2.6 (the qualified version), and passes when all five are 3.2.6.
- `webos.inspector_transport` (with `--platform webos`): always fails in this release. The stock `ares-inspect` forwards
  the inspector on all network interfaces, and Fahis refuses it until a loopback-bound transport is qualified.

The tools are installed by you; the locked entries are `tizen-studio-cli` and `webos-tools-cli` in `drivers.lock.json`.

## Test app

The reference app `examples/demo-web` is a static web page with no build tool. The tests use it as a fixture because its
behavior is known. Its Tizen packaging (`config.xml`) and webOS packaging (`appinfo.json`) are in `examples/demo-web/packaging/`.

## Headless Chrome check

The `webtv` test starts Chrome with `--headless=new` and opens `examples/demo-web/index.html` over CDP. The test needs the
path to a Chrome executable in the `FAHIS_CHROME` variable; without it the test is skipped.

## Limits

- Native overlays, system UI, and TV system dialogs are never covered.
- HOME is not supported on TV web. Fahis rejects it with `UnsupportedCapability`.
- Video, touch, and gestures are not supported.
