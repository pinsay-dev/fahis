# Evidence: iOS and tvOS simulators

What it shows: the Apple driver (`xcrun simctl` and the locked WebDriverAgent) passes live tests on Fahis-owned
simulators, including a tvOS run. The sections dated 2026-12-03 are driver-level evidence. The section dated 2026-12-04 covers `fahis run`, replay and
MCP on iOS simulators; tvOS targets and `fahis worker serve` are not covered.

Host: macOS with Xcode 27.2 (build 27B52). Simulators: `fahis-ios-27-2` (iOS 27.2) and `fahis-tvos-27` (tvOS 27.2,
Apple TV 4K 4th generation). Only `fahis-*` simulators are touched; the other booted simulators were identical
before and after each run.

## Live run 2026-12-03 15:28, apple driver at 514f594 (merged to main at 6fa95ca)

Command:

```sh
FAHIS_APPLE_LIVE=1 go test ./internal/driver/apple -run Live -v -timeout 40m
```

Result lines:

```text
--- SKIP: TestLiveCaptureIOS (0.00s)
--- SKIP: TestLiveCaptureTVOS (0.00s)
--- PASS: TestLiveAppleDriverIOS (102.11s)
--- PASS: TestLiveAppleDriverTVOS (23.49s)
--- PASS: TestLiveSimulatorWDALifecycle (25.91s)
PASS
ok  	github.com/pinsay-dev/fahis/internal/driver/apple	151.824s
```

The WDA listener was checked with `lsof` (only `127.0.0.1:8100`) and `ps` (under the owned simulator's `Devices/<UDID>/`).

## What the tvOS test covers

`examples/demo-tvos` on `fahis-tvos-27`: `RIGHT`, `SELECT` and `BACK` through the driver. In Arabic the app is
right-to-left, so `RIGHT` keeps the focus on `card-1` and `LEFT` moves it to `card-2`; after `SELECT`,
`selected-label` read "Selected: Card 2", and after `BACK`, `back-count` went from 0 to 1. tvOS has no touch.

## Earlier runs 2026-12-03

- 14:49, apple2 lane (T56b, T57b): iOS driver PASS (64.15 s), tvOS driver PASS (34.96 s), WDA lifecycle PASS.
- 08:25, first lane run: iOS driver PASS, WDA lifecycle PASS (tvOS skipped: the runtime was not yet installed).
- 19:37, video on task/fahis-p6: `--- PASS: TestVideoLiveSimulator (4.27s)` on `fahis-ios-27-2`.

## Runner, replay and MCP on iOS (2026-12-04)

Host: macOS with Xcode 27.2 (build 27B52). Branch `task/fahis-ios-run` at commit `196dc69` (the T141 acceptance
tests; the product code is in the T135 to T139 commits). Only these two `fahis-*` simulators were used; the other
booted simulators were identical before and after the runs:

- `fahis-ios-27-2`: iOS 27.2 (build 24B8117).
- `fahis-iphone-18-pro`: iPhone 18 Pro on the same iOS 27.2 runtime, created with `xcrun simctl create` for this run.

Command: `FAHIS_IOS_E2E=1 go test -tags e2e ./tests/e2e -run IOS -v`. Each run passed with exit 0 and one attempt.

On `fahis-ios-27-2`:

```text
--- PASS: TestIOSRunNativeDemo (83.05s)       native run 1: 41389 ms, native run 2: 38717 ms
--- PASS: TestIOSRunFlutterDemo (42.74s)      flutter run 1: 24916 ms, flutter run 2: 15189 ms
--- PASS: TestIOSReplayExportedFlutter (65.95s)  replay 1: 18047 ms, replay 2: 13739 ms
--- PASS: TestIOSFahisRunBinary (47.92s)      fahis run: 44.195 s, stdout has "1 passed"
ok  github.com/pinsay-dev/fahis/tests/e2e  239.861s
```

On `fahis-iphone-18-pro`:

```text
--- PASS: TestIOSRunNativeDemo (174.14s)      native run 1: 88100 ms, native run 2: 33842 ms
--- PASS: TestIOSRunFlutterDemo (39.26s)      flutter run 1: 23435 ms, flutter run 2: 12834 ms
--- PASS: TestIOSReplayExportedFlutter (69.01s)  replay 1: 14401 ms, replay 2: 30817 ms
--- PASS: TestIOSFahisRunBinary (51.01s)      fahis run: 38.624 s, stdout has "1 passed"
ok  github.com/pinsay-dev/fahis/tests/e2e  334.025s
```

The native run 1 on the new simulator (88 s) includes its first-boot warm-up.

WebDriverAgent reuse (T137, `fahis-ios-27-2`, run 2; run 1 in brackets):

| Step | Time |
|---|---|
| Open with `launch: true`, cold WDA | 15.7 s (31.8 s) |
| Close | 0.0 s (WDA kept idle, app left running) |
| Open with `launch: false`, warm (second open) | 0.3 s (1.0 s) |
| Open with `launch: true`, warm | 5.3 s (5.4 s) |
| Open after a killed process left its WDA (reclaimed, new start) | 19.2 s |

WebDriverAgent build (T138, `fahis-ios-27-2`): `fahis doctor --fix --platform ios --device fahis-ios-27-2` built it in
27 s; the second run, with the build already present, took 0.50 s.

Not run: tvOS targets, Apple through workers, physical iPhone.
