package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// `fahis run --tag <typo>` that leaves zero tests exits 2 with the reason and writes no run record, like a run
// with zero test files (it used to print "0 tests" and exit 0).
func TestRunTagSelectingNothingExits2(t *testing.T) {
	isolateEnv(t)
	dir := t.TempDir()
	cfg := writeConfig(t, `{"schemaVersion": 1, "language": "en", "allowedApps": ["com.example.app"],
		"targets": {"dev": {"platform": "android", "device": "emulator-5580", "app": "com.example.app"}}}`)
	testFile := writeCLIFile(t, dir, "a.fahis.yaml", cliHeader+"status: validated\ntags: [smoke]\n"+cliAssert)
	out := filepath.Join(dir, "runs")
	var stdout, stderr bytes.Buffer
	code := execute(context.Background(), []string{"--config", cfg, "run", testFile, "--tag", "smok", "--output", out},
		&stdout, &stderr, deps{opener: failingOpener{msg: "no device must be opened"}})
	if code != errcode.ExitInvalidInput {
		t.Fatalf("exit = %d, want %d; stdout=%s stderr=%s", code, errcode.ExitInvalidInput, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), `no test has --tag "smok" (1 test file, tags in them: smoke)`) {
		t.Fatalf("stderr = %q", stderr.String())
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("a run record was written (stat err = %v)", err)
	}
}

// A dead --tag beside a live one: the run goes on, the warning is on stderr (through the CLI's redacting writer),
// and stdout (the --json run record) does not carry it.
func TestRunDeadTagWarnsOnStderrRedacted(t *testing.T) {
	isolateEnv(t)
	const secret = "hunter2-SECRET-value"
	t.Setenv("FAHIS_T100_SECRET", secret)
	dir := t.TempDir()
	cfg := writeConfig(t, `{"schemaVersion": 1, "language": "en", "allowedApps": ["com.example.app"],
		"allowedSecretEnv": ["FAHIS_T100_SECRET"],
		"targets": {"dev": {"platform": "android", "device": "emulator-5580", "app": "com.example.app"}}}`)
	testFile := writeCLIFile(t, dir, "a.fahis.yaml", cliHeader+"status: validated\ntags: [smoke]\n"+cliAssert)
	var stdout, stderr bytes.Buffer
	code := execute(context.Background(), []string{"--config", cfg, "--json", "run", testFile, "--tag", "smoke",
		"--tag", "x" + secret, "--output", filepath.Join(dir, "runs")},
		&stdout, &stderr, deps{opener: failingOpener{msg: "no device here"}})
	if code != errcode.ExitInfrastructure {
		t.Fatalf("exit = %d, want %d; stdout=%s stderr=%s", code, errcode.ExitInfrastructure, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), `warning: no test has --tag "x[REDACTED]"`) || strings.Contains(stderr.String(), secret) {
		t.Fatalf("stderr = %q", stderr.String())
	}
	if strings.Contains(stdout.String(), "--tag") {
		t.Fatalf("the warning reached stdout: %s", stdout.String())
	}
}
