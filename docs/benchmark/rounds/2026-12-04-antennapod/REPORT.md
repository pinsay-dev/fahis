# Fahis 0.1.4, Maestro 2.13.0 and AntennaPod's own Espresso tests on AntennaPod

Date: 2026-12-05.

> Update 2026-12-06: the fixes for F3, F6 and F7 (see "Fahis issues this benchmark found") shipped in Fahis 0.1.5. Every number and condition in this report is unchanged.

Three UI-test tools were run on the same 22 UI tests of the open-source Android app AntennaPod (3.13.0-beta1, commit `08d5fba`), on one emulator, one app build and one data state: AntennaPod's own Espresso tests, unchanged; the same tests ported to Fahis 0.1.4; and the same tests ported to Maestro 2.13.0. The people who run this benchmark also make Fahis.

<div dir="rtl" lang="ar">

## ملخص بالعربية

- **ما الذي قُورن:** ثلاث أدوات لاختبار الواجهة على تطبيق AntennaPod (الإصدار 3.13.0-beta1، الالتزام `08d5fba`) على محاكي أندرويد واحد (الواجهة البرمجية 34): اختبارات Espresso الخاصة بالتطبيق كما كتبها مطوروه، وFahis 0.1.4، وMaestro 2.13.0. شُغّلت 22 حالة اختبار من اختبارات التطبيق، 10 مرات لكل حالة ولكل أداة، بالإنجليزية وبالعربية.
- **الزمن (بالإنجليزية، وسيط الزمن الكلي للمحاولة):** Espresso ‏2.4 ثانية، وFahis ‏6.7 ثانية، وMaestro ‏14.6 ثانية. أي إن زمن Fahis يساوي 2.79 ضعف زمن Espresso، وزمن Maestro يساوي 2.18 ضعف زمن Fahis. Espresso هو الأسرع في هذا القياس. وبالعربية: 2.1 و6.6 و14.3 ثانية.
- **الموارد (بالإنجليزية):** وسيط ذاكرة عملية الأداة القصوى على المضيف 9.9 و28.2 و403.0 ميغابايت لـ Espresso وFahis وMaestro على الترتيب، ووسيط زمن المعالج على المضيف 0.00 و0.36 و7.11 ثانية. هاتان القيمتان لا تصلحان للمقارنة مع Espresso لأنه يعمل داخل الجهاز؛ والمقياس المشترك هو زمن معالج الجهاز: 2.58 و5.69 و8.64 ثانية.
- **الموثوقية بالإنجليزية:** نجح Espresso في 220 من 220، وFahis في 220 من 220، وMaestro في 218 من 220 (محاولتان فاشلتان: في إحداهما لم يبدأ مشغّل Maestro على الجهاز في الوقت المحدد، والأخرى، في المحاولة التالية، انتهت برمز خروج 1 دون رسالة خطأ في المخرجات المسجّلة).
- **الموثوقية بالعربية:** نجح Espresso في 170 من 220 (الإخفاقات الخمسون محكومة بتصميم الاختبارات نفسها)، وFahis في 220 من 220، وMaestro في 210 من 220 (10 إخفاقات سببها اختلاف شكل الهمزة في كلمة «إلغاء»).
- **الأعطال المزروعة:** 8 أعطال بثلاث مرات لكل منها، أي 24 تشغيلاً لكل أداة. كشف Espresso 15 عطلاً، وتعذّر الحكم في 9 تشغيلات لأن نصوصه تُقرأ من موارد التطبيق نفسه. كشف Fahis 21 عطلاً وأعطى 3 نجاحات صحيحة في العطل B5 (تغيير تشكيل فقط). كشف Maestro 19 عطلاً، وأعطى 3 إنذارات كاذبة في B5، ونجح في تشغيلين من ثلاثة في B7 (تأخير القائمة 15 ثانية أطول من الانتظار المعرّف في الاختبار المحوَّل، 10 ثوانٍ، وأعاد Maestro المحاولة حتى ظهرت القائمة؛ F13). وسيط زمن التقرير (المحاولة كاملة): 1.6 و13.8 و19.7 ثانية. وتعافت الأدوات الثلاث في 8 من 8 مرات.
- **مسارات الخطأ في التطبيق (N1 إلى N4):** نجح Espresso في 78 من 80، وFahis في 80 من 80، وMaestro في 79 من 79 (ضاع صف واحد لسبب في أدوات القياس لا في Maestro؛ اختبارات Espresso لهذه المسارات كُتبت لهذا القياس).
- **مطابقة النص العربي (39 حالة):** Espresso ‏20 من 39، وFahis ‏39 من 39، وMaestro ‏19 من 39 (19 من 38 إذا استُثنيت حالة فشل فيها مشغّل Maestro قبل المطابقة)، وMaestro مع تعبير نمطي مكتوب يدوياً ‏39 من 39؛ كتابة هذا التعبير استغرقت 45 دقيقة (نحو 16 دقيقة عمل فعلي).
- **كلفة كتابة الاختبارات:** حوّل وكيل ذكاء اصطناعي الاختبارات الـ22 إلى Fahis في 92.6 دقيقة (تشغيل واحد) ثم أعاد تحويل 8 منها في 16.1 دقيقة، وإلى Maestro في 101.1 دقيقة (تشغيلان)، أي 108.7 دقيقة في 3 تشغيلات لـ Fahis و101.1 دقيقة في تشغيلين لـ Maestro إجمالاً.
- **ما لا يُثبته القياس:** جهاز واحد ومحاكي واحد، ومضيف مشترك مع أعمال أخرى (وسيط الحمل 3.3 إلى 3.5 بالإنجليزية). يحتاج Fahis وMaestro إلى تجهيز الحالة من داخل التطبيق لأنهما يعملان من الخارج فقط. كُتبت النسخ المحوَّلة من الاختبارات إلى الأداتين بوساطة وكيل ذكاء اصطناعي (النموذج نفسه للأداتين) انطلاقاً من مصدر Espresso. ومطورو Fahis هم من أجرى القياس.
- **ما كشفه القياس في Fahis:** غياب الحاويات الأصلية من شجرة العناصر (F6) ورسالة خطأ غير دقيقة (F7)؛ أُصلحا في الفرع الرئيسي بعد الإصدار 0.1.4 ولم يدخلا أي إصدار بعد. وكشف أيضاً حالات في AntennaPod نفسه (F1 وF5 وF9) مذكورة أدناه.

</div>

## Summary

- **What was compared:** three UI-test tools on AntennaPod (3.13.0-beta1, commit `08d5fba`) on one Android emulator (API 34): AntennaPod's own Espresso tests as the app's developers wrote them, Fahis 0.1.4 and Maestro 2.13.0. 22 of the app's test methods, 10 runs per method and tool, in English and in Arabic.
- **Time (English, median total time of an attempt):** Espresso 2.4 s, Fahis 6.7 s, Maestro 14.6 s. Fahis takes 2.79 times Espresso's time, Maestro takes 2.18 times Fahis's time. Espresso is the fastest in this measurement. In Arabic: 2.1, 6.6 and 14.3 s.
- **Resources (English):** median peak memory of the tool's process on the host 9.9, 28.2 and 403.0 MB for Espresso, Fahis and Maestro; median host CPU time 0.00, 0.36 and 7.11 s. These two columns are not comparable with Espresso, which runs on the device; the shared measure is the device's CPU time: 2.58, 5.69 and 8.64 s.
- **Reliability, English:** Espresso 220/220, Fahis 220/220, Maestro 218/220 (two failed attempts: one with "Maestro Android driver did not start up in time"; the other, the next attempt, ended with exit 1 and no failure message in the recorded output).
- **Reliability, Arabic:** Espresso 170/220 (the 50 failures follow from how those tests are written), Fahis 220/220, Maestro 210/220 (10 failures from the hamza form of the word "إلغاء").
- **Seeded breaks:** 8 breaks, 3 repetitions, 24 runs per tool. Espresso caught 15 and 9 runs cannot be judged because its expected texts come from the app's own resources. Fahis caught 21 and passed correctly 3 times on break B5 (a diacritic-only change). Maestro caught 19, raised 3 false alarms on B5 and passed 2 of 3 runs on B7, where the 15 s delay is longer than the port's declared 10 s wait (Maestro's own retry then waited long enough; F13). Median time to report (whole attempt): 1.6, 13.8 and 19.7 s. Recovery on the unbroken app: 8/8 for each tool.
- **App error paths (N1 to N4):** Espresso 78/80, Fahis 80/80, Maestro 79/79 (one row was lost by the harness, not by Maestro; the Espresso tests of N1–N4 were written for this benchmark).
- **Arabic text matching (39 cases):** Espresso 20/39, Fahis 39/39, Maestro 19/39 (19/38 without the one case where Maestro's driver did not start), Maestro with a hand-written tolerant regular expression 39/39; writing that expression took 45 min wall, about 16 min of work.
- **Authoring cost:** an AI coding agent ported the 22 tests to Fahis in 92.6 min (one run) and re-ported 8 in 16.1 min, and to Maestro in 101.1 min (two runs); in all, Fahis 108.7 min in 3 runs and Maestro 101.1 min in 2 runs.
- **What this does not show:** one device and one emulator image, a host shared with other work (load1 medians 3.3 to 3.5 in English), black-box tools that need a fixture to set up state, ports written by one AI coding agent from the Espresso source, and the fact that the authors make Fahis.
- **What it found in Fahis:** ancestor containers missing from the element tree (F6) and an imprecise failure message (F7); both fixed on Fahis's main branch after 0.1.4 and not yet in a release. It also found cases in AntennaPod itself (F1, F5, F9), listed below.

## Method

**App.** AntennaPod, an Android podcast player, pinned at commit `08d5fba` (2026-12-01). It has real UI tests written by the app's developers that run offline, an Arabic translation, and builds with plain Gradle.

**The 22 methods.** `SubscriptionFragmentTagsTest` (5), `QueueFragmentTest` (3), `DownloadLogTest` (4), `BottomNavigationTest` (1), `AboutFragmentTest` (4), `NavigationDrawerTest` (2), `TextOnlyFeedsTest` (1), `FeedSettingsTest` (1), `ShareDialogTest` (1). Every method passed on Espresso itself three times in a row on this profile before it was ported. One method, `DownloadLogTest#testExistingNonSubscribedFeed`, failed on Espresso itself 1 of 8 times on this profile with an app-side `NullPointerException` while a list loads (F1); it was swapped for the spare `BottomNavigationTest#testClickBottomNavigation` so that tool flakiness is not mixed with an app race.

**Three tools.**
- Espresso: AntennaPod's own tests, unchanged, run with `adb shell am instrument -w -e class <Class>#<method>` (no Gradle at run time).
- Fahis 0.1.4: the released binary (sha256 in table 1). Test files are ports of the Espresso methods.
- Maestro 2.13.0: flows that are ports of the Espresso methods.
Table 2 counts every Espresso `check(...)` by how each port stands for it, and the appendix lists every one that is not an exact copy. No UI string is hard-coded in a port: strings are read from the built APK's resources for English and for Arabic, so the same suites run in both locales.

**Fixture model.** Each Espresso test prepares its state inside the app process and launches an activity with a specific intent (some with extras). Fahis and Maestro are black-box tools and cannot do that, so for them a test fixture (an instrumentation class in the test APK, never upstream) runs the same preparation code and the same launch, then waits. The tool then runs from the launched screen, and the fixture is released afterwards. Consequences for the numbers:
- `total_s` is the time from the start of an attempt to its end, including fixture, tool and release. It is the figure comparable across the three tools.
- `tool_s` is the wall time of the tool command. For Espresso it includes the test's own setup and launch; for Fahis and Maestro it covers only the UI steps, the fixture time being separate. It shows what each tool itself adds, not a like-for-like figure.
- Launching the app is therefore not measured for any tool.

**Profile and measurement.** The profile is in table 1. One attempt is one method run once by one tool. For each method the three tools run back to back, in a rotated order (iteration i uses rotation i mod 3 of Espresso, Fahis, Maestro), so host load and device warmth hit all three alike. Host CPU and memory are measured on the tool's host process tree; for Espresso that is only the host `adb shell am instrument` process, because its work happens on the device. The device's total CPU busy time and the adb server's CPU are measured identically for all three tools.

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
| JDK for Maestro (host) | openjdk version "17.0.21.1" 2026-11-17 LTS |
| JDK for the app build | Temurin 21.0.13.1+2 (OpenJDK 21.0.13.1 2026-11-17 LTS) |
| Gradle | 9.3.1 |
| Load gate | 1-minute load average below 18, polled every 15 s, at most 1200 s; on timeout the group runs and its rows are marked load_gate=timeout |
| Poll interval of the harness | 0.2 s |

*Table 1. Benchmark profile (from `data/profile.json`).*

**Load gate.** Before each method's three-tool group the harness waits until the host's 1-minute load average is below 18 (the host has 18 cores), polling every 15 s for at most 20 min; on timeout the group would run anyway and its rows would be marked `load_gate=timeout`. No row of the clean runs has that mark.

**Counted runs.** `clean-en` and `clean-ar`: 10 iterations x 22 methods x 3 tools each, the Arabic runs with the app's per-app locale set to Arabic and the system locale left at en-US. The runs ended with 0 INFRA attempts (attempts that did not start for harness reasons such as a device lost; they would be re-run as a whole group and counted apart, never as tool failures).

**Parity.** Table 2 counts the rows of `PARITY.tsv`, one row per Espresso check, by status:
- `exact`: the port makes the same check.
- `added`: the Espresso method has no `check(...)`; both ports end it with the same final-state assertion (Fahis needs at least one assertion per test) and Espresso does not make that check (F11).
- `blackbox`: the Espresso check needs the app's view tree or intents, which no black-box tool sees: `not(isDisplayed())` on a GONE view (the ports assert absence instead), a click on a disabled checkbox (a no-op in Espresso; Fahis refuses the tap by design, so the ports assert that the control is not enabled), and `intended(...)` (the ports assert that the Settings title is shown). Both ports use the closest same check (F8).
- `not-portable`: one part of one check could not be written in Fahis 0.1.4. One row, in the Fahis column: `within toolbar` on the Add podcast screen failed because the ancestor containers were missing from Fahis 0.1.4's tree (F6). In that method Fahis 0.1.4 performs that one wait without the toolbar scope; its Maestro step for that row is exact.
- `exact;ours`: rows of the error-path methods that this benchmark added (see Results).

Rows of PARITY.tsv by status prefix; the last two columns count the rows that have a step in that tool's port.

| status | rows | Fahis port rows | Maestro port rows |
|---|---|---|---|
| exact | 20 | 20 | 20 |
| exact;ours | 7 | 7 | 7 |
| added | 7 | 7 | 7 |
| blackbox | 16 | 16 | 16 |
| not-portable | 1 | 1 | 1 |
| all | 51 | 51 | 51 |

*Table 2. PARITY rows by status prefix, and the rows that are not plain `exact` (also listed in the appendix).*

## Results

### Clean runs, English

Overall per tool: n is the number of attempts (22 methods x 10), seconds are medians over passing attempts, p95 is the nearest-rank 95th percentile over passing attempts (it is dominated by the slowest methods and moves with the set of methods), and the resource columns are medians over passing attempts. `rss_mb_med` and `host_cpu_s_med` are the tool's host process tree (for Espresso only the host `adb` process; its work is on the device, so these two are not comparable with Espresso's), `adb_cpu_s_med` is the adb server's CPU delta, `dev_cpu_s_med` the whole device's busy CPU time during the attempt, `artifact_kb_med` the size of the tool's default output for an attempt. `flaky` is a method with both a PASS and a FAIL attempt; `load1_med` is the median 1-minute load average of the host before the attempt; Espresso's `artifact_kb_med` is only the saved `am instrument` text. No tool has a by-design failure in English, so the raw and the subset rows are equal.

| tool | n | pass | fail | infra | flaky | total_med | total_p95 | tool_med | tool_p95 | load1_med | rss_mb_med | host_cpu_s_med | adb_cpu_s_med | dev_cpu_s_med | artifact_kb_med |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| espresso | 220 | 220 | 0 | 0 | 0 (attempt FAILs 0) | 2.4 | 6.4 | 2.3 | 6.3 | 3.3 | 9.9 | 0.00 | 0.00 | 2.58 | 4 |
| fahis | 220 | 220 | 0 | 0 | 0 (attempt FAILs 0) | 6.7 | 26.7 | 4.9 | 24.7 | 3.5 | 28.2 | 0.36 | 0.03 | 5.69 | 12 |
| maestro | 220 | 218 | 2 | 0 | 2 (attempt FAILs 2) | 14.6 | 49.4 | 12.6 | 47.3 | 3.5 | 403.0 | 7.11 | 0.07 | 8.64 | 96 |

*Table 3a. English, overall per tool (all 22 methods).*

| set | Fahis / Espresso | Maestro / Fahis |
|---|---|---|
| raw | 2.79 | 2.18 |
| by-design subset | 2.79 | 2.18 |

*Table 3b. English, ratios of the overall `total_med` (computed from the rounded values of table 3a).*

| tool | fail_step | fail_msg (first 100 chars) | attempts |
|---|---|---|---|
| maestro | maestro | exit 1:  Maestro Android driver did not start up in time on emulator [ emulator-5582 ] (driver port  | 1 |
| maestro | maestro | exit 1: Running on fahis-oss-34  > Flow testLicenses  ==== Debug output (logs & screenshots) ====  / | 1 |

Rows with load_gate=timeout: espresso 0, fahis 0, maestro 0
INFRA rows (every tool): 0

*Table 3c. English, FAIL attempts (first 100 characters of the message).*

Maestro's two failed attempts are counted as tool failures (F12): one with "Maestro Android driver did not start up in time" (`AboutFragmentTest#testContributors`); the other (`AboutFragmentTest#testLicenses`), the next attempt, ended with exit 1 and no failure message in the recorded output. Espresso and Fahis have no failure in English. The per-method medians are in the appendix.

### Clean runs, Arabic

Two cases in the Arabic runs are failures by design of the tests, not tool failures (listed in `BY_DESIGN.tsv`):
- **F5.** The helper `EspressoTestUtils.actionBarOverflow()` of AntennaPod's tests hard-codes the English description `"More options"`. In the Arabic app locale Espresso's `QueueFragmentTest` (3 methods) and `ShareDialogTest` cannot pass by the test's own design. The ports use the localized value instead, so Fahis and Maestro pass these four methods.
- **F9.** The auto-delete dialog of `FeedSettingsTest` shows Cancel as `إلغاء` (with a hamza), while the app's `cancel_label` string is `الغاء`. Espresso (`withText(R.string.cancel_label)`) and Maestro (plain text) compare the text as written and cannot match it. Fahis's default `ar` profile normalizes alef forms and therefore passes; that pass comes from Fahis's normalization, not from a better wait or locator.

So Espresso's 50 failures are 5 methods x 10 attempts, and Maestro's 10 are `FeedSettingsTest` x 10. The "by-design subset" below keeps the 17 methods that no tool has in `BY_DESIGN.tsv`; the "raw" rows keep all 22.

| tool | n | pass | fail | infra | flaky | total_med | total_p95 | tool_med | tool_p95 | load1_med | rss_mb_med | host_cpu_s_med | adb_cpu_s_med | dev_cpu_s_med | artifact_kb_med |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| espresso | 220 | 170 | 50 | 0 | 0 (attempt FAILs 50) | 2.1 | 16.6 | 2.1 | 16.5 | 2.5 | 9.9 | 0.00 | 0.00 | 2.45 | 4 |
| fahis | 220 | 220 | 0 | 0 | 0 (attempt FAILs 0) | 6.6 | 24.3 | 5.0 | 22.5 | 2.5 | 28.2 | 0.36 | 0.02 | 5.64 | 12 |
| maestro | 220 | 210 | 10 | 0 | 0 (attempt FAILs 10) | 14.3 | 44.3 | 12.3 | 42.4 | 2.5 | 388.4 | 7.08 | 0.06 | 8.54 | 92 |

| tool | n | pass | fail | infra | flaky | total_med | total_p95 | tool_med | tool_p95 | load1_med | rss_mb_med | host_cpu_s_med | adb_cpu_s_med | dev_cpu_s_med | artifact_kb_med |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| espresso | 170 | 170 | 0 | 0 | 0 (attempt FAILs 0) | 2.1 | 16.6 | 2.1 | 16.5 | 2.4 | 9.9 | 0.00 | 0.00 | 2.45 | 4 |
| fahis | 170 | 170 | 0 | 0 | 0 (attempt FAILs 0) | 6.2 | 45.3 | 4.4 | 43.2 | 2.5 | 28.2 | 0.36 | 0.02 | 5.60 | 12 |
| maestro | 170 | 170 | 0 | 0 | 0 (attempt FAILs 0) | 14.1 | 89.7 | 12.2 | 87.8 | 2.5 | 388.9 | 7.11 | 0.06 | 8.47 | 92 |

*Table 3d. Arabic, overall per tool: raw (22 methods) first, then the by-design subset (17 methods).*

| set | Fahis / Espresso | Maestro / Fahis |
|---|---|---|
| raw | 3.14 | 2.17 |
| by-design subset | 2.95 | 2.27 |

*Table 3e. Arabic, ratios of the overall `total_med` (computed from the rounded values of table 3d).*

| tool | fail_step | fail_msg (first 100 chars) | attempts |
|---|---|---|---|
| espresso | testClickFeedSettings | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: an instance of | 10 |
| espresso | testKeepEmptyQueueSorted | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: Item #1 ((view | 10 |
| espresso | testLockEmptyQueue | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: Item #1 ((view | 10 |
| espresso | testShareDialogDisplayed | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: Item #1 ((view | 10 |
| espresso | testSortEmptyQueue | androidx.test.espresso.NoMatchingViewException: No views in hierarchy found matching: Item #1 ((view | 10 |
| maestro | Tap on "${S_cancel_label}" | Tap on "${S_cancel_label}"... FAILED | 10 |

Rows with load_gate=timeout: espresso 0, fahis 0, maestro 0
INFRA rows (every tool): 0

*Table 3f. Arabic, FAIL attempts.*

### Seeded breaks

Eight patched builds of the same commit, each installed only for its break run, each tool running each targeted method 3 times: B1 the tags bar removed, B2 a view id renamed, B3 an English string changed by one letter, B4 an Arabic string changed by one letter, B5 an Arabic string changed only by a diacritic (a variant: a tool with Arabic normalization should pass, and the right verdict is PASS), B6 a view covered by another view, B7 the list delayed from 3 s to 15 s (past every declared wait), B8 a crash on tapping a tag chip. Verdict words are the ones written by the break harness:
- `caught`: the run failed on a break that should fail it.
- `false-pass`: the run passed on a break that should fail it.
- `false-alarm`: the run failed on B5, where PASS is right.
- `ok-pass`: the run passed on B5, which is correct.
- `n/a-resource-bound`: the Espresso test reads the expected text from the app's own resources, so a changed string changes the expectation too; the run passes and no verdict about the break is possible.

Message clarity is scored per failure report on four points (names the step, the expected value, the actual value, and attaches a screenshot). Clarity is scored by fixed text patterns on each tool's console output; Espresso's screenshot point is 0 because the harness saves its text output only. Time to report is the wall time of the tool command (`ttr_tool_s`): without the fixture for Fahis and Maestro, with its own setup for Espresso. Over the same runs `ttr_total_s` (the whole attempt) has the medians 1.6, 13.8 and 19.7 s. Recovery time counts from the start of installing the unbroken APK.

**B7 and Maestro (F13).** B7 delays the list by 15 s. The Maestro port waits 10 s (`extendedWaitUntil`) and then runs `assertVisible`, which retries on its own, so the flow passed in 2 of 3 runs (tool time about 16.5 s). The harness's verdict is `false-pass` because the declared wait is shorter than the delay; Maestro's effective wait is longer than the declared one, so this is not a wrong verdict on a broken UI by an ordinary reading, and it is reported as the harness defined it. **B5:** Maestro failed 3 times, which the harness counts as false alarms; Fahis passed 3 times, which is the correct verdict.

Verdict of each of the 3 repetitions, in file order (the file's verdict words).

| break | method | Espresso | Fahis | Maestro |
|---|---|---|---|---|
| B1 | SubscriptionFragmentTagsTest#testTagsShown | caught, caught, caught | caught, caught, caught | caught, caught, caught |
| B2 | SubscriptionFragmentTagsTest#testTagDef | caught, caught, caught | caught, caught, caught | caught, caught, caught |
| B3 | SubscriptionFragmentTagsTest#testTagAll | n/a-resource-bound, n/a-resource-bound, n/a-resource-bound | caught, caught, caught | caught, caught, caught |
| B4 | SubscriptionFragmentTagsTest#testTagAll | n/a-resource-bound, n/a-resource-bound, n/a-resource-bound | caught, caught, caught | caught, caught, caught |
| B5 | BottomNavigationTest#testClickBottomNavigation | n/a-resource-bound, n/a-resource-bound, n/a-resource-bound | ok-pass, ok-pass, ok-pass | false-alarm, false-alarm, false-alarm |
| B6 | SubscriptionFragmentTagsTest#testTagAbc | caught, caught, caught | caught, caught, caught | caught, caught, caught |
| B7 | SubscriptionFragmentTagsTest#testTagsShown | caught, caught, caught | caught, caught, caught | false-pass, caught, false-pass |
| B8 | SubscriptionFragmentTagsTest#testTagAbc | caught, caught, caught | caught, caught, caught | caught, caught, caught |

## Per tool (24 runs each: 8 breaks x 3 repetitions)

| tool | runs | caught | false-pass | false-alarm | ok-pass | n/a-resource-bound | ttr_tool_s_med | ttr_total_s_med | clarity step/expected/actual/screenshot over reported failures | clarity over caught only | crashed_or_hung | recovery passes | median recovery time_to_report_s |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| Espresso | 24 | 15 | 0 | 0 | 0 | 9 | 1.5 | 1.6 | 15/12/15/0 | 15/12/15/0 | 0 | 8/8 | 6.2 |
| Fahis | 24 | 21 | 0 | 0 | 3 | 0 | 11.9 | 13.8 | 21/21/21/21 | 21/21/21/21 | 0 | 8/8 | 8.2 |
| Maestro | 24 | 19 | 2 | 3 | 0 | 0 | 17.6 | 19.7 | 22/22/0/22 | 19/19/0/19 | 0 | 8/8 | 12.8 |

ttr_tool_s: tool command only (Fahis/Maestro without the fixture, Espresso with its own setup); ttr_total_s: whole attempt, the scope of the summaries; recovery: from the start of installing the unbroken APK.

Reported failures = runs whose result is FAIL (caught plus false alarms); Maestro's 3 B5 false alarms carry a message too, so its clarity sums are over 22 runs, not 19.

*Table 4. Seeded breaks: verdicts per break and tool, then per-tool totals.*

### Error paths

Four tests of the app's own error messages, in English and in Arabic: N1 add a feed with an invalid URL, N2 add a feed whose URL answers 404, N3 a failed download shown in the download log with its reason, N4 a search with no results. The Espresso versions are new test methods written for this benchmark (marked `exact;ours` in the parity table), unlike the 22 original tests. Over both locales: Espresso 78/80, Fahis 80/80, Maestro 79/79. The count is 79 for Maestro because one row is missing in English `testN1InvalidUrl`, iteration 2: the harness script `run.sh` was edited in place while the run was in progress, an attempt died after Maestro had passed it, and no row was written (F14). The row is counted as lost, not re-run; the edit is a no-op without its environment variables, so the other 239 rows ran the same harness. Espresso's two failures are `RootViewWithoutFocusException` on N2, one per locale. These Espresso methods are in a second, then a third, build of the test APK (table 1); the app APK is unchanged.

| tool | n | pass | fail | infra | total_med |
|---|---|---|---|---|---|
| espresso | 40 | 39 | 1 | 0 | 2.1 |
| fahis | 40 | 40 | 0 | 0 | 6.8 |
| maestro | 39 | 39 | 0 | 0 | 11.1 |

*Table 5a. English, error paths per tool.*

| tool | n | pass | fail | infra | total_med |
|---|---|---|---|---|---|
| espresso | 40 | 39 | 1 | 0 | 2.1 |
| fahis | 40 | 40 | 0 | 0 | 6.8 |
| maestro | 40 | 40 | 0 | 0 | 13.4 |

*Table 5b. Arabic, error paths per tool.*

| tool | pass | n |
|---|---|---|
| Espresso | 78 | 80 |
| Fahis | 80 | 80 |
| Maestro | 79 | 79 |

*Table 5ab. Both locales, error paths per tool (the sum of tables 5a and 5b).*

| method | tool | n | pass | fail | total_med |
|---|---|---|---|---|---|
| BenchErrorPathsTest#testN1InvalidUrl | espresso | 10 | 10 | 0 | 2.3 |
| BenchErrorPathsTest#testN1InvalidUrl | fahis | 10 | 10 | 0 | 6.8 |
| BenchErrorPathsTest#testN1InvalidUrl | maestro | 9 | 9 | 0 | 19.0 |
| BenchErrorPathsTest#testN2Feed404 | espresso | 10 | 9 | 1 | 1.3 |
| BenchErrorPathsTest#testN2Feed404 | fahis | 10 | 10 | 0 | 7.4 |
| BenchErrorPathsTest#testN2Feed404 | maestro | 10 | 10 | 0 | 7.2 |
| BenchErrorPathsTest#testN3FailedDownloadReason | espresso | 10 | 10 | 0 | 1.8 |
| BenchErrorPathsTest#testN3FailedDownloadReason | fahis | 10 | 10 | 0 | 4.5 |
| BenchErrorPathsTest#testN3FailedDownloadReason | maestro | 10 | 10 | 0 | 10.9 |
| BenchErrorPathsTest#testN4SearchNoResults | espresso | 10 | 10 | 0 | 2.2 |
| BenchErrorPathsTest#testN4SearchNoResults | fahis | 10 | 10 | 0 | 6.8 |
| BenchErrorPathsTest#testN4SearchNoResults | maestro | 10 | 10 | 0 | 16.3 |

*Table 5c. English, error paths per method.*

| method | tool | n | pass | fail | total_med |
|---|---|---|---|---|---|
| BenchErrorPathsTest#testN1InvalidUrl | espresso | 10 | 10 | 0 | 2.2 |
| BenchErrorPathsTest#testN1InvalidUrl | fahis | 10 | 10 | 0 | 6.9 |
| BenchErrorPathsTest#testN1InvalidUrl | maestro | 10 | 10 | 0 | 18.9 |
| BenchErrorPathsTest#testN2Feed404 | espresso | 10 | 9 | 1 | 1.3 |
| BenchErrorPathsTest#testN2Feed404 | fahis | 10 | 10 | 0 | 7.3 |
| BenchErrorPathsTest#testN2Feed404 | maestro | 10 | 10 | 0 | 7.5 |
| BenchErrorPathsTest#testN3FailedDownloadReason | espresso | 10 | 10 | 0 | 1.9 |
| BenchErrorPathsTest#testN3FailedDownloadReason | fahis | 10 | 10 | 0 | 4.5 |
| BenchErrorPathsTest#testN3FailedDownloadReason | maestro | 10 | 10 | 0 | 10.9 |
| BenchErrorPathsTest#testN4SearchNoResults | espresso | 10 | 10 | 0 | 2.2 |
| BenchErrorPathsTest#testN4SearchNoResults | fahis | 10 | 10 | 0 | 6.8 |
| BenchErrorPathsTest#testN4SearchNoResults | maestro | 10 | 10 | 0 | 16.2 |

*Table 5d. Arabic, error paths per method.*

| tool | method | iter | fail_step | fail_msg |
|---|---|---|---|---|
| espresso | BenchErrorPathsTest#testN2Feed404 | 2 | testN2Feed404 | androidx.test.espresso.base.RootViewPicker$RootViewWithoutFocusException: Waited for the root of the view hierarchy to have window focus and not request layout for 10 seconds. If you specified a non default root matcher, it may be picking a root that never takes focus. Root: |

*Table 5e. English, FAIL rows.*

| tool | method | iter | fail_step | fail_msg |
|---|---|---|---|---|
| espresso | BenchErrorPathsTest#testN2Feed404 | 1 | testN2Feed404 | androidx.test.espresso.base.RootViewPicker$RootViewWithoutFocusException: Waited for the root of the view hierarchy to have window focus and not request layout for 10 seconds. If you specified a non default root matcher, it may be picking a root that never takes focus. Root: |

*Table 5f. Arabic, FAIL rows.*

### Arabic text matching

On the Arabic UI, 6 strings the app really shows plus the version line of the About screen (the digits case) are each checked against the expected text in several forms: exact, with diacritics, an alef variant, teh marbuta against heh, tatweel, Arabic-Indic against Latin digits, and the cases that must be rejected (one letter different, another word, another number). 39 cases per mode: 26 must match and 13 must be rejected. Modes: Espresso `withText`, Fahis's default `ar` profile, Maestro with plain text (which Maestro reads as a regular expression), and Maestro with a hand-written tolerant regular expression. Scores are correct accepts + correct rejects. These Espresso methods are in a second, then a third, build of the test APK (table 1); the app APK is unchanged.

How each tool matches (from the benchmark's `MATCHING.md`): Espresso compares by equality; Fahis folds diacritics, alef forms, teh marbuta, digits and whitespace before comparing; Maestro's `text` is a regular expression over the text or content description, and the ports escape inserted values. This is a difference in what each tool does by default, so a tool that scores lower here is not wrong in all uses: an author may want an exact match, and Maestro with a tolerant regex reaches 39/39.

Scope per target (the same screen text, scoped as far as each tool could): W1, W3, W4, W6 and the number case are unscoped in all modes. W2 is scoped to the toolbar only in Espresso; Fahis could not scope there because of the missing ancestor containers (F6), and Fahis and Maestro are unscoped (no reject text is visible on that screen). W5's title `الطابور` is also the bottom-navigation label: Fahis refuses a text that matches two elements ("ambiguous", F15, by design), so W5 is scoped to the toolbar in all three tools.

One Maestro cell is not a text-matching result: case W2-exact failed with "Maestro Android driver did not start up in time" (as the clean-run failure above, F16). It stays in the score as measured (19/39); the matching-only score without it is 19/38. Every other Maestro false reject is a real form mismatch.

| mode | correct accepts | correct rejects | total | infra |
|---|---|---|---|---|
| espresso | 7/26 | 13/13 | 20/39 | 0 |
| fahis | 26/26 | 13/13 | 39/39 | 0 |
| maestro | 6/26 | 13/13 | 19/39 | 0 |
| maestro-regex | 26/26 | 13/13 | 39/39 | 0 |

| form | espresso | fahis | maestro | maestro-regex |
|---|---|---|---|---|
| exact | 7/7 | 7/7 | 6/7 | 7/7 |
| diacritics | 0/6 | 6/6 | 0/6 | 6/6 |
| alef | 0/4 | 4/4 | 0/4 | 4/4 |
| teh-heh | 0/2 | 2/2 | 0/2 | 2/2 |
| tatweel | 0/6 | 6/6 | 0/6 | 6/6 |
| digits | 0/1 | 1/1 | 0/1 | 1/1 |
| reject-letter | 6/6 | 6/6 | 6/6 | 6/6 |
| reject-word | 6/6 | 6/6 | 6/6 | 6/6 |
| reject-number | 1/1 | 1/1 | 1/1 | 1/1 |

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
| maestro | W2-exact | false-reject | exit 1:  Maestro Android driver did not start up in time on emulator [ emulator-5582 ] (driver port 51458)  The stack tr |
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

Maestro plain excluding case W2-exact (its result is false-reject: exit 1:  Maestro Android driver did not start up in time on emulator [ emulator-5582 ] (driver port 51458)  The stack tr): matching-only score 19/38.

*Table 6b. Arabic matching: false verdicts by case, with the failure message (first 120 characters), and Maestro's matching-only score.*

### Authoring cost

For each port, the wall minutes and tokens of the AI coding agent's runs (the same model, Claude Sonnet 5.5, for both tools), and the English attempts counted from the agents' own attempt lists. `data/report/authoring.tsv` holds the same numbers. The Fahis ports took one long run and a short re-port after the localized labels and black-box rows were added; the Maestro ports took two runs. Attempts include the agent's own mistakes (invalid YAML, a wrong selector) and, for Maestro, 3 attempts lost to the emulator-offline cause below. Both ports were written one after the other, not in parallel, and each agent read only the Espresso source and its own tool's files (the Maestro agent saw the Fahis column of the parity file once by accident through a printed diff; the agent's note says nothing was taken from it).

Table 7 is the only table not computed from data/: its minutes and tokens come from the log of the agent runs, its attempts from the agents' own notes.

| work | tool | runs | wall minutes (sum) | tokens (input + output) | cache tokens (read + write) | methods counted | English attempts to the first 3 PASS in a row (sum) | English attempts in the agents' per-method attempt lists (sum) |
|---|---|---|---|---|---|---|---|---|
| Fahis port of the 22 methods | Fahis | 1 | 92.6 | 77624 | 19448256 | 22 | 78 | 169 |
| Maestro port of the 22 methods | Maestro | 2 | 101.1 | 67543 | 19637002 | 22 | 74 | 144 |
| Fahis port, re-port of 8 methods | Fahis | 2 | 16.1 | 23392 | 4447208 | 8 | 24 | 24 |
| total | Fahis | 3 | 108.7 | 101016 | 23895464 | - | - | - |
| total | Maestro | 2 | 101.1 | 67543 | 19637002 | - | - | - |

Maestro tolerant regex (`tolerant_regex.py`): 45 min wall, about 16 min of work (from the agent's own note).

The second Fahis row re-ports 8 methods after the localized-label and black-box changes. Attempts: every attempt string in the agents' notes (P pass, F fail, I infra), counted up to the first three consecutive PASS (infra attempts count).

In all, Fahis 108.7 min in 3 runs and Maestro 101.1 min in 2 runs (the `total` rows).

*Table 7. Authoring cost per port.*

## Fahis main after the fixes (supplementary)

This section is supplementary and is not part of the counted comparison: **every Fahis number above is Fahis 0.1.4.** After the benchmark found F6 and F7 (below), fixes were merged on Fahis's main branch (commit `8bb1939`). The three methods those fixes touch were run again, Fahis only, on a build of that commit (version string `fahis 0.0.0-dev`), 10 times per method and locale, next to the counted 0.1.4 numbers of the same methods. The `BottomNavigationTest` port used here differs from the counted one: it restores the two `within toolbar` scopes that Fahis 0.1.4 could not match, so that row compares different step sets. The other two ports are the same files.

Supplementary. Fahis main 8bb1939 (version string `fahis 0.0.0-dev (darwin/arm64, go1.27.4)`, binary sha256 170272735288a5920c86dd7f357bc20388c48f5da3866a16c2f61b18416bb609) against the counted Fahis 0.1.4 rows of the same methods (seconds are medians over PASS attempts).

| method | locale | 0.1.4 n | 0.1.4 pass | 0.1.4 total_med | 0.1.4 tool_med | main n | main pass | main total_med | main tool_med |
|---|---|---|---|---|---|---|---|---|---|
| BottomNavigationTest#testClickBottomNavigation | ar | 10 | 10 | 19.6 | 17.6 | 10 | 10 | 20.0 | 18.0 |
| DownloadLogTest#testNonExistingFeed | ar | 10 | 10 | 5.5 | 3.7 | 10 | 10 | 5.8 | 3.8 |
| DownloadLogTest#testNonExistingMedia | ar | 10 | 10 | 5.5 | 3.7 | 10 | 10 | 5.8 | 3.8 |
| BottomNavigationTest#testClickBottomNavigation | en | 10 | 10 | 19.7 | 17.6 | 10 | 10 | 19.8 | 17.7 |
| DownloadLogTest#testNonExistingFeed | en | 10 | 10 | 5.5 | 3.7 | 10 | 10 | 5.7 | 3.8 |
| DownloadLogTest#testNonExistingMedia | en | 10 | 10 | 5.7 | 3.7 | 10 | 10 | 5.8 | 3.8 |

*Table 8. Fahis main (`8bb1939`) against the counted Fahis 0.1.4 rows, same methods.*

All six cells passed 10 of 10. The medians of `total_med` on the main build are 0.1 to 0.4 s higher than the 0.1.4 medians in every cell; with 10 runs per cell, run at a different time on a shared host, this is not evidence about the speed of either build. The F7 check:

> `f7/testNonExistingFeed-exists.fahis.yaml`: `DownloadLogTest#testNonExistingFeed` with the last step as `exists` + `state: {visible: false}` on the Open feed button, which is gone from the tree. The step fails on both binaries; the reason differs.
>
> - Fahis 0.1.4: `ASSERTION_FAILED assertion not satisfied: mismatch`
> - Fahis main 8bb1939: `ASSERTION_FAILED assertion not satisfied: not_found`
>
> Expected values confirmed: 0.1.4 reports `mismatch`, 8bb1939 reports `not_found`.

## What this does not show

- **One emulator image.** Android 14 (API 34), arm64, `google_apis_playstore`, 4 cores, 4 GB, `swiftshader_indirect` graphics, no window. Other devices, APIs and real hardware can change all three tools' timing and stability.
- **One shared host.** The Mac that ran the benchmark also ran other work. In the clean runs the load gate (below 18) never timed out, and the median 1-minute load average over the attempts was 3.3 to 3.5 in the English runs and 2.5 in the Arabic runs. The tools were run back to back and in rotation to spread this, but it is a shared machine, not a quiet one.
- **Resource columns are not like for like.** Espresso runs inside the device, so its host RSS and host CPU (the host `adb` process only) are not comparable with Fahis's process or Maestro's JVM. The columns that cover all three are the device's CPU time and the adb server's CPU time.
- **Setup is not measured the same way.** Fahis and Maestro need the fixture (the app's own test code) to prepare state and launch, because they are black-box tools; the fixture's time is in `total_s` but not in `tool_s`. A project that cannot add such a fixture would have to prepare state differently.
- **Ports by an AI coding agent.** The Fahis and Maestro ports were written from the Espresso source by an AI coding agent, the same model for both. Their quality and idioms reflect that agent and these instructions, not what an experienced engineer in either tool would write, and no human tuned either port for speed.
- **Black-box limits.** Where an Espresso check needs the view tree or intents, the ports use the closest same check (16 `blackbox` rows) and 7 rows were added to both ports that Espresso does not make; Fahis 0.1.4 performs one wait without the toolbar scope in `BottomNavigationTest` (F6).
- **Maestro INFRA cause (F10).** `maestro --device <serial> test` still connects to every adb device; when another emulator on the same Mac went offline, Maestro attempts ended as INFRA (3 times while the ports were written, none in the counted runs). INFRA attempts are counted apart, never as tool failures.
- **A lost row (F14).** One Maestro error-path row (English N1, iteration 2) was lost by a harness edit made while the run was in progress.
- **Small n.** 10 runs per method and tool; the break runs have 3 repetitions per cell; one pass of the Arabic matrix. Percentiles and "flaky" counts are noisy at this size.
- **The authors make Fahis.** The people who built this benchmark also make Fahis. The ports, the data and the scripts are open for checking (Reproduce, below); the numbers that favour Fahis carry the same caveats as the ones that do not.

## Fahis issues this benchmark found

- **F3.** Fahis's `launch` had no way to pass intent extras (Maestro's `launchApp` has `arguments`), while AntennaPod's tests open activities with extras. The benchmark launches inside the fixture for every tool and does not depend on it. Fixed on Fahis's main branch (commit `7bd3f85`, after 0.1.4; in no release tag as of 2026-12-05): `launch` takes `arguments` passed as Android intent extras. Not exercised by this benchmark.
- **F6.** Ancestor containers (`appbar`, `toolbar`) were missing from Fahis's tree on the Add podcast screen, so `within toolbar` failed. Fixed on Fahis's main branch (commit `8bb1939`, after 0.1.4): an id'd node holding one kept element now stays in the tree. It is checked here only through the supplementary re-run of `BottomNavigationTest` (10 of 10 passes on the main build); in one self-check run, not part of the counted data, the same port failed on 0.1.4 at its first `within toolbar` wait.
- **F7.** `exists` with no matching element reported `mismatch` instead of `not_found`. Fixed on the same commit; the supplementary check shows `mismatch` on 0.1.4 and `not_found` on main.
- **F15 (by design, not a bug).** Fahis's `visible` assertion refuses a text that matches two elements ("ambiguous"). The W5 title `الطابور` is also the bottom-navigation label, so the Arabic matching test is scoped to the toolbar in all three tools.

Findings about AntennaPod itself:
- **F1.** `DownloadLogTest#testExistingNonSubscribedFeed` failed on Espresso itself 1 of 8 times with a `NullPointerException` in `FeedItemlistFragment` (the feed is null while the list loads).
- **F5.** The test helper `EspressoTestUtils.actionBarOverflow()` hard-codes the English `"More options"`, so four of AntennaPod's own tests cannot pass in the app's Arabic locale.
- **F9.** The auto-delete dialog shows Cancel as `إلغاء` (hamza) while the app string `cancel_label` is `الغاء` (no hamza): two string variants for one word in the Arabic app.

## Reproduce

The raw files of every counted run are published next to this report in [`data/`](data/): `clean/`, `breaks/`,
`negative/`, `arabic/` and `t409/` (one `runs.tsv` per run, one row per attempt), the statistics (`stats.txt`),
the Arabic scores (`arabic/score.txt`), the profile (`profile.json`, `PROFILE.md`), `PARITY.tsv`, `BY_DESIGN.tsv`
and `MATCHING.md`, and every table of this report as the report script wrote it (`data/report/01-profile.md` to
`08-fahis-main.md`, and `authoring.tsv`, the numbers of table 7). Local paths in these files are replaced with `~`.

The harness (the AntennaPod clone at `08d5fba` with the run scripts, the fixture class, the ports and the 8 break
patches) is not published yet. Every table except 2 and 7 was produced from the files in `data/` by the harness's
report script, which exits with an error when a total does not match the totals recorded when the runs ended.

## Appendix

### Per-method medians of `total_s` (seconds, passing attempts; `-` = no passing attempt)

| method | Espresso | Fahis | Maestro | by-design |
|---|---|---|---|---|
| AboutFragmentTest#testAboutNavigation | 1.5 | 7.0 | 13.1 | - |
| AboutFragmentTest#testContributors | 2.5 | 8.9 | 15.9 (9/10 pass) | - |
| AboutFragmentTest#testLicenses | 2.5 | 8.2 | 15.4 (9/10 pass) | - |
| AboutFragmentTest#testPrivacyPolicy | 1.5 | 6.8 | 12.4 | - |
| BottomNavigationTest#testClickBottomNavigation | 5.8 | 19.7 | 43.2 | - |
| DownloadLogTest#testExistingMedia | 2.5 | 7.0 | 16.0 | - |
| DownloadLogTest#testExistingSubscribedFeed | 2.5 | 7.0 | 16.1 | - |
| DownloadLogTest#testNonExistingFeed | 2.1 | 5.5 | 14.1 | - |
| DownloadLogTest#testNonExistingMedia | 2.2 | 5.7 | 14.0 | - |
| FeedSettingsTest#testClickFeedSettings | 6.2 | 26.2 | 47.8 | - |
| NavigationDrawerTest#testClickNavDrawer | 16.6 | 45.6 | 89.7 | - |
| NavigationDrawerTest#testGoToPreferences | 2.2 | 5.6 | 13.8 | - |
| QueueFragmentTest#testKeepEmptyQueueSorted | 2.3 | 5.6 | 13.2 | - |
| QueueFragmentTest#testLockEmptyQueue | 3.1 | 8.4 | 20.1 | - |
| QueueFragmentTest#testSortEmptyQueue | 2.4 | 6.6 | 15.4 | - |
| ShareDialogTest#testShareDialogDisplayed | 2.8 | 7.9 | 16.9 | - |
| SubscriptionFragmentTagsTest#testTagAbc | 2.0 | 5.2 | 13.5 | - |
| SubscriptionFragmentTagsTest#testTagAll | 1.9 | 5.2 | 11.8 | - |
| SubscriptionFragmentTagsTest#testTagDef | 2.0 | 5.2 | 14.3 | - |
| SubscriptionFragmentTagsTest#testTagUntagged | 1.9 | 5.2 | 12.2 | - |
| SubscriptionFragmentTagsTest#testTagsShown | 1.4 | 3.6 | 8.7 | - |
| TextOnlyFeedsTest#testMarkAsPlayedList | 2.6 | 6.2 | 14.9 | - |

*Table A1. English, per method.*

| method | Espresso | Fahis | Maestro | by-design |
|---|---|---|---|---|
| AboutFragmentTest#testAboutNavigation | 1.6 | 6.9 | 12.9 | - |
| AboutFragmentTest#testContributors | 2.5 | 9.0 | 15.9 | - |
| AboutFragmentTest#testLicenses | 2.5 | 8.3 | 15.2 | - |
| AboutFragmentTest#testPrivacyPolicy | 1.5 | 6.9 | 12.6 | - |
| BottomNavigationTest#testClickBottomNavigation | 5.8 | 19.6 | 43.3 | - |
| DownloadLogTest#testExistingMedia | 2.5 | 7.0 | 16.1 | - |
| DownloadLogTest#testExistingSubscribedFeed | 2.5 | 6.8 | 15.9 | - |
| DownloadLogTest#testNonExistingFeed | 2.1 | 5.5 | 14.1 | - |
| DownloadLogTest#testNonExistingMedia | 2.1 | 5.5 | 13.9 | - |
| FeedSettingsTest#testClickFeedSettings | - (0/10 pass) | 23.8 | - (0/10 pass) | by-design:F9 |
| NavigationDrawerTest#testClickNavDrawer | 16.6 | 46.0 | 90.2 | - |
| NavigationDrawerTest#testGoToPreferences | 2.2 | 5.8 | 13.6 | - |
| QueueFragmentTest#testKeepEmptyQueueSorted | - (0/10 pass) | 5.6 | 13.2 | by-design:F5 |
| QueueFragmentTest#testLockEmptyQueue | - (0/10 pass) | 8.2 | 20.4 | by-design:F5 |
| QueueFragmentTest#testSortEmptyQueue | - (0/10 pass) | 6.6 | 15.2 | by-design:F5 |
| ShareDialogTest#testShareDialogDisplayed | - (0/10 pass) | 7.8 | 17.1 | by-design:F5 |
| SubscriptionFragmentTagsTest#testTagAbc | 1.9 | 5.1 | 13.4 | - |
| SubscriptionFragmentTagsTest#testTagAll | 1.9 | 5.4 | 11.8 | - |
| SubscriptionFragmentTagsTest#testTagDef | 2.0 | 5.4 | 14.3 | - |
| SubscriptionFragmentTagsTest#testTagUntagged | 1.9 | 5.2 | 12.4 | - |
| SubscriptionFragmentTagsTest#testTagsShown | 1.4 | 3.5 | 8.7 | - |
| TextOnlyFeedsTest#testMarkAsPlayedList | 2.7 | 6.2 | 14.8 | - |

*Table A2. Arabic, per method. A method with a by-design reason in the last column has no passing attempt for that tool.*

### Parity rows that are not plain `exact`

| class | method | espresso_line | status |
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
| BottomNavigationTest | testClickBottomNavigation | 94 | not-portable:ancestor-not-in-tree |
| BottomNavigationTest | testClickBottomNavigation | - | added:final-state |
| NavigationDrawerTest | testClickNavDrawer | - | added:final-state |
| NavigationDrawerTest | testGoToPreferences | 147 | blackbox:intent-verification |
| FeedSettingsTest | testClickFeedSettings | - | added:final-state |
| ShareDialogTest | testShareDialogDisplayed | 66 | added:final-state |
| BenchErrorPathsTest | testN1InvalidUrl | 80 | exact;ours |
| BenchErrorPathsTest | testN1InvalidUrl | 81 | exact;ours |
| BenchErrorPathsTest | testN2Feed404 | 94 | exact;ours |
| BenchErrorPathsTest | testN2Feed404 | 95 | exact;ours |
| BenchErrorPathsTest | testN2Feed404 | 96 | exact;ours |
| BenchErrorPathsTest | testN3FailedDownloadReason | 125 | exact;ours |
| BenchErrorPathsTest | testN4SearchNoResults | 142 | exact;ours |

*Table A3. Non-exact PARITY rows.*
