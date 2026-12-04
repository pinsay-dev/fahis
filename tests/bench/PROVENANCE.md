# Benchmark apps: provenance and consent

Five apps are measured by `fahis-bench` (Phase 6, SPEC 20.5). Each one is either owned by the Fahis project or
published under a licence that allows running and measuring it. Every app runs offline on an emulator with
synthetic text only: no accounts, no personal data, no network content. No APK is committed or redistributed; the
two third-party APKs are downloaded by `tests/bench/fetch-apps.sh` into `$FAHIS_HOME/cache/bench/` from the
F-Droid repository and checked against the SHA-256 pinned in `apps.lock.json` (index fetched 2026-12-03 from
`https://f-droid.org/repo/index-v2.json`). F-Droid marks no `suggestedVersionCode` for either app, so the pin is the
highest `versionCode` in the index.

| Name | Package | Owner | Licence | Source | Version |
|---|---|---|---|---|---|
| native | `dev.pinsay.fahis.demo.nativeapp` | Fahis project | project licence (`LICENSE`) | `examples/demo-native-android` | 1.0 (built from this repository) |
| flutter | `dev.pinsay.fahis.demo` | Fahis project | project licence (`LICENSE`) | `examples/demo-app` | built from this repository |
| webview | `dev.pinsay.fahis.demo.nativeapp` | Fahis project | project licence (`LICENSE`) | `examples/demo-native-android` (`WebActivity`, `assets/webview.html`) | same APK as native |
| markor | `net.gsantner.markor` | Gregor Santner (person) | Apache-2.0 | https://github.com/gsantner/markor | 2026.10.0 (versionCode 164) |
| catima | `me.hackerchick.catima` | Sylvia van Os (person), Catima project | GPL-3.0-or-later | https://github.com/CatimaLoyalty/Android | 2.46.1 (versionCode 1010) |

## Why each app is consented

- **native, flutter, webview:** we own them. They are test fixtures in this repository and exist to be driven.
- **markor:** Apache-2.0 permits use, running and measurement of the unmodified program. The author is an individual.
- **catima:** GPL-3.0-or-later permits running and measuring the unmodified program. The author is an individual and
  the project is a community project. The author's country is not stated in the F-Droid index and is not asserted here.

## Data used

- Text typed into the apps is synthetic (`مُحَمَّد ٤٢ test` and similar fixed strings from `tests/bench/screens` and
  `tests/bench/flows`).
- No account is created or signed in to, and no network content is loaded. The native demo's WebView loads only its
  local asset (`file:///android_asset/webview.html`) and has no `INTERNET` permission.
- The apps are shown in Arabic through the per-app locale (`cmd locale set-app-locales <package> --locales ar`); the
  device locale is not changed.

## Redistribution

APKs of Markor and Catima are never committed, bundled or redistributed by Fahis. Anyone reproducing the benchmark
downloads them from F-Droid with `fetch-apps.sh`, which refuses a file whose SHA-256 differs from the lock.
