# Evidence: iOS and tvOS simulators

What it shows: the Apple driver (`xcrun simctl` and the locked WebDriverAgent) passes live tests on Fahis-owned
simulators, including a tvOS run. It is driver-level evidence: the public `fahis` commands and `fahis worker serve`
do not yet route to the Apple driver (follow-up T105), so nothing here claims `fahis run` on iOS or tvOS.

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
