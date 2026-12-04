---
topic: repair
title: Locator Repair
---

# Locator Repair

When a test fails because a step's target selector no longer finds the right element, Fahis can propose a repair. A proposal is a reviewable patch file. Fahis never edits a test by itself: a person or an agent reviews the patch and applies it with `fahis heal apply`. The run that failed stays failed. A repair takes effect only in a new run.

Phase 3, released in Fahis 0.1.0.

## What counts as a locator failure

A locator failure is a failed target selector of a step that acts on an element: `tap`, `long_press`, `fill`, `swipe` or `navigate`, when the step has a selector target. Only two error codes qualify:

- `ELEMENT_NOT_FOUND`: no element matches the selector.
- `AMBIGUOUS_SELECTOR`: more than one element matches.

Crashes are never locator failures. Nor are timeouts, failed assertions or failed waits. If the app in the foreground is not the test's app, Fahis refuses to propose a repair (`PRECONDITION_FAILED`), because that is an app switch or a crash, not a locator problem.

## The failure state

`fahis run --healing propose` is the default. For the first locator failure of a test, the runner saves the redacted screen state in `healing/<i>.json` inside the run directory, where `<i>` is the test's index in the run. The state keeps the elements, their roles, bounds and identifiers. Sensitive names and texts are empty, and so are identifiers that were redacted.

`run.json` names that file in the test's `repair` object (`stepId` and `stateFile`). Use `--healing off` to record nothing. Healing never changes a run's result: the run is still reported as failed.

## Proposing a patch

```
fahis heal propose RUN_ID --out login.patch.json
```

- `--out` is required and is never overwritten. The path is yours to choose (like `fahis report --out`); an existing file or symbolic link is refused.
- `--test PATH` names the test file to repair when the run failed in more than one test file.
- `--output DIR` sets the runs directory (default `.fahis/runs`).
- `--json` prints the patch instead of the summary.

The command prints one line per proposal (step, candidate number, score, confidence and the new selector), then the next command to run.

## The patch format

A patch is a JSON document that follows `schemas/patch.v1.schema.json`. This is the shape, with a real selector change:

```json
{
  "schemaVersion": 1,
  "sourcePath": "tests/login.fahis.yaml",
  "sourceSha256": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
  "proposals": [
    {
      "stepId": "submit",
      "oldSelector": {"accessibilityId": "login-submit"},
      "newSelector": {"accessibilityId": "submit-login"},
      "score": 0.91,
      "confidence": "high",
      "evidence": ["compatible role", "matching ancestor"]
    }
  ]
}
```

| Field | Rule |
|---|---|
| `schemaVersion` | Always `1`. |
| `sourcePath` | The test file, relative to the project. It must end in `.fahis.yaml` or `.fahis.yml`, and it may not contain `..` or an absolute path. |
| `sourceSha256` | The SHA-256 of the test file when the patch was proposed, as 64 lowercase hex characters. |
| `proposals` | One to 500 proposals. |
| `stepId` | The step whose target selector changes. |
| `oldSelector`, `newSelector` | The selector before and after. |
| `score` | A number from 0 to 1. A ranking value, not a probability. |
| `confidence` | `high` or `low`. |
| `evidence` | Up to 10 short strings that say why the candidate was chosen. |

A patch may change only the target selector of a step. Assertions, waits, expected values, app IDs, secrets and control flow are never changed.

## Scores and confidence

Each candidate is scored from five components. The weights are:

| Component | Weight | What it compares |
|---|---|---|
| identifier | 0.35 | Resource ID and accessibility ID |
| label | 0.30 | The original non-secret text |
| context | 0.20 | Ancestor labels |
| geometry | 0.10 | Normalized bounds |
| sibling | 0.05 | Relative order among siblings |

Only visible elements with the same role as the original step are candidates. A candidate's new selector must resolve to exactly that element.

Fahis keeps at most three candidates per step, highest score first. Scores are rankings. They are not probabilities, and a high score does not prove a repair is right.

Only the first (top) candidate can be `high`. It is `high` when all of these hold:

1. Its score is at least 0.85.
2. Its margin over the second candidate is at least 0.15, or it is the only candidate.
3. At least one non-geometry component (identifier, label or context) matched.

Every other candidate is `low`.

## Applying a patch

```
fahis heal apply login.patch.json --check
fahis heal apply login.patch.json --choose submit=1
```

- Exactly one proposal must be chosen for each step. A step with one proposal needs no choice. A step with several candidates needs `--choose STEP=N`, where `N` is the 1-based number of the candidate. The same applies with `--check`.
- `--check` runs every verification and writes nothing.
- Before writing, Fahis checks that the source file's SHA-256 equals `sourceSha256`, and that the current selector at each chosen step equals `oldSelector`. If either check fails, nothing is written.
- Fahis refuses a patch that introduces a lossy Arabic matching profile the test did not already use. The test's own default profile (`ar`, unless the test's `defaults.match` or the project's `textMatch` sets another) is allowed for a new text constraint. A step that chose `exact` is never loosened, and any other lossy profile (`ar-search`, `ar-legacy`, or `ar` in a test whose default is not `ar`) is refused. A repair never loosens how Arabic text is matched.
- Only the target selector of each chosen step is rewritten. Fahis checks that the rewritten test differs from the original only in those selectors.
- The write goes to a temporary file in the same directory, is synced, and then replaces the source. On any error the source file is unchanged.
- The rewritten file loses a trailing line comment on the replaced selector value. Other comments are kept.

After a successful apply, run the test again with `fahis run`. The repair is verified only by a new run.

## Review guidance for patches

Whoever reviews a patch, human or agent, should check these points before applying:

1. The `sourcePath` is the test you expect, and every `stepId` is an action step whose target selector changes.
2. The `oldSelector` and `newSelector` point to the same control. A neighbouring control with a similar label is a wrong repair, even when its score is high.
3. Read the `evidence` lines. Prefer `high` candidates. Treat `low` candidates with caution, and never apply one only because it is the only option.
4. Reject a patch that touches anything other than a target selector. The schema and `heal apply` refuse such a patch, but the diff of the test should still be read.
5. Run `fahis heal apply PATCH --check` first, then apply, then run the test again. Review the diff of the test file before committing it.

## See also

- [YAML Tests](yaml-tests.md) for the test format and selectors.
- [CLI Reference](cli.md) for the `heal` commands and the `--healing` flag of `run`.
- [Visual Baselines](baselines.md) for the other kind of Phase 3 assertion.
