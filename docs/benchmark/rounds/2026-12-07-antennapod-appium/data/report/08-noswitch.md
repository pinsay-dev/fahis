Supplementary, apart from the main tables. In the clean sets the four tools rotate, so Fahis and Appium nearly always find the other tool's UIA2 helper on the device: Fahis 0.1.4 pins versionCode 278, Appium installs 285. Before every Fahis attempt the harness removes a helper that is not Fahis's (outside timing: helper_before = none), and Fahis then installs its own inside its timed command; Appium replaces the helper inside its timed command. The no-switch set ran right after the clean sets: 3 iterations of the 22 methods in English, Fahis alone, then Appium alone.

## UIA2 helper found at attempt start (clean sets, both locales)

| tool | 278 | 285 | none | n |
|---|---|---|---|---|
| espresso | 4 | 436 | 0 | 440 |
| fahis | 5 | 0 | 435 | 440 |
| appium | 434 | 6 | 0 | 440 |
| maestro | 4 | 436 | 0 | 440 |

## Clean-en against no-switch (English, PASS attempts)

| tool | clean-en n | clean-en total_med | clean-en tool_med | no-switch n | no-switch total_med | no-switch tool_med | left out | cost of switching helpers, total_med | cost of switching helpers, tool_med |
|---|---|---|---|---|---|---|---|---|---|
| fahis | 220 | 6.8 | 5.0 | 65 | 6.6 | 5.0 | 1 | +0.2 | +0.0 |
| appium | 220 | 6.1 | 4.0 | 65 | 5.7 | 3.9 | 1 | +0.4 | +0.1 |
