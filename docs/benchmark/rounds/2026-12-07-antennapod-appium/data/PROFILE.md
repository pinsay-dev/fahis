# Benchmark profile

Fixed profile for the Fahis vs Espresso vs Maestro benchmark on AntennaPod. Machine-readable twin: `profile.json`.

## Host
- Apple M5 Pro, 18 cores, 48 GiB RAM, macOS 27.2.1 (build 26B131); `preflight.sh` fails on any difference below
- JVM Maestro runs on: Zulu 17 at `/Library/Java/JavaVirtualMachines/zulu-17.jdk/Contents/Home`; `run.sh` exports it as `JAVA_HOME` and unsets `JAVA_OPTS` and `MAESTRO_OPTS` before the Maestro call. First line of `java -version`: `openjdk version "17.0.21.1" 2026-11-17 LTS`
- adb: `Android Debug Bridge version 1.0.41`
- emulator: `Android emulator version 37.3.10.0 (build_id 16970787) (CL:N/A)`; system image `android-34/google_apis_playstore/arm64-v8a` `Pkg.Revision=14`
- AVD `config.ini` lines pinned by preflight: `hw.ramSize=4096`, `hw.cpu.ncore=4`, `disk.dataPartition.size=6G`, `image.sysdir.1=system-images/android-34/google_apis_playstore/arm64-v8a/`, `hw.gpu.mode=swiftshader_indirect`, `abi.type=arm64-v8a`, `hw.lcd.width=1080`, `hw.lcd.height=2400`, `hw.lcd.density=420`
- `pm list packages -3` (sorted): `de.danoeh.antennapod.core.tests`, `de.danoeh.antennapod.debug`, `dev.pinsay.fahis.ime`, `io.appium.uiautomator2.server`, `io.appium.uiautomator2.server.test`; preflight allows exactly the three Fahis helpers (`io.appium.uiautomator2.server`, `io.appium.uiautomator2.server.test`, `dev.pinsay.fahis.ime`) to be present or absent
- Power: `pmset -g batt` first line `Now drawing from 'AC Power'`; Low Power Mode off (`pmset -g | grep lowpowermode` prints nothing on this Mac, recorded as the empty string)
- `order.sh` holds `caffeinate -i -m -s -w $$`; preflight run from `order.sh` (`BENCH_IN_ORDER=1`) fails without `PreventUserIdleSystemSleep 1` in `pmset -g assertions`, a manual preflight only warns
- Harness: the host polls for fixture ready and for the fixture's exit every 0.2 s (`ready_wait_s`, `release_wait_s` columns of `runs.tsv`; the part of `ready_wait_s` between the file appearing and the next poll is unknown, at most 0.2 s)
- JDK used for the build: **Temurin 21.0.13.1+2 (OpenJDK 21.0.13.1 2026-11-17 LTS)** at `~/tmp/oss-bench/jdk21-dl/jdk-21.0.13.1+2/Contents/Home`. Homebrew cask temurin@21 needs sudo (not available); the same Temurin 21.0.13.1 tarball from api.adoptium.net was unpacked to a user folder. Build env also set ANDROID_HOME=~/Library/Android/sdk (no local.properties, no file edits).
- Gradle 9.3.1
- Maestro 2.13.0 (`~/.maestro/bin/maestro`)

## Clone
- `~/antennapod-bench`, commit `08d5fba29907fdbe2f39e27afaa5b7b5873604a9`; push URL `private`.
- Build: `./gradlew :app:assemblePlayDebug :app:assemblePlayDebugAndroidTest -PtestBuildType=debug`

## APKs
| | path | sha256 | package | versionName |
|---|---|---|---|---|
| app | `app/build/outputs/apk/play/debug/app-play-debug.apk` | `7bc4d5ebef1bd2668e0662b04203902de63cca5ce9f2f121eca9dcbc48963061` | `de.danoeh.antennapod.debug` | 3.13.0-beta1 (code 3130001) |
| test | `app/build/outputs/apk/androidTest/play/debug/app-play-debug-androidTest.apk` | `10ab82cb08593bfc12fe40bdecf0a8bd53ea72b1991b98e6456a954c353454c6` | `de.danoeh.antennapod.core.tests` | (none) |

**Instrumentation:** runner `androidx.test.runner.AndroidJUnitRunner`, target `de.danoeh.antennapod.debug`, component
`de.danoeh.antennapod.core.tests/androidx.test.runner.AndroidJUnitRunner`. Note: the test package is
`de.danoeh.antennapod.core.tests`, **not** `de.danoeh.antennapod.debug.test` as first expected (use the real one).

## AVD `fahis-oss-34` (`~/.android/avd/fahis-oss-34.avd/config.ini`, as pinned)
```
AvdId=fahis-oss-34
avd.ini.displayname=Fahis OSS bench API 34
avd.ini.encoding=UTF-8
PlayStore.enabled=true
abi.type=arm64-v8a
hw.cpu.arch=arm64
hw.cpu.ncore=4
hw.ramSize=4096
vm.heapSize=228
disk.dataPartition.size=6G
hw.device.manufacturer=Google
hw.device.name=pixel_6
hw.lcd.width=1080
hw.lcd.height=2400
hw.lcd.density=420
hw.initialOrientation=portrait
hw.keyboard=yes
hw.mainKeys=no
hw.dPad=no
hw.trackBall=no
hw.battery=yes
hw.sdCard=no
hw.audioInput=no
hw.camera.back=none
hw.camera.front=none
hw.gps=yes
hw.accelerometer=yes
hw.gyroscope=yes
hw.gpu.enabled=yes
hw.gpu.mode=swiftshader_indirect
image.sysdir.1=system-images/android-34/google_apis_playstore/arm64-v8a/
tag.id=google_apis_playstore
tag.display=Google Play
tag.ids=google_apis_playstore
tag.displaynames=Google Play
target=android-34
runtime.network.latency=none
runtime.network.speed=full
showDeviceFrame=no
```
Emulator 37.3.10.0 (build_id 16970787). Command:
```
emulator -avd fahis-oss-34 -port 5582 -no-window -no-audio -no-boot-anim -no-snapshot -gpu swiftshader_indirect -camera-back none
```
(started detached with `nohup`, log `~/tmp/oss-bench/emulator-5582.log`; serial `emulator-5582`, `emu avd name` = `fahis-oss-34`)

## Device settings read back from emulator-5582
```
{
  "window_animation_scale": "0",
  "transition_animation_scale": "0",
  "animator_duration_scale": "0",
  "stay_on_while_plugged_in": "15",
  "screen_off_timeout": "2147483647",
  "battery": [
    "AC powered: false",
    "USB powered: false",
    "status: 2",
    "level: 100"
  ],
  "system_locale": "en-US",
  "default_input_method": "com.google.android.inputmethod.latin/com.android.inputmethod.latin.LatinIME"
}
```
Preflight also checks `default_input_method`, `screen_off_timeout` and the system locale, and prints `adb devices` (other emulators are a warning).
`ro.build.fingerprint` = `google/sdk_gphone64_arm64/emu64a:14/UE1A.230829.036.A4/12096271:user/release-keys`

## Load gate (`profile.json` `load_gate`)
`LOAD_MAX=18`, `LOAD_WAIT_MAX_S=1200`, poll every 15 s. Rule: before each method's three-tool group (and before each INFRA group re-run), `order.sh` waits until the 1-minute load average is below 18 (the core count), checking every 15 s, for at most 20 min; the wait and the load are recorded; on timeout the group runs anyway and its rows get `load_gate=timeout` (kept, and reported apart). `order.sh` reads these as its defaults.

## Fahis binary
- `~/tmp/oss-bench/bin/fahis-0.1.4/fahis`: `fahis 0.1.4 (darwin/arm64, go1.27.4)`, sha256 `4d0887625530bb9f1e32117f7c4bb0cb2d9e9ba075a12c674ba79d10aab241a2`
- tarball `fahis/dist/fahis_0.1.4_darwin_arm64.tar.gz` sha256 `9f777cf778ea3c02f80fb59e6c9eddac6d0be6ec41a65b1fbf7017a6038e924c` = its line in `dist/checksums.txt`
- the released 0.1.4 is the counted binary; the F6 fix is not in it. IME apk `~/.fahis/cache/ime/fahis-ime.apk` exists.

## Test APK v2
- Test APK v2 (`apks.test_v2`, `~/tmp/oss-bench/apk/test-v2.apk`) adds `BenchErrorPathsTest` and its fixtures; `preflight.sh` accepts it only with `BENCH_TEST_APK=v2`. The app APK is still the profile one (`apks.app`), never rebuilt.
