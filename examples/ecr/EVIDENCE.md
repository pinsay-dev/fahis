# Live ECR replays: Fahis Android emulator and iOS Simulators

Status: **18 runs done; 11 match the expected result, 7 do not** (the six iOS Tiny Todo runs and one Android native-login-ar run). Nothing was retried and no Fahis code was changed. This is the fourth run, against Fahis `ee68688` (see "First run", "Re-run 1" and "Re-run 2"). The iOS native-login-ar rows now all pass (with the `hide_keyboard` warning). The iOS Tiny Todo rows get past `fill` but fail at the next tap, which sits under the keyboard: a known Fahis limit (below), so these traces are not replayed on iOS. Fahis `T23` (after this run) adds a keyboard hint to that `ELEMENT_NOT_FOUND`; the rows above were recorded before it.

## Setup

| | |
|---|---|
| Date (UTC) | start 2026-12-15T08:47:39Z, end 2026-12-15T08:58:27Z (replays 08:50Z to 08:57Z) |
| Fahis | commit `ee68688` (branch `task/fahis-ecr-replay`), `fahis 0.0.0-dev (darwin/arm64, go1.27.4)`, built with `go build -o ~/tmp/fahis-ecr-live/bin/fahis ./cmd/fahis` |
| Tiny Todo | mobile-agent-testers `demo-app` at commit `9c921cb` (Expo 54, React Native 0.81.5), built locally, not committed here (same build as the earlier runs) |
| Host | macOS 27.2.1, arm64, Xcode 27.2 (27B52) |
| Android device | AVD `fahis-api-34` at `emulator-5580`, API level 34 (`getprop ro.build.version.sdk`) |
| iOS devices | Tiny Todo rows: simulator `fahis-ios-26` (iPhone 17, runtime iOS 26.5, 23F73; target `ios26`; no Apple Intelligence banner on screen before the replays). native-login-ar rows: simulator `fahis-ios-27-2` (runtime iOS 27.2; target `ios`). WebDriverAgent 16.16.0. Fahis warns that iOS 26.5 is not qualified |

Builds:

```sh
npm ci
npx expo prebuild -p android --no-install && (cd android && ./gradlew assembleRelease)   # release APK embeds the JS bundle
npx expo prebuild -p ios
env -u CPATH xcodebuild -workspace ios/TinyTodo.xcworkspace -scheme TinyTodo -configuration Release \
  -sdk iphonesimulator -destination 'generic/platform=iOS Simulator' -derivedDataPath ~/tmp/fahis-ecr-live/ios-dd CODE_SIGNING_ALLOWED=NO build
sh examples/demo-native-android/build.sh   # build/fahis-native-demo.apk
sh examples/demo-native-ios/build.sh       # build/DemoNativeIOS.app
```

The Tiny Todo APK and .app were built in the first run and reused; the two native demos and Fahis were rebuilt for this run.

Expected results: `mat-tiny-todo-first-task` pass, `mat-tiny-todo-one-tasks` bug (`counter-singular`), `native-login-ar` pass, on Android; on iOS the same, with `native-login-ar` possibly carrying the step warning "keyboard still shown".

## Results

Each row is one `fahis ecr replay` (run alone, one after the other). "Wall" is `time -p` real seconds; "Fahis steps" is the sum of the step durations in `run.json`. The result line is the first line of the replay's output.

| trace | platform (device) | run | result line | wall (s) | Fahis steps (s) | exit | as expected |
|---|---|---|---|---|---|---|---|
| mat-tiny-todo-first-task | android (fahis-api-34) | 1 | `pass  tiny-todo-first-task (fahis, 15409 ms)` | 15.50 | 13.3 | exit=0 | yes |
| mat-tiny-todo-first-task | android (fahis-api-34) | 2 | `pass  tiny-todo-first-task (fahis, 14504 ms)` | 14.52 | 12.9 | exit=0 | yes |
| mat-tiny-todo-first-task | android (fahis-api-34) | 3 | `pass  tiny-todo-first-task (fahis, 15046 ms)` | 15.06 | 13.6 | exit=0 | yes |
| mat-tiny-todo-first-task | ios (fahis-ios-26) | 1 | `FAIL  tiny-todo-first-task (fahis, 37688 ms)` | 37.81 | 32.3 | exit=1 | **NO** |
| mat-tiny-todo-first-task | ios (fahis-ios-26) | 2 | `FAIL  tiny-todo-first-task (fahis, 34589 ms)` | 34.71 | 31.5 | exit=1 | **NO** |
| mat-tiny-todo-first-task | ios (fahis-ios-26) | 3 | `FAIL  tiny-todo-first-task (fahis, 32939 ms)` | 33.06 | 29.8 | exit=1 | **NO** |
| mat-tiny-todo-one-tasks | android (fahis-api-34) | 1 | `bug   tiny-todo-one-tasks (fahis, 23015 ms)` | 23.03 | 21.4 | exit=0 | yes |
| mat-tiny-todo-one-tasks | android (fahis-api-34) | 2 | `bug   tiny-todo-one-tasks (fahis, 23803 ms)` | 23.82 | 22.2 | exit=0 | yes |
| mat-tiny-todo-one-tasks | android (fahis-api-34) | 3 | `bug   tiny-todo-one-tasks (fahis, 24178 ms)` | 24.19 | 22.6 | exit=0 | yes |
| mat-tiny-todo-one-tasks | ios (fahis-ios-26) | 1 | `FAIL  tiny-todo-one-tasks (fahis, 33082 ms)` | 33.21 | 30.0 | exit=1 | **NO** |
| mat-tiny-todo-one-tasks | ios (fahis-ios-26) | 2 | `FAIL  tiny-todo-one-tasks (fahis, 35260 ms)` | 35.38 | 32.1 | exit=1 | **NO** |
| mat-tiny-todo-one-tasks | ios (fahis-ios-26) | 3 | `FAIL  tiny-todo-one-tasks (fahis, 34645 ms)` | 34.77 | 31.3 | exit=1 | **NO** |
| native-login-ar | android (fahis-api-34) | 1 | `pass  native-login-ar (fahis, 7718 ms)` | 7.73 | 6.3 | exit=0 | yes |
| native-login-ar | android (fahis-api-34) | 2 | `FAIL  native-login-ar (fahis, 3844 ms)` | 3.86 | 2.4 | exit=4 | **NO** |
| native-login-ar | android (fahis-api-34) | 3 | `pass  native-login-ar (fahis, 9501 ms)` | 9.51 | 8.1 | exit=0 | yes |
| native-login-ar | ios (fahis-ios-27-2) | 1 | `pass  native-login-ar (fahis, 36683 ms)` | 36.81 | 28.3 | exit=0 | yes |
| native-login-ar | ios (fahis-ios-27-2) | 2 | `pass  native-login-ar (fahis, 25406 ms)` | 25.53 | 19.9 | exit=0 | yes |
| native-login-ar | ios (fahis-ios-27-2) | 3 | `pass  native-login-ar (fahis, 27060 ms)` | 27.18 | 22.2 | exit=0 | yes |

## Divergences

Failed step of each non-matching row, verbatim from `run.json`:

- `mat-tiny-todo-first-task` and `mat-tiny-todo-one-tasks`, ios (`fahis-ios-26`), all 6 runs (exit 1): `target_not_found  step continue: ELEMENT_NOT_FOUND (fahis step s09)`; step `s09`, op `tap`, selector label `Continue`, message `selector matched 0 elements`, after 10 s. Steps `s03` to `s07` (the three `fill`s) passed. Step `s08` (`hide_keyboard`) passed with the warning: `keyboard still shown; no Done or Hide keyboard key (Return is never pressed); a later tap or long-press under the keyboard fails with PRECONDITION_FAILED`. A screenshot taken after the failure shows the sign-up form with all three fields filled and the keyboard still up; the `Continue` button is not on screen (it is under the keyboard). The tap guard did not answer `PRECONDITION_FAILED`: the element was not in the accessibility tree at all, so the step ended in `ELEMENT_NOT_FOUND`.
- `native-login-ar`, android (`fahis-api-34`), run 2 (exit 4, infrastructure): `action_failed  step open: DRIVER_ERROR (fahis step s01)`; step `s01`, op `launch`, message `unknown error: Cannot set AccessibilityNodeInfo's field 'mSealed' to 'true'`. Runs 1 and 3 of the same trace passed. Not investigated further.

`bug` rows (Android one-tasks, all three, expected): `oracle_failed  step search  oracle counter-singular: WAIT_TIMEOUT (fahis step s11-c2-wait)`, "This oracle was recorded as a bug, and the bug is still there."

Warnings on passing rows: on iOS native-login-ar (`fahis-ios-27-2`) runs 1 to 3, step `s06` (`hide_keyboard`) passed with the same warning as above (`keyboard still shown; no Done or Hide keyboard key (Return is never pressed); a later tap or long-press under the keyboard fails with PRECONDITION_FAILED`).

**Known limit (iOS keyboard).** On iOS an iPhone keyboard with no Done or Hide key cannot be hidden safely (Fahis never presses Return, which can submit a form). The step passes with the warning "keyboard still shown", and a later tap under the keyboard is refused with `PRECONDITION_FAILED`; when the target is not even in the accessibility tree (the Tiny Todo `Continue` button), the later step fails with `ELEMENT_NOT_FOUND`, and since `T23` its message adds "an on-screen keyboard is shown (hide_keyboard found no Done or Hide key); the target may be under it". Android hides the keyboard with Back. Tiny Todo's sign-up screen has no Done key, no scroll and no other way to close the keyboard, so its six iOS rows stay failed; the recorded `counter-singular` bug is shown on Android only here. It is shown on iOS only if the `measure-ecr-demo-app` workflow's macOS job reaches it; until then iOS bug proof is unproven.

## Re-run 2 (Fahis `3550efc`/`28fd2c6`, 2026-12-15 06:28Z to 06:36Z)

- Android: 9 of 9 as expected.
- iOS Tiny Todo (`fahis-ios-26`): 6 of 6 failed at `fill` with `DRIVER_ERROR` ("the action failed"); the React Native field dropped a letter. Fixed by `6561b5a` (fill retypes once, slower); this run gets past `fill`.
- iOS native-login-ar (`fahis-ios-27-2`): 3 of 3 failed at `keyboard` with `DRIVER_ERROR` (no Done or Hide key). Changed by `ee68688` (the step passes with a warning).

## Re-run 1 (Fahis `f15c790`, 2026-12-15 06:12Z to 06:20Z)

- Android: 9 of 9 as expected (the `bbede18` fix is confirmed).
- iOS Tiny Todo (`fahis-ios-26`): 6 of 6 failed at `fill` with `INVALID_INPUT` ("fill target has no identifier or label to find it by"); the field is a placeholder-only text field. Fixed by `28fd2c6` (a field is found by its placeholder).
- iOS native-login-ar (`fahis-ios-27-2`): 3 of 3 failed at `keyboard` with `DRIVER_ERROR` although `7b8ce3b` had been made; the keyboard has no Done key (see the known limit).

## First run (Fahis `a21b5f4`, 2026-12-15 05:36Z to 05:49Z)

All six Tiny Todo rows on Android failed, all six on iOS failed, native-login-ar passed 3/3 on Android and failed 3/3 on iOS (15 of 18 differed).
- Android Tiny Todo, `ELEMENT_NOT_FOUND` at step `password-field`: the empty secure field's hint was collected as its text and redacted, so the `Password` label never resolved. A Fahis bug, fixed in `bbede18`.
- iOS Tiny Todo, `PRECONDITION_FAILED` (springboard in front): the app crashes at launch on iOS 27.2 (`EXC_BREAKPOINT`; the app has no UIScene lifecycle, an upstream issue). The Tiny Todo rows run on an iOS 26.5 simulator since.
- iOS native-login-ar, exit 4 at `keyboard`: a fix was made in `7b8ce3b`; see Re-run 1.

## How to reproduce

```sh
# project folder with fahis.config.json = examples/ecr/fahis.config.json; targets: ios (the fahis-ios-27-2 UDID) and ios26 (the fahis-ios-26 UDID, app dev.pinsay.fahis.demo.nativeios); traces/ holds the three traces and their params files
adb -s emulator-5580 install -r -t <Tiny Todo release APK>; adb -s emulator-5580 install -r -t examples/demo-native-android/build/fahis-native-demo.apk
xcrun simctl install <fahis-ios-26 UDID> <TinyTodo.app>; xcrun simctl install <fahis-ios-27-2 UDID> examples/demo-native-ios/build/DemoNativeIOS.app
fahis ecr replay traces/<t>.trace.json --target <android|ios26|ios> --params traces/<t>.params.json --out compiled-<target> --report reports/<t>-<P>-<n>.json --platform <android|ios> [--app-ios dev.pinsay.fahis.demo.nativeios]
```

Tiny Todo traces run with `--target android` and `--target ios26`; native-login-ar with `--target android` and `--target ios --app-ios dev.pinsay.fahis.demo.nativeios`. The Tiny Todo params are mobile-agent-testers' own public test values (`NAME`, `EMAIL`, `PASSWORD`).
