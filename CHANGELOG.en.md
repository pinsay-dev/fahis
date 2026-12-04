# Changelog

[العربية](CHANGELOG.md)

## 0.1.4 (unreleased)

### Added
- `launch` takes `arguments` (strings, integers, booleans or a secret), passed as intent extras on Android (the launcher activity is started fresh) and as launch arguments on iOS simulators, like Maestro's `launchApp: arguments`. See [YAML Tests](docs/en/yaml-tests.md#launch-arguments).

### Fixed
- On iOS, a session no longer fails to start when another WebDriverAgent (another tool, or another Fahis run) takes the same local port while Fahis starts its own (since 0.1.1). Fahis now claims WDA ports across its processes, sends nothing to a port until it has proven the listener belongs to the target simulator, and moves on to the next free port (up to 5 tries); otherwise it fails with `RESOURCE_LIMIT` and names the ports.

## 0.1.3 (2026-12-04)

### Fixed
- On Android, tapping a focused text field that opens the spell-check suggestions popup no longer fails the next step with `POLICY_DENIED` (since 0.1.0); multi-display devices keep the old refusal.

## 0.1.2 (2026-12-04): Maestro parity

Flows ported from Maestro now map to Fahis steps one to one. Details: [Maestro Migration](docs/en/maestro-migration.md), [Arabic Matching Profiles](docs/en/arabic-profiles.md), [Waits and Assertions](docs/en/waits-assertions.md), [Negative Tests](docs/en/negative-tests.md).

### Added
- **Text matching:** `contains` and `regex` on text selectors, with the default `ar` profile applied (diacritics, tatweel, alef, yeh and teh marbuta variants folded). Set `match: exact` to opt out. Arabic-Indic and Latin digits compare as equal.
- **New actions:** `open_link`, `press_key`, `erase_text`, `clear_state`, `launch` with permissions, and `add_media`.
- **Control flow:** `run_flow`, `repeat`, `skipIfAbsent` (tolerates absence only; an ambiguous or disabled target still fails), `copy_text` and captures.
- **`swipe … until`:** swipes until an element is visible, the list ends, or `maxSwipes` is reached.
- **`expect`:** a step that checks a condition.
- **Failure evidence:** a failed step saves evidence, with screenshots masked by default.

### Changed
- **Android observe** now runs over the adb wire protocol, which lowers CPU use.
- **Covered-tap check:** a tap whose target is covered by another element is waited for, then refused with `PRECONDITION_FAILED` (`covered`).

### Fixed
- `erase_text` now works in right-to-left fields on Android; a shown hint counts as an empty field.
