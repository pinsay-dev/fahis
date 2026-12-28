package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/webtv"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/target"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

func evidenceOptions(op target.Opener) Options {
	o := testOptions(op)
	o.Config.Privacy.FailureKeys = "on"
	return o
}

func noEvidenceJSON(t *testing.T, tr *TestResult) {
	t.Helper()
	b, err := json.Marshal(tr)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `"evidence"`) {
		t.Fatalf("JSON has evidence: %s", b)
	}
}

func requireNoEvidence(t *testing.T, tr *TestResult) {
	t.Helper()
	for i, a := range tr.Attempts {
		if a.Evidence != nil {
			t.Fatalf("attempt %d has evidence: %+v", i+1, a.Evidence)
		}
	}
	noEvidenceJSON(t, tr)
}

func failingFinallyOpener() *fakeOpener {
	return &fakeOpener{newDrv: func(int) *fakeDriver {
		d := &fakeDriver{scene: staticScene(titleNode, goNode)}
		d.executeHook = func(int, driver.ResolvedAction) (driver.ActionResult, error) {
			return driver.ActionResult{Outcome: driver.OutcomeFailed}, errors.New("no reply")
		}
		return d
	}}
}

const finallyPress = "finally:\n  - id: fin\n    press_dpad:\n      key: RIGHT\n"

func TestNoEvidenceWithoutAFailedAttempt(t *testing.T) {
	t.Run("passed", func(t *testing.T) {
		tr := runOne(t, evidenceOptions(newOpener(staticScene(titleNode, goNode))),
			writeTest(t, t.TempDir(), "a.fahis.yaml", "", tapGo+assertTitle+stopApp))
		if tr.Result != Passed {
			t.Fatalf("result=%s", tr.Result)
		}
		requireNoEvidence(t, tr)
	})
	t.Run("cancelled", func(t *testing.T) {
		tr := cancelledRun(t, "on", assertTitle)
		requireNoEvidence(t, tr)
	})
	t.Run("cancelled during the failure screenshot", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		pngBytes := tinyPNG(t)
		op := &fakeOpener{newDrv: func(int) *fakeDriver {
			d := &fakeDriver{screenshot: pngBytes, caps: shotCaps()}
			d.scene = func(int) []node {
				if d.shots > 0 {
					cancel()
				}
				return []node{titleNode, goNode}
			}
			return d
		}}
		o := evidenceOptions(op)
		o.Config.Privacy.FailureScreenshots = "masked"
		o.RunsDir = t.TempDir()
		steps := "  - id: press\n    press_dpad:\n      key: RIGHT\n" + badTitle
		res, err := Run(ctx, []string{writeTest(t, t.TempDir(), "a.fahis.yaml", "", steps)}, o)
		if err != nil {
			t.Fatal(err)
		}
		tr := &res.Tests[0]
		if res.ExitCode != 130 || tr.ExitCode != 130 || tr.Result != InfrastructureError {
			t.Fatalf("exit=%d test exit=%d result=%s", res.ExitCode, tr.ExitCode, tr.Result)
		}
		requireNoEvidence(t, tr)
	})
	t.Run("skipped test", func(t *testing.T) {
		dir := t.TempDir()
		p1 := writeTest(t, dir, "1.fahis.yaml", "", badTitle)
		p2 := writeTest(t, dir, "2.fahis.yaml", "", assertTitle)
		o := evidenceOptions(newOpener(staticScene(titleNode, goNode)))
		o.FailFast = true
		res, err := Run(context.Background(), []string{p1, p2}, o)
		if err != nil {
			t.Fatal(err)
		}
		if res.Tests[1].Result != Skipped {
			t.Fatalf("second result=%s", res.Tests[1].Result)
		}
		requireNoEvidence(t, &res.Tests[1])
	})
	t.Run("setup failure", func(t *testing.T) {
		o := evidenceOptions(setupErrOpener{err: errcode.New(errcode.DriverError, "app did not reach the foreground"), launch: true})
		tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "setup: {launch: true, reset: clear_data}\n", assertTitle))
		if tr.Result != InfrastructureError {
			t.Fatalf("result=%s", tr.Result)
		}
		requireNoEvidence(t, tr)
	})
	t.Run("fails only in finally", func(t *testing.T) {
		tr := runOne(t, evidenceOptions(failingFinallyOpener()), writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle+finallyPress))
		if tr.Result != InfrastructureError || tr.CleanupError == "" {
			t.Fatalf("result=%s cleanup=%q", tr.Result, tr.CleanupError)
		}
		requireNoEvidence(t, tr)
	})
	t.Run("failureKeys off", func(t *testing.T) {
		o := testOptions(newOpener(staticScene(titleNode, goNode)))
		o.Config.Privacy.FailureKeys = "off"
		tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", badTitle))
		if tr.Result != Failed {
			t.Fatalf("result=%s", tr.Result)
		}
		requireNoEvidence(t, tr)
	})
}

func cancelledRun(t *testing.T, mode, steps string) *TestResult {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	op := &fakeOpener{newDrv: func(int) *fakeDriver {
		return &fakeDriver{scene: func(int) []node {
			cancel()
			return []node{{id: "title", text: "Other", bounds: titleNode.bounds}}
		}}
	}}
	o := testOptions(op)
	o.Config.Privacy.FailureKeys = mode
	res, err := Run(ctx, []string{writeTest(t, t.TempDir(), "a.fahis.yaml", "", steps)}, o)
	if err != nil {
		t.Fatal(err)
	}
	return &res.Tests[0]
}

func TestEvidenceOnRetriedAndExpectedFailures(t *testing.T) {
	t.Run("retried", func(t *testing.T) {
		op := &fakeOpener{newDrv: func(open int) *fakeDriver {
			text := "Other"
			if open >= 2 {
				text = "Welcome"
			}
			return &fakeDriver{scene: staticScene(node{id: "title", text: text, bounds: titleNode.bounds}, goNode)}
		}}
		o := evidenceOptions(op)
		o.Retries = 1
		tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle))
		if tr.Result != Flaky || len(tr.Attempts) != 2 {
			t.Fatalf("result=%s attempts=%d", tr.Result, len(tr.Attempts))
		}
		if tr.Attempts[0].Evidence == nil || tr.Attempts[0].Evidence.StepID != "check" {
			t.Fatalf("attempt 1 evidence = %+v", tr.Attempts[0].Evidence)
		}
		if tr.Attempts[1].Evidence != nil {
			t.Fatalf("passed retry has evidence: %+v", tr.Attempts[1].Evidence)
		}
	})
	t.Run("expected failure", func(t *testing.T) {
		o := evidenceOptions(newOpener(staticScene(titleNode, goNode)))
		tr := expectRun(t, o, "expect: {result: failed, step: bad, errorCode: ASSERTION_FAILED}\n", badTitle)
		if tr.Result != Passed || tr.Expectation == nil || !tr.Expectation.Matched {
			t.Fatalf("result=%s expectation=%+v", tr.Result, tr.Expectation)
		}
		ev := lastAttempt(tr).Evidence
		if ev == nil || ev.StepID != "bad" {
			t.Fatalf("evidence = %+v", ev)
		}
	})
}

const keysToFailure = `  - id: right
    press_dpad:
      key: RIGHT
  - id: select
    press_dpad:
      key: SELECT
      repeat: 3
` + assertTitle

// titleOther fails assertTitle: the title says Other, not Welcome.
func titleOtherScene() func(int) []node {
	return staticScene(node{id: "title", text: "Other", bounds: titleNode.bounds}, goNode)
}

func TestEvidenceRowsKeysInOrder(t *testing.T) {
	const wait = 12 * time.Millisecond
	op := &fakeOpener{newDrv: func(int) *fakeDriver {
		d := &fakeDriver{scene: titleOtherScene()}
		d.executeHook = func(int, driver.ResolvedAction) (driver.ActionResult, error) {
			time.Sleep(wait)
			return driver.ActionResult{Outcome: driver.OutcomeConfirmed}, nil
		}
		return d
	}}
	tr := runOne(t, evidenceOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", keysToFailure))
	if tr.Result != Failed {
		t.Fatalf("result=%s", tr.Result)
	}
	ev := lastAttempt(tr).Evidence
	if ev == nil {
		t.Fatal("no evidence on a failed attempt")
	}
	if ev.StepID != "check" || ev.Keys != "on" || ev.Counts.Keys != 4 || ev.Counts.NotConfirmed != 0 || ev.Cut != nil {
		t.Fatalf("evidence = %+v", ev)
	}
	if ev.FailedAt.IsZero() || ev.FailedAt.Nanosecond()%int(time.Millisecond) != 0 {
		t.Fatalf("failedAt = %v", ev.FailedAt)
	}
	wantKinds := []string{"step", "key", "step", "key", "step"}
	if len(ev.Rows) != len(wantKinds) {
		t.Fatalf("rows = %+v", ev.Rows)
	}
	for i, want := range wantKinds {
		if ev.Rows[i].Kind != want {
			t.Fatalf("row %d kind=%q want %q: %+v", i, ev.Rows[i].Kind, want, ev.Rows)
		}
	}
	if r := ev.Rows[0]; r.Step != "right" || r.Op != "press_dpad" {
		t.Fatalf("step right = %+v", r)
	}
	if r := ev.Rows[1]; r.Step != "right" || r.Key != "RIGHT" || r.Repeat != 0 || r.Confirmed == nil || !*r.Confirmed || r.ReplyMs == nil || *r.ReplyMs < wait.Milliseconds() {
		t.Fatalf("key RIGHT = %+v", r)
	}
	if r := ev.Rows[2]; r.Step != "select" || r.Op != "press_dpad" {
		t.Fatalf("step select = %+v", r)
	}
	if r := ev.Rows[3]; r.Step != "select" || r.Key != "SELECT" || r.Repeat != 3 || r.Confirmed == nil || !*r.Confirmed || r.ReplyMs == nil || *r.ReplyMs < wait.Milliseconds() {
		t.Fatalf("key SELECT = %+v", r)
	}
	if r := ev.Rows[4]; r.Step != "check" || r.Op != "assert" {
		t.Fatalf("step check = %+v", r)
	}
	for i, r := range ev.Rows {
		if r.At.IsZero() || r.At.Nanosecond()%int(time.Millisecond) != 0 || r.BeforeMs < 0 {
			t.Fatalf("row %d times: %+v", i, r)
		}
		if i > 0 && r.At.Before(ev.Rows[i-1].At) {
			t.Fatalf("row %d is older than row %d: %+v", i, i-1, ev.Rows)
		}
	}
}

func TestEvidenceNotConfirmedKey(t *testing.T) {
	cases := map[string]func(int, driver.ResolvedAction) (driver.ActionResult, error){
		"driver call fails": func(int, driver.ResolvedAction) (driver.ActionResult, error) {
			return driver.ActionResult{Outcome: driver.OutcomeFailed}, errors.New("no reply")
		},
		"unknown outcome": func(int, driver.ResolvedAction) (driver.ActionResult, error) {
			return driver.ActionResult{Outcome: driver.OutcomeUnknown}, nil
		},
	}
	for name, hook := range cases {
		t.Run(name, func(t *testing.T) {
			op := &fakeOpener{newDrv: func(int) *fakeDriver {
				d := &fakeDriver{scene: staticScene(titleNode, goNode)}
				d.executeHook = hook
				return d
			}}
			steps := "  - id: press\n    press_dpad:\n      key: RIGHT\n" + assertTitle
			tr := runOne(t, evidenceOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", steps))
			if tr.Result == Passed {
				t.Fatalf("result=%s", tr.Result)
			}
			ev := lastAttempt(tr).Evidence
			if ev == nil {
				t.Fatal("no evidence")
			}
			if ev.Counts.Keys != 0 || ev.Counts.NotConfirmed != 1 {
				t.Fatalf("counts = %+v", ev.Counts)
			}
			var key *EvidenceRow
			for i := range ev.Rows {
				if ev.Rows[i].Kind == "key" {
					key = &ev.Rows[i]
				}
			}
			if key == nil || key.Key != "RIGHT" || key.Confirmed == nil || *key.Confirmed || key.ReplyMs != nil {
				t.Fatalf("key row = %+v", key)
			}
		})
	}
}

func TestEvidenceFillIsOneTextRowWithoutTheText(t *testing.T) {
	field := node{id: "field", class: "android.widget.EditText", bounds: driver.Bounds{80, 300, 1000, 400}}
	op := newOpener(staticScene(titleNode, field))
	steps := "  - id: type\n    fill:\n      target: {selector: {accessibilityId: field}}\n      text: TYPED-TEXT\n" + badTitle
	tr := runOne(t, evidenceOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", steps))
	if tr.Result != Failed {
		t.Fatalf("result=%s", tr.Result)
	}
	b, err := json.Marshal(tr)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "TYPED-TEXT") {
		t.Fatalf("TestResult JSON holds the typed text: %s", b)
	}
	ev := lastAttempt(tr).Evidence
	if ev == nil {
		t.Fatal("no evidence")
	}
	var rows []EvidenceRow
	for _, r := range ev.Rows {
		if r.Step == "type" {
			rows = append(rows, r)
		}
	}
	if len(rows) != 1 || rows[0].Kind != "text" || rows[0].Op != "fill" || rows[0].Confirmed == nil || !*rows[0].Confirmed || rows[0].ReplyMs == nil {
		t.Fatalf("rows for the fill = %+v", rows)
	}
}

func TestEvidenceCutsTheLastTwoHundredRows(t *testing.T) {
	t.Run("keys in a repeat", func(t *testing.T) {
		steps := "  - id: loop\n    repeat:\n      times: 5\n      steps:\n        - id: inner\n          repeat:\n            times: 50\n            steps:\n              - id: k\n                press_dpad:\n                  key: RIGHT\n" + badTitle
		tr := runOne(t, evidenceOptions(newOpener(staticScene(titleNode, goNode))), writeTest(t, t.TempDir(), "a.fahis.yaml", "", steps))
		if tr.Result != Failed {
			t.Fatalf("result=%s", tr.Result)
		}
		ev := lastAttempt(tr).Evidence
		if ev == nil {
			t.Fatal("no evidence")
		}
		if ev.Counts.Keys != 250 || ev.Cut == nil || ev.Cut.KeyRows != 50 {
			t.Fatalf("counts=%+v cut=%+v", ev.Counts, ev.Cut)
		}
		var keys []EvidenceRow
		for _, r := range ev.Rows {
			if r.Kind == "key" {
				keys = append(keys, r)
			}
		}
		if len(keys) != 200 || keys[0].Step != "loop[2]/inner[1]/k" || keys[len(keys)-1].Step != "loop[5]/inner[50]/k" {
			t.Fatalf("key rows = %d first=%q last=%q", len(keys), keys[0].Step, keys[len(keys)-1].Step)
		}
	})
	t.Run("step rows", func(t *testing.T) {
		var sb strings.Builder
		for i := 0; i < 249; i++ {
			fmt.Fprintf(&sb, "  - id: s%d\n    assert:\n      predicate: {kind: exists, selector: {accessibilityId: title}}\n", i)
		}
		sb.WriteString("  - id: s249\n    assert:\n      predicate: {kind: text, selector: {accessibilityId: title}, expected: Nope, match: exact}\n")
		tr := runOne(t, evidenceOptions(newOpener(staticScene(titleNode, goNode))), writeTest(t, t.TempDir(), "a.fahis.yaml", "", sb.String()))
		if tr.Result != Failed {
			t.Fatalf("result=%s", tr.Result)
		}
		ev := lastAttempt(tr).Evidence
		if ev == nil {
			t.Fatal("no evidence")
		}
		if ev.Cut == nil || ev.Cut.StepRows != 50 || ev.Cut.KeyRows != 0 || len(ev.Rows) != 200 {
			t.Fatalf("rows=%d cut=%+v", len(ev.Rows), ev.Cut)
		}
		if ev.Rows[0].Step != "s50" || ev.Rows[199].Step != "s249" {
			t.Fatalf("first=%q last=%q", ev.Rows[0].Step, ev.Rows[199].Step)
		}
	})
}

func TestEvidenceMeasureRowAndFinallyKeys(t *testing.T) {
	d, op := newMeasure([]webtv.KeyTimes{same("RIGHT", 10, 20)})
	d.fakeDriver.scene = staticScene(titleNode, goNode)
	steps := measureStep("keys: [RIGHT], limitMs: 100") + badTitle +
		"finally:\n  - id: fin\n    press_dpad:\n      key: LEFT\n"
	o := testOptions(op)
	o.Config.Privacy.FailureKeys = "on"
	tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", steps))
	if tr.Result != Failed {
		t.Fatalf("result=%s", tr.Result)
	}
	ev := lastAttempt(tr).Evidence
	if ev == nil {
		t.Fatal("no evidence")
	}
	var measures []EvidenceRow
	for _, r := range ev.Rows {
		if r.Kind == "measure" {
			measures = append(measures, r)
		}
		if r.Kind == "key" && r.Key == "LEFT" {
			t.Fatalf("a key of finally is listed: %+v", r)
		}
		if r.Kind == "step" && (r.Step == "speed" || r.Step == "fin") {
			t.Fatalf("unexpected step row: %+v", r)
		}
	}
	if len(measures) != 1 || measures[0].Step != "speed" || len(measures[0].Keys) != 1 || measures[0].Keys[0] != "RIGHT" || measures[0].Presses != 10 {
		t.Fatalf("measure rows = %+v", measures)
	}
	if ev.Counts.Keys != 0 {
		t.Fatalf("counts = %+v", ev.Counts)
	}
}

func TestEvidenceOnAWorkerTarget(t *testing.T) {
	fo := &fakeOpener{newDrv: func(int) *fakeDriver { return &fakeDriver{scene: staticScene(titleNode, goNode)} }}
	steps := "  - id: press\n    press_dpad:\n      key: RIGHT\n" + badTitle
	tr := runOne(t, evidenceOptions(workerLike{fo}), writeTest(t, t.TempDir(), "a.fahis.yaml", "", steps))
	if tr.Result != Failed {
		t.Fatalf("result=%s", tr.Result)
	}
	ev := lastAttempt(tr).Evidence
	if ev == nil {
		t.Fatal("no evidence")
	}
	if ev.Keys != "unavailable" || ev.Counts.Keys != 0 || ev.Counts.NotConfirmed != 0 {
		t.Fatalf("evidence = %+v", ev)
	}
	var stepsSeen int
	for _, r := range ev.Rows {
		if r.Kind == "key" || r.Kind == "text" || r.Kind == "measure" {
			t.Fatalf("worker listed an action row: %+v", r)
		}
		if r.Kind == "step" {
			stepsSeen++
		}
	}
	if stepsSeen != 2 {
		t.Fatalf("step rows = %d: %+v", stepsSeen, ev.Rows)
	}
}

type attemptShape struct {
	Result Result   `json:"result"`
	Code   string   `json:"code"`
	Steps  []string `json:"steps"`
}

func resultShape(tr *TestResult) string {
	var attempts []attemptShape
	for _, a := range tr.Attempts {
		var steps []string
		for _, s := range a.Steps {
			steps = append(steps, s.ID+"|"+s.Status+"|"+s.ErrorCode)
		}
		attempts = append(attempts, attemptShape{Result: a.Result, Code: a.ErrorCode, Steps: steps})
	}
	b, err := json.Marshal(map[string]any{
		"result": tr.Result, "exitCode": tr.ExitCode, "cleanupError": tr.CleanupError,
		"attempts": attempts,
	})
	if err != nil {
		panic(err)
	}
	return string(b)
}

func TestEvidenceNeverChangesResultErrorCodeOrExitCode(t *testing.T) {
	scenarios := map[string]func(t *testing.T, mode string) *TestResult{
		"passed": func(t *testing.T, mode string) *TestResult {
			o := testOptions(newOpener(staticScene(titleNode, goNode)))
			o.Config.Privacy.FailureKeys = mode
			return runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", tapGo+assertTitle+stopApp))
		},
		"failed keys": func(t *testing.T, mode string) *TestResult {
			o := testOptions(newOpener(titleOtherScene()))
			o.Config.Privacy.FailureKeys = mode
			return runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", keysToFailure))
		},
		"fill failing": func(t *testing.T, mode string) *TestResult {
			field := node{id: "field", class: "android.widget.EditText", bounds: driver.Bounds{80, 300, 1000, 400}}
			o := testOptions(newOpener(staticScene(titleNode, field)))
			o.Config.Privacy.FailureKeys = mode
			steps := "  - id: type\n    fill:\n      target: {selector: {accessibilityId: field}}\n      text: TYPED-TEXT\n" + badTitle
			return runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", steps))
		},
		"key driver error": func(t *testing.T, mode string) *TestResult {
			op := &fakeOpener{newDrv: func(int) *fakeDriver {
				d := &fakeDriver{scene: staticScene(titleNode, goNode)}
				d.executeHook = func(int, driver.ResolvedAction) (driver.ActionResult, error) {
					return driver.ActionResult{Outcome: driver.OutcomeFailed}, errors.New("no reply")
				}
				return d
			}}
			o := testOptions(op)
			o.Config.Privacy.FailureKeys = mode
			return runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", "  - id: press\n    press_dpad:\n      key: RIGHT\n"+assertTitle))
		},
		"measure failing": func(t *testing.T, mode string) *TestResult {
			d, op := newMeasure([]webtv.KeyTimes{same("RIGHT", 10, 20)})
			d.fakeDriver.scene = staticScene(titleNode, goNode)
			o := testOptions(op)
			o.Config.Privacy.FailureKeys = mode
			return runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", measureStep("keys: [RIGHT], limitMs: 100")+badTitle))
		},
		"retry flaky": func(t *testing.T, mode string) *TestResult {
			op := &fakeOpener{newDrv: func(open int) *fakeDriver {
				text := "Other"
				if open >= 2 {
					text = "Welcome"
				}
				return &fakeDriver{scene: staticScene(node{id: "title", text: text, bounds: titleNode.bounds}, goNode)}
			}}
			o := testOptions(op)
			o.Config.Privacy.FailureKeys = mode
			o.Retries = 1
			return runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle))
		},
		"expected failure": func(t *testing.T, mode string) *TestResult {
			o := testOptions(newOpener(staticScene(titleNode, goNode)))
			o.Config.Privacy.FailureKeys = mode
			return expectRun(t, o, "expect: {result: failed, step: bad, errorCode: ASSERTION_FAILED}\n", badTitle)
		},
		"fails only in finally": func(t *testing.T, mode string) *TestResult {
			o := testOptions(failingFinallyOpener())
			o.Config.Privacy.FailureKeys = mode
			return runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle+finallyPress))
		},
		"cancelled": func(t *testing.T, mode string) *TestResult {
			return cancelledRun(t, mode, assertTitle)
		},
		"worker": func(t *testing.T, mode string) *TestResult {
			fo := &fakeOpener{newDrv: func(int) *fakeDriver { return &fakeDriver{scene: staticScene(titleNode, goNode)} }}
			o := testOptions(workerLike{fo})
			o.Config.Privacy.FailureKeys = mode
			return runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", "  - id: press\n    press_dpad:\n      key: RIGHT\n"+badTitle))
		},
		"skipped test": func(t *testing.T, mode string) *TestResult {
			dir := t.TempDir()
			p1 := writeTest(t, dir, "1.fahis.yaml", "", badTitle)
			p2 := writeTest(t, dir, "2.fahis.yaml", "", assertTitle)
			o := testOptions(newOpener(staticScene(titleNode, goNode)))
			o.Config.Privacy.FailureKeys = mode
			o.FailFast = true
			res, err := Run(context.Background(), []string{p1, p2}, o)
			if err != nil {
				t.Fatal(err)
			}
			return &res.Tests[1]
		},
		"setup failure": func(t *testing.T, mode string) *TestResult {
			o := testOptions(setupErrOpener{err: errcode.New(errcode.DriverError, "app did not reach the foreground"), launch: true})
			o.Config.Privacy.FailureKeys = mode
			return runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "setup: {launch: true, reset: clear_data}\n", assertTitle))
		},
	}
	for name, run := range scenarios {
		t.Run(name, func(t *testing.T) {
			on := resultShape(run(t, "on"))
			off := resultShape(run(t, "off"))
			if on != off {
				t.Fatalf("failureKeys on:\n%s\nfailureKeys off:\n%s", on, off)
			}
		})
	}
}

func TestEvidenceIsASnapshot(t *testing.T) {
	tl := &timeline{keys: "on"}
	tl.startStep("s1", "press_dpad")
	tl.sent(session.Sent{Op: action.OpPressDPad, Key: "RIGHT", Repeat: 1, At: time.Now(), Took: 5 * time.Millisecond, Confirmed: true})
	ev := tl.evidence("s1", time.Now(), nil)
	before, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	tl.startStep("s2", "press_dpad")
	tl.sent(session.Sent{Op: action.OpPressDPad, Key: "LEFT", Repeat: 1, At: time.Now(), Took: time.Millisecond, Confirmed: true})
	tl.measure([]string{"RIGHT"}, 10)
	after, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("evidence changed after it was made:\nbefore: %s\nafter:  %s", before, after)
	}
}

func TestEvidenceOfPassRuleAndEndCheck(t *testing.T) {
	t.Run("pass-rule", func(t *testing.T) {
		doc := strings.Replace(header, "validated", "draft", 1) + "steps:\n" + tapGo
		test, err := testspec.Parse([]byte(doc), "draft.fahis.yaml")
		if err != nil {
			t.Fatal(err)
		}
		o, err := evidenceOptions(newOpener(staticScene(titleNode, goNode))).withDefaults()
		if err != nil {
			t.Fatal(err)
		}
		r := &runCtx{o: o, runID: "run_x"}
		tr := r.runTest(context.Background(), TestResult{Path: "draft", Name: "t", Target: "dev", Platform: driver.Android}, test)
		if tr.Result != Failed || lastAttempt(&tr).ErrorCode != string(errcode.AssertionFailed) {
			t.Fatalf("result=%s code=%q steps=%v", tr.Result, lastAttempt(&tr).ErrorCode, stepIDs(lastAttempt(&tr)))
		}
		ev := lastAttempt(&tr).Evidence
		if ev == nil || ev.StepID != "pass-rule" {
			t.Fatalf("evidence = %+v", ev)
		}
	})
	t.Run("end-check", func(t *testing.T) {
		const steps = assertThenTap
		stepReads := learnStepReads(t, "1000", steps)
		withEndCheck(t, 50*time.Millisecond)
		d := &endDriver{fakeDriver: &fakeDriver{scene: staticScene(titleNode, goNode), caps: defaultCaps()}, stepReads: stepReads}
		d.obs = crashObs(d)
		o := evidenceOptions(endOpener{d})
		o.RunsDir = ""
		tr := guardRun(t, o, "1000", steps, "")
		if s := endStepOf(t, tr); tr.Result != Failed || s == nil || s.ErrorCode != string(errcode.PreconditionFailed) {
			t.Fatalf("result=%s end-check=%+v", tr.Result, s)
		}
		ev := lastAttempt(tr).Evidence
		if ev == nil || ev.StepID != "end-check" {
			t.Fatalf("evidence = %+v", ev)
		}
	})
}
