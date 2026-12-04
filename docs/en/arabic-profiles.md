---
topic: arabic-profiles
title: Arabic Matching Profiles
---

# Arabic Matching Profiles

Fahis preserves original text in the trusted pipeline (subject to output redaction). It never reverses strings, silently strips bidi controls, normalizes entered text, or silently weakens matching.

Lossy matching profiles are explicit, opt-in, and recorded in test output.

## Profiles

| Profile | Ordered Transformation | Example Match |
|---|---|---|
| `exact` | Unicode scalar equality | `"أحمد"` matches `"أحمد"` only |
| `nfc` | Unicode NFC normalization only | Precomposed and decomposed forms of the same sequence match |
| `ar-search` | NFC; remove tatweel (`U+0640`), harakat (`U+064B`–`U+0652`), and superscript alef (`U+0670`); fold alef variants (`U+0622`, `U+0623`, `U+0625`, `U+0671`) to bare alef (`U+0627`); fold alef maksura (`U+0649`) to yeh (`U+064A`) | `"أَحْمَد"` and `"احمد"` match; `"مُستشفى"` and `"مستشفي"` match |
| `ar-legacy` | `ar-search`; then fold teh marbuta (`U+0629`) to heh (`U+0647`) | `"مدرسة"` and `"مدرسه"` match |

## What All Profiles Preserve

- Western (`0-9`), Arabic-Indic (`٠-٩`), and Extended Arabic-Indic (`۰-۹`) digits.
- Punctuation and whitespace.
- ZWJ (`U+200D`) and ZWNJ (`U+200C`).
- Bidi control characters (`U+061C`, `U+200E`, `U+200F`, `U+202A`–`U+202E`, `U+2066`–`U+2069`).

No arbitrary combining-mark stripping occurs. The Unicode data version is pinned in `drivers.lock.json`.

## Collisions and Diagnostics

- If a lossy profile causes a selector to match more than one element, Fahis returns `AMBIGUOUS_SELECTOR` and does not dispatch an action.
- For non-sensitive elements, observations report `hasBidiControls: true` when bidi controls are present and `mixedScript: true` when letters from more than one Unicode script appear. Both flags are diagnostic and omitted for sensitive content.
