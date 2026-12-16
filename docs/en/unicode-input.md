---
topic: unicode-input
title: Unicode Input
---

# Unicode Input on Android

Fahis treats Arabic and arbitrary Unicode text as first-class input. General Unicode input **never** uses `adb shell input text`, which breaks on non-ASCII characters and shell escaping.

## Which releases contain the keyboard

Fahis types a secret (a `fill` with `secret` or `secretEnv`, such as a password) on Android through its own keyboard app, the Fahis Unicode IME, when the `fill` adds to the field (`replace: false`, which `ecr replay` always uses) or sets `inputMode: ime`. A `fill` with the defaults (`replace: true`, `inputMode: auto`) sets a secret without the keyboard.

- **Fahis 0.1.9 and earlier do not contain it.** On a normal install, a secret `fill` that needs the keyboard fails with `UNSUPPORTED_CAPABILITY`. To use one of these versions, build the keyboard from the source (`sh android/unicode-ime/build.sh`; it needs JDK 17, Android build-tools 36.0.0 and the `android-37.0` platform) and copy `android/unicode-ime/build/fahis-ime.apk` to `~/.fahis/cache/ime/fahis-ime.apk` (`$FAHIS_HOME/cache/ime/fahis-ime.apk` when `FAHIS_HOME` is set).
- **Releases after 0.1.9 contain it.** The first session on a device installs it; you do nothing. A file you placed at that path is still used first: delete it to use the built-in one.
- **TestingBot's cloud devices never have it**, in any release: there a secret `fill` that needs the keyboard fails with `UNSUPPORTED_CAPABILITY` ([TestingBot](testingbot.md)).

## Input Flow

1. Resolve and focus the exact target field.
2. Verify the target is editable.
3. Select the requested input mode (`auto` or `ime`).
4. Apply replace or append semantics.
5. Read back the field value where readable.
6. Report protected-field verification as `unavailable`.

In `auto` mode, Fahis first uses UIA2 set-text behavior (the integrated input flow is being qualified in Phase 1). If readback mismatches or is unreadable, it falls back to the Fahis Unicode IME **only** when the field can be safely cleared and verified empty. If safe replacement cannot be established, Fahis fails explicitly with `INPUT_VERIFICATION_UNAVAILABLE` rather than risking duplicate text.

## The Fahis Unicode IME and Security Boundary

Package: `dev.pinsay.fahis.ime` (Protocol `1`).

The helper APK contains an `InputMethodService` (protected by `android.permission.BIND_INPUT_METHOD`) and an exported token `ContentProvider` (`dev.pinsay.fahis.ime.session`). It has **no** `INTERNET` permission and **no** unauthenticated broadcast receiver.

Security boundary:

- The host generates 32 random bytes and provisions the token over stdin via `adb -s SERIAL shell content write --uri content://dev.pinsay.fahis.ime.session/token`.
- The provider verifies the Binder caller UID is `shell` (`2000`) or `root` (`0`). Other apps are rejected.
- Communication uses an abstract Unix socket (`localabstract:fahis_ime_v1_<userId>`) over an owned `adb` forward.
- The service checks kernel-supplied peer credentials (accepting only `shell` or `root` UIDs) and compares the session token in constant time.
- Neither the token nor submitted text is logged or written to disk.
- On session close, cancellation, or recovery, Fahis restores the previous enabled and default IME state.

Note: A trusted ADB-authorized host is privileged and outside this protection boundary.

## Verification States

- **Verified:** Readback from the field matches the submitted text.
- **Unavailable (`verification: "unavailable"`):** Used for protected fields (such as passwords) where the editor accepted the operation but does not expose plaintext readback. This is not a verified-value result.
- **Error (`INPUT_VERIFICATION_UNAVAILABLE`):** Returned when safe replacement or readback verification cannot be established on a non-protected field.
