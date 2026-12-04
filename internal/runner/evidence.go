package runner

import (
	"fmt"
	"strings"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

// textMatchSummary writes one text or name constraint: `text~"x"(ar)` (normalized equality), `text="x"(exact)`,
// `text contains "x"(ar)` or `text regex "x"(ar)`.
func textMatchSummary(field string, t selector.TextMatch) string {
	prof := t.Match
	if prof == "" {
		prof = arabic.Default
	}
	switch {
	case t.Contains != "":
		return fmt.Sprintf("%s contains %q(%s)", field, t.Contains, prof)
	case t.Regex != "":
		return fmt.Sprintf("%s regex %q(%s)", field, t.Regex, prof)
	}
	op := "~"
	if prof == arabic.Exact {
		op = "="
	}
	return fmt.Sprintf("%s%s%q(%s)", field, op, t.Value, prof)
}

func atomSummary(a selector.Atom) []string {
	var parts []string
	add := func(name, v string) {
		if v != "" {
			parts = append(parts, fmt.Sprintf("%s=%q", name, v))
		}
	}
	add("resourceId", a.ResourceID)
	add("resourceIdRegex", a.ResourceIDRegex)
	add("accessibilityId", a.AccessibilityID)
	add("accessibilityIdRegex", a.AccessibilityIDRegex)
	add("role", a.Role)
	if a.Text != nil {
		parts = append(parts, textMatchSummary("text", *a.Text))
	}
	if a.Name != nil {
		parts = append(parts, textMatchSummary("name", *a.Name))
	}
	return parts
}

// selectorSummary is the selector in a fixed field order, values quoted with %q:
// `resourceId="login-error" text~"كلمة"(ar)`.
func selectorSummary(sel selector.Selector) string {
	parts := atomSummary(sel.Atom)
	if sel.Within != nil {
		parts = append(parts, "within{"+strings.Join(atomSummary(*sel.Within), " ")+"}")
	}
	if st := sel.State; st != nil {
		for _, f := range []struct {
			name string
			v    *bool
		}{{"enabled", st.Enabled}, {"visible", st.Visible}, {"focused", st.Focused}, {"checked", st.Checked}, {"selected", st.Selected}} {
			if f.v != nil {
				parts = append(parts, fmt.Sprintf("%s=%t", f.name, *f.v))
			}
		}
	}
	return strings.Join(parts, " ")
}

// predicateSummary is "<kind> <selector>[ expected <value> (match <profile>)]".
func predicateSummary(p assertion.Predicate) string {
	var b strings.Builder
	if p.Negate {
		b.WriteString("not ")
	}
	b.WriteString(string(p.Kind))
	if sum := selectorSummary(p.Selector); sum != "" {
		b.WriteString(" " + sum)
	}
	if p.Relation != "" && p.Other != nil {
		fmt.Fprintf(&b, " %s %s", p.Relation, selectorSummary(*p.Other))
	}
	var value string
	switch {
	case p.Expected != nil && p.Expected.Str != nil:
		value = fmt.Sprintf("expected %q", *p.Expected.Str)
	case p.Expected != nil && p.Expected.Int != nil:
		value = fmt.Sprintf("expected %d", *p.Expected.Int)
	case p.Contains != nil:
		value = fmt.Sprintf("contains %q", *p.Contains)
	case p.Regex != nil:
		value = fmt.Sprintf("regex %q", *p.Regex)
	}
	if value != "" {
		prof := p.Match
		if prof == "" {
			prof = arabic.Default
		}
		fmt.Fprintf(&b, " %s (match %s)", value, prof)
	}
	return b.String()
}

// nearestDetail lists the elements closest to a missing selector's text or name, never a sensitive one's.
func nearestDetail(sel selector.Selector, els []distiller.Element) string {
	var lines []string
	for _, c := range selector.Nearest(sel, els, 3) {
		lines = append(lines, "nearest: "+c.Explain)
	}
	return strings.Join(lines, "\n")
}

// describeFailure fills Expected, Actual and Detail of a failed step. It never prints an element's text: the
// check's Observed is already "[REDACTED]" for a sensitive element, and Nearest skips sensitive elements.
func describeFailure(s testspec.Step, sr *StepResult) {
	if sr.Status != StepFailed {
		return
	}
	switch {
	case (s.Action.Op == action.OpWait || s.Action.Op == action.OpAssert) && s.Action.Predicate != nil:
		sr.Expected = predicateSummary(*s.Action.Predicate)
		if c := sr.Check; c != nil {
			sr.Actual = actualOf(*c)
			if sr.Detail == "" {
				sr.Detail = c.Detail
			}
		}
		if sr.Actual == "" {
			actualFromMessage(sr)
		}
	case s.Action.Op == action.OpSwipe && s.Action.Until != nil:
		sr.Expected = "visible element " + selectorSummary(s.Action.Until.Selector)
		actualFromMessage(sr)
	case s.Action.Target != nil && s.Action.Target.Selector != nil:
		sr.Expected = "one actionable element " + selectorSummary(*s.Action.Target.Selector)
		actualFromMessage(sr)
	}
}

// actualFromMessage takes the first line of the message as Actual and the rest, if Detail is empty, as Detail.
func actualFromMessage(sr *StepResult) {
	first, rest, _ := strings.Cut(sr.Message, "\n")
	sr.Actual = first
	if sr.Detail == "" {
		sr.Detail = rest
	}
}

func actualOf(c assertion.Check) string {
	if c.Observed != "" {
		return c.Observed
	}
	switch c.Reason {
	case "not_found":
		return "no element matches"
	case "ambiguous":
		return fmt.Sprintf("%d elements match", c.Count)
	case "other_not_found":
		return "no element matches the other selector"
	case "other_ambiguous":
		if c.OtherCount != nil {
			return fmt.Sprintf("%d elements match the other selector", *c.OtherCount)
		}
		return "the other selector is ambiguous"
	}
	if c.Count > 0 {
		return fmt.Sprintf("%d elements match", c.Count)
	}
	return "no element matches"
}
