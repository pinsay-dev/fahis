---
topic: tv-setup
title: TV Setup
---

# TV Setup

> **Status:** Neither path has been tested on a physical TV (D49). Current tests cover vendor tool commands with a fake CLI,
> and headless Chrome tests on the `demo-web` app. See [TV Compatibility](tv-compatibility.md).

This guide describes preparing the host for two paths: Samsung Tizen and LG webOS. Fahis connects to the TV web app over CDP,
and installation and launch are done with the vendor tool you install on your machine.

## General rules

- Fahis does not bundle or download vendor tools. Install the tools yourself and make them available on `PATH`.
- The CDP connection is restricted to loopback. Fahis rejects any non-loopback address.
- The reference test app is `examples/demo-web`; see its [README](../../examples/demo-web/README.md).

## Samsung Tizen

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

`fahis doctor` runs three TV checks, only when you ask for the platform (`--platform tizen` or `--platform webos`);
otherwise they report `not_applicable`.

- `tizen.tools` (with `--platform tizen`): runs `sdb version` and `tizen version`. It fails if a tool is missing from
  PATH or prints no version. When both work it still warns, because Tizen TV 7.0 is unqualified on hardware (D49).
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
