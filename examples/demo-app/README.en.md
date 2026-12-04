# Fahis Demo App (Flutter)

A deterministic Flutter benchmark application for Fahis with stable `Semantics.identifier` values on every interactive or asserted widget. Flutter exposes these identifiers as Android `resource-id` and iOS `accessibilityIdentifier`.

Application ID: `dev.pinsay.fahis.demo`

## Screens

1. **Home:** Title header, language toggle (Arabic RTL by default, English LTR), and navigation buttons to all feature screens.
2. **Login:** Username and password fields, submit button, empty-username validation error, and navigation back to Home on success.
3. **Long List:** `ListView.builder` with 500 items.
4. **Delayed:** Start button that transitions status to "جاهز" / "Ready" after 2 seconds.
5. **Unicode:** Text input mirrored verbatim in an echo label, mixed Arabic/Latin text, and a bidi string literally containing `U+200F`.
6. **Cards (DPAD):** 6 focusable cards in a `Wrap` using `FocusableActionDetector` with a visible focus border and a selected-card indicator.
7. **Settings:** Controlled ID rename toggle for healer testing, seeded RTL defect toggle on the login form, and a state reset button.

## Semantics Identifiers

| Screen | Identifier (`Semantics.identifier`) | Description |
|---|---|---|
| Home | `home-root` | Home scaffold body |
| Home | `home-title` | Home header (`header: true`), shows "مرحبًا"/"Welcome" after login |
| Home | `lang-toggle` | Switches between Arabic (`ar`) and English (`en`) |
| Home | `nav-login` | Navigates to Login screen |
| Home | `nav-list` | Navigates to Long List screen |
| Home | `nav-delayed` | Navigates to Delayed screen |
| Home | `nav-unicode` | Navigates to Unicode screen |
| Home | `nav-cards` | Navigates to Cards screen |
| Home | `nav-settings` | Navigates to Settings screen |
| Login | `login-form` | Login form container |
| Login | `user-name` | Username `TextField` (becomes `username-field` when `toggle-ids` is on) |
| Login | `password` | Password `TextField` (`obscureText: true`) |
| Login | `login-submit` | Submit button (becomes `submit-login` when `toggle-ids` is on) |
| Login | `login-error` | Validation error ("اسم المستخدم مطلوب"/"User name is required") |
| Long List | `long-list` | 500-item `ListView.builder` |
| Long List | `item-<n>` | List item `n` (`1..500`) |
| Delayed | `delay-start` | Starts the 2-second timer |
| Delayed | `delay-status` | Status text ("جاهز"/"Ready" after 2 s) |
| Unicode | `unicode-input` | Input `TextField` |
| Unicode | `unicode-echo` | Mirrors `unicode-input` verbatim |
| Unicode | `mixed-text` | Mixed text: `رقم الطلب: ORD-2026-42` |
| Unicode | `bidi-text` | Text literally containing `U+200F` with "مرحبا" |
| Cards | `card-1` .. `card-6` | 6 focusable DPAD/tap cards |
| Cards | `card-selected` | Shows the last selected card ID |
| Settings | `toggle-ids` | Renames `user-name` -> `username-field` and `login-submit` -> `submit-login` |
| Settings | `toggle-rtl-defect` | Forces `TextDirection.ltr` on the login form while language is Arabic |
| Settings | `reset-data` | Resets all app state to defaults |

## Build, Test, and Run

```bash
cd examples/demo-app
flutter analyze
flutter test
flutter build apk --debug
adb -s <device-id> install -r build/app/outputs/flutter-apk/app-debug.apk
adb -s <device-id> shell am start -n dev.pinsay.fahis.demo/.MainActivity
```

Arabic README: [README.md](README.md)
