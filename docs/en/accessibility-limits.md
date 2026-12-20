---
topic: accessibility-limits
title: Accessibility Limits
---

# Accessibility Limits

Fahis drives an app through its accessibility tree, the same tree that screen readers use. What Fahis can target and read is limited by what that tree exposes. This page lists those limits.

## 1. Elements Without Labels or Identifiers

An element without a label or an identifier is hard to target. Fahis can then match it only by its position or by text that may change, and a test breaks when the layout changes. Give each control that a test uses a label or a stable identifier.

## 2. Flutter Needs Semantics Identifiers

A Flutter widget is visible to Fahis only when Flutter publishes it to the accessibility tree. A widget that a test must reach needs an identifier, set with `Semantics(identifier: …)`. Without it, the widget may be missing from the tree that Fahis reads.

## 3. WebView Content Depends on the WebView

Content inside a WebView depends on the accessibility tree that the WebView exposes. If the web page does not expose its elements to that tree, Fahis cannot target them, whatever the page looks like on screen.

## 4. Fahis Is Not an Accessibility Audit Tool

Fahis is not an accessibility audit tool. A passing test shows that a flow ran and produced the expected result. It does not show that the screen meets WCAG or any other accessibility standard. Use a dedicated audit for conformance.

## 5. TV Focus Limits

On TV, focus moves with DPAD keys, and what Fahis can see of focus depends on the platform. The capabilities that Fahis detects on each TV path are listed in [TV Compatibility](tv-compatibility.md), and the Android TV details are in [Android TV](android-tv.md).

## 6. iOS: Touchable Layers Outside the Tree

On iOS, Fahis sees only what the accessibility tree contains, and so does XCTest's check that an element can be tapped. A layer that only takes touches (for example a SwiftUI view with only `.onTapGesture`, or a UIKit view with only a gesture recognizer) is not in that tree. When such a layer lies over the target, even a see-through one, Fahis sees the target as uncovered, the tap goes to the layer, and the `tap` step passes. Fahis cannot detect this before the tap. In `fahis run`, a `tap` on an element after which the app's tree does not change within about 1 second still passes, with the warning `the screen did not change within about 1 s of the tap` in `run.json` and the report. A tap that rightly changes nothing on screen gets the same warning. The check is skipped in the last 11 seconds of a test attempt's time (`--timeout`), so the warning can be missing there. After an important tap, assert something that only that tap causes. A cover that is in the accessibility tree (a button, or a layer marked as one) hides the target from the tree, and the tap fails with `ELEMENT_NOT_FOUND`.
