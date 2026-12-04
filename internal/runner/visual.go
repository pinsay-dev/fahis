package runner

import (
	"context"
	"fmt"
	"time"

	"github.com/pinsay-dev/fahis/internal/artifact"
	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

// visualAssert runs a visual_match assertion step (SPEC §11.5): observe, check the subject and the policy, take
// one screenshot, observe again, compare the subject's crop with the approved baseline and, with
// --record-baselines, write the crop as a candidate under the run directory (never changing the result).
func (e *executor) visualAssert(ctx, parent context.Context, s testspec.Step, cleanup bool) (StepResult, bool) {
	start := time.Now()
	sr := StepResult{ID: s.ID, Op: s.Action.Op, Cleanup: cleanup}
	defer func() { sr.DurationMs = time.Since(start).Milliseconds() }()

	fail := func(err error) {
		sr.Status = StepFailed
		sr.Message = errMsg(err)
		switch {
		case parent.Err() != nil:
			sr.ErrorCode = codeCancelled
		case ctx.Err() != nil:
			sr.ErrorCode, sr.Message = string(errcode.ActionTimeout), "deadline exceeded"
		default:
			sr.ErrorCode = string(errcode.CodeOf(err))
		}
	}
	if s.Optional && e.r.o.AllowOptional {
		if c := e.caps.Get(driver.CapScreenshot); c.Status == driver.StatusUnsupported {
			sr.Status, sr.Message = StepSkipped, fmt.Sprintf("capability screenshot is unsupported: %s", c.Reason)
			return sr, false
		}
	}

	pred := *s.Action.Predicate
	policy := e.r.o.Config.Privacy.Screenshots
	before, err := e.sess.Observe(ctx)
	if err != nil {
		fail(err)
		return sr, false
	}
	chk, idx, err := assertion.PrecheckVisual(pred, before, policy)
	if err != nil {
		fail(err)
		return sr, false
	}
	counted := !s.Optional && !cleanup
	if idx < 0 { // not_found or ambiguous: no screenshot
		sr.Check = &chk
		sr.Status, sr.ErrorCode = StepFailed, string(errcode.AssertionFailed)
		sr.Message = "visual_match not satisfied: " + chk.Reason
		return sr, counted
	}

	local, ok := e.sess.(*session.Session)
	if !ok {
		fail(errcode.New(errcode.UnsupportedCapability, "visual_match is not supported on worker targets"))
		return sr, false
	}
	img, err := local.Screenshot(ctx)
	if err != nil {
		fail(err)
		return sr, false
	}
	after, err := e.sess.Observe(ctx)
	if err != nil {
		fail(err)
		return sr, false
	}
	out, evalErr := assertion.EvaluateVisual(pred, assertion.VisualEvidence{Before: before, After: after, PNG: img.PNG, Policy: policy},
		e.r.o.Config.BaselinesDir)

	var recordErr error
	if e.r.o.RecordBaselines && out.Crop != nil {
		candDir := fmt.Sprintf("candidates/a%04d", e.attempt)
		rel, sha, size, err := artifact.WriteCandidate(e.r.o.RunsDir, e.r.runID, candDir, pred.Baseline, out.Crop, out.Sidecar)
		if err != nil {
			recordErr = err
		} else if id, err := artifact.NewID(); err != nil {
			recordErr = err
		} else {
			e.artifacts = append(e.artifacts, Artifact{ArtifactID: id, MimeType: "image/png", SHA256: sha, Size: size,
				Kind: "baseline_candidate", Path: rel, StepID: s.ID})
		}
	}

	produced := out.Check.Kind != ""
	if produced {
		c := out.Check
		sr.Check = &c
	} else {
		counted = false
	}
	switch {
	case recordErr != nil && errcode.CodeOf(evalErr) != errcode.InvalidInput:
		fail(errcode.New(errcode.DriverError, "the baseline candidate could not be written"))
	case evalErr != nil:
		fail(evalErr)
	case out.Check.Satisfied:
		sr.Status = StepPassed
	default:
		sr.Status, sr.ErrorCode = StepFailed, string(errcode.AssertionFailed)
		sr.Message = "visual_match not satisfied: " + out.Check.Reason + " " + out.Check.Observed
	}
	return sr, counted
}
