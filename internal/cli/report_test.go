package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/reporter"
	"github.com/pinsay-dev/fahis/internal/runner"
)

func TestReportRoundTrip(t *testing.T) {
	isolateEnv(t)
	out := filepath.Join(t.TempDir(), "runs")
	res := &runner.RunResult{RunID: "run_1", Started: time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC), Tests: []runner.TestResult{
		{Path: "a.fahis.yaml", Name: "a", Result: runner.Flaky, Target: "pixel", Attempts: []runner.Attempt{
			{Number: 1, Result: runner.Failed, Steps: []runner.StepResult{{ID: "s", Op: "tap", Status: runner.StepFailed, ErrorCode: "STALE_REFERENCE"}}},
			{Number: 2, Result: runner.Passed}}},
	}}
	if _, err := reporter.Write(filepath.Join(out, "run_1"), res, []string{"json"}, reporter.RenderOptions{}); err != nil {
		t.Fatal(err)
	}
	exec := func(args ...string) (int, string, string) {
		var so, se bytes.Buffer
		code := Execute(context.Background(), append(args, "--lang", "en"), &so, &se)
		return code, so.String(), se.String()
	}
	dest := filepath.Join(t.TempDir(), "junit.xml")
	if code, _, se := exec("report", "run_1", "--format", "junit", "--output", out, "--out", dest); code != 0 {
		t.Fatalf("exit=%d %s", code, se)
	}
	data, _ := os.ReadFile(dest)
	if !strings.Contains(string(data), `type="FLAKY"`) {
		t.Fatalf("junit: %s", data)
	}
	if code, _, _ := exec("report", "run_1", "--format", "junit", "--output", out, "--out", dest); code != errcode.ExitInvalidInput {
		t.Fatalf("overwrite must be refused, exit=%d", code)
	}
	htmlDest := filepath.Join(t.TempDir(), "x.html")
	if code, _, se := exec("report", "run_1", "--output", out, "--out", htmlDest); code != 0 {
		t.Fatalf("default html format: exit=%d %s", code, se)
	}
	if data, _ := os.ReadFile(htmlDest); !strings.Contains(string(data), `dir="ltr"`) {
		t.Fatalf("html: %s", data)
	}
	if code, _, _ := exec("report", "run_1", "--format", "pdf", "--output", out, "--out", dest+"2"); code != errcode.ExitInvalidInput {
		t.Fatalf("unknown format exit=%d", code)
	}
	if code, _, _ := exec("report", "run_1", "--format", "json", "--open", "--output", out, "--out", dest+"3"); code != errcode.ExitPrerequisite {
		t.Fatalf("--open exit=%d", code)
	}
	if code, _, _ := exec("report", "nope", "--format", "json", "--output", out, "--out", dest+"4"); code != errcode.ExitInvalidInput {
		t.Fatalf("missing run exit=%d", code)
	}
}

func mkRunDir(t *testing.T, out, id string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(out, id), 0o755); err != nil {
		t.Fatal(err)
	}
}

func execReport(out, id string) (int, string, string) {
	isolatedDest := filepath.Join(os.TempDir(), "fahis-report-never-written-"+id)
	var so, se bytes.Buffer
	code := Execute(context.Background(), []string{"report", id, "--format", "json", "--output", out, "--out", isolatedDest, "--lang", "en"}, &so, &se)
	return code, so.String(), se.String()
}

func TestReportDirectoryRejected(t *testing.T) {
	isolateEnv(t)
	out := filepath.Join(t.TempDir(), "runs")
	mkRunDir(t, filepath.Join(out, "run_d"), "run.json")
	if code, _, se := execReport(out, "run_d"); code != errcode.ExitInvalidInput || !strings.Contains(se, "not a regular file") {
		t.Fatalf("exit=%d %s", code, se)
	}
}
