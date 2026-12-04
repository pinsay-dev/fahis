package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func TestSaveCommand(t *testing.T) {
	isolateEnv(t)
	proj := t.TempDir()
	if err := os.WriteFile(filepath.Join(proj, "fahis.config.json"), []byte(`{"artifactsDir":".fahis/artifacts"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(proj, ".fahis", "artifacts", "sessions", "sess_1")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	journal := `{"seq":1,"at":"2026-12-03T10:00:00Z","kind":"session_start","outcome":"confirmed","durationMs":0,"platform":"android","appId":"a.b"}
{"seq":2,"at":"2026-12-03T10:00:01Z","kind":"assert","op":"assert","action":{"op":"assert","predicate":{"kind":"exists","selector":{"accessibilityId":"home"}}},"outcome":"confirmed","durationMs":1}
`
	if err := os.WriteFile(filepath.Join(dir, "journal.jsonl"), []byte(journal), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(proj, "fahis.config.json")
	run := func(args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := Execute(context.Background(), append([]string{"--config", cfg, "--lang", "en"}, args...), &stdout, &stderr)
		return code, stdout.String(), stderr.String()
	}

	out := filepath.Join(proj, "t.fahis.yaml")
	code, stdout, stderr := run("save", "sess_1", "--out", out, "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s %s", code, stdout, stderr)
	}
	var res struct {
		OK     bool   `json:"ok"`
		Path   string `json:"path"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal([]byte(stdout), &res); err != nil || !res.OK || res.Status != "validated" {
		t.Fatalf("%v %s", err, stdout)
	}
	if code, _, _ := run("save", "sess_1", "--out", out); code != errcode.ExitInvalidInput {
		t.Errorf("existing file without --overwrite: exit %d", code)
	}
	if code, _, _ := run("save", "sess_1", "--out", out, "--overwrite"); code != 0 {
		t.Errorf("--overwrite: exit %d", code)
	}
	if code, _, _ := run("save", "sess_1", "--out", filepath.Join(t.TempDir(), "x.fahis.yaml")); code != errcode.ExitSecurity {
		t.Errorf("outside the project: exit %d", code)
	}
	if code, _, _ := run("save", "sess_1", "--out", filepath.Join(proj, "t.fahis.yaml"), "--format", "typescript", "--overwrite"); code != errcode.ExitInvalidInput {
		t.Errorf("typescript: exit %d", code)
	}
	if code, _, _ := run("save", "sess_9", "--out", filepath.Join(proj, "n.fahis.yaml")); code == 0 {
		t.Error("missing journal saved")
	}
}
