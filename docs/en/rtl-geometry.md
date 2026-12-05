---
topic: rtl-geometry
title: RTL and Screen Geometry
---

# RTL and Screen Geometry

Fahis reports where an element is drawn in physical screen coordinates, and it navigates a screen in logical order. These are two different things. This page says which one follows the screen and which one follows the layout direction, and what the reported bounds do not prove.

## 1. Physical Directions Are Fixed

Physical directions are fixed screen directions. A left swipe moves toward the left edge of the screen, and a right swipe moves toward the right edge, in every language and in every layout direction. The DPAD keys on a TV keep their physical meaning as well. A test that swipes left in an Arabic screen swipes left on the device.

## 2. Logical Navigation Follows the Layout

Logical navigation follows the layout direction of the container. This covers `next` and `previous`, and the start and end of a container. In a right-to-left (RTL) container, `next` is the element that comes after the current one in reading order, which is to its left. Use logical navigation when a test means "the next item", and use a physical swipe when it means a fixed direction on the screen.

## 3. The Direction May Be Unknown

A container's `layoutDirection` may be `unknown`. On Android with UIAutomator2 (UIA2), the accessibility tree does not report the direction of each element. This is decision D51. Fahis reports `unknown` in that case rather than guess. Do not write a test whose result depends on logical order inside a container whose direction is `unknown`.

## 4. Bounds Are Not Glyph Correctness

Bounds show where an element is drawn. They do not show that its Arabic text is shaped correctly, that its characters are in the right order, or that mixed-direction text reads correctly. A test can pass on bounds while the glyphs are wrong. This is decision D23. For text checks, use the matching profile in [Arabic Matching Profiles](arabic-profiles.md), and see [Unicode Input](unicode-input.md) for typing Arabic text on Android.

## 5. Checking RTL and Truncation on Native Android and iOS

On native Android and iOS the predicates `layout_direction` and `no_overflow` are unsupported: they return `UNSUPPORTED_CAPABILITY` (see [Waits and Assertions](waits-assertions.md#predicate-kinds)), so a test that uses them fails there. Do not put them in a native test. Check the same things from what the screen does report:

- **Right-to-left layout:** compare positions with the physical `relation` predicate. In an RTL screen the toolbar title is right of the navigation icon (`right_of`), and a leading icon is right of its text. Add `within_bounds` to prove a label stays inside its row or card.
- **Truncation:** assert the label's full text with `text` and `expected` (the profile `exact` shows differences the `ar` profile folds). A label that shows a shorter or different string than expected fails, and the failure message shows both texts. A failed step also stores the failure screenshot (`privacy.failureScreenshots`, `masked` by default; see [Negative Tests](negative-tests.md#the-failure-screenshot)), so look at it. The check compares the text the screen reports: a label drawn with an ellipsis whose full text is still reported passes, which is why `within_bounds` and the screenshot matter.

```yaml fahis
schemaVersion: 1
name: Settings screen is laid out right to left
status: validated
platforms: [android]
app:
  android: dev.pinsay.fahis.demo
setup:
  locale: ar
steps:
  - id: title-right-of-nav-icon
    assert:
      predicate:
        kind: relation
        selector:
          accessibilityId: toolbar-title
        other:
          accessibilityId: toolbar-nav-icon
        relation: right_of
  - id: icon-right-of-text
    assert:
      predicate:
        kind: relation
        selector:
          accessibilityId: row-icon
        other:
          accessibilityId: row-label
        relation: right_of
  - id: label-inside-row
    assert:
      predicate:
        kind: within_bounds
        selector:
          accessibilityId: row-label
        other:
          accessibilityId: row
  - id: label-not-truncated
    assert:
      predicate:
        kind: text
        selector:
          accessibilityId: row-label
        expected: "التحكم الأبوي في التطبيقات"
        match: exact
```

Use the app's own IDs. If an element has no stable ID, select it by `role` with `name` or `text` ([YAML Tests](yaml-tests.md#steps)).
