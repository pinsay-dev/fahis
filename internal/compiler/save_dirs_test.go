package compiler

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func saveInto(t *testing.T, proj, out string) error {
	t.Helper()
	jp := filepath.Join(t.TempDir(), "journal.jsonl")
	journal := `{"seq":1,"at":"2026-12-03T10:00:00Z","kind":"session_start","outcome":"confirmed","durationMs":0,"platform":"android","appId":"a.b"}
{"seq":2,"at":"2026-12-03T10:00:01Z","kind":"assert","op":"assert","action":{"op":"assert","predicate":{"kind":"exists","selector":{"accessibilityId":"home"}}},"outcome":"confirmed","durationMs":1}
`
	if err := os.WriteFile(jp, []byte(journal), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Save(SaveOptions{JournalPath: jp, Out: out, BaseDir: proj, ProjectRoot: proj})
	return err
}

func TestSaveCreatesMissingDirectoriesInsideProject(t *testing.T) {
	proj := t.TempDir()
	for _, out := range []string{"tests/x.fahis.yaml", "a/b/c/y.fahis.yaml"} {
		if err := saveInto(t, proj, out); err != nil {
			t.Fatalf("%s: %v", out, err)
		}
		if _, err := os.Stat(filepath.Join(proj, out)); err != nil {
			t.Fatalf("%s not written: %v", out, err)
		}
	}
}

func TestSaveNeverCreatesOutsideProject(t *testing.T) {
	base := t.TempDir()
	proj := filepath.Join(base, "proj")
	elsewhere := filepath.Join(base, "elsewhere")
	for _, d := range []string{proj, elsewhere} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	err := saveInto(t, proj, "../outside/x.fahis.yaml")
	if errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("../outside: %v", err)
	}
	if _, err := os.Stat(filepath.Join(base, "outside")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("outside folder was created: %v", err)
	}
	if err := os.Symlink(elsewhere, filepath.Join(proj, "link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	err = saveInto(t, proj, "link/new/x.fahis.yaml")
	if errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("symlink: %v", err)
	}
	if _, err := os.Stat(filepath.Join(elsewhere, "new")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("folder created through the symlink: %v", err)
	}
}

func TestSaveRefusesDanglingSymlink(t *testing.T) {
	base := t.TempDir()
	proj := filepath.Join(base, "proj")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(base, "missing-target"), filepath.Join(proj, "link")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	for _, out := range []string{"link/x.fahis.yaml", "link/sub/x.fahis.yaml"} {
		err := saveInto(t, proj, out)
		if errcode.CodeOf(err) != errcode.PolicyDenied {
			t.Fatalf("%s: want POLICY_DENIED, got %v", out, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(base, "missing-target")); err == nil {
		t.Fatal("the link target was created")
	}
}
