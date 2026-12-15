# Live ECR replays: Fahis Android emulator and iOS Simulator

Status: **18 runs done; 15 differ from the expected result** (details below). Nothing was retried and no Fahis code was changed.

## Setup

| | |
|---|---|
| Date (UTC) | start 2026-12-15T05:36:04Z, end 2026-12-15T05:49:08Z (the 18 replays ran 05:42:47Z to about 05:48Z) |
| Fahis | commit `25146e2` (branch `task/fahis-ecr-replay`), `fahis 0.0.0-dev (darwin/arm64, go1.27.4)`, built with `go build -o ~/tmp/fahis-ecr-live/bin/fahis ./cmd/fahis` |
| Tiny Todo | mobile-agent-testers `demo-app` at commit `9c921cb` (Expo 54, React Native 0.81.5), built locally, not committed here |
| Host | macOS 27.2.1, arm64, Xcode 27.2 (27B52) |
| Android device | AVD `fahis-api-34` at `emulator-5580`, API level 34 (`getprop ro.build.version.sdk`) |
| iOS device | simulator `fahis-ios-27-2` (`BFB8835A-24D4-47EC-A3A5-F7D77B76D3C1`), runtime iOS 27.2, WebDriverAgent 16.16.0 |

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

Each row is one `fahis ecr replay` (run alone, one after the other). "Wall" is `time -p` real seconds; "Fahis steps" is the sum of the compiled step durations in `run.json`.

| trace | platform | run | result line | wall (s) | Fahis steps (s) | exit |
|---|---|---|---|---|---|---|
| mat-tiny-todo-first-task | android | 1 | `FAIL  tiny-todo-first-task (fahis, 18259 ms)` | 18.28 | 15.9 | exit=1 |
| mat-tiny-todo-first-task | android | 2 | `FAIL  tiny-todo-first-task (fahis, 17738 ms)` | 17.76 | 16.0 | exit=1 |
| mat-tiny-todo-first-task | android | 3 | `FAIL  tiny-todo-first-task (fahis, 17528 ms)` | 17.55 | 15.9 | exit=1 |
| mat-tiny-todo-first-task | ios | 1 | `FAIL  tiny-todo-first-task (fahis, 31281 ms)` | 31.41 | 19.9 | exit=1 |
| mat-tiny-todo-first-task | ios | 2 | `FAIL  tiny-todo-first-task (fahis, 27179 ms)` | 27.31 | 16.3 | exit=1 |
| mat-tiny-todo-first-task | ios | 3 | `FAIL  tiny-todo-first-task (fahis, 19228 ms)` | 19.36 | 11.5 | exit=1 |
| mat-tiny-todo-one-tasks | android | 1 | `FAIL  tiny-todo-one-tasks (fahis, 17519 ms)` | 17.54 | 15.9 | exit=1 |
| mat-tiny-todo-one-tasks | android | 2 | `FAIL  tiny-todo-one-tasks (fahis, 17496 ms)` | 17.52 | 15.9 | exit=1 |
| mat-tiny-todo-one-tasks | android | 3 | `FAIL  tiny-todo-one-tasks (fahis, 17451 ms)` | 17.47 | 15.8 | exit=1 |
| mat-tiny-todo-one-tasks | ios | 1 | `FAIL  tiny-todo-one-tasks (fahis, 19114 ms)` | 19.24 | 11.4 | exit=1 |
| mat-tiny-todo-one-tasks | ios | 2 | `FAIL  tiny-todo-one-tasks (fahis, 21132 ms)` | 21.26 | 11.5 | exit=1 |
| mat-tiny-todo-one-tasks | ios | 3 | `FAIL  tiny-todo-one-tasks (fahis, 19534 ms)` | 19.67 | 11.5 | exit=1 |
| native-login-ar | android | 1 | `pass  native-login-ar (fahis, 7507 ms)` | 7.53 | 6.1 | exit=0 |
| native-login-ar | android | 2 | `pass  native-login-ar (fahis, 8713 ms)` | 8.74 | 7.3 | exit=0 |
| native-login-ar | android | 3 | `pass  native-login-ar (fahis, 8779 ms)` | 8.80 | 7.4 | exit=0 |
| native-login-ar | ios | 1 | `FAIL  native-login-ar (fahis, 26009 ms)` | 26.13 | 18.5 | exit=4 |
| native-login-ar | ios | 2 | `FAIL  native-login-ar (fahis, 22117 ms)` | 22.25 | 16.9 | exit=4 |
| native-login-ar | ios | 3 | `FAIL  native-login-ar (fahis, 24573 ms)` | 24.70 | 17.0 | exit=4 |

## Divergences

Verbatim, second line of each non-pass result:

- `mat-tiny-todo-first-task` and `mat-tiny-todo-one-tasks`, android, runs 1 to 3 (all six):
  `target_not_found  step password-field: ELEMENT_NOT_FOUND (fahis step s06)`
  Fahis's own failure screenshot shows the sign-up screen with the name and email filled and the password field drawn as a black (redacted) box; Fahis found no element for the trace's `Password` label (`selector matched 0 elements` after 10 s).
- `mat-tiny-todo-first-task` and `mat-tiny-todo-one-tasks`, ios, runs 1 to 3 (all six):
  `oracle_failed  step open  oracle sign-up-shown: PRECONDITION_FAILED (fahis step s01-c1-wait)`
  The run.json message says the app under test is not in front (in front: `com.apple.springboard`). The failure screenshot shows the home screen. macOS wrote a `TinyTodo` crash report (`EXC_BREAKPOINT`, `SIGTRAP`) for each launch, so the Release simulator build of Tiny Todo crashes at start on this iOS 27.2 runtime (cause not investigated).
- `native-login-ar`, ios, runs 1 to 3 (exit code 4, infrastructure):
  `action_failed  step keyboard: DRIVER_ERROR (fahis step s06)`
  run.json message: `keyboard still shown; no Done or Hide keyboard key: DRIVER_ERROR: POST /session/{id}/wda/keyboard/dismiss: server error`. The failure screenshot shows the Arabic login screen with the user name typed and the password field redacted.

`fahis ecr compile` of all three traces for iOS succeeds with no diagnostics (`tiny-todo-first-task` 12 steps, 6 oracles; `tiny-todo-one-tasks` 11 steps, 6 oracles; `native-login-ar` 7 steps, 3 oracles).

## How to reproduce

```sh
# project folder with fahis.config.json = examples/ecr/fahis.config.json, ios device = the simulator UDID, and traces/ holding the three traces and their params files
adb -s emulator-5580 install -r -t <Tiny Todo release APK>; adb -s emulator-5580 install -r -t examples/demo-native-android/build/fahis-native-demo.apk
xcrun simctl install <UDID> <TinyTodo.app>; xcrun simctl install <UDID> examples/demo-native-ios/build/DemoNativeIOS.app
fahis ecr replay traces/<t>.trace.json --target <android|ios> --params traces/<t>.params.json --out compiled-<P> --report reports/<t>-<P>-<n>.json --platform <P> [--app-ios dev.pinsay.fahis.demo.nativeios]
```

The Tiny Todo params are mobile-agent-testers' own public test values (`NAME`, `EMAIL`, `PASSWORD`).
