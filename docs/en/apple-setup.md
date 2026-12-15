---
topic: apple-setup
title: Apple Setup (iOS and tvOS)
---

# Apple Setup (iOS and tvOS)

> **Status (Phase 4, in progress):** On macOS, `fahis run`, replay and MCP sessions work on `fahis-*` iOS simulators. tvOS is still at driver level: `fahis run` and MCP do not reach tvOS targets yet. This page describes what is qualified today and what is not.

Fahis drives iOS and tvOS through **Xcode simulators** on macOS only, using `xcrun simctl` and the locked **WebDriverAgent (WDA)**. No Node.js Appium server is required.

## What is qualified (D49)

| Item | Status |
|---|---|
| Xcode 27.2 (build 27B52) with the iOS 27.2 simulator | **Qualified**: a live run passed (simulator boot, WDA build and start, Arabic input `مرحبا بالعالم 123` reported `verified`) |
| tvOS 27.2 on the Apple TV 4K (4th generation) simulator | **Qualified on the simulator**: a live WDA run passed focus, SELECT and BACK (see below) |
| Other Xcode, iOS or tvOS versions | Unqualified; they may work, Fahis does not promise it |
| Physical iPhone and Apple TV | **Unqualified on hardware**: they need signing, `iproxy` and an on-device test run |

tvOS run result: `RIGHT`, `SELECT` and `BACK` pressed through the driver on `examples/demo-tvos`. The app is right-to-left in Arabic, so `RIGHT` keeps the focus on `card-1` and `LEFT` moves it to `card-2`; after `SELECT`, `selected-label` read "Selected: Card 2" (Arabic: "المختار: بطاقة 2"), and after `BACK`, `back-count` went from 0 to 1. tvOS has no touch: tap is unsupported there, and control is by focus and keys only.

## `fahis-` simulators only

- Fahis creates and drives only `fahis-*` simulators. Creating, booting, shutting down, deleting, installing an app on, launching an app on, terminating an app on, starting WDA on and leasing a simulator all require the `fahis-` prefix, and are refused with `POLICY_DENIED` before anything runs otherwise.
- Other simulators are listed by discovery and are never changed. Using an existing non-Fahis simulator is not supported in this version.
- The names used in the tests are `fahis-ios-27-2` and `fahis-tvos-27`.
- Fahis never uses bulk commands such as `simctl ... all`.

## Headless by default

Fahis boots the simulator without opening the Simulator app (`simctl boot` only), so no window appears. A headed start (`--headed`) opens the Simulator app, or open it yourself to watch.

## WebDriverAgent

- Locked version: `appium-webdriveragent` **16.16.0**, downloaded from the official npm tarball `https://registry.npmjs.org/appium-webdriveragent/-/appium-webdriveragent-16.16.0.tgz`.
- SHA-256 of the tarball (Fahis verifies it before any use and rejects a different hash or size):

```text
20d874be0e2893c2dc1c5652575d755018c9edb7e074ee49b58c23f34d7f493b
```

- WDA is built with `xcodebuild build-for-testing` without code signing, for the simulator only, and runs on a local port in the range 8100 to 8199. It is started with `USE_IP=127.0.0.1`, so it listens on the loopback address only; Fahis checks with `lsof` that the single listener is `127.0.0.1:<port>` and belongs to the simulator it started on, and stops the whole process group otherwise.
- The verified source and the build output live in Fahis's cache and never modify your project.

## Run tests on an iOS simulator

On macOS, `fahis run`, replay and MCP sessions drive an iOS simulator named `fahis-*`. tvOS targets are not covered by this section (see the [Support Matrix](support-matrix.md)).

1. Create and boot a simulator: `fahis device start fahis-iphone --platform ios`. The name must start with `fahis-`.
2. Build WebDriverAgent once: `fahis doctor --fix --platform ios --device fahis-iphone`. It downloads the locked WDA source (above) and builds it once. The first build takes minutes; replay needs no network after that.
3. Add a target under `targets` in `fahis.config.json`:

   ```json
   "iphone": { "platform": "ios", "device": "fahis-iphone", "app": "com.example.app" }
   ```

   `device` is the simulator name or its UDID. The `app` must be listed in `allowedApps`.

4. Install the app: `fahis app install path/to/App.app --target iphone`. The path is a `.app` directory, such as the one `examples/demo-native-ios/build.sh` builds.
5. Run the tests: `fahis run tests/ --target iphone`.
6. MCP: call `start_session` with `target: "iphone"`. `save_test` exports a YAML test that replays with `fahis run`.

What differs from Android:

- `setup.reset: clear_data` works on iOS simulators: Fahis reinstalls the installed app from a copy of its bundle (data, defaults and privacy answers start fresh; keychain items stay). It is not supported on tvOS. Fahis never fakes it by terminating and relaunching the app.
- `launch: true` starts the app fresh through WebDriverAgent (the app is relaunched for each session).
- No Unicode input method is needed: text is set directly in the field.
- One WebDriverAgent per simulator is reused for the whole `fahis run` or MCP server process, and it is stopped when that process exits.
- A WebDriverAgent left behind by a killed process is stopped by the next session on that simulator.

## Deep links on a new simulator

A new simulator asks "Open in <app>?" for a custom-scheme link opened with `simctl openurl`. Before `open_link`, Fahis pre-approves the scheme on the simulator when the app under test declares it in its `Info.plist` (`CFBundleURLTypes`), and only for that app. A scheme of another app is not approved: the prompt shows, and the observation names SpringBoard (refused by `allowedApps`). `http` and `https` are never approved. If the approval fails, the step passes with a warning.

## System photo picker

The picker an app opens is PHPicker, or `UIImagePickerController` (Expo's image picker uses it with `allowsEditing`). iOS draws it, but reports it inside the app under test's own accessibility tree, under the app's bundle id. Fahis therefore treats it as part of the app. No `allowedApps` entry is needed and none should be added. If iOS ever reports another app in front (SpringBoard, Photos), the observation names that app and the usual `allowedApps` refusal applies.

Use it like any other screen:

```yaml
- id: picker-shown
  wait:
    predicate:
      kind: visible
      selector: {role: button, name: {value: "Cancel"}}

- id: tap-photo
  tap:
    target:
      selector: {name: {regex: "Photo, [^,]* 2018, [^,]*"}}

# Legacy picker only: the crop screen after a photo
- id: choose
  tap:
    target:
      selector: {role: button, name: {value: "Choose"}}

# Or close the picker without a photo
- id: cancel-picker
  tap:
    target:
      selector: {role: button, name: {value: "Cancel"}}
```

- Photo cells have role `image` and a name such as `Photo, 30 March 2018, 10:14 PM`. Select them by `name` with a `regex` (a full match).
- A tap needs only a visible, enabled element, so a photo cell is tapped like a button although its role is `image`.
- iOS has no back key. Close the picker with its `Cancel` button.

### Deep trees

Fahis sets WebDriverAgent's `snapshotMaxDepth` to 62. WDA's default is 50, which cut React Native and Expo screens, so a picker over them showed only a toolbar. 62 is the deepest XCTest returns. Elements deeper than that cannot be seen by any XCTest-based tool.

### Permissions

`launch` with `permissions: {camera: unset}` puts the permission back to "not asked" (`simctl privacy reset`), so the app's own pre-permission screen and the system dialog appear again. `allow` and `deny` grant and revoke it. To start a test this way, set `setup: {launch: false}` and make the first step a `launch` with `permissions`:

```yaml
setup:
  reset: none
  launch: false

steps:
  - id: launch-unset
    launch:
      appId: $app
      permissions:
        camera: unset
```

## Apple agreements

Fahis accepts no Apple agreement on your behalf: not the Xcode license and not the developer program agreements. If Xcode asks you to accept the license, do it yourself (`sudo xcodebuild -license`) before running Fahis. Simulator work needs no paid developer account.

## Doctor checks

These five checks run only with `--platform ios` or `--platform tvos`. They are read-only: nothing is booted or installed. Without those platforms all five report `not_applicable`.

- `apple.xcode_select`: runs `xcode-select -p`; fails when no Xcode is selected.
- `apple.xcodebuild`: runs `xcodebuild -version`; passes on Xcode 27.2 (27B52), warns on another unqualified version, fails when it cannot run.
- `apple.simctl_runtimes`: reads `simctl list -j runtimes`; passes with a qualified runtime, warns when only unqualified runtimes are installed, fails when no iOS or tvOS runtime exists.
- `apple.wda_source`: compares the `appium-webdriveragent` entry in the drivers lock (version, SHA-256, size) with what this build was made for; fails on a mismatch.
- `apple.physical_signing`: always warns on macOS, because physical devices are unqualified.

On a host other than macOS all five report `not_applicable`.

## Requirements

- macOS with Xcode 27.2 and the iOS Simulator and tvOS Simulator platforms you need (`xcodebuild -downloadPlatform tvOS` downloads from Apple; Fahis does not download them).
- Enough disk space to build WDA (hundreds of megabytes).

See also: [Support Matrix](support-matrix.md) and [Troubleshooting](troubleshooting.md).

## Clearing app data

On a simulator, `clear_state` and `launch` with `clearState: true` reinstall the app from a copy of its installed bundle. The app's data, defaults and privacy answers start fresh; keychain items stay, as after a real uninstall. The app must already be installed.
