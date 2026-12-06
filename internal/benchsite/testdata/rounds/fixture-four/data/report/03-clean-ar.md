## Overall per tool, raw (all 22 methods)

| tool | n | pass | fail | infra | flaky | total_med | total_p95 | tool_med | tool_p95 | load1_med | rss_mb_med | host_cpu_s_med | adb_cpu_s_med | dev_cpu_s_med | artifact_kb_med |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| espresso | 220 | 170 | 50 | 0 | 0 (attempt FAILs 50) | 2.1 | 16.6 | 2.1 | 16.5 | 2.5 | 9.9 | 0.00 | 0.00 | 2.45 | 4 |
| fahis | 220 | 220 | 0 | 0 | 0 (attempt FAILs 0) | 6.6 | 24.3 | 5.0 | 22.5 | 2.5 | 28.2 | 0.36 | 0.02 | 5.64 | 12 |
| maestro | 220 | 210 | 10 | 0 | 0 (attempt FAILs 10) | 14.3 | 44.3 | 12.3 | 42.4 | 2.5 | 388.4 | 7.08 | 0.06 | 8.54 | 92 |
| appium | 220 | 219 | 10 | 0 | 0 (attempt FAILs 10) | 14.3 | 44.3 | 12.3 | 42.4 | 2.5 | 388.4 | 7.08 | 0.06 | 8.54 | 92 |

## Overall per tool, by-design subset (the methods no tool has in BY_DESIGN.tsv)

| tool | n | pass | fail | infra | flaky | total_med | total_p95 | tool_med | tool_p95 | load1_med | rss_mb_med | host_cpu_s_med | adb_cpu_s_med | dev_cpu_s_med | artifact_kb_med |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| espresso | 170 | 170 | 0 | 0 | 0 (attempt FAILs 0) | 2.1 | 16.6 | 2.1 | 16.5 | 2.4 | 9.9 | 0.00 | 0.00 | 2.45 | 4 |
| fahis | 170 | 170 | 0 | 0 | 0 (attempt FAILs 0) | 6.2 | 45.3 | 4.4 | 43.2 | 2.5 | 28.2 | 0.36 | 0.02 | 5.60 | 12 |
| maestro | 170 | 170 | 0 | 0 | 0 (attempt FAILs 0) | 14.1 | 89.7 | 12.2 | 87.8 | 2.5 | 388.9 | 7.11 | 0.06 | 8.47 | 92 |

## Ratios of the overall total_med (from the rounded table values above)

| set | Fahis / Espresso | Maestro / Fahis |
|---|---|---|
| raw | 3.14 | 2.17 |
| by-design subset | 2.95 | 2.27 |

## Median total_s per method (PASS attempts; `-` = no PASS)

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

## FAIL attempts by tool and failing step (every attempt in the file)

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
