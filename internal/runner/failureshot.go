package runner

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"github.com/pinsay-dev/fahis/internal/artifact"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/shotmask"
)

// failureShotBudget is the time a failure screenshot gets, on its own context (it works after a timeout).
const failureShotBudget = 5 * time.Second

// insertAfterStep puts sr right after the failed step with that id (at the end when there is none).
func insertAfterStep(out *attemptOut, id string, sr StepResult) {
	for i := len(out.Steps) - 1; i >= 0; i-- {
		if out.Steps[i].ID == id && out.Steps[i].Status == StepFailed {
			out.Steps = append(out.Steps[:i+1], append([]StepResult{sr}, out.Steps[i+1:]...)...)
			return
		}
	}
	out.Steps = append(out.Steps, sr)
}

// failureShot takes the failure screenshot of stepID under privacy.failureScreenshots. It returns the stored
// artifact, or a skipped step saying why none was taken; (zero, nil) when the policy is off. It never changes
// the attempt's result.
func (e *executor) failureShot(stepID string) (Artifact, *StepResult) {
	policy := e.r.o.Config.Privacy.FailureScreenshots
	if policy == "" || policy == "off" {
		return Artifact{}, nil
	}
	skipped := func(code errcode.Code, msg string) (Artifact, *StepResult) {
		return Artifact{}, &StepResult{ID: "failure-screenshot", Op: "screenshot", Status: StepSkipped, ErrorCode: string(code), Message: msg}
	}
	local, ok := e.sess.(*session.Session)
	if !ok {
		return skipped(errcode.UnsupportedCapability, "failure screenshots are not available on worker targets")
	}
	if c := e.caps.Get(driver.CapScreenshot); c.Status == driver.StatusUnsupported {
		return skipped(errcode.UnsupportedCapability, "capability screenshot is unsupported: "+c.Reason)
	}
	ctx, cancel := context.WithTimeout(context.Background(), failureShotBudget)
	defer cancel()
	var data []byte
	var err error
	if policy == "explicit" {
		var img driver.Image
		if img, err = local.Screenshot(ctx); err == nil {
			data = img.PNG
		}
	} else {
		data, _, err = local.MaskedFailureScreenshot(ctx, shotmask.MaskAlso)
	}
	if err != nil {
		msg := errMsg(err)
		if errors.Is(err, shotmask.ErrMasking) || errcode.CodeOf(err) == errcode.PolicyDenied {
			msg = "masking could not be established"
		}
		return skipped(errcode.CodeOf(err), "failure screenshot not taken: "+msg)
	}
	st, err := artifact.Put(filepath.Join(e.r.o.RunsDir, e.r.runID), "failures", "png", "image/png", data)
	if err != nil {
		return skipped(errcode.CodeOf(err), "failure screenshot not taken: "+errMsg(err))
	}
	return Artifact{ArtifactID: st.ID, MimeType: st.MimeType, SHA256: st.SHA256, Size: st.Size,
		Kind: "failure_screenshot", Path: "failures/" + st.ID + ".png", StepID: stepID}, nil
}
