//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/runner"
	"github.com/pinsay-dev/fahis/internal/target"
	"github.com/pinsay-dev/fahis/internal/testsupport/avdguard"
)

const negSerial = "emulator-5580"

// negEnv is a ready device, project and Fahis home for the negative suite (T314).
type negEnv struct {
	ctx     context.Context
	adbPath string
	shell   func(args ...string) string
	serial  string
	root    string
	home    string
	project string
	cfg     config.Config
	lock    buildinfo.Lock
	imeWas  string
}

func newNegEnv(t *testing.T) *negEnv {
	t.Helper()
	serial := strings.TrimSpace(os.Getenv(paritySerialEnv))
	if serial == "" {
		t.Skipf("%s not set", paritySerialEnv)
	}
	if serial != negSerial {
		t.Fatalf("%s=%q: the negative suite runs on %s only", paritySerialEnv, serial, negSerial)
	}
	adb, userHome := setupADB(t)
	avdguard.RequireSerial(t, adb.Path, serial)
	imeSrc := imeAPK(t)
	root := repoRoot(t)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	t.Cleanup(cancel)
	e := &negEnv{ctx: ctx, adbPath: adb.Path, serial: serial, root: root}
	e.shell = func(args ...string) string {
		out, _ := adb.Shell(ctx, serial, args...)
		return strings.TrimSpace(string(out))
	}

	apk := filepath.Join(root, "examples", "demo-native-android", "build", "fahis-native-demo.apk")
	if out, err := exec.CommandContext(ctx, "sh", filepath.Join(root, "examples", "demo-native-android", "build.sh")).CombinedOutput(); err != nil {
		t.Fatalf("build the demo: %v\n%s", err, out)
	}
	if err := adb.Install(ctx, serial, apk, true, false); err != nil {
		t.Logf("install -r failed (%v): uninstalling %s and installing again", err, nativeDemoPkg)
		_, _ = adb.Shell(ctx, serial, "pm", "uninstall", nativeDemoPkg)
		if err := adb.Install(ctx, serial, apk, false, false); err != nil {
			t.Fatalf("install demo: %v", err)
		}
	}

	e.imeWas = e.shell("settings", "get", "secure", "default_input_method")
	t.Logf("default_input_method before: %s", e.imeWas)
	t.Cleanup(func() {
		now := e.shell("settings", "get", "secure", "default_input_method")
		t.Logf("default_input_method after: %s", now)
		if now != e.imeWas {
			t.Errorf("default_input_method changed: before %q, after %q", e.imeWas, now)
		}
		pid := e.shell("pidof", nativeDemoPkg)
		aerr := e.shell("sh", "-c", "dumpsys window | grep -c aerr")
		t.Logf("after the run: pidof %s = %q, crash dialogs (aerr) = %q", nativeDemoPkg, pid, aerr)
		if aerr != "" && aerr != "0" {
			e.shell("input", "keyevent", "KEYCODE_BACK")
			t.Logf("a crash dialog was still up: pressed back once; aerr now %q", e.shell("sh", "-c", "dumpsys window | grep -c aerr"))
		}
	})

	e.home = t.TempDir()
	cacheDir := uia2CacheDir(t, userHome)
	if err := os.Symlink(cacheDir, filepath.Join(e.home, "cache")); err != nil {
		t.Fatalf("symlink cache: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(cacheDir, "ime"), 0o755); err != nil {
		t.Fatal(err)
	}
	imeData, err := os.ReadFile(imeSrc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target.DefaultIMEAPK(e.home), imeData, 0o644); err != nil {
		t.Fatal(err)
	}
	if e.lock, err = buildinfo.LoadLock(fahis.DriversLock); err != nil {
		t.Fatal(err)
	}
	e.project = t.TempDir()
	e.cfg = config.Defaults()
	e.cfg.ArtifactsDir = filepath.Join(e.project, ".fahis", "artifacts")
	e.cfg.Targets = map[string]config.Target{"demo": {Platform: "android", Device: serial, App: nativeDemoPkg}}
	e.cfg.AllowedApps = []string{nativeDemoPkg}
	return e
}

func (e *negEnv) file(name string) string {
	return filepath.Join(e.root, "tests", "e2e", "testdata", "negative", name)
}

// run runs one file through the runner API with the demo stopped first.
func (e *negEnv) run(t *testing.T, name string) (runner.TestResult, string) {
	t.Helper()
	e.shell("am", "force-stop", nativeDemoPkg)
	runs := filepath.Join(e.project, "runs")
	res, err := runner.Run(e.ctx, []string{e.file(name)}, runner.Options{
		Config: e.cfg, Opener: target.Android{}, Targets: []string{"demo"}, Timeout: 3 * time.Minute,
		Home: e.home, Lock: e.lock, Log: io.Discard, RunsDir: runs,
	})
	if err != nil {
		t.Fatalf("run %s: %v", name, err)
	}
	if len(res.Tests) != 1 {
		t.Fatalf("run %s: %d tests", name, len(res.Tests))
	}
	return res.Tests[0], filepath.Join(runs, res.RunID)
}

// negTimeToReport is the time from the start of the step with the given id to the end of the attempt: the
// attempt's duration less the steps that ran before it.
func negTimeToReport(tr runner.TestResult, id string) time.Duration {
	a := tr.Attempts[len(tr.Attempts)-1]
	ms := a.DurationMs
	for _, s := range a.Steps {
		if s.ID == id {
			break
		}
		ms -= s.DurationMs
	}
	return time.Duration(ms) * time.Millisecond
}

type negSeed struct {
	name string
	step string
	code string // "" = record whatever an expectable code the runner gives
}

var negSeeds = []negSeed{
	{"removed", "check", "ASSERTION_FAILED"},
	{"one-letter", "check", "ASSERTION_FAILED"},
	{"diacritic-exact", "check", "ASSERTION_FAILED"},
	{"digit-form", "check", "ASSERTION_FAILED"},
	{"hidden", "tap-covered", "PRECONDITION_FAILED"},
	{"slow", "wait-slow", "WAIT_TIMEOUT"},
	{"crash", "wait-after-crash", "PRECONDITION_FAILED"},
	{"wrong-screen", "check", "ASSERTION_FAILED"},
}

func negStep(t *testing.T, tr runner.TestResult, id string) runner.StepResult {
	t.Helper()
	for _, s := range tr.Attempts[len(tr.Attempts)-1].Steps {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("step %q not in the result\n%s", id, parityDump(tr))
	return runner.StepResult{}
}

// TestNegativeAndroid runs every seeded break live (T314): each plain seed must fail at its step with evidence and
// a screenshot, each `expect` twin must pass as an expected failure, the error paths pass, the false-pass guard fails.
func TestNegativeAndroid(t *testing.T) {
	e := newNegEnv(t)

	for _, s := range negSeeds {
		s := s
		t.Run(s.name, func(t *testing.T) {
			tr, runDir := e.run(t, s.name+".fahis.yaml")
			if tr.Result != runner.Failed {
				t.Fatalf("result %s, want failed (a false pass)\n%s", tr.Result, parityDump(tr))
			}
			st := negStep(t, tr, s.step)
			if st.Status != runner.StepFailed {
				t.Fatalf("step %s is %s, want failed\n%s", s.step, st.Status, parityDump(tr))
			}
			if s.code != "" && st.ErrorCode != s.code {
				t.Fatalf("step %s code %s, want %s\n%s", s.step, st.ErrorCode, s.code, parityDump(tr))
			}
			if st.Expected == "" || st.Actual == "" {
				t.Fatalf("step %s evidence: expected %q actual %q\n%s", s.step, st.Expected, st.Actual, parityDump(tr))
			}
			var shots []runner.Artifact
			for _, a := range tr.Artifacts {
				if a.Kind == "failure_screenshot" {
					shots = append(shots, a)
				}
			}
			if len(shots) != 1 {
				t.Fatalf("%d failure_screenshot artifacts, want 1\n%s", len(shots), parityDump(tr))
			}
			png, err := os.ReadFile(filepath.Join(runDir, filepath.FromSlash(shots[0].Path)))
			if err != nil {
				t.Fatalf("screenshot file: %v", err)
			}
			if !bytes.HasPrefix(png, []byte("\x89PNG\r\n\x1a\n")) {
				t.Fatalf("%s is not a PNG", shots[0].Path)
			}
			t.Logf("seed %s: step %s code %s; time to report %s; screenshot %s (%d bytes)\n  expected: %s\n  actual: %s\n  detail: %s",
				s.name, st.ID, st.ErrorCode, negTimeToReport(tr, st.ID).Round(time.Millisecond), shots[0].Path, len(png), st.Expected, st.Actual, st.Detail)

			if s.name == "hidden" && !strings.Contains(st.Message, "covered") {
				t.Errorf("the hidden step message lacks \"covered\": %q", st.Message)
			}
			if s.name == "crash" && st.DurationMs >= 8000 {
				t.Errorf("the crash step took %d ms, want < 8000 (its timeout is 30000)", st.DurationMs)
			}

			// The same break declared with `expect` passes as an expected failure at the same step.
			xr, _ := e.run(t, s.name+".expect.fahis.yaml")
			if xr.Result != runner.Passed || xr.Expectation == nil || !xr.Expectation.Matched || xr.Expectation.ActualStep != s.step {
				t.Fatalf("expect twin: result %s, want passed as an expected failure at %s\n%s", xr.Result, s.step, parityDump(xr))
			}
			t.Logf("seed %s expect twin: matched, actual step %s code %s", s.name, xr.Expectation.ActualStep, xr.Expectation.ActualCode)
		})
	}

	for _, f := range []string{"error-empty-email", "error-wrong-password", "greeting-ar", "exposed"} {
		f := f
		t.Run(f, func(t *testing.T) {
			tr, _ := e.run(t, f+".fahis.yaml")
			if tr.Result != runner.Passed {
				t.Fatalf("result %s, want passed\n%s", tr.Result, parityDump(tr))
			}
		})
	}

	t.Run("false-pass", func(t *testing.T) {
		tr, _ := e.run(t, "false-pass.expect.fahis.yaml")
		if tr.Result != runner.Failed {
			t.Fatalf("result %s, want failed\n%s", tr.Result, parityDump(tr))
		}
		if st := negStep(t, tr, "expect"); !strings.Contains(st.Message, "false-pass guard") {
			t.Fatalf("expect step message %q lacks \"false-pass guard\"\n%s", st.Message, parityDump(tr))
		}
	})
}

// TestNegativeSuiteAndroid runs the CLI once over a crash, a timeout, an expected failure and an error path: the
// run carries on after each failure and leaves the device usable (T314).
func TestNegativeSuiteAndroid(t *testing.T) {
	e := newNegEnv(t)
	e.shell("am", "force-stop", nativeDemoPkg)

	bin := filepath.Join(t.TempDir(), "fahis")
	build := exec.CommandContext(e.ctx, "go", "build", "-o", bin, "./cmd/fahis")
	build.Dir = e.root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build fahis: %v\n%s", err, out)
	}
	raw, err := json.MarshalIndent(e.cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(t.TempDir(), "fahis.config.json")
	if err := os.WriteFile(cfgPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	// fahis run sorts its files, so the results come back in this (alphabetical) order.
	files := []string{"crash.fahis.yaml", "error-wrong-password.fahis.yaml", "one-letter.expect.fahis.yaml", "slow.fahis.yaml"}
	args := []string{"run"}
	for _, f := range files {
		args = append(args, e.file(f))
	}
	out := t.TempDir()
	args = append(args, "--config", cfgPath, "--target", "demo", "--report", "json", "--output", out)
	cmd := exec.CommandContext(e.ctx, bin, args...)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Env = append(os.Environ(), "FAHIS_HOME="+e.home)
	start := time.Now()
	runErr := cmd.Run()
	wall := time.Since(start)
	t.Logf("fahis run: wall %s\n%s", wall.Round(time.Millisecond), stdout.String())

	code := 0
	if ee, ok := runErr.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if runErr != nil {
		t.Fatalf("fahis run: %v", runErr)
	}
	if code != 1 {
		t.Errorf("exit code %d, want 1", code)
	}
	if wall >= 90*time.Second {
		t.Errorf("wall time %s, want < 90s", wall)
	}

	found, _ := filepath.Glob(filepath.Join(out, "*", "run.json"))
	if len(found) != 1 {
		t.Fatalf("expected one run.json under %s, found %v", out, found)
	}
	data, err := os.ReadFile(found[0])
	if err != nil {
		t.Fatal(err)
	}
	var run runner.RunResult
	if err := json.Unmarshal(data, &run); err != nil {
		t.Fatalf("run.json: %v", err)
	}
	want := []runner.Result{runner.Failed, runner.Passed, runner.Passed, runner.Failed}
	if len(run.Tests) != len(files) {
		t.Fatalf("%d results, want %d", len(run.Tests), len(files))
	}
	for i, tr := range run.Tests {
		if filepath.Base(tr.Path) != files[i] || tr.Result != want[i] {
			t.Errorf("result %d: %s %s, want %s %s", i, filepath.Base(tr.Path), tr.Result, files[i], want[i])
		}
	}

	// The crash test's report names expected, actual and the screenshot (T313's printRun).
	text := stdout.String()
	crashAt := strings.Index(text, "crash.fahis.yaml")
	slowAt := strings.Index(text, "error-wrong-password.fahis.yaml")
	if crashAt < 0 || slowAt < crashAt {
		t.Fatalf("stdout has no crash section before the next test")
	}
	section := text[crashAt:slowAt]
	for _, w := range []string{"expected:", "actual:", "screenshot:"} {
		if !strings.Contains(section, w) {
			t.Errorf("the crash section of stdout lacks %q:\n%s", w, section)
		}
	}
}
