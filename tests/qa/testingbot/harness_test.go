// Package qatestingbot holds qa's acceptance tests for "Fahis on TestingBot" (work folder
// 2026-12-08-fahis-testingbot, SPEC AC1–AC25). Every test drives the built fahis binary against qa's own fake
// TestingBot (fakecloud_test.go: hub + REST API on loopback), so the whole package runs offline, needs no Android
// SDK, adb or device, and joins `go test ./...`. It imports nothing from internal/testingbot: it checks the binary
// against the SPEC, not the builders' fake against itself. Live real-device proof is T10 (lead), not here.
package qatestingbot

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
)

const appID = "dev.pinsay.fahis.demo.nativeapp"

// The credentials the fake accepts. Distinctive strings, so a leak anywhere is found by a plain substring search.
const (
	qaKey    = "qa-tb-key-7f3a91c2"
	qaSecret = "qa-tb-secret-c0ffee5ec2e7"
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
		dir, err := os.MkdirTemp("", "fahis-qa-testingbot-bin")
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

// tbTarget is the "testingbot" object of the target "tb", pointing at the fake on loopback (http to loopback is
// allowed by AC4). extra overrides or adds members; a nil value deletes one.
func tbTarget(c *fakeCloud, extra map[string]any) map[string]any {
	tb := map[string]any{
		"appUrl":  "tb://qa-app",
		"device":  "Galaxy S2*",
		"version": "13*",
		"hubUrl":  c.HubURL(),
		"apiUrl":  c.APIURL(),
	}
	for k, v := range extra {
		if v == nil {
			delete(tb, k)
			continue
		}
		tb[k] = v
	}
	return tb
}

// project writes fahis.config.json with target "tb" = {platform android, app, testingbot: tb} plus top-level
// extras, and the given files. targetExtra adds members to the target itself (beside "testingbot").
func project(t *testing.T, tb map[string]any, targetExtra, top map[string]any, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	target := map[string]any{"platform": "android", "app": appID}
	if tb != nil {
		target["testingbot"] = tb
	}
	for k, v := range targetExtra {
		target[k] = v
	}
	cfg := map[string]any{
		"schemaVersion": 1,
		"targets":       map[string]any{"tb": target},
		"allowedApps":   []string{appID},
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
	for name, body := range files {
		write(t, dir, name, body)
	}
	return dir
}

// result is one fahis invocation.
type result struct {
	Out  string // stdout + stderr
	Code int
	Home string // FAHIS_HOME
	Dir  string
	Took time.Duration
}

// env is the whole environment of a fahis process: nothing is inherited, so no developer credential, proxy, SDK or
// adb can leak in. PATH is an empty folder (no adb, no emulator, no java, no appium: AC9).
func baseEnv(t *testing.T, home string, creds bool) []string {
	t.Helper()
	empty := t.TempDir()
	env := []string{
		"PATH=" + empty,
		"HOME=" + t.TempDir(),
		"TMPDIR=" + os.TempDir(),
		"FAHIS_HOME=" + home,
		"FAHIS_LANG=en",
		"NO_COLOR=1",
	}
	if runtime.GOOS == "windows" {
		env = append(env, "SystemRoot="+os.Getenv("SystemRoot"), "USERPROFILE="+t.TempDir())
	}
	if creds {
		env = append(env, "TESTINGBOT_KEY="+qaKey, "TESTINGBOT_SECRET="+qaSecret)
	}
	return env
}

// fahisEnv runs the binary in dir with exactly env (see baseEnv) and returns its result. Timeout bounds the run.
func fahisEnv(t *testing.T, dir string, env []string, timeout time.Duration, args ...string) result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, fahisBin(t), args...)
	cmd.Dir = dir
	cmd.Env = env
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	start := time.Now()
	err := cmd.Run()
	settleClouds()
	r := result{Out: out.String(), Dir: dir, Took: time.Since(start)}
	for _, e := range env {
		if v, ok := strings.CutPrefix(e, "FAHIS_HOME="); ok {
			r.Home = v
		}
	}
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

// fahis runs the binary with credentials set and a fresh FAHIS_HOME.
func fahis(t *testing.T, dir string, args ...string) result {
	t.Helper()
	return fahisEnv(t, dir, baseEnv(t, t.TempDir(), true), 3*time.Minute, args...)
}

// noSecrets fails when the key or the secret appears in s or in any file under the given folders.
func noSecrets(t *testing.T, what, s string, dirs ...string) {
	t.Helper()
	for _, v := range []string{qaKey, qaSecret} {
		if strings.Contains(s, v) {
			t.Errorf("%s contains a TestingBot credential", what)
		}
	}
	for _, d := range dirs {
		_ = filepath.WalkDir(d, func(p string, e os.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return nil
			}
			for _, v := range []string{qaKey, qaSecret} {
				if bytes.Contains(b, []byte(v)) {
					t.Errorf("%s: file %s contains a TestingBot credential", what, p)
				}
			}
			return nil
		})
	}
}

// head is a test file header for the demo app on Android.
func head(name string) string {
	return "schemaVersion: 1\nname: " + name + "\nstatus: validated\nplatforms: [android]\napp:\n  android: " + appID + "\n" +
		"setup:\n  reset: none\n" +
		"defaults:\n  waitTimeoutMs: 3000\n  pollMs: 100\n  actionTimeoutMs: 3000\n"
}

// loginTest fills the user field with text, taps login and asserts the greeting the fake app shows.
func loginTest(name, text string) string {
	return head(name) + "steps:\n" +
		"  - id: fill-user\n    fill:\n      target: {selector: {resourceId: \"" + rid("user") + "\"}}\n      text: \"" + text + "\"\n      replace: true\n" +
		"  - id: login\n    tap:\n      target: {selector: {resourceId: \"" + rid("login") + "\"}}\n" +
		"  - id: greeted\n    assert:\n      predicate:\n        kind: text\n        selector: {resourceId: \"" + rid("echo") + "\"}\n        expected: \"أهلا " + text + "\"\n"
}

// runRecord reads the run.json the run wrote under dir/.fahis/runs/<id>/run.json (the newest one).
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

// tests returns run.json's tests array.
func tests(t *testing.T, rec map[string]any) []map[string]any {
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

// waitFor polls cond every 50 ms until it holds or d passes.
func waitFor(d time.Duration, cond func() bool) bool {
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		if cond() {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return cond()
}
