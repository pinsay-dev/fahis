## Focus checks: how each tool makes the check (lines of code in brackets)

`native` = a built-in focus assertion or wait of the tool; `workaround:<name>` = named code the suite adds; `cannot` = the tool cannot make the check.

| check_id | Espresso | Fahis | Appium | Maestro |
|---|---|---|---|---|
| S01.3 | workaround:host-composeview-focus (1) | workaround:within_bounds-focused-card (16) | workaround:focused-attribute (1) | native (10) |
| S02.1 | workaround:host-composeview-focus (1) | workaround:within_bounds-focused-card (16) | workaround:focused-attribute (1) | native (10) |
| S02.2 | workaround:host-composeview-focus (1) | workaround:within_bounds-focused-card (16) | workaround:focused-attribute (1) | native (10) |
| S02.3 | workaround:host-composeview-focus (1) | workaround:within_bounds-focused-card (16) | workaround:focused-attribute (1) | native (10) |
| S02.4 | workaround:host-composeview-focus (1) | workaround:within_bounds-focused-card (16) | workaround:focused-attribute (1) | native (10) |
| S02.5 | workaround:host-composeview-focus (1) | workaround:within_bounds-focused-card (16) | workaround:focused-attribute (1) | native (10) |
| S02.6 | workaround:host-composeview-focus (1) | workaround:within_bounds-focused-card (16) | workaround:focused-attribute (1) | native (10) |
| S02.7 | workaround:host-composeview-focus (1) | workaround:within_bounds-focused-card (15) | workaround:focused-attribute (1) | native (10) |
| S03.1 | workaround:host-composeview-focus (1) | workaround:within_bounds-focused-card (16) | workaround:focused-attribute (1) | native (10) |
| S03.5 | native (7) | workaround:within_bounds-focused-card (15) | workaround:focused-attribute (2) | native (10) |
| S04.4 | workaround:host-composeview-focus (1) | workaround:within_bounds-focused-card (16) | workaround:focused-attribute (1) | native (10) |
| S05.4 | native (4) | native (11) | native (3) | native (10) |
| S06.1 | native (1) | native (7) | workaround:focused-attribute (1) | cannot (5) |
| S06.4 | workaround:host-composeview-focus (1) | workaround:within_bounds-focused-card (16) | workaround:focused-attribute (1) | native (10) |
| S09.6 | workaround:host-composeview-focus (1) | workaround:within_bounds-focused-card (16) | workaround:focused-attribute (1) | native (10) |
| S10.1 | native (2) | workaround:within_bounds-focused-card (12) | workaround:focused-attribute (2) | native (7) |
| S10.3 | native (1) | workaround:within_bounds-focused-card (12) | workaround:focused-attribute (1) | native (7) |
| S10.4 | native (1) | workaround:within_bounds-focused-card (12) | workaround:focused-attribute (1) | native (7) |
| S10.6 | native (1) | workaround:within_bounds-focused-card (12) | workaround:focused-attribute (1) | native (7) |
| S10.8 | native (1) | workaround:within_bounds-focused-card (12) | workaround:focused-attribute (1) | native (7) |

## Per tool: focus checks by kind of support

| tool | focus checks | native | workaround | cannot | sum of loc_lines |
|---|---|---|---|---|---|
| Espresso | 20 | 8 | 12 | 0 | 30 |
| Fahis | 20 | 2 | 18 | 0 | 284 |
| Appium | 20 | 1 | 19 | 0 | 24 |
| Maestro | 20 | 19 | 0 | 1 | 180 |

## Clean-run result of each focus check (attempts in which the check passed / attempts)

`passed` = the attempt PASSed, or it failed at a later check of the scenario; `failed` = it failed at this check; `not reached` = it failed at an earlier check; `unknown` = its fail_check is `?` (listed in the table of non-PASS attempts). Cells with a count other than passed show it. `cannot` = the tool cannot make this check (the table above), so its attempts are not counted as passed.

| check_id | Espresso en | Espresso ar | Fahis en | Fahis ar | Appium en | Appium ar | Maestro en | Maestro ar |
|---|---|---|---|---|---|---|---|---|
| S01.3 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S02.1 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S02.2 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S02.3 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S02.4 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S02.5 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S02.6 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S02.7 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S03.1 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S03.5 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S04.4 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S05.4 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S06.1 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | cannot | cannot |
| S06.4 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 9/10 (1 unknown) |
| S09.6 | 10/10 | 10/10 | 5/10 (5 not reached) | 5/10 (5 not reached) | 4/10 (6 not reached) | 4/10 (6 not reached) | 10/10 | 10/10 |
| S10.1 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S10.3 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S10.4 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S10.6 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
| S10.8 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 | 10/10 |
