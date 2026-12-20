package artifact

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func sampleSidecar() Sidecar {
	return Sidecar{
		SchemaVersion: 1, PNGSHA256: "ab", Platform: "android",
		Viewport: SidecarViewport{Width: 400, Height: 800, Scale: 1, Rotation: 0},
		Locale:   "ar-EG", LayoutDirection: "rtl", App: SidecarApp{ID: "dev.x"}, ScreenshotPolicy: "masked",
	}
}

func TestSidecarCompatibleFieldOrder(t *testing.T) {
	b := sampleSidecar()
	if err := b.Compatible(b); err != nil {
		t.Fatal(err)
	}
	c := b
	c.Locale, c.Platform = "en-US", "ios"
	if err := b.Compatible(c); err == nil || !strings.HasPrefix(err.Error(), "platform: baseline android, capture ios") {
		t.Fatalf("got %v", err)
	}
	c = b
	c.Locale, c.ScreenshotPolicy = "en-US", "explicit"
	if err := b.Compatible(c); err == nil || !strings.HasPrefix(err.Error(), "locale: baseline ar-EG, capture en-US") {
		t.Fatalf("got %v", err)
	}
	c = b
	c.Viewport.Scale = 2
	if err := b.Compatible(c); err == nil || !strings.HasPrefix(err.Error(), "viewport.scale") {
		t.Fatalf("got %v", err)
	}
	c = b
	c.Viewport.Scale = 1.00005
	if err := b.Compatible(c); err != nil {
		t.Fatalf("scale within 0.0001: %v", err)
	}
}

func TestSidecarCompatibleOSAndBuild(t *testing.T) {
	b := sampleSidecar()
	c := b
	c.OS, c.App.Build = "14", "7"
	if err := b.Compatible(c); err != nil {
		t.Fatalf("empty baseline OS/build is not compared: %v", err)
	}
	b.OS, b.App.Build = "14", "7"
	if err := b.Compatible(c); err != nil {
		t.Fatal(err)
	}
	c.OS = "15"
	if err := b.Compatible(c); err == nil || !strings.HasPrefix(err.Error(), "os:") {
		t.Fatalf("got %v", err)
	}
	c.OS, c.App.Build = "", "8"
	if err := b.Compatible(c); err == nil || !strings.HasPrefix(err.Error(), "app.build:") {
		t.Fatalf("got %v", err)
	}
}

func TestSidecarRel(t *testing.T) {
	if got := SidecarRel("a/b.png"); got != "a/b.json" {
		t.Fatal(got)
	}
}

func TestWriteCandidateAndLoadRoundTrip(t *testing.T) {
	run := t.TempDir()
	sc := sampleSidecar()
	png := []byte("not really a png")
	rel, sha, size, err := WriteCandidate(run, "r1", "candidates/a0001", "login/cta.png", png, sc)
	if err != nil {
		t.Fatal(err)
	}
	if rel != "candidates/a0001/login/cta.png" || size != int64(len(png)) || len(sha) != 64 {
		t.Fatalf("got %q %q %d", rel, sha, size)
	}
	sc.PNGSHA256 = sha
	// Rewrite the sidecar with the real hash, then load it as a baseline.
	base := t.TempDir()
	if _, _, _, err := WriteCandidate(base, "x", "b", "login/cta.png", png, sc); err != nil {
		t.Fatal(err)
	}
	got, gsc, err := LoadBaseline(filepath.Join(base, "x", "b"), "login/cta.png")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(png) || gsc != sc {
		t.Fatalf("round trip differs: %+v vs %+v", gsc, sc)
	}
	raw, _ := os.ReadFile(filepath.Join(base, "x", "b", "login", "cta.json"))
	if !strings.HasSuffix(string(raw), "}\n") || !json.Valid(raw) {
		t.Fatalf("sidecar is not indented JSON with a newline: %q", raw)
	}
	if _, _, _, err := WriteCandidate(run, "r1", "candidates/a0001", "login/cta.png", png, sc); err == nil {
		t.Fatal("WriteCandidate overwrote an existing candidate")
	}
	if _, _, err := LoadBaseline(filepath.Join(base, "x", "b"), "login/missing.png"); errcode.CodeOf(err) != errcode.BaselineNotFound {
		t.Fatalf("missing: %v", err)
	}
	if _, _, err := LoadBaseline(filepath.Join(base, "nodir"), "a.png"); errcode.CodeOf(err) != errcode.BaselineNotFound {
		t.Fatalf("missing dir: %v", err)
	}
}

// TestWriteCandidateCreatesRunsDir: the first run of a project has no runs folder yet (QA-BUG-01).
func TestWriteCandidateCreatesRunsDir(t *testing.T) {
	runs := filepath.Join(t.TempDir(), ".fahis", "runs")
	rel, _, _, err := WriteCandidate(runs, "run_1", "candidates/a0001", "tizen/card.png", []byte("not really a png"), sampleSidecar())
	if err != nil {
		t.Fatalf("WriteCandidate on a missing runs folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(runs, "run_1", filepath.FromSlash(rel))); err != nil {
		t.Fatal(err)
	}
}

func TestWriteCandidateModes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes")
	}
	run := t.TempDir()
	rel, _, _, err := WriteCandidate(run, "r1", "candidates/a0001", "d/e.png", []byte("x"), sampleSidecar())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{rel, "candidates/a0001/d/e.json"} {
		fi, err := os.Stat(filepath.Join(run, "r1", p))
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Fatalf("%s: %v %v", p, fi, err)
		}
	}
	fi, _ := os.Stat(filepath.Join(run, "r1", "candidates/a0001/d"))
	if fi.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %v", fi.Mode().Perm())
	}
}

func TestLoadBaselineSidecarChecks(t *testing.T) {
	dir := t.TempDir()
	png := []byte("png-bytes")
	if err := os.WriteFile(filepath.Join(dir, "a.png"), png, 0o600); err != nil {
		t.Fatal(err)
	}
	sc := sampleSidecar() // PNGSHA256 "ab": wrong
	js, _ := json.Marshal(sc)
	if err := os.WriteFile(filepath.Join(dir, "a.json"), js, 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := LoadBaseline(dir, "a.png")
	if errcode.CodeOf(err) != errcode.BaselineNotFound || !strings.Contains(err.Error(), "does not match its PNG") {
		t.Fatalf("got %v", err)
	}
	for _, rel := range []string{"../x.png", "/x.png", `a\b.png`, "x.jpg", "a/../b.png"} {
		if _, _, err := LoadBaseline(dir, rel); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Fatalf("%q: %v", rel, err)
		}
	}
}

// symlinkOrSkip makes link point at target, skipping where symlinks need privileges (Windows).
func symlinkOrSkip(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("symlink: %v", err)
		}
		t.Fatal(err)
	}
}

// A <runId> below the runs directory that is a symlink leaving it is refused: no crop or sidecar lands outside.
func TestBaselineCandidateRunIDSymlink(t *testing.T) {
	runs, outside := t.TempDir(), t.TempDir()
	symlinkOrSkip(t, outside, filepath.Join(runs, "run-1"))
	_, _, _, err := WriteCandidate(runs, "run-1", "candidates/a0001", "login/cta.png", []byte("synthetic"), sampleSidecar())
	if err == nil {
		t.Fatal("WriteCandidate followed a symlinked run id")
	}
	for _, p := range []string{"candidates/a0001/login/cta.png", "candidates/a0001/login/cta.json", "candidates"} {
		if _, serr := os.Lstat(filepath.Join(outside, p)); serr == nil {
			t.Fatalf("%s was written outside the runs directory (err=%v)", p, err)
		}
	}
	for _, id := range []string{"", ".", "..", "a/b", `a\b`} {
		if _, _, _, err := WriteCandidate(runs, id, "candidates/a0001", "x.png", []byte("x"), sampleSidecar()); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Fatalf("run id %q: %v", id, err)
		}
	}
}
