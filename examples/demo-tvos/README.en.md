# Fahis tvOS demo (demo-tvos)

A small SwiftUI tvOS app used as a test fixture for Fahis on Apple TV: focus movement with the remote's directional
pad, SELECT, MENU/BACK, an Arabic/English switch with right-to-left layout, and a text field for the Unicode fill
check. It uses no dependencies (no SwiftPM, no CocoaPods) and loads nothing from the network.

**Status: qualified for focus, select and back.** A run through WebDriverAgent on the tvOS 27.2 simulator passed focus
movement, select and back (2026-12-03). Unicode text input on tvOS is not qualified.

## Identifier contract

WebDriverAgent reads these accessibility identifiers. Keep them exact.

| Identifier | Element | Behavior |
|---|---|---|
| `home-title` | Text | "فاحص تلفاز" (Arabic) / "Fahis TV" (English) |
| `lang-toggle` | Button | switches Arabic and English; Arabic is the default and sets a right-to-left layout |
| `card-1` ... `card-6` | Focusable buttons | 3x2 grid, default focus on `card-1`; labels "بطاقة N" / "Card N" |
| `selected-label` | Text | "المختار: لا شيء" / "Selected: none", then "المختار: بطاقة N" / "Selected: Card N" after SELECT on card N |
| `search-field` | TextField | placeholder "ابحث" / "Search" |
| `back-count` | Text | "رجوع: N" / "Back: N", incremented by MENU/BACK on the root view while N < 3; at N >= 3 BACK takes its default action (leaves the app) |

Strings are in a two-language table in `DemoTVOS/Strings.swift`.

## Build

From the repository root (needs Xcode with the tvOS Simulator platform installed):

```sh
xcodebuild -project examples/demo-tvos/DemoTVOS.xcodeproj -scheme DemoTVOS \
  -destination 'generic/platform=tvOS Simulator' -derivedDataPath /tmp/fahis-demotvos-dd build
```

Target: tvOS 18.0, Swift 6, bundle id `dev.pinsay.fahis.demotvos`. Code signing is off (simulator only).
