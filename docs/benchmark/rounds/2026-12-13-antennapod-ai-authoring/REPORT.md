# AI test writing on AntennaPod: Fahis 0.1.7, Maestro 2.13.0, Appium 3.9.1 and Espresso, one agent and one model

Date: 2026-12-13.

One AI coding agent, Claude Code 2.1.337 with the model `claude-sonnet-5-5`, wrote the same 8 UI-test scenarios of the
open-source Android app AntennaPod (3.13.0-beta1, commit `08d5fba`) once for each tool, from a fresh start, in English
and in Arabic. A fifth run, `fahis-src`, is the Fahis run again with the app's source code added, read-only. After each
agent stopped, its tests were frozen and run by a gate. Every number below is copied from `data/ai/` (`arms.tsv` unless
another file is named). The counted runs ran from 2026-12-13 03:50:58 to 05:17:03 UTC. The people who run this
benchmark also make Fahis.

<div dir="rtl" lang="ar">

## ملخص بالعربية

- **ما الذي قُورن:** وكيل ذكاء اصطناعي واحد (Claude Code ‏2.1.337 بالنموذج `claude-sonnet-5-5`) كتب السيناريوهات الثمانية نفسها لتطبيق AntennaPod (الإصدار 3.13.0-beta1، الالتزام `08d5fba`) لكل أداة من بداية جديدة، بالإنجليزية وبالعربية: Fahis 0.1.7، وMaestro 2.13.0، وAppium 3.9.1 (مع مشغّل UiAutomator2 ‏8.7.3)، وEspresso. وتشغيل خامس `fahis-src` هو تشغيل Fahis نفسه مع الشيفرة المصدرية للتطبيق للقراءة فقط.
- **البوابة:** اجتازت الأدوات الخمس البوابة في السيناريوهات الثمانية كلها بالإنجليزية وبالعربية، 3 نجاحات متتالية لكل سيناريو ولكل لغة.
- **الرموز (الكل):** Fahis ‏3189571، وFahis مع المصدر 1825130، وMaestro ‏1145986، وAppium ‏1107802، وEspresso ‏3684174. ورموز الإدخال والإخراج دون الذاكرة المؤقتة: 15132 و11617 و10631 و12034 و22564.
- **زمن الكتابة:** 6.3 و3.5 و10.5 و4.9 و6.8 دقيقة.
- **تشغيلات الاختبار أثناء الكتابة:** 29 و16 و31 و22 و24؛ ودورات الإصلاح 4 و0 و5 و4 و4؛ والسيناريوهات التي نجحت من أول تشغيل 6 و8 و4 و4 و7 من 8.
- **أسطر شيفرة الاختبار:** 361 و365 و105 و124 و228.
- **الحلول الالتفافية:** Appium ‏3 (انتظار ثابت في مساعد التمرير يستخدمه S01 وS02 وS03)، والبقية 0.
- **النتيجة:** Fahis دون المصدر لم يتقدم على كل الأدوات في أي بُعد؛ تأخر في الرموز وأسطر الشيفرة، وفي الزمن وعدد التشغيلات أمام Appium، وفي النجاح من أول تشغيل أمام Espresso، وتعادل في دورات الإصلاح والبوابة. ومع المصدر كان الأسرع والأقل تشغيلات وبلا إصلاح ونجح في السيناريوهات الثمانية من أول تشغيل، لكنه بقي خلف Appium وMaestro في الرموز وخلف الجميع في أسطر الشيفرة.
- **ما لا يُثبته القياس:** تشغيل واحد لكل أداة، ونموذج واحد ووكيل واحد، وجهاز ومحاكٍ واحد، وتشغيلا Fahis دون لوحة مفاتيح Unicode الخاصة بـ Fahis، ومطورو Fahis هم من أجرى القياس.

</div>

## Summary

- **What was compared:** one AI agent writing UI tests for four tools, the same 8 scenarios in English and Arabic
  (`data/SCENARIOS.md`), the same seeded app data, the same prompt, the same caps: Fahis 0.1.7, Maestro 2.13.0,
  Appium 3.9.1 (UiAutomator2 driver 8.7.3) and Espresso. A fifth run, `fahis-src`, repeats the Fahis run with the app's
  source added read-only.
- **Gate:** every run's frozen suite passed all 8 scenarios in English and all 8 in Arabic, 3 PASS in a row each
  (`data/ai/gate.tsv`). No tool is ahead on the gate.
- **Tokens, all:** Fahis 3189571, Fahis + source 1825130, Maestro 1145986, Appium 1107802, Espresso 3684174.
  Input + output tokens (no cache): 15132, 11617, 10631, 12034, 22564.
- **Wall time (min):** 6.3, 3.5, 10.5, 4.9, 6.8.
- **Test runs while writing:** 29, 16, 31, 22, 24. Fix iterations: 4, 0, 5, 4, 4. Scenarios that passed on their first
  run: 6, 8, 4, 4, 7 of 8.
- **Lines of test code:** 361, 365, 105, 124, 228.
- **Workarounds:** Appium 3 (one fixed wait in its shared scroll helper, used by S01, S02 and S03), every other tool 0.
- **Reading:** black-box Fahis led every other tool on no dimension. It used more tokens than Appium and Maestro, wrote
  more lines than every other tool, took longer and needed more test runs than Appium, passed fewer scenarios on the first run than
  Espresso, and tied on fix iterations (with Appium and Espresso) and on the gate. With the source to search, Fahis was
  the fastest, needed the fewest test runs, no fix and passed all 8 on the first run, but still used more tokens than
  Appium and Maestro and wrote the most lines.
- **What this does not show:** one run per tool (no spread), one agent and one model, one emulator, the Fahis runs
  without Fahis's Unicode keyboard, and the fact that the authors make Fahis.

## Setup

**Agent.** Claude Code 2.1.337, model `claude-sonnet-5-5` for every run, no other model (`other_models` is `-` for
every tool), auto-update off. Each run is one `claude -p` session with the same prompt (in `data/profile.json`), caps of
120 minutes of wall time and 400 turns, and only these tools: Read, Write, Edit, Glob, Grep, TodoWrite, `./try.sh` (the
only counted way to run a test), `./dump.sh` (the screen), read-only `adb` commands, `mkdir`, `ls`, `cat`, WebFetch to
the tool's own docs domains, and the tool's own MCP server where it has one. Sub-agents were off. Every run started in a
fresh workspace with a clean HOME outside the owner's home (no personal skills, agents or settings), and a copied login
without its refresh token.

**What each run got.**

| Run | App access | MCP server (maker, licence) | Docs domains |
| --- | --- | --- | --- |
| `fahis` | black-box: the installed APK | `fahis` (`fahis mcp`, pinsay-dev, Apache-2.0) | github.com |
| `fahis-src` | black-box replay of the installed APK, plus the app's source at `08d5fba` read-only in `src/` (the same tree as the Espresso run) | `fahis` (`fahis mcp`, pinsay-dev, Apache-2.0) | github.com |
| `maestro` | black-box: the installed APK | `maestro` (`maestro mcp`, built into the Maestro CLI, mobile.dev) | docs.maestro.dev |
| `appium` | black-box: the installed APK | `appium` (appium-mcp 2.1.5, appium org, Apache-2.0) | appium.io, github.com |
| `espresso` | the app's source at `08d5fba` with its UI tests removed (fixture helpers kept), Gradle | none (Espresso has no official MCP server) | developer.android.com |

Espresso gets the source because Espresso tests are built into the app; the other tools test the built APK black-box.
The Espresso workspace is the app's repository root, so it keeps AntennaPod's own `AGENTS.md`, part of that source.
`fahis-src` gets the same source tree, read-only; its tests still run only through `fahis run`, nothing is built from
the source. Appium's MCP server bundles its own UiAutomator2 driver for exploring; the authored tests run on the pinned
Appium server.

**App and device.** AntennaPod 3.13.0-beta1 (`08d5fba`), the debug build, one tool-neutral data fixture seeded before
every test. Android emulator `fahis-oss-34` (API 34, arm64-v8a, google_apis_playstore), the same profile as the
2026-12-07 round (`data/profile.json`). Runs one at a time, in this order: appium, maestro, espresso, fahis, fahis-src.

**Gate.** After the agent stopped, its test files were frozen and each scenario ran per language until 3 PASS in a row
(at most 6 attempts; re-runs for infrastructure errors not counted). The sample scenario shown side by side is S03 (an
Arabic podcast), unedited, in `data/ai/sample/`; the full suites are in `data/ai/tests/`.

**Counting.** Tokens come from each session's own usage output (`data/ai/usage/<tool>.result.json`): `tokens_uncached`
is input plus output tokens, `tokens_cache` is cache read plus cache write, `tokens_total` is both. `attempts` counts
`./try.sh` runs while writing (`data/ai/attempts.tsv`), without infrastructure errors; `fix_iterations` counts a failed
attempt followed, for the same scenario and language, by an attempt on changed test files; `first_pass` counts the
scenarios whose first English attempt passed; `code_lines` counts non-blank, non-comment lines of the authored
files, helper files included.

## Results

| Tool | MCP | Wall min | Turns | Tool calls | MCP calls | Input + output tokens | Cache tokens | Tokens, all | Test runs | Failed | Fix iterations | First-run passes | Gate EN | Gate AR | Workarounds | Files | Helper files | Lines | Code lines |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Fahis | fahis | 6.3 | 59 | 58 | 6 | 15132 | 3174439 | 3189571 | 29 | 4 | 4 | 6 | 8 | 8 | 0 | 8 | 0 | 361 | 361 |
| Fahis + source | fahis | 3.5 | 46 | 45 | 6 | 11617 | 1813513 | 1825130 | 16 | 0 | 0 | 8 | 8 | 8 | 0 | 8 | 0 | 365 | 365 |
| Maestro | maestro | 10.5 | 39 | 38 | 0 | 10631 | 1135355 | 1145986 | 31 | 6 | 5 | 4 | 8 | 8 | 0 | 8 | 0 | 106 | 105 |
| Appium | appium | 4.9 | 54 | 53 | 0 | 12034 | 1095768 | 1107802 | 22 | 4 | 4 | 4 | 8 | 8 | 3 | 8 | 1 | 161 | 124 |
| Espresso | none | 6.8 | 71 | 70 | 0 | 22564 | 3661610 | 3684174 | 24 | 4 | 4 | 7 | 8 | 8 | 0 | 8 | 1 | 267 | 228 |

Input and output separately: Fahis 81 and 15051, Fahis + source 45 and 11572, Maestro 43 and 10588, Appium 39 and
11995, Espresso 64 and 22500. Cache read and write: Fahis 3105981 and 68458, Fahis + source 1745179 and 68334, Maestro
1100570 and 34785, Appium 1057886 and 37882, Espresso 3488089 and 173521. Agent runs: 1 for every tool except Espresso,
2 (the first was discarded, see Interruptions). Espresso also had 1 infrastructure attempt, not counted in its 24.

**Source reads** (`data/ai/source_reads.tsv`, `data/ai/07-ai-authoring.md`): `fahis-src` read 0 source files and made 5
searches in the source; Espresso read 2 files (`EspressoTestUtils.java`, `BenchFixtures.java`) and made 2 searches. The
counts include only the agent's Read calls and its Grep or Glob searches: `fahis-src` also ran 1 `grep -r` in `src/`
through the shell, and Espresso several, which are not counted (H6). `fahis-src` looked up string resource names in the
source; it read or searched the source, it did not ignore it.

**MCP use:** the Fahis runs made 6 MCP calls each, all for Fahis's docs (`get_docs`). The Appium and Maestro runs had
their MCP server connected but made 0 calls; they wrote from their tool notes, `./dump.sh` and `./try.sh` (H7).

### Where each tool leads

Per dimension, from the table (lower is better except first-run passes and the gate):

| Dimension | Best | Black-box Fahis against the best of the others |
| --- | --- | --- |
| Tokens, all | Appium 1107802 | Fahis 3189571: behind Appium and Maestro, ahead of Espresso |
| Input + output tokens | Maestro 10631 | Fahis 15132: behind Maestro and Appium, ahead of Espresso |
| Wall time | Fahis + source 3.5 min | Fahis 6.3 min: behind Appium (4.9), ahead of Espresso and Maestro |
| Test runs | Fahis + source 16 | Fahis 29: behind Appium (22) and Espresso (24), ahead of Maestro (31) |
| Fix iterations | Fahis + source 0 | Fahis 4: tied with Appium and Espresso, ahead of Maestro (5) |
| First-run passes | Fahis + source 8 of 8 | Fahis 6: behind Espresso (7), ahead of Appium and Maestro (4) |
| Gate, English and Arabic | every tool 8 of 8 | tied |
| Code lines | Maestro 105 | Fahis 361: behind every other tool |

Black-box Fahis leads every other tool on none of these. With the source, Fahis leads every other tool on wall time,
test runs, fix iterations and first-run passes, and still trails on tokens (behind Appium and Maestro) and code lines
(behind every other tool). Against black-box Fahis, the source helped on every dimension except the gate (tied) and
code lines (365 against 361), but it is one run each, so part of the gap can be chance.

## Workarounds

Counted only where a scenario needed it to pass: a fixed wait, a helper or driver restart, an unfinished scenario, or a
hand-written Arabic pattern that works around Arabic matching (`data/ai/workarounds.tsv`):

| Tool | Scenario | Kind | Where | What |
| --- | --- | --- | --- | --- |
| Appium | S01 | fixed wait | `conftest.py:58` | `time.sleep(0.4)` after each swipe in the shared `scroll_to_text` helper, which S01 scrolls with |
| Appium | S02 | fixed wait | `conftest.py:58` | the same helper, used by S02 |
| Appium | S03 | fixed wait | `conftest.py:58` | the same helper, used by S03 |

Not counted, for any tool: an English or Arabic alternative in one file that serves both languages (Maestro S04, S05,
S08; both Fahis runs S04, S05, S08), an optional stricter setting (Fahis `match: exact` for the title with a damma),
waits bounded by an element (Maestro `scrollUntilVisible` with a timeout, Fahis `wait` for a visible element), and
narrowing a check to avoid a false pass (S07 in every tool). A hand-written scroll is not a workaround in any tool:
Espresso's `AiUtil.scrollToText` (`AiUtil.java:62`, a swipe repeated until the text shows, because `swipeUp()` starts
over the bottom navigation bar) is the same kind of helper as Appium's `scroll_to_text`, whose only counted part is its
fixed sleep. Espresso's waits all poll for the element, with no fixed sleep.

## Interruptions

| Tool | Started (UTC) | Ended (UTC) | Cause | Action |
| --- | --- | --- | --- | --- |
| Espresso, first run | 2026-12-13 04:26:16 | 04:32:23 | Infrastructure: the device showed "Allow USB debugging?" for an adb key that was not the harness's own, and the instrumentation crashed `Not connected!`; the agent stopped with S02 and S04 to S08 unverified. The harness also judged every Espresso attempt PASS, because the seed step's own `OK (1 test)` was in the same log, so the run's feedback and its gate were false. | Discarded. The harness was fixed (the verdict comes from the scenario's own instrumentation output; every run uses the harness's adb key; a run stops while the prompt is on the device), the prompts were cancelled on the device, and Espresso ran again with the same model and caps. Its second run is the one in the table. |

No other run was stopped or repeated.

## Findings of this round

**Tool bugs:** none found in any of the five counted runs (each run's notes, final text and frozen suite were read).

**Harness conditions, disclosed:**

- **H1** (Espresso first run, discarded): the harness judged every Espresso attempt PASS (above). The pilots' Espresso
  gate was judged by the same broken rule; pilots are not counted.
- **H2** (Espresso first run, discarded): an adb server inside the run started with a fresh key, so the device asked to
  allow USB debugging and the instrumentation lost its connection. Which process started it is not known.
- **H3** (both Fahis runs): that USB debugging prompt stayed on the device in the background during both Fahis runs and
  their gates. Neither agent met it (no tool output named it) and both gates passed, so the runs stand; finished runs
  were not repeated, which would have picked between samples.
- **H4** (both Fahis runs): the run's clean HOME had no copy of Fahis's Unicode keyboard, which a normal install caches,
  so Fahis wrote its tests without it. Black-box Fahis typed Arabic with the default input and passed; `fahis-src` chose
  `inputMode: set_text`. The gates ran with the keyboard. The next round should give the Fahis runs the keyboard.
- **H5:** no run could start shell loops (only the listed commands were allowed); the Maestro and Fahis agents said a
  batch loop was refused. The same limit held for every tool.
- **H6:** the source-read counts include only Read calls and Grep or Glob searches, not greps run through the shell.
- **H7:** the Appium and Maestro runs made 0 MCP calls although their servers were connected. Measured, not a harness
  fault.
- **H8:** the gate left its temporary copies of the frozen tests behind; they were deleted after the round.

## What this does not show

- One run per tool: there is no spread, and a second run of any tool could order the bars differently.
- One agent and one model. Another agent or model may favour other tools.
- One app, one emulator image, one host.
- The Fahis runs lacked Fahis's Unicode keyboard while writing (H4).
- Espresso and `fahis-src` had the source; the other runs did not. The Espresso first run was discarded and run again
  (Interruptions).
- Readability of the tests is not scored: compare the S03 samples in `data/ai/sample/` yourself.
- The people who run this benchmark also make Fahis.

## Data

- `data/ai/arms.tsv`: one row per tool, every number above; `data/ai/07-ai-authoring.md`: the same as a table, plus the
  source reads.
- `data/ai/attempts.tsv`: every `./try.sh` run while writing; `data/ai/gate.tsv`: the gate per scenario and language.
- `data/ai/workarounds.tsv`, `data/ai/interruptions.tsv`, `data/ai/source_reads.tsv`.
- `data/ai/usage/`: each session's own result with its usage (the runs' folder path shortened to `<round>/` and the
  agent's scratchpad path to `<scratchpad>`, nothing else changed); `data/ai/tests/`: every authored suite as frozen;
  `data/ai/sample/`: S03 per tool, unedited.
- `data/SCENARIOS.md`: the scenarios every run got; `data/profile.json`: host, emulator, agent settings, prompt, caps,
  allowed tools and the MCP server of each tool.
