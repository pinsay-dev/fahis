package reporter

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"slices"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/runner"
	"github.com/pinsay-dev/fahis/internal/safefs"
)

// File names inside a run directory.
const (
	JSONFile  = "run.json"
	JUnitFile = "junit.xml"
)

var fileOf = map[string]string{"json": JSONFile, "junit": JUnitFile, "html": HTMLFile, "md": MDFile}

// Render renders a record in one format (json, junit, html or md).
func Render(rec *Record, format string, o RenderOptions) ([]byte, error) {
	switch format {
	case "json":
		return rec.MarshalCanonical()
	case "junit":
		return RenderJUnit(rec)
	case "html":
		return RenderHTML(rec, o)
	case "md":
		return RenderMarkdown(rec, o)
	}
	return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("unknown report format %q (json, junit, html or md)", format))
}

// Write writes the reports of a run into dir (<output>/<runId>) and returns the files written. Run records are
// immutable: an existing file is refused (INVALID_INPUT) and nothing is written. Directory 0700, files 0600. Every
// write goes through a handle on <output>, so a symlinked or swapped <runId> directory cannot redirect it.
func Write(dir string, r *runner.RunResult, formats []string, o RenderOptions) ([]string, error) {
	rec := BuildRecord(r)
	var names []string
	var data [][]byte
	for _, f := range formats {
		b, err := Render(rec, f, o)
		if err != nil {
			return nil, err
		}
		name := fileOf[f]
		if slices.Contains(names, name) {
			continue
		}
		names = append(names, name)
		data = append(data, b)
	}
	root, err := safefs.Open(filepath.Dir(dir))
	if err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "cannot create the run directory", err)
	}
	defer root.Close()
	runRel := filepath.Base(dir)
	if err := root.MkdirAll(runRel, 0o700); err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "cannot create the run directory", err)
	}
	for _, n := range names {
		if _, err := root.Lstat(path.Join(runRel, n)); err == nil {
			return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("%s already exists: run records are immutable", filepath.Join(dir, n)))
		}
	}
	var out []string
	for i, n := range names {
		if err := writeNew(root, path.Join(runRel, n), data[i]); err != nil {
			return out, err
		}
		out = append(out, filepath.Join(dir, n))
	}
	return out, nil
}

// afterRootOpen, when set by a test, runs right after WriteNewIn opened its root.
var afterRootOpen func()

// WriteNew writes data to a user-named file path that must not exist yet. The root is the parent directory as
// given (it may itself be a symlink: the user chose it); the file is published through a handle on it, so the
// directory cannot be swapped between the temporary file and its publication.
func WriteNew(p string, data []byte) error {
	return WriteNewIn(filepath.Dir(p), filepath.Base(p), data)
}

// WriteNewIn writes data to rel (slash-separated) beneath root, creating root and rel's parents (0700): a
// temporary file in the same directory (0600) is linked into place through a handle on root, so the file appears
// whole or not at all, an existing file is never replaced (INVALID_INPUT), and a symlinked or swapped directory
// below root cannot redirect the write (DRIVER_ERROR).
func WriteNewIn(root, rel string, data []byte) error {
	r, err := safefs.Open(root)
	if err != nil {
		return errcode.Wrap(errcode.DriverError, "cannot create the report directory", err)
	}
	defer r.Close()
	if afterRootOpen != nil {
		afterRootOpen()
	}
	if d := path.Dir(rel); d != "." {
		if err := r.MkdirAll(d, 0o700); err != nil {
			return errcode.Wrap(errcode.DriverError, "cannot create the report directory", err)
		}
	}
	return writeNew(r, rel, data)
}

func writeNew(r *safefs.Root, rel string, data []byte) error {
	if err := r.WriteNew(rel, data, 0o600); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("%s already exists: reports are never overwritten", r.Path(rel)))
		}
		return errcode.Wrap(errcode.DriverError, "cannot write the report", err)
	}
	return nil
}
