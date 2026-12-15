# Evidence: TestingBot real devices (Android and iOS)

What it shows: Fahis runs its YAML tests on physical Android phones and iPhones in TestingBot's device cloud. On Android,
the core contract and Arabic suite on the native demo app and a set of AntennaPod scenarios passed on a physical Pixel 8.
On iOS, the iOS demo contract suite passed on a physical iPhone 16 with iOS 26.5 ([iOS](#ios-run-2026-12-15-on-fc7b89f)).
TestingBot's own pass/fail verdict agreed with Fahis in each final run. It is cloud evidence only: no phone or iPhone
connected to a local USB port was driven.

## Android run 2026-12-08 on a59427b

Device: TestingBot `deviceId` 46, `Pixel 8`, model number `GKWS6`, Android 17, real device. TestingBot gave a different
physical unit to each session (serials `3B200DLJH0000X` and `3A201FDJH0035C`). TestingBot plan: Free Trial,
`max_concurrent_mobile: 1`.

### How it ran

`fahis` was built from the branch with `go build ./cmd/fahis`. The demo APK came from `examples/demo-native-android/build.sh`.
The credentials were read from the macOS Keychain inside the command and never printed:

```sh
TESTINGBOT_KEY=$TESTINGBOT_KEY TESTINGBOT_SECRET=$TESTINGBOT_SECRET FAHIS_T10_SECRET=<test secret> \
  ./fahis run <suite> --config fahis.config.json --target tb --lang en --report json,junit,html,md --output <dir>
```

The config had one target with a `testingbot` object: `appFile` (the APK), `deviceId: 46`, `name`. It also set
`privacy.sensitiveIds: ["password"]`, `privacy.failureScreenshots: "masked"` and `allowedSecretEnv: ["FAHIS_T10_SECRET"]`.
Every test in a suite ran in one pooled TestingBot session. Cloud video, screenshots and logs were off (the default).

### 1. Core contract and Arabic suite (demo native app)

Session `dd066a35a4da-456d4d7727db-acf617a7259c-179674060610-7173553`, TestingBot test 56218887, 7 min 56 s.
The suite has 20 tests:

- `core/native-arabic`: observation, tap, Arabic, diacritics, mixed text and digits `fill` with verified read-back, waits and assertions.
- `core/sensitive`: a `secretEnv` fill into the `password` field, then a seeded failure with a masked failure screenshot.
  It is an `expect` test, so it passes only when it fails at the seeded step.
- `negative/*`: 8 seeded false-pass checks that must fail (`expect: failed`). They cover a renamed or removed element,
  diacritics under `exact`, one letter changed, a digit form, a covered tap, a slow screen and the wrong screen. There
  are also 4 controls that must pass.
- `parity/*`: swipe and swipe-until, `textMatch` `ar` against `exact`, Arabic-Indic digits, a sub-flow, and an action
  sequence (deep link, `fill`, `erase_text`, keys, `open_link`, `clear_state`, relaunch). `swipe-end` is designed to fail
  (`ELEMENT_NOT_FOUND`), and `actions-keyboard` checks that a tap under the on-screen keyboard is refused.

Result lines:

```text
passed               F/core/native-arabic.fahis.yaml [tb]
passed (expected failure at seeded-failure: ASSERTION_FAILED) F/core/sensitive.fahis.yaml [tb]
passed (expected failure at check: ASSERTION_FAILED) F/negative/diacritic-exact.expect.fahis.yaml [tb]
passed (expected failure at check: ASSERTION_FAILED) F/negative/digit-form.expect.fahis.yaml [tb]
passed               F/negative/error-empty-email.fahis.yaml [tb]
passed               F/negative/error-wrong-password.fahis.yaml [tb]
passed               F/negative/exposed.fahis.yaml [tb]
passed               F/negative/greeting-ar.fahis.yaml [tb]
passed (expected failure at tap-covered: PRECONDITION_FAILED) F/negative/hidden.expect.fahis.yaml [tb]
passed (expected failure at check: ASSERTION_FAILED) F/negative/one-letter.expect.fahis.yaml [tb]
passed (expected failure at check: ASSERTION_FAILED) F/negative/removed.expect.fahis.yaml [tb]
passed (expected failure at wait-slow: WAIT_TIMEOUT) F/negative/slow.expect.fahis.yaml [tb]
passed (expected failure at check: ASSERTION_FAILED) F/negative/wrong-screen.expect.fahis.yaml [tb]
passed (expected failure at open-list: PRECONDITION_FAILED) F/parity/actions-keyboard.expect.fahis.yaml [tb]
passed               F/parity/actions-tb.fahis.yaml [tb]
passed               F/parity/digits.fahis.yaml [tb]
passed               F/parity/flow.fahis.yaml [tb]
passed               F/parity/matching.fahis.yaml [tb]
passed (expected failure at chips-end: ELEMENT_NOT_FOUND) F/parity/swipe-end.expect.fahis.yaml [tb]
passed               F/parity/swipe.fahis.yaml [tb]
20 tests: 20 passed, 0 failed, 0 flaky, 0 infrastructure_error, 0 skipped
```

TestingBot's record of the session (`GET /v1/tests/<sessionId>`): `success: true`, `status_message: "20 passed, 0 failed"`,
`groups: ["fahis"]`.

The step refused under the keyboard (`actions-keyboard`, step `open-list`) reported
`PRECONDITION_FAILED`, outcome `not_started`, with the message `tap target is covered by the on-screen keyboard at its tap
point; nothing was dispatched (hide the keyboard first, e.g. press_key back)`.

### 2. AntennaPod

The AntennaPod debug APK (`de.danoeh.antennapod.debug`) came from Fahis's AntennaPod benchmark build. The benchmark
tests are private (AntennaPod is GPL-3.0), so only the facts are recorded here.

Session `7f11d7e6d4e0-b3502f0ecdc0-2f2bfd66376f-179674110959-54961727`, TestingBot test 56219139, 3 min 39 s.

Result lines:

```text
passed               AP/AboutFragmentTest/testAboutNavigation.fahis.yaml [tb]
passed               AP/AboutFragmentTest/testContributors.fahis.yaml [tb]
passed               AP/AboutFragmentTest/testLicenses.fahis.yaml [tb]
passed               AP/AboutFragmentTest/testPrivacyPolicy.fahis.yaml [tb]
passed               AP/QueueFragmentTest/testKeepEmptyQueueSorted.fahis.yaml [tb]
passed               AP/QueueFragmentTest/testLockEmptyQueue.fahis.yaml [tb]
passed               AP/QueueFragmentTest/testSortEmptyQueue.fahis.yaml [tb]
7 tests: 7 passed, 0 failed, 0 flaky, 0 infrastructure_error, 0 skipped
```

Executed: the 7 scenarios above. The app starts from a fresh install, so each one first reaches its screen through the
bottom navigation (More → Settings → About, or the Queue tab).

Excluded: 21 scenarios. The benchmark seeds their data (feeds, tags, a download log, the navigation-drawer setting and
Arabic feed data) with an Espresso fixture run through `am instrument`. TestingBot refuses `am` on real devices, so this
seeding cannot run there:

- NavigationDrawerTest ×2 and BottomNavigationTest: they need the drawer-mode preference.
- SubscriptionFragmentTagsTest ×5, FeedSettingsTest, TextOnlyFeedsTest and ShareDialogTest: they need seeded feeds.
- DownloadLogTest ×4: it needs a seeded download log.
- BenchArabicMatchTest ×7: it needs seeded Arabic feed data. The demo suite above covers Arabic matching.
- BenchErrorPathsTest ×4: it needs seeded feeds. The demo suite above covers error paths and seeded negatives.

### Privacy checks

- Secret sweep: `grep -rlF -- "$v"` for the TestingBot key, the secret and the test's `FAHIS_T10_SECRET` value (read into
  the process, never echoed) over both run directories, the artifacts directories and the archived runs → no file.
- TestingBot's record of the demo session (`status_message`, name, build) does not contain the test secret.
- The masked failure screenshot of `core/sensitive` is written under the run's `failures/` folder with the password field masked.

### Trial minutes

The two sessions above, the earlier run on 44a20b5 (below) and the plan-time and keyboard probes used about 27 of
the trial's 60 minutes (3600 s at the start, 1971 s left after the last run).

### Earlier run on 44a20b5 (part 1): two bugs found and fixed

The first live run on the same device class found two Fahis bugs. Both are fixed on a59427b and the run above checks both:

- TestingBot's verdict counted an expected failure (`expect`) as a failure. Fahis reported 17/20 and TestingBot
  `9 passed, 11 failed` (session `9bd44497…-11521096`). Fixed in 26b7ef6: the cloud verdict uses the test's own result.
- A tap on a target under the stock on-screen keyboard went to the keyboard and was reported `confirmed`. On emulators the
  Fahis IME shows no keyboard, so this was never seen there. Fixed in a59427b: before a tap or long-press, the Android
  driver reads the keyboard's touchable region (`dumpsys window InputMethod`) and refuses the action when the point is
  inside it. This works the same way on local devices.

## iOS run 2026-12-15 on fc7b89f

Device: TestingBot real iPhone 16, iOS 26.5, picked by the pattern `device: "iPhone*"`, `version: "26*"` (TestingBot
gave an iPhone 16 to each session). TestingBot plan: Open Source Plan, `max_concurrent_mobile: 2`.

`fahis` was built with `go build ./cmd/fahis`. The app is the iOS demo app (`examples/demo-native-ios`) built for a
device without signing and zipped as an unsigned `.ipa` ([iOS Real Devices](../docs/en/testingbot.md#13-ios-real-devices));
TestingBot re-signed it. No Apple Developer account was used. The credentials were read from the macOS Keychain inside
the command and never printed:

```sh
TESTINGBOT_KEY=$TESTINGBOT_KEY TESTINGBOT_SECRET=$TESTINGBOT_SECRET FAHIS_DEMO_PASSWORD=<test secret> \
  ./fahis run qualification/testingbot-ios-suite --config fahis.config.json --target tbios --lang en --report json,junit,html,md --output <dir> --timeout 5m
```

The config had one target, `platform: "ios"`, with a `testingbot` object: `appFile` (the `.ipa`), `device: "iPhone*"`,
`version: "26*"`, `locale: "ar-SA"`, `name`. It also set `privacy.sensitiveIds: ["password"]`,
`privacy.failureScreenshots: "masked"` and `allowedSecretEnv: ["FAHIS_DEMO_PASSWORD"]`. All 11 tests ran in one pooled
session. Cloud video, screenshots and logs were off (the default).

### iOS demo contract suite

Session `cf3455d4845b-ec0b849bf84a-b7d71669c37a-179730815537-59396310`, TestingBot test 56518386, 12 min 26 s.
Fahis: **11 passed, 0 failed** (2 of them are designed failures that passed by failing as their `expect` says).
TestingBot verdict: `success`, "11 passed, 0 failed".

| Test | What it checks | Result |
|---|---|---|
| `core/native-login` | Arabic `fill` with read-back, a `secretEnv` password fill, errors shown and cleared, a delayed element, navigation to a list and back | passed |
| `parity/actions-tb` | deep link, `fill`, `erase_text`, keys, relaunch | passed |
| `parity/deep` | deep link with query parameters | passed |
| `parity/digits` | Arabic-Indic and Western digits | passed |
| `parity/digits-fail.expect` | a seeded digit-form mismatch must fail with `ASSERTION_FAILED` | passed (failed as expected) |
| `parity/edit-menu-tb` | the system edit menu (label in Arabic, the app runs in `ar-SA`) | passed |
| `parity/flow` | a sub-flow | passed |
| `parity/matching` | `textMatch` `ar` against `exact` | passed |
| `parity/reset-tb` | `clear_state` (`app_reset`: remove and reinstall), relaunch, element present | passed |
| `parity/swipe` | swipe and swipe-until | passed |
| `parity/swipe-end.expect` | swipe-until past the end must fail with `ELEMENT_NOT_FOUND` | passed (failed as expected) |

`core/native-login` is `tests/e2e/testdata/ios/native-login`, and `parity/{matching,digits,flow,swipe,deep}` are
`tests/e2e/testdata/parity-ios`, run as they are. The other five are twins of simulator tests, changed only where real
iPhones on TestingBot differ (see the capability table in [iOS Real Devices](../docs/en/testingbot.md#13-ios-real-devices)).
`actions-tb` has no `home` key, no `permissions` and no `add_media` step. `edit-menu-tb` accepts the Arabic menu label.
`reset-tb` is new and checks `app_reset`. `digits-fail.expect` and `swipe-end.expect` are the designed-failure twins.
The suite as it ran is in [testingbot-ios-suite](testingbot-ios-suite/).

Not run: `parity-ios/actions`, replaced by `actions-tb`. `parity-ios/permissions`: permissions are unsupported on real
iPhones, and an `expect` twin cannot check `UNSUPPORTED_CAPABILITY`. `parity-ios/unsupported`: `clear_state` is
supported on TestingBot, and `reset-tb` replaces it. `parity-ios/picker`: it needs the simulator's sample photos.
`ios/flutter-unicode`: it uses the Flutter demo, a separate build.

### Bugs found live and fixed before this run

- 2026-12-08, 6b943fc: device and version patterns were sent to TestingBot unchanged, so no device was given (fixed in
  b81373b). `erase_text` erased nothing and `clear_state` broke the session (fixed in cdfd736).
- 2026-12-08, cdfd736: `finally: terminate` overran its cleanup time on a slow iPhone Air (fixed in 7869a54).
- 2026-12-15, 81e6182 (session `6266b0f5…-87835318`, 10 passed, 1 failed): `back` in the list screen's toolbar matched
  2 elements. iOS 26.5 puts an unnamed layer between SwiftUI's labelled wrapper and the button, so the wrapper rule did
  not see the repeat (fixed in 3616f23).
- 2026-12-15, d088cb7 (session `222a4134…-94548634`, 10 passed, 1 failed): the tap on that `back` still failed, because
  WDA's lookup by identifier returns both the wrapper and the button with the same frame. The driver now tells them apart
  by element type (fixed in fc7b89f).
- The "devices are busy, session queued" warning was printed on every test that reused the pooled session. It now
  appears only on the test that waited for the device (d088cb7).

### Privacy checks

- Secret sweep: a Python scan for the TestingBot key and secret over the run directories, the artifacts directory and
  the archived runs (including inside `.tgz` files) found no file.
- TestingBot's record of the session (`status_message`, name) does not contain the test secret.

### Minutes

The three suite runs on 2026-12-15 and two short probes used about 39 minutes of the Open Source plan
(776 + 798 + 746 s for the runs, 24 s for the probes).

## Caveats

- Differences from local Android (see [TestingBot](../docs/en/testingbot.md)): no Fahis IME (text goes through `set_text`
  with read-back), no local screen recording, no installs or `adb push` during a session, no permission changes, and no
  crash detection through `pidof`/`logcat`.
- The TestingBot dashboard links (`https://testingbot.com/members/tests/<id>`) are private to the account
  (`public: false`).
- One device model (Pixel 8, Android 17). Other models and Android versions on TestingBot have not been run.
- One iPhone model (iPhone 16, iOS 26.5). Other models and iOS versions on TestingBot have not been passed: on
  2026-12-08 an iPhone Air with iOS 26.2 took 5 to 13 s per step.
- iOS on TestingBot differs from the simulator as the capability table in
  [iOS Real Devices](../docs/en/testingbot.md#13-ios-real-devices) says: `permissions`, `media_push`, installs during a
  session and local video are unsupported, and the home key does not leave the app.
