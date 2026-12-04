package safefs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// symlinkOrSkip makes link -> target, skipping where creating symlinks needs privileges (Windows).
func symlinkOrSkip(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("creating symlinks needs privileges here: %v", err)
		}
		t.Fatal(err)
	}
}

func emptyDir(t *testing.T, dir string) {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(ents) != 0 {
		t.Fatalf("%s holds %d entries, want none (write escaped the root)", dir, len(ents))
	}
}

func TestOpenCreatesRootAndWrites(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "b")
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.MkdirAll("x/y", 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := r.CreateExcl("x/y/f.bin", 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write([]byte("hi"))
	_ = f.Close()
	if _, err := r.CreateExcl("x/y/f.bin", 0o600); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("second CreateExcl: %v", err)
	}
	if err := r.WriteNew("x/n.json", []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.WriteNew("x/n.json", []byte("again"), 0o600); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("WriteNew replaced an existing file: %v", err)
	}
	if err := r.WriteFileAtomic("x/a.json", []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.WriteFileAtomic("x/a.json", []byte("2"), 0o600); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]string{"x/y/f.bin": "hi", "x/n.json": "new", "x/a.json": "2"} {
		got, err := os.ReadFile(r.Path(p))
		if err != nil || string(got) != want {
			t.Errorf("%s = %q, %v; want %q", p, got, err, want)
		}
		if fi, _ := os.Stat(r.Path(p)); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
			t.Errorf("%s mode %v", p, fi.Mode().Perm())
		}
	}
	ents, _ := os.ReadDir(r.Path("x"))
	if len(ents) != 3 { // y, n.json, a.json: no temporary files left
		t.Errorf("x holds %d entries: %v", len(ents), ents)
	}
	if di, _ := os.Stat(dir); runtime.GOOS != "windows" && di.Mode().Perm() != 0o700 {
		t.Errorf("root mode %v", di.Mode().Perm())
	}
}

func TestEscapesAreRefused(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	symlinkOrSkip(t, outside, filepath.Join(dir, "link"))
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.MkdirAll("link/sub", 0o700); err == nil {
		t.Error("MkdirAll through an escaping symlink succeeded")
	}
	if _, err := r.CreateExcl("link/f", 0o600); err == nil {
		t.Error("CreateExcl through an escaping symlink succeeded")
	}
	if err := r.WriteNew("link/n", []byte("x"), 0o600); err == nil {
		t.Error("WriteNew through an escaping symlink succeeded")
	}
	if err := r.WriteFileAtomic("link/a", []byte("x"), 0o600); err == nil {
		t.Error("WriteFileAtomic through an escaping symlink succeeded")
	}
	if _, err := r.CreateExcl("../f", 0o600); err == nil {
		t.Error("CreateExcl of ../f succeeded")
	}
	emptyDir(t, outside)
}

// A directory swapped for a symlink after the root was opened does not redirect writes: the handle stays on the
// directory that was opened.
func TestSwapAfterOpenStaysInRoot(t *testing.T) {
	base, outside := t.TempDir(), t.TempDir()
	dir := filepath.Join(base, "out")
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := os.Rename(dir, dir+".old"); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("an open directory cannot be renamed here: %v", err)
		}
		t.Fatal(err)
	}
	symlinkOrSkip(t, outside, dir)
	if err := r.WriteNew("f.json", []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	emptyDir(t, outside)
	if _, err := os.Stat(filepath.Join(dir+".old", "f.json")); err != nil {
		t.Fatalf("file not in the opened directory: %v", err)
	}
}

func TestOpenStrictRefusesSymlinkRoot(t *testing.T) {
	base, real := t.TempDir(), t.TempDir()
	link := filepath.Join(base, "link")
	symlinkOrSkip(t, real, link)
	if _, err := OpenStrict(link); err == nil {
		t.Fatal("OpenStrict accepted a symlink root")
	}
	r, err := Open(link)
	if err != nil {
		t.Fatalf("Open refused a symlink root the caller chose: %v", err)
	}
	_ = r.Close()
	r, err = OpenStrict(filepath.Join(base, "new"))
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Close()
}
