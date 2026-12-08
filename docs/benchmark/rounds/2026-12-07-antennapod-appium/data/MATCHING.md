# How each tool matches text
- Espresso `withText(R.string.x)` compares the view's text with the resource string by equality.
- Fahis compares the whole text under its default `ar` profile: it folds diacritics, alef forms, teh marbuta, digits
  and whitespace first (`docs/en/arabic-profiles.md` in the Fahis repo).
- Maestro `text` is a regular expression over the text or the content description; the ports escape inserted values.
- So F9 (إلغاء against الغاء) matches in Fahis and not in Espresso or Maestro.
- Absence: Espresso `doesNotExist()` = not in the view hierarchy; Fahis `absent` = no element in the accessibility
  tree; Maestro `assertNotVisible` = absent or not visible. PARITY.tsv labels these rows
  `blackbox:absent-vs-not-in-hierarchy`.
- BY_DESIGN.tsv lists the (tool, locale, method) cells that cannot pass by the test's own design.
