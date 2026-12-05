# Changelog

[العربية](CHANGELOG.md)

## Unreleased

### Added
- `launch` takes `arguments` (strings, integers, booleans or a secret), passed as intent extras on Android (the launcher activity is started fresh) and as launch arguments on iOS simulators, like Maestro's `launchApp: arguments`. See [YAML Tests](docs/en/yaml-tests.md#launch-arguments).
- iOS: a test can drive the system photo picker an app opens (see a photo, tap it, close the picker with `Cancel`) ([Apple Setup](docs/en/apple-setup.md#system-photo-picker)).
- `launch` permissions take `unset`: back to "not asked" on iOS simulators (`simctl privacy reset`) and Android (revoke and clear the user flags).

### Fixed
- Lower peak memory use when a failed step takes its masked screenshot: skip decoding when no sensitive fields are present, and mask supported decoded images in place.
- On Android, a crash that Android recovers into an earlier activity (the app restarts as a new process and is still in front) now fails the step at once with `PRECONDITION_FAILED` ("the app under test crashed …", naming the exception class) instead of a 30 s `WAIT_TIMEOUT`; `defaults.foregroundGuardMs: 0` turns this off.
- A node with a resource ID that holds only one element (for example an app bar whose toolbar shows only a title, or a Flutter `Semantics(identifier)` wrapper) is no longer dropped from the screen tree, on every platform, so `resourceId`, `accessibilityId` and `within` selectors find it (since 0.1.0). Snapshots now list such nodes, so element refs and keys below them differ from earlier versions; a ref below repeated identical rows (each with the same ID) is now refused with `STALE_REFERENCE` (`ambiguous ancestor`), as it already was for rows with several elements: use a selector there.
- An `exists` assertion whose selector matches no element now fails with reason `not_found` instead of `mismatch` (with a `text` or `name` selector it names the nearest elements); a `wait` on `exists` with `skipIfAbsent: true` is now skipped when its selector, `state` included, matches nothing at the timeout, as documented (since 0.1.0).
- iOS: React Native and Expo screens deeper than 50 levels lost their lower elements (a photo picker showed only a toolbar): Fahis now sets WebDriverAgent's snapshot depth to 62.
- The native Android demo shows `Waiting` (`انتظار` in Arabic) under its delay button while its 2 s timer runs, instead of an empty label. Fahis's own test suite no longer fails on a busy machine or an API 34 emulator: its timing checks now wait for events or use fake time, and a time limit only catches a hang.

## 0.1.4 (2026-12-05)

### Changed
- **Faster swipes on Android:** after a swipe, Fahis reads the screen every 100 ms without UiAutomator's idle wait until two reads show every element at the same place (the rule `swipe … until` already used), for at most 1.5 s, then goes on with the last read; an action that starts on a screen proven still this way needs no new read. On the native demo list a swipe step takes 1.43 s instead of 2.33 s (median of 5 runs each; Maestro 2.13.0 on the same device and list: 1.80 s per swipe).
- **Fewer reads before every action:** the stability check counts the previous step's read as its first observation (still two reads at least `pollMs` apart) and the action is sent against the read that passed the check instead of a third one.
- **Faster session start on Android:** the installed helper APKs are checked with `sha256sum` on the device instead of being copied to the computer, and the Unicode keyboard is set up while the helper starts. Opening a session (app launch included) and closing it went from 3.6–6.2 s to 1.9–2.6 s on the native demo.

### Fixed
- A one-shot `assert` right after a plain swipe no longer reads a list in the middle of its fling when the list stops within 1.5 s (a list still moving after that is read as it is).
- An action is no longer sent after two reads closer together than `pollMs` (possible when `actionTimeoutMs` is shorter than `pollMs`) or after a read that ended past `actionTimeoutMs`; it fails with `ACTION_TIMEOUT` instead.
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
