package compiler

import (
	"testing"

	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

func evidenceSnap(target distiller.Element) *snapshot.Snapshot {
	other := distiller.Element{Role: "button", Name: "Other", Visible: true, Enabled: true, ParentIndex: -1}
	target.Visible, target.Enabled, target.ParentIndex = true, true, -1
	return &snapshot.Snapshot{Elements: []distiller.Element{other, target}}
}

func TestEvidenceUniqueByHonoursSensitiveAndIDRedacted(t *testing.T) {
	cases := []struct {
		name string
		el   distiller.Element
		want string
	}{
		{"sensitive keeps resourceId", distiller.Element{Role: "input", ResourceID: "app:id/pass", Sensitive: true}, "resourceId"},
		{"sensitive keeps accessibilityId", distiller.Element{Role: "input", AccessibilityID: "pass", Sensitive: true}, "accessibilityId"},
		{"redacted ids are not evidence", distiller.Element{Role: "input", ResourceID: "app:id/pass", AccessibilityID: "pass", Name: "Pass", IDRedacted: true}, ""},
		{"redacted ids and no text", distiller.Element{Role: "input", ResourceID: "app:id/pass", AccessibilityID: "pass", IDRedacted: true}, ""},
		{"sensitive with only role+name unique", distiller.Element{Role: "input", Name: "Password", Sensitive: true}, ""},
	}
	for _, c := range cases {
		snap := evidenceSnap(c.el)
		if got := EvidenceOf(snap, 1, arabic.Exact, "").UniqueBy; got != c.want {
			t.Errorf("%s: UniqueBy = %q, want %q", c.name, got, c.want)
		}
	}
}
