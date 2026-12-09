# Fahis 0.1.6, Espresso, Appium 3.9.1 and Maestro 2.13.0 on Jellyfin for Android TV

Date: 2026-12-09

This round compares four UI-test tools on the same ten Android TV scenarios of one app, Jellyfin for Android TV v0.20.1,
on one emulated TV device (`fahis-tv-34`, Android 14 TV image, 1920×1080, DPAD only), in English and in Arabic. Every
number in this report is produced by a committed script (`bench/report.py`) from the files in `data/`; the tables below
are pasted from its output unchanged.

## ملخص بالعربية

- قورنت في هذه الجولة أربع أدوات لاختبار الواجهة: Fahis 0.1.6 وEspresso وAppium 3.9.1 وMaestro 2.13.0، على تطبيق Jellyfin لأجهزة Android TV (الإصدار v0.20.1) وعلى محاكٍ واحد للتلفاز، وبأزرار الاتجاهات فقط.
- كتب وكلاء ذكاء اصطناعي من النموذج نفسه مجموعات الاختبار الأربع للسيناريوهات العشرة نفسها (52 فحصًا، منها 20 فحص تركيز).
- شُغّلت كل مجموعة 10 مرات لكل سيناريو بالإنجليزية وبالعربية (واجهة من اليمين إلى اليسار).
- نسبة النجاح من المحاولة الأولى بالإنجليزية: Espresso 100% وMaestro 100% وAppium 94% وFahis 85%. نسبة Fahis هي الأدنى بين الأدوات الأربع.
- بالعربية: Espresso 100% وFahis 85% وAppium 94% وMaestro 99%؛ وإخفاق Maestro الوحيد بالعربية كان في بدء المشغّل (driver start).
- إخفاقات Fahis الـ15 بالإنجليزية هي 10 في السيناريو S07 (الخلل F2 في الإدخال النصي) و5 في S09 (الخلل F3 عند تسجيل الدخول)؛ وإخفاقات Appium الستة كلها في S09.
- كل الإخفاقات حُسبت كما قيست، ولم تُجرَ أي إعادة تشغيل.
- الزمن في التسعة سيناريوهات التي نجحت فيها الأدوات الأربع، الوسيط الكلي بالثواني بالإنجليزية: Espresso 7.8 وFahis 10.0 وAppium 9.5 وMaestro 15.6.
- وبالعربية: Espresso 7.9 وFahis 10.4 وAppium 9.5 وMaestro 15.1.
- Fahis أبطأ من Espresso ومن Appium وأسرع من Maestro؛ ووسيطه أقل من وسيط Appium في سيناريو واحد فقط (S01).
- دعم التركيز (20 فحصًا): Fahis أصلي في فحصين وبحلّ التفافي في 18 فحصًا بمجموع 284 سطرًا؛ وAppium أصلي في فحص واحد وبحلّ التفافي في 19 بمجموع 24 سطرًا؛ وEspresso أصلي في 8 وبحلّ التفافي في 12 بمجموع 30 سطرًا؛ وMaestro أصلي في 19 ولا يستطيع فحصًا واحدًا (S06.1) بمجموع 180 سطرًا.
- الأعطال المزروعة: 7 أعطال، كل عطل 3 مرات لكل أداة (84 تشغيلًا).
- أعطال التركيز الثلاثة (B1 وB2 وB3) اكتشفتها الأدوات الأربع في كل التشغيلات التسعة. الاكتشاف الكلي: Appium 21 من 21 وMaestro 21 من 21 وEspresso 18 وFahis 18. لا عطل فاتَ أي أداة ولا إنذار كاذب.
- الحالات التي لم يمكن الحكم فيها: Espresso في العطل B4 (3 تشغيلات) لأنه يقرأ النصوص من موارد التطبيق فتغيير نص إنجليزي ليس إخفاقًا عنده بحكم تصميمه؛ وFahis في العطل B6 (3 تشغيلات) لأنه أخفق في خطوة الإدخال النصي برسالة الخلل F2 قبل الوصول إلى الفحص المقصود.
- الوسيط الزمني للإبلاغ عن العطل المكتشف بالثواني: Espresso 12.35 وFahis 12.60 وAppium 14.40 وMaestro 21.80 (على 18 تشغيلًا مكتشَفًا لـ Espresso وFahis و21 لـ Appium وMaestro، فالأعطال ليست نفسها)؛ وفي أعطال التركيز: 8.40 و11.70 و10.70 و21.30 على الترتيب نفسه. التعافي على النسخة السليمة 7 من 7 لكل أداة.
- العطل B7 (انهيار عند اختيار فيلم): ذكرت رسالة Espresso وFahis الانهيار في التشغيلات الثلاثة، ولم تذكره رسالة Appium ولا Maestro.
- الموارد (السيناريوهات التسعة المشتركة، بالإنجليزية): وسيط عملية Fahis على المضيف 29.1 ميغابايت و0.46 ثانية معالج؛ وعميل Appium 38.0 ميغابايت و0.19 ثانية معالج (164.9 ميغابايت و0.31 ثانية مع الخادم)؛ وMaestro 386.6 ميغابايت و6.81 ثانية معالج. وزمن معالج الجهاز الوسيط عند Fahis (7.44 ثانية) أعلى منه عند Appium (5.83) وEspresso (4.07). ويجري عمل Espresso على الجهاز نفسه.
- التأليف: مجموعة Fahis هي الأكبر (1020 سطرًا، إضافةً إلى 832 سطرًا في نسخها العربية)، ثم Maestro 640 وEspresso 390 وAppium 237.
- أهم التحفظات: محاكٍ واحد وليس جهاز تلفاز حقيقيًا؛ والاختبارات كتبها وكلاء ذكاء اصطناعي لا مطوّرو التطبيق؛ وجهاز مضيف مشترك؛ وفحوص التركيز في Fahis 0.1.6 تقريبية في 19 فحصًا من 20 (18 منها تربط عنوان البطاقة بالعقدة المركّزة بـ within_bounds، والفحص S05.4 تقريبي في الأدوات الأربع)؛ والذين أجروا الجولة يصنعون Fahis. الأرقام المعتمدة هي لإصدار Fahis 0.1.6 فقط، وقد صدر 0.1.7 بعد تثبيت الملف المقيس (انظر قسم Fahis issues).

## Summary

- **What was run.** Four suites (Fahis 0.1.6, Espresso, Appium 3.9.1 with the UiAutomator2 driver, Maestro 2.13.0) implement the same 10 scenarios and 52 checks, 20 of them focus checks. Each scenario ran 10 times per tool in English and in Arabic (RTL), with the tool order rotated per iteration: 100 first-try attempts per tool and locale (400 per locale), no INFRA attempt, no re-run.
- **Pass rates.** Fahis's clean pass rate is the lowest of the four. English, first try: Espresso 100%, Maestro 100%, Appium 94%, Fahis 85%. Arabic: Espresso 100%, Maestro 99%, Appium 94%, Fahis 85%. Fahis's 15 English failures are 10 in S07 (finding F2) and 5 in S09 (finding F3); Appium's 6 are all in S09 (the same cause as F3). The one Maestro Arabic failure is a driver start (Clean runs, Arabic, (e)). All are counted as measured.
- **Time.** On the 9 scenarios where all four tools have a PASS (S07 is left out because Fahis has none), the median `total_s` in English is Espresso 7.8, Fahis 10.0, Appium 9.5, Maestro 15.6 seconds; in Arabic 7.9, 10.4, 9.5, 15.1. Fahis is slower than Espresso and than Appium and faster than Maestro; its median is below Appium's in one of the 9 scenarios (S01).
- **Focus.** Of the 20 focus checks, Fahis makes 2 natively and 18 with a named workaround (284 lines in FOCUS.tsv); Appium 1 and 19 (24 lines); Espresso 8 and 12 (30 lines); Maestro 19 natively and 1 it cannot make (S06.1; 180 lines). Fahis has the most code for focus. 19 of Fahis's 20 focus checks are `approx`: 18 bind the card's title to the focused node by `within_bounds` (the 18 workarounds in the focus table), and S05.4 (the focused grid child, checked apart from its title) is `approx` for all four tools.
- **Seeded breaks.** 7 breaks × 3 runs × 4 tools = 84 judged runs. All four tools caught all 9 runs of the 3 focus breaks. Overall caught: Appium 21 of 21, Maestro 21 of 21, Espresso 18 (3 not judgeable: B4), Fahis 18 (3 not judgeable: B6). No tool missed a break; none raised a false alarm. Median time to report (caught): Espresso 12.35 s, Fahis 12.60 s, Appium 14.40 s, Maestro 21.80 s (over 18 caught runs for Espresso and Fahis and 21 for Appium and Maestro, so not the same breaks); on the focus breaks 8.40, 11.70, 10.70, 21.30 s. Recovery on the unbroken app: 7 of 7 for each tool. On B7 (a crash) the Espresso and Fahis messages name the crash in 3 of 3 runs; Appium's and Maestro's in 0.
- **Resources (same-scope table, common-PASS, English).** Fahis's host process peaks at a median 29.1 MB and 0.46 CPU s; Appium's client at 38.0 MB and 0.19 CPU s (164.9 MB and 0.31 CPU s with the server); Maestro's at 386.6 MB and 6.81 CPU s. Fahis's median device CPU (7.44 s) is higher than Appium's (5.83 s) and Espresso's (4.07 s). Espresso's host figures are the `am instrument` shell: its work runs on the device.
- **Authoring.** The Fahis suite is the largest in lines (1020, plus 832 in its Arabic variants), then Maestro 640, Espresso 390, Appium 237 (Authoring). Wall minutes include the suites' own device proof runs.
- **Caveats.** One emulator, a shared host, tests written by AI coding agents (one model for all four), and the people who ran the round make Fahis. See "What this does not show".

## Method

**App.** Jellyfin for Android TV v0.20.1 (commit `ddd51d00`), a debug build from source, with a local Jellyfin server 12.4 built from source on the host. It was chosen because it is open source, built for Android TV with DPAD focus throughout, and runs against a server that can be built locally from source. The app has no UI tests of its own, so the scenarios are written for this round.

**Scenarios and checks.** 10 scenarios (S01–S10: initial focus on Home; DPAD moves along rows and back; open details; BACK with focus restored; an off-screen grid item reached by DPAD only; search with the keyboard; an empty search; a connection error; sign-in; settings and BACK twice) with 52 checks, 20 of them focus checks (initial focus, focus after a move, focus restored after BACK). Each check has a kind (`text`, `exists`, `absent`, `focus`) and names its element by resource id or by the app's string resource, never by position.

**Fixture and timing.** Fixed data on the local server: 40 generated movies, one show, the user `bench`. Before each attempt the harness restores a golden app state (force-stop, clear, restore the app's data from a tar, re-apply the locale) the same way for all four tools; that is `fixture_s`. Each tool then launches the app itself inside `tool_s` (the tool command: `fahis run`; `adb shell am instrument`; `pytest` with an Appium session of its own; `maestro test`), so `tool_s` includes the launch for every tool. `total_s` is the whole attempt, from its start to its end. The Appium server is started once per batch and is not in `tool_s`; its RSS and CPU are measured and shown with the client's (`client_server_*`). The Jellyfin server is a dependency, not a measured tool, and runs on the same host.

**Profile.** One emulator, `fahis-tv-34`, the same AVD for every attempt, 1920×1080, DPAD, animations off, started with the command in the table.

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

#### Stamps taken at the start of each counted run (first 12 characters of each hash)

| locale | time | clone_head | profile sha256 | app APK sha256 | Fahis binary sha256 |
|---|---|---|---|---|---|
| en | 2026-12-08T18:49:27Z | 35773a7323ca | bacc813b5051 | 694f451edcfc | 9273c18719f0 |
| ar | 2026-12-08T20:20:02Z | 35773a7323ca | bacc813b5051 | 694f451edcfc | 9273c18719f0 |


**Order and load gate.** In iteration *i* the tool order is rotation *i* mod 4 of [Espresso, Fahis, Appium, Maestro], per scenario, back to back. Before each scenario's four-tool group the harness waits until the 1-minute load average is below 18 (every 15 s, at most 20 min); on timeout the group runs anyway and its rows are marked `load_gate=timeout`. There are none (Clean runs, (c)). The server is reset to its golden state at the start of every iteration and after every S09 attempt (S09 signs in and revokes the stored token), outside timing.

**Arabic.** The app's per-app locale (`cmd locale set-app-locales … --locales ar`, set by plain `adb`, outside every tool), so the UI is Arabic and right-to-left. The same 10 scenarios run with 22 string names taken from the app's own resources; RTL mirrors DPAD LEFT and RIGHT, and each suite takes its direction keys from the locale (Fahis uses separate `.ar` files for the scenarios whose keys differ). Movie titles and the user name stay Latin (server data). **This round has no separate Arabic text-variant matching cases** (diacritics, alef forms and similar, as in the phone round): the Arabic result here is the same 10 scenarios in an Arabic UI.

**Parity.** `PARITY.tsv` lists every check of every scenario and how each tool makes it: `exact`, `approx:<what differs>` or `not-portable:<why>`. Counts per tool:

#### Cells of PARITY.tsv by status prefix (52 checks)

| status | Espresso | Fahis | Appium | Maestro |
|---|---|---|---|---|
| exact | 37 | 33 | 49 | 46 |
| approx | 15 | 19 | 3 | 5 |
| not-portable | 0 | 0 | 0 | 1 |
| all cells | 52 | 52 | 52 | 52 |

The non-`exact` cells are listed in the appendix. Notes that matter for reading the results:

- **Fahis focus checks are `approx`.** 19 of Fahis's 20 focus checks are `approx`: 18 bind the card's title to the focused node by `within_bounds` (the 18 workarounds in the focus table), and S05.4 (the focused grid child, checked apart from its title) is `approx` for all four tools. Fahis 0.1.6 cannot select a node by a child's text, so those 18 checks bind the card's title to the focused node by `within_bounds`. This is a limit of 0.1.6, not a bug, and it makes a Fahis focus pass weaker than an exact one. Espresso has 15 `approx` cells too, most of them card focus checks (the focus is read from the host `ComposeView`).
- **Non-default settings.** Appium: `allowInvisibleElements=true` around S06.3 only. Fahis: `defaults.foregroundGuardMs: 0` in S09 (finding F4). Espresso: the Compose v2 `androidx.compose.ui.test.junit4.v2.createEmptyComposeRule`.
- **S06.3** (the result card under the keyboard): Appium makes the check with the non-default `allowInvisibleElements` setting around that check only; Maestro has no such setting and checks the results row, which is weaker than checking the card (`approx`). Fahis and Espresso check the card itself.
- **S06.1** (the search field is focused when the screen opens): Maestro cannot name the focused field, so its cell is `not-portable`; the flow asserts only that some node is focused. It is the only `cannot` in the focus table.
- **S03.3** (the year on the details screen) is `approx` for Appium, Espresso and Maestro: the year is found anywhere on the screen, not scoped to the details header.
- **The UiAutomator2 helper swap.** Fahis and Appium each use their own UiAutomator2 helper pair (different versions). Before every Fahis or Appium attempt, outside timing, the harness installs that tool's own pair if another one is on the device, so each tool runs as it would alone and none pays for the other inside `tool_s`. The swaps are counted in Clean runs, (c) (`helper_swaps`). That Fahis 0.1.6 cannot start on a device that has Appium's newer helper is finding F1.

**Statistics.** Per tool and scenario: pass rate, median and the maximum (n = 10 per scenario) or nearest-rank p95 (n ≥ 20) of `total_s` and `tool_s` over PASS attempts; a scenario is flaky if it has both PASS and FAIL. `ALL (common PASS)` uses only the scenarios where every tool has a PASS, so that a scenario one tool cannot pass does not decide the comparison for the others; the report leads with it. Failed attempts are never in the medians.

## Results

### Clean runs, English

Seconds are medians over PASS attempts; `total_hi` / `tool_hi` are the maximum over PASS attempts when n < 20 (per scenario) and the nearest-rank p95 otherwise. Every value below is stats.py's own.

#### (a) ALL (common PASS), 9 scenarios where all four tools have a PASS

Scenarios used: S01, S02, S03, S04, S05, S06, S08, S09, S10

Scenarios left out because a tool has no PASS in them: S07.

| tool | n | pass | fail | infra | flaky | pass_rate | total_med | total_hi | tool_med | tool_hi | fail_total_med | load1_med | rss_mb_med | host_cpu_s_med | adb_cpu_s_med | dev_cpu_s_med | artifact_kb_med | client_server_rss_mb_med | client_server_cpu_s_med |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| espresso | 90 | 90 | 0 | 0 | 0 (attempt FAILs 0) | 100% | 7.8 | 10.0 | 7.5 | 9.6 | - | 4.8 | 9.9 | 0.00 | 0.00 | 4.07 | 4 | - | - |
| fahis | 90 | 85 | 5 | 0 | 1 (attempt FAILs 5) | 94% | 10.0 | 18.5 | 9.6 | 18.0 | 15.4 | 4.9 | 29.1 | 0.46 | 0.03 | 7.44 | 20 | - | - |
| appium | 90 | 84 | 6 | 0 | 1 (attempt FAILs 6) | 93% | 9.5 | 17.2 | 9.1 | 16.8 | 13.4 | 4.8 | 38.0 | 0.19 | 0.05 | 5.83 | 64 | 164.9 | 0.31 |
| maestro | 90 | 90 | 0 | 0 | 0 (attempt FAILs 0) | 100% | 15.6 | 30.5 | 15.1 | 30.1 | - | 4.8 | 386.6 | 6.81 | 0.07 | 7.87 | 148 | - | - |

#### (b) Overall per tool, all 10 scenarios (first-try attempts)

| tool | n | pass | fail | infra | flaky | pass_rate | total_med | total_hi | tool_med | tool_hi | fail_total_med | load1_med | rss_mb_med | host_cpu_s_med | adb_cpu_s_med | dev_cpu_s_med | artifact_kb_med | client_server_rss_mb_med | client_server_cpu_s_med |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| espresso | 100 | 100 | 0 | 0 | 0 (attempt FAILs 0) | 100% | 8.0 | 10.9 | 7.6 | 10.6 | - | 4.9 | 9.9 | 0.00 | 0.00 | 4.11 | 4 | - | - |
| fahis | 100 | 85 | 15 | 0 | 1 (attempt FAILs 15) | 85% | 10.0 | 18.5 | 9.6 | 18.0 | 11.5 | 4.9 | 29.1 | 0.46 | 0.03 | 7.44 | 20 | - | - |
| appium | 100 | 94 | 6 | 0 | 1 (attempt FAILs 6) | 94% | 9.8 | 17.2 | 9.3 | 16.8 | 13.4 | 4.9 | 38.0 | 0.19 | 0.05 | 5.75 | 60 | 165.0 | 0.31 |
| maestro | 100 | 100 | 0 | 0 | 0 (attempt FAILs 0) | 100% | 15.9 | 30.4 | 15.6 | 30.1 | - | 4.8 | 386.6 | 6.85 | 0.07 | 8.02 | 152 | - | - |

#### (c) Helper swaps and load-gate timeouts

| tool | artifact_kb_med_all | artifact_kb_med_fail | helper_swaps |
|---|---|---|---|
| espresso | 4 | - | 0 |
| fahis | 20 | 124 | 98 |
| appium | 62 | 80 | 97 |
| maestro | 152 | - | 0 |

Rows with load_gate=timeout: espresso 0, fahis 0, appium 0, maestro 0

#### (d) Median total_s per scenario and tool (PASS attempts only; `-` = no PASS; `(k/10)` = PASS count)

| scenario | Espresso | Fahis | Appium | Maestro |
|---|---|---|---|---|
| S01 | 7.2 | 5.0 | 5.2 | 8.9 |
| S02 | 7.8 | 13.5 | 11.0 | 16.4 |
| S03 | 8.0 | 11.3 | 10.0 | 14.7 |
| S04 | 8.4 | 12.3 | 11.2 | 16.5 |
| S05 | 10.0 | 18.5 | 17.2 | 30.4 |
| S06 | 8.6 | 10.0 | 8.8 | 14.8 |
| S07 | 10.9 | - (0/10) | 10.1 | 19.4 |
| S08 | 3.2 | 9.4 | 8.5 | 16.4 |
| S09 | 3.9 | 9.7 (5/10) | 8.7 (4/10) | 14.6 |
| S10 | 8.5 | 9.8 | 9.5 | 15.4 |

#### (e) Every non-PASS attempt (first-try attempts; fail_check from fail_checks.tsv, `?` = the tool's output names no check)

| iter | scenario | tool | result | fail_step | fail_check | fail_msg (first 120 chars) |
|---|---|---|---|---|---|---|
| 1 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 1 | S09 | fahis | FAIL | s09-5 | S09.5 | WAIT_TIMEOUT exists not satisfied within 7s; last: not_found |
| 2 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 2 | S09 | appium | FAIL | test_s09 | S09.5 | selenium.common.exceptions.TimeoutException: Message: |
| 2 | S09 | fahis | FAIL | s09-5 | S09.5 | WAIT_TIMEOUT exists not satisfied within 7s; last: not_found |
| 3 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 3 | S09 | appium | FAIL | test_s09 | S09.5 | selenium.common.exceptions.TimeoutException: Message: |
| 4 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 4 | S09 | appium | FAIL | test_s09 | S09.5 | selenium.common.exceptions.TimeoutException: Message: |
| 5 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 5 | S09 | fahis | FAIL | s09-5 | S09.5 | WAIT_TIMEOUT exists not satisfied within 7s; last: not_found |
| 6 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 7 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 7 | S09 | appium | FAIL | test_s09 | S09.5 | selenium.common.exceptions.TimeoutException: Message: |
| 8 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 8 | S09 | appium | FAIL | test_s09 | S09.5 | selenium.common.exceptions.TimeoutException: Message: |
| 9 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 9 | S09 | fahis | FAIL | s09-5 | S09.5 | WAIT_TIMEOUT exists not satisfied within 7s; last: not_found |
| 10 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 10 | S09 | appium | FAIL | test_s09 | S09.5 | selenium.common.exceptions.TimeoutException: Message: |
| 10 | S09 | fahis | FAIL | s09-5 | S09.5 | WAIT_TIMEOUT exists not satisfied within 7s; last: not_found |

Non-PASS attempts: 21 (Espresso 0, Fahis 15, Appium 6, Maestro 0).


### Clean runs, Arabic

Seconds are medians over PASS attempts; `total_hi` / `tool_hi` are the maximum over PASS attempts when n < 20 (per scenario) and the nearest-rank p95 otherwise. Every value below is stats.py's own.

#### (a) ALL (common PASS), 9 scenarios where all four tools have a PASS

Scenarios used: S01, S02, S03, S04, S05, S06, S08, S09, S10

Scenarios left out because a tool has no PASS in them: S07.

| tool | n | pass | fail | infra | flaky | pass_rate | total_med | total_hi | tool_med | tool_hi | fail_total_med | load1_med | rss_mb_med | host_cpu_s_med | adb_cpu_s_med | dev_cpu_s_med | artifact_kb_med | client_server_rss_mb_med | client_server_cpu_s_med |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| espresso | 90 | 90 | 0 | 0 | 0 (attempt FAILs 0) | 100% | 7.9 | 9.9 | 7.5 | 9.5 | - | 6.0 | 9.9 | 0.00 | 0.00 | 4.19 | 4 | - | - |
| fahis | 90 | 85 | 5 | 0 | 1 (attempt FAILs 5) | 94% | 10.4 | 18.7 | 9.9 | 18.3 | 15.5 | 5.9 | 29.0 | 0.46 | 0.03 | 7.61 | 20 | - | - |
| appium | 90 | 84 | 6 | 0 | 1 (attempt FAILs 6) | 93% | 9.5 | 17.2 | 9.1 | 16.8 | 13.4 | 5.9 | 38.0 | 0.20 | 0.05 | 5.78 | 64 | 160.9 | 0.33 |
| maestro | 90 | 89 | 1 | 0 | 1 (attempt FAILs 1) | 99% | 15.1 | 30.7 | 14.7 | 30.3 | 21.0 | 5.9 | 393.4 | 7.08 | 0.06 | 7.97 | 152 | - | - |

#### (b) Overall per tool, all 10 scenarios (first-try attempts)

| tool | n | pass | fail | infra | flaky | pass_rate | total_med | total_hi | tool_med | tool_hi | fail_total_med | load1_med | rss_mb_med | host_cpu_s_med | adb_cpu_s_med | dev_cpu_s_med | artifact_kb_med | client_server_rss_mb_med | client_server_cpu_s_med |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| espresso | 100 | 100 | 0 | 0 | 0 (attempt FAILs 0) | 100% | 8.0 | 10.8 | 7.6 | 10.4 | - | 5.9 | 9.9 | 0.00 | 0.00 | 4.17 | 4 | - | - |
| fahis | 100 | 85 | 15 | 0 | 1 (attempt FAILs 15) | 85% | 10.4 | 18.7 | 9.9 | 18.3 | 11.3 | 5.8 | 29.0 | 0.46 | 0.03 | 7.61 | 20 | - | - |
| appium | 100 | 94 | 6 | 0 | 1 (attempt FAILs 6) | 94% | 9.5 | 17.2 | 9.0 | 16.8 | 13.4 | 5.7 | 38.0 | 0.20 | 0.05 | 5.70 | 60 | 161.0 | 0.32 |
| maestro | 100 | 99 | 1 | 0 | 1 (attempt FAILs 1) | 99% | 16.1 | 30.7 | 15.7 | 30.3 | 21.0 | 5.7 | 393.0 | 7.09 | 0.06 | 8.11 | 152 | - | - |

#### (c) Helper swaps and load-gate timeouts

| tool | artifact_kb_med_all | artifact_kb_med_fail | helper_swaps |
|---|---|---|---|
| espresso | 4 | - | 0 |
| fahis | 20 | 120 | 97 |
| appium | 62 | 84 | 97 |
| maestro | 152 | 0 | 0 |

Rows with load_gate=timeout: espresso 0, fahis 0, appium 0, maestro 0

#### (d) Median total_s per scenario and tool (PASS attempts only; `-` = no PASS; `(k/10)` = PASS count)

| scenario | Espresso | Fahis | Appium | Maestro |
|---|---|---|---|---|
| S01 | 7.2 | 5.2 | 5.3 | 9.0 |
| S02 | 8.0 | 13.6 | 11.1 | 16.5 |
| S03 | 7.8 | 11.4 | 10.1 | 14.6 |
| S04 | 8.4 | 12.3 | 11.4 | 16.4 |
| S05 | 9.9 | 18.7 | 17.2 | 30.6 |
| S06 | 8.8 | 9.7 | 8.1 | 14.1 (9/10) |
| S07 | 10.8 | - (0/10) | 9.5 | 18.3 |
| S08 | 3.1 | 9.4 | 8.6 | 16.3 |
| S09 | 4.0 | 9.9 (5/10) | 8.9 (4/10) | 14.9 |
| S10 | 8.6 | 9.9 | 9.1 | 14.9 |

#### (e) Every non-PASS attempt (first-try attempts; fail_check from fail_checks.tsv, `?` = the tool's output names no check)

| iter | scenario | tool | result | fail_step | fail_check | fail_msg (first 120 chars) |
|---|---|---|---|---|---|---|
| 1 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 1 | S09 | fahis | FAIL | s09-5 | S09.5 | WAIT_TIMEOUT exists not satisfied within 7s; last: not_found |
| 2 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 2 | S09 | fahis | FAIL | s09-5 | S09.5 | WAIT_TIMEOUT exists not satisfied within 7s; last: not_found |
| 3 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 3 | S09 | fahis | FAIL | s09-5 | S09.5 | WAIT_TIMEOUT exists not satisfied within 7s; last: not_found |
| 3 | S09 | appium | FAIL | test_s09 | S09.5 | selenium.common.exceptions.TimeoutException: Message: |
| 4 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 5 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 5 | S09 | fahis | FAIL | s09-5 | S09.5 | WAIT_TIMEOUT exists not satisfied within 7s; last: not_found |
| 5 | S09 | appium | FAIL | test_s09 | S09.5 | selenium.common.exceptions.TimeoutException: Message: |
| 6 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 6 | S09 | appium | FAIL | test_s09 | S09.5 | selenium.common.exceptions.TimeoutException: Message: |
| 7 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 7 | S09 | appium | FAIL | test_s09 | S09.5 | selenium.common.exceptions.TimeoutException: Message: |
| 8 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 9 | S06 | maestro | FAIL | maestro | ? | exit 1:  Maestro Android driver did not start up in time on emulator [ emulator-5584 ] (driver port 49710)  The stack tr |
| 9 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 9 | S09 | appium | FAIL | test_s09 | S09.5 | selenium.common.exceptions.TimeoutException: Message: |
| 10 | S07 | fahis | FAIL | a3 | S07.1 | INPUT_VERIFICATION_UNAVAILABLE entered text did not match after IME fallback |
| 10 | S09 | appium | FAIL | test_s09 | S09.5 | selenium.common.exceptions.TimeoutException: Message: |
| 10 | S09 | fahis | FAIL | s09-5 | S09.5 | WAIT_TIMEOUT exists not satisfied within 7s; last: not_found |

Non-PASS attempts: 22 (Espresso 0, Fahis 15, Appium 6, Maestro 1).


**How to read the clean runs.**

- *Pass rates:* Fahis's clean pass rate is the lowest of the four (85% in both locales). Its failures are two defects, both open: **S07** fails 10 of 10 in each locale (F2: `fill` reports `INPUT_VERIFICATION_UNAVAILABLE` on the search field whenever the query has no results, although the text is in the field), and **S09** fails 5 of 10 in each locale (F3: the sign-in is sent twice and the second request revokes the first token; see the findings). Appium fails S09 6 of 10 in each locale for the same reason (its text setter takes the same path); Maestro (`inputText`) and Espresso do not. The one Maestro failure (Arabic, iteration 9, S06) is a driver that did not start in time (`Maestro Android driver did not start up in time`); its fail_check is `?` because Maestro's output names no check.
- *Time:* the table in (a) is the comparison; Fahis's median is above Espresso's and Appium's in 8 of the 9 common scenarios in both locales and below Maestro's in all 9. It is lower than Espresso's and than Appium's in S01 only (5.0 against 7.2 and 5.2 s in English).
- *Resources:* the helper swaps (c) are outside timing. Appium's server RSS is an end-of-attempt snapshot and `ps` CPU excludes children that have already exited, so `client_server_*` is a lower bound for Appium; the artifacts are each tool's default output (Fahis `--output`, Maestro `--test-output-dir`, Appium's pytest XML and a server log slice, Espresso's saved instrument output), so `artifact_kb_med` compares defaults, not like with like; the adb server CPU is host-wide, not per tool; Espresso's host RSS and CPU are the `am instrument` shell (its work runs on the device), so they are not comparable with the other three. Device CPU is the whole device's busy time delta.
- *Load:* the median load1 of the host is in the tables (about 5 in English and 6 in Arabic); the host was shared (see "What this does not show").
- *Every failure* is listed in (e) with its fail_check: 21 in English (Fahis 15, Appium 6) and 22 in Arabic (the same, plus the Maestro driver start). Fahis's and Appium's S09 failures are at S09.5 (Home is not shown after the sign-in), Fahis's S07 failures at S07.1 (the text-entry step).

### Focus

#### Focus checks: how each tool makes the check (lines of code in brackets)

`native` = a built-in focus assertion or wait of the tool; `workaround:<name>` = named code the suite adds; `cannot` = the tool cannot make the check.

| check_id | Espresso | Fahis | Appium | Maestro |
|---|---|---|---|---|
| S01.3 | workaround:host-composeview-focus (1) | workaround:within_bounds-focused-card (16) | workaround:focused-attribute (1) | native (10) |
| S02.1 | workaround:host-composeview-focus (1) | workaround:within_bounds-focused-card (16) | workaround:focused-attribute (1) | native (10) |
| S02.2 | workaround:host-composeview-focus (1) | workaround:within_bounds-focused-card (16) | workaround:focused-attribute (1) | native (10) |
| S02.3 | workaround:host-composeview-focus (1) | workaround:within_bounds-focused-card (16) | workaround:focused-attribute (1) | native (10) |
| S02.4 | workaround:host-composeview-focus (1) | workaround:within_bounds-focused-card (16) | workaround:focused-attribute (1) | native (10) |
| S02.5 | workaround:host-composeview-focus (1) | workaround:within_bounds-focused-card (16) | workaround:focused-attribute (1) | native (10) |
| S02.6 | workaround:host-composeview-focus (1) | workaround:within_bounds-focused-card (16) | workaround:focused-attribute (1) | native (10) |
| S02.7 | workaround:host-composeview-focus (1) | workaround:within_bounds-focused-card (15) | workaround:focused-attribute (1) | native (10) |
| S03.1 | workaround:host-composeview-focus (1) | workaround:within_bounds-focused-card (16) | workaround:focused-attribute (1) | native (10) |
| S03.5 | native (7) | workaround:within_bounds-focused-card (15) | workaround:focused-attribute (2) | native (10) |
| S04.4 | workaround:host-composeview-focus (1) | workaround:within_bounds-focused-card (16) | workaround:focused-attribute (1) | native (10) |
| S05.4 | native (4) | native (11) | native (3) | native (10) |
| S06.1 | native (1) | native (7) | workaround:focused-attribute (1) | cannot (5) |
| S06.4 | workaround:host-composeview-focus (1) | workaround:within_bounds-focused-card (16) | workaround:focused-attribute (1) | native (10) |
| S09.6 | workaround:host-composeview-focus (1) | workaround:within_bounds-focused-card (16) | workaround:focused-attribute (1) | native (10) |
| S10.1 | native (2) | workaround:within_bounds-focused-card (12) | workaround:focused-attribute (2) | native (7) |
| S10.3 | native (1) | workaround:within_bounds-focused-card (12) | workaround:focused-attribute (1) | native (7) |
| S10.4 | native (1) | workaround:within_bounds-focused-card (12) | workaround:focused-attribute (1) | native (7) |
| S10.6 | native (1) | workaround:within_bounds-focused-card (12) | workaround:focused-attribute (1) | native (7) |
| S10.8 | native (1) | workaround:within_bounds-focused-card (12) | workaround:focused-attribute (1) | native (7) |

#### Per tool: focus checks by kind of support

| tool | focus checks | native | workaround | cannot | sum of loc_lines |
|---|---|---|---|---|---|
| Espresso | 20 | 8 | 12 | 0 | 30 |
| Fahis | 20 | 2 | 18 | 0 | 284 |
| Appium | 20 | 1 | 19 | 0 | 24 |
| Maestro | 20 | 19 | 0 | 1 | 180 |

#### Clean-run result of each focus check (attempts in which the check passed / attempts)

`passed` = the attempt PASSed, or it failed at a later check of the scenario; `failed` = it failed at this check; `not reached` = it failed at an earlier check; `unknown` = its fail_check is `?` (listed in the table of non-PASS attempts). Cells with a count other than passed show it. `cannot` = the tool cannot make this check (the table above), so its attempts are not counted as passed.

| check_id | Espresso en | Espresso ar | Fahis en | Fahis ar | Appium en | Appium ar | Maestro en | Maestro ar |
|---|---|---|---|---|---|---|---|---|
| S01.3 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S02.1 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S02.2 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S02.3 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S02.4 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S02.5 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S02.6 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S02.7 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S03.1 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S03.5 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S04.4 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S05.4 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S06.1 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | cannot | cannot |
| S06.4 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 9/10 (1 unknown) |
| S09.6 | 10/10 | 10/10 | 5/10 (5 not reached) | 5/10 (5 not reached) | 4/10 (6 not reached) | 4/10 (6 not reached) | 10/10 | 10/10 |
| S10.1 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S10.3 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S10.4 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S10.6 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S10.8 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |


All focus checks that were reached passed in every clean attempt of every tool, except Maestro's Arabic S06 attempt that failed at the driver start (S06.4: 1 unknown). The S09.6 cells for Fahis and Appium are low because the attempts failed at S09.5, before the check (`not reached`), not because focus was wrong. Maestro's S06.1 is shown as `cannot`: Maestro cannot name the focused search field, so the cell is not counted as passed (the flow only checks that some node has focus).

### Seeded breaks

Seven breaks, built as patched APKs of the same commit and installed only for their runs. Each break names its target scenario; each tool ran it 3 times on the patched APK (English), and after each break's runs the unbroken APK was put back and S01 run once (recovery). A run is `caught` when the tool fails at or after the break's target check; a failure at a check before the target is `fail-other` (not judgeable); `n/a-resource-bound` is a break the tool cannot see by design and that PASSed. The `msg_*` columns score the tool's own failure message with fixed rules (never by hand): `msg_step` names the failing step, `msg_expected` and `msg_actual` show the expected and the actual value, `msg_screenshot` refers to a screenshot file; `msg_crash` is whether the message names a crash.

#### The seven breaks and the verdict of each of the 3 repetitions (the file's verdict words, in file order)

Each break runs its target scenario 3 times per tool, locale en, on a patched APK of the same commit (patched APK sha256, first 12, from BUILDS.tsv). B1-B3 are the focus breaks.

| break | what changed | focus break | target | APK | Espresso | Fahis | Appium | Maestro |
|---|---|---|---|---|---|---|---|---|
| B1 | wrong initial focus on Home (focus starts on the second row) | focus | S01 | 97e71fff97db | caught, caught, caught | caught, caught, caught | caught, caught, caught | caught, caught, caught |
| B2 | focus not restored after BACK from details (Home re-selects the first card) | focus | S04 | 075132929d4a | caught, caught, caught | caught, caught, caught | caught, caught, caught | caught, caught, caught |
| B3 | DPAD RIGHT on a row skips one card | focus | S02 | cfe405f0398c | caught, caught, caught | caught, caught, caught | caught, caught, caught | caught, caught, caught |
| B4 | the details action button's English string changed by one letter | - | S03 | 4c2a7b997046 | n/a-resource-bound, n/a-resource-bound, n/a-resource-bound | caught, caught, caught | caught, caught, caught | caught, caught, caught |
| B5 | a resource id used by S05/S07 renamed | - | S05 | 8da6df19b76a | caught, caught, caught | caught, caught, caught | caught, caught, caught | caught, caught, caught |
| B6 | search results delayed 15 s (past every declared wait) | - | S06 | cbd13a2045c4 | caught, caught, caught | fail-other, fail-other, fail-other | caught, caught, caught | caught, caught, caught |
| B7 | a crash on SELECT of a movie card | - | S03 | 0eedcf9794fb | caught, caught, caught | caught, caught, caught | caught, caught, caught | caught, caught, caught |

#### Per tool (21 runs each on the breaks)

| tool | runs | caught | fail-other | n/a-resource-bound | median time_to_report_s over caught | msg_step / msg_expected / msg_actual / msg_screenshot summed over caught | msg_crash on B7 (of 3) | crashed_or_hung | recovery PASS/total |
|---|---|---|---|---|---|---|---|---|---|
| Espresso | 21 | 18 | 0 | 3 | 12.35 | 18 / 15 / 15 / 0 | 3 | 0 | 7/7 |
| Fahis | 21 | 18 | 3 | 0 | 12.60 | 18 / 18 / 18 / 18 | 3 | 0 | 7/7 |
| Appium | 21 | 21 | 0 | 0 | 14.40 | 21 / 3 / 3 / 0 | 0 | 0 | 7/7 |
| Maestro | 21 | 21 | 0 | 0 | 21.80 | 21 / 21 / 0 / 21 | 0 | 0 | 7/7 |

time_to_report_s is the tool command's own time to its failure report (fixture excluded). Recovery: after each break's runs the unbroken APK pair is put back and S01 runs once; PASS means the tool works again (one row per break, 7 per tool).

#### Summary per tool (84 judged runs = 7 breaks x 3 repetitions x 4 tools)

| tool | caught | missed (false-pass) | false alarm | not judgeable (by word) | other verdict words | median time to report s (caught) | recovery |
|---|---|---|---|---|---|---|---|
| Espresso | 18 | 0 | 0 | n/a-resource-bound 3 | 0 | 12.35 | 7/7 |
| Fahis | 18 | 0 | 0 | fail-other 3 | 0 | 12.60 | 7/7 |
| Appium | 21 | 0 | 0 | 0 | 0 | 14.40 | 7/7 |
| Maestro | 21 | 0 | 0 | 0 | 0 | 21.80 | 7/7 |

#### Focus breaks only (B1-B3): 9 runs per tool

| tool | runs | caught | other verdict words | median time to report s (caught) |
|---|---|---|---|---|
| Espresso | 9 | 9 | 0 | 8.40 |
| Fahis | 9 | 9 | 0 | 11.70 |
| Appium | 9 | 9 | 0 | 10.70 |
| Maestro | 9 | 9 | 0 | 21.30 |


- **Focus breaks (B1–B3):** all four tools caught all 9 runs. No tool missed any of the seven breaks and none raised a false alarm.
- **Fahis, B6 (`fail-other`, 3 runs):** Fahis failed at the text-entry step (`INPUT_VERIFICATION_UNAVAILABLE`), before the target check S06.3: the same message as finding F2 (the search field with no results yet). The break was therefore not judged for Fahis; this is not a catch and not a miss.
- **Espresso, B4 (`n/a-resource-bound`, 3 runs):** the Espresso suite reads its strings from the app's resources, so a changed English string is not a failure for it, by design. It passed these runs; they are not judgeable, not a miss.
- **B7:** Espresso's and Fahis's messages name the crash in all 3 runs; Appium's and Maestro's do not (their messages do not name the crash). They caught the break all the same: `caught` is about the failure, `msg_crash` about what the message says.
- **Clarity:** per the sums over caught runs, Fahis's messages scored on all four points in all 18, Maestro's on step, expected and screenshot but not actual in 21, Espresso's on step in 18, expected and actual in 15, and none has a screenshot, Appium's on step in 21 and expected and actual in 3. Appium's empty `TimeoutException: Message:` scores neither.
- **Time to report** is the tool's own `tool_s`; the medians are over caught runs only, so Espresso's and Fahis's are over 18 runs and the others over 21 (different breaks).

### Authoring

Authoring cost of each suite. Runs, wall minutes, tokens and models come from the recorded agent runs of each suite task (resumed runs count as runs). **Wall minutes include the suite's own device proof runs** (3 x 10 scenarios x 2 locales). Tokens: input + output; cache tokens (read + write) apart. A one-run edit of the parity table (under one minute) is not in the rows.

| work | tool | runs | wall minutes | tokens (input + output) | cache tokens (read + write) | model | suite size (non-blank lines) |
|---|---|---|---|---|---|---|---|
| Fahis suite (+ its PARITY/FOCUS columns) | Fahis | 2 | 78.8 | 102599 | 21225559 | claude-sonnet-5-5 | 1020 (+ 832 in the .ar files) |
| Espresso suite (+ Compose UI testing API) | Espresso | 1 | 31.6 | 64602 | 9001405 | claude-sonnet-5-5 | 390 |
| Appium suite | Appium | 3 | 181.6 | 64367 | 13813466 | claude-sonnet-5-5 | 237 |
| Maestro suite + the pilot run of all four tools | Maestro | 1 | 52.7 | 49023 | 7403877 | claude-sonnet-5-5 | 640 |
| suite and table fixes after the method review (all four suites; apart) | all four | 1 | 2.8 | 22640 | 3926263 | claude-sonnet-5-5 | - |

#### Suite size (non-blank lines)

| tool | files counted | files | non-blank lines |
|---|---|---|---|
| Fahis | `fahis/*.yaml` without the `.ar` files, + `fahis.config.json` | 11 | 1020 |
| Fahis, Arabic variants | `fahis/*.ar.fahis.yaml` | 8 | 832 |
| Espresso | `app/src/androidTest/kotlin/**/*.kt` + `app/src/androidTest/res/values/bench.xml` | 4 | 390 |
| Appium | `bench/appium/test_scenarios.py` | 1 | 237 |
| Maestro | `bench/maestro/*.yaml` | 10 | 640 |


The rows are the suite-writing task of each tool (the Maestro row includes its pilot run of all four tools) and, apart, the fixes to all four suites after the method review. All four were written by the same kind of AI coding agent, claude-sonnet-5-5 through Claude Code, one task per tool, from the scenario list only; no suite task read another tool's suite. The Fahis suite has the most lines (it also has separate Arabic files, counted apart); the Appium suite has the fewest. Lines of code are not a measure of effort, and the wall minutes are not a measure of the tool alone: they include the suite's own device proof runs and every resumed run (the Appium task has 3 runs, after questions on S06.3 and S09).

## What this does not show

- **One emulator and one image; no real TV hardware.** Timings and focus behaviour on a physical TV box, other Android TV versions or other emulator settings may differ.
- **A local Jellyfin server on the host,** with 40 generated movies; no network, no real library, no real artwork.
- **The tests were written by AI coding agents** from a scenario list, **one model for all four suites**, not by people who know each tool well. There are no original tests by the app's developers (the app has none). A suite written by an expert, or by a different model, could be shorter, faster or steadier for any of the four tools.
- **The Espresso suite was written for this benchmark** and lives in the app's test source set; an app team would normally own it and its test hooks.
- **The black-box tools need the fixture for setup** (the app's state is restored from outside); Espresso runs inside the app's process.
- **A shared host.** Other work ran on the Mac during the runs (load1 medians in Clean runs, (a) and (b), about 5 in English and 6 in Arabic against 18 as the gate). The tool order was rotated to spread this, not to remove it.
- **Appium 3.9.1 although Appium 4 exists** (released 2026-11-15): the round fixed Appium 3 with its UiAutomator2 driver 8.7.3 in advance.
- **Focus checks are approximate for Fahis** (19 of its 20: 18 by `within_bounds` and S05.4, which is `approx` for all four tools) and for Espresso's cards; a pass is not the same strength across tools. The `ALL (common PASS)` table leaves out S07, so it does not describe the whole scenario list; Clean runs, (b) does.
- **Seeded breaks are 7, 3 runs each, one locale (English),** and each tool failing at a check is scored from its own message by fixed rules; 6 of the 84 runs (3 Espresso on B4, 3 Fahis on B6) are not judgeable.
- **No separate Arabic text-matching cases** in this round (see Method).
- **The people who ran the round make Fahis.** The method was fixed and reviewed by an AI model of another family before the counted runs; every number comes from the committed script, and every failure is listed. That does not make the round independent.

## Fahis issues this benchmark found

The counted numbers are Fahis 0.1.6. A fix found later does not change them.

- **F1: Fahis 0.1.6 cannot start on a device where a newer UiAutomator2 helper is installed.** It pins `io.appium.uiautomator2.server` v10.6.6 and fails with `INSTALL_FAILED_VERSION_DOWNGRADE` when Appium has left v10.7.6 (as any user who has run Appium on that device would). **Fixed in Fahis 0.1.7, released 2026-12-08, after the counted binary was fixed; it is not in these numbers.** The round avoids it for every tool by installing each tool's own helper pair outside timing (Clean runs, (c)).
- **F2: `fill` fails `INPUT_VERIFICATION_UNAVAILABLE` on the Compose search field whenever the query has no results,** although the text is in the field (queries with results pass). S07 fails for Fahis in every attempt (10 of 10 in each locale), and B6 is not judgeable for it. Open; a fix is requested.
- **F3: the sign-in (S09) fails about half the time while a Fahis session is live** (5 of 10 in each locale). A UiAutomator2 text setter on the password field makes the app send `AuthenticateByName` twice 2 ms apart; the second request revokes the first token, so the app shows "Invalid username and/or password". Fahis's `fill` uses the same UiAutomator2 text-setting path as Appium's `send_keys` (which fails 6 of 10 in each locale), so the same cause is likely; per-key input, Maestro's `inputText` and Espresso do not fail. Open; a fix is requested.
- **F4: a sign-in restarts the app process and Fahis's foreground guard reports it as a crash** (`PRECONDITION_FAILED`). The S09 suite sets `defaults.foregroundGuardMs: 0`, the setting the message itself names. Open; a fix is requested.
- **`within_bounds` focus approximation.** Fahis 0.1.6 cannot select a node by a child's text, so 18 of the 20 focus checks bind the card's title to the focused node by `within_bounds` (19 of the 20 are `approx`: the 18 and S05.4, the focused grid child, which is `approx` for all four tools). Not a bug: a limit of 0.1.6, stated in the parity notes and the focus table.

## Reproduce

The harness, the four suites and the break patches are on a private branch of a clone of Jellyfin for Android TV at `ddd51d00` (GPL; not published), under `bench/` and the app's test source set; the counted runs used the clone at commit `35773a732` (the stamps in the profile table record it). The raw data of every counted run are in `data/` next to this report: `clean-en/` and `clean-ar/` (`runs.tsv`, `stamps.tsv`, `fail_checks.tsv`), `breaks/` (`breaks.tsv`, `gates.tsv`, `runs.tsv`, `BUILDS.tsv`), `tables/` (PARITY, FOCUS, SCENARIOS), `profile.json` (the clone's profile, with private paths replaced; the `profile_sha256` in the stamps is of the original file) and `report/` (every table of this report and `authoring.tsv`). Every table except the Authoring table is produced from these files by the report script; the Authoring table comes from the log of the agent runs.

## Appendix

### A1. Per-scenario tables, English

#### Full per-scenario table (stats.py)

| tool | test | n | pass | fail | infra | flaky | pass_rate | total_med | total_hi | tool_med | tool_hi | fail_total_med | load1_med | rss_mb_med | host_cpu_s_med | adb_cpu_s_med | dev_cpu_s_med | artifact_kb_med | client_server_rss_mb_med | client_server_cpu_s_med |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| espresso | S01 | 10 | 10 | 0 | 0 | - | 100% | 7.2 | 7.5 | 6.8 | 7.1 | - | 4.5 | 9.9 | 0.00 | 0.00 | 3.23 | 4 | - | - |
| espresso | S02 | 10 | 10 | 0 | 0 | - | 100% | 7.8 | 8.3 | 7.5 | 7.9 | - | 5.3 | 9.9 | 0.00 | 0.00 | 3.76 | 4 | - | - |
| espresso | S03 | 10 | 10 | 0 | 0 | - | 100% | 8.0 | 8.5 | 7.5 | 8.1 | - | 4.7 | 9.9 | 0.00 | 0.00 | 3.97 | 4 | - | - |
| espresso | S04 | 10 | 10 | 0 | 0 | - | 100% | 8.4 | 9.0 | 8.1 | 8.6 | - | 4.3 | 9.9 | 0.00 | 0.00 | 4.29 | 4 | - | - |
| espresso | S05 | 10 | 10 | 0 | 0 | - | 100% | 10.0 | 10.2 | 9.6 | 9.8 | - | 4.1 | 9.9 | 0.00 | 0.01 | 5.97 | 4 | - | - |
| espresso | S06 | 10 | 10 | 0 | 0 | - | 100% | 8.6 | 9.0 | 8.2 | 8.6 | - | 5.1 | 9.9 | 0.00 | 0.00 | 4.48 | 4 | - | - |
| espresso | S07 | 10 | 10 | 0 | 0 | - | 100% | 10.9 | 11.3 | 10.6 | 10.9 | - | 5.6 | 9.9 | 0.00 | 0.00 | 4.29 | 4 | - | - |
| espresso | S08 | 10 | 10 | 0 | 0 | - | 100% | 3.2 | 3.6 | 2.8 | 3.3 | - | 5.4 | 9.9 | 0.00 | 0.00 | 2.93 | 4 | - | - |
| espresso | S09 | 10 | 10 | 0 | 0 | - | 100% | 3.9 | 4.0 | 3.5 | 3.6 | - | 5.2 | 9.9 | 0.00 | 0.00 | 4.06 | 4 | - | - |
| espresso | S10 | 10 | 10 | 0 | 0 | - | 100% | 8.5 | 9.0 | 8.1 | 8.6 | - | 4.7 | 9.9 | 0.00 | 0.00 | 4.21 | 4 | - | - |
| fahis | S01 | 10 | 10 | 0 | 0 | - | 100% | 5.0 | 5.1 | 4.5 | 4.6 | - | 4.5 | 27.6 | 0.39 | 0.02 | 4.50 | 20 | - | - |
| fahis | S02 | 10 | 10 | 0 | 0 | - | 100% | 13.5 | 13.6 | 13.0 | 13.2 | - | 4.9 | 30.3 | 0.51 | 0.04 | 9.48 | 24 | - | - |
| fahis | S03 | 10 | 10 | 0 | 0 | - | 100% | 11.3 | 11.6 | 10.9 | 11.2 | - | 4.8 | 29.2 | 0.45 | 0.03 | 7.54 | 20 | - | - |
| fahis | S04 | 10 | 10 | 0 | 0 | - | 100% | 12.3 | 12.5 | 11.8 | 12.1 | - | 4.2 | 29.2 | 0.46 | 0.03 | 8.31 | 20 | - | - |
| fahis | S05 | 10 | 10 | 0 | 0 | - | 100% | 18.5 | 18.9 | 18.0 | 18.4 | - | 4.7 | 30.9 | 0.46 | 0.03 | 10.79 | 20 | - | - |
| fahis | S06 | 10 | 10 | 0 | 0 | - | 100% | 10.0 | 10.1 | 9.5 | 9.6 | - | 4.4 | 29.1 | 0.45 | 0.03 | 7.41 | 20 | - | - |
| fahis | S07 | 10 | 0 | 10 | 0 | - | 0% | - | - | - | - | 11.4 | 4.7 | - | - | - | - | - | - | - |
| fahis | S08 | 10 | 10 | 0 | 0 | - | 100% | 9.4 | 9.5 | 8.9 | 9.0 | - | 5.4 | 28.0 | 0.43 | 0.04 | 5.08 | 20 | - | - |
| fahis | S09 | 10 | 5 | 5 | 0 | FLAKY | 50% | 9.7 | 9.7 | 9.2 | 9.3 | 15.4 | 5.6 | 28.4 | 0.42 | 0.03 | 5.99 | 20 | - | - |
| fahis | S10 | 10 | 10 | 0 | 0 | - | 100% | 9.8 | 10.0 | 9.3 | 9.5 | - | 4.8 | 29.1 | 0.47 | 0.04 | 7.38 | 24 | - | - |
| appium | S01 | 10 | 10 | 0 | 0 | - | 100% | 5.2 | 5.2 | 4.8 | 4.9 | - | 5.0 | 37.9 | 0.18 | 0.04 | 4.23 | 40 | 165.9 | 0.27 |
| appium | S02 | 10 | 10 | 0 | 0 | - | 100% | 11.0 | 11.2 | 10.6 | 10.8 | - | 5.1 | 38.0 | 0.20 | 0.04 | 6.08 | 64 | 165.3 | 0.33 |
| appium | S03 | 10 | 10 | 0 | 0 | - | 100% | 10.0 | 10.1 | 9.5 | 9.7 | - | 4.8 | 38.0 | 0.19 | 0.04 | 5.85 | 54 | 164.9 | 0.29 |
| appium | S04 | 10 | 10 | 0 | 0 | - | 100% | 11.2 | 11.3 | 10.8 | 10.8 | - | 4.7 | 38.0 | 0.19 | 0.05 | 6.08 | 52 | 165.5 | 0.31 |
| appium | S05 | 10 | 10 | 0 | 0 | - | 100% | 17.2 | 17.3 | 16.8 | 16.9 | - | 4.7 | 38.0 | 0.19 | 0.05 | 8.54 | 64 | 160.8 | 0.32 |
| appium | S06 | 10 | 10 | 0 | 0 | - | 100% | 8.8 | 8.8 | 8.3 | 8.4 | - | 4.2 | 38.2 | 0.19 | 0.05 | 5.83 | 60 | 165.7 | 0.32 |
| appium | S07 | 10 | 10 | 0 | 0 | - | 100% | 10.1 | 10.4 | 9.7 | 9.9 | - | 5.2 | 38.0 | 0.19 | 0.04 | 5.05 | 48 | 165.6 | 0.32 |
| appium | S08 | 10 | 10 | 0 | 0 | - | 100% | 8.5 | 9.2 | 8.1 | 8.5 | - | 5.4 | 38.0 | 0.20 | 0.05 | 3.70 | 68 | 164.9 | 0.34 |
| appium | S09 | 10 | 4 | 6 | 0 | FLAKY | 40% | 8.7 | 8.8 | 8.3 | 8.4 | 13.4 | 4.9 | 37.9 | 0.19 | 0.04 | 4.88 | 64 | 165.3 | 0.30 |
| appium | S10 | 10 | 10 | 0 | 0 | - | 100% | 9.5 | 9.6 | 9.1 | 9.2 | - | 4.8 | 38.0 | 0.20 | 0.05 | 5.48 | 72 | 165.2 | 0.33 |
| maestro | S01 | 10 | 10 | 0 | 0 | - | 100% | 8.9 | 9.1 | 8.5 | 8.7 | - | 4.8 | 381.4 | 6.42 | 0.05 | 5.67 | 84 | - | - |
| maestro | S02 | 10 | 10 | 0 | 0 | - | 100% | 16.4 | 17.7 | 16.1 | 17.3 | - | 4.9 | 382.8 | 7.14 | 0.07 | 8.30 | 152 | - | - |
| maestro | S03 | 10 | 10 | 0 | 0 | - | 100% | 14.7 | 16.2 | 14.3 | 15.8 | - | 4.7 | 393.1 | 6.83 | 0.07 | 7.78 | 136 | - | - |
| maestro | S04 | 10 | 10 | 0 | 0 | - | 100% | 16.5 | 18.2 | 16.0 | 17.7 | - | 4.5 | 387.4 | 7.03 | 0.07 | 8.78 | 144 | - | - |
| maestro | S05 | 10 | 10 | 0 | 0 | - | 100% | 30.4 | 31.9 | 30.1 | 31.5 | - | 4.4 | 400.6 | 7.29 | 0.08 | 13.64 | 172 | - | - |
| maestro | S06 | 10 | 10 | 0 | 0 | - | 100% | 14.8 | 16.0 | 14.4 | 15.6 | - | 5.2 | 384.5 | 6.88 | 0.06 | 8.32 | 178 | - | - |
| maestro | S07 | 10 | 10 | 0 | 0 | - | 100% | 19.4 | 21.7 | 19.0 | 21.0 | - | 5.3 | 380.1 | 7.41 | 0.10 | 9.45 | 212 | - | - |
| maestro | S08 | 10 | 10 | 0 | 0 | - | 100% | 16.4 | 16.8 | 16.1 | 16.4 | - | 5.3 | 367.8 | 6.58 | 0.07 | 6.21 | 156 | - | - |
| maestro | S09 | 10 | 10 | 0 | 0 | - | 100% | 14.6 | 15.8 | 14.2 | 15.4 | - | 4.8 | 370.0 | 6.72 | 0.05 | 5.98 | 148 | - | - |
| maestro | S10 | 10 | 10 | 0 | 0 | - | 100% | 15.4 | 16.0 | 14.9 | 15.6 | - | 4.8 | 397.4 | 6.92 | 0.08 | 7.68 | 140 | - | - |


### A2. Per-scenario tables, Arabic

#### Full per-scenario table (stats.py)

| tool | test | n | pass | fail | infra | flaky | pass_rate | total_med | total_hi | tool_med | tool_hi | fail_total_med | load1_med | rss_mb_med | host_cpu_s_med | adb_cpu_s_med | dev_cpu_s_med | artifact_kb_med | client_server_rss_mb_med | client_server_cpu_s_med |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| espresso | S01 | 10 | 10 | 0 | 0 | - | 100% | 7.2 | 8.1 | 6.8 | 7.7 | - | 6.0 | 9.9 | 0.00 | 0.00 | 3.32 | 4 | - | - |
| espresso | S02 | 10 | 10 | 0 | 0 | - | 100% | 8.0 | 8.5 | 7.6 | 8.1 | - | 6.9 | 9.9 | 0.00 | 0.00 | 4.01 | 4 | - | - |
| espresso | S03 | 10 | 10 | 0 | 0 | - | 100% | 7.8 | 8.3 | 7.4 | 8.0 | - | 6.2 | 9.9 | 0.00 | 0.00 | 4.06 | 4 | - | - |
| espresso | S04 | 10 | 10 | 0 | 0 | - | 100% | 8.4 | 9.3 | 8.1 | 8.8 | - | 6.5 | 9.9 | 0.00 | 0.00 | 4.30 | 4 | - | - |
| espresso | S05 | 10 | 10 | 0 | 0 | - | 100% | 9.9 | 11.0 | 9.4 | 10.5 | - | 4.9 | 9.9 | 0.00 | 0.01 | 6.09 | 4 | - | - |
| espresso | S06 | 10 | 10 | 0 | 0 | - | 100% | 8.8 | 9.1 | 8.4 | 8.7 | - | 5.5 | 9.9 | 0.00 | 0.00 | 4.54 | 4 | - | - |
| espresso | S07 | 10 | 10 | 0 | 0 | - | 100% | 10.8 | 11.3 | 10.4 | 10.9 | - | 5.4 | 9.9 | 0.00 | 0.00 | 4.17 | 4 | - | - |
| espresso | S08 | 10 | 10 | 0 | 0 | - | 100% | 3.1 | 3.3 | 2.7 | 2.9 | - | 5.7 | 9.9 | 0.00 | 0.00 | 2.92 | 4 | - | - |
| espresso | S09 | 10 | 10 | 0 | 0 | - | 100% | 4.0 | 4.9 | 3.6 | 4.4 | - | 5.9 | 9.9 | 0.00 | 0.00 | 4.19 | 4 | - | - |
| espresso | S10 | 10 | 10 | 0 | 0 | - | 100% | 8.6 | 9.5 | 8.2 | 9.0 | - | 6.4 | 9.9 | 0.00 | 0.00 | 4.37 | 4 | - | - |
| fahis | S01 | 10 | 10 | 0 | 0 | - | 100% | 5.2 | 6.3 | 4.7 | 5.6 | - | 5.9 | 27.6 | 0.40 | 0.02 | 4.58 | 20 | - | - |
| fahis | S02 | 10 | 10 | 0 | 0 | - | 100% | 13.6 | 14.5 | 13.1 | 13.9 | - | 7.0 | 30.2 | 0.52 | 0.04 | 9.60 | 24 | - | - |
| fahis | S03 | 10 | 10 | 0 | 0 | - | 100% | 11.4 | 12.5 | 10.9 | 11.8 | - | 7.3 | 29.0 | 0.46 | 0.03 | 7.80 | 20 | - | - |
| fahis | S04 | 10 | 10 | 0 | 0 | - | 100% | 12.3 | 12.5 | 11.8 | 12.0 | - | 5.9 | 29.4 | 0.47 | 0.03 | 8.32 | 20 | - | - |
| fahis | S05 | 10 | 10 | 0 | 0 | - | 100% | 18.7 | 20.6 | 18.2 | 19.9 | - | 5.4 | 30.9 | 0.47 | 0.03 | 11.11 | 20 | - | - |
| fahis | S06 | 10 | 10 | 0 | 0 | - | 100% | 9.7 | 9.9 | 9.2 | 9.4 | - | 5.0 | 29.0 | 0.44 | 0.03 | 7.01 | 20 | - | - |
| fahis | S07 | 10 | 0 | 10 | 0 | - | 0% | - | - | - | - | 11.1 | 5.4 | - | - | - | - | - | - | - |
| fahis | S08 | 10 | 10 | 0 | 0 | - | 100% | 9.4 | 9.9 | 9.0 | 9.3 | - | 5.9 | 27.9 | 0.44 | 0.04 | 5.11 | 20 | - | - |
| fahis | S09 | 10 | 5 | 5 | 0 | FLAKY | 50% | 9.9 | 10.7 | 9.5 | 10.1 | 15.5 | 5.7 | 28.6 | 0.42 | 0.03 | 6.16 | 20 | - | - |
| fahis | S10 | 10 | 10 | 0 | 0 | - | 100% | 9.9 | 10.7 | 9.5 | 10.0 | - | 5.7 | 29.1 | 0.47 | 0.04 | 7.50 | 24 | - | - |
| appium | S01 | 10 | 10 | 0 | 0 | - | 100% | 5.3 | 6.0 | 4.8 | 5.4 | - | 5.9 | 38.0 | 0.19 | 0.04 | 4.23 | 40 | 161.7 | 0.30 |
| appium | S02 | 10 | 10 | 0 | 0 | - | 100% | 11.1 | 11.9 | 10.6 | 11.4 | - | 6.5 | 38.0 | 0.20 | 0.05 | 6.12 | 66 | 162.1 | 0.34 |
| appium | S03 | 10 | 10 | 0 | 0 | - | 100% | 10.1 | 10.6 | 9.6 | 10.1 | - | 6.6 | 38.1 | 0.21 | 0.05 | 5.81 | 56 | 162.0 | 0.32 |
| appium | S04 | 10 | 10 | 0 | 0 | - | 100% | 11.4 | 11.9 | 10.9 | 11.4 | - | 5.5 | 38.0 | 0.20 | 0.05 | 6.33 | 52 | 160.2 | 0.33 |
| appium | S05 | 10 | 10 | 0 | 0 | - | 100% | 17.2 | 17.5 | 16.8 | 17.0 | - | 5.9 | 38.0 | 0.20 | 0.05 | 8.34 | 64 | 156.4 | 0.32 |
| appium | S06 | 10 | 10 | 0 | 0 | - | 100% | 8.1 | 8.3 | 7.6 | 7.8 | - | 5.1 | 38.1 | 0.20 | 0.05 | 5.70 | 60 | 161.4 | 0.33 |
| appium | S07 | 10 | 10 | 0 | 0 | - | 100% | 9.5 | 9.5 | 9.0 | 9.1 | - | 5.0 | 38.2 | 0.19 | 0.05 | 4.90 | 48 | 161.6 | 0.32 |
| appium | S08 | 10 | 10 | 0 | 0 | - | 100% | 8.6 | 9.3 | 8.2 | 8.7 | - | 5.6 | 38.0 | 0.20 | 0.05 | 3.69 | 68 | 161.5 | 0.33 |
| appium | S09 | 10 | 4 | 6 | 0 | FLAKY | 40% | 8.9 | 9.6 | 8.4 | 9.0 | 13.4 | 5.9 | 38.0 | 0.20 | 0.05 | 5.17 | 64 | 161.8 | 0.34 |
| appium | S10 | 10 | 10 | 0 | 0 | - | 100% | 9.1 | 10.5 | 8.6 | 10.0 | - | 6.5 | 38.0 | 0.21 | 0.05 | 5.45 | 72 | 160.9 | 0.33 |
| maestro | S01 | 10 | 10 | 0 | 0 | - | 100% | 9.0 | 10.0 | 8.6 | 9.5 | - | 6.2 | 381.0 | 6.91 | 0.05 | 5.62 | 86 | - | - |
| maestro | S02 | 10 | 10 | 0 | 0 | - | 100% | 16.5 | 19.2 | 16.1 | 18.7 | - | 5.9 | 393.6 | 7.41 | 0.06 | 8.28 | 152 | - | - |
| maestro | S03 | 10 | 10 | 0 | 0 | - | 100% | 14.6 | 16.7 | 14.2 | 16.3 | - | 5.9 | 397.9 | 7.05 | 0.06 | 8.02 | 136 | - | - |
| maestro | S04 | 10 | 10 | 0 | 0 | - | 100% | 16.4 | 19.1 | 16.0 | 18.6 | - | 6.8 | 390.5 | 7.25 | 0.06 | 8.69 | 144 | - | - |
| maestro | S05 | 10 | 10 | 0 | 0 | - | 100% | 30.6 | 37.2 | 30.2 | 36.8 | - | 6.2 | 396.9 | 7.56 | 0.08 | 13.54 | 172 | - | - |
| maestro | S06 | 10 | 9 | 1 | 0 | FLAKY | 90% | 14.1 | 14.9 | 13.7 | 14.4 | 21.0 | 5.1 | 406.5 | 7.03 | 0.05 | 8.11 | 180 | - | - |
| maestro | S07 | 10 | 10 | 0 | 0 | - | 100% | 18.3 | 19.4 | 17.9 | 19.0 | - | 5.4 | 385.1 | 7.45 | 0.10 | 9.07 | 212 | - | - |
| maestro | S08 | 10 | 10 | 0 | 0 | - | 100% | 16.3 | 19.4 | 15.9 | 18.9 | - | 5.3 | 387.2 | 6.69 | 0.06 | 6.14 | 156 | - | - |
| maestro | S09 | 10 | 10 | 0 | 0 | - | 100% | 14.9 | 15.1 | 14.5 | 14.7 | - | 5.6 | 364.3 | 6.70 | 0.06 | 6.04 | 152 | - | - |
| maestro | S10 | 10 | 10 | 0 | 0 | - | 100% | 14.9 | 16.6 | 14.5 | 16.1 | - | 6.3 | 393.2 | 7.06 | 0.07 | 7.64 | 130 | - | - |


### A3. Parity cells that are not `exact`

#### Cells whose status is not `exact`

| check_id | tool | status | notes |
|---|---|---|---|
| S01.3 | Espresso | approx:card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api; v2 Compose rule (androidx.compose.ui.test.junit4.v2.createEmptyComposeRule, BenchScenarios.kt:53) used by every Compose check from here on; card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher |
| S01.3 | Fahis | approx:focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api; v2 Compose rule (androidx.compose.ui.test.junit4.v2.createEmptyComposeRule, BenchScenarios.kt:53) used by every Compose check from here on; card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher |
| S02.1 | Espresso | approx:card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api; card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher |
| S02.1 | Fahis | approx:focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api; card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher |
| S02.2 | Espresso | approx:card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api; card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher |
| S02.2 | Fahis | approx:focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api; card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher |
| S02.3 | Espresso | approx:card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api; card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher |
| S02.3 | Fahis | approx:focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api; card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher |
| S02.4 | Espresso | approx:card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api; card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher |
| S02.4 | Fahis | approx:focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api; card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher |
| S02.5 | Espresso | approx:card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api; card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher |
| S02.5 | Fahis | approx:focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api; card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher |
| S02.6 | Espresso | approx:card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api; card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher |
| S02.6 | Fahis | approx:focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api; card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher |
| S02.7 | Espresso | approx:card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api; card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher |
| S02.7 | Fahis | approx:focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api; card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher |
| S03.1 | Espresso | approx:card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api; card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher |
| S03.1 | Fahis | approx:focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api; card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher |
| S03.3 | Espresso | approx:the year is found as a Compose text anywhere on the screen, not scoped to the details header | espresso: compose-api; the year is found as a Compose text anywhere on the screen, not scoped to the details header \| maestro: the year is matched as text on any element of the screen, not restricted to a TextView in the details header (no class selector) |
| S03.3 | Appium | approx:the year TextView is found anywhere on the screen, not scoped to the details header | espresso: compose-api; the year is found as a Compose text anywhere on the screen, not scoped to the details header \| maestro: the year is matched as text on any element of the screen, not restricted to a TextView in the details header (no class selector) |
| S03.3 | Maestro | approx:the year is matched as text on any element of the screen, not restricted to a TextView in the details header (no class selector) | espresso: compose-api; the year is found as a Compose text anywhere on the screen, not scoped to the details header \| maestro: the year is matched as text on any element of the screen, not restricted to a TextView in the details header (no class selector) |
| S03.5 | Fahis | approx:focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector |
| S04.4 | Espresso | approx:card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api; card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher |
| S04.4 | Fahis | approx:focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api; card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher |
| S05.4 | Espresso | approx:focused grid child located by focused state; the item is named by id/title (S05.5) | fahis: the focused predicate names the focused grid child only (role button, state focused, within id/horizontal_grid); the title binding is checked in S05.5, not in this predicate \| appium: S05.4 locates the focused ComposeView child of id/horizontal_grid by @focused='true' and reads id/title \| maestro: one selector cannot say "focused child whose header reads F_MOVIE_37"; asserted as id/title text F_MOVIE_37 above the focused child of id/horizontal_grid |
| S05.4 | Fahis | approx:focused grid child located by focused state; the item is named by id/title (S05.5) | fahis: the focused predicate names the focused grid child only (role button, state focused, within id/horizontal_grid); the title binding is checked in S05.5, not in this predicate \| appium: S05.4 locates the focused ComposeView child of id/horizontal_grid by @focused='true' and reads id/title \| maestro: one selector cannot say "focused child whose header reads F_MOVIE_37"; asserted as id/title text F_MOVIE_37 above the focused child of id/horizontal_grid |
| S05.4 | Appium | approx:focused grid child located by focused state; the item is named by id/title (S05.5) | fahis: the focused predicate names the focused grid child only (role button, state focused, within id/horizontal_grid); the title binding is checked in S05.5, not in this predicate \| appium: S05.4 locates the focused ComposeView child of id/horizontal_grid by @focused='true' and reads id/title \| maestro: one selector cannot say "focused child whose header reads F_MOVIE_37"; asserted as id/title text F_MOVIE_37 above the focused child of id/horizontal_grid |
| S05.4 | Maestro | approx:focused grid child located by focused state; the item is named by id/title (S05.5) | fahis: the focused predicate names the focused grid child only (role button, state focused, within id/horizontal_grid); the title binding is checked in S05.5, not in this predicate \| appium: S05.4 locates the focused ComposeView child of id/horizontal_grid by @focused='true' and reads id/title \| maestro: one selector cannot say "focused child whose header reads F_MOVIE_37"; asserted as id/title text F_MOVIE_37 above the focused child of id/horizontal_grid |
| S06.1 | Maestro | not-portable:Maestro cannot name the focused Search EditText (no id/text/content-desc, no class selector); the flow asserts only that some node is focused | espresso: compose-api \| maestro: the Search EditText is selected as the focused element (no class selector; the only focused node) |
| S06.2 | Maestro | approx:the field is matched by its text Q_MATCH on any element, not by class EditText | espresso: compose-api \| maestro: the field is matched by its text Q_MATCH on any element, not by class EditText |
| S06.3 | Espresso | approx:the row header (View) and the card (Compose node) are checked separately, not as parent and child | espresso: compose-api; the row header (View) and the card (Compose node) are checked separately, not as parent and child \| appium: S06 step-4 wait + S06.3 need allowInvisibleElements=true (default false hides nodes under the IME) \| maestro: card title F_MOVIE_12 is not in the hierarchy while the soft keyboard covers the card titles (0 matches with the keyboard shown, 9 after BACK): asserts id/row_content below the header text lbl_movies |
| S06.3 | Appium | approx:allowInvisibleElements=true (non-default) around S06.3 only, checks the F_MOVIE_12 card under lbl_movies | espresso: compose-api; the row header (View) and the card (Compose node) are checked separately, not as parent and child \| appium: S06 step-4 wait + S06.3 need allowInvisibleElements=true (default false hides nodes under the IME) \| maestro: card title F_MOVIE_12 is not in the hierarchy while the soft keyboard covers the card titles (0 matches with the keyboard shown, 9 after BACK): asserts id/row_content below the header text lbl_movies |
| S06.3 | Maestro | approx:checks the result row (id/row_content) below the lbl_movies header, not the F_MOVIE_12 card: card titles are not in Maestro's tree while the soft keyboard covers them and Maestro has no setting to include them | espresso: compose-api; the row header (View) and the card (Compose node) are checked separately, not as parent and child \| appium: S06 step-4 wait + S06.3 need allowInvisibleElements=true (default false hides nodes under the IME) \| maestro: card title F_MOVIE_12 is not in the hierarchy while the soft keyboard covers the card titles (0 matches with the keyboard shown, 9 after BACK): asserts id/row_content below the header text lbl_movies |
| S06.4 | Espresso | approx:card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api; card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher |
| S06.4 | Fahis | approx:focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api; card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher |
| S07.1 | Maestro | approx:the field is matched by its text Q_NONE on any element, not by class EditText | espresso: compose-api \| maestro: the field is matched by its text Q_NONE on any element, not by class EditText \| fahis: F2: fill reports INPUT_VERIFICATION_UNAVAILABLE on a no-result search; counted as measured |
| S09.6 | Espresso | approx:card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api; card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher |
| S09.6 | Fahis | approx:focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api; card found by its title text through the Compose UI testing API; its focus is read from the host ComposeView (Compose nodes carry no Focused state); the row (content-desc / header) is not part of the matcher |
| S10.1 | Fahis | approx:focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api |
| S10.3 | Fahis | approx:focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api |
| S10.4 | Fahis | approx:focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api |
| S10.6 | Fahis | approx:focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api |
| S10.8 | Fahis | approx:focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector | fahis: focus bound to the element by its text/name lying inside the focused node's bounds (within_bounds with the focused button); Fahis has no has-descendant selector \| espresso: compose-api |

