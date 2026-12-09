# Evidence: TestingBot real Android devices

What it shows: Fahis runs its YAML tests on physical Android phones in TestingBot's device cloud. The core contract and
Arabic suite on the native demo app and a set of AntennaPod scenarios passed on a physical Pixel 8, and TestingBot's own
pass/fail verdict agreed with Fahis. It is cloud evidence only: no phone connected to a local USB port was driven, and
no iPhone was driven (iOS on TestingBot is not built yet).

Device: TestingBot `deviceId` 46, `Pixel 8`, model number `GKWS6`, Android 17, real device. TestingBot gave a different
physical unit to each session (serials `3B200DLJH0000X` and `3A201FDJH0035C`). TestingBot plan: Free Trial,
`max_concurrent_mobile: 1`.

## Run 2026-12-08, task/fahis-testingbot at 92a21b7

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

The two sessions above, the earlier run on 12c33fa (below) and the plan-time and keyboard probes used about 27 of
the trial's 60 minutes (3600 s at the start, 1971 s left after the last run).

## Earlier run on 12c33fa (part 1): two bugs found and fixed

The first live run on the same device class found two Fahis bugs. Both are fixed on 92a21b7 and the run above checks both:

- TestingBot's verdict counted an expected failure (`expect`) as a failure. Fahis reported 17/20 and TestingBot
  `9 passed, 11 failed` (session `9bd44497…-11521096`). Fixed in 35b1724: the cloud verdict uses the test's own result.
- A tap on a target under the stock on-screen keyboard went to the keyboard and was reported `confirmed`. On emulators the
  Fahis IME shows no keyboard, so this was never seen there. Fixed in 92a21b7: before a tap or long-press, the Android
  driver reads the keyboard's touchable region (`dumpsys window InputMethod`) and refuses the action when the point is
  inside it. This works the same way on local devices.

## Caveats

- Differences from local Android (see [TestingBot](../docs/en/testingbot.md)): no Fahis IME (text goes through `set_text`
  with read-back), no local screen recording, no installs or `adb push` during a session, no permission changes, and no
  crash detection through `pidof`/`logcat`.
- The TestingBot dashboard links (`https://testingbot.com/members/tests/<id>`) are private to the account
  (`public: false`).
- One device model (Pixel 8, Android 17). Other models and Android versions on TestingBot have not been run.
