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
- Later-phase checks (Xcode, `iproxy`, Tizen/webOS CLIs, remote worker TLS/policy) report `not_applicable` until their phases are delivered.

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
