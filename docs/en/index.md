---
topic: index
title: Documentation Index
---

# Fahis Documentation

Welcome to the documentation for Fahis (فاحِص), covering Fahis 0.1.0. Features planned for later phases are explicitly labeled with their target phase.

Arabic documentation: [فهرس التوثيق](../ar/index.md)

## Getting Started

- [Installation](installation.md) — npm, POSIX and PowerShell installers, GitHub Releases, building from source, and channels not published yet (Homebrew, Scoop, Winget).
- [Quick Start](quick-start.md) — From `fahis doctor` and an Android emulator to MCP exploration, saving a test, and replaying it.
- [Android Setup](android-setup.md) — Android SDK, `adb`, AVDs, headless mode, hardware acceleration, and `ADB_SERVER_SOCKET`.
- [Apple Setup (iOS and tvOS)](apple-setup.md) — `fahis-` simulators only, Xcode 27.2, WebDriverAgent 16.16.0, tvOS status, and unqualified physical devices.
- [TV Setup](tv-setup.md) — Host-installed Tizen and webOS tools, developer mode, debug launch, the inspector tunnel, and BACK keys.

## Core Reference

- [Doctor](doctor.md) — Environment checks, statuses, and read-only behavior.
- [doctor --fix and SDK Licences](doctor-licenses.md) — The managed Android SDK installer, its plan, licence acceptance, `--offline`, and what it refuses.
- [CLI Reference](cli.md) — Global flags, command table with status, and exit codes.
- [Configuration](configuration.md) — `fahis.config.json` example, precedence, and discovery rules.

## Agents and Tests

- [MCP Server](mcp.md) — `fahis mcp`: tools, envelopes, `requestId`, batches, read-only mode, HTTP transport, screenshots, and client setup.
- [YAML Tests](yaml-tests.md) — The `*.fahis.yaml` format, draft and validated, exports, `fahis validate`, `fahis run`, results, and reports.
- [Android TV](android-tv.md) — The TV image and AVD, `--platform android-tv`, DPAD and focus, the TV capability table, and emulator-only qualification.
- [Waits and Assertions](waits-assertions.md) — Predicate kinds (`text` contains/regex/negate, `digits`), the pass rule, wait timing, and swipe until visible.
- [Negative Tests and Failure Evidence](negative-tests.md) — Positive error-path checks versus `expect`, the failure report and screenshot, the foreground guard, and a comparison with Maestro.
- [Migrating from Maestro](maestro-migration.md) — A "Maestro → Fahis" table for every construct, the no-Latin-digits subflow before and after, and what Fahis does not do.
- [Replay Explore-Compile-Replay Traces](ecr-replay.md) — Turn traces from AI exploration (such as mobile-agent-testers) into Fahis tests and replay them on Android and iOS with no model.
- [Continuous Integration](ci.md) — A GitHub Actions example, exit codes, and the run folder.

## Arabic, Unicode, and Privacy

- [Unicode Input](unicode-input.md) — Android text input without `adb input text`, the Fahis IME security boundary, and verification states.
- [Arabic Matching Profiles](arabic-profiles.md) — The default `ar` profile and how to opt out, contains and regex matching, ID regexes, failure messages with the nearest candidates, and the `exact`, `nfc`, `ar-search`, and `ar-legacy` profiles.
- [Privacy and Redaction](privacy.md) — Redaction rules, screenshot/video policies (defaults off), and retention.

## Phase 3 Features

Released in Fahis 0.1.0.

- [Scheduling and Resources](scheduling.md) — Worker slots, the `resources` configuration, and the scheduling record in `run.json`.
- [Locator Repair](repair.md) — Locator failures, `heal propose` and `heal apply`, the patch format, scores and confidence.
- [Visual Baselines](baselines.md) — `visual_match`, baseline files and sidecars, comparison rules, and recording candidates.
- [TypeScript SDK](typescript.md) — `@pinsay/fahis-sdk`, its API, binary resolution, and TypeScript export.
- [Reports](reports.md) — JSON, JUnit, and the offline bilingual HTML report.

## Workers and Signing

- [Remote Workers](workers.md) — mTLS workers: certificates, the policy file, `worker serve` and `worker check`, leases, and the limits of this version.
- [TestingBot Real Devices](testingbot.md) — run tests and MCP sessions on physical Android phones in TestingBot's cloud: credentials, configuration, privacy defaults, CI.
- [Signing](signing.md) — Ed25519 release manifests, Apple simulator and device signing, Android helper APKs, and worker certificates.

## Architecture and Operations

- [Architecture](architecture.md) — High-level component diagram and Go package layout.
- [Troubleshooting](troubleshooting.md) — Common `adb`, emulator acceleration, UIA2, and shared-host issues.
- [Release Policy](release-policy.md) — Phased delivery, "unqualified on hardware", and signed release manifests.
- [Support Matrix](support-matrix.md) — Platform and device qualification status by phase.
- [TV Compatibility](tv-compatibility.md) — Tizen and webOS target versions, status per path, and the capabilities Fahis detects.

## Policies, Limits, and Contributing

- [Schema Policy](schema-policy.md) — Schema 1 is stable, unknown fields are refused, and newer major schemas are refused without reinterpretation.
- [RTL and Screen Geometry](rtl-geometry.md) — Physical directions, logical navigation, unknown layout direction, and what bounds do not prove.
- [Accessibility Limits](accessibility-limits.md) — What the accessibility tree can and cannot expose, Flutter and WebView limits, and what Fahis is not.
- [Contributing](contributing.md) — A short pointer to the full contributing guide and `scripts/check.sh`.
- [Benchmarks](benchmarks.md) — Placeholder: no measured figure is claimed yet.
- [Distribution Matrix](distribution-matrix.md) — Placeholder: no measured figure is claimed yet.
