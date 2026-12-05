---
topic: doctor
title: Doctor Diagnostics
---

# Doctor Diagnostics

`fahis doctor` inspects your host environment, configuration, and platform prerequisites, reporting actionable results.

## Read-Only Behavior

Without `--fix`, `fahis doctor` is strictly read-only:

- It does **not** install SDKs, packages, or APKs.
- It does **not** launch UIA2 instrumentation, activate the Fahis IME, or boot emulators.
- Queries may invoke host tools such as `adb`, which may start its own local `adb` host daemon; this is distinct from mutating any device.

Automatic installation via `fahis doctor --fix` (the Go Android SDK installer, with explicit licence acceptance via `--accept-license ID=SHA256`) is described in [doctor --fix and SDK Licences](doctor-licenses.md).

## What Doctor Checks

- On macOS, whether the fahis binary carries the download quarantine flag (`host.gatekeeper`; see [Installation](installation.md)).
- Host OS, CPU architecture, RAM, CPU cores, and available disk space.
- Cache and configuration directory permissions.
- Build and `drivers.lock.json` integrity.
- Android SDK discovery, `adb` version, authorization, and device boot state.
- Emulator binary, AVDs, system images, and hardware acceleration.
- UIA2 server APK version and signature.
- Fahis Unicode IME availability and recovery state.
- Port and ownership conflicts.
- Checks for features that are not in use here (Xcode, `iproxy`, Tizen/webOS CLIs, remote worker TLS/policy) report `not_applicable`; with no remote worker configured the worker check says there is nothing to check.

## Hosts With No Android Emulator

The Android emulator does not run on every computer; for example Windows on ARM has no emulator build. There `fahis doctor` does not point to `--fix` (which would fail): its Android emulator check says `The Android emulator does not run on this computer (windows/arm64). Connect an Android phone with USB debugging on, or test on a Mac or a Windows or Linux x64 PC.`, and `fahis doctor --fix` refuses with the same message before it downloads anything. Use a phone: turn on USB debugging, connect it, accept the prompt on the phone, check `fahis devices --platform android`, and add the app with `fahis target add NAME --apk FILE --device SERIAL`.

## Result Fields and Statuses

With `--json`, each check emits an object containing:

`id`, `status`, `summary`, `evidence`, `fix`, `automatic`, `estimatedDownloadBytes`.

Possible statuses:

| Status | Meaning |
|---|---|
| `pass` | Prerequisite is satisfied. |
| `warn` | Non-blocking issue; does not fail `doctor` unless required compatibility is unknown. |
| `fail` | Missing or broken prerequisite; see `fix` for remediation steps. |
| `not_applicable` | Check does not apply to the current OS, platform filter, or phase. |

## Example

```sh
fahis doctor --platform android
fahis doctor --platform android --json
```
