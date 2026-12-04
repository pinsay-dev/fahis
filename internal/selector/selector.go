// Package selector implements strict element selectors and cardinality enforcement (SPEC §9.1, §10.1, §13.1).
package selector

import (
	"fmt"

	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// TextMatch matches a text or name field under a Fahis matching profile.
type TextMatch struct {
	Value string         `json:"value"`
	Match arabic.Profile `json:"match,omitempty"`
}

// Atom holds the identity and role constraints of a selector or a nonrecursive ancestor selector.
type Atom struct {
	ResourceID      string     `json:"resourceId,omitempty"`
	AccessibilityID string     `json:"accessibilityId,omitempty"`
	Role            string     `json:"role,omitempty"`
	Text            *TextMatch `json:"text,omitempty"`
	Name            *TextMatch `json:"name,omitempty"`
}

// State constrains boolean element state fields.
type State struct {
	Enabled  *bool `json:"enabled,omitempty"`
	Visible  *bool `json:"visible,omitempty"`
	Focused  *bool `json:"focused,omitempty"`
	Checked  *bool `json:"checked,omitempty"`
	Selected *bool `json:"selected,omitempty"`
}

// Selector combines atom fields, an optional ancestor constraint, and optional state constraints with AND.
type Selector struct {
	Atom
	Within *Atom  `json:"within,omitempty"`
	State  *State `json:"state,omitempty"`
}

// Validate checks that s satisfies SPEC §9.1 and §10.1 selector constraints.
func (s Selector) Validate() error {
	if err := validateAtom(s.Atom, "selector"); err != nil {
		return err
	}
	if s.Within != nil {
		if err := validateAtom(*s.Within, "within"); err != nil {
			return err
		}
	}
	if s.State != nil {
		if s.State.Enabled == nil && s.State.Visible == nil && s.State.Focused == nil &&
			s.State.Checked == nil && s.State.Selected == nil {
			return errcode.New(errcode.InvalidInput, "selector state must set at least one field")
		}
	}
	return nil
}

func validateAtom(a Atom, label string) error {
	if a.ResourceID == "" && a.AccessibilityID == "" && a.Role == "" && a.Text == nil && a.Name == nil {
		return errcode.New(errcode.InvalidInput, label+" must set at least one of resourceId, accessibilityId, role, text, name")
	}
	if a.Role != "" && !distiller.Role(a.Role).Valid() {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("%s has unknown role: %s", label, a.Role))
	}
	if a.Text != nil {
		if _, err := arabic.ParseProfile(string(a.Text.Match)); err != nil {
			return err
		}
	}
	if a.Name != nil {
		if _, err := arabic.ParseProfile(string(a.Name.Match)); err != nil {
			return err
		}
	}
	return nil
}

// Find returns the indices of all elements in els that match s, in element order.
func Find(s Selector, els []distiller.Element) []int {
	var matches []int
	for i := range els {
		if matchSelector(s, i, els) {
			matches = append(matches, i)
		}
	}
	return matches
}

// Resolve validates s and returns the single matching element index, or an error if zero or multiple match.
func Resolve(s Selector, els []distiller.Element) (int, error) {
	if err := s.Validate(); err != nil {
		return -1, err
	}
	matches := Find(s, els)
	if len(matches) == 0 {
		return -1, errcode.New(errcode.ElementNotFound, "selector matched 0 elements")
	}
	if len(matches) > 1 {
		msg := fmt.Sprintf("selector matched %d elements", len(matches))
		textCollision := s.Text != nil && matchProfile(s.Text.Match).Lossy() && hasDistinctValues(matches, els, elementText)
		nameCollision := s.Name != nil && matchProfile(s.Name.Match).Lossy() && hasDistinctValues(matches, els, elementName)
		if textCollision || nameCollision {
			msg += ": normalization made distinct texts equal"
		}
		return -1, errcode.New(errcode.AmbiguousSelector, msg)
	}
	return matches[0], nil
}

func matchSelector(s Selector, idx int, els []distiller.Element) bool {
	el := els[idx]
	if !matchAtom(s.Atom, el) {
		return false
	}
	if s.State != nil && !matchState(*s.State, el) {
		return false
	}
	if s.Within != nil && !matchesWithin(*s.Within, idx, els) {
		return false
	}
	return true
}

func matchAtom(a Atom, el distiller.Element) bool {
	if a.ResourceID != "" && el.ResourceID != a.ResourceID {
		return false
	}
	if a.AccessibilityID != "" && el.AccessibilityID != a.AccessibilityID {
		return false
	}
	if a.Role != "" && string(el.Role) != a.Role {
		return false
	}
	if a.Text != nil && !arabic.Equal(matchProfile(a.Text.Match), a.Text.Value, elementText(el)) {
		return false
	}
	if a.Name != nil && !arabic.Equal(matchProfile(a.Name.Match), a.Name.Value, elementName(el)) {
		return false
	}
	return true
}

func matchState(st State, el distiller.Element) bool {
	if st.Enabled != nil && el.Enabled != *st.Enabled {
		return false
	}
	if st.Visible != nil && el.Visible != *st.Visible {
		return false
	}
	if st.Focused != nil && (el.Focused == nil || *el.Focused != *st.Focused) {
		return false
	}
	if st.Checked != nil && (el.Checked == nil || *el.Checked != *st.Checked) {
		return false
	}
	if st.Selected != nil && (el.Selected == nil || *el.Selected != *st.Selected) {
		return false
	}
	return true
}

func matchesWithin(a Atom, idx int, els []distiller.Element) bool {
	parent := els[idx].ParentIndex
	for steps := 0; parent >= 0 && parent < len(els) && steps < len(els); steps++ {
		if parent == idx {
			break
		}
		if matchAtom(a, els[parent]) {
			return true
		}
		parent = els[parent].ParentIndex
	}
	return false
}

func matchProfile(p arabic.Profile) arabic.Profile {
	if p == "" {
		return arabic.Exact
	}
	return p
}

func elementText(el distiller.Element) string {
	if el.FullText != "" {
		return el.FullText
	}
	return el.Text
}

func elementName(el distiller.Element) string {
	if el.FullName != "" {
		return el.FullName
	}
	return el.Name
}

func hasDistinctValues(matches []int, els []distiller.Element, get func(distiller.Element) string) bool {
	if len(matches) < 2 {
		return false
	}
	first := get(els[matches[0]])
	for _, idx := range matches[1:] {
		if get(els[idx]) != first {
			return true
		}
	}
	return false
}
