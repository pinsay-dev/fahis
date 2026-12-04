---
topic: android-setup
title: Android Setup
---

# Android Setup

Phase 1 targets Android emulators using `adb` and the locked `appium-uiautomator2-server` APKs. No Node.js Appium server or host Java runtime is required to run Fahis.

## SDK and `adb`

Fahis uses an existing `adb` on your `PATH` or inside your configured Android SDK (`ANDROID_HOME` / `ANDROID_SDK_ROOT` / `--sdk-root`).

You can install the Android SDK platform-tools and emulator yourself, or let `fahis doctor --fix` install a managed SDK: a Go installer that places locked archives into `$FAHIS_HOME/android-sdk` without requiring `sdkmanager`, `avdmanager`, or Java (see [doctor --fix and SDK Licences](doctor-licenses.md)).

## AVDs and Headless Mode

- Managed AVDs (`doctor --fix`) use `ANDROID_AVD_HOME=$FAHIS_HOME/android-sdk/avd`.
- User AVDs remain in their existing locations and are never modified by Fahis.
- By default, `fahis device start` will start the emulator headlessly:

```text
emulator -avd NAME -no-window -no-audio -no-boot-anim
```

Pass `--headed` to omit `-no-window`.

## Hardware Acceleration per OS

Fahis never silently disables hardware acceleration. If acceleration is unavailable, `fahis doctor` reports it explicitly.

- **macOS:** Uses Apple Hypervisor.framework automatically on Apple Silicon (`arm64`) and Intel (`amd64`).
- **Linux:** Requires KVM (`/dev/kvm` accessible by your user, typically via the `kvm` group) and CPU virtualization enabled in BIOS/UEFI.
- **Windows:** Requires Windows Hypervisor Platform (WHPX) or Intel HAXM/AEHD enabled in Windows Features and BIOS/UEFI.

## Containers and VMs (`ADB_SERVER_SOCKET`)

When running Fahis inside a Linux Docker container or a Windows VM that cannot run nested virtualization, connect to an `adb` server running on the host machine.

On the host (for example, macOS), start `adb` listening on all interfaces on port `5037`:

```sh
adb -a nodaemon server
```

In a Linux container:

```sh
export ADB_SERVER_SOCKET=tcp:host.docker.internal:5037
fahis devices --platform android
```

In a Windows VM (replace the IP with your host gateway address):

```powershell
$env:ADB_SERVER_SOCKET="tcp:192.168.64.1:5037"
fahis devices --platform android
```

Note: Only expose the `adb` server on trusted local virtual networks. See [Troubleshooting](troubleshooting.md) if the device appears unauthorized or unreachable.
