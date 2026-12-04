package testspec

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

const t323Head = "schemaVersion: 1\nname: T\nstatus: validated\nplatforms: [android]\napp:\n  android: com.example.app\ncaptures: [c]\nsteps:\n"

func t323Step(regex string) string {
	return t323Head + "  - id: s\n    tap: {target: {selector: {text: {regex: \"" + regex + "\"}}}}\n" + t306Assert
}

// T323 #8: a regex with a capture reference is compiled after the substitution, not at parse.
func TestT323DeferredCaptureRegex(t *testing.T) {
	tst, err := Parse([]byte(t323Step("[${c}-z]")), "m")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	steps, _, err := tst.Expand("android")
	if err != nil {
		t.Fatal(err)
	}
	got, err := ExpandCaptures(steps[0], map[string]string{"c": "x"})
	if err != nil {
		t.Fatal(err)
	}
	if tm := got.Action.Target.Selector.Text; tm.Regex != "[x-z]" || !tm.Matches("y") {
		t.Fatalf("text = %+v", tm)
	}
	_, err = ExpandCaptures(steps[0], map[string]string{"c": "~"})
	if err == nil || errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "text") || !strings.Contains(err.Error(), "invalid regex") {
		t.Fatalf("err = %v", err)
	}
	if _, err := Parse([]byte(t323Step("[")), "m"); err == nil || errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("a plain invalid regex must fail at parse: %v", err)
	}
}

// T323 #7: a flow outside the test's folder but inside the project root is accepted; outside the root is refused.
func TestT323ProjectRootForFlows(t *testing.T) {
	proj := t.TempDir()
	write := func(rel, body string) string {
		p := filepath.Join(proj, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	tap := "  - id: x\n    tap: {target: {selector: {accessibilityId: a}}}\n"
	write("common.fahis-flow.yaml", t306Flow("Common", "", tap))
	call := func(f string) string {
		return t306Head + "steps:\n  - id: c\n    run_flow: {file: " + f + "}\n" + t306Assert
	}
	inside := write("tests/a.fahis.yaml", call("../common.fahis-flow.yaml"))
	if _, err := ParseFile(inside, proj); err != nil {
		t.Fatalf("inside the project: %v", err)
	}
	if _, err := ParseFile(inside, ""); err == nil {
		t.Fatal("without a project root the test's own folder confines the flow")
	}
	data, _ := os.ReadFile(inside)
	if _, err := ParseBytes(data, inside, proj); err != nil {
		t.Fatalf("ParseBytes: %v", err)
	}
	outside := write("tests/b.fahis.yaml", call("../../x.fahis-flow.yaml"))
	if _, err := ParseFile(outside, proj); err == nil || !strings.Contains(err.Error(), "outside the project folder") {
		t.Fatalf("err = %v", err)
	}
}
