Authoring cost of each suite. Runs, wall minutes, tokens and models come from the recorded agent runs of each suite task (resumed runs count as runs). **Wall minutes include the suite's own device proof runs** (3 x 10 scenarios x 2 locales). Tokens: input + output; cache tokens (read + write) apart. A one-run edit of the parity table (under one minute) is not in the rows.

| work | tool | runs | wall minutes | tokens (input + output) | cache tokens (read + write) | model | suite size (non-blank lines) |
|---|---|---|---|---|---|---|---|
| Fahis suite (+ its PARITY/FOCUS columns) | Fahis | 2 | 78.8 | 102599 | 21225559 | claude-sonnet-5-5 | 1020 (+ 832 in the .ar files) |
| Espresso suite (+ Compose UI testing API) | Espresso | 1 | 31.6 | 64602 | 9001405 | claude-sonnet-5-5 | 390 |
| Appium suite | Appium | 3 | 181.6 | 64367 | 13813466 | claude-sonnet-5-5 | 237 |
| Maestro suite + the pilot run of all four tools | Maestro | 1 | 52.7 | 49023 | 7403877 | claude-sonnet-5-5 | 640 |
| suite and table fixes after the method review (all four suites; apart) | all four | 1 | 2.8 | 22640 | 3926263 | claude-sonnet-5-5 | - |

## Suite size (non-blank lines)

| tool | files counted | files | non-blank lines |
|---|---|---|---|
| Fahis | `fahis/*.yaml` without the `.ar` files, + `fahis.config.json` | 11 | 1020 |
| Fahis, Arabic variants | `fahis/*.ar.fahis.yaml` | 8 | 832 |
| Espresso | `app/src/androidTest/kotlin/**/*.kt` + `app/src/androidTest/res/values/bench.xml` | 4 | 390 |
| Appium | `bench/appium/test_scenarios.py` | 1 | 237 |
| Maestro | `bench/maestro/*.yaml` | 10 | 640 |
