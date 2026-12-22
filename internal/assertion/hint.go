package assertion

import "github.com/pinsay-dev/fahis/internal/snapshot"

// NameHint is appended to a failed text assertion whose unique subject has no text but has an accessible name.
const NameHint = " (the element has no text; its accessible name is set: use a name selector with exists or visible)"

// FocusHint is appended to a failed focused check whose unique subject lies inside the focused element.
const FocusHint = ` (this element does not have focus itself: it is inside the focused element. To check what the focused element shows, use within_bounds with other: {resourceIdRegex: ".*", state: {focused: true}})`

// HintFor returns NameHint when c is an unsatisfied text check whose unique subject in snap has empty text and a
// non-empty name, FocusHint when c is an unsatisfied focused check whose unique subject has a focused ancestor (FocusPathHint instead of
// FocusHint when the screen reports several focused elements), else "".
// It never includes an element value.
func HintFor(c Check, snap *snapshot.Snapshot) string {
	if c.Satisfied || c.Subject == "" || snap == nil {
		return ""
	}
	switch c.Kind {
	case KindText:
		for i := range snap.Elements {
			if snap.Elements[i].Ref == c.Subject {
				if snap.Elements[i].Text == "" && snap.Elements[i].Name != "" {
					return NameHint
				}
				return ""
			}
		}
	case KindFocused:
		return focusHint(c.Subject, snap)
	}
	return ""
}

// focusHint returns FocusHint when an ancestor of the element with ref is focused and it is the only focused element,
// FocusPathHint when the screen reports several.
func focusHint(ref string, snap *snapshot.Snapshot) string {
	byKey := make(map[string]int, len(snap.Elements))
	at, focused := -1, 0
	for i := range snap.Elements {
		byKey[snap.Elements[i].Key] = i
		if f := snap.Elements[i].Focused; f != nil && *f {
			focused++
		}
		if snap.Elements[i].Ref == ref {
			at = i
		}
	}
	if at < 0 {
		return ""
	}
	for steps, cur := 0, at; steps < len(snap.Elements); steps++ {
		parent, ok := byKey[snap.Elements[cur].ParentKey]
		if snap.Elements[cur].ParentKey == "" || !ok {
			return ""
		}
		if f := snap.Elements[parent].Focused; f != nil && *f {
			if focused > 1 {
				return FocusPathHint
			}
			return FocusHint
		}
		cur = parent
	}
	return ""
}

// FocusPathHint is appended instead of FocusHint when the screen reports several focused elements (a phone reports
// every element on the focus path), so the FocusHint selector would match more than one.
const FocusPathHint = " (this element does not have focus itself: it is inside a focused element. To check what that element shows, use within_bounds with the element as other)"
