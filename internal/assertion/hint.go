package assertion

import "github.com/pinsay-dev/fahis/internal/snapshot"

// NameHint is appended to a failed text assertion whose unique subject has no text but has an accessible name.
const NameHint = " (the element has no text; its accessible name is set: use a name selector with exists or visible)"

// FocusHint is appended to a failed focused check whose unique subject lies inside the focused element.
const FocusHint = ` (this element does not have focus itself: it is inside the focused element. To check what the focused element shows, use within_bounds with other: {resourceIdRegex: ".*", state: {focused: true}})`

// AmbiguousHint is appended to a failed check whose selector matches several elements, OtherAmbiguousHint when the
// other selector does. A dialog that opens over a card that stays lit is the usual case. Fahis never picks one of the
// matches itself: which one is on top is not known from the element list, so it could judge the wrong one.
const (
	AmbiguousHint      = ` (the selector matches several elements; to look inside one container only, such as an open dialog, add within to it: within: {resourceId: "<the dialog's id>"})`
	OtherAmbiguousHint = ` (the other selector matches several elements; to look inside one container only, such as an open dialog, add within to it, and to the selector too when its element is in there: within: {resourceId: "<the dialog's id>"})`
)

// ManyFocusedHint is appended when a call needs the one focused element and the screen has several.
const ManyFocusedHint = ` (such as a dialog over a card that stays lit); to check the one in the dialog, use the selector {resourceIdRegex: ".*", state: {focused: true}, within: {resourceId: "<the dialog's id>"}}`

// HintFor returns AmbiguousHint or OtherAmbiguousHint when c is unsatisfied because a selector matches several elements, NameHint when c is an unsatisfied text check whose unique subject in snap has empty text and a
// non-empty name, FocusHint when c is an unsatisfied focused check whose unique subject has a focused ancestor (FocusPathHint instead of
// FocusHint when the screen reports several focused elements), else "".
// It never includes an element value.
func HintFor(c Check, snap *snapshot.Snapshot) string {
	if c.Satisfied || snap == nil {
		return ""
	}
	switch c.Reason {
	case reasonAmbiguous:
		return AmbiguousHint
	case reasonOtherAmbiguous:
		return OtherAmbiguousHint
	}
	if c.Subject == "" {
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
