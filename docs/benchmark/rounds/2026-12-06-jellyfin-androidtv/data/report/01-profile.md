| Item | Value |
|---|---|
| App | Jellyfin for Android TV tag v0.20.1, commit ddd51d00, package org.jellyfin.androidtv.debug |
| App build | ./gradlew :app:assembleDebug (debug; versionName 0.0.0-dev.1); JDK Temurin 21.0.13.1+2 (OpenJDK 21.0.13.1 2026-11-17 LTS); Gradle 9.9.2 |
| App APK sha256 (first 12) | 694f451edcfc |
| Espresso test APK sha256 (first 12) | 3eea66ff2e1f |
| Host | Apple M5 Pro, 18 cores, 48 GB, macOS 27.2.1 (26B131) |
| AVD | fahis-tv-34: 1920 x 1080, density 320, RAM 2048 MB, image system-images/android-34/android-tv/arm64-v8a/ (revision 3) |
| AVD pinned settings | hw.ramSize = 2048; disk.dataPartition.size = 6442450944; image.sysdir.1 = system-images/android-34/android-tv/arm64-v8a/; abi.type = arm64-v8a; hw.lcd.width = 1920; hw.lcd.height = 1080; hw.lcd.density = 320; hw.dPad = yes; tag.id = android-tv |
| Emulator | Android emulator version 37.3.10.0 (build_id 16970787) (CL:N/A) |
| Emulator command | emulator -avd fahis-tv-34 -port 5584 -no-window -no-audio -no-boot-anim -no-snapshot -gpu swiftshader_indirect -camera-back none |
| Device | emulator-5584 |
| Device fingerprint | google/sdk_google_atv64_arm64/emu64a:14/UTT1.240131.001.F1/11825476:user/dev-keys |
| Device settings | animator_duration_scale=0; arabic_method=per-app locale: cmd locale set-app-locales org.jellyfin.androidtv.debug --locales ar (reset: en-US); default_input_method=com.google.android.inputmethod.latin/com.android.inputmethod.latin.LatinIME; screen_off_timeout=2147483647; screensaver_enabled=0; stay_on_while_plugged_in=15; system_locale=en-US; transition_animation_scale=0; window_animation_scale=0 |
| adb | Android Debug Bridge version 1.0.41 |
| Fahis | fahis 0.1.6 (darwin/arm64, go1.27.4); binary sha256 (first 12) 9273c18719f0 |
| Appium | 3.9.1 with appium-uiautomator2-driver 8.7.3; Appium-Python-Client 5.3.1; pytest 8.4.2 |
| UiAutomator2 helper pairs | Fahis: versionCode 278; Appium: versionCode 285 (each tool's own pair is installed outside timing) |
| Maestro | 2.13.0 |
| JDK for Maestro (host) | openjdk version "21.0.13.1" 2026-11-17 LTS |
| Jellyfin server | Jellyfin Server 12.4.0 (tag v12.4, commit 83d0d0e7), http://127.0.0.1:8096, reached from the device as http://10.0.2.2:8096; 40 movies, 8 episodes |
| Load gate | before each scenario's four-tool group wait until the 1-minute load average is below 18, polled every 15 s, at most 1200 s; on timeout the group runs and its rows carry load_gate=timeout |

The `profile.json` in `data/` has the home-folder path replaced by `~`; the `profile_sha256` in the stamps below is of the unscrubbed original.

## Stamps taken at the start of each counted run (first 12 characters of each hash)

| locale | time | clone_head | profile sha256 | app APK sha256 | Fahis binary sha256 |
|---|---|---|---|---|---|
| en | 2026-12-08T18:49:27Z | 35773a7323ca | bacc813b5051 | 694f451edcfc | 9273c18719f0 |
| ar | 2026-12-08T20:20:02Z | 35773a7323ca | bacc813b5051 | 694f451edcfc | 9273c18719f0 |
