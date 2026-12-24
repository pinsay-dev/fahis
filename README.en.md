<p align="center">
  <img src="https://raw.githubusercontent.com/pinsay-dev/fahis/main/docs/brand/fahis-lockup-gold.png#gh-light-mode-only" alt="فاحِص (Fahis): اختبار تطبيقات الجوال والتلفاز، بالعربية" width="320">
  <img src="https://raw.githubusercontent.com/pinsay-dev/fahis/main/docs/brand/fahis-lockup-gold-white.png#gh-dark-mode-only" alt="فاحِص (Fahis): اختبار تطبيقات الجوال والتلفاز، بالعربية" width="320">
</p>

# Fahis (فاحِص)

[العربية](README.md)

Fahis is an open-source, Arabic-first mobile and Smart TV test automation framework distributed as a single Go binary, with first-class Arabic matching profiles, Unicode input, and RTL diagnostics. An AI agent explores the app through MCP, and the tests it exports replay deterministically from YAML without calling an LLM. It works with or without the app's source code: black-box testing needs neither the source nor a test build, and giving the agent read access to the source makes writing tests faster ([measured](https://pinsay-dev.github.io/fahis/results/#round-2026-12-13-antennapod-ai-authoring)).

<p align="center">
  <a href="https://pinsay-dev.github.io/fahis/"><img src="docs/media/fahis-demo.gif" width="880" alt="An AI agent writes two Fahis tests over MCP, with the app in English and then in Arabic, then fahis run replays both and they pass"></a>
</p>

Status: Fahis 0.1.18 is the current release (December 2026; 0.1.0 was the first). Phases 1 to 6 are implemented; see the [Support Matrix](docs/en/support-matrix.md) for what is qualified.

Benchmark and comparison with other UI test tools: https://pinsay-dev.github.io/fahis/

## What Works Now

- Android emulator foundation via `adb` and locked `appium-uiautomator2-server` APKs, and a secure Unicode IME (`dev.pinsay.fahis.ime`) that never uses `adb shell input text`. Releases after 0.1.9 contain this keyboard; 0.1.9 and earlier do not ([details](docs/en/unicode-input.md)).
- Observation distillation, automatic sensitive-data redaction, strict selectors, and Arabic matching profiles (`exact`, `nfc`, `ar-search`, `ar-legacy`).
- `fahis doctor` (read-only) and `fahis doctor --fix` (managed Android SDK installer with explicit licence acceptance), `fahis devices`, `fahis device start/stop`, `fahis app install/launch/stop`, `fahis completion`.
- Android TV on the emulator: DPAD navigation and focus, with `fahis doctor --fix --image --avd` installing the TV image ([Android TV](docs/en/android-tv.md)).
- `fahis mcp`: an MCP server over stdio or authenticated HTTP, with batches, request de-duplication and a read-only mode ([MCP Server](docs/en/mcp.md)).
- YAML tests: `fahis init`, `fahis save`, `fahis validate`, `fahis run`, with waits, assertions, retries, and JSON and JUnit reports ([YAML Tests](docs/en/yaml-tests.md), [Waits and Assertions](docs/en/waits-assertions.md), [Continuous Integration](docs/en/ci.md)).
- Signed release manifest tooling (`internal/trust`, `release/signmanifest`) and verified POSIX installer (`scripts/install.sh`).
- Phase 3 (in 0.1.0): [resource scheduler](docs/en/scheduling.md), [locator repair](docs/en/repair.md) (`fahis heal`), [visual baselines](docs/en/baselines.md), [TypeScript SDK](docs/en/typescript.md), [offline HTML reports](docs/en/reports.md) (`fahis report --format html`), and artifact retention ([privacy](docs/en/privacy.md)).
- TestingBot real devices (cloud): `fahis run` and `fahis mcp` on physical Android phones and iPhones with no local SDK, plus `fahis devices --testingbot` and `fahis doctor --testingbot` ([TestingBot Real Devices](docs/en/testingbot.md)).
- Bilingual Arabic/English documentation.

## Roadmap

- Homebrew tap, Scoop and Winget packages.
- Hardware qualification on physical devices (see the Support Matrix).

See the [Support Matrix](docs/en/support-matrix.md) for qualification status by phase.

## Install

Fahis 0.1.18 is published on npm (`npm install -g @pinsay/fahis`, or `npx @pinsay/fahis`) and as GitHub Releases archives with a signed manifest, installed and verified by the POSIX installer (`scripts/install.sh`) or the PowerShell installer (`scripts/install.ps1`). Homebrew, Scoop and Winget packages are not published yet. See [Installation](docs/en/installation.md) for the exact install and verification procedures.

## Quick Start

`fahis init` writes `fahis.config.json`; for Claude Code `CLAUDE.md`, `.mcp.json` and `.claude/skills/`; for Cursor `.cursor/mcp.json` and `.cursor/rules/fahis.mdc`; for Copilot `.vscode/mcp.json` and `.github/copilot-instructions.md`. `--agents claude` writes for one agent; `--agents=` writes only `fahis.config.json`.

```sh
fahis doctor --platform android
fahis device start fahis-api-35 --platform android
fahis app install ./app-debug.apk --target android-dev --replace
fahis init --platform android
fahis mcp --target android-dev            # your AI agent connects here
fahis save SESSION_ID --out tests/login.fahis.yaml
fahis validate tests/
fahis run tests/ --target android-dev
```

See [Quick Start](docs/en/quick-start.md) for the steps in order.

## Documentation

- [Documentation Index (English)](docs/en/index.md)
- [فهرس التوثيق (العربية)](docs/ar/index.md)

## Support Fahis

If Fahis helps you, press **Star** at the top of this page. It is the simplest way to support it, and a star helps others find it.

<p align="center">
  <a href="https://github.com/pinsay-dev/fahis/stargazers"><img src="docs/media/fahis-star.gif" width="480" alt="Press Star at the top of this page"></a>
</p>

Follow Fahis:

- News and updates on [LinkedIn](https://www.linkedin.com/in/moamen)
- New releases: **Watch → Custom → Releases** at the top of this page
- The site: https://pinsay-dev.github.io/fahis/
- Bugs and ideas: [Issues](https://github.com/pinsay-dev/fahis/issues)

## License

Licensed under [Apache-2.0](LICENSE).
