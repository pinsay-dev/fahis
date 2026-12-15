# Live ECR replays: Fahis Android emulator and iOS Simulators

Status: **18 runs done; 9 match the expected result, 9 do not (all nine on iOS)**. Nothing was retried and no Fahis code was changed. This is the second run, after the fixes for the first run's findings (see "First run").

## Setup

| | |
|---|---|
| Date (UTC) | start 2026-12-15T06:12:52Z, end 2026-12-15T06:20:08Z |
| Fahis | commit `bbede18` (branch `task/fahis-ecr-replay`), `fahis 0.0.0-dev (darwin/arm64, go1.27.4)`, built with `go build -o ~/tmp/fahis-ecr-live/bin/fahis ./cmd/fahis` |
| Tiny Todo | mobile-agent-testers `demo-app` at commit `9c921cb` (Expo 54, React Native 0.81.5), built locally, not committed here (same build as the first run) |
| Host | macOS 27.2.1, arm64, Xcode 27.2 (27B52) |
| Android device | AVD `fahis-api-34` at `emulator-5580`, API level 34 (`getprop ro.build.version.sdk`) |
| iOS devices | Tiny Todo rows: simulator `fahis-ios-26` (iPhone 17, runtime iOS 26.5, 23F73; target `ios26`). native-login-ar rows: simulator `fahis-ios-27-2` (runtime iOS 27.2, target `ios`). WebDriverAgent 16.16.0 |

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

Expected results: `mat-tiny-todo-first-task` pass, `mat-tiny-todo-one-tasks` bug (`counter-singular`), `native-login-ar` pass.

## Results

Each row is one `fahis ecr replay` (run alone, one after the other). "Wall" is `time -p` real seconds; "Fahis steps" is the sum of the step durations in `run.json`. The result line is the first line of the replay's output.

| trace | platform (device) | run | result line | wall (s) | Fahis steps (s) | exit |
|---|---|---|---|---|---|---|
| mat-tiny-todo-first-task | android (fahis-api-34) | 1 | `pass  tiny-todo-first-task (fahis, 15271 ms)` | 15.32 | 13.7 | exit=0 |
| mat-tiny-todo-first-task | android (fahis-api-34) | 2 | `pass  tiny-todo-first-task (fahis, 15847 ms)` | 15.86 | 14.3 | exit=0 |
| mat-tiny-todo-first-task | android (fahis-api-34) | 3 | `pass  tiny-todo-first-task (fahis, 14248 ms)` | 14.27 | 12.7 | exit=0 |
| mat-tiny-todo-first-task | ios (fahis-ios-26) | 1 | `FAIL  tiny-todo-first-task (fahis, 11699 ms)` | 11.82 | 6.4 | exit=2 |
| mat-tiny-todo-first-task | ios (fahis-ios-26) | 2 | `FAIL  tiny-todo-first-task (fahis, 8364 ms)` | 8.49 | 5.4 | exit=2 |
| mat-tiny-todo-first-task | ios (fahis-ios-26) | 3 | `FAIL  tiny-todo-first-task (fahis, 10316 ms)` | 10.44 | 5.4 | exit=2 |
| mat-tiny-todo-one-tasks | android (fahis-api-34) | 1 | `bug   tiny-todo-one-tasks (fahis, 23146 ms)` | 23.16 | 21.4 | exit=0 |
| mat-tiny-todo-one-tasks | android (fahis-api-34) | 2 | `bug   tiny-todo-one-tasks (fahis, 22891 ms)` | 22.91 | 21.3 | exit=0 |
| mat-tiny-todo-one-tasks | android (fahis-api-34) | 3 | `bug   tiny-todo-one-tasks (fahis, 23651 ms)` | 23.67 | 22.0 | exit=0 |
| mat-tiny-todo-one-tasks | ios (fahis-ios-26) | 1 | `FAIL  tiny-todo-one-tasks (fahis, 7845 ms)` | 7.97 | 5.4 | exit=2 |
| mat-tiny-todo-one-tasks | ios (fahis-ios-26) | 2 | `FAIL  tiny-todo-one-tasks (fahis, 7774 ms)` | 7.90 | 5.3 | exit=2 |
| mat-tiny-todo-one-tasks | ios (fahis-ios-26) | 3 | `FAIL  tiny-todo-one-tasks (fahis, 7825 ms)` | 7.95 | 5.4 | exit=2 |
| native-login-ar | android (fahis-api-34) | 1 | `pass  native-login-ar (fahis, 7486 ms)` | 7.50 | 6.1 | exit=0 |
| native-login-ar | android (fahis-api-34) | 2 | `pass  native-login-ar (fahis, 9186 ms)` | 9.20 | 7.8 | exit=0 |
| native-login-ar | android (fahis-api-34) | 3 | `pass  native-login-ar (fahis, 8627 ms)` | 8.64 | 7.2 | exit=0 |
| native-login-ar | ios (fahis-ios-27-2) | 1 | `FAIL  native-login-ar (fahis, 30334 ms)` | 30.46 | 21.6 | exit=4 |
| native-login-ar | ios (fahis-ios-27-2) | 2 | `FAIL  native-login-ar (fahis, 23380 ms)` | 23.50 | 17.9 | exit=4 |
| native-login-ar | ios (fahis-ios-27-2) | 3 | `FAIL  native-login-ar (fahis, 25163 ms)` | 25.29 | 19.0 | exit=4 |

## Divergences

Second and third line of each non-matching result, verbatim:

- `mat-tiny-todo-first-task` and `mat-tiny-todo-one-tasks`, ios (`fahis-ios-26`), runs 1 to 3 (all six): `action_failed  step name: INVALID_INPUT (fahis step s03)`.
  run.json message: `fill target has no identifier or label to find it by`. Tiny Todo now starts on iOS 26.5; the failure screenshot shows the sign-up screen with the Name field focused, the keyboard up and nothing typed. The compiled step is a `fill` whose target is a `label: Name` selector.
- `native-login-ar`, ios (`fahis-ios-27-2`), runs 1 to 3 (exit code 4, infrastructure): `action_failed  step keyboard: DRIVER_ERROR (fahis step s06)`.
  run.json message: `keyboard still shown; no Done or Hide keyboard key: DRIVER_ERROR: POST /session/{id}/wda/keyboard/dismiss: server error`. This is the same failure as in the first run, so the hide_keyboard fix (`7b8ce3b`) did not change it here.

Android rows all match: first-task `pass` x3, one-tasks `bug` x3 (`oracle_failed  step search  oracle counter-singular: WAIT_TIMEOUT (fahis step s11-c2-wait)`, "This oracle was recorded as a bug, and the bug is still there."), native-login-ar `pass` x3.

## First run (Fahis `a21b5f4`, 2026-12-15 05:36Z to 05:49Z)

All six Tiny Todo rows on Android failed, all six on iOS failed, native-login-ar passed 3/3 on Android and failed 3/3 on iOS (15 of 18 differed).
- Android Tiny Todo, `ELEMENT_NOT_FOUND` at step `password-field`: the empty secure field's hint was collected as its text and redacted, so the `Password` label never resolved. A Fahis bug, fixed in `bbede18`; this run confirms it (Android now passes and reports the bug).
- iOS Tiny Todo, `PRECONDITION_FAILED` (springboard in front): the app crashes at launch on iOS 27.2 (`EXC_BREAKPOINT`; the app has no UIScene lifecycle, an upstream issue). The Tiny Todo rows now run on an iOS 26.5 simulator, where the app starts.
- iOS native-login-ar, exit 4 at `keyboard`: a Fahis fix was made in `7b8ce3b`; the same failure remains in this run (see Divergences).

## How to reproduce

```sh
# project folder with fahis.config.json = examples/ecr/fahis.config.json; targets: ios (the fahis-ios-27-2 UDID) and ios26 (the fahis-ios-26 UDID, app dev.pinsay.fahis.demo.nativeios); traces/ holds the three traces and their params files
adb -s emulator-5580 install -r -t <Tiny Todo release APK>; adb -s emulator-5580 install -r -t examples/demo-native-android/build/fahis-native-demo.apk
xcrun simctl install <fahis-ios-26 UDID> <TinyTodo.app>; xcrun simctl install <fahis-ios-27-2 UDID> examples/demo-native-ios/build/DemoNativeIOS.app
fahis ecr replay traces/<t>.trace.json --target <android|ios26|ios> --params traces/<t>.params.json --out compiled-<target> --report reports/<t>-<P>-<n>.json --platform <android|ios> [--app-ios dev.pinsay.fahis.demo.nativeios]
```

Tiny Todo traces run with `--target android` and `--target ios26`; native-login-ar with `--target android` and `--target ios --app-ios dev.pinsay.fahis.demo.nativeios`. The Tiny Todo params are mobile-agent-testers' own public test values (`NAME`, `EMAIL`, `PASSWORD`).
