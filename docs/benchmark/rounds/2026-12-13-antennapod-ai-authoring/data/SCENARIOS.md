# AntennaPod: the scenarios to automate (AI-authoring round)

This file is given, unchanged, to the AI agent of every tool. It says what to test, never how.

## The app and the device
- App: AntennaPod 3.13.0-beta1 (debug build, package `de.danoeh.antennapod.debug`), already installed.
- Device: Android emulator `emulator-5582` (API 34). Use no other device.
- Before every test attempt, `./try.sh` resets the app and loads the **same data**: seven podcasts (below), bottom
  navigation on, the app on its Home screen, and the app language set to the attempt's language (English or Arabic).
  Your test starts from that state; it may launch or bring the app to the front itself.
- Run tests only with `./try.sh <scenario> <en|ar>` (see TOOL.md). It is the only way an attempt counts.

## The data loaded before every attempt
| Podcast title | Author | Episodes (titles, in list order) |
|---|---|---|
| Title 0 … Title 4 (five podcasts) | author 0 … author 4 | `Feed N: Item 1` … `Feed N: Item 10` (N = podcast number + 1) |
| بُودكاست الأخبار | إذاعة الصباح | الحلقة ١ · الحلقة ٢ · الحلقة ٣ |
| مقابلات تقنية | أحمد المهندس | حلقة: الذكاء الاصطناعي · حلقة: الأمن · حلقة: السحابة |

The Arabic titles are written exactly as above (the first has a damma on its first letter, the digits are
Arabic-Indic). The queue is empty. The app's own texts (screen titles, buttons, empty states) are in the
attempt's language.

## Scenarios
Each scenario must pass in **English** and in **Arabic** (the same test, or one per language, as your tool works best).
A test checks what a user sees; checking that something is visible is enough unless the scenario says more.

| ID | Scenario |
|---|---|
| S01 | Subscriptions list: open Subscriptions. All seven podcast titles are shown (scroll if needed), including both Arabic titles. |
| S02 | Podcast episodes and scrolling: from Subscriptions open `Title 1`. Its episode list shows `Feed 2: Item 1`; scroll down until `Feed 2: Item 10` is shown. |
| S03 | Arabic podcast: from Subscriptions open `بُودكاست الأخبار`. Its author `إذاعة الصباح` and the episode `الحلقة ١` are shown. |
| S04 | Bottom navigation: using the bottom navigation bar, open Queue, then Inbox, then Subscriptions, then Home. After each tap, that screen's title is shown. |
| S05 | Empty queue: open Queue. The app's empty-queue message is shown (its title text in the attempt's language). |
| S06 | Search, Latin text: open the app's search, type `Item 3`. The results include the episode `Feed 1: Item 3`. |
| S07 | Search, Arabic text: open the app's search, type `الحلقة ٢`. The results include the episode `الحلقة ٢`. |
| S08 | Search, no results: open the app's search, type `zzqx`. No episode and no podcast is listed; the app's "Search online" button is shown (its text in the attempt's language). |

## Rules
- Write the tests for your tool only, in the folder TOOL.md names. Do not copy tests from anywhere else.
- When all eight scenarios pass in both languages (or you cannot get further), write `NOTES.md`: one line per
  scenario with anything unusual you had to do (for example a hand-written pattern for Arabic text, a fixed wait,
  restarting a helper, a scenario you could not finish and why). Then stop.
- After you stop, a harness re-runs every scenario three times in a row in each language. Only that counts as passing.
