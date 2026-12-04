package healer

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/selector"
)

// Confidence is the healer's confidence in its first candidate. A ranking, not a probability or an authorization.
type Confidence string

const (
	High Confidence = "high"
	Low  Confidence = "low"
)

// Candidate is one ranked repair candidate.
type Candidate struct {
	Index       int // in State.Elements
	Key         string
	Components  Components
	Score       float64 // Components.Total()
	NewSelector selector.Selector
	Evidence    []string // human-readable, English, fixed formats
}

// Rank restricts, scores and orders candidates; at most MaxCandidates. The confidence applies to the first
// candidate only (others are always Low). It never accepts anything.
func Rank(ev Evidence, st *State, expectedAppID string) ([]Candidate, Confidence, error) {
	if st.ErrorCode != string(errcode.ElementNotFound) && st.ErrorCode != string(errcode.AmbiguousSelector) {
		return nil, Low, errcode.New(errcode.InvalidInput, fmt.Sprintf("step %s did not fail on a locator", st.StepID))
	}
	if st.AppID != expectedAppID {
		return nil, Low, errcode.New(errcode.PreconditionFailed,
			fmt.Sprintf("app %s is in the foreground, not %s: a crash or an app switch is not a locator failure", st.AppID, expectedAppID))
	}
	if ev.Role == "" {
		return []Candidate{}, Low, nil
	}
	els := st.DistillerElements()
	oldJSON, _ := json.Marshal(ev.Old)
	var cands []Candidate
	for i, el := range st.Elements {
		if el.Role != ev.Role || !el.Visible {
			continue
		}
		ns, ok := selectorFor(st, els, i, ev.Profile)
		if !ok {
			continue
		}
		if nj, _ := json.Marshal(ns); string(nj) == string(oldJSON) {
			continue
		}
		comp := Score(ev, st, i)
		cands = append(cands, Candidate{Index: i, Key: el.Key, Components: comp, Score: comp.Total(), NewSelector: ns})
	}
	slices.SortStableFunc(cands, func(a, b Candidate) int {
		switch {
		case a.Score > b.Score:
			return -1
		case a.Score < b.Score:
			return 1
		}
		if c := strings.Compare(a.Key, b.Key); c != 0 {
			return c
		}
		return a.Index - b.Index
	})
	conf := Low
	if len(cands) > 0 {
		top := cands[0]
		margin := len(cands) == 1 || top.Score-cands[1].Score >= HighMargin-1e-9
		semantic := top.Components.Identifier > 0 || top.Components.Label > 0 || top.Components.Context > 0
		if top.Score >= HighScore && margin && semantic {
			conf = High
		}
	}
	if len(cands) > MaxCandidates {
		cands = cands[:MaxCandidates]
	}
	for i := range cands {
		cands[i].Evidence = evidenceLines(ev, cands[i].Components)
	}
	if cands == nil {
		cands = []Candidate{}
	}
	return cands, conf, nil
}

// selectorFor returns the first selector that resolves to exactly element idx.
func selectorFor(st *State, els []distiller.Element, idx int, profile arabic.Profile) (selector.Selector, bool) {
	el := st.Elements[idx]
	// The profile is always written out: an omitted match would inherit the test's defaults.match, which may be
	// a lossy profile the old selector never used (and would not compare equal to the parsed old selector).
	match := profile
	if match == "" {
		match = arabic.Exact
	}
	var tries []selector.Selector
	if !el.IDRedacted && el.AccessibilityID != "" {
		tries = append(tries, selector.Selector{Atom: selector.Atom{AccessibilityID: escapeVars(el.AccessibilityID)}})
	}
	if !el.IDRedacted && el.ResourceID != "" {
		tries = append(tries, selector.Selector{Atom: selector.Atom{ResourceID: escapeVars(el.ResourceID)}})
	}
	if !el.Sensitive && el.Name != "" {
		tries = append(tries, selector.Selector{Atom: selector.Atom{Role: el.Role, Name: &selector.TextMatch{Value: escapeVars(el.Name), Match: match}}})
	}
	if !el.Sensitive && el.Text != "" {
		tries = append(tries, selector.Selector{Atom: selector.Atom{Role: el.Role, Text: &selector.TextMatch{Value: escapeVars(el.Text), Match: match}}})
	}
	for _, s := range tries {
		// Find runs on the unescaped values: the escape only protects replay's variable expansion.
		if m := selector.Find(unescape(s), els); len(m) == 1 && m[0] == idx {
			return s, true
		}
	}
	return selector.Selector{}, false
}

// escapeVars is the compiler's rule: a literal "${" becomes "$${" so replay does not expand it.
func escapeVars(s string) string { return strings.ReplaceAll(s, "${", "$${") }

func unescape(s selector.Selector) selector.Selector {
	u := func(v string) string { return strings.ReplaceAll(v, "$${", "${") }
	s.AccessibilityID, s.ResourceID = u(s.AccessibilityID), u(s.ResourceID)
	if s.Name != nil {
		n := *s.Name
		n.Value = u(n.Value)
		s.Name = &n
	}
	if s.Text != nil {
		t := *s.Text
		t.Value = u(t.Value)
		s.Text = &t
	}
	return s
}

func evidenceLines(ev Evidence, c Components) []string {
	out := []string{"compatible role " + ev.Role}
	if c.Identifier > 0 {
		out = append(out, fmt.Sprintf("identifier similarity %.2f", c.Identifier))
	}
	if c.Label > 0 {
		out = append(out, fmt.Sprintf("label similarity %.2f (%s)", c.Label, ev.Profile))
	}
	if c.Context > 0 {
		found := int(c.Context*float64(len(ev.Ancestors)) + 0.5)
		out = append(out, fmt.Sprintf("ancestors %d/%d in order", found, len(ev.Ancestors)))
	}
	if c.Geometry > 0 {
		out = append(out, fmt.Sprintf("geometry %.2f", c.Geometry))
	}
	if c.Sibling > 0 {
		out = append(out, fmt.Sprintf("sibling order %.2f", c.Sibling))
	}
	return out
}
