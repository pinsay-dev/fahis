// Package ecr holds qa's device-free acceptance tests for 2026-12-15-fahis-mobile-agent-testers (SPEC AC1–AC8 and
// AC12, Workstream A): an Explore-Compile-Replay trace compiled by `fahis ecr compile` and refused, checked, or
// replayed by `fahis ecr replay` against a target no device answers. They drive the built `fahis` binary the way a
// user (or mobile-agent-testers' scripts) does, never a device, so they run in `go test ./...` on every OS.
// The replay outcomes on a scripted device (pass, known bug, fixed, fail) are in ./outcome. Live Android and iOS
// replays (AC9, AC10) are on the check list in the work folder's QA-PLAN.md.
//
// Test titles: `mobile-agent-testers AC<n> — <criterion>`. Contract: PLAN.md D4–D7 of the work folder.
package ecr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

// secretValue is the throwaway password in the upstream params files; it must never appear in Fahis output.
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

// repoRoot is the repository root (three levels above this file).
func repoRoot() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

// fahisBin returns the fahis binary: FAHIS_QA_FAHIS_BIN when set, else ./cmd/fahis built once per test binary.
func fahisBin(t *testing.T) string {
	t.Helper()
	binOnce.Do(func() {
		if p := os.Getenv("FAHIS_QA_FAHIS_BIN"); p != "" {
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
		dir, err := os.MkdirTemp("", "fahis-qa-ecr-bin")
		if err != nil {
			binErr = err
			return
		}
		binDir = dir
		binPath = filepath.Join(dir, "fahis")
		if runtime.GOOS == "windows" {
			binPath += ".exe"
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "go", "build", "-o", binPath, "./cmd/fahis")
		cmd.Dir = repoRoot()
		if out, err := cmd.CombinedOutput(); err != nil {
			binErr = fmt.Errorf("go build ./cmd/fahis: %s", out)
		}
	})
	if binErr != nil {
		t.Fatalf("fahis binary: %v", binErr)
	}
	return binPath
}

// result is one fahis invocation.
type result struct {
	stdout, stderr string
	code           int
}

func (r result) all() string { return r.stdout + r.stderr }

func (r result) String() string {
	return fmt.Sprintf("exit %d\n--- stdout\n%s--- stderr\n%s", r.code, r.stdout, r.stderr)
}

// cleanEnv is a minimal environment with no model, API or cloud keys (SPEC AC8), an empty FAHIS_HOME, no Android
// SDK and an empty PATH, so Fahis cannot find a host adb (PATH, ANDROID_*, the OS default SDK under the home or
// LOCALAPPDATA) or reach a real device; plus extra ("NAME=value").
func cleanEnv(t *testing.T, extra ...string) []string {
	t.Helper()
	env := []string{
		"PATH=" + t.TempDir(),
		"HOME=" + t.TempDir(),
		"TMPDIR=" + os.TempDir(),
		"FAHIS_HOME=" + t.TempDir(),
		"ANDROID_HOME=" + t.TempDir(),
		"ANDROID_SDK_ROOT=",
		"LANG=C.UTF-8",
		// Fahis prints Arabic unless told otherwise (flag > FAHIS_LANG > config > ar); messages are checked in English.
		"FAHIS_LANG=en",
	}
	if runtime.GOOS == "windows" {
		for _, k := range []string{"SystemRoot", "TEMP", "TMP"} {
			env = append(env, k+"="+os.Getenv(k))
		}
		// The user home and app-data folders are empty ones: no SDK under %LOCALAPPDATA%\Android\Sdk.
		for _, k := range []string{"USERPROFILE", "LOCALAPPDATA", "APPDATA"} {
			env = append(env, k+"="+t.TempDir())
		}
	}
	return append(env, extra...)
}

// fahis runs the binary in dir with cleanEnv(extraEnv) and returns what it printed and its exit code.
func fahisIn(t *testing.T, dir string, extraEnv []string, args ...string) result {
	t.Helper()
	bin := fahisBin(t) // built (or found) before this invocation's own timeout starts
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = cleanEnv(t, extraEnv...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	code := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("fahis %v: %v", args, err)
	}
	return result{out.String(), errb.String(), code}
}

func fahis(t *testing.T, dir string, args ...string) result {
	t.Helper()
	return fahisIn(t, dir, nil, args...)
}

// upstream returns the path of a fixture in testdata/upstream (see its NOTICE.md).
func upstream(name string) string {
	return filepath.Join(repoRoot(), "tests", "qa", "ecr", "testdata", "upstream", name)
}

// upstreamWithOracles are the upstream traces that check something and use only what Fahis replays faithfully.
// ecr-anna-renames-an-item-mobile is refused (a long press at an offset, AC6).
var upstreamWithOracles = []string{
	"mat-tiny-todo-first-task.trace.json",
	"mat-tiny-todo-one-tasks.trace.json",
	"ecr-tiny-todo-first-task.trace.json",
	"ecr-anna-first-item-mobile.trace.json",
}

// write writes body to dir/name (creating folders) and returns the path.
func write(t *testing.T, dir, name string, body []byte) string {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, body, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func read(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// files lists every regular file under dir (relative, slash-separated, sorted). A dir that does not exist has no
// files (a refusal writes no output folder); any other walk error fails the test, so a scan never passes on a
// partial listing.
func files(t *testing.T, dir string) []string {
	t.Helper()
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	var out []string
	err := filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatalf("listing %s: %v", dir, err)
	}
	sort.Strings(out)
	return out
}

// ---------------------------------------------------------------------------------------------------------------
// Traces written inline (ecr.trace/0, PLAN D4).

type obj = map[string]any

// tr builds a trace: persona anna (en-GB, android unless locale/platform given), the steps in order.
type tr struct {
	id         string
	locale     string
	platform   string // persona.context.platform; "" = none (compiled for both platforms)
	params     []obj
	invariants []obj
	steps      []obj
}

func (x tr) json(t *testing.T) []byte {
	t.Helper()
	persona := obj{"id": "anna", "profile": "Retired teacher.", "goal": "Add a task."}
	if x.locale != "" {
		persona["locale"] = x.locale
	}
	if x.platform != "" {
		persona["context"] = obj{"platform": x.platform}
	}
	id := x.id
	if id == "" {
		id = "qa-trace"
	}
	m := obj{"schema": "ecr.trace/0", "id": id, "adapter": obj{"id": "mobile-maestro"}, "persona": persona, "steps": x.steps,
		"provenance": obj{"exploredAt": "2026-12-15T10:00:00.000Z", "agent": "written by hand (qa)"}}
	if x.params != nil {
		m["params"] = x.params
	}
	if x.invariants != nil {
		m["invariants"] = x.invariants
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func step(id string, action obj, checkpoints ...obj) obj {
	s := obj{"id": id, "action": action}
	if checkpoints != nil {
		s["checkpoints"] = checkpoints
	}
	return s
}

func launch(appID string) obj { return obj{"kind": "launchApp", "appId": appID} }
func tapText(s string) obj    { return obj{"kind": "tapOn", "target": obj{"text": s}} }
func tapID(s string) obj      { return obj{"kind": "tapOn", "target": obj{"id": s}} }
func input(s string) obj      { return obj{"kind": "inputText", "text": s} }
func key(k string) obj        { return obj{"kind": "pressKey", "key": k} }

func visible(id, txt string) obj {
	return obj{"id": id, "check": obj{"kind": "visible", "target": obj{"text": txt}}}
}

// small is a minimal trace that compiles: launch, tap, input, one checkpoint.
func small() tr {
	return tr{platform: "android", steps: []obj{
		step("open", launch("com.example.tinytodo"), visible("home-shown", "Tasks")),
		step("field", tapText("New task")),
		step("type", input("Buy milk")),
	}}
}

// ---------------------------------------------------------------------------------------------------------------
// Compiled output (PLAN D5, D6).

// mapFile is <name>.fahis.map.json (PLAN D5).
type mapFile struct {
	Schema    string `json:"schema"`
	Trace     string `json:"trace"`
	TraceHash string `json:"traceHash"`
	Target    string `json:"target"`
	Path      string `json:"path"`
	SourceMap []struct {
		StepID    string `json:"stepId"`
		StartLine int    `json:"startLine"`
		EndLine   int    `json:"endLine"`
	} `json:"sourceMap"`
	Steps       []mapStep `json:"steps"`
	Diagnostics []struct {
		StepID  string `json:"stepId"`
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"diagnostics"`
}

// compiled is one compiled trace read back from disk.
type compiled struct {
	yamlPath string
	yaml     []byte
	m        mapFile
	doc      map[string]any   // the YAML parsed
	steps    []map[string]any // doc["steps"]
}

// reCompiledLine is the text output of `fahis ecr compile` per trace (PLAN D6).
var reCompiledLine = regexp.MustCompile(`(?m)^compiled (\S+) -> (.+) \((\d+) steps, (\d+) oracles\)$`)

// compileOK compiles trace into a fresh folder and returns it read back; the command must succeed.
func compileOK(t *testing.T, trace string, args ...string) compiled {
	t.Helper()
	out := t.TempDir()
	r := fahis(t, out, append([]string{"ecr", "compile", trace, "--out", out}, args...)...)
	if r.code != 0 {
		t.Fatalf("fahis ecr compile %s %v: %s", filepath.Base(trace), args, r)
	}
	m := reCompiledLine.FindStringSubmatch(r.stdout)
	if m == nil {
		t.Fatalf("no `compiled <id> -> <path> (<n> steps, <m> oracles)` line:\n%s", r)
	}
	yp := m[2]
	if !filepath.IsAbs(yp) {
		yp = filepath.Join(out, yp)
	}
	return readCompiled(t, yp)
}

func readCompiled(t *testing.T, yamlPath string) compiled {
	t.Helper()
	c := compiled{yamlPath: yamlPath, yaml: read(t, yamlPath)}
	mp := strings.TrimSuffix(yamlPath, ".fahis.yaml") + ".fahis.map.json"
	if err := json.Unmarshal(read(t, mp), &c.m); err != nil {
		t.Fatalf("%s: %v", mp, err)
	}
	if err := yaml.Unmarshal(c.yaml, &c.doc); err != nil {
		t.Fatalf("%s is not YAML: %v\n%s", yamlPath, err, c.yaml)
	}
	raw, _ := c.doc["steps"].([]any)
	for _, s := range raw {
		sm, _ := s.(map[string]any)
		c.steps = append(c.steps, sm)
	}
	return c
}

// stepByID returns the compiled step with that id, or nil.
func (c compiled) stepByID(id string) map[string]any {
	for _, s := range c.steps {
		if s["id"] == id {
			return s
		}
	}
	return nil
}

// mapStep is one entry of the map file's steps.
type mapStep = struct {
	FahisStepID string `json:"fahisStepId"`
	ECRStepID   string `json:"ecrStepId"`
	OracleID    string `json:"oracleId"`
	Kind        string `json:"kind"`
	Observed    string `json:"observed"`
}

// meta returns the map entry of the compiled step with that id.
func (c compiled) meta(fahisStepID string) (mapStep, bool) {
	for _, r := range c.m.Steps {
		if r.FahisStepID == fahisStepID {
			return r, true
		}
	}
	return mapStep{}, false
}

// compiledFor returns the compiled steps of one ECR step by kind (action, checkpoint, invariant), in YAML order:
// it walks the YAML and resolves each step in the map, so a reversed pair in the YAML shows up reversed here.
func (c compiled) compiledFor(ecrStep, kind string) []map[string]any {
	var out []map[string]any
	for _, s := range c.steps {
		id, _ := s["id"].(string)
		if r, ok := c.meta(id); ok && r.ECRStepID == ecrStep && r.Kind == kind {
			out = append(out, s)
		}
	}
	return out
}

// op returns a compiled step's action key (tap, fill, launch, …) and its body.
func op(s map[string]any) (string, map[string]any) {
	for k, v := range s {
		switch k {
		case "id", "description", "platforms", "optional", "skipIfAbsent", "timeoutMs":
			continue
		}
		body, _ := v.(map[string]any)
		return k, body
	}
	return "", nil
}

// dig walks nested maps by keys.
func dig(v any, keys ...string) any {
	for _, k := range keys {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}

// project makes a Fahis project folder with a fahis.config.json whose target "dev" names a device no one answers,
// allowing the apps and secret variables given.
func project(t *testing.T, apps, secretEnv []string) string {
	t.Helper()
	dir := t.TempDir()
	cfg := obj{
		"targets":          obj{"dev": obj{"platform": "android", "device": "emulator-5999", "app": apps[0]}},
		"allowedApps":      apps,
		"allowedSecretEnv": secretEnv,
	}
	raw, _ := json.MarshalIndent(cfg, "", "  ")
	write(t, dir, "fahis.config.json", raw)
	return dir
}

// errorEnvelope is `fahis --json ecr compile`'s output for refused traces: one entry per refused trace
// (PLAN D6: several traces, each compiled or refused).
type errorEnvelope struct {
	OK      bool `json:"ok"`
	Refused []struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Trace   string `json:"trace"`
	} `json:"refused"`
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"-"`
}

// mustRefuse runs `fahis --json ecr compile` on body and checks: exit 2, INVALID_INPUT, the message names every
// want (step id, field, why), and nothing was written.
func mustRefuse(t *testing.T, body []byte, extraArgs []string, want ...string) {
	t.Helper()
	dir := t.TempDir()
	p := write(t, dir, "in/qa.trace.json", body)
	out := filepath.Join(dir, "out")
	r := fahis(t, dir, append([]string{"--json", "ecr", "compile", p, "--out", out}, extraArgs...)...)
	if r.code != 2 {
		t.Fatalf("exit %d, want 2 (refusal): %s\ntrace:\n%s", r.code, r, body)
	}
	var env errorEnvelope
	if err := json.Unmarshal([]byte(strings.TrimSpace(r.stdout)), &env); err != nil {
		t.Fatalf("--json output is not one error envelope: %v\n%s", err, r)
	}
	if len(env.Refused) != 1 {
		t.Fatalf("refused has %d entries, want 1: %s", len(env.Refused), r)
	}
	env.Error.Code, env.Error.Message = env.Refused[0].Code, env.Refused[0].Message
	if env.OK || env.Error.Code != "INVALID_INPUT" {
		t.Errorf("envelope %+v, want ok=false code=INVALID_INPUT", env)
	}
	if m := strings.ToLower(env.Error.Message); strings.Contains(m, "unknown command") || strings.Contains(m, "unknown flag") {
		t.Fatalf("refused by the command line, not by the compiler: %s", env.Error.Message)
	}
	for _, w := range want {
		if !strings.Contains(env.Error.Message, w) {
			t.Errorf("message %q does not contain %q", env.Error.Message, w)
		}
	}
	if fs := files(t, filepath.Join(dir, "out")); len(fs) != 0 {
		t.Errorf("a refused trace wrote %v", fs)
	}
}
