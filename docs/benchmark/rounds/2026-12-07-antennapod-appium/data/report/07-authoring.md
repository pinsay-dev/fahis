Table 7 is the only table not computed from data/: its minutes and tokens come from the log of the agent runs, its attempts from the agent's own notes.

| work | tool | runs | wall minutes (sum) | tokens (input + output) | cache tokens (read + write) | methods counted | English attempts to the first 3 PASS in a row (sum) | English attempts in the agent's per-method attempt lists (sum) | models |
|---|---|---|---|---|---|---|---|---|---|
| Appium port of the 22 methods | Appium | 2 | 7.4 | 275269 | 2420818 | - | - | - | gemini-4-hydrogen, glm-5.4 |
| Appium port check: 3 PASS in a row per method, en and ar, with its fixes | Appium | 1 | 26.9 | 300870 | 2476287 | 22 | 75 | 87 | gemini-4-hydrogen |
| total | Appium | 3 | 34.3 | 576139 | 4897105 | - | - | - | gemini-4-hydrogen, glm-5.4 |

Only the Appium port is listed. The other three tools' authoring was measured in round 2026-12-04-antennapod on another agent seat (claude-sonnet-5-5); here the port was written on glm-5.4 and gemini-4-hydrogen, so authoring is not compared across tools in this round. The first run of the port (glm-5.4) stopped on its usage limit after 4.8 minutes; its edits were kept and the task finished on gemini-4-hydrogen. Attempts are counted up to the first three consecutive PASS.
