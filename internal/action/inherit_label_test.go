package action

import (
	"testing"

	"github.com/pinsay-dev/fahis/internal/selector"
)

func TestInheritMatchFillsLabel(t *testing.T) {
	a := &Action{Target: &Target{Selector: &selector.Selector{
		Atom:   selector.Atom{Label: &selector.TextMatch{Value: "x"}},
		Within: &selector.Atom{Label: &selector.TextMatch{Value: "w"}},
	}}}
	a.InheritMatch("exact")
	s := a.Target.Selector
	if s.Label.Match != "exact" || s.Within.Label.Match != "exact" {
		t.Fatalf("label match = %q, within label match = %q, want exact", s.Label.Match, s.Within.Label.Match)
	}
	k := &Action{Target: &Target{Selector: &selector.Selector{Atom: selector.Atom{Label: &selector.TextMatch{Value: "x", Match: "nfc"}}}}}
	k.InheritMatch("exact")
	if got := k.Target.Selector.Label.Match; got != "nfc" {
		t.Fatalf("a label that sets its match was changed to %q", got)
	}
}
