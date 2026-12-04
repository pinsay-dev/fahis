package runner

import (
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

func TestSelectorSummary(t *testing.T) {
	sel := selector.Selector{Atom: selector.Atom{ResourceID: "login-error", Text: selector.Equals("كلمة", arabic.AR)}}
	if got, want := selectorSummary(sel), `resourceId="login-error" text~"كلمة"(ar)`; got != want {
		t.Fatalf("got %s want %s", got, want)
	}
	exact := selector.Selector{Atom: selector.Atom{Role: "button", Name: selector.Equals("Go", arabic.Exact)}}
	if got, want := selectorSummary(exact), `role="button" name="Go"(exact)`; got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}

func TestPredicateSummary(t *testing.T) {
	title := selector.Selector{Atom: selector.Atom{AccessibilityID: "title"}}
	cases := []struct {
		p    assertion.Predicate
		want string
	}{
		{assertion.Predicate{Kind: assertion.KindText, Selector: title, Expected: assertion.StringExpected("مرحبا"), Match: arabic.AR},
			`text accessibilityId="title" expected "مرحبا" (match ar)`},
		{assertion.Predicate{Kind: assertion.KindText, Selector: title, Expected: assertion.StringExpected("Hi"), Match: arabic.Exact},
			`text accessibilityId="title" expected "Hi" (match exact)`},
		{assertion.Predicate{Kind: assertion.KindVisible, Selector: title}, `visible accessibilityId="title"`},
		{assertion.Predicate{Kind: assertion.KindAbsent, Selector: title}, `absent accessibilityId="title"`},
		{assertion.Predicate{Kind: assertion.KindDigits, Selector: title, Expected: assertion.StringExpected("123"), Match: arabic.AR},
			`digits accessibilityId="title" expected "123" (match ar)`},
	}
	for _, c := range cases {
		if got := predicateSummary(c.p); got != c.want {
			t.Errorf("got %s want %s", got, c.want)
		}
	}
}

func assertStep(p assertion.Predicate) testspec.Step {
	return testspec.Step{ID: "a", Action: action.Action{Op: action.OpAssert, Predicate: &p}}
}

func TestDescribeFailure(t *testing.T) {
	p := assertion.Predicate{Kind: assertion.KindExists, Selector: selector.Selector{Atom: selector.Atom{AccessibilityID: "x"}}}
	cases := []struct {
		name   string
		check  assertion.Check
		actual string
	}{
		{"not_found", assertion.Check{Reason: "not_found"}, "no element matches"},
		{"ambiguous", assertion.Check{Reason: "ambiguous", Count: 3}, "3 elements match"},
		{"mismatch", assertion.Check{Reason: "mismatch", Observed: "Welcome", Detail: "d1\nd2"}, "Welcome"},
		{"sensitive", assertion.Check{Reason: "mismatch", Observed: "[REDACTED]"}, "[REDACTED]"},
	}
	for _, c := range cases {
		chk := c.check
		sr := StepResult{Status: StepFailed, Check: &chk}
		describeFailure(assertStep(p), &sr)
		if sr.Actual != c.actual || sr.Detail != c.check.Detail || !strings.HasPrefix(sr.Expected, "exists ") {
			t.Errorf("%s: %+v", c.name, sr)
		}
	}
	sr := StepResult{Status: StepPassed}
	describeFailure(assertStep(p), &sr)
	if sr.Expected != "" {
		t.Error("passed step described")
	}
}
