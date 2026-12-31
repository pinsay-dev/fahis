// Package outcome holds qa's device-free checks of SPEC AC4, AC5 and AC7 of 2026-12-15-fahis-mobile-agent-testers on
// a scripted Android screen: a trace compiled by the built `fahis ecr compile` runs through the public runner API
// (runner.Run with a scripted target.Opener, as tests/qa/parity does), and the build's own outcome rule
// (ecr.Outcome, PLAN D6 step 4) turns the result into pass, known_bug, fixed or fail. It never touches a device.
// Test titles: `mobile-agent-testers AC<n> — <criterion>`.
package outcome

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/ecr"
	"github.com/pinsay-dev/fahis/internal/reporter"
	"github.com/pinsay-dev/fahis/internal/runner"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/target"
)

const secretValue = "only-for-this-test"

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

func repoRoot() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", "..", ".."))
}

// fahisBin returns the fahis binary: FAHIS_QA_FAHIS_BIN, else ./cmd/fahis built once under ctx.
func fahisBin(t *testing.T, ctx context.Context) string {
	t.Helper()
	binOnce.Do(func() {
		if p := os.Getenv("FAHIS_QA_FAHIS_BIN"); p != "" {
			binPath, binErr = filepath.Abs(p)
			return
		}
		dir, err := os.MkdirTemp("", "fahis-qa-ecr-outcome-bin")
		if err != nil {
			binErr = err
			return
		}
		binDir = dir
		binPath = filepath.Join(dir, "fahis")
		if runtime.GOOS == "windows" {
			binPath += ".exe"
		}
		cmd := exec.CommandContext(ctx, "go", "build", "-o", binPath, "./cmd/fahis")
		cmd.Dir = repoRoot()
		if out, err := cmd.CombinedOutput(); err != nil {
			binErr = fmt.Errorf("go build ./cmd/fahis: %w\n%s", err, out)
		}
	})
	if binErr != nil {
		t.Fatalf("fahis binary: %v", binErr)
	}
	return binPath
}

// compile runs `fahis ecr compile` on trace (Android) and returns the YAML path and the map.
func compile(t *testing.T, trace string) (string, *ecr.Map) {
	t.Helper()
	out := t.TempDir()
	// One deadline for the build (first call) and the compile.
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, fahisBin(t, ctx), "ecr", "compile", trace, "--out", out, "--platform", "android")
	cmd.Dir = out
	cmd.Env = append(os.Environ(), "FAHIS_HOME="+t.TempDir())
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fahis ecr compile: %v\n%s", err, b)
	}
	var yml, mp string
	entries, _ := os.ReadDir(out)
	for _, e := range entries {
		switch {
		case strings.HasSuffix(e.Name(), ".fahis.yaml"):
			yml = filepath.Join(out, e.Name())
		case strings.HasSuffix(e.Name(), ".fahis.map.json"):
			mp = filepath.Join(out, e.Name())
		}
	}
	if yml == "" || mp == "" {
		t.Fatalf("compile wrote %v", entries)
	}
	raw, _ := os.ReadFile(mp)
	var m ecr.Map
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("%s: %v", mp, err)
	}
	// Test-only speed-up: a missing element fails after 1.5 s instead of the default 10 s. Only the wait budget
	// changes; the steps, their order and their checks are the compiled ones.
	b, _ := os.ReadFile(yml)
	fast := bytes.Replace(b, []byte("\ndefaults:\n"), []byte("\ndefaults:\n  waitTimeoutMs: 1500\n"), 1)
	if bytes.Equal(fast, b) {
		t.Fatalf("no `defaults:` block in the compiled test:\n%s", b)
	}
	if err := os.WriteFile(yml, fast, 0o644); err != nil {
		t.Fatal(err)
	}
	return yml, &m
}

func readFile(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func upstream(name string) string {
	return filepath.Join(repoRoot(), "tests", "qa", "ecr", "testdata", "upstream", name)
}

// ---------------------------------------------------------------------------------------------------------------
// A scripted Android screen (after tests/qa/parity/fake_test.go): every element is an editable text with the given
// text, one per row.

func bptr(b bool) *bool { return &b }

var onePixelPNG = func() []byte {
	img := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	img.Pix[3] = 255
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}()

type device struct {
	app      string
	texts    []string
	mu       sync.Mutex
	executed []driver.ResolvedAction
}

func caps() driver.Capabilities {
	c := driver.Capabilities{}
	for _, n := range []driver.CapabilityName{driver.CapTree, driver.CapTap, driver.CapLongPress, driver.CapFill,
		driver.CapUnicodeInput, driver.CapPhysicalSwipe, driver.CapAppReset, driver.CapScreenshot, driver.CapKeyPress} {
		c[n] = driver.Supported()
	}
	c[driver.CapLayoutDirection] = driver.Unsupported("scripted screen")
	return c
}

func (d *device) Capabilities(context.Context) (driver.Capabilities, error) { return caps(), nil }

func (d *device) Observe(context.Context, driver.ObserveOptions) (driver.RawObservation, error) {
	var kids []*driver.RawNode
	for i, txt := range d.texts {
		kids = append(kids, &driver.RawNode{Class: "android.widget.EditText", Package: d.app, Text: txt,
			Bounds: driver.Bounds{40, 200 + i*120, 1040, 300 + i*120}, Index: i, Enabled: true, Displayed: bptr(true),
			Clickable: true, Focusable: true, Editable: true})
	}
	root := &driver.RawNode{Class: "android.widget.FrameLayout", Package: d.app, Enabled: true, Displayed: bptr(true),
		Bounds: driver.Bounds{0, 0, 1080, 2400}, Children: kids}
	return driver.RawObservation{Platform: driver.Android, AppID: d.app, Context: driver.ContextNative, Window: "Main",
		Viewport: driver.Viewport{Width: 1080, Height: 2400, Unit: "px"}, Root: root, CapturedAt: time.Now().UTC()}, nil
}

func (d *device) Execute(_ context.Context, ra driver.ResolvedAction) (driver.ActionResult, error) {
	d.mu.Lock()
	d.executed = append(d.executed, ra)
	d.mu.Unlock()
	return driver.ActionResult{Outcome: driver.OutcomeConfirmed, DispatchedAt: time.Now().UTC()}, nil
}

func (d *device) Screenshot(context.Context) (driver.Image, error) {
	return driver.Image{PNG: onePixelPNG}, nil
}
func (d *device) Close(context.Context) error { return nil }

type opener struct{ d *device }

func (o *opener) Open(_ context.Context, opt target.Options) (*target.Opened, error) {
	return &target.Opened{
		Session:      session.New(opt.SessionID, o.d, target.RedactPolicy(opt.Config.Privacy), 0),
		Capabilities: caps(), Platform: driver.Android, AppID: driver.AppID(o.d.app),
		ClearData: func(context.Context) error { return nil },
		Launch:    func(context.Context) error { return nil },
	}, nil
}

// testWriter logs each line to the test and keeps a copy (the run's log, checked for secrets).
type testWriter struct {
	t   *testing.T
	buf *bytes.Buffer
}

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimRight(string(p), "\n"))
	return w.buf.Write(p)
}

// replay runs the compiled test on a screen showing texts, writes the run's JSON report as `fahis ecr replay` does
// (<home>/runs/<runId>) and its log (<home>/run.log), and returns the outcome, the result, the device and home.
func replay(t *testing.T, yml string, m *ecr.Map, app string, texts []string, vars map[string]string) (string, ecr.ReplayResult, *device, string) {
	t.Helper()
	home := t.TempDir()
	cfg := config.Defaults()
	cfg.Targets = map[string]config.Target{"dev": {Platform: "android", Device: "scripted", App: app}}
	cfg.AllowedApps = []string{app}
	cfg.AllowedSecretEnv = []string{"ECR_PARAM_PASSWORD"}
	cfg.ArtifactsDir = filepath.Join(home, "artifacts")
	d := &device{app: app, texts: texts}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var log bytes.Buffer
	res, err := runner.Run(ctx, []string{yml}, runner.Options{Config: cfg, Opener: &opener{d}, Home: home,
		RunsDir: filepath.Join(home, "runs"), Timeout: time.Minute, Targets: []string{"dev"}, Healing: "off",
		Vars: vars, Log: testWriter{t, &log}})
	if err != nil {
		t.Fatalf("runner.Run: %v", err)
	}
	runDir := filepath.Join(home, "runs", res.RunID)
	if _, err := reporter.Write(runDir, res, []string{"json"}, reporter.RenderOptions{Lang: "en", LoadArtifact: reporter.RunDirLoader(runDir)}); err != nil {
		t.Fatalf("reporter.Write: %v", err)
	}
	if err := os.WriteFile(filepath.Join(home, "run.log"), log.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if len(res.Tests) != 1 {
		t.Fatalf("%d test results, want 1", len(res.Tests))
	}
	outcome, r := ecr.Outcome(m, &res.Tests[0])
	return outcome, r, d, home
}

// tinyTodo is what Tiny Todo shows across its screens (one static screen; the order of steps does not matter here).
func tinyTodo(counter string) []string {
	return []string{"Create your account", "Name", "Email", "Password", "Continue", "4 tasks", "Buy apples",
		"Search", "New task", "Add", "Buy milk", "5 tasks", counter}
}

var tinyVars = map[string]string{"NAME": "Anna", "EMAIL": "anna@example.com"}

func divergence(r ecr.ReplayResult) string {
	if len(r.Divergences) == 0 {
		return ""
	}
	d := r.Divergences[0]
	return strings.TrimSpace(fmt.Sprintf("%s %s %s", d.Type, d.StepID, d.OracleID))
}

func TestQAECROutcome(t *testing.T) {
	t.Setenv("ECR_PARAM_PASSWORD", secretValue)
	oneTasks := upstream("mat-tiny-todo-one-tasks.trace.json")

	t.Run("mobile-agent-testers AC4 — the recorded bug still there is known_bug at its oracle; the steps after it do not run", func(t *testing.T) {
		// The upstream trace plus a sentinel step after `search`, the step whose oracle records the bug: a key press,
		// which no other step of the trace sends.
		var tr map[string]any
		if err := json.Unmarshal(readFile(t, oneTasks), &tr); err != nil {
			t.Fatal(err)
		}
		steps, _ := tr["steps"].([]any)
		if last, _ := steps[len(steps)-1].(map[string]any); last["id"] != "search" {
			t.Fatalf("the upstream trace's last step is %v, want search", last["id"])
		}
		tr["steps"] = append(steps, map[string]any{"id": "after-bug", "action": map[string]any{"kind": "pressKey", "key": "Enter"}})
		raw, err := json.Marshal(tr)
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(t.TempDir(), "tiny-todo-one-tasks.trace.json")
		if err := os.WriteFile(p, raw, 0o644); err != nil {
			t.Fatal(err)
		}
		yml, m := compile(t, p)
		outcome, r, d, home := replay(t, yml, m, "com.example.tinytodo", tinyTodo("1 tasks"), tinyVars)
		if outcome != "known_bug" || divergence(r) != "oracle_failed search counter-singular" {
			t.Errorf("Bug #8 present: %s / %v, want known_bug, oracle_failed step search oracle counter-singular", outcome, r)
		}
		if r.Verdict != "fail" {
			t.Errorf("verdict %q, want fail (ECR: a known bug is a failed replay with the recorded divergence)", r.Verdict)
		}
		typedSecret := false
		for _, a := range d.executed {
			if a.Kind == driver.KindPressKey {
				t.Errorf("the step after the failed oracle ran (%+v)", a)
			}
			if a.Kind == driver.KindFill && strings.Contains(a.Text, secretValue) {
				typedSecret = true
			}
		}
		// AC5: the secret was typed on the device, and no file of the run (report, log, artifacts) holds it.
		if !typedSecret {
			t.Errorf("mobile-agent-testers AC5: the PASSWORD step did not type the secret value")
		}
		var seen []string
		err = filepath.Walk(home, func(p string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(home, p)
			seen = append(seen, filepath.ToSlash(rel))
			if bytes.Contains(b, []byte(secretValue)) {
				t.Errorf("mobile-agent-testers AC5: %s holds the secret value", rel)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("scanning the run's files: %v", err)
		}
		report, log := false, false
		for _, f := range seen {
			report = report || strings.HasPrefix(f, "runs/") && strings.HasSuffix(f, ".json")
			log = log || f == "run.log"
		}
		if !report || !log {
			t.Errorf("the scan saw %v: want the run's JSON report under runs/ and run.log", seen)
		}
	})

	t.Run("mobile-agent-testers AC4 — the recorded bug fixed is fixed, never pass", func(t *testing.T) {
		yml, m := compile(t, oneTasks)
		if outcome, r, _, _ := replay(t, yml, m, "com.example.tinytodo", tinyTodo("1 task"), tinyVars); outcome != "fixed" {
			t.Errorf("Bug #8 fixed: %s / %v, want fixed", outcome, r)
		}
	})

	t.Run("mobile-agent-testers AC4 — a trace with no recorded bug that holds is pass", func(t *testing.T) {
		yml, m := compile(t, upstream("mat-tiny-todo-first-task.trace.json"))
		if outcome, r, _, _ := replay(t, yml, m, "com.example.tinytodo", tinyTodo("1 tasks"), tinyVars); outcome != "pass" || r.Verdict != "pass" {
			t.Errorf("first task: %s / %v, want pass", outcome, r)
		}
	})

	t.Run("mobile-agent-testers AC4 — a check recorded as held that fails, or a step that cannot act, is fail naming the ECR step, the oracle and the kind", func(t *testing.T) {
		yml, m := compile(t, oneTasks)
		without := func(drop string) []string {
			var out []string
			for _, s := range tinyTodo("1 tasks") {
				if s != drop {
					out = append(out, s)
				}
			}
			return out
		}
		if outcome, r, _, _ := replay(t, yml, m, "com.example.tinytodo", without("4 tasks"), tinyVars); outcome != "fail" || divergence(r) != "oracle_failed continue four-tasks" {
			t.Errorf("4 tasks missing: %s / %v, want fail, oracle_failed step continue oracle four-tasks", outcome, r)
		}
		if outcome, r, _, _ := replay(t, yml, m, "com.example.tinytodo", without("Search"), tinyVars); outcome != "fail" || divergence(r) != "target_not_found search-field" {
			t.Errorf("Search missing: %s / %v, want fail, target_not_found step search-field", outcome, r)
		}
		outcome, r, _, _ := replay(t, yml, m, "com.example.tinytodo", append(tinyTodo("1 tasks"), "Something went wrong"), tinyVars)
		if outcome != "fail" || divergence(r) != "oracle_failed open no-vague-error" {
			t.Errorf("invariant broken: %s / %v, want fail, oracle_failed step open oracle no-vague-error", outcome, r)
		}
		for _, d := range r.Divergences {
			if strings.Contains(d.Message, "Something went wrong") {
				t.Errorf("a divergence message holds app text: %q", d.Message)
			}
		}
	})

	t.Run("mobile-agent-testers AC7 — Arabic text is typed and matched as written", func(t *testing.T) {
		tr := map[string]any{
			"schema": "ecr.trace/0", "id": "ar-login", "adapter": map[string]any{"id": "mobile-maestro"},
			"persona": map[string]any{"id": "layla", "profile": "طالبة.", "goal": "تسجيل الدخول", "locale": "ar-SA", "context": map[string]any{"platform": "android"}},
			"steps": []any{
				map[string]any{"id": "open", "action": map[string]any{"kind": "launchApp", "appId": "dev.pinsay.fahis.demo.nativeapp"},
					"checkpoints": []any{map[string]any{"id": "login-shown", "check": map[string]any{"kind": "visible", "target": map[string]any{"text": "تسجيل الدخول"}}}}},
				map[string]any{"id": "user-field", "action": map[string]any{"kind": "tapOn", "target": map[string]any{"text": "اسم المستخدم"}}},
				map[string]any{"id": "user", "action": map[string]any{"kind": "inputText", "text": "مُستخدِم تجريبيّ"}},
				map[string]any{"id": "go", "action": map[string]any{"kind": "tapOn", "target": map[string]any{"text": "دخول"}},
					// the screen writes the greeting without tanween: Arabic matching still finds it (match: ar).
					"checkpoints": []any{map[string]any{"id": "welcome", "check": map[string]any{"kind": "visible", "target": map[string]any{"text": "مرحبًا"}}}}},
			},
			"provenance": map[string]any{"exploredAt": "2026-12-15T10:00:00.000Z"},
		}
		raw, _ := json.Marshal(tr)
		p := filepath.Join(t.TempDir(), "ar.trace.json")
		_ = os.WriteFile(p, raw, 0o644)
		yml, m := compile(t, p)
		outcome, r, d, _ := replay(t, yml, m, "dev.pinsay.fahis.demo.nativeapp", []string{"تسجيل الدخول", "اسم المستخدم", "دخول", "مرحبا"}, nil)
		if outcome != "pass" {
			t.Errorf("Arabic trace: %s / %v, want pass", outcome, r)
		}
		var typed []string
		for _, a := range d.executed {
			if a.Kind == driver.KindFill {
				typed = append(typed, a.Text)
			}
		}
		if len(typed) != 1 || typed[0] != "مُستخدِم تجريبيّ" {
			t.Errorf("typed %q, want the Arabic text exactly as in the trace", typed)
		}
	})
}
