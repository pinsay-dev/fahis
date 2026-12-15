# Live ECR replays: Fahis Android emulator and iOS Simulators

Status: **18 runs done; 12 match the expected result, 6 do not (the six iOS Tiny Todo runs)**. Nothing was retried and no Fahis code was changed. This is the third run, against Fahis `28fd2c6` (see "First run" and "Re-run 1"). The iOS native-login-ar rows fail at `keyboard` as the lead's amendment predicted (known limit, below).

## Setup

| | |
|---|---|
| Date (UTC) | start 2026-12-15T06:28:22Z, end 2026-12-15T06:36:20Z (replays 06:30:43Z to 06:35:39Z) |
| Fahis | commit `28fd2c6` (branch `task/fahis-ecr-replay`), `fahis 0.0.0-dev (darwin/arm64, go1.27.4)`, built with `go build -o ~/tmp/fahis-ecr-live/bin/fahis ./cmd/fahis` |
| Tiny Todo | mobile-agent-testers `demo-app` at commit `9c921cb` (Expo 54, React Native 0.81.5), built locally, not committed here (same build as the earlier runs) |
| Host | macOS 27.2.1, arm64, Xcode 27.2 (27B52) |
| Android device | AVD `fahis-api-34` at `emulator-5580`, API level 34 (`getprop ro.build.version.sdk`) |
| iOS devices | Tiny Todo rows: simulator `fahis-ios-26` (iPhone 17, runtime iOS 26.5, 23F73; target `ios26`). native-login-ar rows: simulator `fahis-ios-27-2` (runtime iOS 27.2; target `ios`). WebDriverAgent 16.16.0. Fahis warns that iOS 26.5 is not qualified |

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

The Tiny Todo APK and .app were built in the first run and reused; the two native demos were rebuilt for this run.

Expected results: `mat-tiny-todo-first-task` pass, `mat-tiny-todo-one-tasks` bug (`counter-singular`), `native-login-ar` pass on Android; on iOS the same for Tiny Todo, and `native-login-ar` FAIL at step `keyboard` (known limit).

## Results

Each row is one `fahis ecr replay` (run alone, one after the other). "Wall" is `time -p` real seconds; "Fahis steps" is the sum of the step durations in `run.json`. The result line is the first line of the replay's output.

| trace | platform (device) | run | result line | wall (s) | Fahis steps (s) | exit |
|---|---|---|---|---|---|---|
| mat-tiny-todo-first-task | android (fahis-api-34) | 1 | `pass  tiny-todo-first-task (fahis, 15391 ms)` | 15.43 | 13.6 | exit=0 |
| mat-tiny-todo-first-task | android (fahis-api-34) | 2 | `pass  tiny-todo-first-task (fahis, 14199 ms)` | 14.22 | 12.6 | exit=0 |
| mat-tiny-todo-first-task | android (fahis-api-34) | 3 | `pass  tiny-todo-first-task (fahis, 14020 ms)` | 14.04 | 12.6 | exit=0 |
| mat-tiny-todo-first-task | ios (fahis-ios-26) | 1 | `FAIL  tiny-todo-first-task (fahis, 12010 ms)` | 12.13 | 7.2 | exit=4 |
| mat-tiny-todo-first-task | ios (fahis-ios-26) | 2 | `FAIL  tiny-todo-first-task (fahis, 9643 ms)` | 9.77 | 6.6 | exit=4 |
| mat-tiny-todo-first-task | ios (fahis-ios-26) | 3 | `FAIL  tiny-todo-first-task (fahis, 23051 ms)` | 23.18 | 20.0 | exit=1 |
| mat-tiny-todo-one-tasks | android (fahis-api-34) | 1 | `bug   tiny-todo-one-tasks (fahis, 23338 ms)` | 23.36 | 21.7 | exit=0 |
| mat-tiny-todo-one-tasks | android (fahis-api-34) | 2 | `bug   tiny-todo-one-tasks (fahis, 23422 ms)` | 23.44 | 21.9 | exit=0 |
| mat-tiny-todo-one-tasks | android (fahis-api-34) | 3 | `bug   tiny-todo-one-tasks (fahis, 23753 ms)` | 23.77 | 22.1 | exit=0 |
| mat-tiny-todo-one-tasks | ios (fahis-ios-26) | 1 | `FAIL  tiny-todo-one-tasks (fahis, 9066 ms)` | 9.19 | 6.6 | exit=4 |
| mat-tiny-todo-one-tasks | ios (fahis-ios-26) | 2 | `FAIL  tiny-todo-one-tasks (fahis, 9475 ms)` | 9.60 | 6.5 | exit=4 |
| mat-tiny-todo-one-tasks | ios (fahis-ios-26) | 3 | `FAIL  tiny-todo-one-tasks (fahis, 9502 ms)` | 9.63 | 6.5 | exit=4 |
| native-login-ar | android (fahis-api-34) | 1 | `pass  native-login-ar (fahis, 7477 ms)` | 7.49 | 6.1 | exit=0 |
| native-login-ar | android (fahis-api-34) | 2 | `pass  native-login-ar (fahis, 8629 ms)` | 8.64 | 7.2 | exit=0 |
| native-login-ar | android (fahis-api-34) | 3 | `pass  native-login-ar (fahis, 9561 ms)` | 9.58 | 8.1 | exit=0 |
| native-login-ar | ios (fahis-ios-27-2) | 1 | `FAIL  native-login-ar (fahis, 28075 ms)` | 28.20 | 20.9 | exit=4 |
| native-login-ar | ios (fahis-ios-27-2) | 2 | `FAIL  native-login-ar (fahis, 25730 ms)` | 25.85 | 18.0 | exit=4 |
| native-login-ar | ios (fahis-ios-27-2) | 3 | `FAIL  native-login-ar (fahis, 23700 ms)` | 23.82 | 18.1 | exit=4 |

## Divergences

Failed step of each non-matching row, verbatim from `run.json`:

- `mat-tiny-todo-first-task` ios (`fahis-ios-26`), runs 1 and 2 (exit 4, infrastructure): `action_failed  step name: DRIVER_ERROR (fahis step s03)`; step `s03`, op `fill`, errorCode `DRIVER_ERROR`, message `the action failed`.
- `mat-tiny-todo-first-task` ios (`fahis-ios-26`), run 3 (exit 1): `target_not_found  step password-field: ELEMENT_NOT_FOUND (fahis step s06)`; step `s06`, op `tap`, message `selector matched 0 elements` (this run got past `s03`).
- `mat-tiny-todo-one-tasks` ios (`fahis-ios-26`), runs 1 to 3 (exit 4): `action_failed  step name: DRIVER_ERROR (fahis step s03)`; same `fill` step, `the action failed`.
- The failure screenshot of run 1 shows the sign-up screen with the first field focused, the keyboard up and partly typed text in it. The previous run failed here with `INVALID_INPUT` (no identifier or label); after `28fd2c6` the field is found and the `fill` itself now fails in the driver. Not investigated further in this task.
- `native-login-ar` ios (`fahis-ios-27-2`), runs 1 to 3 (exit 4, expected now): `action_failed  step keyboard: DRIVER_ERROR (fahis step s06)`; run.json message: `keyboard still shown; no Done or Hide keyboard key: DRIVER_ERROR: POST /session/{id}/wda/keyboard/dismiss: server error`.

Android rows all match: first-task `pass` x3, one-tasks `bug` x3 (`oracle_failed  step search  oracle counter-singular: WAIT_TIMEOUT (fahis step s11-c2-wait)`, "This oracle was recorded as a bug, and the bug is still there."), native-login-ar `pass` x3.

**Known limit (iOS keyboard).** On iOS 27 the iPhone keyboard of the native demo's password field has no Done or Hide key. Fahis never presses Return (it can submit a form), and WDA's dismiss and the safe gestures (tap outside, swipe down) leave the keyboard up, so `hide_keyboard` fails with `DRIVER_ERROR`. Android is not affected.

## Re-run 1 (Fahis `f15c790`, 2026-12-15 06:12Z to 06:20Z)

- Android: 9 of 9 as expected (the `bbede18` fix is confirmed).
- iOS Tiny Todo (`fahis-ios-26`): 6 of 6 failed at `fill` with `INVALID_INPUT` ("fill target has no identifier or label to find it by"); the field is a placeholder-only text field. Fixed by `28fd2c6` (a field is found by its placeholder); this run gets past that error and meets the `DRIVER_ERROR` above.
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
