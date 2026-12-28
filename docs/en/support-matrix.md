---
topic: support-matrix
title: Support Matrix
---

# Support Matrix

This table reflects the qualification status of each platform and surface. Every `qualified` cell links the evidence
file in [`qualification/`](../../qualification/README.md) that records the date, the commit, the command and the
result lines. See [Release Policy](release-policy.md) for what "unqualified on hardware" means.

"Qualified" means that a live test suite with documented criteria passed on the platform or surface named, and that an evidence file in `qualification/` records the run date, the commit, the command and the result lines. It does not mean the platform is suitable or competent in general.

Levels:

- `qualified (emulator/simulator)`: a live suite passed on an Android emulator or an Apple simulator.
- `qualified (headless Chrome)`: the TV web path passed live tests against the demo web app in headless Chrome (and, where the notes say so, in an old Chromium engine in a container). No television is involved.
- `qualified on TestingBot real devices`: a live suite passed on physical devices in TestingBot's cloud; does not qualify local USB hardware.
- `unqualified on hardware`: no run on a physical device of this class. Emulators and simulators do not substitute.
- `not benchmarked`: not measured, so Fahis makes no claim.
- `unsupported`: refused or not available in this version.

| Platform | Surface | Level | Evidence | Notes |
|---|---|---|---|---|
| Android phone (emulator) | Native views | qualified (emulator/simulator) | [Android emulator](../../qualification/android-emulator.md) | Measured on the API 37 emulator image only; other versions are not qualified |
| Android phone (emulator) | Flutter | qualified (emulator/simulator) | [Android emulator](../../qualification/android-emulator.md) | Flutter demo app; UIA2 semantics with the Fahis Unicode IME (built from source for this run; not in 0.1.9 and earlier) |
| Android phone (emulator) | WebView | qualified (emulator/simulator) | [Android emulator](../../qualification/android-emulator.md) | The native demo's WebView screen |
| Android phone (emulator) | React Native | not benchmarked | [Benchmarks](../../qualification/benchmarks.md) | No React Native app was measured |
| Android phone (physical, TestingBot cloud) | Native views | qualified on TestingBot real devices | [TestingBot real devices](../../qualification/testingbot-real-devices.md) | Pixel 8, Android 17, through `testingbot` targets ([TestingBot](testingbot.md)); other models and versions are not qualified |
| Android phone (physical, local USB) | All surfaces | unqualified on hardware | none | Requires the physical hardware suite before any stable claim; TestingBot evidence does not cover local USB phones |
| Android TV (emulator) | Native, DPAD and focus | qualified (emulator/simulator) | [Android emulator](../../qualification/android-emulator.md) | API 34 TV image (`fahis-tv-34`); run on 2026-12-03, not re-run on the final commit ([Android TV](android-tv.md)) |
| Android TV (physical) | All surfaces | unqualified on hardware | none | Requires physical Android TV qualification |
| iOS (simulator) | Native | qualified (emulator/simulator) | [Apple simulator](../../qualification/apple-simulator.md) | `fahis run`, replay and MCP sessions on `fahis-*` simulators (macOS only); prepare once with `fahis doctor --fix --platform ios` ([Apple Setup](apple-setup.md)) |
| iOS (physical iPhone, TestingBot cloud) | Native | qualified on TestingBot real devices | [TestingBot real devices](../../qualification/testingbot-real-devices.md) | iPhone 16, iOS 26.5, through `testingbot` targets with an unsigned `.ipa` ([TestingBot](testingbot.md)); other models and versions are not qualified |
| iOS (physical iPhone, local USB) | All surfaces | unqualified on hardware | none | Requires signing, `iproxy` and a physical device suite; TestingBot evidence does not cover local USB iPhones |
| tvOS (simulator) | Native, focus and keys | qualified (emulator/simulator) | [Apple simulator](../../qualification/apple-simulator.md) | Driver level: `fahis run` and MCP are not yet wired for tvOS targets; focus, SELECT and BACK passed on the tvOS 27.2 simulator |
| tvOS (physical Apple TV) | All surfaces | unqualified on hardware | none | Requires a qualified development-network route and a hardware suite |
| Samsung Tizen (browser / DevTools port) | Web app via `fahis run` and MCP | qualified (headless Chrome) | [Tizen browser, headless Chrome](../../qualification/tizen-browser-headless.md), [Tizen browser, Chromium 63](../../qualification/tizen-browser-chromium63.md), [Response-time limit, Chrome 159 and Chromium 63](../../qualification/tv-speed.md), [Console in a failed run's report, Chrome 159 and Chromium 63](../../qualification/tv-evidence.md) | A `tizen` target with `devtools` (a loopback DevTools port) driven through the `fahis` binary against `examples/demo-web`: headless Chrome 159 on macOS arm64, and Chromium 63.0.3239.0 (Linux x86_64, in a container) as the old-engine check. No television was driven; Samsung's TV APIs (`tizen.*`, `webapis.*`) are absent in a browser ([TV Compatibility](tv-compatibility.md)) |
| Samsung Tizen (physical TV) | All surfaces | unqualified on hardware | none | The `sdb` path is not wired yet: `fahis run` and MCP refuse TV targets with a `device` (`UNSUPPORTED_CAPABILITY`); host-installed Tizen Studio CLI; not run on a television |
| LG webOS | Web app driver | unsupported | [TV web, headless](../../qualification/tv-web-headless.md) | Automation is refused until the inspector tunnel binds to loopback only |
| LG webOS (physical TV) | All surfaces | unqualified on hardware | none | Host-installed `@webos-tools/cli`; not run on a television |
| Worker host: macOS | Android emulator through `fahis worker serve` | qualified (emulator/simulator) | [Workers](../../qualification/workers.md) | See [Remote Workers](workers.md); Apple simulators are not yet reachable through a worker |
| Worker host: Linux | `fahis worker serve` | not benchmarked | none | Documented as a host; no worker was run on Linux |
| Worker host: Windows | `fahis worker serve` | unsupported | none | A worker is a macOS or Linux host |
| Worker controller: macOS, Linux, Windows | `fahis run --target` a worker | qualified (emulator/simulator) | [Workers](../../qualification/workers.md) | Linux in a container, Windows in an ARM64 virtual machine |
| Worker (any host) | Physical devices | unqualified on hardware | none | Requires the physical hardware suite, as for local devices |
