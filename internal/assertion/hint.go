package assertion

import "github.com/pinsay-dev/fahis/internal/snapshot"

// NameHint is appended to a failed text assertion whose unique subject has no text but has an accessible name.
const NameHint = " (the element has no text; its accessible name is set: use a name selector with exists or visible)"

// HintFor returns NameHint when c is an unsatisfied text check whose unique subject in snap has empty text and a
// non-empty name, else "". It never includes an element value.
func HintFor(c Check, snap *snapshot.Snapshot) string {
	if c.Kind != KindText || c.Satisfied || c.Subject == "" || snap == nil {
		return ""
	}
	for i := range snap.Elements {
		if snap.Elements[i].Ref == c.Subject {
			if snap.Elements[i].Text == "" && snap.Elements[i].Name != "" {
				return NameHint
			}
			return ""
		}
	}
	return ""
}
