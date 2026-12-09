## The seven breaks and the verdict of each of the 3 repetitions (the file's verdict words, in file order)

Each break runs its target scenario 3 times per tool, locale en, on a patched APK of the same commit (patched APK sha256, first 12, from BUILDS.tsv). B1-B3 are the focus breaks.

| break | what changed | focus break | target | APK | Espresso | Fahis | Appium | Maestro |
|---|---|---|---|---|---|---|---|---|
| B1 | wrong initial focus on Home (focus starts on the second row) | focus | S01 | 97e71fff97db | caught, caught, caught | caught, caught, caught | caught, caught, caught | caught, caught, caught |
| B2 | focus not restored after BACK from details (Home re-selects the first card) | focus | S04 | 075132929d4a | caught, caught, caught | caught, caught, caught | caught, caught, caught | caught, caught, caught |
| B3 | DPAD RIGHT on a row skips one card | focus | S02 | cfe405f0398c | caught, caught, caught | caught, caught, caught | caught, caught, caught | caught, caught, caught |
| B4 | the details action button's English string changed by one letter | - | S03 | 4c2a7b997046 | n/a-resource-bound, n/a-resource-bound, n/a-resource-bound | caught, caught, caught | caught, caught, caught | caught, caught, caught |
| B5 | a resource id used by S05/S07 renamed | - | S05 | 8da6df19b76a | caught, caught, caught | caught, caught, caught | caught, caught, caught | caught, caught, caught |
| B6 | search results delayed 15 s (past every declared wait) | - | S06 | cbd13a2045c4 | caught, caught, caught | fail-other, fail-other, fail-other | caught, caught, caught | caught, caught, caught |
| B7 | a crash on SELECT of a movie card | - | S03 | 0eedcf9794fb | caught, caught, caught | caught, caught, caught | caught, caught, caught | caught, caught, caught |

## Per tool (21 runs each on the breaks)

| tool | runs | caught | fail-other | n/a-resource-bound | median time_to_report_s over caught | msg_step / msg_expected / msg_actual / msg_screenshot summed over caught | msg_crash on B7 (of 3) | crashed_or_hung | recovery PASS/total |
|---|---|---|---|---|---|---|---|---|---|
| Espresso | 21 | 18 | 0 | 3 | 12.35 | 18 / 15 / 15 / 0 | 3 | 0 | 7/7 |
| Fahis | 21 | 18 | 3 | 0 | 12.60 | 18 / 18 / 18 / 18 | 3 | 0 | 7/7 |
| Appium | 21 | 21 | 0 | 0 | 14.40 | 21 / 3 / 3 / 0 | 0 | 0 | 7/7 |
| Maestro | 21 | 21 | 0 | 0 | 21.80 | 21 / 21 / 0 / 21 | 0 | 0 | 7/7 |

time_to_report_s is the tool command's own time to its failure report (fixture excluded). Recovery: after each break's runs the unbroken APK pair is put back and S01 runs once; PASS means the tool works again (one row per break, 7 per tool).

## Summary per tool (84 judged runs = 7 breaks x 3 repetitions x 4 tools)

| tool | caught | missed (false-pass) | false alarm | not judgeable (by word) | other verdict words | median time to report s (caught) | recovery |
|---|---|---|---|---|---|---|---|
| Espresso | 18 | 0 | 0 | n/a-resource-bound 3 | 0 | 12.35 | 7/7 |
| Fahis | 18 | 0 | 0 | fail-other 3 | 0 | 12.60 | 7/7 |
| Appium | 21 | 0 | 0 | 0 | 0 | 14.40 | 7/7 |
| Maestro | 21 | 0 | 0 | 0 | 0 | 21.80 | 7/7 |

## Focus breaks only (B1-B3): 9 runs per tool

| tool | runs | caught | other verdict words | median time to report s (caught) |
|---|---|---|---|---|
| Espresso | 9 | 9 | 0 | 8.40 |
| Fahis | 9 | 9 | 0 | 11.70 |
| Appium | 9 | 9 | 0 | 10.70 |
| Maestro | 9 | 9 | 0 | 21.30 |
