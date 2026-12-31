package parity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/config"
)

var (
	binOnce sync.Once
	binPath string
	binErr  error
)

// binDir is the folder fahisBin builds into; TestMain removes it.
var binDir string

func TestMain(m *testing.M) {
	code := m.Run()
	if binDir != "" {
		if err := os.RemoveAll(binDir); err != nil {
			fmt.Fprintln(os.Stderr, "remove the built fahis binary:", err)
		}
	}
	os.Exit(code)
}

// fahisBin returns the fahis binary: FAHIS_QA_FAHIS_BIN when set, else ./cmd/fahis built once per test binary.
func fahisBin(t *testing.T) string {
	t.Helper()
	binOnce.Do(func() {
		// A prebuilt binary (scripts/test-crossos.sh sets it on the Windows VM, which has no Go toolchain or source
		// tree, so the build below cannot run there).
		if p := os.Getenv("FAHIS_QA_FAHIS_BIN"); p != "" {
			// Absolute, because each command runs with its own cmd.Dir.
			abs, err := filepath.Abs(p)
			if err == nil {
				_, err = os.Stat(abs)
			}
			if err != nil {
				binErr = fmt.Errorf("FAHIS_QA_FAHIS_BIN=%q: %v", p, err)
				return
			}
			binPath = abs
			return
		}
		_, file, _, _ := runtime.Caller(0)
		root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
		dir, err := os.MkdirTemp("", "fahis-qa-parity-bin")
		if err != nil {
			binErr = err
			return
		}
		binDir = dir
		binPath = filepath.Join(dir, "fahis")
		if runtime.GOOS == "windows" {
			binPath += ".exe"
		}
		cmd := exec.Command("go", "build", "-o", binPath, "./cmd/fahis")
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			binErr = fmt.Errorf("go build ./cmd/fahis: %s", out)
		}
	})
	if binErr != nil {
		t.Fatalf("fahis binary: %v", binErr)
	}
	return binPath
}

// project writes fahis.config.json (with extra top-level keys) and the given files into a new folder.
func project(t *testing.T, extra map[string]any, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Defaults()
	// a target no device answers: every check below must end before any device work.
	cfg.Targets = map[string]config.Target{"dev": {Platform: "android", Device: "emulator-5999", App: appID}}
	cfg.AllowedApps = []string{appID}
	var m map[string]any
	if err := jsonRoundTrip(cfg, &m); err != nil {
		t.Fatal(err)
	}
	for k, v := range extra {
		m[k] = v
	}
	raw, _ := json.MarshalIndent(m, "", "  ")
	write(t, dir, "fahis.config.json", string(raw))
	for name, body := range files {
		write(t, dir, name, body)
	}
	return dir
}

// fahis runs the binary in dir with an empty FAHIS_HOME and returns stdout+stderr and the exit code.
func fahis(t *testing.T, dir string, args ...string) (string, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, fahisBin(t), args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "FAHIS_HOME="+t.TempDir(), "ANDROID_HOME="+t.TempDir(), "ANDROID_SDK_ROOT=")
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("fahis %v: %v", args, err)
	}
	return out.String(), code
}

// TestQAParityCLI — the CLI surface of items 1, 2 and 5: `--var`, `textMatch`, `validate` with flow files and
// `expect` (PLAN § A "Variables in ids", "Default and switch", § C flow files, § F.1).
func TestQAParityCLI(t *testing.T) {
	test := head("variables: {item: step}\n") + "  - id: v\n    assert:\n      predicate:\n        kind: visible\n        selector: {resourceId: \"ar_${item}\"}\n"

	t.Run("parity item1 — --var for an undeclared name fails before any device work", func(t *testing.T) {
		dir := project(t, nil, map[string]string{"tests/a.fahis.yaml": test})
		start := time.Now()
		out, code := fahis(t, dir, "run", "tests/a.fahis.yaml", "--var", "nope=1")
		if code != 2 || !strings.Contains(out, "--var nope") || !strings.Contains(out, "declares") {
			t.Errorf("exit %d, output:\n%s", code, out)
		}
		if el := time.Since(start); el > 15*time.Second {
			t.Errorf("took %s: looks like device work happened", el)
		}
		out, code = fahis(t, dir, "run", "tests/a.fahis.yaml", "--var", "novalue")
		if code != 2 {
			t.Errorf("--var without '=': exit %d\n%s", code, out)
		}
	})

	t.Run("parity item1 — textMatch in fahis.config.json is validated", func(t *testing.T) {
		dir := project(t, map[string]any{"textMatch": "foo"}, map[string]string{"tests/a.fahis.yaml": test})
		out, code := fahis(t, dir, "run", "tests/a.fahis.yaml")
		if code != 2 || !strings.Contains(out, "textMatch") || unknownKey(out) {
			t.Errorf("textMatch foo: exit %d\n%s", code, out)
		}
	})

	t.Run("parity item2 — validate accepts a test with a flow file and does not take the flow for a test", func(t *testing.T) {
		dir := project(t, nil, map[string]string{
			"tests/flows/login.fahis-flow.yaml": loginFlow,
			"tests/a.fahis.yaml":                head("") + "  - id: login\n    run_flow:\n      file: flows/login.fahis-flow.yaml\n      params: {user: \"منى\"}\n",
		})
		out, code := fahis(t, dir, "validate", "tests")
		if code != 0 {
			t.Errorf("validate tests/: exit %d\n%s", code, out)
		}
		if strings.Contains(out, "login.fahis-flow.yaml") && strings.Contains(out, "invalid") {
			t.Errorf("the flow file was validated as a test:\n%s", out)
		}
	})

	t.Run("parity item5 — validate accepts expect and refuses a bad one", func(t *testing.T) {
		ok := head("expect:\n  result: failed\n  step: e\n  errorCode: ASSERTION_FAILED\n") + errorShown("e", "x", "")
		bad := head("expect:\n  result: failed\n  step: missing\n") + errorShown("e", "x", "")
		dir := project(t, nil, map[string]string{"tests/ok.fahis.yaml": ok, "bad/bad.fahis.yaml": bad})
		if out, code := fahis(t, dir, "validate", "tests/ok.fahis.yaml"); code != 0 {
			t.Errorf("valid expect: exit %d\n%s", code, out)
		}
		if out, code := fahis(t, dir, "validate", "bad/bad.fahis.yaml"); code == 0 || !strings.Contains(out, "expect.step") || unknownKey(out) {
			t.Errorf("expect.step missing: exit %d\n%s", code, out)
		}
	})
}
