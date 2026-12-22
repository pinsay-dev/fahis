package runner

import (
	"bytes"
	"context"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/orchestrator"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/target"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

const missingWait = `  - id: ready
    wait:
      predicate:
        kind: visible
        selector: {accessibilityId: missing}
      timeoutMs: 100
`

func TestPassed(t *testing.T) {
	op := newOpener(staticScene(titleNode, goNode))
	p := writeTest(t, t.TempDir(), "a.fahis.yaml", "", tapGo+assertTitle+stopApp)
	tr := runOne(t, testOptions(op), p)
	if tr.Result != Passed || tr.ExitCode != 0 || len(tr.Attempts) != 1 {
		t.Fatalf("result=%s exit=%d attempts=%d: %+v", tr.Result, tr.ExitCode, len(tr.Attempts), tr.Attempts)
	}
	if tr.RequiredAssertionsExecuted != 1 {
		t.Fatalf("required assertions = %d, want 1", tr.RequiredAssertionsExecuted)
	}
	// One tap and one terminate (cleanup): each dispatched once.
	if n := op.driverAt(0).executeCount(); n != 2 {
		t.Fatalf("Execute count = %d, want 2", n)
	}
	if s := stepByID(tr.Attempts[0], "stop"); s == nil || !s.Cleanup || s.Status != StepPassed {
		t.Fatalf("cleanup step: %+v", s)
	}
	if tr.SHA256 == "" || tr.Target != "dev" || tr.Platform != driver.Android || tr.AppID != testApp {
		t.Fatalf("metadata: %+v", tr)
	}
	if op.driverAt(0).closed != 1 {
		t.Fatalf("session closed %d times", op.driverAt(0).closed)
	}
}

func TestFailedAssertion(t *testing.T) {
	op := newOpener(staticScene(node{id: "title", text: "Other", bounds: titleNode.bounds}))
	tr := runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle))
	if tr.Result != Failed || tr.ExitCode != 1 || lastAttempt(tr).ErrorCode != string(errcode.AssertionFailed) {
		t.Fatalf("result=%s exit=%d code=%s", tr.Result, tr.ExitCode, lastAttempt(tr).ErrorCode)
	}
	if tr.RequiredAssertionsExecuted != 1 {
		t.Fatalf("an evaluated, unsatisfied assertion still counts as executed; got %d", tr.RequiredAssertionsExecuted)
	}
}

func TestFailedTextAssertionHintsAtName(t *testing.T) {
	// Flutter Semantics: the value lives in the accessible name and the element has no text.
	op := newOpener(staticScene(node{id: "title", label: "Welcome", bounds: titleNode.bounds}))
	tr := runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle))
	sr := stepByID(lastAttempt(tr), "check")
	if tr.Result != Failed || sr == nil || !strings.Contains(sr.Message, assertion.NameHint) || strings.Contains(sr.Message, `observed "Welcome"`) {
		t.Fatalf("result=%s step=%+v", tr.Result, sr)
	}
	// An element with text that differs gets no hint.
	op = newOpener(staticScene(node{id: "title", text: "Other", label: "Welcome", bounds: titleNode.bounds}))
	tr = runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle))
	if sr := stepByID(lastAttempt(tr), "check"); sr == nil || strings.Contains(sr.Message, "no text") {
		t.Fatalf("unexpected hint: %+v", sr)
	}
}

// Seeded false pass: the assertion targets an element that exists but is not the one the test means.
func TestWrongTargetFails(t *testing.T) {
	op := newOpener(staticScene(titleNode, goNode))
	steps := `  - id: check
    assert:
      predicate:
        kind: text
        selector: {accessibilityId: go}
        expected: Welcome
        match: exact
`
	tr := runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", steps))
	if tr.Result != Failed || tr.ExitCode != 1 {
		t.Fatalf("wrong target must fail: result=%s exit=%d", tr.Result, tr.ExitCode)
	}
}

// Seeded false pass: a test with no required assertion (hand-made, as a draft parses) can never pass.
func TestZeroAssertionsFail(t *testing.T) {
	for name, steps := range map[string]string{
		"only-tap":             tapGo,
		"optional-assert-only": strings.Replace(assertTitle, "  - id: check\n", "  - id: check\n    optional: true\n", 1),
	} {
		t.Run(name, func(t *testing.T) {
			data := strings.Replace(header, "status: validated", "status: draft", 1) + "steps:\n" + steps
			test, err := testspec.Parse([]byte(data), "draft.fahis.yaml")
			if err != nil {
				t.Fatal(err)
			}
			op := newOpener(staticScene(titleNode, goNode))
			o, err := testOptions(op).withDefaults()
			if err != nil {
				t.Fatal(err)
			}
			r := &runCtx{o: o, runID: "run_x"}
			tr := r.runTest(context.Background(), TestResult{Path: "draft", Name: "t", Target: "dev", Platform: driver.Android}, test)
			if tr.Result != Failed || tr.ExitCode != 1 || lastAttempt(&tr).ErrorCode != string(errcode.AssertionFailed) {
				t.Fatalf("result=%s exit=%d code=%s", tr.Result, tr.ExitCode, lastAttempt(&tr).ErrorCode)
			}
			if s := stepByID(lastAttempt(&tr), "pass-rule"); s == nil || !contains(s.Message, "no required assertion executed") {
				t.Fatalf("pass-rule step: %+v", s)
			}
			if tr.RequiredAssertionsExecuted != 0 {
				t.Fatalf("required = %d", tr.RequiredAssertionsExecuted)
			}
		})
	}
}

func TestWaitTimeout(t *testing.T) {
	op := newOpener(staticScene(titleNode))
	tr := runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", missingWait+assertTitle))
	a := lastAttempt(tr)
	if tr.Result != Failed || a.ErrorCode != string(errcode.WaitTimeout) || tr.ExitCode != 1 {
		t.Fatalf("result=%s code=%s exit=%d", tr.Result, a.ErrorCode, tr.ExitCode)
	}
	if s := stepByID(a, "check"); s == nil || s.Status != StepNotRun {
		t.Fatalf("later step must be not_run: %+v", s)
	}
}

func TestAmbiguousTapNeverExecutes(t *testing.T) {
	op := newOpener(staticScene(titleNode, goNode, goNode))
	tr := runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", tapGo+assertTitle))
	a := lastAttempt(tr)
	if tr.Result != Failed || a.ErrorCode != string(errcode.AmbiguousSelector) {
		t.Fatalf("result=%s code=%s", tr.Result, a.ErrorCode)
	}
	if n := op.driverAt(0).executeCount(); n != 0 {
		t.Fatalf("Execute count = %d, want 0", n)
	}
	if s := stepByID(a, "go"); s == nil || s.Outcome != string(errcode.NotStarted) {
		t.Fatalf("step: %+v", s)
	}
}

func TestUncertainTapIsNeverRepeated(t *testing.T) {
	hooks := map[string]func(int, driver.ResolvedAction) (driver.ActionResult, error){
		"unknown-outcome": func(int, driver.ResolvedAction) (driver.ActionResult, error) {
			return driver.ActionResult{Outcome: driver.OutcomeUnknown}, nil
		},
		"uncertain-error": func(int, driver.ResolvedAction) (driver.ActionResult, error) {
			return driver.ActionResult{}, errcode.New(errcode.UncertainOutcome, "the tap may have happened")
		},
		"action-timeout": func(int, driver.ResolvedAction) (driver.ActionResult, error) {
			return driver.ActionResult{}, errcode.New(errcode.ActionTimeout, "no answer after dispatch")
		},
	}
	for name, hook := range hooks {
		t.Run(name, func(t *testing.T) {
			op := &fakeOpener{newDrv: func(int) *fakeDriver {
				return &fakeDriver{scene: staticScene(titleNode, goNode), executeHook: hook}
			}}
			o := testOptions(op)
			o.Retries = 2
			tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", tapGo+assertTitle))
			if tr.Result != InfrastructureError || tr.ExitCode != 4 || len(tr.Attempts) != 1 {
				t.Fatalf("result=%s exit=%d attempts=%d", tr.Result, tr.ExitCode, len(tr.Attempts))
			}
			if n := op.driverAt(0).executeCount(); n != 1 {
				t.Fatalf("Execute count = %d, want 1 (an uncertain mutation is never repeated)", n)
			}
			if op.openCount() != 1 {
				t.Fatalf("opened %d times", op.openCount())
			}
		})
	}
}

func TestFlakyWhenRetryPasses(t *testing.T) {
	op := &fakeOpener{newDrv: func(open int) *fakeDriver {
		text := "Other"
		if open >= 2 {
			text = "Welcome"
		}
		return &fakeDriver{scene: staticScene(node{id: "title", text: text, bounds: titleNode.bounds})}
	}}
	o := testOptions(op)
	o.Retries = 1
	tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle))
	if tr.Result != Flaky || tr.ExitCode != 1 || len(tr.Attempts) != 2 {
		t.Fatalf("result=%s exit=%d attempts=%d", tr.Result, tr.ExitCode, len(tr.Attempts))
	}
	if tr.Attempts[0].Result != Failed || tr.Attempts[1].Result != Passed {
		t.Fatalf("attempts: %+v", tr.Attempts)
	}
	if op.openCount() != 2 || op.opens[1].SessionID == op.opens[0].SessionID {
		t.Fatalf("setup must run before each attempt with its own session: %+v", op.opens)
	}
}

func TestRetriesExhausted(t *testing.T) {
	op := newOpener(staticScene(node{id: "title", text: "Other", bounds: titleNode.bounds}))
	o := testOptions(op)
	o.Retries = 2
	tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle))
	if tr.Result != Failed || len(tr.Attempts) != 3 || tr.ExitCode != 1 {
		t.Fatalf("result=%s attempts=%d exit=%d", tr.Result, len(tr.Attempts), tr.ExitCode)
	}
}

func TestRetriesBounded(t *testing.T) {
	o := testOptions(newOpener(staticScene(titleNode)))
	o.Retries = 6
	_, err := Run(context.Background(), []string{writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle)}, o)
	if codeOf(err) != errcode.InvalidInput {
		t.Fatalf("err = %v", err)
	}
}

func TestSetupOpenError(t *testing.T) {
	op := &fakeOpener{err: errcode.New(errcode.DriverError, "adb died"), newDrv: nil}
	tr := runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle))
	if tr.Result != InfrastructureError || tr.ExitCode != 4 || lastAttempt(tr).ErrorCode != string(errcode.DriverError) {
		t.Fatalf("result=%s exit=%d code=%s", tr.Result, tr.ExitCode, lastAttempt(tr).ErrorCode)
	}
	// A device that is not connected is a missing prerequisite (exit 3), still an infrastructure result.
	op = &fakeOpener{err: errcode.New(errcode.PrerequisiteMissing, "device not connected")}
	tr = runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle))
	if tr.Result != InfrastructureError || tr.ExitCode != 3 {
		t.Fatalf("result=%s exit=%d", tr.Result, tr.ExitCode)
	}
}

func terminateFails(int, driver.ResolvedAction) (driver.ActionResult, error) {
	return driver.ActionResult{}, errcode.New(errcode.DriverError, "cannot terminate")
}

func TestCleanupErrorAfterPass(t *testing.T) {
	op := &fakeOpener{newDrv: func(int) *fakeDriver {
		return &fakeDriver{scene: staticScene(titleNode), executeHook: terminateFails}
	}}
	tr := runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle+stopApp))
	a := lastAttempt(tr)
	if tr.Result != InfrastructureError || tr.ExitCode != 4 || tr.CleanupError == "" {
		t.Fatalf("result=%s exit=%d cleanup=%q", tr.Result, tr.ExitCode, tr.CleanupError)
	}
	if s := stepByID(a, "check"); s == nil || s.Status != StepPassed {
		t.Fatalf("the original steps are kept: %+v", a.Steps)
	}
	if s := stepByID(a, "stop"); s == nil || s.Status != StepFailed || !s.Cleanup {
		t.Fatalf("cleanup step: %+v", s)
	}
}

func TestCleanupErrorAfterFailureKeepsFailure(t *testing.T) {
	op := &fakeOpener{newDrv: func(int) *fakeDriver {
		return &fakeDriver{scene: staticScene(node{id: "title", text: "Other", bounds: titleNode.bounds}), executeHook: terminateFails}
	}}
	tr := runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle+stopApp))
	if tr.Result != Failed || tr.ExitCode != 1 || lastAttempt(tr).ErrorCode != string(errcode.AssertionFailed) {
		t.Fatalf("the original failure must survive: result=%s exit=%d code=%s", tr.Result, tr.ExitCode, lastAttempt(tr).ErrorCode)
	}
	if tr.CleanupError == "" {
		t.Fatal("CleanupError must be set")
	}
}

func TestSessionCloseErrorAfterPass(t *testing.T) {
	op := &fakeOpener{newDrv: func(int) *fakeDriver {
		return &fakeDriver{scene: staticScene(titleNode), closeErr: errcode.New(errcode.DriverError, "close failed")}
	}}
	tr := runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle))
	if tr.Result != InfrastructureError || !contains(tr.CleanupError, "close session") {
		t.Fatalf("result=%s cleanup=%q", tr.Result, tr.CleanupError)
	}
}

func TestCleanupRunsAfterDeadlineExpired(t *testing.T) {
	op := newOpener(staticScene(titleNode))
	o := testOptions(op)
	o.Timeout = 150 * time.Millisecond
	steps := `  - id: ready
    wait:
      predicate:
        kind: visible
        selector: {accessibilityId: missing}
      timeoutMs: 5000
` + assertTitle + stopApp
	tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", steps))
	a := lastAttempt(tr)
	if tr.Result != Failed || a.ErrorCode != string(errcode.ActionTimeout) {
		t.Fatalf("result=%s code=%s", tr.Result, a.ErrorCode)
	}
	if n := op.driverAt(0).executeCount(); n != 1 {
		t.Fatalf("cleanup must run once on its own budget after the deadline, Execute count = %d", n)
	}
	if s := stepByID(a, "stop"); s == nil || s.Status != StepPassed {
		t.Fatalf("cleanup step: %+v", s)
	}
}

const optionalDPad = `  - id: dpad
    optional: true
    press_dpad:
      key: SELECT
`

func TestOptionalUnsupportedStep(t *testing.T) {
	newOp := func() *fakeOpener {
		return &fakeOpener{newDrv: func(int) *fakeDriver {
			caps := defaultCaps()
			caps[driver.CapDPad] = driver.Unsupported("no d-pad")
			return &fakeDriver{scene: staticScene(titleNode), caps: caps}
		}}
	}
	steps := optionalDPad + assertTitle
	p := writeTest(t, t.TempDir(), "a.fahis.yaml", "", steps)

	op := newOp()
	tr := runOne(t, testOptions(op), p)
	if tr.Result != Failed || tr.ExitCode != 3 || lastAttempt(tr).ErrorCode != string(errcode.UnsupportedCapability) {
		t.Fatalf("without --allow-optional: result=%s exit=%d code=%s", tr.Result, tr.ExitCode, lastAttempt(tr).ErrorCode)
	}
	if op.driverAt(0).executeCount() != 0 || op.driverAt(0).observes != 0 {
		t.Fatal("preflight must fail before any step runs")
	}

	op = newOp()
	o := testOptions(op)
	o.AllowOptional = true
	tr = runOne(t, o, p)
	if tr.Result != Passed {
		t.Fatalf("with --allow-optional: result=%s %+v", tr.Result, tr.Attempts)
	}
	if s := stepByID(lastAttempt(tr), "dpad"); s == nil || s.Status != StepSkipped {
		t.Fatalf("dpad step: %+v", s)
	}
	if op.driverAt(0).executeCount() != 0 {
		t.Fatal("a skipped step must not be dispatched")
	}
}

func TestRequiresUnsupported(t *testing.T) {
	op := newOpener(staticScene(titleNode))
	tr := runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "requires: [layout_direction]\n", assertTitle))
	if tr.Result != Failed || tr.ExitCode != 3 || lastAttempt(tr).ErrorCode != string(errcode.UnsupportedCapability) {
		t.Fatalf("result=%s exit=%d code=%s", tr.Result, tr.ExitCode, lastAttempt(tr).ErrorCode)
	}
	if op.driverAt(0).observes != 0 {
		t.Fatal("no step may run")
	}
}

func TestDraftIsRefusedAndNothingOpens(t *testing.T) {
	dir := t.TempDir()
	good := writeTest(t, dir, "good.fahis.yaml", "", assertTitle)
	draft := filepath.Join(dir, "draft.fahis.yaml")
	writeFile(t, draft, strings.Replace(header, "status: validated", "status: draft", 1)+"steps:\n"+tapGo)
	op := newOpener(staticScene(titleNode))
	res, err := Run(context.Background(), []string{good, draft}, testOptions(op))
	if codeOf(err) != errcode.InvalidInput || res != nil {
		t.Fatalf("res=%v err=%v", res, err)
	}
	if !contains(err.Error(), "draft.fahis.yaml") || contains(err.Error(), "good.fahis.yaml") {
		t.Fatalf("the message must list the offending file only: %v", err)
	}
	if op.openCount() != 0 {
		t.Fatal("a device was opened")
	}
}

func TestTypeScriptIsRefused(t *testing.T) {
	op := newOpener(staticScene(titleNode))
	_, err := Run(context.Background(), []string{"login.fahis.ts"}, testOptions(op))
	if codeOf(err) != errcode.InvalidInput || !contains(err.Error(), "TypeScript") {
		t.Fatalf("err = %v", err)
	}
	if op.openCount() != 0 {
		t.Fatal("a device was opened")
	}
}

func TestMissingSecretEnvFailsBeforeOpen(t *testing.T) {
	t.Setenv("FAHIS_TEST_PASSWORD", "")
	steps := `  - id: pw
    fill:
      target: {selector: {accessibilityId: go}}
      secret: pw
` + assertTitle
	op := newOpener(staticScene(titleNode, goNode))
	tr := runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "secrets:\n  pw: FAHIS_TEST_PASSWORD\n", steps))
	if tr.Result != Failed || tr.ExitCode != 2 || lastAttempt(tr).ErrorCode != string(errcode.InvalidInput) {
		t.Fatalf("result=%s exit=%d code=%s", tr.Result, tr.ExitCode, lastAttempt(tr).ErrorCode)
	}
	if op.openCount() != 0 {
		t.Fatal("must fail before any device work")
	}
}

func TestMissingLaunchArgumentSecretEnvFailsBeforeOpen(t *testing.T) {
	t.Setenv("FAHIS_TEST_PASSWORD", "")
	steps := `  - id: l
    launch: {appId: $app, arguments: {tok: {secret: pw}}}
` + assertTitle
	op := newOpener(staticScene(titleNode))
	tr := runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "secrets:\n  pw: FAHIS_TEST_PASSWORD\n", steps))
	if tr.Result != Failed || tr.ExitCode != 2 || lastAttempt(tr).ErrorCode != string(errcode.InvalidInput) {
		t.Fatalf("result=%s exit=%d code=%s", tr.Result, tr.ExitCode, lastAttempt(tr).ErrorCode)
	}
	if msg := lastAttempt(tr).Steps[0].Message; !strings.Contains(msg, "FAHIS_TEST_PASSWORD") {
		t.Fatalf("message = %q", msg)
	}
	if op.openCount() != 0 {
		t.Fatal("must fail before any device work")
	}
}

func TestClearDataSetupOrder(t *testing.T) {
	op := newOpener(staticScene(titleNode))
	op.clearData = true
	p := writeTest(t, t.TempDir(), "a.fahis.yaml", "setup:\n  reset: clear_data\n  launch: true\n", assertTitle)
	tr := runOne(t, testOptions(op), p)
	if tr.Result != Passed {
		t.Fatalf("result=%s %+v", tr.Result, tr.Attempts)
	}
	if want := []string{"open", "clear", "launch"}; !slices.Equal(op.events, want) {
		t.Fatalf("events = %v, want %v", op.events, want)
	}
	if op.opens[0].Launch {
		t.Fatal("the app must not be launched before its data is cleared")
	}

	op = newOpener(staticScene(titleNode))
	runOne(t, testOptions(op), writeTest(t, t.TempDir(), "b.fahis.yaml", "", assertTitle))
	if !op.opens[0].Launch {
		t.Fatal("setup.launch defaults to true")
	}
}

func TestClearDataUnsupportedIsInfrastructure(t *testing.T) {
	op := newOpener(staticScene(titleNode)) // no ClearData
	tr := runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "setup:\n  reset: clear_data\n", assertTitle))
	if tr.Result != InfrastructureError || tr.ExitCode != 3 || lastAttempt(tr).ErrorCode != string(errcode.UnsupportedCapability) {
		t.Fatalf("result=%s exit=%d code=%s", tr.Result, tr.ExitCode, lastAttempt(tr).ErrorCode)
	}
}

func TestNoCompatibleTargetFails(t *testing.T) {
	op := newOpener(staticScene(titleNode))
	o := testOptions(op)
	cfg := o.Config
	cfg.Targets = map[string]configTarget{"tv": {Platform: "android-tv", Device: "tv", App: testApp}}
	o.Config = cfg
	o.Targets = []string{"tv"}
	tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle))
	if tr.Result != Failed || tr.ExitCode != 3 || lastAttempt(tr).ErrorCode != string(errcode.UnsupportedCapability) {
		t.Fatalf("result=%s exit=%d", tr.Result, tr.ExitCode)
	}
	if op.openCount() != 0 {
		t.Fatal("opened a device")
	}
}

func TestTargetSelection(t *testing.T) {
	op := newOpener(staticScene(titleNode))
	o := testOptions(op)
	o.Config.Targets["second"] = configTarget{Platform: "android", Device: "d2", App: testApp}
	p := writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle)
	if _, err := Run(context.Background(), []string{p}, o); codeOf(err) != errcode.InvalidInput {
		t.Fatalf("two compatible targets and no --target must be INVALID_INPUT, got %v", err)
	}
	o.Targets = []string{"nope"}
	if _, err := Run(context.Background(), []string{p}, o); codeOf(err) != errcode.InvalidInput {
		t.Fatalf("unknown target: %v", err)
	}
	o.Targets = []string{"dev", "second"}
	res, err := Run(context.Background(), []string{p}, o)
	if err != nil || len(res.Tests) != 2 || res.Tests[0].Target != "dev" || res.Tests[1].Target != "second" {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

func TestExpandPathsDeterministic(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"z/b.fahis.yaml", "a.fahis.yml", "m/n/c.fahis.yaml", "ignore.txt", "z/notes.md"} {
		writeFile(t, filepath.Join(dir, f), "x")
	}
	got, err := ExpandPaths([]string{dir, filepath.Join(dir, "a.fahis.yml"), dir})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"a.fahis.yml", "m/n/c.fahis.yaml", "z/b.fahis.yaml"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i, w := range want {
		if filepath.ToSlash(got[i]) != filepath.ToSlash(filepath.Join(dir, w)) {
			t.Fatalf("got %v, want %v under %s", got, want, dir)
		}
	}
	again, _ := ExpandPaths([]string{filepath.Join(dir, "z"), dir})
	if !slices.Equal(again, got) {
		t.Fatalf("order depends on argument order: %v vs %v", again, got)
	}
	if _, err := ExpandPaths([]string{filepath.Join(dir, "missing")}); codeOf(err) != errcode.InvalidInput {
		t.Fatalf("err = %v", err)
	}
}

func TestTagsAreOR(t *testing.T) {
	dir := t.TempDir()
	pa := writeTest(t, dir, "a.fahis.yaml", "tags: [a]\n", assertTitle)
	pb := writeTest(t, dir, "b.fahis.yaml", "tags: [b, x]\n", assertTitle)
	pc := writeTest(t, dir, "c.fahis.yaml", "tags: [c]\n", assertTitle)
	pd := writeTest(t, dir, "d.fahis.yaml", "", assertTitle)
	o := testOptions(newOpener(staticScene(titleNode)))
	o.Tags = []string{"a", "x"}
	res, err := Run(context.Background(), []string{pa, pb, pc, pd}, o)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, tr := range res.Tests {
		paths = append(paths, filepath.Base(tr.Path))
	}
	if !slices.Equal(paths, []string{"a.fahis.yaml", "b.fahis.yaml"}) {
		t.Fatalf("tests = %v (others must not appear at all)", paths)
	}
	o.Tags = nil
	res, _ = Run(context.Background(), []string{pa, pb, pc, pd}, o)
	if len(res.Tests) != 4 {
		t.Fatalf("no tag means all: %d", len(res.Tests))
	}
}

func TestFailFastStopsAdmission(t *testing.T) {
	dir := t.TempDir()
	p1 := writeTest(t, dir, "1.fahis.yaml", "", assertTitle)
	p2 := writeTest(t, dir, "2.fahis.yaml", "", assertTitle)
	failing := func() *fakeOpener {
		return newOpener(staticScene(node{id: "title", text: "Other", bounds: titleNode.bounds}))
	}

	op := failing()
	o := testOptions(op)
	o.FailFast = true
	res, err := Run(context.Background(), []string{p1, p2}, o)
	if err != nil {
		t.Fatal(err)
	}
	if res.Tests[0].Result != Failed || res.Tests[1].Result != Skipped || op.openCount() != 1 || res.ExitCode != 1 {
		t.Fatalf("results %s/%s opens=%d exit=%d", res.Tests[0].Result, res.Tests[1].Result, op.openCount(), res.ExitCode)
	}
	if res.Tests[1].ExitCode != 0 || res.Tests[1].Attempts == nil {
		t.Fatalf("a skipped test: %+v", res.Tests[1])
	}

	op = failing()
	res, _ = Run(context.Background(), []string{p1, p2}, testOptions(op))
	if res.Tests[1].Result != Failed || op.openCount() != 2 {
		t.Fatalf("without --fail-fast both run: %s opens=%d", res.Tests[1].Result, op.openCount())
	}
}

func TestActionabilityWaitsForStableBounds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// Fake time: the 300 ms actionability window and the 50 ms stability gap run on the bubble's clock, which
		// advances only when every goroutine waits, so CPU load cannot use up the window.
		// The button moves for its first two observations (a screen transition), then stays.
		scene := func(n int) []node {
			b := goNode.bounds
			if n < 3 {
				b[1] += n * 40
				b[3] += n * 40
			}
			return []node{titleNode, {id: "go", text: "Go", bounds: b}}
		}
		var atDispatch int
		op := &fakeOpener{newDrv: func(int) *fakeDriver {
			d := &fakeDriver{scene: scene}
			d.executeHook = func(int, driver.ResolvedAction) (driver.ActionResult, error) {
				d.mu.Lock()
				atDispatch = d.observes
				d.mu.Unlock()
				return driver.ActionResult{Outcome: driver.OutcomeConfirmed, DispatchedAt: time.Now().UTC()}, nil
			}
			return d
		}}
		tr := runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", tapGo+assertTitle))
		if tr.Result != Passed {
			t.Fatalf("result=%s %+v", tr.Result, tr.Attempts)
		}
		if n := op.driverAt(0).executeCount(); n != 1 {
			t.Fatalf("Execute count = %d, want 1", n)
		}
		if atDispatch < 4 {
			t.Fatalf("the runner dispatched at observation %d; it must see equal bounds twice (want at least 4)", atDispatch)
		}
	})
}

func TestActionabilityTimesOutWhileMoving(t *testing.T) {
	scene := func(n int) []node {
		b := goNode.bounds
		b[1] += n * 10
		b[3] += n * 10
		return []node{titleNode, {id: "go", text: "Go", bounds: b}}
	}
	op := newOpener(scene)
	tr := runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", tapGo+assertTitle))
	a := lastAttempt(tr)
	if tr.Result != Failed || a.ErrorCode != string(errcode.ActionTimeout) || op.driverAt(0).executeCount() != 0 {
		t.Fatalf("result=%s code=%s exec=%d", tr.Result, a.ErrorCode, op.driverAt(0).executeCount())
	}
	if s := stepByID(a, "go"); s == nil || s.Outcome != string(errcode.NotStarted) {
		t.Fatalf("step: %+v", s)
	}
}

func TestMissingElementOnTap(t *testing.T) {
	op := newOpener(staticScene(titleNode))
	tr := runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", tapGo+assertTitle))
	if tr.Result != Failed || lastAttempt(tr).ErrorCode != string(errcode.ElementNotFound) || op.driverAt(0).executeCount() != 0 {
		t.Fatalf("result=%s code=%s", tr.Result, lastAttempt(tr).ErrorCode)
	}
}

func TestCancelledRunSkipsAndExits130(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	op := newOpener(staticScene(titleNode))
	res, err := Run(ctx, []string{writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle)}, testOptions(op))
	if err != nil {
		t.Fatal(err)
	}
	if res.ExitCode != errcode.ExitCancelled || res.Tests[0].Result != Skipped || op.openCount() != 0 {
		t.Fatalf("exit=%d result=%s opens=%d", res.ExitCode, res.Tests[0].Result, op.openCount())
	}
}

func TestCancelledDuringTestIsNotRetried(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	op := &fakeOpener{newDrv: func(int) *fakeDriver {
		return &fakeDriver{scene: func(int) []node { cancel(); return []node{{id: "title", text: "Other", bounds: titleNode.bounds}} }}
	}}
	o := testOptions(op)
	o.Retries = 3
	res, err := Run(ctx, []string{writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle)}, o)
	if err != nil {
		t.Fatal(err)
	}
	tr := res.Tests[0]
	if tr.Result != InfrastructureError || lastAttempt(&tr).ErrorCode != "" {
		t.Fatalf("cancelled: result=%s code=%q, want infrastructure_error with no code", tr.Result, lastAttempt(&tr).ErrorCode)
	}
	if tr.ExitCode != errcode.ExitCancelled || res.ExitCode != errcode.ExitCancelled || len(tr.Attempts) != 1 {
		t.Fatalf("exit=%d run=%d attempts=%d", tr.ExitCode, res.ExitCode, len(tr.Attempts))
	}
}

func TestRunMetadataAndAggregate(t *testing.T) {
	dir := t.TempDir()
	pass := writeTest(t, dir, "a.fahis.yaml", "", assertTitle)
	op := newOpener(staticScene(titleNode))
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	o := testOptions(op)
	o.Now = func() time.Time { return now }
	res, err := Run(context.Background(), []string{pass}, o)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(res.RunID, "run_20261203T100000Z_") || len(res.RunID) != len("run_20261203T100000Z_")+8 {
		t.Fatalf("run id %q", res.RunID)
	}
	if res.ExitCode != 0 || res.FahisVersion == "" {
		t.Fatalf("%+v", res)
	}
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := mkWrite(path, body); err != nil {
		t.Fatal(err)
	}
}

// --- Phase 3 scheduling (T47) ---

type memSource struct{ t orchestrator.Telemetry }

func (m memSource) Sample(context.Context) orchestrator.Telemetry { return m.t }

func plentySource() orchestrator.Source {
	return memSource{orchestrator.Telemetry{Known: true, MemTotalMiB: 65536, MemAvailableMiB: 32768, LogicalCPUs: 16, Sources: []string{"fake"}}}
}

// withScheduler plugs the fake telemetry source into a run.
func withScheduler(o Options, workers string, src orchestrator.Source) Options {
	o.Workers = workers
	o.Scheduler = func(ctx context.Context, units []orchestrator.Request) (*orchestrator.Scheduler, error) {
		w, err := orchestrator.ParseWorkers(workers)
		if err != nil {
			return nil, err
		}
		return orchestrator.New(ctx, orchestrator.Options{Resources: o.Config.Resources, Workers: w, Source: src}, units)
	}
	return o
}

// trackDriver reports its Close to the opener so tests see how many sessions are open at once.
type trackDriver struct {
	*fakeDriver
	onClose func()
}

func (d *trackDriver) Close(ctx context.Context) error {
	d.onClose()
	return d.fakeDriver.Close(ctx)
}

type trackOpener struct {
	scene    func(n int) []node
	cur, max atomic.Int64
	opens    atomic.Int64
	onOpen   func(open int64)
}

func (o *trackOpener) Open(_ context.Context, opt target.Options) (*target.Opened, error) {
	n := o.opens.Add(1)
	c := o.cur.Add(1)
	for m := o.max.Load(); c > m && !o.max.CompareAndSwap(m, c); m = o.max.Load() {
	}
	if o.onOpen != nil {
		o.onOpen(n)
	}
	d := &trackDriver{fakeDriver: &fakeDriver{scene: o.scene, caps: defaultCaps()}, onClose: func() { o.cur.Add(-1) }}
	return &target.Opened{
		Session:      session.New(opt.SessionID, d, target.RedactPolicy(opt.Config.Privacy), 0),
		Capabilities: d.caps, Platform: driver.Android, AppID: testApp,
	}, nil
}

func twoTargets(o Options, dev1, dev2 string) Options {
	o.Config.Targets = map[string]configTarget{
		"t1": {Platform: "android", Device: dev1, App: testApp},
		"t2": {Platform: "android", Device: dev2, App: testApp},
	}
	o.Targets = []string{"t1", "t2"}
	return o
}

func TestWorkersTwoTargetsRunConcurrently(t *testing.T) {
	var arrived sync.WaitGroup
	arrived.Add(2)
	both := make(chan struct{})
	go func() { arrived.Wait(); close(both) }()
	op := &trackOpener{scene: staticScene(titleNode)}
	op.onOpen = func(int64) {
		arrived.Done()
		select {
		case <-both:
		case <-time.After(5 * time.Second):
		}
	}
	o := withScheduler(twoTargets(testOptions(op), "d1", "d2"), "2", plentySource())
	logBuf := &bytes.Buffer{} // plain and unsynchronised: the runner must serialize its writes
	o.Log = logBuf
	res, err := Run(context.Background(), []string{writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle)}, o)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(logBuf.String(), "run "); n != 2 {
		t.Fatalf("log has %d run lines, want 2: %q", n, logBuf.String())
	}
	if op.max.Load() != 2 {
		t.Fatalf("max sessions open at once = %d, want 2", op.max.Load())
	}
	if len(res.Tests) != 2 || res.Tests[0].Target != "t1" || res.Tests[1].Target != "t2" || res.Tests[0].Result != Passed || res.Tests[1].Result != Passed {
		t.Fatalf("results in unit order expected: %+v", res.Tests)
	}
	if res.Scheduling == nil || res.Scheduling.Slots != 2 {
		t.Fatalf("scheduling: %+v", res.Scheduling)
	}
}

func TestWorkersSameDeviceSerial(t *testing.T) {
	op := &trackOpener{scene: staticScene(titleNode), onOpen: func(int64) { time.Sleep(20 * time.Millisecond) }}
	o := withScheduler(twoTargets(testOptions(op), "same", "same"), "2", plentySource())
	res, err := Run(context.Background(), []string{writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle)}, o)
	if err != nil {
		t.Fatal(err)
	}
	if op.max.Load() != 1 || op.opens.Load() != 2 || res.Tests[0].Target != "t1" || res.Tests[1].Target != "t2" {
		t.Fatalf("max open %d, opens %d: %+v", op.max.Load(), op.opens.Load(), res.Tests)
	}
	if res.Scheduling.Slots != 1 {
		t.Fatalf("slots %d", res.Scheduling.Slots)
	}
}

func TestWorkersInvalid(t *testing.T) {
	for _, w := range []string{"0", "x", "65"} {
		op := newOpener(staticScene(titleNode))
		o := testOptions(op)
		o.Workers = w
		_, err := Run(context.Background(), []string{writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle)}, o)
		if codeOf(err) != errcode.InvalidInput || op.openCount() != 0 {
			t.Errorf("workers %q: %v opens=%d", w, err, op.openCount())
		}
	}
}

func TestFailFastConcurrentDoesNotCancelActive(t *testing.T) {
	release := make(chan struct{})
	secondOpened := make(chan struct{})
	var slowDone, barrierTimedOut, releaseTimedOut atomic.Bool
	op := &trackOpener{}
	op.scene = func(n int) []node {
		// The slow test (opened second) keeps running after the fast one failed and set fail-fast.
		return []node{{id: "title", text: "Other", bounds: titleNode.bounds}}
	}
	op.onOpen = func(open int64) {
		switch open {
		case 1:
			// The fast unit fails only after the slow unit is open (both are active when fail-fast engages).
			select {
			case <-secondOpened:
			case <-time.After(10 * time.Second):
				barrierTimedOut.Store(true)
			}
		case 2:
			close(secondOpened)
			<-release
			slowDone.Store(true)
		}
	}
	o := withScheduler(twoTargets(testOptions(op), "d1", "d2"), "2", plentySource())
	o.FailFast = true
	// Capture the real scheduler so the test can see when the fast unit has ended (fail-fast is set before its release).
	var schedPtr atomic.Pointer[orchestrator.Scheduler]
	mk := o.Scheduler
	o.Scheduler = func(ctx context.Context, units []orchestrator.Request) (*orchestrator.Scheduler, error) {
		s, err := mk(ctx, units)
		if s != nil {
			schedPtr.Store(s)
		}
		return s, err
	}
	dir := t.TempDir()
	p := writeTest(t, dir, "a.fahis.yaml", "", assertTitle)
	p2 := writeTest(t, dir, "b.fahis.yaml", "", assertTitle)
	go func() {
		// Free the slow unit only once the fast unit was released: admit stored fail-fast before that release.
		defer close(release)
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if s := schedPtr.Load(); s != nil {
				for _, d := range s.Summary().Decisions {
					if d.Action == "released" {
						return
					}
				}
			}
			time.Sleep(5 * time.Millisecond)
		}
		releaseTimedOut.Store(true)
	}()
	res, err := Run(context.Background(), []string{p, p2}, o)
	if err != nil {
		t.Fatal(err)
	}
	if barrierTimedOut.Load() {
		t.Fatal("the fast unit never saw the slow unit open: both units were not active together")
	}
	if releaseTimedOut.Load() {
		t.Fatal("the fast unit never ended: fail-fast was not observed before releasing the slow unit")
	}
	if !slowDone.Load() || len(res.Tests) != 4 {
		t.Fatalf("slow done %v, results %d", slowDone.Load(), len(res.Tests))
	}
	var skipped, ran int
	for _, tr := range res.Tests {
		switch tr.Result {
		case Skipped:
			skipped++
		case Failed:
			ran++
		default:
			t.Errorf("unexpected %s for %s@%s", tr.Result, tr.Path, tr.Target)
		}
	}
	if ran != 2 || skipped != 2 || op.opens.Load() != 2 {
		t.Fatalf("ran %d skipped %d opens %d: the active unit must finish, the rest never start", ran, skipped, op.opens.Load())
	}
	for _, tr := range res.Tests {
		if tr.Result == Failed && (tr.ExitCode == errcode.ExitCancelled) {
			t.Errorf("an active unit was cancelled: %+v", tr)
		}
	}
}

func TestSchedulingRecorded(t *testing.T) {
	op := newOpener(staticScene(titleNode))
	o := withScheduler(testOptions(op), "auto", plentySource())
	res, err := Run(context.Background(), []string{writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle)}, o)
	if err != nil {
		t.Fatal(err)
	}
	s := res.Scheduling
	if s == nil || s.Slots != 1 || s.Workers != "auto" || len(s.Decisions) < 3 || len(s.Telemetry.Sources) == 0 {
		t.Fatalf("scheduling: %+v", s)
	}
	for _, d := range s.Decisions {
		if len(d.Sources) == 0 {
			t.Errorf("decision without sources: %+v", d)
		}
	}
	if last := s.Decisions[len(s.Decisions)-1]; last.Action != "released" {
		t.Errorf("last decision %+v", last)
	}
}

func TestHealStateCapturedOnLocatorFailure(t *testing.T) {
	// The tap's selector (go) is gone; the screen has a renamed button.
	renamed := node{id: "go-now", text: "Go", bounds: goNode.bounds}
	op := newOpener(staticScene(titleNode, renamed))
	o := testOptions(op)
	o.Timeout = 5 * time.Second
	tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", tapGo+assertTitle))
	if tr.Result != Failed {
		t.Fatalf("result=%s", tr.Result)
	}
	if tr.Repair == nil || tr.Repair.Status != "available" || tr.Repair.StepID != "go" || tr.Repair.StateFile != "healing/0.json" {
		t.Fatalf("repair: %+v", tr.Repair)
	}
	hs := tr.HealState
	if hs == nil || hs.StepID != "go" || hs.ErrorCode != string(errcode.ElementNotFound) || len(hs.Elements) == 0 {
		t.Fatalf("heal state: %+v", hs)
	}
	found := false
	for _, el := range hs.Elements {
		found = found || el.AccessibilityID == "go-now"
	}
	if !found {
		t.Fatalf("state lacks the renamed element: %+v", hs.Elements)
	}
	if n := op.driverAt(0).executeCount(); n != 0 {
		t.Fatalf("Execute count = %d, want 0", n)
	}
}

func TestHealStateAbsentCases(t *testing.T) {
	renamed := staticScene(titleNode, node{id: "go-now", text: "Go", bounds: goNode.bounds})
	extra := ""

	o := testOptions(newOpener(renamed))
	o.Healing = "off"
	if tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", extra, tapGo+assertTitle)); tr.Result != Failed || tr.Repair != nil || tr.HealState != nil {
		t.Fatalf("healing off: %+v %+v", tr.Repair, tr.HealState)
	}

	o = testOptions(newOpener(staticScene(node{id: "title", text: "Other", bounds: titleNode.bounds})))
	if tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle)); tr.Result != Failed || tr.Repair != nil || tr.HealState != nil {
		t.Fatalf("assertion failure: %+v %+v", tr.Repair, tr.HealState)
	}

	o = testOptions(newOpener(staticScene(titleNode, goNode)))
	if tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", tapGo+assertTitle)); tr.Result != Passed || tr.Repair != nil || tr.HealState != nil {
		t.Fatalf("passed: %+v %+v", tr.Repair, tr.HealState)
	}

	// Flaky: the first attempt misses the locator, the retry passes.
	flaky := &fakeOpener{newDrv: func(open int) *fakeDriver {
		if open >= 2 {
			return &fakeDriver{scene: staticScene(titleNode, goNode)}
		}
		return &fakeDriver{scene: renamed}
	}}
	o = testOptions(flaky)
	o.Retries = 1
	if tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", extra, tapGo+assertTitle)); tr.Result != Flaky || tr.Repair != nil || tr.HealState != nil {
		t.Fatalf("flaky: %s %+v %+v", tr.Result, tr.Repair, tr.HealState)
	}
}

func TestHealingOptionRejected(t *testing.T) {
	o := testOptions(newOpener(staticScene(titleNode)))
	o.Healing = "auto"
	if _, err := Run(context.Background(), []string{"x.fahis.yaml"}, o); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("err = %v", err)
	}
}

func TestNoHealStateWhenLocatorFailureEndsAsTimeout(t *testing.T) {
	renamed := node{id: "go-now", text: "Go", bounds: goNode.bounds}
	op := newOpener(staticScene(titleNode, renamed))
	o := testOptions(op)
	o.Timeout = time.Nanosecond // expires before the step's locator wait can finish
	tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", tapGo+assertTitle))
	var code string
	for _, a := range tr.Attempts {
		for _, st := range a.Steps {
			if st.ID == "go" {
				code = st.ErrorCode
			}
		}
	}
	if code != string(errcode.ActionTimeout) {
		t.Fatalf("step error code = %q, want ACTION_TIMEOUT", code)
	}
	if tr.Repair != nil || tr.HealState != nil {
		t.Fatalf("repair %+v, heal state %+v, want none (code %q)", tr.Repair, tr.HealState, code)
	}
}

const fillVar = `  - id: fill-go
    fill:
      target: {selector: {accessibilityId: go}}
      text: "${who}"
` + assertTitle

func TestVarOverridesDeclaredVariable(t *testing.T) {
	field := node{id: "field", class: "android.widget.EditText", bounds: driver.Bounds{80, 300, 1000, 400}}
	op := newOpener(staticScene(titleNode, field))
	o := testOptions(op)
	o.Vars = map[string]string{"who": "override"}
	runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "variables:\n  who: declared\n", strings.Replace(fillVar, "accessibilityId: go", "accessibilityId: field", 1)))
	found := false
	for _, d := range op.drivers {
		for _, ra := range d.executed {
			if ra.Text == "override" {
				found = true
			}
			if ra.Text == "declared" {
				t.Fatal("the declared value was used")
			}
		}
	}
	if !found {
		t.Fatal("the --var value never reached the fill")
	}
}

func TestUndeclaredVarFailsBeforeOpen(t *testing.T) {
	op := newOpener(staticScene(titleNode, goNode))
	o := testOptions(op)
	o.Vars = map[string]string{"nope": "1"}
	_, err := Run(context.Background(), []string{writeTest(t, t.TempDir(), "a.fahis.yaml", "variables:\n  who: declared\n", fillVar)}, o)
	if codeOf(err) != errcode.InvalidInput || !contains(err.Error(), "--var nope: no selected test declares it") {
		t.Fatalf("err = %v", err)
	}
	if op.openCount() != 0 {
		t.Fatal("a device was opened")
	}
	// A secret name is not a variable.
	o.Vars = map[string]string{"pw": "1"}
	_, err = Run(context.Background(), []string{writeTest(t, t.TempDir(), "b.fahis.yaml", "secrets:\n  pw: FAHIS_TEST_PASSWORD\n", assertTitle)}, o)
	if codeOf(err) != errcode.InvalidInput || op.openCount() != 0 {
		t.Fatalf("secret as --var: %v", err)
	}
}

func TestFailedTextAssertionPrintsDetail(t *testing.T) {
	op := newOpener(staticScene(node{id: "title", text: "Welcom", bounds: titleNode.bounds}))
	steps := strings.Replace(assertTitle, "        match: exact\n", "        match: ar\n", 1)
	tr := runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", steps))
	sr := stepByID(lastAttempt(tr), "check")
	if tr.Result != Failed || sr == nil || !strings.Contains(sr.Message, "first difference at character") {
		t.Fatalf("result=%s step=%+v", tr.Result, sr)
	}
}

func TestLocaleSetupOrder(t *testing.T) {
	op := newOpener(staticScene(titleNode))
	op.clearData, op.locale = true, true
	p := writeTest(t, t.TempDir(), "a.fahis.yaml", "setup:\n  reset: clear_data\n  locale: ar\n", assertTitle)
	if tr := runOne(t, testOptions(op), p); tr.Result != Passed {
		t.Fatalf("result=%s %+v", tr.Result, tr.Attempts)
	}
	if want := []string{"open", "clear", "locale:ar", "launch"}; !slices.Equal(op.events, want) {
		t.Fatalf("events = %v, want %v", op.events, want)
	}
	if op.opens[0].Launch {
		t.Fatal("the app must not be launched before its locale is set")
	}

	op = newOpener(staticScene(titleNode))
	op.locale = true
	p = writeTest(t, t.TempDir(), "b.fahis.yaml", "setup:\n  locale: ar-SA\n", assertTitle)
	if tr := runOne(t, testOptions(op), p); tr.Result != Passed {
		t.Fatalf("result=%s", tr.Result)
	}
	if want := []string{"open", "locale:ar-SA", "launch"}; !slices.Equal(op.events, want) {
		t.Fatalf("events = %v, want %v", op.events, want)
	}
}

func TestNoLocaleIssuesNoLocaleCommand(t *testing.T) {
	op := newOpener(staticScene(titleNode))
	op.clearData, op.locale = true, true
	p := writeTest(t, t.TempDir(), "a.fahis.yaml", "setup:\n  reset: clear_data\n", assertTitle)
	if tr := runOne(t, testOptions(op), p); tr.Result != Passed {
		t.Fatalf("result=%s", tr.Result)
	}
	if want := []string{"open", "clear", "launch"}; !slices.Equal(op.events, want) {
		t.Fatalf("events = %v, want %v", op.events, want)
	}
}

func TestLocaleUnsupportedIsInfrastructure(t *testing.T) {
	op := newOpener(staticScene(titleNode)) // no SetLocale
	tr := runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "setup:\n  locale: ar\n", assertTitle))
	if tr.Result != InfrastructureError || lastAttempt(tr).ErrorCode != string(errcode.UnsupportedCapability) {
		t.Fatalf("result=%s code=%s", tr.Result, lastAttempt(tr).ErrorCode)
	}
}

func TestRequestForAVDTargetUsesAVDKey(t *testing.T) {
	o := testOptions(nil)
	o.Config.Targets = map[string]config.Target{"dev": {Platform: "android", AVD: "Pixel_8", App: testApp}}
	req := o.requestFor(loadedTest{path: "a.fahis.yaml"}, "dev")
	if req.Device != "avd:Pixel_8" {
		t.Fatalf("Device = %q, want avd:Pixel_8", req.Device)
	}
}

func TestFailedFocusedCheckOnLabelInsideFocusedElementHints(t *testing.T) {
	no, yes := false, true
	op := newOpener(staticScene(
		node{id: "card", focused: &yes, bounds: driver.Bounds{0, 0, 1000, 400}, kids: []node{
			{id: "title", text: "Welcome", focused: &no, class: "android.widget.TextView", bounds: driver.Bounds{80, 200, 1000, 300}}}}))
	step := `  - id: check
    assert:
      predicate:
        kind: focused
        selector: {accessibilityId: title}
`
	tr := runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", step))
	sr := stepByID(lastAttempt(tr), "check")
	if tr.Result != Failed || sr == nil || !strings.Contains(sr.Message, assertion.FocusHint) || strings.Contains(sr.Message, "Welcome") {
		t.Fatalf("result=%s step=%+v", tr.Result, sr)
	}
}
