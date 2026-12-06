## Overall per tool, raw (all 22 methods)

| tool | n | pass | fail | infra | flaky | total_med | total_p95 | tool_med | tool_p95 | load1_med | rss_mb_med | host_cpu_s_med | adb_cpu_s_med | dev_cpu_s_med | artifact_kb_med |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| espresso | 220 | 220 | 0 | 0 | 0 (attempt FAILs 0) | 2.4 | 6.4 | 2.3 | 6.3 | 3.3 | 9.9 | 0.00 | 0.00 | 2.58 | 4 |
| fahis | 220 | 220 | 0 | 0 | 0 (attempt FAILs 0) | 6.7 | 26.7 | 4.9 | 24.7 | 3.5 | 28.2 | 0.36 | 0.03 | 5.69 | 12 |
| maestro | 220 | 218 | 2 | 0 | 2 (attempt FAILs 2) | 14.6 | 49.4 | 12.6 | 47.3 | 3.5 | 403.0 | 7.11 | 0.07 | 8.64 | 96 |
| appium | 220 | 219 | 2 | 0 | 2 (attempt FAILs 2) | 14.6 | 49.4 | 12.6 | 47.3 | 3.5 | 403.0 | 7.11 | 0.07 | 8.64 | 96 |

## Overall per tool, by-design subset (the methods no tool has in BY_DESIGN.tsv)

| tool | n | pass | fail | infra | flaky | total_med | total_p95 | tool_med | tool_p95 | load1_med | rss_mb_med | host_cpu_s_med | adb_cpu_s_med | dev_cpu_s_med | artifact_kb_med |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| espresso | 220 | 220 | 0 | 0 | 0 (attempt FAILs 0) | 2.4 | 6.4 | 2.3 | 6.3 | 3.3 | 9.9 | 0.00 | 0.00 | 2.58 | 4 |
| fahis | 220 | 220 | 0 | 0 | 0 (attempt FAILs 0) | 6.7 | 26.7 | 4.9 | 24.7 | 3.5 | 28.2 | 0.36 | 0.03 | 5.69 | 12 |
| maestro | 220 | 218 | 2 | 0 | 2 (attempt FAILs 2) | 14.6 | 49.4 | 12.6 | 47.3 | 3.5 | 403.0 | 7.11 | 0.07 | 8.64 | 96 |

## Ratios of the overall total_med (from the rounded table values above)

| set | Fahis / Espresso | Maestro / Fahis |
|---|---|---|
| raw | 2.79 | 2.18 |
| by-design subset | 2.79 | 2.18 |

## Median total_s per method (PASS attempts; `-` = no PASS)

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

## FAIL attempts by tool and failing step (every attempt in the file)

| tool | fail_step | fail_msg (first 100 chars) | attempts |
|---|---|---|---|
| maestro | maestro | exit 1:  Maestro Android driver did not start up in time on emulator [ emulator-5582 ] (driver port  | 1 |
| maestro | maestro | exit 1: Running on fahis-oss-34  > Flow testLicenses  ==== Debug output (logs & screenshots) ====  / | 1 |

Rows with load_gate=timeout: espresso 0, fahis 0, maestro 0
INFRA rows (every tool): 0
