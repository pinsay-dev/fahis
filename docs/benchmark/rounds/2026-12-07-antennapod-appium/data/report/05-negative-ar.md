## Per tool (all four methods)

| tool | n | pass | fail | infra | total_med |
|---|---|---|---|---|---|
| espresso | 40 | 39 | 1 | 0 | 2.1 |
| fahis | 40 | 40 | 0 | 0 | 7.0 |
| appium | 40 | 40 | 0 | 0 | 5.2 |
| maestro | 40 | 40 | 0 | 0 | 14.0 |

## Per method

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

## FAIL rows

| tool | method | iter | fail_step | fail_msg |
|---|---|---|---|---|
| espresso | BenchErrorPathsTest#testN2Feed404 | 3 | testN2Feed404 | androidx.test.espresso.base.RootViewPicker$RootViewWithoutFocusException: Waited for the root of the view hierarchy to have window focus and not request layout for 10 seconds. If you specified a non default root matcher, it may be picking a root that never takes focus. Root: |
