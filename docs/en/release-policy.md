---
topic: release-policy
title: Release Policy
---

# Release Policy

## Phased Support

Fahis is delivered in six phases. A platform or capability is advertised as supported **only** after its acceptance criteria pass. Features planned for later phases are explicitly labeled with their phase and return `UNAVAILABLE_FEATURE` (exit code `3`) until delivered.

- **Phase 1:** Android emulator foundation (CLI, config, `adb`/UIA2, secure Unicode IME, distiller, redaction, strict selectors, read-only doctor, Homebrew/POSIX/GitHub Releases).
- **Phase 2:** Stdio MCP, YAML export and deterministic replay, waits/assertions, Android TV DPAD/focus, `doctor --fix` Go Android SDK installer, npm/Scoop/Winget/PowerShell.
- **Phase 3:** Resource scheduler, reviewable locator repair (`heal`), visual baselines, TypeScript SDK, offline bilingual HTML report, artifact retention. Delivered on the integration branch; not released.
- **Phase 4:** iOS and tvOS (WDA, `simctl`, remote macOS workers).
- **Phase 5:** Samsung Tizen and LG webOS TV web apps (CDP + vendor CLIs).
- **Phase 6:** Benchmarks, clean-host distribution matrix, security review, qualified optional video, stable schema policy.

## Meaning of "Unqualified on Hardware"

When a platform or device class is marked **unqualified on hardware**, it means Fahis has not yet run and passed its hardware qualification suite on physical devices of that class. Emulators and simulators do not substitute for physical hardware qualification. Fahis never reports a hardware target as passed without real device test evidence.

## Signed Manifests and Dependency Locks

- Every distributable release includes `drivers.lock.json` pinning exact versions, URLs, SHA-256 digests, and redistribution policies. No downloader resolves `latest` or floating branches at runtime.
- Release archives are accompanied by `checksums.txt` and an Ed25519-signed release manifest verified by the installer and `internal/trust`.
- Fahis-owned code, helpers, demos, and documentation are licensed under Apache-2.0.
