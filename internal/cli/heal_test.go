package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/healer"
	"github.com/pinsay-dev/fahis/internal/reporter"
	"github.com/pinsay-dev/fahis/internal/runner"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

const healFixtures = "../../testdata/healer"

// healWorkdir makes a working directory with the source test and a hand-made failed run (run.json plus
// healing/0.json) and changes into it.
func healWorkdir(t *testing.T) (dir string, src []byte) {
	t.Helper()
	isolateEnv(t)
	dir = t.TempDir()
	src, err := os.ReadFile(filepath.Join(healFixtures, "login.fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "login.fahis.yaml"), src, 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(src)
	res := &runner.RunResult{RunID: "run_1", Started: time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC), ExitCode: 1, Tests: []runner.TestResult{
		{Path: "login.fahis.yaml", Name: "Login", SHA256: hex.EncodeToString(sum[:]), Platform: "android", AppID: "dev.pinsay.fahis.demo",
			Result: runner.Failed, ExitCode: 1,
			Attempts: []runner.Attempt{{Number: 1, Result: runner.Failed, ErrorCode: "ELEMENT_NOT_FOUND", Steps: []runner.StepResult{
				{ID: "submit", Op: "tap", Status: runner.StepFailed, ErrorCode: "ELEMENT_NOT_FOUND"}}}},
			Repair: &runner.RepairRef{Status: "available", StepID: "submit", StateFile: "healing/0.json"}},
	}}
	runDir := filepath.Join(dir, "runs", "run_1")
	if _, err := reporter.Write(runDir, res, []string{"json"}, reporter.RenderOptions{}); err != nil {
		t.Fatal(err)
	}
	state, err := os.ReadFile(filepath.Join(healFixtures, "state-renamed.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(runDir, "healing"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runDir, "healing", "0.json"), state, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	return dir, src
}

func healExec(args ...string) (int, string, string) {
	var so, se bytes.Buffer
	code := Execute(context.Background(), append(args, "--lang", "en"), &so, &se)
	return code, so.String(), se.String()
}

func TestHealProposeApplyFlow(t *testing.T) {
	dir, src := healWorkdir(t)
	code, out, se := healExec("heal", "propose", "run_1", "--output", "runs", "--out", "patch.json")
	if code != 0 {
		t.Fatalf("propose exit=%d %s", code, se)
	}
	if !strings.Contains(out, `submit #1 `) || !strings.Contains(out, `"accessibilityId":"submit-login"`) || !strings.Contains(out, "fahis heal apply patch.json") {
		t.Fatalf("propose output:\n%s", out)
	}
	data, err := os.ReadFile("patch.json")
	if err != nil {
		t.Fatal(err)
	}
	patch, err := healer.DecodePatch(data)
	if err != nil {
		t.Fatal(err)
	}
	if patch.SourcePath != "login.fahis.yaml" || patch.Proposals[0].StepID != "submit" || patch.Proposals[0].NewSelector.AccessibilityID != "submit-login" {
		t.Fatalf("patch: %+v", patch)
	}

	// An existing --out is refused and left alone.
	if code, _, _ := healExec("heal", "propose", "run_1", "--output", "runs", "--out", "patch.json"); code != errcode.ExitInvalidInput {
		t.Fatalf("overwrite exit=%d", code)
	}
	if again, _ := os.ReadFile("patch.json"); !bytes.Equal(again, data) {
		t.Fatal("patch overwritten")
	}
	// The run record is untouched: still failed.
	rec, _ := os.ReadFile(filepath.Join(dir, "runs", "run_1", "run.json"))
	if !strings.Contains(string(rec), `"result": "failed"`) {
		t.Fatal("run record changed")
	}

	// Several candidates: one must be chosen. --check alone is refused, with --choose it is exit 0 and writes nothing.
	if code, _, _ := healExec("heal", "apply", "patch.json", "--check"); code != errcode.ExitInvalidInput {
		t.Fatalf("check without a choice exit=%d", code)
	}
	code, out, se = healExec("heal", "apply", "patch.json", "--check", "--choose", "submit=1")
	if code != 0 || !strings.Contains(out, "patch applies cleanly to login.fahis.yaml (steps: submit)") {
		t.Fatalf("check exit=%d %s %s", code, out, se)
	}
	if now, _ := os.ReadFile("login.fahis.yaml"); !bytes.Equal(now, src) {
		t.Fatal("--check wrote the source")
	}

	code, out, se = healExec("heal", "apply", "patch.json", "--choose", "submit=1")
	if code != 0 || !strings.Contains(out, "patched login.fahis.yaml (steps: submit); applied repairs require a new run: fahis run login.fahis.yaml") {
		t.Fatalf("apply exit=%d %s %s", code, out, se)
	}
	tt, err := testspec.ParseFile("login.fahis.yaml", "")
	if err != nil {
		t.Fatal(err)
	}
	if tt.Steps[3].Action.Target.Selector.AccessibilityID != "submit-login" || tt.Steps[1].Action.Target.Selector.AccessibilityID != "user" {
		t.Fatalf("selectors: %+v", tt.Steps)
	}

	// The same patch again: the source hash moved.
	if code, _, _ := healExec("heal", "apply", "patch.json", "--choose", "submit=1"); code != errcode.ExitTestFailure {
		t.Fatalf("second apply exit=%d", code)
	}
}

func TestHealProposeRefusals(t *testing.T) {
	dir, src := healWorkdir(t)
	if code, _, _ := healExec("heal", "propose", "run_1", "--output", "runs"); code != errcode.ExitInvalidInput {
		t.Fatalf("no --out exit=%d", code)
	}
	if code, _, _ := healExec("heal", "propose", "../x", "--output", "runs", "--out", "p.json"); code != errcode.ExitInvalidInput {
		t.Fatalf("bad run id exit=%d", code)
	}
	if code, _, _ := healExec("heal", "propose", "run_1", "--output", "runs", "--test", "other.fahis.yaml", "--out", "p.json"); code != errcode.ExitInvalidInput {
		t.Fatalf("--test not in run exit=%d", code)
	}
	// The source changed after the run.
	if err := os.WriteFile(filepath.Join(dir, "login.fahis.yaml"), append(src, "# edit\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, se := healExec("heal", "propose", "run_1", "--output", "runs", "--out", "p.json"); code != errcode.ExitTestFailure || !strings.Contains(se, "source changed since the run") {
		t.Fatalf("changed source exit=%d %s", code, se)
	}
	if _, err := os.Stat("p.json"); !os.IsNotExist(err) {
		t.Fatal("a refused propose wrote a patch")
	}
}

func TestHealApplyFlags(t *testing.T) {
	healWorkdir(t)
	if code, _, _ := healExec("heal", "propose", "run_1", "--output", "runs", "--out", "patch.json"); code != 0 {
		t.Fatal("propose")
	}
	for _, c := range []string{"submit", "submit=0", "submit=x", "=1"} {
		if code, _, _ := healExec("heal", "apply", "patch.json", "--check", "--choose", c); code != errcode.ExitInvalidInput {
			t.Fatalf("--choose %q exit=%d", c, code)
		}
	}
	if code, _, _ := healExec("heal", "apply", "patch.json", "--check", "--choose", "ghost=1"); code != errcode.ExitInvalidInput {
		t.Fatalf("unknown step exit=%d", code)
	}
	if code, _, _ := healExec("heal", "apply", "missing.json"); code != errcode.ExitInvalidInput {
		t.Fatalf("missing patch exit=%d", code)
	}
	code, out, _ := healExec("heal", "apply", "patch.json", "--check", "--choose", "submit=1", "--json")
	var res healer.ApplyResult
	if code != 0 || json.Unmarshal([]byte(out), &res) != nil || res.Written || res.SourcePath != "login.fahis.yaml" {
		t.Fatalf("--json exit=%d %s", code, out)
	}
}

func TestRunWritesScrubbedHealState(t *testing.T) {
	isolateEnv(t)
	dir := t.TempDir()
	res := &runner.RunResult{RunID: "run_2", SecretValues: []string{"hunter2-secret"}, Tests: []runner.TestResult{
		{Path: "a.fahis.yaml", Result: runner.Failed, Repair: &runner.RepairRef{Status: "available", StepID: "s", StateFile: "healing/0.json"},
			HealState: &healer.State{SchemaVersion: 1, StepID: "s", ErrorCode: "ELEMENT_NOT_FOUND", Elements: []healer.StateElement{
				{Key: "k", Role: "text", Name: "pw hunter2-secret", Text: "x hunter2-secret", ParentIndex: -1}}}},
		{Path: "b.fahis.yaml", Result: runner.Passed},
	}}
	if err := writeHealStates(dir, res); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "healing", "0.json")
	data, err := os.ReadFile(p)
	if err != nil || strings.Contains(string(data), "hunter2-secret") {
		t.Fatalf("state not scrubbed (%v): %s", err, data)
	}
	if fi, _ := os.Stat(p); permOf(fi) != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
	if _, err := healer.DecodeState(data); err != nil {
		t.Fatal(err)
	}
	if err := writeHealStates(dir, res); err == nil {
		t.Fatal("an existing state file must never be overwritten")
	}
	if _, err := os.Stat(filepath.Join(dir, "healing", "1.json")); !os.IsNotExist(err) {
		t.Fatal("a passed test got a state")
	}
}

func TestRunRejectsUnknownHealingMode(t *testing.T) {
	isolateEnv(t)
	if code, _, _ := healExec("run", "x.fahis.yaml", "--healing", "auto"); code != errcode.ExitInvalidInput {
		t.Fatalf("exit=%d", code)
	}
}

func permOf(fi os.FileInfo) os.FileMode {
	if runtime.GOOS == "windows" {
		return 0o600
	}
	return fi.Mode().Perm()
}

// `heal propose --out link/patch.json`: the directory the user names is the root and may itself be a symlink (the
// user's choice, T70h decision 1); the patch is published through a handle on it and never replaces a file there.
func TestHealProposeOutThroughUserNamedSymlink(t *testing.T) {
	dir, _ := healWorkdir(t)
	target := t.TempDir()
	if err := os.Symlink(target, filepath.Join(dir, "link")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("creating symlinks needs privileges here: %v", err)
		}
		t.Fatal(err)
	}
	if code, _, se := healExec("heal", "propose", "run_1", "--output", "runs", "--out", "link/patch.json"); code != 0 {
		t.Fatalf("propose exit=%d %s", code, se)
	}
	if _, err := os.Stat(filepath.Join(target, "patch.json")); err != nil {
		t.Fatal(err)
	}
	// A final component that is a symlink is never followed: refused, its target untouched.
	victim := filepath.Join(target, "victim.json")
	if err := os.WriteFile(victim, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, filepath.Join(dir, "p2.json")); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := healExec("heal", "propose", "run_1", "--output", "runs", "--out", "p2.json"); code != errcode.ExitInvalidInput {
		t.Fatalf("symlinked --out exit=%d", code)
	}
	if b, _ := os.ReadFile(victim); string(b) != "keep" {
		t.Fatal("symlink target overwritten")
	}
}

// The healing state `fahis run` stores next to the run record is refused through a <runId>/healing symlink out
// of the runs directory (security finding 4).
func TestWriteHealStatesRefusesSymlinkedDir(t *testing.T) {
	output, outside := t.TempDir(), t.TempDir()
	runDir := filepath.Join(output, "run_1")
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(runDir, "healing")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("creating symlinks needs privileges here: %v", err)
		}
		t.Fatal(err)
	}
	res := &runner.RunResult{RunID: "run_1", Tests: []runner.TestResult{{Path: "a.fahis.yaml", Result: runner.Failed,
		HealState: &healer.State{}, Repair: &runner.RepairRef{Status: "available", StepID: "s", StateFile: "healing/0.json"}}}}
	if err := writeHealStates(runDir, res); errcode.CodeOf(err) != errcode.DriverError {
		t.Fatalf("err = %v, want DRIVER_ERROR", err)
	}
	if ents, _ := os.ReadDir(outside); len(ents) != 0 {
		t.Fatalf("heal state written outside the runs directory: %v", ents)
	}
}

// healTextPatch writes a hand-made patch moving the submit step from its id to a text selector at profile ar.
func healTextPatch(t *testing.T, src []byte) {
	t.Helper()
	sum := sha256.Sum256(src)
	p := &healer.Patch{SchemaVersion: 1, SourcePath: "login.fahis.yaml", SourceSha256: hex.EncodeToString(sum[:]),
		Proposals: []healer.Proposal{{StepID: "submit", Score: 0.5, Confidence: healer.Low, Evidence: []string{"x"},
			OldSelector: selector.Selector{Atom: selector.Atom{Role: "button", AccessibilityID: "login-submit"}},
			NewSelector: selector.Selector{Atom: selector.Atom{Role: "button", Text: &selector.TextMatch{Value: "Sign in", Match: arabic.AR}}}}}}
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("hand.json", data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestHealApplyHonoursProjectTextMatch(t *testing.T) {
	_, src := healWorkdir(t)
	healTextPatch(t, src)
	// No project config: the default is ar, so a text selector at ar is the test's own profile.
	if code, out, se := healExec("heal", "apply", "hand.json", "--check"); code != 0 {
		t.Fatalf("no config: exit=%d %s %s", code, out, se)
	}
	// A project with textMatch exact: the same patch would loosen matching and is refused.
	cfg := writeConfig(t, `{"textMatch":"exact"}`)
	code, _, se := healExec("--config", cfg, "heal", "apply", "hand.json", "--check")
	if code != errcode.ExitInvalidInput || !strings.Contains(se, "weaken") {
		t.Fatalf("textMatch exact: exit=%d %s", code, se)
	}
}
