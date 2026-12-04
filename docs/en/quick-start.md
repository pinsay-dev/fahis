---
topic: quick-start
title: Quick Start
---

# Quick Start

This guide walks through the whole workflow with Fahis on Android: check your environment, start an emulator, install and launch an app, explore it with an AI agent over MCP, save a test, and replay it.

> **Status:** These commands are implemented on the integration branch. No release is published yet, so build `fahis` from source until the first release (see [Installation](installation.md)).

## Prerequisites

- `fahis` installed (see [Installation](installation.md)).
- Android SDK `adb` and an Android Virtual Device (AVD) available (see [Android Setup](android-setup.md)).
- A `fahis.config.json` file in your project with your target and `allowedApps` configured (see [Configuration](configuration.md)).

## 1. Check Your Environment

Run the diagnostics command (read-only):

```sh
fahis doctor --platform android
```

Review any `fail` items and follow their `fix` instructions before continuing. If you have no Android SDK, `fahis doctor --fix` can install a managed one after you review its plan and accept the licences (see [doctor --fix and SDK Licences](doctor-licenses.md)).

## 2. List Available Devices

```sh
fahis devices --platform android
```

This lists connected Android devices and available AVDs.

## 3. Start an Android Emulator

Start a named AVD headlessly (omit `--headed` for headless mode, or pass `--headed` to show the emulator window):

```sh
fahis device start fahis-api-35 --platform android
```

## 4. Install an Application

Install an APK onto a configured target. The package ID inside the APK manifest must be listed in `allowedApps` in `fahis.config.json`:

```sh
fahis app install ./app-debug.apk --target android-dev --replace
```

## 5. Launch and Stop the Application

```sh
fahis app launch dev.pinsay.fahis.demo --target android-dev
```

When finished:

```sh
fahis app stop dev.pinsay.fahis.demo --target android-dev
fahis device stop emulator-5554
```

## 6. Explore with an AI Agent (MCP)

Create the configuration and the agent instruction files, then point your agent at `fahis mcp`:

```sh
fahis init --platform android
fahis mcp --target android-dev
```

`fahis init` writes `fahis.config.json` and the instructions for Claude Code, Cursor and Copilot; edit the target in `fahis.config.json` to match step 4. See [MCP Server](mcp.md) for client setup, the tools and the safety rules.

## 7. Save, Validate and Run a Test

After a session, export it. The result is a draft until it has an assertion (see [YAML Tests](yaml-tests.md)):

```sh
fahis save SESSION_ID --out tests/login.fahis.yaml
fahis validate tests/
fahis run tests/ --target android-dev
```

`fahis run` writes `run.json` and `junit.xml` under `.fahis/runs/<runId>/`. Use the same commands in CI (see [Continuous Integration](ci.md)).

## Next Steps

- Configure targets and privacy defaults in [Configuration](configuration.md).
- Learn the [YAML Tests](yaml-tests.md) format and [Waits and Assertions](waits-assertions.md).
- Explore [Unicode Input](unicode-input.md) and [Arabic Matching Profiles](arabic-profiles.md).
