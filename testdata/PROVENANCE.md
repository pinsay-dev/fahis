# Testdata Provenance

All fixtures in `testdata/android/real/` contain **synthetic demo content, no personal data**.

## Android capture environment

- **Device / AVD:** `Medium_Phone_API_37.0` (`emulator-5580`)
- **Android API level:** API 37 (Android 17)
- **System image:** `google/sdk_gphone64_arm64/emu64a:17/CE2A.260420.051.A2/16418371:user/release-keys`
- **Date:** 2026-12-03
- **Capture command:**
  ```sh
  go run -tags fixturecapture ./tests/fixturecapture -serial emulator-5580 -out testdata/android/real
  ```

## Android real fixtures

| Fixture | Source app & version | Device | Date | Notes |
|---|---|---|---|---|
| `testdata/android/real/native_login_ar.xml` | `dev.pinsay.fahis.demo.nativeapp` v1.0 (`examples/demo-native-android`) | `Medium_Phone_API_37.0`, API 37, `emu64a:17/CE2A.260420.051.A2/16418371` | 2026-12-03 | Synthetic demo content, no personal data. Dummy password typed and verified masked as bullets by UIA2. |
| `testdata/android/real/native_login_en.xml` | `dev.pinsay.fahis.demo.nativeapp` v1.0 (`examples/demo-native-android`) | `Medium_Phone_API_37.0`, API 37, `emu64a:17/CE2A.260420.051.A2/16418371` | 2026-12-03 | Synthetic demo content, no personal data. English toggle active; dummy password typed and verified masked as bullets by UIA2. |
| `testdata/android/real/native_list_ar.xml` | `dev.pinsay.fahis.demo.nativeapp` v1.0 (`examples/demo-native-android`) | `Medium_Phone_API_37.0`, API 37, `emu64a:17/CE2A.260420.051.A2/16418371` | 2026-12-03 | Synthetic demo content, no personal data. Long list screen (`ListActivity`). |
| `testdata/android/real/native_webview_ar.xml` | `dev.pinsay.fahis.demo.nativeapp` v1.0 (`examples/demo-native-android`) | `Medium_Phone_API_37.0`, API 37, `emu64a:17/CE2A.260420.051.A2/16418371` | 2026-12-03 | Synthetic demo content, no personal data. Local WebView (`WebActivity`, `assets/webview.html`). Re-captured 2026-12-03 after the WebView layout fix (T17c). |
| `testdata/android/real/flutter_home_ar.xml` | `dev.pinsay.fahis.demo` v0.1.0 (`examples/demo-app`) | `Medium_Phone_API_37.0`, API 37, `emu64a:17/CE2A.260420.051.A2/16418371` | 2026-12-03 | Synthetic demo content, no personal data. Flutter home screen in Arabic (RTL). |
| `testdata/android/real/flutter_login_ar.xml` | `dev.pinsay.fahis.demo` v0.1.0 (`examples/demo-app`) | `Medium_Phone_API_37.0`, API 37, `emu64a:17/CE2A.260420.051.A2/16418371` | 2026-12-03 | Synthetic demo content, no personal data. Flutter login screen in Arabic (RTL). Password field left empty on capture because Flutter's `AccessibilityBridge` exposes raw `EditText` text in `/source` XML. |
| `testdata/android/real/flutter_login_en.xml` | `dev.pinsay.fahis.demo` v0.1.0 (`examples/demo-app`) | `Medium_Phone_API_37.0`, API 37, `emu64a:17/CE2A.260420.051.A2/16418371` | 2026-12-03 | Synthetic demo content, no personal data. Flutter login screen in English (LTR). Password field left empty on capture for the same reason as `flutter_login_ar.xml`. |
| `testdata/android/real/flutter_unicode_ar.xml` | `dev.pinsay.fahis.demo` v0.1.0 (`examples/demo-app`) | `Medium_Phone_API_37.0`, API 37, `emu64a:17/CE2A.260420.051.A2/16418371` | 2026-12-03 | Synthetic demo content, no personal data. Flutter Unicode/mixed-bidi screen. |
| `testdata/android/real/flutter_cards_ar.xml` | `dev.pinsay.fahis.demo` v0.1.0 (`examples/demo-app`) | `Medium_Phone_API_37.0`, API 37, `emu64a:17/CE2A.260420.051.A2/16418371` | 2026-12-03 | Synthetic demo content, no personal data. Flutter focusable cards screen. |
| `testdata/android/real/flutter_list_ar.xml` | `dev.pinsay.fahis.demo` v0.1.0 (`examples/demo-app`) | `Medium_Phone_API_37.0`, API 37, `emu64a:17/CE2A.260420.051.A2/16418371` | 2026-12-03 | Synthetic demo content, no personal data. Flutter 500-item `ListView.builder` screen. |
| `testdata/android/real/flutter_settings_changed_ids.xml` | `dev.pinsay.fahis.demo` v0.1.0 (`examples/demo-app`) | `Medium_Phone_API_37.0`, API 37, `emu64a:17/CE2A.260420.051.A2/16418371` | 2026-12-03 | Synthetic demo content, no personal data. Flutter settings screen after toggling login semantic IDs (`toggle-ids`). |
| `testdata/android/real/tv_cards_initial.xml` | `dev.pinsay.fahis.demo` v0.1.0 (`examples/demo-app`) | `fahis-tv-34`, API 34, `google/sdk_google_atv64_arm64/emu64a:14/UTT1.240131.001.F1/11825476:user/dev-keys` (`emulator-5556`) | 2026-12-03 | Synthetic demo content, no personal data. Flutter cards screen on Android TV in English (LTR) after toggling `lang-toggle` and opening `nav-cards`; nothing focused except the Flutter host view. Raw UIA2 `/source`, captured through the locked UIA2 server and DPAD key codes 20, 22, 23. |
| `testdata/android/real/tv_cards_moved.xml` | `dev.pinsay.fahis.demo` v0.1.0 (`examples/demo-app`) | `fahis-tv-34`, API 34, `google/sdk_google_atv64_arm64/emu64a:14/UTT1.240131.001.F1/11825476:user/dev-keys` (`emulator-5556`) | 2026-12-03 | Synthetic demo content, no personal data. Same screen after DPAD DOWN, DOWN, RIGHT: `card-2` focused. Raw UIA2 `/source`, captured through the locked UIA2 server and DPAD key codes 20, 22, 23. |
| `testdata/android/real/tv_cards_selected.xml` | `dev.pinsay.fahis.demo` v0.1.0 (`examples/demo-app`) | `fahis-tv-34`, API 34, `google/sdk_google_atv64_arm64/emu64a:14/UTT1.240131.001.F1/11825476:user/dev-keys` (`emulator-5556`) | 2026-12-03 | Synthetic demo content, no personal data. Same screen after DPAD SELECT: `card-selected` reads `card-2`, `card-2` selected and focused. Raw UIA2 `/source`, captured through the locked UIA2 server and DPAD key codes 20, 22, 23. |

- `android/adb/dumpsys_window_displays_api37.txt`: `adb shell dumpsys window displays` on the Fahis AVD Medium_Phone_API_37.0 (emulator-5580) with the synthetic Flutter demo in front, captured 2026-12-03 by the lead (no personal data).

## Apple (iOS and tvOS) real fixtures

Real captures of WebDriverAgent `GET /session/{id}/source?format=xml` taken from the Fahis demo apps by
`internal/driver/apple/capture_live_test.go` (`FAHIS_APPLE_CAPTURE=1`). They hold only demo strings; the capture
helper refuses to save a file that contains a home path, the user name or the host name, and each file was read
before it was committed. Goldens: `testdata/golden/apple/real_<name>.json` (`go test ./internal/driver/apple -run Golden`).

Scale = screenshot pixels per WDA point, measured by the driver on the capture simulator and set per real file in the
`realScale` table of `internal/driver/apple/golden_test.go`: iOS files 3 (402 x 874 points = 1206 x 2622 px), tvOS files 2
(1920 x 1080 points, 3840 x 2160 screenshot). Only the synthetic `tvos_cards.xml` uses scale 1.

| File | App and screen | Device type | Runtime | Xcode | WDA | Captured | Scrubbed |
|---|---|---|---|---|---|---|---|
| `apple/real/ios_demo_home_ar.xml` | Flutter demo (`dev.pinsay.fahis.demo`), home, Arabic | iPhone 17 simulator `fahis-ios-27-2` | iOS 27.2 (24B8117) | 27.2 (27B52) | 16.16.0 | 2026-12-03 | yes |
| `apple/real/ios_demo_home_en.xml` | Flutter demo, home, English (after `lang-toggle`) | iPhone 17 simulator `fahis-ios-27-2` | iOS 27.2 (24B8117) | 27.2 (27B52) | 16.16.0 | 2026-12-03 | yes |
| `apple/real/ios_demo_form_ar.xml` | Flutter demo, login form (`nav-login`), Arabic | iPhone 17 simulator `fahis-ios-27-2` | iOS 27.2 (24B8117) | 27.2 (27B52) | 16.16.0 | 2026-12-03 | yes |
| `apple/real/ios_demo_form_en.xml` | Flutter demo, login form, English | iPhone 17 simulator `fahis-ios-27-2` | iOS 27.2 (24B8117) | 27.2 (27B52) | 16.16.0 | 2026-12-03 | yes |
| `apple/real/tvos_demo_cards_ar.xml` | SwiftUI tvOS demo (`dev.pinsay.fahis.demotvos`), cards, Arabic, `card-1` focused | Apple TV 4K (4th generation) simulator `fahis-tvos-27` | tvOS 27.2 (24K150) | 27.2 (27B52) | 16.16.0 | 2026-12-03 | yes |
| `apple/real/tvos_demo_cards_en.xml` | SwiftUI tvOS demo, cards, English, after selecting card 2 and one BACK (`Selected: Card 2`, `Back: 1`) | Apple TV 4K (4th generation) simulator `fahis-tvos-27` | tvOS 27.2 (24K150) | 27.2 (27B52) | 16.16.0 | 2026-12-03 | yes |
