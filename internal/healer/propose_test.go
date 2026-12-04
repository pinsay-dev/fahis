package healer_test

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/healer"
	"github.com/pinsay-dev/fahis/internal/reporter"
	"github.com/pinsay-dev/fahis/internal/runner"
)

const proposeFixtures = "../../testdata/healer"

// proposeRun builds a working directory with a hand-made failed run whose test source is testPath. The source file
// itself is not created: the caller places it.
func proposeRun(t *testing.T, testPath string, src []byte) (dir string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	dir = t.TempDir()
	sum := sha256.Sum256(src)
	res := &runner.RunResult{RunID: "run_1", Started: time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC), ExitCode: 1, Tests: []runner.TestResult{
		{Path: testPath, Name: "Login", SHA256: hex.EncodeToString(sum[:]), Platform: "android", AppID: "dev.pinsay.fahis.demo",
			Result: runner.Failed, ExitCode: 1,
			Attempts: []runner.Attempt{{Number: 1, Result: runner.Failed, ErrorCode: "ELEMENT_NOT_FOUND", Steps: []runner.StepResult{
				{ID: "submit", Op: "tap", Status: runner.StepFailed, ErrorCode: "ELEMENT_NOT_FOUND"}}}},
			Repair: &runner.RepairRef{Status: "available", StepID: "submit", StateFile: "healing/0.json"}},
	}}
	runDir := filepath.Join(dir, "runs", "run_1")
	if _, err := reporter.Write(runDir, res, []string{"json"}, reporter.RenderOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(runDir, "healing"), 0o700); err != nil {
		t.Fatal(err)
	}
	state, err := os.ReadFile(filepath.Join(proposeFixtures, "state-renamed.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runDir, "healing", "0.json"), state, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func fixtureSource(t *testing.T) []byte {
	t.Helper()
	src, err := os.ReadFile(filepath.Join(proposeFixtures, "login.fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return src
}

func propose(dir string) (*healer.Patch, error) {
	return healer.Propose(healer.ProposeOptions{RunsDir: filepath.Join(dir, "runs"), RunID: "run_1", Dir: dir})
}

func wantInvalid(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error")
	}
	if c := errcode.CodeOf(err); c != errcode.InvalidInput {
		t.Fatalf("code = %s (%v), want INVALID_INPUT", c, err)
	}
}

func TestProposeRefusesSymlinkSource(t *testing.T) {
	src := fixtureSource(t)
	dir := proposeRun(t, "login.fahis.yaml", src)
	if err := os.WriteFile(filepath.Join(dir, "real.fahis.yaml"), src, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real.fahis.yaml", filepath.Join(dir, "login.fahis.yaml")); err != nil {
		t.Skip("symlinks unavailable: " + err.Error())
	}
	_, err := propose(dir)
	wantInvalid(t, err)
}

func TestProposeRefusesSymlinkState(t *testing.T) {
	src := fixtureSource(t)
	dir := proposeRun(t, "login.fahis.yaml", src)
	if err := os.WriteFile(filepath.Join(dir, "login.fahis.yaml"), src, 0o644); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(dir, "runs", "run_1", "healing", "0.json")
	real := filepath.Join(dir, "state-real.json")
	if err := os.Rename(state, real); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, state); err != nil {
		t.Skip("symlinks unavailable: " + err.Error())
	}
	_, err := propose(dir)
	wantInvalid(t, err)
}

func TestProposeRefusesSourceBehindSymlinkedDir(t *testing.T) {
	src := fixtureSource(t)
	dir := proposeRun(t, "sub/login.fahis.yaml", src)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "login.fahis.yaml"), src, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "sub")); err != nil {
		t.Skip("symlinks unavailable: " + err.Error())
	}
	_, err := propose(dir)
	wantInvalid(t, err)
}
