package compiler

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/pinsay-dev/fahis/internal/safefs"
)

// The export folder validated by confine is swapped for a symlink leaving the project before publication: with
// and without overwrite, nothing is created or replaced outside the project.
func TestSaveDirectorySwap(t *testing.T) {
	for _, overwrite := range []bool{false, true} {
		project, outside := t.TempDir(), t.TempDir()
		dir := filepath.Join(project, "exports")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if overwrite {
			if err := os.WriteFile(filepath.Join(dir, "x.fahis.yaml"), []byte("inside"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(outside, "x.fahis.yaml"), []byte("outside must survive"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		rootDir, rel, err := confine(SaveOptions{ProjectRoot: project, BaseDir: project, Out: "exports/x.fahis.yaml"})
		if err != nil {
			t.Fatal(err)
		}
		root, err := safefs.OpenExisting(rootDir)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(dir, dir+".original"); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, dir); err != nil {
			root.Close()
			if runtime.GOOS == "windows" {
				t.Skipf("symlink: %v", err)
			}
			t.Fatal(err)
		}
		err = writeAtomic(root, rel, []byte("synthetic export"), overwrite)
		root.Close()
		if err == nil {
			t.Fatalf("overwrite=%v: export published through a swapped directory", overwrite)
		}
		b, rerr := os.ReadFile(filepath.Join(outside, "x.fahis.yaml"))
		switch {
		case overwrite && string(b) != "outside must survive":
			t.Fatalf("outside file replaced: %q %v", b, rerr)
		case !overwrite && rerr == nil:
			t.Fatalf("export created outside the project: %q", b)
		}
		if ents, _ := os.ReadDir(outside); len(ents) > 1 || (!overwrite && len(ents) > 0) {
			t.Fatalf("overwrite=%v: stray files outside: %v", overwrite, ents)
		}
	}
}
