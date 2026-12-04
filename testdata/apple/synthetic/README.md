# Synthetic WDA XML fixtures

Hand-written for the Apple source parser (T55). They contain no personal data and no real app output; the shape follows
the attribute list of WebDriverAgent `FBXPath.m` (appium-webdriveragent 16.16.0).

WDA attributes used: `type`, `name`, `label`, `value`, `placeholderValue`, `enabled`, `visible`, `x`, `y`, `width`,
`height`, `index`; `focused` and `selected` only in `tvos_cards.xml`. Coordinates are points: parse iOS files with
scale 3 (393 x 852 points) and tvOS with scale 1 (1920 x 1080).

- `ios_login_ar.xml`: right-to-left Arabic login screen (title, email field, secure field, button with identifier `login_button`).
- `ios_login_en.xml`: the same screen in English.
- `tvos_cards.xml`: six cells, the second one focused.
- `dtd.xml`: has a `<!DOCTYPE` with an entity; must be rejected.
- `not_xcui.xml`: a `<div>` root; must be rejected.
