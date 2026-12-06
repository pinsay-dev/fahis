---
topic: arabic-profiles
title: Arabic Matching Profiles
---

# Arabic Matching Profiles

Fahis preserves original text in the trusted pipeline (subject to output redaction). It never reverses strings, silently strips bidi controls, or normalizes what a test types. It compares text through a **matching profile**, and the default profile is `ar`: Arabic spelling variants that a reader treats as the same word match. The profile used is recorded in every check, a collision stays an error, and exact comparison is one word away.

## Profiles

| Profile | Ordered Transformation | Example Match |
|---|---|---|
| `ar` (default) | See [The `ar` profile](#the-ar-profile) | `"مرحبًا"` and `"مرحبا"` match; `"الخطوة ٢ من ٣"` and `"الخطوة 2 من 3"` match |
| `exact` | Unicode scalar equality | `"أحمد"` matches `"أحمد"` only |
| `nfc` | Unicode NFC normalization only | Precomposed and decomposed forms of the same sequence match |
| `ar-search` | NFC; remove tatweel (`U+0640`), harakat (`U+064B`–`U+0652`), and superscript alef (`U+0670`); fold alef variants (`U+0622`, `U+0623`, `U+0625`, `U+0671`) to bare alef (`U+0627`); fold alef maksura (`U+0649`) to yeh (`U+064A`) | `"أَحْمَد"` and `"احمد"` match; `"مُستشفى"` and `"مستشفي"` match |
| `ar-legacy` | `ar-search`; then fold teh marbuta (`U+0629`) to heh (`U+0647`) | `"مدرسة"` and `"مدرسه"` match |

## The `ar` Profile

`ar` applies these steps, in this order, to both sides of a comparison:

1. NFC normalization.
2. Remove bidi and format controls: `U+061C`, `U+200E`, `U+200F`, `U+202A`–`U+202E`, `U+2066`–`U+2069`, `U+FEFF`. ZWJ (`U+200D`) and ZWNJ (`U+200C`) are kept.
3. Remove tatweel (`U+0640`), harakat (`U+064B`–`U+065F`), superscript alef (`U+0670`) and Quranic marks (`U+06D6`–`U+06ED`).
4. Fold letters: `U+0622`, `U+0623`, `U+0625`, `U+0671`, `U+0672`, `U+0673` to alef (`U+0627`); `U+0649` and `U+06CC` to yeh (`U+064A`); teh marbuta (`U+0629`) to heh (`U+0647`); keheh (`U+06A9`) to kaf (`U+0643`).
5. Fold digits: Arabic-Indic (`U+0660`–`U+0669`) and Extended Arabic-Indic (`U+06F0`–`U+06F9`) to `0`–`9`. This step applies to equality and `contains`, never to a regular expression (see below).
6. Whitespace: every space character (including `U+00A0` and `U+202F`) becomes one space per run, and both ends are trimmed.

Only the comparison is normalized. The text on the screen, the text a test types, and the text in reports stay as they are.

## Default and How to Opt Out

An omitted `match` means `ar`. The setting that decides is the first one found, from the most specific to the least:

| Where | Setting | Scope |
|---|---|---|
| A selector's `text` or `name` | `match: exact` | That one value |
| A predicate (`text`, `digits` `except` items) | `match: exact` | That one predicate |
| A test file | `defaults.match: exact` | Every omitted `match` in the file |
| `fahis.config.json` | `"textMatch": "exact"` | Every test and every MCP session of the project |

`textMatch` accepts any profile name (`ar`, `exact`, `nfc`, `ar-search`, `ar-legacy`). MCP uses the same default, so an exploration through MCP and the test exported from it compare text the same way. The exporter writes `match` only when it differs from `ar`.

```json fahis-config
{
  "schemaVersion": 1,
  "textMatch": "exact",
  "targets": {
    "android-dev": {
      "platform": "android",
      "device": "emulator-5554",
      "app": "dev.pinsay.fahis.demo"
    }
  },
  "allowedApps": ["dev.pinsay.fahis.demo"]
}
```

## Match Modes

A `text` or `name` value in a selector holds exactly one of `value`, `contains` or `regex`, plus an optional `match`:

| Field | Meaning |
|---|---|
| `value` | The whole text equals the value under the profile. |
| `contains` | The text contains the value under the profile. It must not be empty. |
| `regex` | The whole text matches a [RE2](https://github.com/google/re2/wiki/Syntax) pattern: it is anchored as `^(?:pattern)$`, so write `.*` on either side for a partial match. 1 to 1024 bytes, compiled when the file is validated. |

For `regex`, the profile is applied to the text and to the literal letters of the pattern, so `كلاسيك` in a pattern matches `كلاسيـك` on the screen. **Digits are not folded in a regular expression**: `[٠-٩]` matches Arabic-Indic digits only and `[0-9]` Latin digits only, which lets a pattern say which system it means. Under `exact` nothing is folded.

The `text` predicate takes the same three modes (`expected`, `contains`, `regex`) and `negate`; see [Waits and Assertions](waits-assertions.md#text).

To select by resource ID or accessibility ID with a pattern, use `resourceIdRegex` or `accessibilityIdRegex`. They are anchored RE2 patterns, always exact (no profile), and cannot be combined with `resourceId` or `accessibilityId` in the same selector. `resourceIdRegex: "city-(jeddah|riyadh)"` matches either ID.

```yaml fahis
schemaVersion: 1
name: Arabic matching
status: validated
platforms: [android]
app:
  android: dev.pinsay.fahis.demo
defaults:
  match: ar
steps:
  - id: title-ignores-marks
    assert:
      predicate:
        kind: text
        selector:
          accessibilityId: home-title
        expected: "مرحبا"

  - id: title-exact
    assert:
      predicate:
        kind: text
        selector:
          accessibilityId: home-title
        expected: "مرحبًا"
        match: exact

  - id: city-pill
    wait:
      predicate:
        kind: visible
        selector:
          resourceIdRegex: "city-(jeddah|riyadh)"

  - id: welcome-contains
    assert:
      predicate:
        kind: exists
        selector:
          text:
            contains: "مرحب"

  - id: temperature
    assert:
      predicate:
        kind: exists
        selector:
          text:
            regex: "الرياض · [٠-٩]+° .+"
```

## What the Other Profiles Preserve

`exact`, `nfc`, `ar-search` and `ar-legacy` preserve:

- Western (`0-9`), Arabic-Indic (`٠-٩`), and Extended Arabic-Indic (`۰-۹`) digits.
- Punctuation and whitespace.
- ZWJ (`U+200D`) and ZWNJ (`U+200C`).
- Bidi control characters (`U+061C`, `U+200E`, `U+200F`, `U+202A`–`U+202E`, `U+2066`–`U+2069`).

`ar` deliberately folds digits, collapses whitespace and removes bidi controls and the marks above, because those differences are what make Arabic labels look different to a script and identical to a reader. No profile strips arbitrary combining marks. The Unicode data version is pinned in `drivers.lock.json`.

## Collisions and Diagnostics

- If a lossy profile (`ar`, `ar-search` or `ar-legacy`) makes a selector match more than one element, Fahis returns `AMBIGUOUS_SELECTOR` (the message says `normalization made distinct texts equal` when the raw texts differ) and does not dispatch an action. Make the selector more specific, or use `match: exact`.
- For non-sensitive elements, observations report `hasBidiControls: true` when bidi controls are present and `mixedScript: true` when letters from more than one Unicode script appear. Both flags are diagnostic and omitted for sensitive content.

## Failure Messages

When a text check fails, the message shows what was compared, not only that it differed. Every check records the profile it used (`match`), and a failed `text` check adds `Explain` lines: the expected and observed text as written and after normalization, and the first character where they differ, named by code point.

When a selector with a `text` or `name` constraint finds nothing, Fahis lists up to three `nearest` elements (smallest edit distance, at most 40 % of the expected length), each with its own explanation. Sensitive elements are never listed. This is what `fahis run` prints when the button is labeled `اضافة قطع` and the test looks for `إضافة قطعة`:

```
failed               tests/closet.fahis.yaml [android-dev]
  step add-button: ELEMENT_NOT_FOUND selector matched 0 elements
    expected: one actionable element text~"إضافة قطعة"(ar)
    actual: selector matched 0 elements
    nearest: match ar: expected "إضافة قطعة" → "اضافه قطعه"
    match ar: observed "اضافة قطع" → "اضافه قطع"
    first difference at character 10: expected U+0647 ARABIC LETTER HEH, observed end of text
```

and the lines of a failed `text` check, here `إضافة قطعة جديدة` expected and `اضافة قطعه` observed:

```
expected: text resourceId="add" expected "إضافة قطعة جديدة" (match ar)
actual: اضافة قطعه
match ar: expected "إضافة قطعة جديدة" → "اضافه قطعه جديده"
match ar: observed "اضافة قطعه" → "اضافه قطعه"
first difference at character 11: expected U+0020 SPACE, observed end of text
```

Long strings are cut to 120 characters around the first difference. The same `expected`, `actual` and detail lines appear in the console, the HTML report and JUnit ([Negative Tests and Failure Evidence](negative-tests.md)).

## The `digits` Predicate

`kind: digits` checks that the app shows no digit of the other numeral system, which is how an Arabic app verifies its Arabic-Indic digits. It looks at every non-sensitive text and name in scope, only for elements of an allowed app, so the status bar, the clock and the battery are never counted. See [Waits and Assertions](waits-assertions.md#digits) for its fields and an example.

## RTL and Truncation on Native Android and iOS

`layout_direction` and `no_overflow` are unsupported on native Android and iOS (`UNSUPPORTED_CAPABILITY`). Check right-to-left layout with the geometry predicates `relation` (`right_of`, `left_of`) and `within_bounds`, and truncation by asserting the expected text with `kind: text`, `expected` and `match: exact`, with the failure screenshot to look at. A full example is in [RTL and Screen Geometry](rtl-geometry.md#5-checking-rtl-and-truncation-on-native-android-and-ios).
