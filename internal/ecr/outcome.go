package ecr

import (
	"strings"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/runner"
)

// Divergence is one way a replay differed from the trace, in ECR's vocabulary.
type Divergence struct {
	Type     string `json:"type"` // target_not_found | action_failed | unexpected_state | timeout | oracle_failed
	StepID   string `json:"stepId,omitempty"`
	OracleID string `json:"oracleId,omitempty"`
	Message  string `json:"message,omitempty"`
}

// ReplayResult is what a replay found, as ECR's ReplayResult.
type ReplayResult struct {
	Verdict     string       `json:"verdict"` // pass | fail
	Divergences []Divergence `json:"divergences"`
	DurationMs  int64        `json:"durationMs"`
	// Warnings say what the replay could not check (the end check); never app text.
	Warnings []string `json:"warnings,omitempty"`
}

// Outcome names.
const (
	OutcomePass     = "pass"
	OutcomeKnownBug = "known_bug"
	OutcomeFixed    = "fixed"
	OutcomeFail     = "fail"
)

// Outcome compares one replayed test (its last attempt) with the map of the compiled test, as ECR's outcomeOf
// does: pass, known_bug, fixed or fail. A divergence message holds the error code and the compiled step id,
// never the step's own message, which can hold app text.
func Outcome(m *Map, t *runner.TestResult) (outcome string, r ReplayResult) {
	r = ReplayResult{Verdict: "fail", Divergences: []Divergence{}}
	bug, hasBug := FirstBug(m)
	if len(t.Attempts) == 0 {
		r.Divergences = append(r.Divergences, infrastructure(m, ""))
		return OutcomeFail, r
	}
	last := t.Attempts[len(t.Attempts)-1]
	r.DurationMs = last.DurationMs
	if last.Result == runner.Passed {
		r.Verdict = "pass"
		for _, w := range last.Warnings {
			if strings.HasPrefix(w, runner.EndUnchecked) {
				r.Warnings = append(r.Warnings, w)
			}
		}
		if hasBug {
			return OutcomeFixed, r
		}
		return OutcomePass, r
	}

	byID := make(map[string]StepRef, len(m.Steps))
	for _, s := range m.Steps {
		byID[s.FahisStepID] = s
	}
	var d *Divergence
	for _, s := range last.Steps {
		if s.Status != runner.StepFailed || s.Cleanup {
			continue
		}
		ref, ok := byID[s.ID]
		if !ok {
			if s.ID == "end-check" && len(m.Steps) > 0 {
				d = endCheckDivergence(m.Steps[len(m.Steps)-1], s)
				break
			}
			continue
		}
		d = divergenceOf(ref, s)
		break
	}
	if d == nil {
		x := infrastructure(m, last.ErrorCode)
		d = &x
	}
	r.Divergences = append(r.Divergences, *d)

	if hasBug && d.Type == "oracle_failed" && d.OracleID == bug.OracleID && d.StepID == bug.ECRStepID {
		if t.CleanupError != "" {
			// The teardown failed: the bug is not reported as known. The cleanup error text can hold app text.
			r.Divergences = append(r.Divergences, infrastructure(m, string(errcode.DriverError)+" (cleanup failed)"))
			return OutcomeFail, r
		}
		return OutcomeKnownBug, r
	}
	return OutcomeFail, r
}

// divergenceOf maps a failed compiled step to a divergence.
func divergenceOf(ref StepRef, s runner.StepResult) *Divergence {
	code := s.ErrorCode
	if code == "" {
		code = "STEP_FAILED"
	}
	d := &Divergence{StepID: ref.ECRStepID, Message: code + " (fahis step " + ref.FahisStepID + ")"}
	if ref.OracleID != "" {
		d.OracleID = ref.OracleID
		switch errcode.Code(s.ErrorCode) {
		case errcode.WaitTimeout, errcode.AssertionFailed:
			d.Type = "oracle_failed"
			return d
		}
	}
	switch errcode.Code(s.ErrorCode) {
	case errcode.ElementNotFound, errcode.AmbiguousSelector:
		d.Type = "target_not_found"
		if strings.Contains(s.Message, runner.KeyboardHint) {
			d.Message += ": " + runner.KeyboardHint
		}
	case errcode.WaitTimeout, errcode.ActionTimeout:
		d.Type = "timeout"
	case errcode.PreconditionFailed:
		d.Type = "unexpected_state"
	default:
		d.Type = "action_failed"
	}
	return d
}

// endCheckDivergence is the failed end check (a crash after the last step) as the divergence of the last ECR step.
func endCheckDivergence(last StepRef, s runner.StepResult) *Divergence {
	d := &Divergence{Type: "unexpected_state", StepID: last.ECRStepID, Message: s.ErrorCode + " (after the last step)"}
	if errcode.Code(s.ErrorCode) == errcode.ActionTimeout {
		d.Type = "timeout"
	}
	return d
}

// infrastructure is the divergence of a test that failed without a failed step (the device, the app or the
// capability preflight): action_failed on the first ECR step, with the error code as its message.
func infrastructure(m *Map, code string) Divergence {
	d := Divergence{Type: "action_failed", Message: code}
	if len(m.Steps) > 0 {
		d.StepID = m.Steps[0].ECRStepID
	}
	return d
}

// FirstBug is the first oracle the trace records as a bug (observed "failed"), in map order.
func FirstBug(m *Map) (StepRef, bool) {
	for _, s := range m.Steps {
		if s.OracleID != "" && s.Observed == "failed" {
			return s, true
		}
	}
	return StepRef{}, false
}

// BugIDs are the ids of the oracles the trace records as bugs, in map order, each once.
func BugIDs(m *Map) []string {
	ids := []string{}
	seen := map[string]bool{}
	for _, s := range m.Steps {
		if s.OracleID != "" && s.Observed == "failed" && !seen[s.OracleID] {
			seen[s.OracleID] = true
			ids = append(ids, s.OracleID)
		}
	}
	return ids
}
