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

## Emulator Hardware Acceleration Fails

Fahis never silently disables hardware acceleration.

- **Linux:** Verify `/dev/kvm` exists and your user belongs to the `kvm` group (`ls -l /dev/kvm`). Ensure virtualization (VT-x / AMD-V) is enabled in BIOS/UEFI.
- **Windows:** Enable Windows Hypervisor Platform (WHPX) or Android Emulator Hypervisor Driver (AEHD) in Windows Features, and ensure virtualization is enabled in BIOS/UEFI.
- **macOS:** Confirm you are running an emulator image matching your host architecture (`arm64` on Apple Silicon, `x86_64` on Intel).

## UIA2 Server Install Failures

Fahis installs the locked `appium-uiautomator2-server` and `androidTest` APKs into the target device. If installation fails:

- Check available storage on the emulator or device.
- Verify no conflicting older UIA2 package is installed with a different signing certificate; uninstall `io.appium.uiautomator2.server` and `io.appium.uiautomator2.server.test` and retry.
- Confirm the cached APKs in `$FAHIS_HOME/cache/uia2/` match `drivers.lock.json` (run `fahis doctor --platform android`).

## iOS edit menu does not open

Use `long_press` on the field. A second `tap` opens the edit menu only when it lands on the caret, and Fahis taps the element's centre.

## Windows or Linux via Shared `adb` Server

When running Fahis in a Linux container or Windows VM against an emulator on a macOS host:

1. On the host, ensure `adb` was started with `-a` (`adb -a nodaemon server`), otherwise it only listens on `127.0.0.1`.
2. In the container or VM, verify `ADB_SERVER_SOCKET` is set (`tcp:host.docker.internal:5037` on Docker, or `tcp:<host-gateway-ip>:5037` in a VM).
3. Check that host firewall rules allow TCP port `5037` from the container/VM virtual network.
4. Confirm with `fahis devices --platform android`.
