package runner

import (
	"context"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver/webtv"
	"github.com/pinsay-dev/fahis/internal/target"
)

// endConsoleDriver is the end check's fake driver with a page console of one line.
type endConsoleDriver struct{ *endDriver }

func (endConsoleDriver) ReadConsole(context.Context) (webtv.ConsoleLog, error) {
	return qaOneLine(), nil
}

type endConsoleOpener struct{ drv *endDriver }

func (o endConsoleOpener) Open(ctx context.Context, opt target.Options) (*target.Opened, error) {
	op, err := endOpener(o).Open(ctx, opt)
	if err == nil {
		op.Session.Driver = endConsoleDriver{o.drv}
		op.TargetMode = target.TizenModeDevTools
	}
	return op, err
}

func qaOneLine() webtv.ConsoleLog {
	return webtv.ConsoleLog{ClockError: 2 * time.Millisecond, Entries: []webtv.ConsoleEntry{
		{At: time.Now(), Level: "error", Source: "console", Text: "QA-LINE"},
	}}
}

// The console is in the evidence of every kind of failed attempt, not only of a failed step.
func TestQAConsoleOfExpectedFailureAndEndCheck(t *testing.T) {
	check := func(t *testing.T, tr *TestResult, step string) {
		t.Helper()
		ev := lastAttempt(tr).Evidence
		if ev == nil || ev.StepID != step || ev.Console == nil || ev.Console.Status != "read" || ev.Counts.PageErrors != 1 {
			t.Fatalf("result=%s evidence=%+v", tr.Result, ev)
		}
		for _, r := range ev.Rows {
			if r.Kind == "console" && r.Text == "QA-LINE" {
				return
			}
		}
		t.Fatalf("the line is not in the rows: %+v", ev.Rows)
	}
	t.Run("expected failure", func(t *testing.T) {
		_, op := newConsole(func(context.Context) (webtv.ConsoleLog, error) { return qaOneLine(), nil })
		tr := expectRun(t, consoleOptions(op, "on", "all"), "expect: {result: failed, step: bad, errorCode: ASSERTION_FAILED}\n", badTitle)
		if tr.Result != Passed {
			t.Fatalf("result=%s", tr.Result)
		}
		check(t, tr, "bad")
	})
	t.Run("end check", func(t *testing.T) {
		stepReads := learnStepReads(t, "1000", assertThenTap)
		withEndCheck(t, 50*time.Millisecond)
		d := &endDriver{fakeDriver: &fakeDriver{scene: staticScene(titleNode, goNode), caps: defaultCaps()}, stepReads: stepReads}
		d.obs = crashObs(d)
		o := consoleOptions(endConsoleOpener{d}, "on", "all")
		o.RunsDir = ""
		tr := guardRun(t, o, "1000", assertThenTap, "")
		if tr.Result != Failed {
			t.Fatalf("result=%s", tr.Result)
		}
		check(t, tr, "end-check")
	})
}
