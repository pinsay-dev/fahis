## Overall per tool, raw (all 22 methods)

| tool | n | pass | fail | infra | flaky | total_med | total_p95 | tool_med | tool_p95 | load1_med | rss_mb_med | host_cpu_s_med | adb_cpu_s_med | dev_cpu_s_med | artifact_kb_med |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| espresso | 220 | 220 | 0 | 0 | 0 (attempt FAILs 0) | 2.4 | 6.6 | 2.3 | 6.5 | 4.8 | 9.9 | 0.00 | 0.00 | 2.55 | 4 |
| fahis | 220 | 220 | 0 | 0 | 0 (attempt FAILs 0) | 6.8 | 26.6 | 5.0 | 24.5 | 5.0 | 28.1 | 0.44 | 0.03 | 6.47 | 12 |
| appium | 220 | 220 | 0 | 0 | 0 (attempt FAILs 0) | 6.1 | 21.9 | 4.0 | 19.6 | 4.8 | 35.9 | 0.15 | 0.05 | 5.18 | 48 |
| maestro | 220 | 220 | 0 | 0 | 0 (attempt FAILs 0) | 14.8 | 48.8 | 12.8 | 46.8 | 5.0 | 396.9 | 7.13 | 0.07 | 8.73 | 96 |

## Overall per tool, by-design subset (the methods no tool has in BY_DESIGN.tsv)

| tool | n | pass | fail | infra | flaky | total_med | total_p95 | tool_med | tool_p95 | load1_med | rss_mb_med | host_cpu_s_med | adb_cpu_s_med | dev_cpu_s_med | artifact_kb_med |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| espresso | 220 | 220 | 0 | 0 | 0 (attempt FAILs 0) | 2.4 | 6.6 | 2.3 | 6.5 | 4.8 | 9.9 | 0.00 | 0.00 | 2.55 | 4 |
| fahis | 220 | 220 | 0 | 0 | 0 (attempt FAILs 0) | 6.8 | 26.6 | 5.0 | 24.5 | 5.0 | 28.1 | 0.44 | 0.03 | 6.47 | 12 |
| appium | 220 | 220 | 0 | 0 | 0 (attempt FAILs 0) | 6.1 | 21.9 | 4.0 | 19.6 | 4.8 | 35.9 | 0.15 | 0.05 | 5.18 | 48 |
| maestro | 220 | 220 | 0 | 0 | 0 (attempt FAILs 0) | 14.8 | 48.8 | 12.8 | 46.8 | 5.0 | 396.9 | 7.13 | 0.07 | 8.73 | 96 |

## Ratios of the overall total_med (from the rounded table values above)

| set | Fahis / Espresso | Maestro / Fahis | Appium / Espresso | Appium / Fahis |
|---|---|---|---|---|
| raw | 2.83 | 2.18 | 2.54 | 0.90 |
| by-design subset | 2.83 | 2.18 | 2.54 | 0.90 |

## Median total_s per method (PASS attempts; `-` = no PASS)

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

## Appium server process (every Appium row of this locale)

| n | server_rss_mb_med | server_rss_mb_max | server_cpu_s_med | client_rss_mb_med | client_plus_server_rss_mb_med |
|---|---|---|---|---|---|
| 220 | 130.0 | 180.0 | 0.10 | 35.9 | 166.1 |

Appium runs as a client (pytest, the rss_mb column above) and a server (node, started once per batch); the server's RSS is read at the end of each attempt and its CPU is the delta over the attempt.

## FAIL attempts by tool and failing step (every attempt in the file)

none

Rows with load_gate=timeout: espresso 0, fahis 0, appium 0, maestro 0
INFRA rows (every tool): 0

## Control tools against the measured round 2026-12-04-antennapod

| tool | measured total_med | measured total_p95 | this round total_med | this round - measured | within the measured total_p95 |
|---|---|---|---|---|---|
| espresso | 2.4 | 6.4 | 2.4 | +0.0 | yes |
| fahis | 6.7 | 26.7 | 6.8 | +0.1 | yes |
| maestro | 14.6 | 49.4 | 14.8 | +0.2 | yes |

## Cut partial runs (not counted)

Partial clean runs stopped by the preflight's power-source check (the Mac on battery); their folders were moved aside before the restart and are never counted.

| file | rows | first started_at | last started_at | kinds | tools |
|---|---|---|---|---|---|
| clean-cut-1623.runs.tsv | 88 | 2026-12-07T12:58:33Z | 2026-12-07T13:14:33Z | clean-en | appium, espresso, fahis, maestro |
| clean-cut-1736.runs.tsv | 264 | 2026-12-07T13:25:33Z | 2026-12-07T14:13:51Z | clean-en | appium, espresso, fahis, maestro |
