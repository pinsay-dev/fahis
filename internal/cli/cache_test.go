package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/reporter"
	"github.com/pinsay-dev/fahis/internal/runner"
)

type cacheEnv struct {
	cfg, artifacts, runs string
}

func newCacheEnv(t *testing.T) cacheEnv {
	t.Helper()
	isolateEnv(t)
	d := t.TempDir()
	e := cacheEnv{artifacts: filepath.Join(d, ".fahis", "artifacts"), runs: filepath.Join(d, ".fahis", "runs")}
	e.cfg = writeConfig(t, fmt.Sprintf(`{"artifactsDir":%q,"baselinesDir":%q}`, e.artifacts, filepath.Join(d, "baselines")))
	return e
}

func (e cacheEnv) write(t *testing.T, path string, age time.Duration) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	mt := time.Now().Add(-age)
	if err := os.Chtimes(path, mt, mt); err != nil {
		t.Fatal(err)
	}
}

func cacheExec(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var so, se bytes.Buffer
	code := Execute(context.Background(), append(args, "--lang", "en"), &so, &se)
	return code, so.String(), se.String()
}

const cacheDay = 24 * time.Hour

func TestCacheListEmpty(t *testing.T) {
	e := newCacheEnv(t)
	code, out, se := cacheExec(t, "cache", "list", "--config", e.cfg)
	if code != 0 || out != "0 entries, 0 bytes; 0 expired (0 bytes) older than 168h0m0s\n" {
		t.Fatalf("code=%d out=%q err=%s", code, out, se)
	}
	code, out, _ = cacheExec(t, "--json", "cache", "list", "--config", e.cfg)
	var got map[string]any
	if code != 0 || json.Unmarshal([]byte(out), &got) != nil {
		t.Fatalf("code=%d out=%s", code, out)
	}
	if es, ok := got["entries"].([]any); !ok || len(es) != 0 || got["olderThan"] != "168h0m0s" {
		t.Fatalf("%v", got)
	}
}

func TestCacheListTextAndJSON(t *testing.T) {
	e := newCacheEnv(t)
	e.write(t, filepath.Join(e.artifacts, "sessions", "s1", "art_0123456789abcdef.png"), 10*cacheDay)
	e.write(t, filepath.Join(e.artifacts, "sessions", "s1", "art_1123456789abcdef.png"), time.Hour)
	code, out, se := cacheExec(t, "cache", "list", "--config", e.cfg)
	if code != 0 {
		t.Fatalf("code=%d %s", code, se)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "expired   session_artifact") ||
		!strings.HasSuffix(lines[0], "artifacts/sessions/s1/art_0123456789abcdef.png") ||
		!strings.HasPrefix(lines[1], "kept      session_artifact") ||
		lines[2] != "2 entries, 10 bytes; 1 expired (5 bytes) older than 168h0m0s" {
		t.Fatalf("out:\n%s", out)
	}
	code, out, _ = cacheExec(t, "--json", "cache", "list", "--older-than", "30m", "--config", e.cfg)
	var got struct {
		OlderThan    string `json:"olderThan"`
		Entries      []struct{ State, Path string }
		TotalBytes   int64 `json:"totalBytes"`
		ExpiredBytes int64 `json:"expiredBytes"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &got) != nil || got.OlderThan != "30m0s" || len(got.Entries) != 2 || got.TotalBytes != 10 || got.ExpiredBytes != 10 {
		t.Fatalf("code=%d got=%+v", code, got)
	}
}

func TestCachePruneDryRunLeavesFiles(t *testing.T) {
	e := newCacheEnv(t)
	p := filepath.Join(e.artifacts, "sessions", "s1", "art_0123456789abcdef.png")
	e.write(t, p, 10*cacheDay)
	code, out, se := cacheExec(t, "cache", "prune", "--dry-run", "--config", e.cfg)
	if code != 0 || out != "would prune artifacts/sessions/s1/art_0123456789abcdef.png (5 bytes)\nwould prune 1 files, 5 bytes\n" {
		t.Fatalf("code=%d out=%q err=%s", code, out, se)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatal("dry run deleted the file")
	}
}

func TestCachePruneDeletesSessionPNGKeepsRunJSON(t *testing.T) {
	e := newCacheEnv(t)
	p := filepath.Join(e.artifacts, "sessions", "s1", "art_0123456789abcdef.png")
	e.write(t, p, 10*cacheDay)
	runJSON := filepath.Join(e.runs, "run_1", "run.json")
	e.write(t, runJSON, 10*cacheDay)
	code, out, se := cacheExec(t, "cache", "prune", "--config", e.cfg)
	if code != 0 || out != "pruned artifacts/sessions/s1/art_0123456789abcdef.png (5 bytes)\npruned 1 files, 5 bytes\n" {
		t.Fatalf("code=%d out=%q err=%s", code, out, se)
	}
	if _, err := os.Stat(p); err == nil {
		t.Fatal("png remains")
	}
	if _, err := os.Stat(p + ".expired.json"); err != nil {
		t.Fatal("no tombstone")
	}
	if _, err := os.Stat(runJSON); err != nil {
		t.Fatal("run.json deleted")
	}
	code, out, _ = cacheExec(t, "--json", "cache", "prune", "--config", e.cfg)
	if code != 0 || !strings.Contains(out, `"pruned": []`) || !strings.Contains(out, `"dryRun": false`) {
		t.Fatalf("second prune: %d %s", code, out)
	}
}

func TestCachePruneRejectsZeroOlderThan(t *testing.T) {
	e := newCacheEnv(t)
	for _, sub := range []string{"prune", "list"} {
		if code, _, _ := cacheExec(t, "cache", sub, "--older-than", "0s", "--config", e.cfg); code != errcode.ExitInvalidInput {
			t.Errorf("%s exit=%d", sub, code)
		}
	}
}

func TestReportMarksExpiredArtifacts(t *testing.T) {
	isolateEnv(t)
	out := filepath.Join(t.TempDir(), "runs")
	res := &runner.RunResult{RunID: "run_1", Started: time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC), Tests: []runner.TestResult{{
		Path: "a.fahis.yaml", Name: "a", Result: runner.Passed, Artifacts: []runner.Artifact{
			{ArtifactID: "art_0123456789abcdef", MimeType: "image/png", Kind: "baseline_candidate", Path: "candidates/a/1.png"},
			{ArtifactID: "art_1123456789abcdef", MimeType: "image/png", Kind: "baseline_candidate", Path: "candidates/a/2.png"}}}}}
	runDir := filepath.Join(out, "run_1")
	if _, err := reporter.Write(runDir, res, []string{"json"}, reporter.RenderOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(runDir, "candidates", "a"), 0o700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(runDir, "candidates", "a", "1.png.expired.json"), []byte("{}"), 0o600)
	_ = os.WriteFile(filepath.Join(runDir, "candidates", "a", "2.png"), []byte("p"), 0o600)
	dest := filepath.Join(t.TempDir(), "r.json")
	if code, _, se := cacheExec(t, "report", "run_1", "--format", "json", "--output", out, "--out", dest); code != 0 {
		t.Fatalf("exit=%d %s", code, se)
	}
	data, _ := os.ReadFile(dest)
	if strings.Count(string(data), `"expired": true`) != 1 {
		t.Fatalf("%s", data)
	}
}
