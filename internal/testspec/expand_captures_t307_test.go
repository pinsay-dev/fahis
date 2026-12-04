package testspec

import (
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func TestExpandCaptures(t *testing.T) {
	doc := "schemaVersion: 1\nname: T\nstatus: validated\nplatforms: [android]\napp:\n  android: com.example.app\ncaptures: [c, d]\nsteps:\n" +
		"  - id: fill\n    fill: {target: {selector: {text: {value: \"${c}\"}}}, text: \"x ${c} ${d}\"}\n" +
		"  - id: cmp\n    assert: {predicate: {kind: text, selector: {accessibilityId: t}, expected: \"${c}\", negate: true}}\n" +
		"  - id: loop\n    repeat:\n      times: 2\n      while: {kind: exists, selector: {text: {contains: \"${c}\"}}}\n      steps: [{id: k, tap: {target: {selector: {accessibilityId: t}}}}]\n" +
		"  - id: gate\n    run_flow:\n      when: {visible: {text: {value: \"${c}\"}}}\n      steps: [{id: k, tap: {target: {selector: {accessibilityId: t}}}}]\n" +
		"  - id: cp\n    copy_text: {target: {selector: {text: {value: \"${d}\"}}}, from: text, into: c}\n" +
		"  - id: end\n    assert: {predicate: {kind: exists, selector: {accessibilityId: t}}}\n"
	tst, err := Parse([]byte(doc), "m")
	if err != nil {
		t.Fatal(err)
	}
	steps, _, err := tst.Expand(driver.Android)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]Step{}
	for _, s := range steps {
		by[s.ID] = s
		if want := s.ID != "end"; s.Captures != want {
			t.Fatalf("%s: Captures = %v", s.ID, s.Captures)
		}
	}
	vals := map[string]string{"c": "Top ${d}", "d": "Blue"}

	f, err := ExpandCaptures(by["fill"], vals)
	if err != nil || *f.Action.Text != "x Top ${d} Blue" || f.Action.Target.Selector.Text.Value != "Top ${d}" || f.Captures {
		t.Fatalf("fill: %+v %v", f, err)
	}
	// The original is untouched (a loop expands it again with new values).
	if *by["fill"].Action.Text != "x ${c} ${d}" || !by["fill"].Captures {
		t.Fatal("ExpandCaptures changed its input")
	}
	a, err := ExpandCaptures(by["cmp"], vals)
	if err != nil || *a.Action.Predicate.Expected.Str != "Top ${d}" {
		t.Fatalf("assert: %+v %v", a.Action.Predicate, err)
	}
	w, err := ExpandCaptures(by["loop"], vals)
	if err != nil || w.Block.While.Selector.Text.Contains != "Top ${d}" || len(w.Block.Steps) != 1 {
		t.Fatalf("while: %+v %v", w.Block, err)
	}
	g, err := ExpandCaptures(by["gate"], map[string]string{"c": "Hi"})
	if err != nil || g.Block.When.Visible.Text.Value != "Hi" {
		t.Fatalf("when: %+v %v", g.Block, err)
	}
	c, err := ExpandCaptures(by["cp"], vals)
	if err != nil || c.CopyText.Target.Selector.Text.Value != "Blue" || c.CopyText.Into != "c" {
		t.Fatalf("copy_text: %+v %v", c.CopyText, err)
	}

	for _, id := range []string{"fill", "cmp", "loop", "gate", "cp"} {
		_, err := ExpandCaptures(by[id], map[string]string{"d": "x"})
		if id == "cp" {
			if err != nil {
				t.Fatalf("cp needs only d: %v", err)
			}
			continue
		}
		if errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "capture ${c} is not set yet") {
			t.Fatalf("%s: err = %v", id, err)
		}
	}
	// A value that makes the step invalid (an empty regex-less contains) is refused after the substitution.
	if _, err := ExpandCaptures(by["loop"], map[string]string{"c": ""}); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("empty contains: %v", err)
	}
}
