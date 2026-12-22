---
topic: quick-start
title: Quick Start
---

# Quick Start

This guide walks through the whole workflow with Fahis on Android: check your environment, start an emulator, install and launch an app, explore it with an AI agent over MCP, save a test, and replay it.

> **Status:** These commands are available in Fahis 0.1.0 (see [Installation](installation.md)).

## With an AI Agent

The shortest path, when an AI agent (Claude Code, Cursor, Copilot) does the work for you:

1. Install: `npm i -g @pinsay/fahis`, or in a project `npm i -D @pinsay/fahis` and run `npx fahis` instead of `fahis`.
2. Check the computer with `fahis doctor`. If the Android SDK is missing, `fahis doctor --fix` installs a managed one; it prints a plan and writes each licence text to a file you can read before you accept (see [doctor --fix and SDK Licences](doctor-licenses.md)).
3. In your project folder, run `fahis init`. It writes `fahis.config.json`; for Claude Code `CLAUDE.md`, `.mcp.json` and `.claude/skills/`; for Cursor `.cursor/mcp.json` and `.cursor/rules/fahis.mdc`; for Copilot `.vscode/mcp.json` and `.github/copilot-instructions.md`. `--agents claude` writes for one agent; `--agents=` writes only `fahis.config.json`. Approve the `fahis` MCP server when your agent asks.
4. Add your app: `fahis target add <name> --apk <file> --avd <avd-name>` (see [CLI Reference](cli.md)). Start the emulator with `fahis device start <avd-name> --platform android`.
5. Ask the agent to explore the app and write tests. It reads the references with `fahis docs yaml-tests` (MCP tool `get_docs`).
6. Turn the drafts into validated tests: `fahis validate --promote tests/`.
7. Run them: `fahis run tests/ --target <name>`. The run prints the path of `report.html`; add `--report json,junit,html,md` for a short `report.md` you can paste into a message (see [Reports](reports.md)).

The numbered steps below do the same by hand.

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

Create the configuration and the agent files. `fahis init` writes `fahis.config.json`; for Claude Code `CLAUDE.md`, `.mcp.json` and `.claude/skills/`; for Cursor `.cursor/mcp.json` and `.cursor/rules/fahis.mdc`; for Copilot `.vscode/mcp.json` and `.github/copilot-instructions.md`; it also connects the MCP server for each agent it writes for. `--agents claude` writes for one agent; `--agents=` writes only `fahis.config.json`.

```sh
fahis init --platform android
fahis target add android-dev --apk ./app-debug.apk --avd fahis-api-35
```

Approve the `fahis` MCP server (`fahis mcp`) when your agent asks. `fahis target add` adds the app as a target and to `allowedApps`. Run `fahis mcp --target android-dev` yourself only for a client that `fahis init` does not configure. See [MCP Server](mcp.md) for client setup, the tools and the safety rules.

## 7. Save, Validate and Run a Test

After a session, export it. The result is a draft until it has an assertion (see [YAML Tests](yaml-tests.md)):

```sh
fahis save SESSION_ID --out tests/login.fahis.yaml
fahis validate --promote tests/
fahis run tests/ --target android-dev
```

A draft that passes validation becomes `status: validated` with `fahis validate --promote`; the exported assertions are yours to review first. `fahis run` writes `run.json`, `junit.xml` and `report.html` under `.fahis/runs/<runId>/` and prints the path of the HTML report (`report.md` too with `--report json,junit,html,md`). Use the same commands in CI (see [Continuous Integration](ci.md)).

## Next Steps

- Configure targets and privacy defaults in [Configuration](configuration.md).
- Learn the [YAML Tests](yaml-tests.md) format and [Waits and Assertions](waits-assertions.md).
- Explore [Unicode Input](unicode-input.md) and [Arabic Matching Profiles](arabic-profiles.md).
