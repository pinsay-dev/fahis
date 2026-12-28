# Qualification evidence

Each file records one kind of evidence: the date, the commit, the command, and the result lines copied from the log.
The support matrix ([English](../docs/en/support-matrix.md), [Arabic](../docs/ar/support-matrix.md)) links a cell to
one of these files only when the file shows a passing run. A platform with no passing run here is not claimed.

| File | Evidence for |
|---|---|
| [android-emulator.md](android-emulator.md) | Android phone and TV emulator: end-to-end suite, 100-run smoke, false-pass, recovery and video tests |
| [testingbot-real-devices.md](testingbot-real-devices.md) | Physical Android phone (Pixel 8, Android 17) and iPhone (iPhone 16, iOS 26.5) in TestingBot's cloud: demo contract and Arabic suites, AntennaPod scenarios |
| [apple-simulator.md](apple-simulator.md) | iOS simulators (`fahis run`, replay and MCP, 2026-12-04) and tvOS simulators (driver level) |
| [tv-web-headless.md](tv-web-headless.md) | Tizen and webOS web apps in headless Chrome (the TV web driver) |
| [tizen-browser-headless.md](tizen-browser-headless.md) | Tizen browser targets (`devtools`) through `fahis run` and MCP in headless Chrome |
| [tizen-browser-chromium63.md](tizen-browser-chromium63.md) | Tizen browser targets on a Chromium 63 engine in a Linux x86_64 container |
| [tv-speed.md](tv-speed.md) | The response-time limit of `measure_response`, repeated on Chrome 159 and Chromium 63 |
| [tv-evidence.md](tv-evidence.md) | The page's console in a failed run's report, on Chrome 159 and Chromium 63 |
| [workers.md](workers.md) | Remote workers: macOS, Linux and Windows controllers |
| [distribution.md](distribution.md) | Install channels on clean hosts |
| [benchmarks.md](benchmarks.md) | Five apps, 100 replays each |
| [cross-os-unit.md](cross-os-unit.md) | Unit tests on Linux and Windows |

Physical devices are `unqualified on hardware`, with one exception: Android phones and iPhones in TestingBot's cloud are
`qualified on TestingBot real devices` ([testingbot-real-devices.md](testingbot-real-devices.md)). That does not
qualify phones on a local USB port.
