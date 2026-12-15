package action

import (
	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/selector"
)

// InheritMatch fills every omitted match profile of a with p: selector text and name values (target, predicate
// selector, predicate other, within atoms), the match of a text predicate, and every except item of a digits
// predicate. a must be private to the caller (freshly decoded or cloned); a profile that is set is kept.
func (a *Action) InheritMatch(p arabic.Profile) {
	var sels []*selector.Selector
	if a.Target != nil && a.Target.Selector != nil {
		sels = append(sels, a.Target.Selector)
	}
	if a.Until != nil {
		sels = append(sels, &a.Until.Selector)
	}
	if a.Predicate != nil {
		sels = append(sels, &a.Predicate.Selector)
		if a.Predicate.Other != nil {
			sels = append(sels, a.Predicate.Other)
		}
	}
	for _, sel := range sels {
		atoms := []*selector.Atom{&sel.Atom}
		if sel.Within != nil {
			atoms = append(atoms, sel.Within)
		}
		for _, at := range atoms {
			if at.Text != nil && at.Text.Match == "" {
				at.Text.Match = p
			}
			if at.Name != nil && at.Name.Match == "" {
				at.Name.Match = p
			}
			if at.Label != nil && at.Label.Match == "" {
				at.Label.Match = p
			}
		}
	}
	if a.Predicate == nil {
		return
	}
	if a.Predicate.Kind == assertion.KindText && a.Predicate.Match == "" {
		a.Predicate.Match = p
	}
	if a.Predicate.Kind == assertion.KindDigits {
		for i := range a.Predicate.Except {
			if a.Predicate.Except[i].Match == "" {
				a.Predicate.Except[i].Match = p
			}
		}
	}
}
