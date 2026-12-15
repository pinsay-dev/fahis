package runner

import (
	"context"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

func TestNeedsAppReset(t *testing.T) {
	yes, no := true, false
	for _, c := range []struct {
		a    action.Action
		want bool
	}{
		{action.Action{Op: action.OpClearState}, true},
		{action.Action{Op: action.OpLaunch, ClearState: &yes}, true},
		{action.Action{Op: action.OpLaunch, ClearState: &no}, false},
		{action.Action{Op: action.OpLaunch}, false},
		{action.Action{Op: action.OpTap}, false},
	} {
		if got := needsAppReset(testspec.Step{Action: c.a}); got != c.want {
			t.Errorf("%s clearState=%v: got %v", c.a.Op, c.a.ClearState, got)
		}
	}
}

// T37: a launch with clearState gets the app-reset budget on top of actionTimeoutMs + 5 s. On a 3-core CI runner
// the iOS simulator reset (copy, uninstall, reinstall) outlived the plain bound.
func TestAppResetStepGetsItsBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var resetTook time.Duration = 60 * time.Second // longer than actionTimeoutMs + 5 s, inside the reset budget
		o := testOptions(&fakeOpener{newDrv: func(int) *fakeDriver {
			return &fakeDriver{scene: staticScene(titleNode, goNode), executeCtx: func(ctx context.Context, a driver.ResolvedAction) (driver.ActionResult, error) {
				if a.Kind == driver.KindLaunch {
					select {
					case <-time.After(resetTook):
					case <-ctx.Done():
						return driver.ActionResult{}, ctx.Err()
					}
				}
				return driver.ActionResult{Outcome: driver.OutcomeConfirmed}, nil
			}}
		}})
		dir := t.TempDir()
		launch := "  - id: open\n    launch:\n      appId: \"$app\"\n      clearState: true\n"
		p := writeTest(t, dir, "a.fahis.yaml", "", launch+assertTitle)
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		body := strings.Replace(string(b), "actionTimeoutMs: 300", "actionTimeoutMs: 1000", 1)
		if body == string(b) {
			t.Fatal("the fixture header no longer sets actionTimeoutMs: 300")
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		res, err := Run(context.Background(), []string{p}, o)
		if err != nil {
			t.Fatal(err)
		}
		if s := stepByID(lastAttempt(&res.Tests[0]), "open"); s.Status != StepPassed {
			t.Fatalf("a 60 s reset failed the step: %+v", s)
		}

		resetTook = time.Hour // never answers: the step fails at the extended bound, with the budget named
		o.Timeout = 10 * time.Minute
		res, err = Run(context.Background(), []string{p}, o)
		if err != nil {
			t.Fatal(err)
		}
		s := stepByID(lastAttempt(&res.Tests[0]), "open")
		want := "the driver did not answer within 126 s (actionTimeoutMs + 5 s + 120 s for the app reset); the action may or may not have happened"
		if s.ErrorCode != string(errcode.ActionTimeout) || s.Message != want {
			t.Fatalf("step = %+v", s)
		}
	})
}
