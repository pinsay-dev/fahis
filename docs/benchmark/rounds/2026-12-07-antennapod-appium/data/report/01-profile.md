| Item | Value |
|---|---|
| App | AntennaPod 3.13.0-beta1, commit 08d5fba |
| App APK sha256 (first 12) | 7bc4d5ebef1b |
| Test APK sha256 (first 12) | 10ab82cb0859 |
| Test APK v2: sha256 (first 12), source commit (first 9) | 511286d395eb, 7d844a382 |
| Test APK v3: sha256 (first 12), source commit (first 9) | 05173053c7ca, 7e574cfaa |
| Build command | ./gradlew :app:assemblePlayDebug :app:assemblePlayDebugAndroidTest -PtestBuildType=debug |
| Host | Apple M5 Pro, 18 cores, 48 GB, macOS 27.2.1 |
| AVD | fahis-oss-34 (hw.ramSize=4096; hw.cpu.ncore=4; disk.dataPartition.size=6G; image.sysdir.1=system-images/android-34/google_apis_playstore/arm64-v8a/; hw.gpu.mode=swiftshader_indirect; abi.type=arm64-v8a; hw.lcd.width=1080; hw.lcd.height=2400; hw.lcd.density=420) |
| System image revision | 14 |
| Emulator | Android emulator version 37.3.10.0 (build_id 16970787) (CL:N/A) |
| Emulator command | emulator -avd fahis-oss-34 -port 5582 -no-window -no-audio -no-boot-anim -no-snapshot -gpu swiftshader_indirect -camera-back none |
| Device fingerprint | google/sdk_gphone64_arm64/emu64a:14/UE1A.230829.036.A4/12096271:user/release-keys |
| Device settings | animator_duration_scale=0; battery=AC powered: false, USB powered: false, status: 2, level: 100; default_input_method=com.google.android.inputmethod.latin/com.android.inputmethod.latin.LatinIME; screen_off_timeout=2147483647; stay_on_while_plugged_in=15; system_locale=en-US; transition_animation_scale=0; window_animation_scale=0 |
| adb | Android Debug Bridge version 1.0.41 |
| Fahis version | fahis 0.1.4 (darwin/arm64, go1.27.4) |
| Fahis binary sha256 | 4d0887625530bb9f1e32117f7c4bb0cb2d9e9ba075a12c674ba79d10aab241a2 |
| Maestro version | 2.13.0 |
| Appium version | 3.9.1 |
| Appium driver | appium-uiautomator2-driver 8.7.3 |
| Appium client | Appium-Python-Client 5.3.1, pytest 8.4.2 |
| Node for Appium | v26.14.0 |
| Appium server | 127.0.0.1:4725, started once per batch, outside the timed command |
| Appium capabilities | appium:autoGrantPermissions=false; appium:automationName="UiAutomator2"; appium:newCommandTimeout=120; appium:noReset=true; appium:udid="emulator-5582"; platformName="Android" |
| UIA2 server Appium installs (version / versionCode) | 10.7.6 / 285 |
| UIA2 server Fahis 0.1.4 pins (version, versionCode) | v10.6.6, 278 |
| Round | appium-phone-round: tools espresso, fahis, appium, maestro; measured round 2026-12-04-antennapod, harness base commit b4f56b789 |
| JDK for Maestro (host) | openjdk version "17.0.21.1" 2026-11-17 LTS |
| JDK for the app build | Temurin 21.0.13.1+2 (OpenJDK 21.0.13.1 2026-11-17 LTS) |
| Gradle | 9.3.1 |
| Load gate | 1-minute load average below 18, polled every 15 s, at most 1200 s; on timeout the group runs and its rows are marked load_gate=timeout |
| Poll interval of the harness | 0.2 s |
