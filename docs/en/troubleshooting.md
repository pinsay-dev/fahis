---
topic: troubleshooting
title: Troubleshooting
---

# Troubleshooting

Start every investigation with `fahis doctor --platform android` to inspect host prerequisites, `adb` state, and lock integrity.

## `adb` Device Shows `unauthorized`

1. Unlock the device or emulator screen and accept the USB debugging authorization prompt.
2. If the prompt does not appear, run `adb kill-server && adb start-server` and reconnect.
3. Confirm authorization with `adb devices` and `fahis devices --platform android`.

## `device … is no longer connected`

`device emulator-5554 is no longer connected (the emulator may have closed or crashed)` means the emulator or phone a session was using went away. Start it again (`fahis device start AVD --platform android`; for a phone, reconnect it), then start a new session or run again. An MCP session on that device is ended by Fahis; open a new one. A target with `avd` finds the restarted emulator even when its serial changed; a target with `device` must name the new serial.

## Emulator Hardware Acceleration Fails

Fahis never silently disables hardware acceleration.

- **Linux:** Verify `/dev/kvm` exists and your user belongs to the `kvm` group (`ls -l /dev/kvm`). Ensure virtualization (VT-x / AMD-V) is enabled in BIOS/UEFI.
- **Windows:** Enable Windows Hypervisor Platform (WHPX) or Android Emulator Hypervisor Driver (AEHD) in Windows Features, and ensure virtualization is enabled in BIOS/UEFI.
- **macOS:** Confirm you are running an emulator image matching your host architecture (`arm64` on Apple Silicon, `x86_64` on Intel).

## UIA2 Server Install Failures

Fahis installs the locked `appium-uiautomator2-server` and `androidTest` APKs into the target device. If installation fails:

- Check available storage on the emulator or device.
- Another version of the helper (newer or older, or signed by another key, e.g. left by Appium) is replaced by Fahis itself: it uninstalls `io.appium.uiautomator2.server` and `io.appium.uiautomator2.server.test`, installs the pinned ones, and `fahis run` prints `setup warning: replaced the automation helper …` (also in `run.json` under the attempt's `warnings`). Uninstall both packages by hand only if that uninstall fails, then retry. A helper that is part of the device's system image cannot be removed: use another device or system image.
- Confirm the cached APKs in `$FAHIS_HOME/cache/uia2/` match `drivers.lock.json` (run `fahis doctor --platform android`).

## iOS edit menu does not open

Use `long_press` on the field. A second `tap` opens the edit menu only when it lands on the caret, and Fahis taps the element's centre.

## Windows or Linux via Shared `adb` Server

When running Fahis in a Linux container or Windows VM against an emulator on a macOS host:

1. On the host, ensure `adb` was started with `-a` (`adb -a nodaemon server`), otherwise it only listens on `127.0.0.1`.
2. In the container or VM, verify `ADB_SERVER_SOCKET` is set (`tcp:host.docker.internal:5037` on Docker, or `tcp:<host-gateway-ip>:5037` in a VM).
3. Check that host firewall rules allow TCP port `5037` from the container/VM virtual network.
4. Confirm with `fahis devices --platform android`.

## iOS: Few Elements or Only Containers (`sparse_tree`)

Before this release, WebDriverAgent cut the tree at depth 50. React Native and Expo screens, and a photo picker over them, could show only a few containers. Update Fahis: it now sets the depth to 62. Anything deeper than 62 cannot be read by XCTest. Give the element an accessibility id higher in the app's view tree.
