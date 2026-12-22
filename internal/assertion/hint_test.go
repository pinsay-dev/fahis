package assertion

import (
	"testing"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
)

func TestHintFor(t *testing.T) {
	const ref = "snap_0001:1"
	named := rtlEl("btn", "", driver.Bounds{0, 0, 10, 10})
	named.Name = "Submit"
	withText := rtlEl("btn", "Login", driver.Bounds{0, 0, 10, 10})
	withText.Name = "Login"
	unnamed := rtlEl("btn", "", driver.Bounds{0, 0, 10, 10})
	sensitive := rtlEl("pw", "[REDACTED]", driver.Bounds{0, 0, 10, 10})
	sensitive.Sensitive = true
	sensitive.Name = "Password"

	textCheck := func(subject string, satisfied bool) Check {
		return Check{Kind: KindText, Satisfied: satisfied, Subject: subject}
	}
	tests := []struct {
		name  string
		check Check
		snap  bool
		els   []distiller.Element
		want  string
	}{
		{"non-text kind", Check{Kind: KindExists, Subject: ref}, true, []distiller.Element{named}, ""},
		{"satisfied check", textCheck(ref, true), true, []distiller.Element{named}, ""},
		{"no unique subject", textCheck("", false), true, []distiller.Element{named}, ""},
		{"nil snapshot", textCheck(ref, false), false, nil, ""},
		{"subject not in snapshot", textCheck("snap_0001:9", false), true, []distiller.Element{named}, ""},
		{"empty text with name", textCheck(ref, false), true, []distiller.Element{named}, NameHint},
		{"non-empty text", textCheck(ref, false), true, []distiller.Element{withText}, ""},
		{"empty text without name", textCheck(ref, false), true, []distiller.Element{unnamed}, ""},
		{"sensitive subject", textCheck(ref, false), true, []distiller.Element{sensitive}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := snap(driver.Android, tc.els...)
			if !tc.snap {
				s = nil
			}
			if got := HintFor(tc.check, s); got != tc.want {
				t.Fatalf("HintFor = %q, want %q", got, tc.want)
			}
		})
	}
}

// nested builds a focused card with a label inside it (and a grandchild label), and a second card with its own label.
func focusTree() []distiller.Element {
	card := rtlEl("card", "", driver.Bounds{0, 0, 100, 100})
	card.Key, card.Focused = "k1", bp(true)
	label := rtlEl("label", "Title", driver.Bounds{0, 0, 50, 10})
	label.Key, label.ParentKey, label.Focused = "k2", "k1", bp(false)
	row := rtlEl("row", "", driver.Bounds{0, 20, 50, 40})
	row.Key, row.ParentKey, row.Focused = "k3", "k1", bp(false)
	deep := rtlEl("deep", "Deep", driver.Bounds{0, 20, 50, 30})
	deep.Key, deep.ParentKey, deep.Focused = "k4", "k3", bp(false)
	card2 := rtlEl("card2", "", driver.Bounds{0, 200, 100, 300})
	card2.Key, card2.Focused = "k5", bp(false)
	other := rtlEl("other", "Other", driver.Bounds{0, 200, 50, 210})
	other.Key, other.ParentKey, other.Focused = "k6", "k5", bp(false)
	return []distiller.Element{card, label, row, deep, card2, other}
}

func TestHintForFocused(t *testing.T) {
	check := func(subject string, satisfied bool) Check {
		return Check{Kind: KindFocused, Satisfied: satisfied, Subject: subject}
	}
	tests := []struct {
		name  string
		check Check
		want  string
	}{
		{"label child of a focused container", check("snap_0001:2", false), FocusHint},
		{"grandchild", check("snap_0001:4", false), FocusHint},
		{"label in another card", check("snap_0001:6", false), ""},
		{"satisfied", check("snap_0001:1", true), ""},
		{"ambiguous, no subject", check("", false), ""},
		{"the focused element itself", check("snap_0001:1", false), ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := HintFor(tc.check, snap(driver.Android, focusTree()...)); got != tc.want {
				t.Fatalf("HintFor = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestHintForFocusedTerminatesOnParentCycle(t *testing.T) {
	a := rtlEl("a", "A", driver.Bounds{0, 0, 10, 10})
	a.Key, a.ParentKey, a.Focused = "k1", "k2", bp(false)
	b := rtlEl("b", "B", driver.Bounds{0, 0, 10, 10})
	b.Key, b.ParentKey, b.Focused = "k2", "k1", bp(false)
	if got := HintFor(Check{Kind: KindFocused, Subject: "snap_0001:1"}, snap(driver.Android, a, b)); got != "" {
		t.Fatalf("HintFor = %q", got)
	}
}

// A phone reports every element on the focus path as focused: with two nested focused containers the hint names
// the path form, not the single-focus one.
func TestHintForFocusedPath(t *testing.T) {
	outer := rtlEl("outer", "", driver.Bounds{0, 0, 200, 200})
	outer.Key, outer.Focused = "k1", bp(true)
	card := rtlEl("card", "", driver.Bounds{0, 0, 100, 100})
	card.Key, card.ParentKey, card.Focused = "k2", "k1", bp(true)
	label := rtlEl("label", "Title", driver.Bounds{0, 0, 50, 10})
	label.Key, label.ParentKey, label.Focused = "k3", "k2", bp(false)
	got := HintFor(Check{Kind: KindFocused, Subject: "snap_0001:3"}, snap(driver.Android, outer, card, label))
	if got != FocusPathHint {
		t.Fatalf("HintFor = %q, want %q", got, FocusPathHint)
	}
}
