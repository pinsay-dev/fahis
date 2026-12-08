# Appium 3.9.1, Fahis 0.1.4, Maestro 2.13.0 and AntennaPod's own Espresso tests on AntennaPod

Date: 2026-12-08.

Four UI-test tools were run on the same 22 UI tests of the open-source Android app AntennaPod (3.13.0-beta1, commit `08d5fba`), on one emulator, one app build and one data state: AntennaPod's own Espresso tests, unchanged; the same tests ported to Fahis 0.1.4; the same tests ported to Appium 3.9.1; and the same tests ported to Maestro 2.13.0. Appium is the new tool in this round; the other three run again on the identical profile, in the same rotation. The counted runs ran from 2026-12-07 14:47 to 22:59 UTC. The people who run this benchmark also make Fahis.

<div dir="rtl" lang="ar">

## ملخص بالعربية

- **ما الذي قُورن:** أربع أدوات لاختبار الواجهة على تطبيق AntennaPod (الإصدار 3.13.0-beta1، الالتزام `08d5fba`) على محاكي أندرويد واحد (الواجهة البرمجية 34): اختبارات Espresso الخاصة بالتطبيق كما كتبها مطوروه، وFahis 0.1.4، وAppium 3.9.1 (مع مشغّل UiAutomator2 ‏8.7.3)، وMaestro 2.13.0. شُغّلت 22 حالة اختبار من اختبارات التطبيق، 10 مرات لكل حالة ولكل أداة، بالإنجليزية وبالعربية. Appium هو الأداة الجديدة في هذه الجولة، والأدوات الثلاث الأخرى أُعيد تشغيلها على التهيئة نفسها وداخل التناوب نفسه.
- **الزمن (بالإنجليزية، وسيط الزمن الكلي للمحاولة):** Espresso ‏2.4 ثانية، وFahis ‏6.8 ثانية، وAppium ‏6.1 ثانية، وMaestro ‏14.8 ثانية. أي إن زمن Fahis يساوي 2.83 ضعف زمن Espresso، وزمن Maestro يساوي 2.18 ضعف زمن Fahis، وزمن Appium يساوي 0.90 من زمن Fahis و2.54 ضعف زمن Espresso. Espresso هو الأسرع في هذا القياس. وبالعربية: 2.1 و6.8 و5.9 و14.6 ثانية.
- **الموارد (بالإنجليزية):** وسيط ذاكرة عملية الأداة القصوى على المضيف 9.9 و28.1 و35.9 و396.9 ميغابايت لـ Espresso وFahis وAppium وMaestro على الترتيب، ووسيط زمن المعالج على المضيف 0.00 و0.44 و0.15 و7.13 ثانية. هاتان القيمتان لا تصلحان للمقارنة مع Espresso لأنه يعمل داخل الجهاز؛ والمقياس المشترك هو زمن معالج الجهاز: 2.55 و6.47 و5.18 و8.73 ثانية. قيم Appium هنا لعميله (pytest) وحده؛ أما خادمه، الذي يُشغَّل مرة واحدة لكل دفعة خارج الأمر الموقوت، فوسيط ذاكرته 130.0 ميغابايت (و180.0 ميغابايت كأقصى حد) ووسيط زمن معالجه 0.10 ثانية لكل محاولة، ووسيط ذاكرة العميل والخادم معاً 166.1 ميغابايت.
- **الموثوقية بالإنجليزية:** نجح Espresso في 220 من 220، وFahis في 220 من 220، وAppium في 220 من 220، وMaestro في 220 من 220.
- **الموثوقية بالعربية:** نجح Espresso في 170 من 220 (الإخفاقات الخمسون محكومة بتصميم الاختبارات نفسها: 4 حالات في 10 محاولات لكل منها لأن مساعد الاختبارات يكتب «More options» بالإنجليزية فقط، و10 لأن نص مورد التطبيق «الغاء» يخالف «إلغاء» التي يعرضها الحوار)، وFahis في 220 من 220، وAppium في 210 من 220 (إخفاقاته العشرة في `FeedSettingsTest` من الحالة نفسها: يطابق النص كما هو مكتوب)، وMaestro في 210 من 220 (10 إخفاقات من السبب نفسه).
- **الأعطال المزروعة:** 8 أعطال بثلاث مرات لكل منها، أي 24 تشغيلاً لكل أداة. كشف Espresso 15 عطلاً، وتعذّر الحكم في 9 تشغيلات لأن نصوصه تُقرأ من موارد التطبيق نفسه. كشف Fahis 21 عطلاً وأعطى 3 نجاحات صحيحة في العطل B5 (تغيير تشكيل فقط). كشف Appium 21 عطلاً وأعطى 3 إنذارات كاذبة في B5، وكشف Maestro 21 عطلاً وأعطى 3 إنذارات كاذبة في B5. رسائل فشل Appium تسمّي السطر الذي فشل، لكنها مهلات انتظار مجرّدة بلا قيمة متوقعة أو فعلية ولا لقطة شاشة. ووسيط زمن التقرير (المحاولة كاملة): 1.6 و13.7 و14.3 و18.4 ثانية. وتعافت الأدوات الأربع في 8 من 8 مرات.
- **مسارات الخطأ في التطبيق (N1 إلى N4):** نجح Espresso في 78 من 80، وFahis في 80 من 80، وAppium في 80 من 80، وMaestro في 80 من 80 (كُتبت اختبارات Espresso لهذه المسارات لهذا القياس).
- **مطابقة النص العربي (39 حالة):** Espresso ‏20 من 39، وFahis ‏39 من 39، وMaestro ‏20 من 39، وMaestro مع تعبير نمطي مكتوب يدوياً ‏39 من 39، وAppium بالنص العادي ‏20 من 39، وAppium مع التعبيرات النمطية نفسها ‏39 من 39؛ ويُعيد `appium-regex` استخدام تعبيرات الجولة المقيسة المكتوبة يدوياً، فلا كتابة جديدة تُحسب له.
- **كلفة كتابة الاختبارات (Appium وحده):** حوّل وكيل ذكاء اصطناعي الاختبارات الـ22 إلى Appium في 7.4 دقيقة (تشغيلان)، ثم تحقق من التحويل، بثلاث نجاحات متتالية لكل حالة بالإنجليزية والعربية مع إصلاحاته، في 26.9 دقيقة (تشغيل واحد)، أي 34.3 دقيقة في 3 تشغيلات، و75 محاولة بالإنجليزية حتى أول ثلاث نجاحات متتالية. كُتبت نسختا Fahis وMaestro على مقعد وكيل آخر في الجولة المقيسة، فلا تُقارن كلفة الكتابة بين الأدوات في هذه الجولة.
- **كلفة تبديل تطبيق المساعد (إضافي):** في التناوب يثبّت Fahis وAppium تطبيق مساعد UIA2 الخاص بكل منهما داخل أمرهما الموقوت في معظم المحاولات، مكان تطبيق الآخر. وبجانب مجموعة بلا تبديل (Fahis وحده ثم Appium وحده) يرتفع وسيط الزمن الكلي بالإنجليزية 0.2 ثانية لـ Fahis (6.8 مقابل 6.6 ثانية) و0.4 ثانية لـ Appium (6.1 مقابل 5.7 ثانية)؛ وزمن أمر الأداة: ‏0.0 و0.1 ثانية.
- **أدوات التحكم:** أُعيد تشغيل Espresso وFahis وMaestro على التهيئة نفسها، ووسطاؤها بجانب وسطاء الجولة المقيسة (2026-12-04-antennapod): بالإنجليزية 2.4 و6.8 و14.8 ثانية مقابل 2.4 و6.7 و14.6 ثانية، وبالعربية 2.1 و6.8 و14.6 ثانية مقابل 2.1 و6.6 و14.3 ثانية. وكلها ضمن قيمة p95 في الجولة المقيسة.
- **ما لا يُثبته القياس:** جهاز واحد ومحاكي واحد، ومضيف مشترك مع أعمال أخرى (وسيط الحمل 4.8 إلى 5.0 بالإنجليزية)، وأدوات تعمل من خارج التطبيق وتحتاج إلى تجهيز الحالة من داخله، ونسخ كُتبت بوساطة وكلاء ذكاء اصطناعي انطلاقاً من مصدر Espresso (نسخة Appium على مقعد وكيل آخر)، وعملية خادم Appium خارج `tool_s`، ومطورو Fahis هم من أجرى القياس.

</div>

## Summary

- **What was compared:** four UI-test tools on AntennaPod (3.13.0-beta1, commit `08d5fba`) on one Android emulator (API 34): AntennaPod's own Espresso tests as the app's developers wrote them, Fahis 0.1.4, Appium 3.9.1 (UiAutomator2 driver 8.7.3) and Maestro 2.13.0. 22 of the app's test methods, 10 runs per method and tool, in English and in Arabic.
- **Time (English, median total time of an attempt):** Espresso 2.4 s, Fahis 6.8 s, Appium 6.1 s, Maestro 14.8 s. Fahis takes 2.83 times Espresso's time, Maestro takes 2.18 times Fahis's time, and Appium takes 0.90 times Fahis's time (2.54 times Espresso's). Espresso is the fastest in this measurement. In Arabic: 2.1, 6.8, 5.9 and 14.6 s.
- **Resources (English):** median peak memory of the tool's process on the host 9.9, 28.1, 35.9 and 396.9 MB for Espresso, Fahis, Appium and Maestro; median host CPU time 0.00, 0.44, 0.15 and 7.13 s. These two columns are not comparable with Espresso, which runs on the device; the shared measure is the device's CPU time: 2.55, 6.47, 5.18 and 8.73 s. Appium's figures are its client (pytest) only; its server process, started once per batch outside the timed command, had a median RSS of 130.0 MB (180.0 MB at the most) and a median CPU time of 0.10 s per attempt, and client plus server a median 166.1 MB.
- **Reliability, English:** Espresso 220/220, Fahis 220/220, Appium 220/220, Maestro 220/220.
- **Reliability, Arabic:** Espresso 170/220 (the 50 failures follow from how those tests are written: 4 methods x 10 attempts because the test helper hard-codes the English "More options", and 10 because the app's `cancel_label` string is `الغاء` where the dialog shows `إلغاء`), Fahis 220/220, Appium 210/220 (its 10 failures are that `إلغاء` case in `FeedSettingsTest`: the port matches the text as written), Maestro 210/220 (10 failures from the hamza form of the word "إلغاء").
- **Seeded breaks:** 8 breaks, 3 repetitions, 24 runs per tool. Espresso caught 15 and 9 runs cannot be judged because its expected texts come from the app's own resources. Fahis caught 21 and passed correctly 3 times on break B5 (a diacritic-only change). Appium caught 21 and raised 3 false alarms on B5; Maestro caught 21 and raised 3 false alarms on B5. Appium's failure messages name the failing line but, being plain wait timeouts, give no expected or actual value and no screenshot. Median time to report (whole attempt): 1.6, 13.7, 14.3 and 18.4 s. Recovery on the unbroken app: 8/8 for each tool.
- **App error paths (N1 to N4):** Espresso 78/80, Fahis 80/80, Appium 80/80, Maestro 80/80 (the Espresso tests of N1–N4 were written for this benchmark).
- **Arabic text matching (39 cases):** Espresso 20/39, Fahis 39/39, Maestro 20/39, Maestro with a hand-written tolerant regular expression 39/39, Appium with plain text 20/39, Appium with the same regular expressions 39/39. `appium-regex` reuses the hand-written expressions of the measured round: no new authoring was counted for it.
- **Authoring cost (Appium only):** an AI coding agent ported the 22 tests to Appium in 7.4 min (2 runs), then checked the port, 3 PASS in a row per method in English and in Arabic, with its fixes, in 26.9 min (1 run): 34.3 min in 3 runs, 75 English attempts to the first 3 PASS in a row. The Fahis and Maestro ports were authored on another agent seat in the measured round, so authoring is not compared across tools in this round.
- **Cost of switching helpers (supplementary):** in the rotation Fahis and Appium nearly always install their own UIA2 helper app inside their timed command, replacing the other's. Next to a set without switches (Fahis alone, then Appium alone), the clean English medians are higher by 0.2 s of `total_med` for Fahis (6.8 against 6.6 s) and by 0.4 s for Appium (6.1 against 5.7 s); `tool_med`: +0.0 and +0.1 s.
- **Controls:** Espresso, Fahis and Maestro ran again on the identical profile. Their medians are next to the measured round's (2026-12-04-antennapod): English 2.4, 6.8 and 14.8 s against 2.4, 6.7 and 14.6 s; Arabic 2.1, 6.8 and 14.6 s against 2.1, 6.6 and 14.3 s. All are within the measured round's p95.
- **What this does not show:** one device and one emulator image, a host shared with other work (load1 medians 4.8 to 5.0 in English), black-box tools that need a fixture to set up state, ports written by AI coding agents from the Espresso source (the Appium port on another agent seat than the Fahis and Maestro ports), Appium's server process outside `tool_s`, and the fact that the authors make Fahis.

## Method

**What is the same as the measured round.** The app (AntennaPod 3.13.0-beta1, commit `08d5fba`), its 22 test methods, the fixture model (a fixture in the test APK prepares the state and launches the screen for the black-box tools, so `total_s` is the time of the whole attempt and `tool_s` the wall time of the tool command), the profile (table 1), the load gate, the strings read from the built APK's resources for English and for Arabic, and the parity rules (`exact`, `added`, `blackbox`, `not-portable`, `exact;ours`) are those of the measured round, `2026-12-04-antennapod`. Its report has the full text of each and is not repeated here: [REPORT.md](../2026-12-04-antennapod/REPORT.md). This section says what is new.

**Four tools.**
- Espresso: AntennaPod's own tests, unchanged, run with `adb shell am instrument -w -e class <Class>#<method>` (no Gradle at run time).
- Fahis 0.1.4: the released binary (sha256 in table 1). Test files are ports of the Espresso methods.
- Appium 3.9.1: pytest test files that are ports of the Espresso methods.
- Maestro 2.13.0: flows that are ports of the Espresso methods.

Table 2 counts every Espresso `check(...)` by how each port stands for it, and the appendix lists every Appium row that is not an exact copy. No UI string is hard-coded in a port: strings are read from the built APK's resources for English and for Arabic, so the same suites run in both locales.

**What is new.**
- **Four tools in one rotation.** For each method the four tools run back to back, in a rotated order: iteration i uses rotation i mod 4 of Espresso, Fahis, Appium, Maestro, so host load and device warmth hit all four alike.
- **Appium.** Appium 3.9.1 with the UiAutomator2 driver 8.7.3, Appium-Python-Client 5.3.1 and pytest 8.4.2, in a private install. Appium 4.0 exists since 2026-11-15 and needs a newer driver; this round measures Appium 3. Capabilities (table 1): no app package or activity, because the fixture has launched the screen (as for Fahis and Maestro). Explicit waits of 10 s wherever the other ports wait. Locators: resource id, accessibility id, and `UiSelector().text(...)` for an exact text. Strings come from the same APK string files as the other ports. The port was written by an AI agent from the Espresso source and the Espresso columns of PARITY only, without the Fahis or Maestro ports. `tool_s` for Appium is the pytest command (session start to quit); the server runs for the whole batch, outside the timed command, as in CI, and its RSS and CPU are reported apart.
- **Helper rule.** Fahis 0.1.4 and Appium each install their own build of the UIA2 helper app (`io.appium.uiautomator2.server`; the versions and versionCodes are in table 1). Fahis 0.1.4 cannot replace a newer one, so before every Fahis attempt the harness removes, outside timing, a helper that is not Fahis's. Each of the two tools then installs its own inside its timed command, so in the rotation both pay a helper install on nearly every attempt (first table of the section "Cost of switching helpers"). The measured round had no Appium and so no switches.
- **No-switch set.** Supplementary: 3 iterations x 22 methods in English, Fahis alone, then Appium alone.
- **Interruptions.** Two partial clean runs were stopped by the preflight's power-source check (the host was on battery) and moved aside; they are never counted (the cut table under "Clean runs, English"). The clean sets then ran in full.

**Load gate.** Before each method's four-tool group the harness waits until the host's 1-minute load average is below 18 (the host has 18 cores), polling every 15 s for at most 1200 s (20 min); on timeout the group would run anyway and its rows would be marked `load_gate=timeout`. No row of the clean runs has that mark.

**Counted runs.** `clean-en` and `clean-ar`: 10 iterations x 22 methods x 4 tools each, the Arabic runs with the app's per-app locale set to Arabic and the system locale left at en-US. The runs ended with 0 INFRA attempts (attempts that did not start for harness reasons such as a device lost; they would be re-run as a whole group and counted apart, never as tool failures).

**Parity.** Table 2 counts the rows of `PARITY.tsv`, one row per Espresso check, by status; the status words mean what they mean in the measured round. For Appium there are 28 `exact` rows, 7 `added` and 16 `blackbox`, and no `not-portable` row: the one check that Fahis 0.1.4 could not write (`within toolbar` on the Add podcast screen, F6 in the measured round) is exact in the Appium port. The Appium rows that are not `exact` are listed in the appendix.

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

*Table 1. Benchmark profile (from `data/profile.json`).*

| status | rows | Fahis port rows | Maestro port rows | Appium port rows |
|---|---|---|---|---|
| exact | 20 | 20 | 20 | 20 |
| exact;ours | 7 | 7 | 7 | 7 |
| added | 7 | 7 | 7 | 7 |
| blackbox | 16 | 16 | 16 | 16 |
| not-portable | 1 | 1 | 1 | 1 |
| all | 51 | 51 | 51 | 51 |

| appium_status | rows |
|---|---|
| exact | 28 |
| added | 7 |
| blackbox | 16 |
| all | 51 |

*Table 2. PARITY rows by status prefix (the last three columns count the rows that have a step in that tool's port), and the same rows by Appium status; the Appium rows that are not `exact` are listed in the appendix.*

## Results

### Clean runs, English

Overall per tool: n is the number of attempts (22 methods x 10), seconds are medians over passing attempts, p95 is the nearest-rank 95th percentile over passing attempts (it is dominated by the slowest methods and moves with the set of methods), and the resource columns are medians over passing attempts. `rss_mb_med` and `host_cpu_s_med` are the tool's host process tree (for Espresso only the host `adb` process; its work is on the device, so these two are not comparable with Espresso's; for Appium the pytest client only, the server is in table 3d), `adb_cpu_s_med` is the adb server's CPU delta, `dev_cpu_s_med` the whole device's busy CPU time during the attempt, `artifact_kb_med` the size of the tool's default output for an attempt. `flaky` is a method with both a PASS and a FAIL attempt; `load1_med` is the median 1-minute load average of the host before the attempt; Espresso's `artifact_kb_med` is only the saved `am instrument` text. No tool has a by-design failure in English, so the raw and the subset rows are equal.

| tool | n | pass | fail | infra | flaky | total_med | total_p95 | tool_med | tool_p95 | load1_med | rss_mb_med | host_cpu_s_med | adb_cpu_s_med | dev_cpu_s_med | artifact_kb_med |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| espresso | 220 | 220 | 0 | 0 | 0 (attempt FAILs 0) | 2.4 | 6.6 | 2.3 | 6.5 | 4.8 | 9.9 | 0.00 | 0.00 | 2.55 | 4 |
| fahis | 220 | 220 | 0 | 0 | 0 (attempt FAILs 0) | 6.8 | 26.6 | 5.0 | 24.5 | 5.0 | 28.1 | 0.44 | 0.03 | 6.47 | 12 |
| appium | 220 | 220 | 0 | 0 | 0 (attempt FAILs 0) | 6.1 | 21.9 | 4.0 | 19.6 | 4.8 | 35.9 | 0.15 | 0.05 | 5.18 | 48 |
| maestro | 220 | 220 | 0 | 0 | 0 (attempt FAILs 0) | 14.8 | 48.8 | 12.8 | 46.8 | 5.0 | 396.9 | 7.13 | 0.07 | 8.73 | 96 |

*Table 3a. English, overall per tool (all 22 methods).*

| tool | n | pass | fail | infra | flaky | total_med | total_p95 | tool_med | tool_p95 | load1_med | rss_mb_med | host_cpu_s_med | adb_cpu_s_med | dev_cpu_s_med | artifact_kb_med |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| espresso | 220 | 220 | 0 | 0 | 0 (attempt FAILs 0) | 2.4 | 6.6 | 2.3 | 6.5 | 4.8 | 9.9 | 0.00 | 0.00 | 2.55 | 4 |
| fahis | 220 | 220 | 0 | 0 | 0 (attempt FAILs 0) | 6.8 | 26.6 | 5.0 | 24.5 | 5.0 | 28.1 | 0.44 | 0.03 | 6.47 | 12 |
| appium | 220 | 220 | 0 | 0 | 0 (attempt FAILs 0) | 6.1 | 21.9 | 4.0 | 19.6 | 4.8 | 35.9 | 0.15 | 0.05 | 5.18 | 48 |
| maestro | 220 | 220 | 0 | 0 | 0 (attempt FAILs 0) | 14.8 | 48.8 | 12.8 | 46.8 | 5.0 | 396.9 | 7.13 | 0.07 | 8.73 | 96 |

*Table 3b. English, overall per tool, by-design subset (the methods no tool has in `BY_DESIGN.tsv`).*

| set | Fahis / Espresso | Maestro / Fahis | Appium / Espresso | Appium / Fahis |
|---|---|---|---|---|
| raw | 2.83 | 2.18 | 2.54 | 0.90 |
| by-design subset | 2.83 | 2.18 | 2.54 | 0.90 |

*Table 3c. English, ratios of the overall `total_med` (computed from the rounded values of table 3a).*

| n | server_rss_mb_med | server_rss_mb_max | server_cpu_s_med | client_rss_mb_med | client_plus_server_rss_mb_med |
|---|---|---|---|---|---|
| 220 | 130.0 | 180.0 | 0.10 | 35.9 | 166.1 |

Appium runs as a client (pytest, the rss_mb column above) and a server (node, started once per batch); the server's RSS is read at the end of each attempt and its CPU is the delta over the attempt.

*Table 3d. English, Appium's server process (every Appium row).*

none
Rows with load_gate=timeout: espresso 0, fahis 0, appium 0, maestro 0
INFRA rows (every tool): 0

*Table 3e. English, FAIL attempts (none), rows marked by the load gate, and INFRA rows.*

| tool | measured total_med | measured total_p95 | this round total_med | this round - measured | within the measured total_p95 |
|---|---|---|---|---|---|
| espresso | 2.4 | 6.4 | 2.4 | +0.0 | yes |
| fahis | 6.7 | 26.7 | 6.8 | +0.1 | yes |
| maestro | 14.6 | 49.4 | 14.8 | +0.2 | yes |

*Table 3f. English, the three tools of the measured round against their measured medians.*

| file | rows | first started_at | last started_at | kinds | tools |
|---|---|---|---|---|---|
| clean-cut-1623.runs.tsv | 88 | 2026-12-07T12:58:33Z | 2026-12-07T13:14:33Z | clean-en | appium, espresso, fahis, maestro |
| clean-cut-1736.runs.tsv | 264 | 2026-12-07T13:25:33Z | 2026-12-07T14:13:51Z | clean-en | appium, espresso, fahis, maestro |

*Table 3g. English, partial clean runs that were cut and are never counted.*

All four tools passed 220 of 220 attempts in English. Espresso is the fastest in this measurement. Appium's median total time (6.1 s) is 0.90 times Fahis's (6.8 s) and 2.54 times Espresso's (2.4 s); its `tool_med` (4.0 s) is 1.0 s below Fahis's (5.0 s). Appium's `rss_mb_med` (35.9 MB) is its pytest client; the node server, which runs outside the timed command, had a median RSS of 130.0 MB (180.0 MB at the most) and a median CPU time of 0.10 s per attempt; client plus server: 166.1 MB. Both Fahis and Appium paid a helper install on nearly every attempt (see the supplementary section). The three tools of the measured round are within 0.2 s of their measured medians, all inside the measured p95.

### Clean runs, Arabic

Two cases in the Arabic runs are failures by design of the tests, not tool failures (listed in `BY_DESIGN.tsv`):
- **F5.** The helper `EspressoTestUtils.actionBarOverflow()` of AntennaPod's tests hard-codes the English description `"More options"`. In the Arabic app locale Espresso's `QueueFragmentTest` (3 methods) and `ShareDialogTest` cannot pass by the test's own design. The ports use the localized value instead, so Fahis, Appium and Maestro pass these four methods.
- **F9.** The auto-delete dialog of `FeedSettingsTest` shows Cancel as `إلغاء` (with a hamza), while the app's `cancel_label` string is `الغاء`. Espresso (`withText(R.string.cancel_label)`), Maestro (plain text) and Appium (exact text) compare the text as written and cannot match it. Fahis's default `ar` profile normalizes alef forms and therefore passes; that pass comes from Fahis's normalization, not from a better wait or locator.

So Espresso's 50 failures are 5 methods x 10 attempts, and Appium's 10 and Maestro's 10 are `FeedSettingsTest` x 10. The "by-design subset" below keeps the 17 methods that no tool has in `BY_DESIGN.tsv`; the "raw" rows keep all 22.

| tool | n | pass | fail | infra | flaky | total_med | total_p95 | tool_med | tool_p95 | load1_med | rss_mb_med | host_cpu_s_med | adb_cpu_s_med | dev_cpu_s_med | artifact_kb_med |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| espresso | 220 | 170 | 50 | 0 | 0 (attempt FAILs 50) | 2.1 | 16.6 | 2.1 | 16.6 | 3.8 | 9.9 | 0.00 | 0.00 | 2.49 | 4 |
| fahis | 220 | 220 | 0 | 0 | 0 (attempt FAILs 0) | 6.8 | 24.6 | 5.0 | 22.5 | 3.8 | 28.2 | 0.43 | 0.03 | 6.54 | 12 |
| appium | 220 | 210 | 10 | 0 | 0 (attempt FAILs 10) | 5.9 | 14.4 | 3.9 | 12.1 | 3.9 | 36.0 | 0.15 | 0.05 | 5.10 | 48 |
| maestro | 220 | 210 | 10 | 0 | 0 (attempt FAILs 10) | 14.6 | 43.7 | 12.6 | 41.8 | 4.0 | 383.1 | 7.06 | 0.07 | 8.76 | 92 |

*Table 3h. Arabic, overall per tool, raw (all 22 methods).*

| tool | n | pass | fail | infra | flaky | total_med | total_p95 | tool_med | tool_p95 | load1_med | rss_mb_med | host_cpu_s_med | adb_cpu_s_med | dev_cpu_s_med | artifact_kb_med |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| espresso | 170 | 170 | 0 | 0 | 0 (attempt FAILs 0) | 2.1 | 16.6 | 2.1 | 16.6 | 3.8 | 9.9 | 0.00 | 0.00 | 2.49 | 4 |
| fahis | 170 | 170 | 0 | 0 | 0 (attempt FAILs 0) | 6.5 | 45.5 | 4.7 | 43.4 | 3.9 | 28.2 | 0.43 | 0.03 | 6.51 | 12 |
| appium | 170 | 170 | 0 | 0 | 0 (attempt FAILs 0) | 5.5 | 30.6 | 3.6 | 28.5 | 3.9 | 36.0 | 0.15 | 0.04 | 5.10 | 44 |
| maestro | 170 | 170 | 0 | 0 | 0 (attempt FAILs 0) | 14.3 | 90.0 | 12.4 | 87.9 | 4.0 | 386.1 | 7.16 | 0.07 | 8.68 | 92 |

*Table 3i. Arabic, overall per tool, by-design subset (17 methods).*

| set | Fahis / Espresso | Maestro / Fahis | Appium / Espresso | Appium / Fahis |
|---|---|---|---|---|
| raw | 3.24 | 2.15 | 2.81 | 0.87 |
| by-design subset | 3.10 | 2.20 | 2.62 | 0.85 |

*Table 3j. Arabic, ratios of the overall `total_med` (computed from the rounded values of tables 3h and 3i).*

| n | server_rss_mb_med | server_rss_mb_max | server_cpu_s_med | client_rss_mb_med | client_plus_server_rss_mb_med |
|---|---|---|---|---|---|
| 220 | 146.8 | 164.4 | 0.10 | 36.0 | 183.0 |

Appium runs as a client (pytest, the rss_mb column above) and a server (node, started once per batch); the server's RSS is read at the end of each attempt and its CPU is the delta over the attempt.

*Table 3k. Arabic, Appium's server process (every Appium row).*

| tool | fail_step | fail_msg (first 100 chars) | attempts |
|---|---|---|---|
| appium | test_FeedSettingsTest.py:31 | selenium.common.exceptions.TimeoutException: Message:  | 10 |
| espresso | testClickFeedSettings | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of | 10 |
| espresso | testKeepEmptyQueueSorted | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: Item #1 ((view | 10 |
| espresso | testLockEmptyQueue | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: Item #1 ((view | 10 |
| espresso | testShareDialogDisplayed | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: Item #1 ((view | 10 |
| espresso | testSortEmptyQueue | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: Item #1 ((view | 10 |
| maestro | Tap on "${S_cancel_label}" | Tap on "${S_cancel_label}"... FAILED | 10 |

Rows with load_gate=timeout: espresso 0, fahis 0, appium 0, maestro 0
INFRA rows (every tool): 0

*Table 3l. Arabic, FAIL attempts, rows marked by the load gate, and INFRA rows.*

| tool | measured total_med | measured total_p95 | this round total_med | this round - measured | within the measured total_p95 |
|---|---|---|---|---|---|
| espresso | 2.1 | 16.6 | 2.1 | +0.0 | yes |
| fahis | 6.6 | 24.3 | 6.8 | +0.2 | yes |
| maestro | 14.3 | 44.3 | 14.6 | +0.3 | yes |

*Table 3m. Arabic, the three tools of the measured round against their measured medians.*

Fahis passes 220 of 220, as in English. Espresso, Appium and Maestro fail only the by-design methods. In the raw rows Appium's median total time (5.9 s) is 0.87 times Fahis's (6.8 s) and 2.81 times Espresso's (2.1 s); in the by-design subset the ratios are 0.85 and 2.62. Appium's server had a median RSS of 146.8 MB (164.4 MB at the most) and a median CPU time of 0.10 s per attempt; client plus server: 183.0 MB. The three control tools are within 0.3 s of their measured medians, all inside the measured p95.

### Seeded breaks

Eight patched builds of the same commit, each installed only for its break run, each tool running each targeted method 3 times: B1 the tags bar removed, B2 a view id renamed, B3 an English string changed by one letter, B4 an Arabic string changed by one letter, B5 an Arabic string changed only by a diacritic (a variant: a tool with Arabic normalization should pass, and the right verdict is PASS), B6 a view covered by another view, B7 the list delayed from 3 s to 15 s (past every declared wait), B8 a crash on tapping a tag chip. Verdict words are the ones written by the break harness:
- `caught`: the run failed on a break that should fail it.
- `false-pass`: the run passed on a break that should fail it.
- `false-alarm`: the run failed on B5, where PASS is right.
- `ok-pass`: the run passed on B5, which is correct.
- `n/a-resource-bound`: the Espresso test reads the expected text from the app's own resources, so a changed string changes the expectation too; the run passes and no verdict about the break is possible.

Message clarity is scored per failure report on four points (names the step, the expected value, the actual value, and attaches a screenshot). Clarity is scored by fixed text patterns on each tool's console output; Espresso's screenshot point is 0 because the harness saves its text output only. Time to report is the wall time of the tool command (`ttr_tool_s`): without the fixture for Fahis, Appium and Maestro, with its own setup for Espresso. Over the same runs `ttr_total_s` (the whole attempt) has the medians 1.6, 13.7, 14.3 and 18.4 s. Recovery time counts from the start of installing the unbroken APK.

| break | method | Espresso | Fahis | Appium | Maestro |
|---|---|---|---|---|---|
| B1 | SubscriptionFragmentTagsTest#testTagsShown | caught, caught, caught | caught, caught, caught | caught, caught, caught | caught, caught, caught |
| B2 | SubscriptionFragmentTagsTest#testTagDef | caught, caught, caught | caught, caught, caught | caught, caught, caught | caught, caught, caught |
| B3 | SubscriptionFragmentTagsTest#testTagAll | n/a-resource-bound, n/a-resource-bound, n/a-resource-bound | caught, caught, caught | caught, caught, caught | caught, caught, caught |
| B4 | SubscriptionFragmentTagsTest#testTagAll | n/a-resource-bound, n/a-resource-bound, n/a-resource-bound | caught, caught, caught | caught, caught, caught | caught, caught, caught |
| B5 | BottomNavigationTest#testClickBottomNavigation | n/a-resource-bound, n/a-resource-bound, n/a-resource-bound | ok-pass, ok-pass, ok-pass | false-alarm, false-alarm, false-alarm | false-alarm, false-alarm, false-alarm |
| B6 | SubscriptionFragmentTagsTest#testTagAbc | caught, caught, caught | caught, caught, caught | caught, caught, caught | caught, caught, caught |
| B7 | SubscriptionFragmentTagsTest#testTagsShown | caught, caught, caught | caught, caught, caught | caught, caught, caught | caught, caught, caught |
| B8 | SubscriptionFragmentTagsTest#testTagAbc | caught, caught, caught | caught, caught, caught | caught, caught, caught | caught, caught, caught |

#### Per tool (24 runs each: 8 breaks x 3 repetitions)

| tool | runs | caught | false-pass | false-alarm | ok-pass | n/a-resource-bound | ttr_tool_s_med | ttr_total_s_med | clarity step/expected/actual/screenshot over reported failures | clarity over caught only | crashed_or_hung | recovery passes | median recovery time_to_report_s |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| Espresso | 24 | 15 | 0 | 0 | 0 | 9 | 1.5 | 1.6 | 15/12/15/0 | 15/12/15/0 | 0 | 8/8 | 6.6 |
| Fahis | 24 | 21 | 0 | 0 | 3 | 0 | 11.9 | 13.7 | 21/21/21/21 | 21/21/21/21 | 0 | 8/8 | 8.9 |
| Appium | 24 | 21 | 0 | 3 | 0 | 0 | 12.3 | 14.3 | 24/0/0/0 | 21/0/0/0 | 0 | 8/8 | 9.1 |
| Maestro | 24 | 21 | 0 | 3 | 0 | 0 | 16.6 | 18.4 | 24/24/0/24 | 21/21/0/21 | 0 | 8/8 | 12.8 |

ttr_tool_s: tool command only (Fahis/Appium/Maestro without the fixture, Espresso with its own setup); ttr_total_s: whole attempt, the scope of the summaries; recovery: from the start of installing the unbroken APK.
Reported failures = runs whose result is FAIL (caught plus false alarms); Appium's and Maestro's 3 B5 false alarms carry a message too, so their clarity sums are over 24 runs, not 21.

*Table 4. Seeded breaks: verdicts per break and tool, then per-tool totals.*

**B5, a change by diacritics only.** The right verdict on B5 is PASS. Fahis passed 3 times, the correct verdict: its default `ar` profile folds diacritics. Appium and Maestro gave 3 false alarms each: both match the text as written by default, as their 0/6 on the `diacritics` form in the Arabic matching matrix also shows. Espresso's 9 runs on B3, B4 and B5 cannot be judged, because its expected texts come from the app's own resources. On B7 all four tools caught the break 3 times (in the measured round Maestro's flow passed 2 of 3 runs on B7; F13 in its report).

**Appium's failure messages.** All 24 of Appium's reported failures (the 21 caught runs and the 3 false alarms) name the failing step and nothing else: no expected value, no actual value, no screenshot. Each is a wait timeout whose message is `selenium.common.exceptions.TimeoutException: Message:` with no text, and the step is the failing line of the test (`test_<Class>.py:<line>`). This follows from the port's plain `WebDriverWait(...).until(...)` without a custom message, which is how the port was written. Appium users can add a message or a screenshot hook themselves; the other ports also use their tools' defaults.

### Error paths

Four tests of the app's own error messages, in English and in Arabic: N1 add a feed with an invalid URL, N2 add a feed whose URL answers 404, N3 a failed download shown in the download log with its reason, N4 a search with no results. The Espresso versions are new test methods written for this benchmark (marked `exact;ours` in the parity table), unlike the 22 original tests. Over both locales: Espresso 78/80, Fahis 80/80, Appium 80/80, Maestro 80/80. Espresso's two failures are `RootViewWithoutFocusException` on N2, one per locale. The Espresso methods of N1–N4 are in a second build of the test APK and those of the Arabic matrix in a third (table 1); the app APK is unchanged.

| tool | n | pass | fail | infra | total_med |
|---|---|---|---|---|---|
| espresso | 40 | 39 | 1 | 0 | 2.1 |
| fahis | 40 | 40 | 0 | 0 | 6.8 |
| appium | 40 | 40 | 0 | 0 | 5.2 |
| maestro | 40 | 40 | 0 | 0 | 13.8 |

*Table 5a. English, error paths per tool.*

| tool | n | pass | fail | infra | total_med |
|---|---|---|---|---|---|
| espresso | 40 | 39 | 1 | 0 | 2.1 |
| fahis | 40 | 40 | 0 | 0 | 7.0 |
| appium | 40 | 40 | 0 | 0 | 5.2 |
| maestro | 40 | 40 | 0 | 0 | 14.0 |

*Table 5b. Arabic, error paths per tool.*

| tool | pass | n |
|---|---|---|
| Espresso | 78 | 80 |
| Fahis | 80 | 80 |
| Appium | 80 | 80 |
| Maestro | 80 | 80 |

*Table 5ab. Both locales, error paths per tool (the sum of tables 5a and 5b).*

| method | tool | n | pass | fail | total_med |
|---|---|---|---|---|---|
| BenchErrorPathsTest#testN1InvalidUrl | espresso | 10 | 10 | 0 | 2.3 |
| BenchErrorPathsTest#testN1InvalidUrl | fahis | 10 | 10 | 0 | 6.7 |
| BenchErrorPathsTest#testN1InvalidUrl | appium | 10 | 10 | 0 | 6.3 |
| BenchErrorPathsTest#testN1InvalidUrl | maestro | 10 | 10 | 0 | 19.1 |
| BenchErrorPathsTest#testN2Feed404 | espresso | 10 | 9 | 1 | 1.3 |
| BenchErrorPathsTest#testN2Feed404 | fahis | 10 | 10 | 0 | 7.4 |
| BenchErrorPathsTest#testN2Feed404 | appium | 10 | 10 | 0 | 3.5 |
| BenchErrorPathsTest#testN2Feed404 | maestro | 10 | 10 | 0 | 7.5 |
| BenchErrorPathsTest#testN3FailedDownloadReason | espresso | 10 | 10 | 0 | 1.9 |
| BenchErrorPathsTest#testN3FailedDownloadReason | fahis | 10 | 10 | 0 | 4.8 |
| BenchErrorPathsTest#testN3FailedDownloadReason | appium | 10 | 10 | 0 | 4.8 |
| BenchErrorPathsTest#testN3FailedDownloadReason | maestro | 10 | 10 | 0 | 10.9 |
| BenchErrorPathsTest#testN4SearchNoResults | espresso | 10 | 10 | 0 | 2.2 |
| BenchErrorPathsTest#testN4SearchNoResults | fahis | 10 | 10 | 0 | 7.0 |
| BenchErrorPathsTest#testN4SearchNoResults | appium | 10 | 10 | 0 | 5.7 |
| BenchErrorPathsTest#testN4SearchNoResults | maestro | 10 | 10 | 0 | 16.4 |

*Table 5c. English, error paths per method.*

| method | tool | n | pass | fail | total_med |
|---|---|---|---|---|---|
| BenchErrorPathsTest#testN1InvalidUrl | espresso | 10 | 10 | 0 | 2.3 |
| BenchErrorPathsTest#testN1InvalidUrl | fahis | 10 | 10 | 0 | 6.9 |
| BenchErrorPathsTest#testN1InvalidUrl | appium | 10 | 10 | 0 | 6.5 |
| BenchErrorPathsTest#testN1InvalidUrl | maestro | 10 | 10 | 0 | 19.0 |
| BenchErrorPathsTest#testN2Feed404 | espresso | 10 | 9 | 1 | 1.3 |
| BenchErrorPathsTest#testN2Feed404 | fahis | 10 | 10 | 0 | 7.4 |
| BenchErrorPathsTest#testN2Feed404 | appium | 10 | 10 | 0 | 3.5 |
| BenchErrorPathsTest#testN2Feed404 | maestro | 10 | 10 | 0 | 7.5 |
| BenchErrorPathsTest#testN3FailedDownloadReason | espresso | 10 | 10 | 0 | 1.9 |
| BenchErrorPathsTest#testN3FailedDownloadReason | fahis | 10 | 10 | 0 | 4.8 |
| BenchErrorPathsTest#testN3FailedDownloadReason | appium | 10 | 10 | 0 | 4.8 |
| BenchErrorPathsTest#testN3FailedDownloadReason | maestro | 10 | 10 | 0 | 11.1 |
| BenchErrorPathsTest#testN4SearchNoResults | espresso | 10 | 10 | 0 | 2.2 |
| BenchErrorPathsTest#testN4SearchNoResults | fahis | 10 | 10 | 0 | 7.1 |
| BenchErrorPathsTest#testN4SearchNoResults | appium | 10 | 10 | 0 | 5.8 |
| BenchErrorPathsTest#testN4SearchNoResults | maestro | 10 | 10 | 0 | 16.2 |

*Table 5d. Arabic, error paths per method.*

| tool | method | iter | fail_step | fail_msg |
|---|---|---|---|---|
| espresso | BenchErrorPathsTest#testN2Feed404 | 8 | testN2Feed404 | androidx.test.espresso.base.RootViewPicker$RootViewWithoutFocusException: Waited for the root of the view hierarchy to have window focus and not request layout for 10 seconds. If you specified a non default root matcher, it may be picking a root that never takes focus. Root: |

*Table 5e. English, FAIL rows.*

| tool | method | iter | fail_step | fail_msg |
|---|---|---|---|---|
| espresso | BenchErrorPathsTest#testN2Feed404 | 3 | testN2Feed404 | androidx.test.espresso.base.RootViewPicker$RootViewWithoutFocusException: Waited for the root of the view hierarchy to have window focus and not request layout for 10 seconds. If you specified a non default root matcher, it may be picking a root that never takes focus. Root: |

*Table 5f. Arabic, FAIL rows.*

### Arabic text matching

On the Arabic UI, 6 strings the app really shows plus the version line of the About screen (the digits case) are each checked against the expected text in several forms: exact, with diacritics, an alef variant, teh marbuta against heh, tatweel, Arabic-Indic against Latin digits, and the cases that must be rejected (one letter different, another word, another number). 39 cases per mode: 26 must match and 13 must be rejected. Modes: Espresso `withText`, Fahis's default `ar` profile, Maestro with plain text (which Maestro reads as a regular expression), Maestro with a hand-written tolerant regular expression, Appium with plain text (`UiSelector().text(...)`), and Appium with the same hand-written regular expressions (`UiSelector().textMatches(...)`). `appium-regex` reuses the expressions of the measured round; no new authoring was counted for it. Scores are correct accepts + correct rejects. These Espresso methods are in the third build of the test APK (table 1); the app APK is unchanged.

How each tool matches: Espresso compares by equality; Fahis folds diacritics, alef forms, teh marbuta, digits and whitespace before comparing; Maestro's `text` is a regular expression over the text or content description, and the ports escape inserted values; Appium's `text(...)` selector compares the exact text and `textMatches(...)` takes a Java regular expression. This is a difference in what each tool does by default, so a tool that scores lower here is not wrong in all uses: an author may want an exact match, and Maestro and Appium with a tolerant regex both reach 39/39.

Every false verdict in this round is a text-matching result: no mode has an infra row (the `infra` column).

| mode | correct accepts | correct rejects | total | infra |
|---|---|---|---|---|
| espresso | 7/26 | 13/13 | 20/39 | 0 |
| fahis | 26/26 | 13/13 | 39/39 | 0 |
| maestro | 7/26 | 13/13 | 20/39 | 0 |
| maestro-regex | 26/26 | 13/13 | 39/39 | 0 |
| appium | 7/26 | 13/13 | 20/39 | 0 |
| appium-regex | 26/26 | 13/13 | 39/39 | 0 |

| form | espresso | fahis | maestro | maestro-regex | appium | appium-regex |
|---|---|---|---|---|---|---|
| exact | 7/7 | 7/7 | 7/7 | 7/7 | 7/7 | 7/7 |
| diacritics | 0/6 | 6/6 | 0/6 | 6/6 | 0/6 | 6/6 |
| alef | 0/4 | 4/4 | 0/4 | 4/4 | 0/4 | 4/4 |
| teh-heh | 0/2 | 2/2 | 0/2 | 2/2 | 0/2 | 2/2 |
| tatweel | 0/6 | 6/6 | 0/6 | 6/6 | 0/6 | 6/6 |
| digits | 0/1 | 1/1 | 0/1 | 1/1 | 0/1 | 1/1 |
| reject-letter | 6/6 | 6/6 | 6/6 | 6/6 | 6/6 | 6/6 |
| reject-word | 6/6 | 6/6 | 6/6 | 6/6 | 6/6 | 6/6 |
| reject-number | 1/1 | 1/1 | 1/1 | 1/1 | 1/1 | 1/1 |

*Table 6a. Arabic matching: score per mode, and correct cases per form and mode.*

| mode | case_id | verdict | fail_msg |
|---|---|---|---|
| espresso | N-digits | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of android.widget.Text |
| espresso | W1-diacritics | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of android.widget.Text |
| espresso | W1-tatweel | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of android.widget.Text |
| espresso | W1-teh-heh | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of android.widget.Text |
| espresso | W2-alef | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: (an instance of android.widget.Tex |
| espresso | W2-diacritics | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: (an instance of android.widget.Tex |
| espresso | W2-tatweel | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: (an instance of android.widget.Tex |
| espresso | W2-teh-heh | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: (an instance of android.widget.Tex |
| espresso | W3-alef | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of android.widget.Text |
| espresso | W3-diacritics | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of android.widget.Text |
| espresso | W3-tatweel | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of android.widget.Text |
| espresso | W4-alef | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of android.widget.Text |
| espresso | W4-diacritics | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of android.widget.Text |
| espresso | W4-tatweel | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of android.widget.Text |
| espresso | W5-diacritics | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: (an instance of android.widget.Tex |
| espresso | W5-tatweel | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: (an instance of android.widget.Tex |
| espresso | W6-alef | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of android.widget.Text |
| espresso | W6-diacritics | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of android.widget.Text |
| espresso | W6-tatweel | false-reject | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of android.widget.Text |
| maestro | N-digits | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W1-diacritics | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W1-tatweel | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W1-teh-heh | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W2-alef | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W2-diacritics | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W2-tatweel | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W2-teh-heh | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W3-alef | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W3-diacritics | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W3-tatweel | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W4-alef | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W4-diacritics | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W4-tatweel | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W5-diacritics | false-reject | Assert that "${S_bench_expected}", Child of: id: toolbar is visible... FAILED |
| maestro | W5-tatweel | false-reject | Assert that "${S_bench_expected}", Child of: id: toolbar is visible... FAILED |
| maestro | W6-alef | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W6-diacritics | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| maestro | W6-tatweel | false-reject | Assert that "${S_bench_expected}" is visible... FAILED |
| appium | N-digits | false-reject | AssertionError: no element matching '٣.١٣.٠-beta١ (٠٨d٥fba٢٩)' |
| appium | W1-diacritics | false-reject | AssertionError: no element matching 'سِيَاسَةُ الخُصُوصِيَّةِ' |
| appium | W1-tatweel | false-reject | AssertionError: no element matching 'سيـاسة الخصـوصية' |
| appium | W1-teh-heh | false-reject | AssertionError: no element matching 'سياسه الخصوصيه' |
| appium | W2-alef | false-reject | AssertionError: no element matching 'اضافة مسموعية' |
| appium | W2-diacritics | false-reject | AssertionError: no element matching 'إِضَافَةُ مَسْمُوعِيَّةٍ' |
| appium | W2-tatweel | false-reject | AssertionError: no element matching 'إضـافة مسمـوعية' |
| appium | W2-teh-heh | false-reject | AssertionError: no element matching 'إضافه مسموعيه' |
| appium | W3-alef | false-reject | AssertionError: no element matching 'اَقفِل الطابور' |
| appium | W3-diacritics | false-reject | AssertionError: no element matching 'أقفل الطابور' |
| appium | W3-tatweel | false-reject | AssertionError: no element matching 'أَقفِل الطـابور' |
| appium | W4-alef | false-reject | AssertionError: no element matching 'احذف بعد انتهاء التشغيل' |
| appium | W4-diacritics | false-reject | AssertionError: no element matching 'اِحْذِفْ بَعْدَ إِنْتِهَاءِ التَّشْغِيلِ' |
| appium | W4-tatweel | false-reject | AssertionError: no element matching 'احذف بعد إنتهـاء التشغيـل' |
| appium | W5-diacritics | false-reject | AssertionError: no element matching 'الطَّابُورُ' |
| appium | W5-tatweel | false-reject | AssertionError: no element matching 'الطـابور' |
| appium | W6-alef | false-reject | AssertionError: no element matching 'الغاء' |
| appium | W6-diacritics | false-reject | AssertionError: no element matching 'إِلْغَاء' |
| appium | W6-tatweel | false-reject | AssertionError: no element matching 'إلغـاء' |

*Table 6b. Arabic matching: false verdicts by case, with the failure message (first 120 characters).*

### Authoring cost

The wall minutes and tokens of the AI coding agent's runs, and the English attempts counted from the agent's own attempt list. `data/report/authoring.tsv` holds the same numbers. Only the Appium port is listed: the Fahis and Maestro ports were authored in round 2026-12-04-antennapod on another agent seat (claude-sonnet-5-5), and Espresso's tests are the app's own, so authoring is not compared across tools in this round. The first run of the port (glm-5.4) stopped on its usage limit; its edits were kept and the port finished on gemini-4-hydrogen. Attempts are counted up to the first three consecutive PASS.

| work | tool | runs | wall minutes (sum) | tokens (input + output) | cache tokens (read + write) | methods counted | English attempts to the first 3 PASS in a row (sum) | English attempts in the agent's per-method attempt lists (sum) | models |
|---|---|---|---|---|---|---|---|---|---|
| Appium port of the 22 methods | Appium | 2 | 7.4 | 275269 | 2420818 | - | - | - | gemini-4-hydrogen, glm-5.4 |
| Appium port check: 3 PASS in a row per method, en and ar, with its fixes | Appium | 1 | 26.9 | 300870 | 2476287 | 22 | 75 | 87 | gemini-4-hydrogen |
| total | Appium | 3 | 34.3 | 576139 | 4897105 | - | - | - | gemini-4-hydrogen, glm-5.4 |

In all, the Appium port took 34.3 min in 3 runs (the `total` row).

*Table 7. Authoring cost of the Appium port.*

## Cost of switching helpers (supplementary)

This section is supplementary and is not part of the counted comparison.

| tool | 278 | 285 | none | n |
|---|---|---|---|---|
| espresso | 4 | 436 | 0 | 440 |
| fahis | 5 | 0 | 435 | 440 |
| appium | 434 | 6 | 0 | 440 |
| maestro | 4 | 436 | 0 | 440 |

*Table 8a. The UIA2 helper found on the device at the start of each clean attempt, both locales (278: Fahis 0.1.4's helper, 285: Appium's).*

| tool | clean-en n | clean-en total_med | clean-en tool_med | no-switch n | no-switch total_med | no-switch tool_med | left out | cost of switching helpers, total_med | cost of switching helpers, tool_med |
|---|---|---|---|---|---|---|---|---|---|
| fahis | 220 | 6.8 | 5.0 | 65 | 6.6 | 5.0 | 1 | +0.2 | +0.0 |
| appium | 220 | 6.1 | 4.0 | 65 | 5.7 | 3.9 | 1 | +0.4 | +0.1 |

*Table 8b. English, the clean medians next to the no-switch set, and the difference.*

The first table shows which helper each tool found on the device at the start of its clean attempts, both locales together. Appium found its own helper (versionCode 285) at the start of 6 of its 440 attempts and Fahis's (278) at 434; Fahis found no helper at 435, because the harness had removed Appium's before the attempt, and its own at 5. So in the rotation both tools install their helper inside their timed command on nearly every attempt. The second table sets the clean English medians next to the no-switch set, in which every attempt after the first of each block finds the tool's own helper (the first attempt of each block is left out, so 65 attempts per tool). Without switches Fahis's median total time is 6.6 s against 6.8 s, and Appium's 5.7 s against 6.1 s: the cost of switching helpers is +0.2 s and +0.4 s of `total_med`, and +0.0 s and +0.1 s of `tool_med`. The no-switch set is small and ran right after the clean sets; read these as the order of the cost, not as a precise value.

## What this does not show

- **One emulator image.** Android 14 (API 34), arm64, `google_apis_playstore`, 4 cores, 4 GB, `swiftshader_indirect` graphics, no window. Other devices, APIs and real hardware can change all four tools' timing and stability.
- **One shared host.** The Mac that ran the benchmark also ran other work. In the clean runs the load gate (below 18) never timed out, and the median 1-minute load average over the attempts was 4.8 to 5.0 in the English runs and 3.8 to 4.0 in the Arabic runs. The tools were run back to back and in rotation to spread this, but it is a shared machine, not a quiet one.
- **Resource columns are not like for like.** Espresso runs inside the device, so its host RSS and host CPU (the host `adb` process only) are not comparable with Fahis's process, Appium's client or Maestro's JVM. The columns that cover all four tools are the device's CPU time and the adb server's CPU time.
- **Appium's server process is outside `tool_s`.** The server is started once per batch and runs outside the timed command, as in CI; its start-up time is not measured per attempt, and its RSS and CPU time are outside `tool_s` and `total_s` (reported in tables 3d and 3k). A user who starts the server for each run pays its start-up time.
- **Setup is not measured the same way.** Fahis, Appium and Maestro need the fixture (the app's own test code) to prepare state and launch, because they are black-box tools; the fixture's time is in `total_s` but not in `tool_s`. A project that cannot add such a fixture would have to prepare state differently.
- **Helper switches.** In the rotation Fahis and Appium replace each other's UIA2 helper inside their timed commands on nearly every attempt, which a user of one tool alone does not pay; the size is in the supplementary section.
- **Ports by AI coding agents.** The Appium, Fahis and Maestro ports were written from the Espresso source by AI coding agents, the Appium port on another agent seat (glm-5.4 and gemini-4-hydrogen) than the Fahis and Maestro ports (claude-sonnet-5-5, in the measured round). Their quality and idioms reflect those agents and these instructions, not what an experienced engineer in either tool would write, and no human tuned any port for speed.
- **Authoring is not compared across tools.** This round records the authoring of the Appium port only (table 7), for the reason above.
- **Black-box limits.** Where an Espresso check needs the view tree or intents, the ports use the closest same check (16 `blackbox` rows) and 7 rows were added to each port that Espresso does not make; Fahis 0.1.4 performs one wait without the toolbar scope in `BottomNavigationTest` (F6 in the measured round), the Appium port does not.
- **Appium is one client and one driver version.** Appium 3.9.1 through the UiAutomator2 driver 8.7.3, from Python (Appium-Python-Client 5.3.1, pytest 8.4.2). Other clients, other drivers and Appium 4 can differ in speed, waits and messages.
- **Small n.** 10 runs per method and tool; the break runs have 3 repetitions per cell; one pass of the Arabic matrix; 65 no-switch attempts per tool. Percentiles and "flaky" counts are noisy at this size.
- **The authors make Fahis.** The people who built this benchmark also make Fahis. The data behind every table is in `data/` next to this report (Reproduce, below); the numbers that favour Fahis carry the same caveats as the ones that do not.

## Findings of this round

- **A-F1.** On a freshly booted emulator image of this profile, Google Play services (`com.google.android.gms`) do not come up for about 70 s, and the system kills every process that touches them in that time, the app included (it reports "Process crashed."). The harness waits after each boot, before the first attempt.
- **A-F2.** An Appium session brings `io.appium.settings` to the front of the screen for about 130 ms at session start. The app pauses and resumes, is not restarted, and the fixture holds; the `io.appium.settings` process stays running after the session quits. No counted attempt was disturbed: Appium's only failures in the clean runs are the by-design ones.
- **A-F3.** In the UiAutomator2 driver 8.7.3, `UiSelector`'s `textMatches` takes its string as written: a backslash is not an escape character in it. The first check of the Arabic matrix, written with doubled backslashes, is therefore not counted; the counted matrix uses the selector as written.

No new Fahis issue was found in this round. Fahis 0.1.4 passed 220 of 220 clean attempts in each locale, 80 of 80 on the error paths and 39 of 39 on the Arabic matching; in the seeded breaks it has no false verdict (21 caught, 3 correct passes on B5). The Fahis issues of the measured round (F6, F7) are unchanged and are described in its report.

## Reproduce

The harness is on a private branch of a clone of AntennaPod at `08d5fba` (GPL; not published), under `bench/`. The raw data of every counted run are in `data/` next to this report; every table of this report except table 7 is produced from them by the report script; tables 3f and 3m also read the clean-run tables of round 2026-12-04-antennapod for the control comparison.

- `bench/counted.sh <out>`: all counted sets and the supplementary no-switch set.
- `python3 bench/report4.py <data> <out>`: all tables of this report into `<out>` (files `01-profile.md` to `08-noswitch.md`, and `authoring.tsv`, the numbers of table 7). It exits 1 when an input file is missing or one of its checks fails.

## Appendix

### Per-method medians of `total_s` (seconds, passing attempts; `-` = no passing attempt)

| method | Espresso | Fahis | Appium | Maestro | by-design |
|---|---|---|---|---|---|
| AboutFragmentTest#testAboutNavigation | 1.5 | 7.1 | 6.5 | 12.9 | - |
| AboutFragmentTest#testContributors | 2.5 | 9.2 | 7.8 | 15.5 | - |
| AboutFragmentTest#testLicenses | 2.5 | 8.5 | 7.3 | 15.3 | - |
| AboutFragmentTest#testPrivacyPolicy | 1.6 | 7.2 | 6.6 | 12.6 | - |
| BottomNavigationTest#testClickBottomNavigation | 5.8 | 20.0 | 13.8 | 43.1 | - |
| DownloadLogTest#testExistingMedia | 2.5 | 7.0 | 6.2 | 16.1 | - |
| DownloadLogTest#testExistingSubscribedFeed | 2.5 | 7.0 | 6.2 | 16.1 | - |
| DownloadLogTest#testNonExistingFeed | 2.2 | 5.8 | 5.5 | 14.1 | - |
| DownloadLogTest#testNonExistingMedia | 2.2 | 5.8 | 5.4 | 14.3 | - |
| FeedSettingsTest#testClickFeedSettings | 6.2 | 26.2 | 21.6 | 48.0 | - |
| NavigationDrawerTest#testClickNavDrawer | 16.6 | 45.8 | 30.6 | 90.2 | - |
| NavigationDrawerTest#testGoToPreferences | 2.2 | 6.0 | 5.5 | 13.7 | - |
| QueueFragmentTest#testKeepEmptyQueueSorted | 2.4 | 5.7 | 5.4 | 13.2 | - |
| QueueFragmentTest#testLockEmptyQueue | 3.1 | 8.6 | 7.2 | 20.1 | - |
| QueueFragmentTest#testSortEmptyQueue | 2.4 | 6.7 | 6.0 | 15.6 | - |
| ShareDialogTest#testShareDialogDisplayed | 2.9 | 8.2 | 6.5 | 17.2 | - |
| SubscriptionFragmentTagsTest#testTagAbc | 2.0 | 5.2 | 4.8 | 13.4 | - |
| SubscriptionFragmentTagsTest#testTagAll | 1.9 | 5.5 | 4.9 | 11.9 | - |
| SubscriptionFragmentTagsTest#testTagDef | 2.0 | 5.5 | 4.8 | 14.2 | - |
| SubscriptionFragmentTagsTest#testTagUntagged | 1.9 | 5.5 | 4.9 | 12.4 | - |
| SubscriptionFragmentTagsTest#testTagsShown | 1.4 | 3.5 | 4.0 | 7.8 | - |
| TextOnlyFeedsTest#testMarkAsPlayedList | 2.7 | 6.5 | 5.4 | 14.8 | - |

*Table A1. English, per method.*

| method | Espresso | Fahis | Appium | Maestro | by-design |
|---|---|---|---|---|---|
| AboutFragmentTest#testAboutNavigation | 1.6 | 7.1 | 6.8 | 12.9 | - |
| AboutFragmentTest#testContributors | 2.5 | 9.1 | 7.7 | 16.1 | - |
| AboutFragmentTest#testLicenses | 2.5 | 8.6 | 7.3 | 15.4 | - |
| AboutFragmentTest#testPrivacyPolicy | 1.5 | 7.2 | 6.5 | 12.6 | - |
| BottomNavigationTest#testClickBottomNavigation | 5.9 | 19.6 | 13.8 | 43.0 | - |
| DownloadLogTest#testExistingMedia | 2.5 | 7.1 | 6.1 | 16.4 | - |
| DownloadLogTest#testExistingSubscribedFeed | 2.5 | 7.1 | 6.1 | 16.4 | - |
| DownloadLogTest#testNonExistingFeed | 2.1 | 5.8 | 5.3 | 14.3 | - |
| DownloadLogTest#testNonExistingMedia | 2.2 | 5.8 | 5.5 | 14.2 | - |
| FeedSettingsTest#testClickFeedSettings | - (0/10 pass) | 24.1 | - (0/10 pass) | - (0/10 pass) | by-design:F9 |
| NavigationDrawerTest#testClickNavDrawer | 16.7 | 46.0 | 30.8 | 90.6 | - |
| NavigationDrawerTest#testGoToPreferences | 2.1 | 6.1 | 5.4 | 13.7 | - |
| QueueFragmentTest#testKeepEmptyQueueSorted | - (0/10 pass) | 5.7 | 5.1 | 13.2 | by-design:F5 |
| QueueFragmentTest#testLockEmptyQueue | - (0/10 pass) | 8.6 | 7.1 | 20.3 | by-design:F5 |
| QueueFragmentTest#testSortEmptyQueue | - (0/10 pass) | 6.5 | 5.9 | 15.4 | by-design:F5 |
| ShareDialogTest#testShareDialogDisplayed | - (0/10 pass) | 8.2 | 6.4 | 17.5 | by-design:F5 |
| SubscriptionFragmentTagsTest#testTagAbc | 2.0 | 5.2 | 4.7 | 13.5 | - |
| SubscriptionFragmentTagsTest#testTagAll | 1.9 | 5.5 | 4.9 | 12.1 | - |
| SubscriptionFragmentTagsTest#testTagDef | 2.0 | 5.5 | 4.7 | 14.3 | - |
| SubscriptionFragmentTagsTest#testTagUntagged | 1.9 | 5.4 | 4.7 | 12.4 | - |
| SubscriptionFragmentTagsTest#testTagsShown | 1.4 | 3.5 | 4.0 | 7.6 | - |
| TextOnlyFeedsTest#testMarkAsPlayedList | 2.7 | 6.4 | 5.4 | 15.2 | - |

*Table A2. Arabic, per method. A method with a by-design reason in the last column has no passing attempt for that tool.*

### Appium parity rows that are not `exact`

| class | method | espresso_line | appium_status |
|---|---|---|---|
| SubscriptionFragmentTagsTest | testTagAll | 86 | blackbox:absent-vs-not-in-hierarchy |
| SubscriptionFragmentTagsTest | testTagUntagged | 94 | blackbox:absent-vs-not-in-hierarchy |
| SubscriptionFragmentTagsTest | testTagUntagged | 94 | blackbox:absent-vs-not-in-hierarchy |
| SubscriptionFragmentTagsTest | testTagAbc | 102 | blackbox:absent-vs-not-in-hierarchy |
| SubscriptionFragmentTagsTest | testTagAbc | 102 | blackbox:absent-vs-not-in-hierarchy |
| SubscriptionFragmentTagsTest | testTagAbc | 102 | blackbox:absent-vs-not-in-hierarchy |
| SubscriptionFragmentTagsTest | testTagAbc | 102 | blackbox:absent-vs-not-in-hierarchy |
| SubscriptionFragmentTagsTest | testTagDef | 109 | blackbox:absent-vs-not-in-hierarchy |
| SubscriptionFragmentTagsTest | testTagDef | 109 | blackbox:absent-vs-not-in-hierarchy |
| SubscriptionFragmentTagsTest | testTagDef | 109 | blackbox:absent-vs-not-in-hierarchy |
| SubscriptionFragmentTagsTest | testTagDef | 109 | blackbox:absent-vs-not-in-hierarchy |
| SubscriptionFragmentTagsTest | testTagDef | 109 | blackbox:absent-vs-not-in-hierarchy |
| QueueFragmentTest | testLockEmptyQueue | - | added:final-state |
| QueueFragmentTest | testSortEmptyQueue | - | added:final-state |
| QueueFragmentTest | testKeepEmptyQueueSorted | 60 | blackbox:click-on-disabled-is-noop |
| QueueFragmentTest | testKeepEmptyQueueSorted | - | added:final-state |
| DownloadLogTest | testNonExistingFeed | 96 | blackbox:gone-view-not-in-a11y-tree |
| DownloadLogTest | testNonExistingMedia | 115 | blackbox:gone-view-not-in-a11y-tree |
| BottomNavigationTest | testClickBottomNavigation | - | added:final-state |
| NavigationDrawerTest | testClickNavDrawer | - | added:final-state |
| NavigationDrawerTest | testGoToPreferences | 147 | blackbox:intent-verification |
| FeedSettingsTest | testClickFeedSettings | - | added:final-state |
| ShareDialogTest | testShareDialogDisplayed | 66 | added:final-state |

*Table A3. PARITY rows whose Appium status is not `exact`.*
