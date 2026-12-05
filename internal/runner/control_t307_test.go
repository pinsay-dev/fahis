package runner

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
)

const markerNode = "marker"

// flowFile is a flow with one param: it taps the element whose accessibility id is ${target}.
const flowFile = `schemaVersion: 1
kind: flow
name: login
params:
  target: {}
steps:
  - id: tap-it
    tap:
      target: {selector: {accessibilityId: "${target}"}}
`

func assertExists(id, sel string) string {
	return fmt.Sprintf("  - id: %s\n    assert:\n      predicate: {kind: exists, selector: {accessibilityId: %s}}\n", id, sel)
}

func stepIDs(a Attempt) []string {
	var ids []string
	for _, s := range a.Steps {
		ids = append(ids, s.ID+":"+s.Status)
	}
	return ids
}

func TestRunFlowFromFileWithParams(t *testing.T) {
	dir := t.TempDir()
	if err := mkWrite(filepath.Join(dir, "flows", "login.fahis-flow.yaml"), flowFile); err != nil {
		t.Fatal(err)
	}
	call := func(when string) string {
		return "  - id: login\n    run_flow:\n      file: flows/login.fahis-flow.yaml\n      params: {target: go}\n" + when + assertExists("check", "title")
	}
	for name, c := range map[string]struct {
		when    string
		status  string
		reason  string
		tapped  int
		results []string
	}{
		"no when":       {"", StepPassed, "", 1, []string{"login:passed", "login/tap-it:passed", "check:passed"}},
		"visible false": {"      when: {visible: {accessibilityId: missing}}\n", StepSkipped, "when_false", 0, []string{"login:skipped", "check:passed"}},
		"visible true":  {"      when: {visible: {accessibilityId: go}}\n", StepPassed, "", 1, []string{"login:passed", "login/tap-it:passed", "check:passed"}},
		"absent true":   {"      when: {absent: {accessibilityId: missing}}\n", StepPassed, "", 1, []string{"login:passed", "login/tap-it:passed", "check:passed"}},
		"absent false":  {"      when: {absent: {accessibilityId: go}}\n", StepSkipped, "when_false", 0, []string{"login:skipped", "check:passed"}},
	} {
		t.Run(name, func(t *testing.T) {
			op := newOpener(staticScene(titleNode, goNode))
			tr := runOne(t, testOptions(op), writeTest(t, dir, "a.fahis.yaml", "", call(c.when)))
			a := lastAttempt(tr)
			if tr.Result != Passed {
				t.Fatalf("result %s: %v", tr.Result, stepIDs(a))
			}
			if got := stepIDs(a); strings.Join(got, ",") != strings.Join(c.results, ",") {
				t.Fatalf("steps = %v, want %v", got, c.results)
			}
			b := stepByID(a, "login")
			if b.Op != "run_flow" || b.Status != c.status || b.Reason != c.reason {
				t.Fatalf("block = %+v", b)
			}
			if n := op.driverAt(0).executeCount(); n != c.tapped {
				t.Fatalf("taps = %d, want %d", n, c.tapped)
			}
		})
	}
}

func TestRepeatTimesAndWhile(t *testing.T) {
	dir := t.TempDir()
	body := "  - id: loop\n    repeat:\n      times: 3\n      steps:\n        - id: x\n          assert:\n            predicate: {kind: exists, selector: {accessibilityId: title}}\n" +
		assertExists("check", "title")
	tr := runOne(t, testOptions(newOpener(staticScene(titleNode, goNode))), writeTest(t, dir, "a.fahis.yaml", "", body))
	a := lastAttempt(tr)
	want := "loop:passed,loop[1]/x:passed,loop[2]/x:passed,loop[3]/x:passed,check:passed"
	if got := strings.Join(stepIDs(a), ","); tr.Result != Passed || got != want {
		t.Fatalf("%s: %s, want %s", tr.Result, got, want)
	}
	if b := stepByID(a, "loop"); b.Iterations != 3 || b.StopReason != "times" || b.Op != "repeat" {
		t.Fatalf("block = %+v", b)
	}
	if tr.RequiredAssertionsExecuted != 4 {
		t.Fatalf("required = %d, want 4 (3 in the loop + 1)", tr.RequiredAssertionsExecuted)
	}

	// The marker is on screen for the first 4 observations: while, x, while, x, then the next while sees it gone.
	scene := func(n int) []node {
		if n <= 4 {
			return []node{titleNode, {id: markerNode, text: "m", bounds: goNode.bounds}}
		}
		return []node{titleNode}
	}
	body = "  - id: loop\n    repeat:\n      times: 5\n      while: {kind: exists, selector: {accessibilityId: marker}}\n      steps:\n        - id: x\n          assert:\n            predicate: {kind: exists, selector: {accessibilityId: title}}\n" +
		assertExists("check", "title")
	tr = runOne(t, testOptions(newOpener(scene)), writeTest(t, dir, "b.fahis.yaml", "", body))
	a = lastAttempt(tr)
	if b := stepByID(a, "loop"); tr.Result != Passed || b.Iterations != 2 || b.StopReason != "while_false" || b.Status != StepPassed {
		t.Fatalf("%s block = %+v steps %v", tr.Result, b, stepIDs(a))
	}
	if got := strings.Join(stepIDs(a), ","); got != "loop:passed,loop[1]/x:passed,loop[2]/x:passed,check:passed" {
		t.Fatal(got)
	}
}

func TestFailingChildFailsBlockAndTest(t *testing.T) {
	dir := t.TempDir()
	body := "  - id: f\n    run_flow:\n      steps:\n" +
		"        - id: ok\n          assert:\n            predicate: {kind: exists, selector: {accessibilityId: title}}\n" +
		"        - id: bad\n          assert:\n            predicate: {kind: text, selector: {accessibilityId: title}, expected: Nope, match: exact}\n" +
		"        - id: third\n          tap:\n            target: {selector: {accessibilityId: go}}\n" +
		assertExists("check", "title")
	op := newOpener(staticScene(titleNode, goNode))
	tr := runOne(t, testOptions(op), writeTest(t, dir, "a.fahis.yaml", "", body))
	a := lastAttempt(tr)
	if tr.Result != Failed || a.ErrorCode != "ASSERTION_FAILED" {
		t.Fatalf("%s %s", tr.Result, a.ErrorCode)
	}
	want := "f:failed,f/ok:passed,f/bad:failed,f/third:not_run,check:not_run"
	if got := strings.Join(stepIDs(a), ","); got != want {
		t.Fatalf("%s, want %s", got, want)
	}
	if b := stepByID(a, "f"); b.ErrorCode != "ASSERTION_FAILED" || !strings.HasPrefix(b.Message, "f/bad: assertion not satisfied") {
		t.Fatalf("block = %+v", b)
	}
	if op.driverAt(0).executeCount() != 0 {
		t.Fatal("a step after the failure ran")
	}
}

func TestSkipIfAbsent(t *testing.T) {
	dir := t.TempDir()
	tap := func(sel string) string {
		return "  - id: maybe\n    tap:\n      target: {selector: {accessibilityId: " + sel + "}}\n    skipIfAbsent: true\n    absentTimeoutMs: 200\n" + assertExists("check", "title")
	}
	t.Run("absent skips after the window", func(t *testing.T) {
		op := newOpener(staticScene(titleNode))
		start := time.Now()
		tr := runOne(t, testOptions(op), writeTest(t, dir, "a.fahis.yaml", "", tap("missing")))
		if el := time.Since(start); el < 200*time.Millisecond {
			t.Fatalf("returned after %s, before the 200 ms window", el)
		}
		s := stepByID(lastAttempt(tr), "maybe")
		if tr.Result != Passed || s.Status != StepSkipped || s.Reason != "absent" || op.driverAt(0).executeCount() != 0 {
			t.Fatalf("%s step %+v", tr.Result, s)
		}
		if tr.RequiredAssertionsExecuted != 1 {
			t.Fatalf("a skipped step was counted: %d", tr.RequiredAssertionsExecuted)
		}
	})
	t.Run("a match taps", func(t *testing.T) {
		op := newOpener(staticScene(titleNode, goNode))
		tr := runOne(t, testOptions(op), writeTest(t, dir, "b.fahis.yaml", "", tap("go")))
		if s := stepByID(lastAttempt(tr), "maybe"); tr.Result != Passed || s.Status != StepPassed || op.driverAt(0).executeCount() != 1 {
			t.Fatalf("%s step %+v", tr.Result, s)
		}
	})
	t.Run("ambiguous still fails", func(t *testing.T) {
		op := newOpener(staticScene(titleNode, goNode, node{id: "go", text: "Go 2", bounds: driver.Bounds{80, 1000, 1000, 1100}}))
		tr := runOne(t, testOptions(op), writeTest(t, dir, "c.fahis.yaml", "", tap("go")))
		if s := stepByID(lastAttempt(tr), "maybe"); tr.Result != Failed || s.ErrorCode != "AMBIGUOUS_SELECTOR" {
			t.Fatalf("%s step %+v", tr.Result, s)
		}
	})
	t.Run("wait timing out on not_found skips", func(t *testing.T) {
		body := "  - id: w\n    wait:\n      predicate: {kind: visible, selector: {accessibilityId: missing}}\n      timeoutMs: 100\n    skipIfAbsent: true\n" + assertExists("check", "title")
		tr := runOne(t, testOptions(newOpener(staticScene(titleNode))), writeTest(t, dir, "d.fahis.yaml", "", body))
		if s := stepByID(lastAttempt(tr), "w"); tr.Result != Passed || s.Status != StepSkipped || s.Reason != "absent" || s.ErrorCode != "" {
			t.Fatalf("%s step %+v", tr.Result, s)
		}
	})
	t.Run("wait exists timing out with no match skips", func(t *testing.T) {
		body := "  - id: w\n    wait:\n      predicate: {kind: exists, selector: {accessibilityId: missing}}\n      timeoutMs: 100\n    skipIfAbsent: true\n" + assertExists("check", "title")
		tr := runOne(t, testOptions(newOpener(staticScene(titleNode))), writeTest(t, dir, "d2.fahis.yaml", "", body))
		if s := stepByID(lastAttempt(tr), "w"); tr.Result != Passed || s.Status != StepSkipped || s.Reason != "absent" || s.ErrorCode != "" {
			t.Fatalf("%s step %+v", tr.Result, s)
		}
	})
	t.Run("wait timing out for another reason fails", func(t *testing.T) {
		// The element is there but not the text: the wait's last check is not "not_found".
		body := "  - id: w\n    wait:\n      predicate: {kind: text, selector: {accessibilityId: title}, expected: Nope, match: exact}\n      timeoutMs: 100\n    skipIfAbsent: true\n" + assertExists("check", "title")
		tr := runOne(t, testOptions(newOpener(staticScene(titleNode))), writeTest(t, dir, "e.fahis.yaml", "", body))
		if s := stepByID(lastAttempt(tr), "w"); tr.Result != Failed || s.Status != StepFailed || s.ErrorCode != "WAIT_TIMEOUT" {
			t.Fatalf("%s step %+v", tr.Result, s)
		}
	})
}

func TestCopyTextAndCaptures(t *testing.T) {
	dir := t.TempDir()
	copy := "  - id: remember\n    copy_text: {target: {selector: {accessibilityId: title}}, from: text, into: c}\n"
	differs := "  - id: differs\n    assert:\n      predicate: {kind: text, selector: {accessibilityId: title}, expected: \"${c}\", negate: true, match: exact}\n"
	t.Run("changed text passes", func(t *testing.T) {
		scene := func(n int) []node {
			text := "Before"
			if n > 2 {
				text = "After"
			}
			return []node{{id: "title", text: text, bounds: titleNode.bounds}}
		}
		tr := runOne(t, testOptions(newOpener(scene)), writeTest(t, dir, "a.fahis.yaml", "captures: [c]\n", copy+differs))
		a := lastAttempt(tr)
		if s := stepByID(a, "remember"); tr.Result != Passed || s.Op != "copy_text" || s.Status != StepPassed || s.Value != "Before" {
			t.Fatalf("%s %+v steps %v", tr.Result, s, stepIDs(a))
		}
	})
	t.Run("equal text fails", func(t *testing.T) {
		tr := runOne(t, testOptions(newOpener(staticScene(titleNode))), writeTest(t, dir, "b.fahis.yaml", "captures: [c]\n", copy+differs))
		if s := stepByID(lastAttempt(tr), "differs"); tr.Result != Failed || s.ErrorCode != "ASSERTION_FAILED" {
			t.Fatalf("%s %+v", tr.Result, s)
		}
	})
	t.Run("a capture used before it is set fails", func(t *testing.T) {
		tr := runOne(t, testOptions(newOpener(staticScene(titleNode))), writeTest(t, dir, "c.fahis.yaml", "captures: [c]\n", differs+copy))
		s := stepByID(lastAttempt(tr), "differs")
		if tr.Result != Failed || s.ErrorCode != "INVALID_INPUT" || !strings.Contains(s.Message, "capture ${c} is not set yet") {
			t.Fatalf("%s %+v", tr.Result, s)
		}
		if r := stepByID(lastAttempt(tr), "remember"); r.Status != StepNotRun {
			t.Fatalf("remember = %+v", r)
		}
	})
}

func TestStepLimit(t *testing.T) {
	dir := t.TempDir()
	body := "  - id: outer\n    repeat:\n      times: 100\n      steps:\n        - id: inner\n          repeat:\n            times: 100\n            steps:\n" +
		"              - id: x\n                assert:\n                  predicate: {kind: exists, selector: {accessibilityId: title}}\n" +
		assertExists("check", "title")
	tr := runOne(t, testOptions(newOpener(staticScene(titleNode))), writeTest(t, dir, "a.fahis.yaml", "", body))
	a := lastAttempt(tr)
	if tr.Result != Failed || a.ErrorCode != "INVALID_INPUT" {
		t.Fatalf("%s %s", tr.Result, a.ErrorCode)
	}
	var failed *StepResult
	for i := range a.Steps {
		if a.Steps[i].Status == StepFailed && a.Steps[i].Message == "step limit 10000 reached" {
			failed = &a.Steps[i]
		}
	}
	// 1 outer + 99 passes of (1 inner + 100 x) = 10 000 steps started; the 10 001st is the last pass's inner block.
	if failed == nil || failed.ID != "outer[100]/inner" {
		t.Fatalf("no step-limit failure at the start of the last pass: %+v", failed)
	}
	leaves := 0
	for _, st := range a.Steps {
		if strings.HasSuffix(st.ID, "/x") && st.Status == StepPassed {
			leaves++
		}
	}
	if leaves != 9900 {
		t.Fatalf("%d leaf steps ran, want 9900", leaves)
	}
	if stepByID(a, "outer").Status != StepFailed {
		t.Fatal("the outer block did not fail")
	}
}

func TestPreflightWalksBlocks(t *testing.T) {
	dir := t.TempDir()
	nested := "  - id: f\n    run_flow:\n      steps:\n        - id: dir\n          assert:\n            predicate: {kind: layout_direction, selector: {accessibilityId: title}, expected: ltr}\n" + assertExists("check", "title")
	op := newOpener(staticScene(titleNode))
	op.clearData = true
	tr := runOne(t, testOptions(op), writeTest(t, dir, "a.fahis.yaml", "setup: {reset: clear_data}\n", nested))
	a := lastAttempt(tr)
	s := stepByID(a, "f/dir")
	if tr.Result != Failed || s == nil || s.ErrorCode != "UNSUPPORTED_CAPABILITY" || !strings.Contains(s.Message, "step f/dir needs capability") {
		t.Fatalf("%s steps %v %+v", tr.Result, stepIDs(a), s)
	}
	for _, e := range op.events {
		if e == "clear" || e == "launch" {
			t.Fatalf("setup ran after a failed preflight: %v", op.events)
		}
	}
	// A while predicate counts like an assert.
	loop := "  - id: l\n    repeat:\n      times: 2\n      while: {kind: layout_direction, selector: {accessibilityId: title}, expected: ltr}\n      steps:\n        - id: x\n          assert:\n            predicate: {kind: exists, selector: {accessibilityId: title}}\n" + assertExists("check", "title")
	tr = runOne(t, testOptions(newOpener(staticScene(titleNode))), writeTest(t, dir, "b.fahis.yaml", "", loop))
	if s := stepByID(lastAttempt(tr), "l"); tr.Result != Failed || s == nil || s.ErrorCode != "UNSUPPORTED_CAPABILITY" {
		t.Fatalf("%s %+v", tr.Result, s)
	}
}
