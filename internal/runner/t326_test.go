package runner

import (
	"context"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/target"
)

// workerLike hides the local session the way a worker target does: Session is nil, the stepper is all there is.
type workerLike struct{ *fakeOpener }

func (w workerLike) Open(ctx context.Context, opt target.Options) (*target.Opened, error) {
	op, err := w.fakeOpener.Open(ctx, opt)
	if err != nil {
		return nil, err
	}
	op.Stepper, op.Session = op.Session, nil
	return op, nil
}

// T326 #4: digits, however deeply nested, fails a worker-target test before setup.
func TestDigitsRefusedOnWorkerTargetBeforeSetup(t *testing.T) {
	fo := &fakeOpener{newDrv: func(int) *fakeDriver { return &fakeDriver{scene: staticScene(titleNode, goNode)} }, clearData: true}
	steps := "  - id: a\n    run_flow:\n      steps:\n        - id: b\n          assert:\n" +
		"            predicate: {kind: digits, expected: arabic_indic}\n" + assertTitle
	tr := runOne(t, testOptions(workerLike{fo}), writeTest(t, t.TempDir(), "a.fahis.yaml", "setup: {reset: clear_data}\n", steps))
	a := lastAttempt(tr)
	s := stepByID(a, "a/b")
	if tr.Result == Passed || s.ErrorCode != string(errcode.UnsupportedCapability) || !strings.Contains(s.Message, "digits needs a local session") {
		t.Fatalf("result=%s step=%+v steps=%v", tr.Result, s, stepIDs(a))
	}
	for _, e := range fo.events {
		if e == "clear" || e == "launch" {
			t.Fatalf("setup ran before the refusal: %v", fo.events)
		}
	}
}

// The same test on a local session still evaluates digits.
func TestDigitsRunsOnLocalTarget(t *testing.T) {
	steps := "  - id: d\n    assert:\n      predicate: {kind: digits, expected: arabic_indic}\n"
	tr := expectRun(t, okOptions(), "", steps)
	if tr.Result != Passed {
		t.Fatalf("result=%s steps=%v", tr.Result, stepIDs(lastAttempt(tr)))
	}
}
