Verdict of each of the 3 repetitions, in file order (the file's verdict words).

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

## Per tool (24 runs each: 8 breaks x 3 repetitions)

| tool | runs | caught | false-pass | false-alarm | ok-pass | n/a-resource-bound | ttr_tool_s_med | ttr_total_s_med | clarity step/expected/actual/screenshot over reported failures | clarity over caught only | crashed_or_hung | recovery passes | median recovery time_to_report_s |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| Espresso | 24 | 15 | 0 | 0 | 0 | 9 | 1.5 | 1.6 | 15/12/15/0 | 15/12/15/0 | 0 | 8/8 | 6.6 |
| Fahis | 24 | 21 | 0 | 0 | 3 | 0 | 11.9 | 13.7 | 21/21/21/21 | 21/21/21/21 | 0 | 8/8 | 8.9 |
| Appium | 24 | 21 | 0 | 3 | 0 | 0 | 12.3 | 14.3 | 24/0/0/0 | 21/0/0/0 | 0 | 8/8 | 9.1 |
| Maestro | 24 | 21 | 0 | 3 | 0 | 0 | 16.6 | 18.4 | 24/24/0/24 | 21/21/0/21 | 0 | 8/8 | 12.8 |

ttr_tool_s: tool command only (Fahis/Appium/Maestro without the fixture, Espresso with its own setup); ttr_total_s: whole attempt, the scope of the summaries; recovery: from the start of installing the unbroken APK.

Reported failures = runs whose result is FAIL (caught plus false alarms); Appium's and Maestro's 3 B5 false alarms carry a message too, so their clarity sums are over 24 runs, not 21.
