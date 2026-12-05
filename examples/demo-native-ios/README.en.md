# Fahis Native Demo (iOS)

A minimal SwiftUI iOS app used as a test fixture for Fahis: the iOS twin of `examples/demo-native-android`, with the same
screens, texts, behavior and identifiers. It has no dependencies and loads nothing from the network. There is no
`open_web` button and no WebView or unsafe-input screen here.

## What the app contains

- Arabic/English login screen (Arabic is the start language) with a live language toggle and RTL/LTR layout direction.
- User name field mirrored live into an `echo` text (Unicode/Arabic round-trip check).
- Secure password field.
- Validation error shown when logging in with an empty user name; cleared otherwise.
- Mixed Arabic/Latin text (`رقم الطلب: ORD-2026-42`), the same in both languages.
- Delayed label that shows `جاهز` / `Ready` 2000 ms after tapping the start button.
- List screen with 200 rows (`عنصر 1..200` or `Item 1..200`) and a back button.
- Picker screen: the system photo picker (PHPicker) and the legacy picker as Expo presents it (with editing), the result of the last pick, the camera permission state with a button that asks for it, and a label 45 levels deep.

## How to build

Needs Xcode with the iOS Simulator platform. From the repository root:

```sh
sh examples/demo-native-ios/build.sh
```

It prints the app path: `examples/demo-native-ios/build/DemoNativeIOS.app`. Target: iOS 17.0, bundle id
`dev.pinsay.fahis.demo.nativeios`, code signing off (simulator only).

Install and launch on a Fahis simulator (use only simulators named `fahis-*`):

```sh
xcrun simctl install fahis-ios-27-2 examples/demo-native-ios/build/DemoNativeIOS.app
xcrun simctl launch fahis-ios-27-2 dev.pinsay.fahis.demo.nativeios
```

## IDs list

Accessibility identifiers:

| ID | Screen | Element | Description |
|---|---|---|---|
| `title` | login | Text | Heading ("تسجيل الدخول" / "Sign in") with the header trait |
| `lang_toggle` | login | Button | Switches language ("English" / "العربية") and re-renders |
| `user` | login | TextField | User name input |
| `password` | login | SecureField | Password input |
| `login` | login | Button | Login button ("دخول" / "Log in") |
| `echo` | login | Text | Live mirror of `user` |
| `error` | login | Text | Empty until `login` is tapped with an empty user name ("اسم المستخدم مطلوب" / "User name is required") |
| `mixed` | login | Text | Mixed Arabic/ASCII text |
| `delay_start` | login | Button | Starts the 2000 ms delay ("بدء التأخير" / "Start delay") |
| `delayed` | login | Text | "جاهز" / "Ready" 2000 ms after `delay_start` |
| `open_list` | login | Button | Opens the list screen ("فتح القائمة" / "Open list") |
| `items` | list | List | 200-item list |
| `item-1` ... `item-200` | list | Text | Rows |
| `back` | list | Button | Back to login ("رجوع" / "Back") |
| `open_picker` | login | Button | Opens the Picker screen ("Picker") |
| `pick_photo` | picker | Button | Opens the system photo picker ("اختر صورة") |
| `pick_photo_legacy` | picker | Button | Opens the legacy picker with editing ("اختر صورة وقصّها") |
| `pick_result` | picker | Text | "لا شيء" at first, "اخترت ١" after a pick, "أُلغي" after Cancel |
| `ask_camera` | picker | Button | Asks for the camera permission ("اطلب الكاميرا") |
| `camera_status` | picker | Text | "الكاميرا: لم يُسأل" / "مسموح" / "مرفوض" / "مقيّد" |
| `deep_end` | picker | Label | "عميق", at depth 57 (`deep_1` ... `deep_45`) |
