package healer_test

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/healer"
	"github.com/pinsay-dev/fahis/internal/selector"
)

// T323 #13: heal propose and apply parse a test that calls a flow file, with the file's path and the project root.
func TestHealTestWithFlowFile(t *testing.T) {
	src := string(fixtureSource(t))
	i := strings.Index(src, "  - id: open\n")
	j := strings.Index(src, "  - id: user\n")
	src = src[:i] + "  - id: login\n    run_flow: {file: ../flows/login.fahis-flow.yaml}\n" + src[j:]
	dir := proposeRun(t, "tests/login.fahis.yaml", []byte(src))
	write := func(rel, body string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("tests/login.fahis.yaml", src)
	write("flows/login.fahis-flow.yaml", "schemaVersion: 1\nkind: flow\nname: Open\nsteps:\n  - id: open\n    launch: {appId: $app}\n")

	opts := healer.ProposeOptions{RunsDir: filepath.Join(dir, "runs"), RunID: "run_1", Dir: dir, Root: dir}
	if _, err := healer.Propose(healer.ProposeOptions{RunsDir: opts.RunsDir, RunID: "run_1", Dir: dir}); err == nil {
		t.Fatal("without the project root the flow is outside the test's folder")
	}
	patch, err := healer.Propose(opts)
	if err != nil {
		t.Fatalf("propose: %v", err)
	}
	if len(patch.Proposals) == 0 {
		t.Fatal("no proposal")
	}
	if _, err := healer.Apply(patch, healer.ApplyOptions{Dir: dir, Root: dir, Check: true, Choose: map[string]int{"submit": 1}}); err != nil {
		t.Fatalf("apply check: %v", err)
	}
	res, err := healer.Apply(patch, healer.ApplyOptions{Dir: dir, Root: dir, Choose: map[string]int{"submit": 1}})
	if err != nil || !res.Written {
		t.Fatalf("apply: %+v %v", res, err)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "tests", "login.fahis.yaml"))
	if !strings.Contains(string(got), "run_flow: {file: ../flows/login.fahis-flow.yaml}") || strings.Contains(string(got), "login-submit") {
		t.Fatalf("rewritten source:\n%s", got)
	}

	// A patch for a step inside the flow stays refused.
	sum := sha256.Sum256(got)
	bad := &healer.Patch{SchemaVersion: healer.PatchSchemaVersion, SourcePath: "tests/login.fahis.yaml", SourceSha256: hex.EncodeToString(sum[:]),
		Proposals: []healer.Proposal{{StepID: "login/open", NewSelector: selector.Selector{Atom: selector.Atom{AccessibilityID: "z"}},
			OldSelector: selector.Selector{Atom: selector.Atom{AccessibilityID: "y"}}, Score: 0.9, Confidence: healer.High, Evidence: []string{"x"}}}}
	if _, err := healer.Apply(bad, healer.ApplyOptions{Dir: dir, Root: dir}); err == nil || !strings.Contains(err.Error(), "login/open") {
		t.Fatalf("a patch for a step inside the flow must be refused naming it: %v", err)
	}
}
