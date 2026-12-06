Supplementary. Fahis main 8bb1939 (version string `fahis 0.0.0-dev (darwin/arm64, go1.27.4)`, binary sha256 170272735288a5920c86dd7f357bc20388c48f5da3866a16c2f61b18416bb609) against the counted Fahis 0.1.4 rows of the same methods (seconds are medians over PASS attempts).

| method | locale | 0.1.4 n | 0.1.4 pass | 0.1.4 total_med | 0.1.4 tool_med | main n | main pass | main total_med | main tool_med |
|---|---|---|---|---|---|---|---|---|---|
| BottomNavigationTest#testClickBottomNavigation | ar | 10 | 10 | 19.6 | 17.6 | 10 | 10 | 20.0 | 18.0 |
| DownloadLogTest#testNonExistingFeed | ar | 10 | 10 | 5.5 | 3.7 | 10 | 10 | 5.8 | 3.8 |
| DownloadLogTest#testNonExistingMedia | ar | 10 | 10 | 5.5 | 3.7 | 10 | 10 | 5.8 | 3.8 |
| BottomNavigationTest#testClickBottomNavigation | en | 10 | 10 | 19.7 | 17.6 | 10 | 10 | 19.8 | 17.7 |
| DownloadLogTest#testNonExistingFeed | en | 10 | 10 | 5.5 | 3.7 | 10 | 10 | 5.7 | 3.8 |
| DownloadLogTest#testNonExistingMedia | en | 10 | 10 | 5.7 | 3.7 | 10 | 10 | 5.8 | 3.8 |

## F7 message check

> `f7/testNonExistingFeed-exists.fahis.yaml`: `DownloadLogTest#testNonExistingFeed` with the last step as `exists` + `state: {visible: false}` on the Open feed button, which is gone from the tree. The step fails on both binaries; the reason differs.
>
> - Fahis 0.1.4: `ASSERTION_FAILED assertion not satisfied: mismatch`
> - Fahis main 8bb1939: `ASSERTION_FAILED assertion not satisfied: not_found`
>
> Expected values confirmed: 0.1.4 reports `mismatch`, 8bb1939 reports `not_found`.
