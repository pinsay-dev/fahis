package compiler

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

const sanSecret = "syn-secret-7731"

// sanBase is a confirmed assert entry; each case puts the secret in one field.
func sanBase() Entry {
	return Entry{Kind: KindAssert, Op: action.OpAssert, Outcome: OutcomeConfirmed, Action: &action.Action{Op: action.OpAssert}}
}

func sel(text string) *selector.Selector {
	return &selector.Selector{Atom: selector.Atom{Text: &selector.TextMatch{Value: text}}}
}

func TestSanitizeEntry(t *testing.T) {
	in := "a " + sanSecret + " b"
	out := "a [REDACTED] b"
	tap := func(s *selector.Selector) Entry {
		return Entry{Kind: KindAction, Op: action.OpTap, Outcome: OutcomeConfirmed,
			Action: &action.Action{Op: action.OpTap, Target: &action.Target{Selector: s}}}
	}
	pred := func(p assertion.Predicate) Entry {
		e := sanBase()
		e.Action.Predicate = &p
		return e
	}
	cases := []struct {
		name       string
		ent        func() Entry
		get        func(Entry) string
		unresolved bool // the fill text rule, not RedactedSecret
	}{
		{"fill text", func() Entry {
			t := in
			return Entry{Kind: KindAction, Op: action.OpFill, Outcome: OutcomeConfirmed, Action: &action.Action{Op: action.OpFill, Text: &t}}
		}, func(e Entry) string {
			if e.Action.Text != nil {
				return *e.Action.Text
			}
			return out
		}, true},
		{"target ref", func() Entry {
			e := tap(nil)
			e.Action.Target = &action.Target{Ref: in}
			return e
		}, func(e Entry) string { return e.Action.Target.Ref }, false},
		{"selector resourceId", func() Entry { return tap(&selector.Selector{Atom: selector.Atom{ResourceID: in}}) },
			func(e Entry) string { return e.Action.Target.Selector.ResourceID }, false},
		{"selector accessibilityId", func() Entry { return tap(&selector.Selector{Atom: selector.Atom{AccessibilityID: in}}) },
			func(e Entry) string { return e.Action.Target.Selector.AccessibilityID }, false},
		{"selector role", func() Entry { return tap(&selector.Selector{Atom: selector.Atom{Role: in}}) },
			func(e Entry) string { return e.Action.Target.Selector.Role }, false},
		{"selector text", func() Entry { return tap(sel(in)) },
			func(e Entry) string { return e.Action.Target.Selector.Text.Value }, false},
		{"selector name", func() Entry {
			return tap(&selector.Selector{Atom: selector.Atom{Name: &selector.TextMatch{Value: in}}})
		}, func(e Entry) string { return e.Action.Target.Selector.Name.Value }, false},
		{"selector within text", func() Entry {
			return tap(&selector.Selector{Atom: selector.Atom{Role: "button"}, Within: &selector.Atom{Text: &selector.TextMatch{Value: in}}})
		}, func(e Entry) string { return e.Action.Target.Selector.Within.Text.Value }, false},
		{"selector within resourceId", func() Entry {
			return tap(&selector.Selector{Atom: selector.Atom{Role: "button"}, Within: &selector.Atom{ResourceID: in}})
		}, func(e Entry) string { return e.Action.Target.Selector.Within.ResourceID }, false},
		{"action appId", func() Entry {
			return Entry{Kind: KindAction, Op: action.OpLaunch, Outcome: OutcomeConfirmed, Action: &action.Action{Op: action.OpLaunch, AppID: in}}
		}, func(e Entry) string { return e.Action.AppID }, false},
		{"action key", func() Entry {
			return Entry{Kind: KindAction, Op: action.OpPressDPad, Outcome: OutcomeConfirmed, Action: &action.Action{Op: action.OpPressDPad, Key: in}}
		}, func(e Entry) string { return e.Action.Key }, false},
		{"predicate expected", func() Entry {
			return pred(assertion.Predicate{Kind: assertion.KindText, Selector: *sel("x"), Expected: assertion.StringExpected(in)})
		}, func(e Entry) string { return *e.Action.Predicate.Expected.Str }, false},
		{"predicate selector", func() Entry { return pred(assertion.Predicate{Kind: assertion.KindExists, Selector: *sel(in)}) },
			func(e Entry) string { return e.Action.Predicate.Selector.Text.Value }, false},
		{"predicate selector within", func() Entry {
			return pred(assertion.Predicate{Kind: assertion.KindExists, Selector: selector.Selector{Within: &selector.Atom{AccessibilityID: in}}})
		}, func(e Entry) string { return e.Action.Predicate.Selector.Within.AccessibilityID }, false},
		{"predicate other", func() Entry {
			return pred(assertion.Predicate{Kind: assertion.KindRelation, Selector: *sel("x"), Other: sel(in)})
		}, func(e Entry) string { return e.Action.Predicate.Other.Text.Value }, false},
		{"predicate baseline", func() Entry {
			return pred(assertion.Predicate{Kind: assertion.KindVisualMatch, Selector: *sel("x"), Baseline: in})
		}, func(e Entry) string { return e.Action.Predicate.Baseline }, false},
		{"check observed", func() Entry {
			e := sanBase()
			e.Check = &assertion.Check{Kind: assertion.KindText, Observed: in}
			return e
		}, func(e Entry) string { return e.Check.Observed }, false},
		{"check reason", func() Entry {
			e := sanBase()
			e.Check = &assertion.Check{Kind: assertion.KindText, Reason: in}
			return e
		}, func(e Entry) string { return e.Check.Reason }, false},
		{"check subject", func() Entry {
			e := sanBase()
			e.Check = &assertion.Check{Kind: assertion.KindText, Subject: in, Other: "o"}
			return e
		}, func(e Entry) string { return e.Check.Subject }, false},
		{"check other", func() Entry {
			e := sanBase()
			e.Check = &assertion.Check{Kind: assertion.KindText, Other: in}
			return e
		}, func(e Entry) string { return e.Check.Other }, false},
		{"evidence text", func() Entry {
			e := tap(sel("x"))
			e.Subject = &Evidence{Fingerprint: testspec.Fingerprint{Text: in}}
			return e
		}, func(e Entry) string { return e.Subject.Text }, false},
		{"evidence name", func() Entry {
			e := tap(sel("x"))
			e.Subject = &Evidence{Name: in}
			return e
		}, func(e Entry) string { return e.Subject.Name }, false},
		{"evidence resourceId", func() Entry {
			e := tap(sel("x"))
			e.Subject = &Evidence{Fingerprint: testspec.Fingerprint{ResourceID: in}}
			return e
		}, func(e Entry) string { return e.Subject.ResourceID }, false},
		{"evidence accessibilityId", func() Entry {
			e := tap(sel("x"))
			e.Subject = &Evidence{Fingerprint: testspec.Fingerprint{AccessibilityID: in}}
			return e
		}, func(e Entry) string { return e.Subject.AccessibilityID }, false},
		{"evidence ancestors", func() Entry {
			e := tap(sel("x"))
			e.Subject = &Evidence{Fingerprint: testspec.Fingerprint{Ancestors: []string{"root", in}}}
			return e
		}, func(e Entry) string { return e.Subject.Ancestors[1] }, false},
		{"entry appId", func() Entry {
			return Entry{Kind: KindSessionStart, Outcome: OutcomeConfirmed, AppID: in}
		}, func(e Entry) string { return e.AppID }, false},
		{"entry context", func() Entry {
			e := sanBase()
			e.Context = in
			return e
		}, func(e Entry) string { return e.Context }, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			orig := tc.ent()
			before, _ := json.Marshal(orig)
			got, hit := SanitizeEntry(orig, []string{"", sanSecret})
			if !hit {
				t.Fatal("no replacement reported")
			}
			if v := tc.get(got); v != out {
				t.Errorf("field = %q, want %q", v, out)
			}
			raw, _ := json.Marshal(got)
			if strings.Contains(string(raw), sanSecret) {
				t.Errorf("secret survives: %s", raw)
			}
			if after, _ := json.Marshal(orig); string(after) != string(before) {
				t.Errorf("input entry was modified:\n%s\n%s", before, after)
			}
			if tc.unresolved {
				if !got.UnresolvedSecret || got.Action.Text != nil || got.RedactedSecret {
					t.Errorf("fill text: unresolved=%v text=%v redacted=%v", got.UnresolvedSecret, got.Action.Text, got.RedactedSecret)
				}
			} else if !got.RedactedSecret || got.UnresolvedSecret {
				t.Errorf("redactedSecret=%v unresolved=%v", got.RedactedSecret, got.UnresolvedSecret)
			}
			// What SanitizeEntry writes must still decode as a journal line.
			line, _ := json.Marshal(got)
			if _, err := Decode(line); err != nil {
				t.Errorf("sanitized entry does not decode: %v\n%s", err, line)
			}
		})
	}
}

func TestSanitizeEntryNoHit(t *testing.T) {
	e := Entry{Kind: KindAction, Op: action.OpTap, Outcome: OutcomeConfirmed,
		Action: &action.Action{Op: action.OpTap, Target: &action.Target{Selector: sel("Sign in")}}}
	got, hit := SanitizeEntry(e, []string{sanSecret})
	if hit || got.RedactedSecret || got.UnresolvedSecret || got.Action.Target.Selector.Text.Value != "Sign in" {
		t.Fatalf("hit=%v %+v", hit, got)
	}
	if _, hit := SanitizeEntry(e, nil); hit {
		t.Fatal("no secrets must replace nothing")
	}
	// Matching is exact and case-sensitive, like redact.Text for explicit secret values.
	if _, hit := SanitizeEntry(e, []string{"sign in"}); hit {
		t.Fatal("matching must be case-sensitive")
	}
}

func TestCompileRedactedSecretIsDraft(t *testing.T) {
	start := Entry{Seq: 1, Kind: KindSessionStart, Outcome: OutcomeConfirmed, Platform: "android", AppID: "dev.example"}
	a := Entry{Seq: 2, Kind: KindAssert, Op: action.OpAssert, Outcome: OutcomeConfirmed, Action: &action.Action{Op: action.OpAssert,
		Predicate: &assertion.Predicate{Kind: assertion.KindExists, Selector: *sel("Code " + sanSecret)}}}
	a, _ = SanitizeEntry(a, []string{sanSecret})
	res, err := Compile([]Entry{start, a}, Options{Name: "t"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != testspec.StatusDraft {
		t.Fatalf("status %s", res.Status)
	}
	found := false
	for _, w := range res.Warnings {
		if strings.HasPrefix(w, "step-001 (assert at seq 2)") && strings.Contains(w, "[REDACTED]") {
			found = true
		}
	}
	if !found {
		t.Errorf("no warning naming the step: %q", res.Warnings)
	}
	if strings.Contains(string(res.YAML), sanSecret) {
		t.Errorf("export holds the secret:\n%s", res.YAML)
	}
}
