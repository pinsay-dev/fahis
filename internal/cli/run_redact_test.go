package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/reporter"
	"github.com/pinsay-dev/fahis/internal/runner"
	fahistarget "github.com/pinsay-dev/fahis/internal/target"
)

// fahis run prints the redacted record, never the raw result (review B7, SPEC §12.1, §17.2).
func TestRunOutputIsRedacted(t *testing.T) {
	const secret = "hunter2-SECRET-value"
	res := &runner.RunResult{
		RunID:        "run_x",
		SecretValues: []string{secret},
		Tests: []runner.TestResult{{
			Path: "login.fahis.yaml", Name: "login " + secret, Result: runner.Failed,
			CleanupError: "cleanup saw " + secret,
			Repair:       &runner.RepairRef{Status: "available", StepID: "s1", StateFile: "healing/0.json"},
			Attempts: []runner.Attempt{{Number: 1, Result: runner.Failed, Steps: []runner.StepResult{
				{ID: "s1", Op: "fill", Status: runner.StepFailed, ErrorCode: "ASSERTION_FAILED", Message: "typed " + secret},
			}}},
		}},
	}
	rec := reporter.BuildRecord(res)

	var text bytes.Buffer
	a := &app{stdout: &text}
	a.printRun(rec, "run.json")
	if strings.Contains(text.String(), secret) {
		t.Fatalf("text output leaks the secret:\n%s", text.String())
	}
	if !strings.Contains(text.String(), "step s1: ASSERTION_FAILED") || !strings.Contains(text.String(), "cleanup:") {
		t.Fatalf("text output lost its content:\n%s", text.String())
	}
	if !strings.Contains(text.String(), "repair: fahis heal propose run_x --out <file>") {
		t.Fatalf("text output lost the repair hint:\n%s", text.String())
	}

	var js bytes.Buffer
	if err := writeJSON(&js, rec); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(js.String(), secret) {
		t.Fatalf("--json output leaks the secret:\n%s", js.String())
	}
	var parsed struct {
		Tests []struct {
			Repair struct{ Status, StateFile string }
		}
	}
	if err := json.Unmarshal(js.Bytes(), &parsed); err != nil || len(parsed.Tests) != 1 ||
		parsed.Tests[0].Repair.Status != "available" || parsed.Tests[0].Repair.StateFile != "healing/0.json" {
		t.Fatalf("--json output lost the repair reference (err=%v):\n%s", err, js.String())
	}
	runJSON, err := reporter.Render(rec, "json", reporter.RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var a1, a2 any
	if json.Unmarshal(js.Bytes(), &a1) != nil || json.Unmarshal(runJSON, &a2) != nil {
		t.Fatal("unparsable output")
	}
	b1, _ := json.Marshal(a1)
	b2, _ := json.Marshal(a2)
	if !bytes.Equal(b1, b2) {
		t.Fatalf("--json differs from run.json:\n%s\n%s", b1, b2)
	}
}

type failingOpener struct{ msg string }

func (f failingOpener) Open(context.Context, fahistarget.Options) (*fahistarget.Opened, error) {
	return nil, errcode.New(errcode.DriverError, f.msg)
}

// The same regression through the real command: execute -> run (finding 3 of REVIEW-p2-mcp-fix-gpt.md).
func TestRunCommandOutputIsRedacted(t *testing.T) {
	isolateEnv(t)
	const secret = "hunter2-SECRET-value"
	t.Setenv("FAHIS_T100_SECRET", secret)
	dir := t.TempDir()
	cfg := writeConfig(t, `{"schemaVersion": 1, "language": "en", "allowedApps": ["com.example.app"],
		"allowedSecretEnv": ["FAHIS_T100_SECRET"],
		"targets": {"dev": {"platform": "android", "device": "emulator-5580", "app": "com.example.app"}}}`)
	testFile := writeCLIFile(t, dir, "login.fahis.yaml", cliHeader+"status: validated\n"+cliAssert)
	fake := failingOpener{msg: "cannot open device near " + secret}

	for _, jsonMode := range []bool{false, true} {
		outDir := filepath.Join(dir, "runs-text")
		args := []string{"--config", cfg, "run", testFile, "--output", outDir}
		if jsonMode {
			outDir = filepath.Join(dir, "runs-json")
			args = []string{"--config", cfg, "--json", "run", testFile, "--output", outDir}
		}
		var stdout, stderr bytes.Buffer
		code := execute(context.Background(), args, &stdout, &stderr, deps{opener: fake})
		if code != errcode.ExitInfrastructure {
			t.Fatalf("json=%v: exit=%d, want %d; stdout=%s stderr=%s", jsonMode, code, errcode.ExitInfrastructure, stdout.String(), stderr.String())
		}
		out := stdout.String()
		if strings.Contains(out, secret) {
			t.Fatalf("json=%v: stdout leaks the secret:\n%s", jsonMode, out)
		}
		if !strings.Contains(out, "cannot open device near") || !strings.Contains(out, "infrastructure_error") {
			t.Fatalf("json=%v: stdout lost its content:\n%s", jsonMode, out)
		}
		if !jsonMode {
			continue
		}
		runs, err := filepath.Glob(filepath.Join(outDir, "*", "run.json"))
		if err != nil || len(runs) != 1 {
			t.Fatalf("run.json files = %v, err=%v", runs, err)
		}
		fileBytes, err := os.ReadFile(runs[0])
		if err != nil {
			t.Fatal(err)
		}
		var a1, a2 any
		if json.Unmarshal(stdout.Bytes(), &a1) != nil || json.Unmarshal(fileBytes, &a2) != nil {
			t.Fatal("unparsable output")
		}
		b1, _ := json.Marshal(a1)
		b2, _ := json.Marshal(a2)
		if !bytes.Equal(b1, b2) {
			t.Fatalf("--json differs from run.json:\n%s\n%s", b1, b2)
		}
	}
}
