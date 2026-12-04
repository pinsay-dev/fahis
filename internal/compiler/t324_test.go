package compiler

import (
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

func TestSanitizeEntryNewFields(t *testing.T) {
	in := "x " + sanSecret + " y"
	pred := func(p assertion.Predicate) Entry {
		e := sanBase()
		e.Action.Predicate = &p
		return e
	}
	selWith := func(a selector.Atom) selector.Selector { return selector.Selector{Atom: a} }
	cases := map[string]struct {
		ent Entry
		get func(Entry) string
	}{
		"url": {Entry{Kind: KindAction, Op: action.OpOpenLink, Outcome: OutcomeConfirmed,
			Action: &action.Action{Op: action.OpOpenLink, URL: "demo://login?token=" + sanSecret}},
			func(e Entry) string { return e.Action.URL }},
		"files": {Entry{Kind: KindAction, Op: action.OpAddMedia, Outcome: OutcomeConfirmed,
			Action: &action.Action{Op: action.OpAddMedia, Files: []string{in}}},
			func(e Entry) string { return e.Action.Files[0] }},
		"selector regex": {pred(assertion.Predicate{Kind: assertion.KindExists,
			Selector: selWith(selector.Atom{Text: selector.RegexText(in+".*", "")})}),
			func(e Entry) string { return e.Action.Predicate.Selector.Text.Regex }},
		"selector contains": {pred(assertion.Predicate{Kind: assertion.KindExists,
			Selector: selWith(selector.Atom{Name: selector.ContainsText(in, "")})}),
			func(e Entry) string { return e.Action.Predicate.Selector.Name.Contains }},
		"resourceIdRegex": {pred(assertion.Predicate{Kind: assertion.KindExists,
			Selector: selWith(selector.Atom{ResourceIDRegex: in})}),
			func(e Entry) string { return e.Action.Predicate.Selector.ResourceIDRegex }},
		"within accessibilityIdRegex": {pred(assertion.Predicate{Kind: assertion.KindExists,
			Selector: selector.Selector{Within: &selector.Atom{AccessibilityIDRegex: in}}}),
			func(e Entry) string { return e.Action.Predicate.Selector.Within.AccessibilityIDRegex }},
		"predicate contains": {pred(assertion.Predicate{Kind: assertion.KindText, Contains: &in}),
			func(e Entry) string { return *e.Action.Predicate.Contains }},
		"predicate regex": {pred(assertion.Predicate{Kind: assertion.KindText, Regex: &in}),
			func(e Entry) string { return *e.Action.Predicate.Regex }},
		"predicate except": {pred(assertion.Predicate{Kind: assertion.KindText, Except: []selector.TextMatch{*selector.ContainsText(in, "")}}),
			func(e Entry) string { return e.Action.Predicate.Except[0].Contains }},
		"check detail": {func() Entry {
			e := sanBase()
			e.Check = &assertion.Check{Kind: assertion.KindText, Detail: "expected " + in}
			return e
		}(), func(e Entry) string { return e.Check.Detail }},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			orig := c.get(c.ent)
			got, hit := SanitizeEntry(c.ent, []string{sanSecret})
			if !hit || !got.RedactedSecret {
				t.Fatalf("hit=%v redacted=%v", hit, got.RedactedSecret)
			}
			if v := c.get(got); strings.Contains(v, sanSecret) || !strings.Contains(v, "[REDACTED]") {
				t.Errorf("not scrubbed: %q", v)
			}
			if c.get(c.ent) != orig {
				t.Errorf("the input entry was mutated: %q", c.get(c.ent))
			}
		})
	}
}

func assertEntry(seq int, p assertion.Predicate) Entry {
	return Entry{Seq: seq, Kind: KindAssert, Op: action.OpAssert, Outcome: OutcomeConfirmed,
		Action: &action.Action{Op: action.OpAssert, Predicate: &p}}
}

func compileAssert(t *testing.T, p assertion.Predicate) (Output, assertion.Predicate) {
	t.Helper()
	out, err := Compile(append(fixture(t, "no_assertion"), assertEntry(20, p)), Options{Name: "x"})
	if err != nil {
		t.Fatal(err)
	}
	test, err := testspec.Parse(out.YAML, "x")
	if err != nil {
		t.Fatalf("%v\n%s", err, out.YAML)
	}
	for _, s := range test.Steps {
		if s.Action.Op == action.OpAssert && s.Action.Predicate != nil {
			return out, *s.Action.Predicate
		}
	}
	t.Fatalf("no predicate in:\n%s", out.YAML)
	return out, assertion.Predicate{}
}

func TestCompileKeepsMatchModes(t *testing.T) {
	cases := map[string]struct {
		m    *selector.TextMatch
		want func(*selector.TextMatch) bool
	}{
		"contains": {selector.ContainsText("Welcome", "ar"), func(m *selector.TextMatch) bool {
			return m.Contains == "Welcome" && m.Regex == "" && m.Value == "" && m.Match == "ar"
		}},
		"regex":  {selector.RegexText("Welcome.*$", ""), func(m *selector.TextMatch) bool { return m.Regex == "Welcome.*$" && m.Contains == "" && m.Value == "" }},
		"equals": {selector.Equals("Welcome", ""), func(m *selector.TextMatch) bool { return m.Value == "Welcome" && m.Contains == "" && m.Regex == "" }},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			out, got := compileAssert(t, assertion.Predicate{Kind: assertion.KindExists, Selector: selector.Selector{Atom: selector.Atom{Text: c.m}}})
			if out.Status != testspec.StatusValidated {
				t.Errorf("status = %s", out.Status)
			}
			if got.Selector.Text == nil || !c.want(got.Selector.Text) {
				t.Errorf("selector text = %+v\n%s", got.Selector.Text, out.YAML)
			}
		})
	}
}

func TestCompileEscapesLiteralVarsInNewFields(t *testing.T) {
	lit := "a${x}b"
	escaped := "a$${x}b" // what the replay's expander turns back into lit
	btn := selector.Selector{Atom: selector.Atom{Role: "button"}}
	cases := map[string]struct {
		p   assertion.Predicate
		got func(assertion.Predicate) string
	}{
		"resourceId": {assertion.Predicate{Kind: assertion.KindExists, Selector: selector.Selector{Atom: selector.Atom{ResourceID: lit}}},
			func(p assertion.Predicate) string { return p.Selector.ResourceID }},
		"resourceIdRegex": {assertion.Predicate{Kind: assertion.KindExists, Selector: selector.Selector{Atom: selector.Atom{ResourceIDRegex: lit}}},
			func(p assertion.Predicate) string { return p.Selector.ResourceIDRegex }},
		"accessibilityId": {assertion.Predicate{Kind: assertion.KindExists, Selector: selector.Selector{Atom: selector.Atom{AccessibilityID: lit}}},
			func(p assertion.Predicate) string { return p.Selector.AccessibilityID }},
		"accessibilityIdRegex": {assertion.Predicate{Kind: assertion.KindExists, Selector: selector.Selector{Atom: selector.Atom{AccessibilityIDRegex: lit}}},
			func(p assertion.Predicate) string { return p.Selector.AccessibilityIDRegex }},
		"within resourceId": {assertion.Predicate{Kind: assertion.KindExists, Selector: selector.Selector{Atom: selector.Atom{Role: "button"}, Within: &selector.Atom{ResourceID: lit}}},
			func(p assertion.Predicate) string { return p.Selector.Within.ResourceID }},
		"text regex": {assertion.Predicate{Kind: assertion.KindExists, Selector: selector.Selector{Atom: selector.Atom{Text: selector.RegexText(lit, "")}}},
			func(p assertion.Predicate) string { return p.Selector.Text.Regex }},
		"predicate contains": {assertion.Predicate{Kind: assertion.KindText, Selector: btn, Contains: &lit},
			func(p assertion.Predicate) string { return *p.Contains }},
		"predicate regex": {assertion.Predicate{Kind: assertion.KindText, Selector: btn, Regex: &lit},
			func(p assertion.Predicate) string { return *p.Regex }},
		"predicate except": {assertion.Predicate{Kind: assertion.KindDigits, Selector: btn, Expected: assertion.StringExpected("latin"), Except: []selector.TextMatch{*selector.ContainsText(lit, "")}},
			func(p assertion.Predicate) string { return p.Except[0].Contains }},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			out, got := compileAssert(t, c.p)
			if v := c.got(got); v != escaped {
				t.Errorf("exported %q, want %q so replay reads the literal %q\n%s", v, escaped, lit, out.YAML)
			}
		})
	}
}
