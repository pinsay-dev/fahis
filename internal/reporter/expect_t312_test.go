package reporter

import (
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/i18n"
	"github.com/pinsay-dev/fahis/internal/runner"
)

func matchedExpectT() runner.TestResult {
	tr := passedT()
	tr.Expectation = &runner.Expectation{Result: "failed", Step: "bad", ErrorCode: "ASSERTION_FAILED", Matched: true,
		ActualStep: "bad", ActualCode: "ASSERTION_FAILED", ActualMessage: "mismatch"}
	return tr
}

func TestJUnitMatchedExpectationIsAPass(t *testing.T) {
	s := parseJUnit(t, run(matchedExpectT()))
	c := s.Suites[0].Cases[0]
	if c.Failure != nil || c.Error != nil || c.Skipped != nil || s.Failures != 0 {
		t.Fatalf("case = %+v", c)
	}
	got := map[string]string{}
	for _, p := range c.Properties.Items {
		got[p.Name] = p.Value
	}
	for k, v := range map[string]string{"fahis.expected.step": "bad", "fahis.expected.errorCode": "ASSERTION_FAILED",
		"fahis.actual.step": "bad", "fahis.actual.errorCode": "ASSERTION_FAILED", "fahis.actual.message": "mismatch"} {
		if got[k] != v {
			t.Fatalf("property %s = %q, want %q (%v)", k, got[k], v, got)
		}
	}
}

func TestHTMLExpectedFailureBadge(t *testing.T) {
	rec := BuildRecord(run(matchedExpectT()))
	out, err := RenderHTML(rec, RenderOptions{Lang: i18n.EN})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.Contains(s, `badge badge-expected">expected failure`) || !strings.Contains(s, "failed as expected at") {
		t.Fatal("no expected failure badge or line")
	}
	plain, _ := RenderHTML(BuildRecord(run(passedT())), RenderOptions{Lang: i18n.EN})
	if strings.Contains(string(plain), "expected failure") {
		t.Fatal("a normal pass shows the badge")
	}
}
