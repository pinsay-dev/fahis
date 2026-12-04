# Changelog

[العربية](CHANGELOG.md)

## Unreleased

### Added
- iOS: a test can drive the system photo picker an app opens (see a photo, tap it, close the picker with `Cancel`); an `Image` that is an accessibility element is now tappable on Apple ([Apple Setup](docs/en/apple-setup.md#system-photo-picker)).
- `launch` permissions take `unset`: back to "not asked" on iOS simulators (`simctl privacy reset`) and Android (revoke and clear the user flags).

### Fixed
- iOS: React Native and Expo screens deeper than 50 levels lost their lower elements (a photo picker showed only a toolbar): Fahis now sets WebDriverAgent's snapshot depth to 62.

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
