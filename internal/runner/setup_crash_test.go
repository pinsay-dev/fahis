package runner

import (
	"context"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/target"
)

// setupErrOpener fails Open, or with launch the Launch of an opened target, with err.
type setupErrOpener struct {
	err    error
	launch bool
}

func (o setupErrOpener) Open(ctx context.Context, opt target.Options) (*target.Opened, error) {
	if !o.launch {
		return nil, o.err
	}
	op, err := (&fakeOpener{newDrv: func(int) *fakeDriver { return &fakeDriver{scene: staticScene(titleNode, goNode)} }}).Open(ctx, opt)
	if err != nil {
		return nil, err
	}
	op.ClearData = func(context.Context) error { return nil }
	op.Launch = func(context.Context) error { return o.err }
	return op, nil
}

// A crash of the app while the session is set up is a failed test (exit code 1); any other setup error, also one with
// the same code, stays an infrastructure error (exit code 4).
func TestSetupCrashIsAFailedTest(t *testing.T) {
	crash := errcode.Wrap(errcode.PreconditionFailed, "the app under test crashed (x)", driver.ErrAppCrashed)
	for name, tc := range map[string]struct {
		err    error
		launch bool
		want   Result
		exit   int
	}{
		"open, crash":        {crash, false, Failed, 1},
		"launch, crash":      {crash, true, Failed, 1},
		"open, no crash":     {errcode.New(errcode.DriverError, "app a did not reach the foreground within 15s"), false, InfrastructureError, 4},
		"launch, no crash":   {errcode.New(errcode.DriverError, "app a did not reach the foreground within 15s"), true, InfrastructureError, 4},
		"open, other reason": {errcode.New(errcode.PreconditionFailed, "x"), false, InfrastructureError, 4},
	} {
		t.Run(name, func(t *testing.T) {
			setup := "setup: {launch: true}\n"
			if tc.launch {
				setup = "setup: {launch: true, reset: clear_data}\n"
			}
			tr := guardRun(t, guardOptions(nil).withOpener(setupErrOpener{tc.err, tc.launch}), "", assertTitle, setup)
			s := tr.Attempts[0].Steps[0]
			if tr.Result != tc.want || tr.ExitCode != tc.exit || s.ID != "setup" || s.ErrorCode != string(errcode.CodeOf(tc.err)) {
				t.Fatalf("result %s exit %d step %+v", tr.Result, tr.ExitCode, s)
			}
		})
	}
}
