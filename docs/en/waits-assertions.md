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

A predicate has a `kind` and a `selector` (the same selector as in [YAML Tests](yaml-tests.md#steps)) plus the extra fields of its kind. Only `digits` may omit the selector.

| Kind | Extra fields | Satisfied when |
|---|---|---|
| `exists` | none | At least one element matches. |
| `absent` | none | No element matches. |
| `count` | `expected` (integer, 0 or more) | The number of matches equals `expected`. |
| `visible` | none | The one matching element is visible. |
| `enabled` | none | The one matching element is enabled. |
| `focused` | none | The one matching element has focus. It is about the matched element itself: a label inside a focused card is not focused, and the failure says so. To check a label inside the focused element, use `within_bounds` with the focused element as `other` ([TV Setup](tv-setup.md#focus-shown-with-a-css-class)). If the platform does not report focus for it: `UNSUPPORTED_CAPABILITY`. |
| `text` | exactly one of `expected`, `contains`, `regex`; `match`; `negate` | The element's text equals `expected`, contains `contains`, or fully matches `regex`, under the matching profile (`ar` unless set). With `negate: true` it is satisfied when the text does **not** match. See [`text`](#text). |
| `layout_direction` | `expected` (`ltr` or `rtl`) | The element's layout direction equals `expected`. If unknown: `UNSUPPORTED_CAPABILITY`. |
| `within_bounds` | `other`, `tolerancePx` | The element's bounds lie inside the `other` element's bounds, expanded by the tolerance. |
| `relation` | `other`, `relation`, `tolerancePx`, `direction` | See below. |
| `digits` | `expected` (`arabic_indic` or `latin`), `except`, optional `selector` | No non-sensitive text or name in scope contains a digit of the other numeral system. See [`digits`](#digits). |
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

The set of fields is closed for every kind. A field that does not belong to the kind is `INVALID_INPUT` (for example `predicate count: match is not allowed`, or `negate` on a kind other than `text`), as are a missing required field, `null` members and unknown members.

| Field | Allowed for | Rule |
|---|---|---|
| `expected` | `count`, `text`, `layout_direction`, `digits` | Required for `count`, `layout_direction` and `digits`; for `text` exactly one of `expected`, `contains`, `regex` is required. |
| `contains`, `regex` | `text` | `contains` is a non-empty string; `regex` is 1 to 1024 bytes of RE2, anchored as a full match. |
| `negate` | `text` | `true` makes the check pass when the text does not match. |
| `except` | `digits` | Up to 20 text matches (`value`, `contains` or `regex`, with `match`); an element whose text or name matches one is skipped. |
| `match` | `text` | `ar` (default), `exact`, `nfc`, `ar-search` or `ar-legacy`. |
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

#### Two Focused Elements

When a dialog opens over a lit card and the card keeps its focus class ([TV Setup](tv-setup.md#focus-shown-with-a-css-class)), two elements have focus. A check that needs the one focused element then ends `ambiguous` or `other_ambiguous`, and `get_focused_element` fails with `multiple focused elements`. Fahis does not pick the one on top, because a wrong guess would pass a check on the wrong element. Name the container with `within`, in both selectors:

```yaml
- id: yes-is-lit
  assert:
    predicate:
      kind: within_bounds
      selector: {text: {value: "Yes"}, within: {resourceId: exit-dialog}}
      other: {resourceIdRegex: ".*", state: {focused: true}, within: {resourceId: exit-dialog}}
```

`within` matches any element around the lit one: a `resourceId`, an `accessibilityId`, a `role` or a text. `within_bounds` compares positions only, so without `within` on the label too, a label of the card behind the dialog that lies in the same place could pass.

**An absence check passes on a blank or loading screen.** `absent` (and `count` with `expected: 0`) only means that no element matches right now. On a screen of the app that has not drawn anything yet, or still shows a spinner, nothing matches, so the check passes. Fahis cannot tell when an app has finished loading. First `wait` for something the loaded screen always shows, then check the absence:

```yaml
- id: loaded
  wait: {predicate: {kind: visible, selector: {text: {value: "Checkout"}}}}
- id: no-error
  assert: {predicate: {kind: absent, selector: {text: {value: "Payment failed"}}}}
```

Another app's screen (the home screen after a crash) never satisfies an absence check while the [foreground guard](negative-tests.md#the-foreground-guard) is on. Two exceptions: an app listed in `allowedApps` (part of the flow, so it is judged like the app), and a screen whose app Fahis cannot read (the front app is unknown, so the check is judged as before).

A wait keeps polling through these reasons until the timeout. It also polls through a failed observation (`DRIVER_ERROR`, for example while the app's UI thread is too busy to report its screen); if the last poll at the timeout still fails, the wait ends with that error. An assertion fails at once.

A check reports `kind`, `satisfied`, `snapshotId`, `count`, `otherCount`, `subject` and `other` (element refs), `reason`, `observed`, `match` (the matching profile that was used) and `detail` (the explanation of a failed text or `digits` check, or the nearest candidates of a missing element). In MCP a successful result's `check` has `passed`, `kind`, `message`, `match` and `detail` when there are any, and `observed`. A failure in MCP carries the error code and a message without app text, and no `check`. `observed` is the text or direction that was seen; for a sensitive element it is always `[REDACTED]`, and a `text` check on a sensitive element compares the redacted text.

### `text`

`text` compares the text of one element. Exactly one of three modes:

| Field | Satisfied when |
|---|---|
| `expected` | The whole text equals the value under the profile. |
| `contains` | The text contains the value under the profile. |
| `regex` | The whole text matches the RE2 pattern (anchored; digits are not folded, see [Arabic Matching Profiles](arabic-profiles.md#match-modes)). |

`negate: true` inverts the result: the check passes when the text does **not** match. It still needs exactly one element: a missing or ambiguous element is `not_found` or `ambiguous`, never a pass. To assert that no element shows a text at all (Maestro's `assertNotVisible`), use `absent` with a `text` selector:

```yaml
predicate:
  kind: absent
  selector:
    text:
      regex: ".*(guest|skip).*"
```

A failed `text` check carries a `detail` that shows both texts after normalization and the first difference; with `negate` it says which pattern matched.

### `digits`

`digits` checks that the screen shows no digit of the other numeral system:

| `expected` | Forbidden in any checked text or name |
|---|---|
| `arabic_indic` | `U+0030`–`U+0039` (Latin `0-9`) and `U+06F0`–`U+06F9` |
| `latin` | `U+0660`–`U+0669` (Arabic-Indic) and `U+06F0`–`U+06F9` |

Scope:

- Without `selector`, the whole observation. With a `selector` (it must match exactly one element), that element and everything inside it.
- Only elements of an allowed app count (`allowedApps`). On Android the status bar, the clock, the battery and other system UI belong to other packages and are never checked, so the clock's `1:23` cannot fail the check. Where the platform reports no package (iOS simulators), every element counts: list the system strings in `except`, or scope the check with a `selector`.
- Sensitive elements are skipped.
- `except` lists text matches for allowed exceptions, such as a licence line: an element whose text or name matches one is skipped.

When it fails, `detail` lists up to five offending elements (resource ID or role, the text, and the digit as `U+0031 DIGIT ONE` with its position) and a count of the rest. Digits are checked in the element's full text and name as written: the `ar` folding does not apply here.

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

### After a Key That Scrolls

A key press does not wait until the screen stops moving. `assert` looks once, so right after a key that scrolls or animates the screen it can see the element on its way and fail. Use `wait` there, with `stableForMs` for a position, and then `assert` what the test must prove (a wait does not count toward the pass rule):

```yaml
- id: down
  press_dpad: {key: DOWN}
- id: news-in-view
  wait: {predicate: {kind: within_bounds, selector: {resourceId: news-card}, other: {resourceId: list}}, stableForMs: 300}
- id: news-is-lit
  assert: {predicate: {kind: focused, selector: {resourceId: news-card}}}
```

### Skipping a Wait That Finds Nothing

A `wait` step with `skipIfAbsent: true` ends as `skipped` (reason `absent`) when the timeout passes and its selector never matched any element. It still fails when the selector matched but the predicate did not hold (`mismatch`), or matched several elements (`ambiguous`). Use it for a screen that appears only sometimes, such as a permission dialog or a promotion sheet. `absentTimeoutMs` is not allowed on a `wait`: its own `timeoutMs` is the time it waits. See [YAML Tests](yaml-tests.md#skipifabsent-tolerating-an-absent-element).

## Swipe Until Visible

"Actions are dispatched once" has one explicit exception: `swipe` with `until`. It is a bounded repetition whose every swipe is a separate dispatched action, and it stops by itself:

```yaml
swipe:
  direction: up
  distance: 0.4
  target:
    selector:
      resourceId: closet-grid
  until:
    selector:
      text:
        value: "قميصي الأزرق"
    fully: true
  maxSwipes: 8
```

- Before the first swipe and after every swipe, Fahis observes the screen and checks the `until` selector: it must match exactly one element that is visible and, with `fully` (the default), whose bounds lie inside the viewport. Then the step passes, and its result says how many swipes it took.
- The surface that is swiped is the nearest ancestor of `target` with the role `scroll_container`, or `target` itself when it has none; without a `target`, the viewport. It is resolved once and found again by its key before every swipe; if it left the screen the step fails with `ELEMENT_NOT_FOUND` (`swipe surface left the screen`).
- After a swipe, if the whole observation (every element's key and bounds) is identical to the one before, the list is at its end: the step fails with `ELEMENT_NOT_FOUND` (`reached the end after N swipes`) and the nearest elements to the `until` selector. It does not keep swiping.
- After `maxSwipes` (default 10, from 1 to 50) it fails with `ELEMENT_NOT_FOUND` (`not visible after N swipes`).
- `maxSwipes` is only allowed with `until`. `until` works in YAML tests only, and a swipe without it is dispatched once as before. The swipe's own `direction`, `distance` and `durationMs` still apply to every pass.

Nothing here depends on the height of the status bar or on screen percentages: the check is the element, not a coordinate.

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

## YAML Example: Contains, Digits and Swipe Until

This test scrolls a closet grid until an item is visible, checks that the screen shows Arabic-Indic digits only (except for a licence line), checks an error message by a fragment, and checks that a hint does not mention guest or skip.

```yaml fahis
schemaVersion: 1
name: Arabic app checks
status: validated
platforms: [android]
app:
  android: com.example.closet
steps:
  - id: scroll-to-blue-shirt
    swipe:
      direction: up
      distance: 0.4
      target:
        selector:
          resourceId: closet-grid
      until:
        selector:
          text:
            value: "قميصي الأزرق"
        fully: true
      maxSwipes: 8

  - id: no-latin-digits
    assert:
      predicate:
        kind: digits
        expected: arabic_indic
        except:
          - value: "CC BY 4.0"
            match: exact

  - id: error-is-shown
    assert:
      predicate:
        kind: text
        selector:
          resourceId: login-error
        contains: "غير صحيحة"

  - id: no-guest-button
    assert:
      predicate:
        kind: text
        selector:
          resourceId: login-hint
        regex: ".*(guest|skip).*"
        negate: true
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

The `text` modes (`contains`, `regex`, `negate`) and `digits` work in MCP too; `swipe` with `until` does not ([MCP Server](mcp.md#new-actions)). In `execute_batch`, a `wait` or `assert` action takes the same body (`predicate`, and for waits the timing fields) next to `"op"`. An unsatisfied assertion stops the batch with `ASSERTION_FAILED` and the `failedIndex`.

For choosing the matching profile see [Arabic Matching Profiles](arabic-profiles.md).
