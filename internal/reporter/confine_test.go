package reporter

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/runner"
)

func symlinkOrSkip(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("creating symlinks needs privileges here: %v", err)
		}
		t.Fatal(err)
	}
}

func noFilesUnder(t *testing.T, dir string) {
	t.Helper()
	var found []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && p != dir {
			found = append(found, p)
		}
		return nil
	})
	if len(found) != 0 {
		t.Fatalf("written outside the intended root: %v", found)
	}
}

// Write refuses a <runId> directory that is a symlink out of the runs directory (security finding 4).
func TestWriteThroughSymlinkedRunDir(t *testing.T) {
	output, outside := t.TempDir(), t.TempDir()
	symlinkOrSkip(t, outside, filepath.Join(output, "run_1"))
	_, err := Write(filepath.Join(output, "run_1"), &runner.RunResult{RunID: "run_1"}, []string{"json", "junit"}, RenderOptions{})
	if errcode.CodeOf(err) != errcode.DriverError {
		t.Fatalf("err = %v, want DRIVER_ERROR", err)
	}
	noFilesUnder(t, outside)
}

// WriteNewIn refuses a symlinked component below its root (the heal state <runId>/healing -> elsewhere).
func TestWriteNewInSymlinkedComponent(t *testing.T) {
	output, outside := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(output, "run_1"), 0o700); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, outside, filepath.Join(output, "run_1", "healing"))
	err := WriteNewIn(output, "run_1/healing/0.json", []byte("{}"))
	if errcode.CodeOf(err) != errcode.DriverError {
		t.Fatalf("err = %v, want DRIVER_ERROR", err)
	}
	noFilesUnder(t, outside)
	// An existing file is still INVALID_INPUT and left alone.
	if err := WriteNewIn(output, "run_1/x.json", []byte("a")); err != nil {
		t.Fatal(err)
	}
	if err := WriteNewIn(output, "run_1/x.json", []byte("b")); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("overwrite err = %v", err)
	}
}

// The report directory swapped for a symlink after WriteNew opened it does not redirect the report: it lands in
// the directory that was opened (security finding 4: report and patch publication).
func TestWriteNewParentSwappedAfterOpen(t *testing.T) {
	base, outside := t.TempDir(), t.TempDir()
	dir := filepath.Join(base, "out")
	afterRootOpen = func() {
		if err := os.Rename(dir, dir+".old"); err != nil {
			if runtime.GOOS == "windows" {
				t.Skipf("an open directory cannot be renamed here: %v", err)
			}
			t.Fatal(err)
		}
		symlinkOrSkip(t, outside, dir)
	}
	t.Cleanup(func() { afterRootOpen = nil })
	if err := WriteNew(filepath.Join(dir, "patch.json"), []byte("{}")); err != nil {
		t.Fatal(err)
	}
	noFilesUnder(t, outside)
	if _, err := os.Stat(filepath.Join(dir+".old", "patch.json")); err != nil {
		t.Fatalf("report not in the opened directory: %v", err)
	}
}
