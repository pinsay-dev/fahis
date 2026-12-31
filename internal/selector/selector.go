// Package selector implements strict element selectors and cardinality enforcement (SPEC §9.1, §10.1, §13.1).
package selector

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// Atom holds the identity and role constraints of a selector or a nonrecursive ancestor selector.
type Atom struct {
	ResourceID           string     `json:"resourceId,omitempty"`
	ResourceIDRegex      string     `json:"resourceIdRegex,omitempty"`
	AccessibilityID      string     `json:"accessibilityId,omitempty"`
	AccessibilityIDRegex string     `json:"accessibilityIdRegex,omitempty"`
	Role                 string     `json:"role,omitempty"`
	Text                 *TextMatch `json:"text,omitempty"`
	Name                 *TextMatch `json:"name,omitempty"`
	Label                *TextMatch `json:"label,omitempty"`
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
	if a.ResourceID == "" && a.ResourceIDRegex == "" && a.AccessibilityID == "" && a.AccessibilityIDRegex == "" &&
		a.Role == "" && a.Text == nil && a.Name == nil && a.Label == nil {
		return errcode.New(errcode.InvalidInput, label+" must set at least one of resourceId, resourceIdRegex, accessibilityId, accessibilityIdRegex, role, text, name, label")
	}
	if a.ResourceID != "" && a.ResourceIDRegex != "" {
		return errcode.New(errcode.InvalidInput, label+" must not set both resourceId and resourceIdRegex")
	}
	if a.AccessibilityID != "" && a.AccessibilityIDRegex != "" {
		return errcode.New(errcode.InvalidInput, label+" must not set both accessibilityId and accessibilityIdRegex")
	}
	for name, pat := range map[string]string{"resourceIdRegex": a.ResourceIDRegex, "accessibilityIdRegex": a.AccessibilityIDRegex} {
		if pat == "" {
			continue
		}
		if l := len(pat); l > maxRegexBytes {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("%s %s must be 1 to 1024 bytes", label, name))
		}
		if _, err := regexp.Compile("^(?:" + pat + ")$"); err != nil {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("%s %s: invalid regex: %v", label, name, err))
		}
	}
	if a.Role != "" && !distiller.Role(a.Role).Valid() {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("%s has unknown role: %s", label, a.Role))
	}
	if a.Text != nil {
		if err := a.Text.Validate(); err != nil {
			return errcode.New(errcode.CodeOf(err), label+" text: "+errMsg(err))
		}
	}
	if a.Name != nil {
		if err := a.Name.Validate(); err != nil {
			return errcode.New(errcode.CodeOf(err), label+" name: "+errMsg(err))
		}
	}
	if a.Label != nil {
		if err := a.Label.Validate(); err != nil {
			return errcode.New(errcode.CodeOf(err), label+" label: "+errMsg(err))
		}
	}
	return nil
}

func errMsg(err error) string {
	if e, ok := errcode.As(err); ok {
		return e.Message
	}
	return err.Error()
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
		msg := "selector matched 0 elements"
		if returnKeyLeftOut(s, els) {
			msg += "; " + ReturnKeyHint
		}
		return -1, errcode.New(errcode.ElementNotFound, msg)
	}
	if len(matches) > 1 {
		labelCollision := s.Label != nil && matchProfile(s.Label.Match).Lossy() && hasDistinctValues(matches, els, labelValue(s.Label))
		// A control and its own label may differ only in whitespace or bidi marks: that is not a collision.
		chainCollision := s.Label != nil && matchProfile(s.Label.Match).Lossy() && hasDistinctValues(matches, els, func(el distiller.Element) string { return lightFold(labelValue(s.Label)(el)) })
		if s.Label != nil && !chainCollision && onOneChain(matches, els) {
			return matches[len(matches)-1], nil
		}
		msg := fmt.Sprintf("selector matched %d elements", len(matches))
		textCollision := s.Text != nil && matchProfile(s.Text.Match).Lossy() && hasDistinctValues(matches, els, elementText)
		nameCollision := s.Name != nil && matchProfile(s.Name.Match).Lossy() && hasDistinctValues(matches, els, elementName)
		if textCollision || nameCollision || labelCollision {
			msg += ": normalization made distinct texts equal"
		}
		return -1, errcode.New(errcode.AmbiguousSelector, msg)
	}
	return matches[0], nil
}

// ReturnKeyHint ends the message of an ELEMENT_NOT_FOUND when iOS left the keyboard's Return key out of its tree.
const ReturnKeyHint = "iOS did not report the Return key of the keyboard (Done, Go, Search, Send); if you meant that key, use press_key with key enter"

// returnKeyLeftOut reports whether s is just the id of the iPhone keyboard's Return key and els show the iOS fault that
// loses it: with a right-to-left layout iOS can list the keyboard's "more" key twice, with one frame, and no Return key.
// Elements read through a remote worker carry no class, so they never show it.
func returnKeyLeftOut(s Selector, els []distiller.Element) bool {
	switch s.AccessibilityID {
	case "Done", "Go", "Search", "Send", "Return":
	default:
		return false
	}
	bare := Selector{Atom: Atom{AccessibilityID: s.AccessibilityID, Role: s.Role}}
	if s != bare || (s.Role != "" && s.Role != string(distiller.RoleButton)) {
		return false // the selector asks for more than the key: it means an element of the app
	}
	var more []driver.Bounds
	for _, el := range els {
		if el.AccessibilityID != "more" || el.Identity.Class != "XCUIElementTypeKey" {
			continue
		}
		if slices.Contains(more, el.Bounds) {
			return true
		}
		more = append(more, el.Bounds)
	}
	return false
}

// onOneChain reports whether every match is an ancestor of the next one: a control and its own label.
func onOneChain(matches []int, els []distiller.Element) bool {
	for i := 1; i < len(matches); i++ {
		if !isAncestor(matches[i-1], matches[i], els) {
			return false
		}
	}
	return true
}

func isAncestor(anc, idx int, els []distiller.Element) bool {
	parent := els[idx].ParentIndex
	for steps := 0; parent >= 0 && parent < len(els) && steps < len(els); steps++ {
		if parent == anc {
			return true
		}
		parent = els[parent].ParentIndex
	}
	return false
}

// lightFold collapses whitespace runs to one space, trims, and drops bidi controls; it folds no letters.
func lightFold(v string) string {
	v = strings.Map(func(r rune) rune {
		if arabic.IsBidiControl(r) {
			return -1
		}
		return r
	}, v)
	return strings.Join(strings.Fields(v), " ")
}

func labelValue(m *TextMatch) func(distiller.Element) string {
	return func(el distiller.Element) string {
		if m.Matches(elementText(el)) {
			return elementText(el)
		}
		return elementName(el)
	}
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
	if a.ResourceIDRegex != "" {
		if re := cachedRegexp("id\x00"+a.ResourceIDRegex, a.ResourceIDRegex); re == nil || !re.MatchString(el.ResourceID) {
			return false
		}
	}
	if a.AccessibilityID != "" && el.AccessibilityID != a.AccessibilityID {
		return false
	}
	if a.AccessibilityIDRegex != "" {
		if re := cachedRegexp("id\x00"+a.AccessibilityIDRegex, a.AccessibilityIDRegex); re == nil || !re.MatchString(el.AccessibilityID) {
			return false
		}
	}
	if a.Role != "" && string(el.Role) != a.Role {
		return false
	}
	if a.Text != nil && !a.Text.Matches(elementText(el)) {
		return false
	}
	if a.Name != nil && !a.Name.Matches(elementName(el)) {
		return false
	}
	if a.Label != nil && !a.Label.Matches(elementText(el)) && !a.Label.Matches(elementName(el)) {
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
		return arabic.Default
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
