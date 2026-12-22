package runner

import (
	"slices"
	"strings"

	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

// Expectation is the outcome of a test's `expect` block, recorded on the TestResult.
type Expectation struct {
	Result          string `json:"result"`
	Step            string `json:"step,omitempty"`
	ErrorCode       string `json:"errorCode,omitempty"`
	MessageContains string `json:"messageContains,omitempty"`
	Matched         bool   `json:"matched"`
	ActualStep      string `json:"actualStep,omitempty"`
	ActualCode      string `json:"actualCode,omitempty"`
	ActualMessage   string `json:"actualMessage,omitempty"`
}

var neverExpected = map[string]bool{"preflight": true, "requires": true, "setup": true, "pass-rule": true, "expect": true}

// expectWhere says where and why the test was expected to fail.
func expectWhere(x *testspec.Expectation) string {
	var s string
	if x.Step != "" {
		s += " at step " + x.Step
	}
	if x.ErrorCode != "" {
		s += " with " + x.ErrorCode
	}
	return s
}

func cutRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// applyExpect maps a finished attempt for a test with `expect`. It returns the (possibly changed) result and
// error code, the Expectation record, and an extra step to append (nil when none).
func applyExpect(x *testspec.Expectation, a Attempt) (Result, string, Expectation, *StepResult) {
	rec := Expectation{Result: x.Result, Step: x.Step, ErrorCode: x.ErrorCode, MessageContains: x.MessageContains}
	// The actual failure is the leaf of the first failing chain: a block's result is recorded before its
	// children's, so descend while a later failed step lies inside the current one (id/child or id[n]/child).
	var actual *StepResult
	var chain []string
	for i := range a.Steps {
		st := &a.Steps[i]
		if st.Status != StepFailed || st.Cleanup {
			continue
		}
		if actual != nil && !strings.HasPrefix(st.ID, actual.ID+"/") && !strings.HasPrefix(st.ID, actual.ID+"[") {
			continue
		}
		actual = st
		chain = append(chain, st.ID)
	}
	if actual != nil {
		rec.ActualStep, rec.ActualCode, rec.ActualMessage = actual.ID, actual.ErrorCode, actual.Message
	}
	extra := func(msg string) *StepResult {
		return &StepResult{ID: "expect", Op: "expect", Status: StepFailed, ErrorCode: string(errcode.AssertionFailed), Message: msg}
	}
	switch a.Result {
	case Passed:
		return Failed, string(errcode.AssertionFailed), rec,
			extra("expected the test to fail" + expectWhere(x) + ", but every step passed (false-pass guard)")
	case Failed:
		if actual == nil {
			return a.Result, a.ErrorCode, rec, nil
		}
		norm := func(s string) string { return arabic.Normalize(arabic.Default, s) }
		// The synthetic end check is never the step an expect.step names, even when a step of the test has its id.
		if !neverExpected[actual.ID] && !(actual.Op == "end_check" && x.Step != "") && slices.Contains(testspec.ExpectableCodes, actual.ErrorCode) &&
			(x.Step == "" || slices.Contains(chain, x.Step)) &&
			(x.ErrorCode == "" || actual.ErrorCode == x.ErrorCode) &&
			(x.MessageContains == "" || strings.Contains(norm(actual.Message), norm(x.MessageContains))) {
			rec.Matched = true
			return Passed, "", rec, nil
		}
		return Failed, actual.ErrorCode, rec,
			extra("expected failure" + expectWhere(x) + "; it failed at step " + actual.ID + " (" + actual.ErrorCode + "): " + cutRunes(actual.Message, 300))
	}
	return a.Result, a.ErrorCode, rec, nil
}
