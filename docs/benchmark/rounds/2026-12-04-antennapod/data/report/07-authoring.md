Table 7 is the only table not computed from data/: its minutes and tokens come from the log of the agent runs, its attempts from the agents' own notes.

| work | tool | runs | wall minutes (sum) | tokens (input + output) | cache tokens (read + write) | methods counted | English attempts to the first 3 PASS in a row (sum) | English attempts in the agents' per-method attempt lists (sum) |
|---|---|---|---|---|---|---|---|---|
| Fahis port of the 22 methods | Fahis | 1 | 92.6 | 77624 | 19448256 | 22 | 78 | 169 |
| Maestro port of the 22 methods | Maestro | 2 | 101.1 | 67543 | 19637002 | 22 | 74 | 144 |
| Fahis port, re-port of 8 methods | Fahis | 2 | 16.1 | 23392 | 4447208 | 8 | 24 | 24 |
| total | Fahis | 3 | 108.7 | 101016 | 23895464 | - | - | - |
| total | Maestro | 2 | 101.1 | 67543 | 19637002 | - | - | - |

Maestro tolerant regex (`tolerant_regex.py`): 45 min wall, about 16 min of work (from the agent's own note).

The second Fahis row re-ports 8 methods after the localized-label and black-box changes. Attempts: every attempt string in the agents' notes (P pass, F fail, I infra), counted up to the first three consecutive PASS (infra attempts count).
