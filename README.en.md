# Fahis (فاحِص)

[العربية](README.md)

Fahis is an open-source, Arabic-first mobile and Smart TV test automation framework distributed as a single Go binary, with first-class Arabic matching profiles, Unicode input, and RTL diagnostics. An AI agent explores the app through MCP, and the tests it exports replay deterministically from YAML without calling an LLM.

Status: Under development: Phases 1, 2 and 3 are implemented on the integration branch; no release is published yet.

## What Works Now

- Android emulator foundation via `adb` and locked `appium-uiautomator2-server` APKs, and a secure Unicode IME (`dev.pinsay.fahis.ime`) that never uses `adb shell input text`.
- Observation distillation, automatic sensitive-data redaction, strict selectors, and Arabic matching profiles (`exact`, `nfc`, `ar-search`, `ar-legacy`).
- `fahis doctor` (read-only) and `fahis doctor --fix` (managed Android SDK installer with explicit licence acceptance), `fahis devices`, `fahis device start/stop`, `fahis app install/launch/stop`, `fahis completion`.
- Android TV on the emulator: DPAD navigation and focus, with `fahis doctor --fix --image --avd` installing the TV image ([Android TV](docs/en/android-tv.md)).
- `fahis mcp`: an MCP server over stdio or authenticated HTTP, with batches, request de-duplication and a read-only mode ([MCP Server](docs/en/mcp.md)).
- YAML tests: `fahis init`, `fahis save`, `fahis validate`, `fahis run`, with waits, assertions, retries, and JSON and JUnit reports ([YAML Tests](docs/en/yaml-tests.md), [Waits and Assertions](docs/en/waits-assertions.md), [Continuous Integration](docs/en/ci.md)).
- Signed release manifest tooling (`internal/trust`, `release/signmanifest`) and verified POSIX installer (`scripts/install.sh`).
- Phase 3 is implemented on the integration branch and not yet released: [resource scheduler](docs/en/scheduling.md), [locator repair](docs/en/repair.md) (`fahis heal`), [visual baselines](docs/en/baselines.md), [TypeScript SDK](docs/en/typescript.md), [offline HTML reports](docs/en/reports.md) (`fahis report --format html`), and artifact retention ([privacy](docs/en/privacy.md)).
- Bilingual Arabic/English documentation.

## Roadmap (Later Phases)

- **Phase 2 (remaining):** the npm/Scoop/Winget/PowerShell channels.
- **Phase 4:** iOS and tvOS (`simctl`, WDA, remote macOS workers).
- **Phase 5:** Samsung Tizen and LG webOS Smart TV web apps.

See the [Support Matrix](docs/en/support-matrix.md) for qualification status by phase.

## Install

No release is published yet. Homebrew, the verified POSIX installer, and GitHub Releases archives become available with the first release; until then build from source with `go build -o fahis ./cmd/fahis`. See [Installation](docs/en/installation.md) for the exact release install and verification procedures.

## Quick Start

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

## License

Licensed under [Apache-2.0](LICENSE).
