## Overall per tool, raw (all 22 methods)

| tool | n | pass | fail | infra | flaky | total_med | total_p95 | tool_med | tool_p95 | load1_med | rss_mb_med | host_cpu_s_med | adb_cpu_s_med | dev_cpu_s_med | artifact_kb_med |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| espresso | 220 | 170 | 50 | 0 | 0 (attempt FAILs 50) | 2.1 | 16.6 | 2.1 | 16.6 | 3.8 | 9.9 | 0.00 | 0.00 | 2.49 | 4 |
| fahis | 220 | 220 | 0 | 0 | 0 (attempt FAILs 0) | 6.8 | 24.6 | 5.0 | 22.5 | 3.8 | 28.2 | 0.43 | 0.03 | 6.54 | 12 |
| appium | 220 | 210 | 10 | 0 | 0 (attempt FAILs 10) | 5.9 | 14.4 | 3.9 | 12.1 | 3.9 | 36.0 | 0.15 | 0.05 | 5.10 | 48 |
| maestro | 220 | 210 | 10 | 0 | 0 (attempt FAILs 10) | 14.6 | 43.7 | 12.6 | 41.8 | 4.0 | 383.1 | 7.06 | 0.07 | 8.76 | 92 |

## Overall per tool, by-design subset (the methods no tool has in BY_DESIGN.tsv)

| tool | n | pass | fail | infra | flaky | total_med | total_p95 | tool_med | tool_p95 | load1_med | rss_mb_med | host_cpu_s_med | adb_cpu_s_med | dev_cpu_s_med | artifact_kb_med |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| espresso | 170 | 170 | 0 | 0 | 0 (attempt FAILs 0) | 2.1 | 16.6 | 2.1 | 16.6 | 3.8 | 9.9 | 0.00 | 0.00 | 2.49 | 4 |
| fahis | 170 | 170 | 0 | 0 | 0 (attempt FAILs 0) | 6.5 | 45.5 | 4.7 | 43.4 | 3.9 | 28.2 | 0.43 | 0.03 | 6.51 | 12 |
| appium | 170 | 170 | 0 | 0 | 0 (attempt FAILs 0) | 5.5 | 30.6 | 3.6 | 28.5 | 3.9 | 36.0 | 0.15 | 0.04 | 5.10 | 44 |
| maestro | 170 | 170 | 0 | 0 | 0 (attempt FAILs 0) | 14.3 | 90.0 | 12.4 | 87.9 | 4.0 | 386.1 | 7.16 | 0.07 | 8.68 | 92 |

## Ratios of the overall total_med (from the rounded table values above)

| set | Fahis / Espresso | Maestro / Fahis | Appium / Espresso | Appium / Fahis |
|---|---|---|---|---|
| raw | 3.24 | 2.15 | 2.81 | 0.87 |
| by-design subset | 3.10 | 2.20 | 2.62 | 0.85 |

## Median total_s per method (PASS attempts; `-` = no PASS)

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

## Appium server process (every Appium row of this locale)

| n | server_rss_mb_med | server_rss_mb_max | server_cpu_s_med | client_rss_mb_med | client_plus_server_rss_mb_med |
|---|---|---|---|---|---|
| 220 | 146.8 | 164.4 | 0.10 | 36.0 | 183.0 |

Appium runs as a client (pytest, the rss_mb column above) and a server (node, started once per batch); the server's RSS is read at the end of each attempt and its CPU is the delta over the attempt.

## FAIL attempts by tool and failing step (every attempt in the file)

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

## Control tools against the measured round 2026-12-04-antennapod

| tool | measured total_med | measured total_p95 | this round total_med | this round - measured | within the measured total_p95 |
|---|---|---|---|---|---|
| espresso | 2.1 | 16.6 | 2.1 | +0.0 | yes |
| fahis | 6.6 | 24.3 | 6.8 | +0.2 | yes |
| maestro | 14.3 | 44.3 | 14.6 | +0.3 | yes |
