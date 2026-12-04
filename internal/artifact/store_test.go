package artifact

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func TestNewIDAndValidID(t *testing.T) {
	id, err := NewID()
	if err != nil || !ValidID(id) {
		t.Fatalf("id=%q err=%v", id, err)
	}
	for _, bad := range []string{"", "art_", "art_ABCDEF0123456789", "art_0123456789abcde", "x_0123456789abcdef", "art_0123456789abcdef0"} {
		if ValidID(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestPutWritesHashAndModes(t *testing.T) {
	base := filepath.Join(t.TempDir(), "a")
	root := filepath.Join(base, "b")
	data := []byte("png-bytes")
	st, err := Put(base, "b", "png", "image/png", data)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	if st.SHA256 != hex.EncodeToString(sum[:]) || st.Size != 9 || !ValidID(st.ID) || filepath.Base(st.Path) != st.ID+".png" {
		t.Fatalf("stored=%+v", st)
	}
	got, _ := os.ReadFile(st.Path)
	if string(got) != "png-bytes" {
		t.Fatal("content")
	}
	if runtime.GOOS != "windows" {
		fi, _ := os.Stat(st.Path)
		di, _ := os.Stat(root)
		if fi.Mode().Perm() != 0o600 || di.Mode().Perm() != 0o700 {
			t.Fatalf("modes file=%v dir=%v", fi.Mode().Perm(), di.Mode().Perm())
		}
	}
	if _, err := Put(base, "b", "gif", "image/gif", data); err == nil || !strings.Contains(err.Error(), "extension") {
		t.Fatalf("ext err=%v", err)
	} else if e, ok := err.(*errcode.Error); !ok || e.Code != errcode.InvalidInput {
		t.Fatalf("code: %v", err)
	}
}

// A directory below the artifact root that is a symlink to elsewhere is refused, and nothing lands outside
// (security finding 4: a screenshot through <artifactsDir>/sessions -> elsewhere).
func TestPutRefusesSymlinkedDirectory(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "sessions")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("creating symlinks needs privileges here: %v", err)
		}
		t.Fatal(err)
	}
	for _, rel := range []string{"sessions", "sessions/s1"} {
		_, err := Put(root, rel, "png", "image/png", []byte("png"))
		if e, ok := err.(*errcode.Error); !ok || e.Code != errcode.DriverError || e.Message != "artifact could not be stored" {
			t.Errorf("Put(%q) err = %v, want DRIVER_ERROR artifact could not be stored", rel, err)
		}
	}
	if ents, _ := os.ReadDir(outside); len(ents) != 0 {
		t.Fatalf("artifact written outside the root: %v", ents)
	}
}

func TestConfineRejects(t *testing.T) {
	root := t.TempDir()
	for _, rel := range []string{"", "../x", "/x", `a\b`, "a/./b", "a//b", "x\x00", strings.Repeat("a", 257), "a/../b"} {
		if _, err := Confine(root, rel); err == nil {
			t.Errorf("%q accepted", rel)
		} else if e, ok := err.(*errcode.Error); !ok || e.Code != errcode.InvalidInput {
			t.Errorf("%q: %v", rel, err)
		}
	}
	if p, err := Confine(root, "a/b.png"); err != nil || !filepath.IsAbs(p) {
		t.Fatalf("p=%q err=%v", p, err)
	}
}

func TestConfineRejectsSymlinkEscape(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	root, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := Confine(root, "link/x.png"); err == nil {
		t.Fatal("symlinked dir outside root accepted")
	}
}

func TestStateOf(t *testing.T) {
	root := t.TempDir()
	if StateOf(root, "a.png") != StateMissing || StateOf(root, "../a") != StateMissing {
		t.Fatal("missing")
	}
	_ = WriteFileExclusive(filepath.Join(root, "a.png"), []byte("x"))
	if StateOf(root, "a.png") != StatePresent {
		t.Fatal("present")
	}
	_ = os.Remove(filepath.Join(root, "a.png"))
	_ = WriteFileExclusive(filepath.Join(root, "a.png"+TombstoneSuffix), []byte("{}"))
	if StateOf(root, "a.png") != StateExpired {
		t.Fatal("expired")
	}
}
