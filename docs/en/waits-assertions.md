---
topic: waits-assertions
title: Waits and Assertions
---

# Waits and Assertions

Both use the same thing, a **predicate**: a check on the screen. They differ in what happens when it does not hold.

| | `wait` | `assert` |
|---|---|---|
| Purpose | Synchronization: continue when the screen is ready. | Proof: the screen is as expected. |
| Observations | One fresh observation per poll, until the timeout. | One fresh observation. |
| When not satisfied | `WAIT_TIMEOUT` after the timeout. | `ASSERTION_FAILED` at once. |
| Counts toward the pass rule | No | Yes, when required |
| MCP tool | `wait_for` | `assert_state` |
| YAML step | `wait` | `assert` |

A test passes only if it executed at least one required assertion (see [YAML Tests](yaml-tests.md#the-pass-rule)). A wait never counts, however many you write.

Predicates always run against the complete observation, never against a page of it.

## Predicate Kinds

A predicate has a `kind` and a `selector` (the same selector as in [YAML Tests](yaml-tests.md#steps)) plus the extra fields of its kind.

| Kind | Extra fields | Satisfied when |
|---|---|---|
| `exists` | none | At least one element matches. |
| `absent` | none | No element matches. |
| `count` | `expected` (integer, 0 or more) | The number of matches equals `expected`. |
| `visible` | none | The one matching element is visible. |
| `enabled` | none | The one matching element is enabled. |
| `focused` | none | The one matching element has focus. If the platform does not report focus for it: `UNSUPPORTED_CAPABILITY`. |
| `text` | `expected` (string), `match` | The element's text equals `expected` under the matching profile (`exact` unless set). |
| `layout_direction` | `expected` (`ltr` or `rtl`) | The element's layout direction equals `expected`. If unknown: `UNSUPPORTED_CAPABILITY`. |
| `within_bounds` | `other`, `tolerancePx` | The element's bounds lie inside the `other` element's bounds, expanded by the tolerance. |
| `relation` | `other`, `relation`, `tolerancePx`, `direction` | See below. |
| `no_bidi_controls` | none | The element's name and text contain no Unicode bidi control characters. Not available for sensitive elements. |
| `no_overflow` | `tolerancePx` | The element's content does not exceed its box. It needs DOM metrics; on native Android it returns `UNSUPPORTED_CAPABILITY`. |
| `visual_match` | `baseline`, `maxDiffRatio` | The element's pixels match the approved baseline within `maxDiffRatio`. Runs in `fahis run` only ([Visual Baselines](baselines.md)). |

`relation` values, on the bounds `[left, top, right, bottom]` of the element and `other`, with the tolerance added in the direction that helps:

- `left_of`: the element's right edge is at or before the other's left edge.
- `right_of`: the element's left edge is at or after the other's right edge.
- `above`: the element's bottom edge is at or before the other's top edge.
- `below`: the element's top edge is at or after the other's bottom edge.
- `aligned_start`: the start edges agree within the tolerance. It needs `direction`: with `ltr` the left edges are compared, with `rtl` the right edges.

`left_of`, `right_of`, `above` and `below` are physical: they never depend on the language or layout direction. Only `aligned_start` does, and you state the direction yourself.

### Allowed Fields

The set of fields is closed for every kind. A field that does not belong to the kind is `INVALID_INPUT` (for example `predicate count: match is not allowed`), as are a missing required field, `null` members and unknown members.

| Field | Allowed for | Rule |
|---|---|---|
| `expected` | `count`, `text`, `layout_direction` | Required for those kinds. |
| `match` | `text` | `exact` (default), `nfc`, `ar-search` or `ar-legacy`. |
| `other` | `within_bounds`, `relation` | Required; a selector. |
| `relation` | `relation` | Required. |
| `direction` | `relation` with `aligned_start` only | Required there, and `ltr` or `rtl`. |
| `tolerancePx` | `within_bounds`, `relation`, `no_overflow` | 0 to 100, default 0. |
| `baseline`, `maxDiffRatio` | `visual_match` | `baseline` 1 to 256 characters; `maxDiffRatio` 0 to 1. |

### Which Element Is Checked

`exists`, `absent` and `count` look at the number of matches. Every other kind needs exactly one matching element. If it finds none, or several, the check is unsatisfied with a `reason`, not an error:

| `reason` | Meaning |
|---|---|
| `not_found` | The selector matched nothing. |
| `ambiguous` | The selector matched more than one element; make it unique. |
| `other_not_found`, `other_ambiguous` | The same for the `other` selector. |
| `mismatch` | One element was found and the condition does not hold. |

A wait keeps polling through these reasons until the timeout. It also polls through a failed observation (`DRIVER_ERROR`, for example while the app's UI thread is too busy to report its screen); if the last poll at the timeout still fails, the wait ends with that error. An assertion fails at once.

A check reports `kind`, `satisfied`, `snapshotId`, `count`, `otherCount`, `subject` and `other` (element refs), `reason` and `observed`. In MCP a successful result's `check` has `passed`, `kind`, `message` and, when there is one, `observed`; a failure carries the error code and a message without app text, and no `check`. `observed` is the text or direction that was seen; for a sensitive element it is always `[REDACTED]`, and a `text` check on a sensitive element compares the redacted text.

## Flutter Apps

Flutter `Semantics` labels appear in the snapshot as `name`, not `text`. Use `name` selectors with `exists` or `visible`, and use `text` predicates only on elements whose snapshot shows `text`. A failed `text` check on an element that has a name but no text says so in its message.

## Wait Timing

| Field | Default | Range | Meaning |
|---|---|---|---|
| `timeoutMs` | `10000` | 0 to 120000 | Total time. `0` is exactly one evaluation. |
| `pollMs` | `200` | 50 to 5000 | Time between observations. |
| `stableForMs` | `0` | 0 to 30000, at most `timeoutMs` | How long the predicate must hold without interruption. |

With `stableForMs: 0` the first satisfied observation ends the wait. With a value, the predicate must stay satisfied for that long; if an observation is unsatisfied the window starts over. Use it for screens that settle after a transition. If the time runs out, the error is `WAIT_TIMEOUT` with the last state (`satisfied-but-not-stable` when it held but never long enough). Out-of-range values are `INVALID_INPUT`.

In a YAML file, a `wait` step that omits `timeoutMs` or `pollMs` takes `defaults.waitTimeoutMs` and `defaults.pollMs`. Every attempt also has the overall `--timeout` deadline of `fahis run`.

## YAML Example

This example checks an Arabic screen: the text under the `ar-search` profile, the right-to-left direction, the start alignment of a label and its field, and that nothing overflows its card.

```yaml fahis
schemaVersion: 1
name: Profile screen layout
status: validated
platforms: [android]
app:
  android: dev.pinsay.fahis.demo
defaults:
  match: ar-search
steps:
  - id: open-profile
    tap:
      target:
        selector:
          accessibilityId: profile-tab

  - id: profile-ready
    wait:
      predicate:
        kind: visible
        selector:
          accessibilityId: profile-title
      timeoutMs: 15000
      stableForMs: 300

  - id: title-text
    assert:
      predicate:
        kind: text
        selector:
          accessibilityId: profile-title
        expected: "الملف الشخصي"

  - id: screen-is-rtl
    assert:
      predicate:
        kind: layout_direction
        selector:
          accessibilityId: profile-root
        expected: rtl

  - id: label-aligned
    assert:
      predicate:
        kind: relation
        selector:
          accessibilityId: name-label
        other:
          accessibilityId: name-field
        relation: aligned_start
        direction: rtl
        tolerancePx: 2

  - id: field-above-button
    assert:
      predicate:
        kind: relation
        selector:
          accessibilityId: name-field
        other:
          accessibilityId: save-button
        relation: above

  - id: field-inside-card
    assert:
      predicate:
        kind: within_bounds
        selector:
          accessibilityId: name-field
        other:
          accessibilityId: profile-card

  - id: no-hidden-bidi
    assert:
      predicate:
        kind: no_bidi_controls
        selector:
          accessibilityId: profile-title

  - id: three-items
    assert:
      predicate:
        kind: count
        selector:
          role: list_item
        expected: 3
```

## MCP Example

`wait_for` with the same timing fields:

```json
{
  "sessionId": "sess_0123456789abcdef",
  "predicate": {
    "kind": "visible",
    "selector": { "accessibilityId": "profile-title" }
  },
  "timeoutMs": 15000,
  "pollMs": 200,
  "stableForMs": 300
}
```

In `execute_batch`, a `wait` or `assert` action takes the same body (`predicate`, and for waits the timing fields) next to `"op"`. An unsatisfied assertion stops the batch with `ASSERTION_FAILED` and the `failedIndex`.

For choosing the matching profile see [Arabic Matching Profiles](arabic-profiles.md).
