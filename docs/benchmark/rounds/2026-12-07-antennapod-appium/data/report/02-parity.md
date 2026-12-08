## Rows by status prefix

Rows of PARITY.tsv by status prefix; the last three columns count the rows that have a step in that tool's port.

| status | rows | Fahis port rows | Maestro port rows | Appium port rows |
|---|---|---|---|---|
| exact | 20 | 20 | 20 | 20 |
| exact;ours | 7 | 7 | 7 | 7 |
| added | 7 | 7 | 7 | 7 |
| blackbox | 16 | 16 | 16 | 16 |
| not-portable | 1 | 1 | 1 | 1 |
| all | 51 | 51 | 51 | 51 |

## Rows whose status is not `exact`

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

## Appium rows by appium_status prefix

| appium_status | rows |
|---|---|
| exact | 28 |
| added | 7 |
| blackbox | 16 |
| all | 51 |

## Rows whose appium_status is not `exact`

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
