---
topic: baselines
title: Visual Baselines
---

# Visual Baselines

`visual_match` compares the pixels of one element on screen with an approved image, the baseline. It runs in `fahis run` (YAML replay). The MCP tool `assert_state` refuses `visual_match` with `UNAVAILABLE_FEATURE`, because it has no fresh screenshot to compare.

Phase 3 is implemented on the integration branch (not released).

## Writing the assertion

```yaml fahis
schemaVersion: 1
name: Login button looks right
status: draft
platforms: [android]
app:
  android: dev.pinsay.fahis.demo
steps:
  - id: login-button-visual
    assert:
      predicate:
        kind: visual_match
        baseline: login/button.png
        maxDiffRatio: 0.01
        selector:
          accessibilityId: login-submit
```

| Field | Rule |
|---|---|
| `kind` | `visual_match`. |
| `selector` | The one element to compare. It must match exactly one element. |
| `baseline` | A path relative to the baselines directory. It must end in `.png` and be 1 to 256 characters. The path follows the same lexical rules as the project paths: no `..` and no absolute path. |
| `maxDiffRatio` | Optional. A number from 0 to 1. The default is `0.01`. |

The predicate may not contain `expected`, `match`, `other`, `relation` or any other field of another kind.

Visual matching needs `privacy.screenshots` set to `masked` or `explicit`. With the default `off`, the step fails with `POLICY_DENIED` before any screenshot is taken. See [Privacy](privacy.md).

## The baselines directory

Baselines live in `baselinesDir`, which defaults to `.fahis/baselines`. Each baseline is two files with the same name:

- `name.png`: the approved crop of the element.
- `name.json`: the sidecar, which describes the capture that produced the PNG.

The sidecar has these fields:

| Field | Meaning |
|---|---|
| `schemaVersion` | The sidecar schema version. |
| `pngSha256` | The SHA-256 of the PNG bytes. |
| `platform` | The platform, such as `android`. |
| `os` | The operating system version, or empty when unknown. |
| `viewport` | `width`, `height`, `scale` (screenshot pixels per viewport pixel, to 4 decimals) and `rotation` (0, 90, 180 or 270) of the whole screen. |
| `locale` | The locale of the capture. |
| `layoutDirection` | `ltr` or `rtl`. |
| `app` | `id` (the app ID) and `build` (the app build, or empty when the driver does not report it). |
| `screenshotPolicy` | `masked` or `explicit`. |

## How a comparison works

1. Fahis checks the subject before any screenshot. A missing or ambiguous subject is an unsatisfied check, not a crash.
2. Fahis takes the screenshot and observes the screen again. If the screen changed during the capture, the step fails with `PRECONDITION_FAILED`.
3. The element's crop is taken from the screenshot at the element's bounds. The crop is not scaled: the bounds are mapped to the screenshot's own pixels.
4. The sidecar of the capture is checked against the baseline's sidecar. The fields must be equal: `platform`, the viewport `width`, `height`, `rotation` and `scale`, `locale`, `layoutDirection`, `app.id` and `screenshotPolicy`. `os` and `app.build` are compared only when both are known. A difference fails the step with reason `environment_mismatch`, and the message names the field.
5. The sizes must match. A crop of another size fails with reason `size_mismatch`. Sizes are not scaled to match.
6. The two crops are compared pixel by pixel, over the four RGBA bytes of each pixel. The difference ratio is the number of differing pixels divided by the total number of pixels.
7. The step passes when the ratio is at most `maxDiffRatio`. Otherwise it fails with reason `mismatch`.

A crop that lies outside the screenshot fails with reason `subject_outside_screenshot`.

## Privacy rules

- A subject that is sensitive, that has a sensitive descendant, or that overlaps a sensitive element with positive area is refused with `POLICY_DENIED`. The capture is not made.
- With the `masked` policy, Fahis checks that the sensitive regions are the same before and after the capture. If it cannot establish that the masking held, the step fails closed with `POLICY_DENIED`.
- Policy `off` refuses visual matching.

Masking is not a guarantee against unknown personal data. Do not rely on a baseline to hide content.

## Recording candidates

`fahis run --record-baselines` writes a candidate for every `visual_match` that produced a crop:

```
fahis run tests/ --record-baselines
```

The candidate goes to `candidates/a<NNNN>/` inside the run directory, where `<NNNN>` is the attempt number, at the same relative path as the baseline. For `login/button.png` the files are `candidates/a0001/login/button.png` and `candidates/a0001/login/button.json`.

Recording never passes a test. The step is still judged against the existing baseline. If the baseline does not exist, the step fails with `BASELINE_NOT_FOUND`, and the candidate is there for review. The report lists these steps in the `baseline_candidate` category (see [Reports](reports.md)).

## Approving a candidate

Approval is a reviewed change to the repository, not a command:

1. Check the candidate image and its sidecar by eye and by the run's report.
2. Copy the PNG and the sidecar into the baselines directory, at the same relative path:

```
mkdir -p .fahis/baselines/login
cp .fahis/runs/RUN_ID/candidates/a0001/login/button.png .fahis/baselines/login/
cp .fahis/runs/RUN_ID/candidates/a0001/login/button.json .fahis/baselines/login/
```

3. Commit both files in a reviewed commit, and run the test again.

Fahis never copies a candidate into the baselines directory itself. Baselines are never removed by retention: see [Privacy](privacy.md) for `fahis cache prune`, which removes baseline candidates after the retention age but never removes baselines.

## See also

- [YAML Tests](yaml-tests.md) for the predicate list.
- [Waits and Assertions](waits-assertions.md) for the other predicates.
- [Repair](repair.md) for the locator repair flow.
