# Fahis Native Demo (Android)

A minimal native Java Android app used as a baseline test fixture for Fahis, built directly with `aapt2`, `javac`, `d8`, `zipalign`, and `apksigner` (no Gradle).

## What the app contains

- Arabic/English login screen with live language toggle and RTL/LTR layout direction switching.
- User name input field mirrored live into an `echo` TextView (Unicode/Arabic round-trip oracle).
- Secure password field (`password="true"`).
- Validation error label shown when logging in with an empty user name.
- Mixed Arabic/Latin text (`رقم الطلب: ORD-2026-42`).
- Delayed label that displays `جاهز` / `Ready` 2000 ms after tapping the start button.
- Long list screen (`ListActivity`) with 200 rows (`عنصر 1..200` or `Item 1..200`).
- Local WebView screen (`WebActivity`) loading `file:///android_asset/webview.html` with an input, live echo, and button, without `INTERNET` permission.
- `UnsafeInputActivity`: field `unsafe_input` that hides its full text from the keyboard, for the unsafe-replacement test.

## How to build

Prerequisites:
- Android SDK with `build-tools/36.0.0` and `platforms/android-37.0` (`ANDROID_HOME`, defaults to `$HOME/Library/Android/sdk`).
- JDK 11+ (`javac`, `keytool`) and `zip`.

From the repository root:

```sh
sh examples/demo-native-android/build.sh
```

The script prints the output APK path: `examples/demo-native-android/build/fahis-native-demo.apk`.

Install and launch on the emulator:

```sh
adb -s emulator-5554 install -r examples/demo-native-android/build/fahis-native-demo.apk
adb -s emulator-5554 shell am start -n dev.pinsay.fahis.demo.nativeapp/.MainActivity
```

## IDs list

Android resource IDs (`dev.pinsay.fahis.demo.nativeapp:id/<name>`):

| ID | Activity | View | Description |
|---|---|---|---|
| `title` | `MainActivity` | `TextView` | Heading ("تسجيل الدخول" / "Sign in") with `accessibilityHeading` |
| `lang_toggle` | `MainActivity` | `Button` | Switches language ("English" / "العربية") and re-renders |
| `user` | `MainActivity` | `EditText` | User name input |
| `password` | `MainActivity` | `EditText` | Password input (`TYPE_TEXT_VARIATION_PASSWORD`) |
| `login` | `MainActivity` | `Button` | Login button ("دخول" / "Log in") |
| `echo` | `MainActivity` | `TextView` | Live mirror of `user` input via `TextWatcher` |
| `error` | `MainActivity` | `TextView` | Empty until `login` is tapped with an empty user name |
| `mixed` | `MainActivity` | `TextView` | Mixed Arabic/ASCII text (`رقم الطلب: ORD-2026-42`) |
| `delay_start` | `MainActivity` | `Button` | Triggers the 2000 ms delayed label |
| `delayed` | `MainActivity` | `TextView` | Shows "انتظار" / "Waiting" after `delay_start`, then "جاهز" / "Ready" 2000 ms later |
| `launch_args` | `MainActivity` | `TextView` | The launch extras `fahis_text`, `fahis_count`, `fahis_big`, `fahis.flag`, `fahis_token` (shown only when launched with one of them; the token only as `set`/`none`) |
| `open_list` | `MainActivity` | `Button` | Opens `ListActivity` |
| `open_web` | `MainActivity` | `Button` | Opens `WebActivity` |
| `items` | `ListActivity` | `ListView` | 200-item list |
| `web` | `WebActivity` | `WebView` | Local asset WebView |

WebView HTML element IDs (`assets/webview.html`):

| ID | Element | Description |
|---|---|---|
| `web_input` | `<input>` | Text input with `aria-label="حقل الويب"` |
| `web_echo` | `<p>` | Live mirror of `web_input` with `aria-live="polite"` |
| `web_button` | `<button>` | Submit button ("إرسال") |
