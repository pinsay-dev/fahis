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
