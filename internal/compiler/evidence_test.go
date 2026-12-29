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
		{"sensitive with only role+name unique", distiller.Element{Role: "input", Name: "Password", Sensitive: true}, "role"},
	}
	for _, c := range cases {
		snap := evidenceSnap(c.el)
		if got := EvidenceOf(snap, 1, arabic.Exact, "").UniqueBy; got != c.want {
			t.Errorf("%s: UniqueBy = %q, want %q", c.name, got, c.want)
		}
	}
}

// fieldSnap builds a snapshot from (role, parent, mutator) rows so a test can say where each field sits.
func fieldSnap(els ...distiller.Element) *snapshot.Snapshot {
	for i := range els {
		els[i].Visible, els[i].Enabled = true, true
	}
	return &snapshot.Snapshot{Elements: els}
}

func TestEvidenceNeverUsesAFieldsText(t *testing.T) {
	box := func(id string) distiller.Element {
		return distiller.Element{Role: "container", AccessibilityID: id, ParentIndex: -1}
	}
	input := func(parent int, text, name string) distiller.Element {
		return distiller.Element{Role: "input", Text: text, Name: name, ParentIndex: parent}
	}
	cases := []struct {
		name       string
		snap       *snapshot.Snapshot
		idx        int
		want       string
		wantWithin string
	}{
		{"input unique by text only is found by its place", fieldSnap(
			distiller.Element{Role: "button", Name: "Other", ParentIndex: -1}, input(-1, "hello", "")), 1, "role", ""},
		{"two inputs, each in a parent with an id", fieldSnap(
			box("a"), input(0, "same", ""), box("b"), input(2, "same", "")), 3, "role+within", "b"},
		{"two inputs in one parent", fieldSnap(
			box("a"), input(0, "one", ""), input(0, "two", "")), 1, "", ""},
		{"an input whose name is its text", fieldSnap(
			box("a"), input(0, "same", "same"), input(0, "other", "other")), 1, "", ""},
		{"an input whose name contains its text", fieldSnap(
			box("a"), input(0, "mail", "your mail"), input(0, "x", "y")), 1, "", ""},
		{"an input with its own name keeps role+name", fieldSnap(
			box("a"), input(0, "typed", "Email"), input(0, "typed", "Phone")), 1, "role+name", ""},
		{"a button by text stays role+text", fieldSnap(
			distiller.Element{Role: "button", Text: "Go", ParentIndex: -1},
			distiller.Element{Role: "button", Text: "Stop", ParentIndex: -1}), 0, "role+text", ""},
		{"a redacted-id input has no place", fieldSnap(
			distiller.Element{Role: "input", Text: "x", IDRedacted: true, ParentIndex: -1}), 0, "", ""},
	}
	for _, c := range cases {
		ev := EvidenceOf(c.snap, c.idx, arabic.Exact, "")
		if ev.UniqueBy != c.want {
			t.Errorf("%s: UniqueBy = %q, want %q", c.name, ev.UniqueBy, c.want)
		}
		got := ""
		if ev.Within != nil {
			got = ev.Within.AccessibilityID
		}
		if got != c.wantWithin {
			t.Errorf("%s: Within id = %q, want %q", c.name, got, c.wantWithin)
		}
	}
}
