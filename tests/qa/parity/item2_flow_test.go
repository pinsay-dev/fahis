package parity

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/runner"
)

const loginFlow = `schemaVersion: 1
kind: flow
name: login
params:
  user: {}
  greeting: {default: "أهلا"}
steps:
  - id: fill-user
    fill:
      target: {selector: {resourceId: user}}
      text: "${user}"
      replace: true
  - id: greet
    assert:
      predicate:
        kind: text
        selector: {resourceId: greeting}
        expected: "${greeting}"
`

func loginScreen() func(state) []el {
	return screen(
		el{id: "user", editable: true, bounds: [4]int{40, 200, 1040, 320}},
		row(2, "greeting", "أهلاً"),
		row(3, "counter", "العدد ٠"),
	)
}

func stepStr(m map[string]any, k string) string { v, _ := m[k].(string); return v }

func stepNum(m map[string]any, k string) int { v, _ := m[k].(float64); return int(v) }

// TestQAParityFlow — REQUEST item 2 control flow: sub-flows with params, conditional runFlow (visible / absent /
// platform), repeat (times / while), optional-if-absent, copyTextFrom + variables (PLAN § C, T306/T307).
func TestQAParityFlow(t *testing.T) {
	t.Run("parity item2 — run_flow file with params; child ids parent/child", func(t *testing.T) {
		dir := t.TempDir()
		write(t, dir, "flows/login.fahis-flow.yaml", loginFlow)
		p := write(t, dir, "qa.fahis.yaml", head("variables: {name: \"منى\"}\n")+
			"  - id: login\n    run_flow:\n      file: flows/login.fahis-flow.yaml\n      params: {user: \"${name}\"}\n")
		op := newOpener(loginScreen())
		res := runFiles(t, options(t, op), p)
		tr := &res.Tests[0]
		mustPass(t, tr)
		if sr := step(tr, "login/fill-user"); sr == nil || sr.Status != runner.StepPassed {
			t.Errorf("child result login/fill-user missing or not passed:\n%s", dump(tr))
		}
		if b := stepJSON(t, tr, "login"); stepStr(b, "op") != "run_flow" || stepStr(b, "status") != runner.StepPassed {
			t.Errorf("block result %v", b)
		}
		// the block is listed before its children (reports read top-down)
		a := last(tr)
		if len(a.Steps) < 3 || a.Steps[0].ID != "login" {
			t.Errorf("order: %s", dump(a.Steps))
		}
		fills := dispatched(op, "fill")
		if len(fills) != 1 || fills[0].Text != "منى" {
			t.Errorf("fill dispatched %d actions (param not passed?)", len(fills))
		}
		// the flow's assert counts as the required assertion (unconditional run_flow)
		if tr.RequiredAssertionsExecuted < 1 {
			t.Errorf("required assertions executed = %d", tr.RequiredAssertionsExecuted)
		}
	})

	t.Run("parity item2 — inline run_flow and a missing required param", func(t *testing.T) {
		mustPass(t, runSteps(t, options(t, newOpener(loginScreen())), "",
			"  - id: inline\n    run_flow:\n      steps:\n"+indent(okCounter, 8)))
		dir := t.TempDir()
		write(t, dir, "flows/login.fahis-flow.yaml", loginFlow)
		p := write(t, dir, "qa.fahis.yaml", head("")+"  - id: login\n    run_flow: {file: flows/login.fahis-flow.yaml}\n"+okCounter)
		if _, err := runFilesErr(t, options(t, newOpener(loginScreen())), p); err == nil || !strings.Contains(err.Error(), "user") {
			t.Errorf("a flow called without its required param was not refused naming it: %v", err)
		}
	})

	t.Run("parity item2 — run_flow when visible / absent / platform", func(t *testing.T) {
		block := func(id, when string) string {
			return "  - id: " + id + "\n    run_flow:\n      when: " + when + "\n      steps:\n" +
				"        - id: tap\n          tap: {target: {selector: {resourceId: counter}}}\n"
		}
		op := newOpener(loginScreen())
		// when.platform may name only a platform the test declares: this test declares android and ios, runs on android
		both := strings.Replace(head(""), "platforms: [android]\napp:\n  android: "+appID+"\n",
			"platforms: [android, ios]\napp:\n  android: "+appID+"\n  ios: "+appID+"\n", 1)
		p := write(t, t.TempDir(), "qa.fahis.yaml", both+
			block("if-banner", "{visible: {resourceId: late_banner}}")+
			block("if-no-banner", "{absent: {resourceId: late_banner}}")+
			block("if-ios", "{platform: [ios]}")+
			block("if-android", "{platform: [android]}")+okCounter)
		o := options(t, op)
		o.Targets = []string{"dev"}
		tr := &runFiles(t, o, p).Tests[0]
		mustPass(t, tr)
		mustBeInvalid(t, "", block("if-undeclared", "{platform: [ios]}")+okCounter, "when.platform")
		// T306: a when.platform block for another platform is dropped when the test is expanded for this one
		if step(tr, "if-ios") != nil || step(tr, "if-ios/tap") != nil {
			t.Errorf("the ios-only block is listed in an android run")
		}
		for id, want := range map[string]string{"if-banner": "when_false"} {
			b := stepJSON(t, tr, id)
			if stepStr(b, "status") != runner.StepSkipped || stepStr(b, "reason") != want {
				t.Errorf("%s = %v, want skipped/%s", id, b, want)
			}
			if step(tr, id+"/tap") != nil {
				t.Errorf("%s: children of a skipped block were listed", id)
			}
		}
		for _, id := range []string{"if-no-banner", "if-android"} {
			if b := stepJSON(t, tr, id); stepStr(b, "status") != runner.StepPassed {
				t.Errorf("%s = %v, want passed", id, b)
			}
		}
		if n := len(dispatched(op, "tap")); n != 2 {
			t.Errorf("taps = %d, want 2 (only the true blocks)", n)
		}
	})

	t.Run("parity item2 — repeat times and while", func(t *testing.T) {
		// counter shows the number of taps on "inc" in Arabic-Indic digits
		ar := []rune("٠١٢٣٤٥٦٧٨٩")
		scene := func(st state) []el {
			n := st.taps("inc")
			return []el{row(0, "inc", "زِد"), row(1, "counter", "العدد "+string(ar[n%10]))}
		}
		op := newOpener(scene)
		tr := runSteps(t, options(t, op), "",
			"  - id: loop\n    repeat:\n      times: 10\n      while: {kind: absent, selector: {resourceId: counter, text: {regex: \".*٣.*\"}}}\n"+
				"      steps:\n        - id: tap\n          tap: {target: {selector: {resourceId: inc}}}\n"+
				"  - id: three\n    assert:\n      predicate:\n        kind: text\n        selector: {resourceId: counter}\n        expected: \"العدد 3\"\n")
		mustPass(t, tr)
		b := stepJSON(t, tr, "loop")
		if stepNum(b, "iterations") != 3 || stepStr(b, "stopReason") != "while_false" {
			t.Errorf("loop = %v, want iterations 3, while_false", b)
		}
		for i := 1; i <= 3; i++ {
			if step(tr, fmt.Sprintf("loop[%d]/tap", i)) == nil {
				t.Errorf("no result loop[%d]/tap", i)
			}
		}
		tr = runSteps(t, options(t, newOpener(scene)), "",
			"  - id: loop\n    repeat:\n      times: 2\n      steps:\n        - id: tap\n          tap: {target: {selector: {resourceId: inc}}}\n"+okCounter)
		mustPass(t, tr)
		if b := stepJSON(t, tr, "loop"); stepNum(b, "iterations") != 2 || stepStr(b, "stopReason") != "times" {
			t.Errorf("loop = %v, want iterations 2, times", b)
		}
	})

	t.Run("parity item2 — a failing child fails its block and stops the test", func(t *testing.T) {
		tr := runSteps(t, options(t, newOpener(loginScreen())), "",
			"  - id: blk\n    run_flow:\n      steps:\n        - id: bad\n          tap: {target: {selector: {resourceId: nothing}}}\n"+
				"        - id: after\n          tap: {target: {selector: {resourceId: counter}}}\n"+okCounter)
		mustFailAt(t, tr, "blk", string(errcode.ElementNotFound))
		if sr := step(tr, "blk"); !strings.Contains(sr.Message, "bad") {
			t.Errorf("block message %q does not name the failing child", sr.Message)
		}
		if sr := step(tr, "blk/after"); sr != nil && sr.Status != runner.StepNotRun {
			t.Errorf("sibling after the failure ran: %+v", sr)
		}
		if sr := step(tr, "ok"); sr == nil || sr.Status != runner.StepNotRun {
			t.Errorf("top-level step after the failed block: %+v", sr)
		}
	})

	t.Run("parity item2 — skipIfAbsent tolerates absence only", func(t *testing.T) {
		op := newOpener(loginScreen())
		start := time.Now()
		tr := runSteps(t, options(t, op), "",
			"  - id: cancel\n    tap: {target: {selector: {text: {regex: \"Cancel|إلغاء\"}}}}\n    skipIfAbsent: true\n    absentTimeoutMs: 300\n"+okCounter)
		mustPass(t, tr)
		if b := stepJSON(t, tr, "cancel"); stepStr(b, "status") != runner.StepSkipped || stepStr(b, "reason") != "absent" {
			t.Errorf("cancel = %v, want skipped/absent", b)
		}
		if el := time.Since(start); el < 300*time.Millisecond {
			t.Errorf("skip after %s, before absentTimeoutMs", el)
		}
		// present → tapped; ambiguous → fails (never turned into a skip)
		op = newOpener(screen(row(0, "c", "إلغاء"), row(1, "counter", "العدد ٠")))
		mustPass(t, runSteps(t, options(t, op), "", "  - id: cancel\n    tap: {target: {selector: {text: {value: \"الغاء\"}}}}\n    skipIfAbsent: true\n"+okCounter))
		if n := len(dispatched(op, "tap")); n != 1 {
			t.Errorf("taps = %d, want 1", n)
		}
		tr = runSteps(t, options(t, newOpener(screen(row(0, "c1", "إلغاء"), row(1, "c2", "إلغاء"), row(2, "counter", "٠")))), "",
			"  - id: cancel\n    tap: {target: {selector: {text: {value: \"الغاء\"}}}}\n    skipIfAbsent: true\n"+okCounter)
		mustFailAt(t, tr, "cancel", string(errcode.AmbiguousSelector))
		mustBeInvalid(t, "", "  - id: a\n    assert:\n      predicate: {kind: visible, selector: {resourceId: x}}\n    skipIfAbsent: true\n", "skipIfAbsent")
		mustBeInvalid(t, "", "  - id: a\n    tap: {target: {selector: {resourceId: x}}}\n    skipIfAbsent: true\n    absentTimeoutMs: 120001\n"+okCounter, "absentTimeoutMs")
	})

	t.Run("parity item2 — copy_text captures and negate compares", func(t *testing.T) {
		ar := []rune("٠١٢٣٤٥٦٧٨٩")
		scene := func(st state) []el {
			return []el{row(0, "inc", "زِد"), row(1, "counter", "العدد "+string(ar[st.taps("inc")%10]))}
		}
		tr := runSteps(t, options(t, newOpener(scene)), "captures: [before]\n",
			"  - id: copy\n    copy_text: {target: {selector: {resourceId: counter}}, from: text, into: before}\n"+
				"  - id: inc\n    tap: {target: {selector: {resourceId: inc}}}\n"+
				"  - id: changed\n    assert:\n      predicate:\n        kind: text\n        selector: {resourceId: counter}\n        expected: \"${before}\"\n        negate: true\n")
		mustPass(t, tr)
		if v := stepStr(stepJSON(t, tr, "copy"), "value"); v != "العدد ٠" {
			t.Errorf("captured %q, want العدد ٠", v)
		}
		// unchanged → the negated compare fails
		tr = runSteps(t, options(t, newOpener(scene)), "captures: [before]\n",
			"  - id: copy\n    copy_text: {target: {selector: {resourceId: counter}}, from: text, into: before}\n"+
				"  - id: changed\n    assert:\n      predicate:\n        kind: text\n        selector: {resourceId: counter}\n        expected: \"${before}\"\n        negate: true\n")
		mustFailAt(t, tr, "changed", string(errcode.AssertionFailed))
		// used before it is set
		tr = runSteps(t, options(t, newOpener(scene)), "captures: [before]\n",
			"  - id: early\n    assert:\n      predicate:\n        kind: text\n        selector: {resourceId: counter}\n        expected: \"${before}\"\n"+
				"  - id: copy\n    copy_text: {target: {selector: {resourceId: counter}}, from: text, into: before}\n")
		sr := mustFailAt(t, tr, "early", string(errcode.InvalidInput))
		if !strings.Contains(sr.Message, "not set yet") {
			t.Errorf("message %q", sr.Message)
		}
		mustBeInvalid(t, "", "  - id: copy\n    copy_text: {target: {selector: {resourceId: counter}}, from: text, into: undeclared}\n"+okCounter, "undeclared")
		mustBeInvalid(t, "variables: {before: x}\ncaptures: [before]\n", okCounter, "before")
	})

	t.Run("parity item2 — flow file rules: cycles, folder confinement, not collected as a test", func(t *testing.T) {
		dir := t.TempDir()
		write(t, dir, "flows/a.fahis-flow.yaml", "schemaVersion: 1\nkind: flow\nname: a\nsteps:\n  - id: b\n    run_flow: {file: b.fahis-flow.yaml}\n")
		write(t, dir, "flows/b.fahis-flow.yaml", "schemaVersion: 1\nkind: flow\nname: b\nsteps:\n  - id: a\n    run_flow: {file: a.fahis-flow.yaml}\n")
		p := write(t, dir, "cycle.fahis.yaml", head("")+"  - id: c\n    run_flow: {file: flows/a.fahis-flow.yaml}\n"+okCounter)
		if _, err := runFilesErr(t, options(t, newOpener(loginScreen())), p); err == nil || !strings.Contains(err.Error(), "cycle") {
			t.Errorf("a flow cycle was not refused as a cycle: %v", err)
		}
		outer := t.TempDir()
		write(t, outer, "evil.fahis-flow.yaml", loginFlow)
		p = write(t, filepath.Join(outer, "tests"), "escape.fahis.yaml", head("")+"  - id: c\n    run_flow: {file: ../evil.fahis-flow.yaml, params: {user: x}}\n"+okCounter)
		if _, err := runFilesErr(t, options(t, newOpener(loginScreen())), p); err == nil || unknownKey(err.Error()) {
			t.Errorf("a flow outside the test's folder was not refused for it: %v", err)
		}
		write(t, dir, "flows/login.fahis-flow.yaml", loginFlow)
		files, err := runner.ExpandPaths([]string{dir})
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if strings.HasSuffix(f, ".fahis-flow.yaml") {
				t.Errorf("flow file collected as a test: %s", f)
			}
		}
	})

	t.Run("parity item2 — step limit 10000", func(t *testing.T) {
		tr := runSteps(t, options(t, newOpener(loginScreen())), "",
			"  - id: outer\n    repeat:\n      times: 100\n      steps:\n        - id: inner\n          repeat:\n            times: 100\n            steps:\n"+
				"              - id: w\n                assert: {predicate: {kind: exists, selector: {resourceId: counter}}}\n"+
				"              - id: w2\n                assert: {predicate: {kind: exists, selector: {resourceId: counter}}}\n"+okCounter)
		if tr.Result != runner.Failed || !strings.Contains(dump(tr), "step limit") {
			t.Errorf("20000 steps did not stop at the step limit:\n%.2000s", dump(tr.Result))
		}
	})
}

const okCounter = "  - id: ok\n    assert:\n      predicate:\n        kind: visible\n        selector: {resourceId: counter}\n"

// indent prefixes every line of s with n spaces.
func indent(s string, n int) string {
	pad := strings.Repeat(" ", n)
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i := range lines {
		lines[i] = pad + strings.TrimPrefix(lines[i], "  ")
	}
	return strings.Join(lines, "\n") + "\n"
}
