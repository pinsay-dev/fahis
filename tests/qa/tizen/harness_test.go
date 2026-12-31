//go:build !windows

// Package qatizen holds qa's acceptance tests for "Fahis — Samsung Tizen TV support", Phase 1a: the browser
// DevTools-port target in `fahis run` and MCP (work folder 2026-12-20-fahis-tizen, SPEC AC 2–13, 16, 16a; contract in
// PLAN.md § Phase 1a). Every test drives the built fahis binary as a user does (black box): `fahis validate`,
// `fahis run`, `fahis mcp` over stdio, `fahis doctor`, `fahis target add`, `fahis app`.
//
// Two kinds of DevTools endpoint:
//   - qa's own fake (fakedevtools_test.go): /json/version and /json/list on a loopback httptest server, for
//     everything decided before a WebSocket opens (page selection, loopback rules, errors, doctor). It needs no
//     browser, so these tests always run.
//   - headless Chrome started by the test from FAHIS_CHROME (chrome_test.go), showing examples/demo-web served by
//     the test on loopback under /FahisDemo0/. Without FAHIS_CHROME those tests skip. Chrome is the only browser
//     these tests start (never a Chromium 63 binary: that one runs only in the lead's container, AC 18).
//
// PATH holds only qa's fake sdb and tizen, which record every call and fail: a browser target must never run them
// (AC 3). Unix only: the fakes are shell scripts and Chrome is stopped through its process group.
package qatizen

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// tizenApp is a Tizen app id (<10-char package>.<name>); its package FahisDemo0 is the default page matcher.
const tizenApp = "FahisDemo0.demoweb"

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

// repoRoot is the checkout this file lives in.
func repoRoot() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

// fahisBin returns FAHIS_QA_FAHIS_BIN when set, else ./cmd/fahis built once per test binary.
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
		dir, err := os.MkdirTemp("", "fahis-qa-tizen-bin")
		if err != nil {
			binErr = err
			return
		}
		binDir = dir
		binPath = filepath.Join(dir, "fahis")
		cmd := exec.Command("go", "build", "-o", binPath, "./cmd/fahis")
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

// write writes body to dir/name (creating folders) and returns the path.
func write(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// tvTarget is the target "tv": platform tizen, app tizenApp, the given DevTools endpoint. extra adds members; a nil
// value deletes one.
func tvTarget(devtools string, extra map[string]any) map[string]any {
	tv := map[string]any{"platform": "tizen", "app": tizenApp, "devtools": devtools}
	for k, v := range extra {
		if v == nil {
			delete(tv, k)
			continue
		}
		tv[k] = v
	}
	return tv
}

// project writes fahis.config.json with the given targets, allowedApps [tizenApp] and top-level extras (nil
// deletes), plus files. It returns the project folder.
func project(t *testing.T, targets map[string]any, top map[string]any, files map[string]string) string {
	t.Helper()
	// The real path: on macOS t.TempDir() is under /var, a symlink to /private/var, and Fahis's artifact writer
	// refuses to publish through a symlinked component.
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writeConfig(t, dir, targets, top)
	for name, body := range files {
		write(t, dir, name, body)
	}
	return dir
}

// writeConfig (re)writes dir/fahis.config.json.
func writeConfig(t *testing.T, dir string, targets map[string]any, top map[string]any) {
	t.Helper()
	cfg := map[string]any{
		"schemaVersion": 1,
		"targets":       targets,
		"allowedApps":   []string{tizenApp},
	}
	for k, v := range top {
		if v == nil {
			delete(cfg, k)
			continue
		}
		cfg[k] = v
	}
	raw, _ := json.MarshalIndent(cfg, "", "  ")
	write(t, dir, "fahis.config.json", string(raw))
}

// fakeTools is a folder holding qa's fake sdb and tizen: each appends its name and arguments to calls.log there and
// exits 1. It is the whole PATH of every fahis process (AC 3: a browser target never runs them).
type fakeTools struct{ Dir string }

func newFakeTools(t *testing.T) fakeTools {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"sdb", "tizen"} {
		script := "#!/bin/sh\nprintf '%s %s\\n' '" + name + "' \"$*\" >> '" + filepath.Join(dir, "calls.log") + "'\necho 'qa fake " + name + ": refusing' >&2\nexit 1\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return fakeTools{Dir: dir}
}

// Calls returns every recorded sdb / tizen call ("" when none: only a missing calls.log means no tool ran).
func (f fakeTools) Calls(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(f.Dir, "calls.log"))
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	if err != nil {
		t.Fatalf("read calls.log: %v", err)
	}
	return string(b)
}

// result is one fahis invocation.
type result struct {
	Out  string // stdout + stderr
	Code int
	Dir  string
	Took time.Duration
}

// baseEnv is the whole environment of a fahis process: nothing inherited (no proxy, SDK or real sdb leaks in).
// PATH is the fake-tools folder; output is English.
func baseEnv(t *testing.T, home string, tools fakeTools) []string {
	t.Helper()
	return []string{
		"PATH=" + tools.Dir,
		"HOME=" + t.TempDir(),
		"TMPDIR=" + os.TempDir(),
		"FAHIS_HOME=" + home,
		"FAHIS_LANG=en",
		"NO_COLOR=1",
	}
}

// fahisEnv runs the binary in dir with exactly env and returns its result. timeout bounds the run.
func fahisEnv(t *testing.T, dir string, env []string, timeout time.Duration, args ...string) result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, fahisBin(t), append([]string{"--lang", "en"}, args...)...)
	cmd.Dir = dir
	cmd.Env = env
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	start := time.Now()
	err := cmd.Run()
	r := result{Out: out.String(), Dir: dir, Took: time.Since(start)}
	var ee *exec.ExitError
	switch {
	case ctx.Err() != nil:
		t.Fatalf("fahis %v: no exit within %s\n%s", args, timeout, r.Out)
	case errors.As(err, &ee):
		r.Code = ee.ExitCode()
	case err != nil:
		t.Fatalf("fahis %v: %v", args, err)
	}
	return r
}

// fahis runs the binary in dir with a fresh FAHIS_HOME and fresh fake tools; it returns the result and the tools.
func fahis(t *testing.T, dir string, args ...string) (result, fakeTools) {
	t.Helper()
	tools := newFakeTools(t)
	return fahisEnv(t, dir, baseEnv(t, t.TempDir(), tools), 3*time.Minute, args...), tools
}

// head is a Tizen YAML test header for tizenApp. Short waits: a test page answers in milliseconds.
func head(name string) string {
	return "schemaVersion: 1\nname: " + name + "\nstatus: validated\nplatforms: [tizen]\napp:\n  tizen: " + tizenApp + "\n" +
		"setup:\n  reset: none\n" +
		"defaults:\n  waitTimeoutMs: 5000\n  pollMs: 100\n  actionTimeoutMs: 5000\n"
}

// yamlTest is head(name) plus "steps:\n" plus the given step lines (each already indented by two spaces).
func yamlTest(name string, steps ...string) string {
	return head(name) + "steps:\n" + strings.Join(steps, "")
}

// Step builders (YAML, two-space indented list items).

func stepDpad(id, key string, repeat int) string {
	if repeat > 1 {
		return fmt.Sprintf("  - id: %s\n    press_dpad: {key: %s, repeat: %d}\n", id, key, repeat)
	}
	return fmt.Sprintf("  - id: %s\n    press_dpad: {key: %s}\n", id, key)
}

func stepKey(id, key string, repeat int) string {
	if repeat > 1 {
		return fmt.Sprintf("  - id: %s\n    press_key: {key: %s, repeat: %d}\n", id, key, repeat)
	}
	return fmt.Sprintf("  - id: %s\n    press_key: {key: %s}\n", id, key)
}

func stepWaitFocused(id, rid string) string {
	return fmt.Sprintf("  - id: %s\n    wait:\n      predicate: {kind: focused, selector: {resourceId: %s}}\n", id, rid)
}

func stepAssertFocused(id, rid string) string {
	return fmt.Sprintf("  - id: %s\n    assert:\n      predicate: {kind: focused, selector: {resourceId: %s}}\n", id, rid)
}

// stepAssertText asserts the exact text of resource id rid (match exact: no Arabic folding).
func stepAssertText(id, rid, expected string) string {
	return fmt.Sprintf("  - id: %s\n    assert:\n      predicate: {kind: text, selector: {resourceId: %s}, expected: %s, match: exact}\n", id, rid, quote(expected))
}

// stepWaitText waits for the exact text of resource id rid.
func stepWaitText(id, rid, expected string) string {
	return fmt.Sprintf("  - id: %s\n    wait:\n      predicate: {kind: text, selector: {resourceId: %s}, expected: %s, match: exact}\n", id, rid, quote(expected))
}

// quote is a YAML double-quoted scalar (JSON string syntax is valid YAML).
func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// runRecord reads the newest run.json under dir/.fahis/runs/<id>/run.json and returns it and its folder.
func runRecord(t *testing.T, dir string) (map[string]any, string) {
	t.Helper()
	matches, _ := filepath.Glob(filepath.Join(dir, ".fahis", "runs", "*", "run.json"))
	if len(matches) == 0 {
		t.Fatalf("no run.json under %s/.fahis/runs", dir)
	}
	var newest string
	var mt time.Time
	for _, m := range matches {
		if st, err := os.Stat(m); err == nil && st.ModTime().After(mt) {
			newest, mt = m, st.ModTime()
		}
	}
	raw, err := os.ReadFile(newest)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("run.json: %v", err)
	}
	return m, filepath.Dir(newest)
}

// stepsOf returns every step of every attempt of every test in run.json.
func stepsOf(t *testing.T, rec map[string]any) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, tc := range testsOf(t, rec) {
		as, _ := tc["attempts"].([]any)
		for _, a := range as {
			am, _ := a.(map[string]any)
			ss, _ := am["steps"].([]any)
			for _, st := range ss {
				if m, ok := st.(map[string]any); ok {
					out = append(out, m)
				}
			}
		}
	}
	return out
}

// artifactsOf returns every test's artifacts in run.json.
func artifactsOf(t *testing.T, rec map[string]any) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, tc := range testsOf(t, rec) {
		as, _ := tc["artifacts"].([]any)
		for _, a := range as {
			if m, ok := a.(map[string]any); ok {
				out = append(out, m)
			}
		}
	}
	return out
}

// testsOf returns run.json's tests array.
func testsOf(t *testing.T, rec map[string]any) []map[string]any {
	t.Helper()
	arr, _ := rec["tests"].([]any)
	var out []map[string]any
	for _, a := range arr {
		if m, ok := a.(map[string]any); ok {
			out = append(out, m)
		}
	}
	if len(out) == 0 {
		raw, _ := json.Marshal(rec)
		t.Fatalf("run.json has no tests: %s", raw)
	}
	return out
}

// str walks m along keys and returns the string there ("" when absent).
func str(m map[string]any, keys ...string) string {
	var cur any = m
	for _, k := range keys {
		mm, ok := cur.(map[string]any)
		if !ok {
			return ""
		}
		cur = mm[k]
	}
	switch v := cur.(type) {
	case string:
		return v
	case nil:
		return ""
	default:
		return fmt.Sprint(v)
	}
}

// asJSON renders v as compact JSON.
func asJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// filesContaining returns the files under dir whose bytes contain s. A walk or read error fails the test.
func filesContaining(t *testing.T, dir, s string) []string {
	t.Helper()
	var hits []string
	if err := filepath.WalkDir(dir, func(p string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if bytes.Contains(b, []byte(s)) {
			hits = append(hits, p)
		}
		return nil
	}); err != nil {
		t.Fatalf("walk %s: %v", dir, err)
	}
	return hits
}

// mustRun runs the YAML file name in dir against target tv and fails unless it exits 0.
func mustRun(t *testing.T, dir, name string, env []string) result {
	t.Helper()
	r := fahisEnv(t, dir, env, 3*time.Minute, "run", name, "--target", "tv", "--report", "json")
	if r.Code != 0 {
		t.Fatalf("fahis run %s: exit %d\n%s", name, r.Code, r.Out)
	}
	return r
}

// mustFail runs the YAML file name and fails unless it exits with code and the output holds every want.
func mustFail(t *testing.T, dir, name string, env []string, code int, want ...string) result {
	t.Helper()
	r := fahisEnv(t, dir, env, 3*time.Minute, "run", name, "--target", "tv", "--report", "json")
	if r.Code != code {
		t.Errorf("fahis run %s: exit %d, want %d\n%s", name, r.Code, code, r.Out)
	}
	for _, w := range want {
		if !strings.Contains(r.Out, w) {
			t.Errorf("fahis run %s: output lacks %q\n%s", name, w, r.Out)
		}
	}
	return r
}
