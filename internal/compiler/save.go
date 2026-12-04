package compiler

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/safefs"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

// SaveOptions describes one export of a session journal to a test file.
type SaveOptions struct {
	JournalPath      string
	Out              string // test file path; relative paths are taken from BaseDir
	BaseDir          string // directory a relative Out starts from
	ProjectRoot      string // the output must resolve inside it
	Name             string
	Format           string // "yaml" (default) or "typescript"
	Overwrite        bool
	AllowedSecretEnv []string
}

// SaveResult is what Save wrote.
type SaveResult struct {
	Path     string
	Status   testspec.Status
	Warnings []string
}

var sessionIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// JournalPath is where a session's journal lives under artifactsDir.
func JournalPath(artifactsDir, sessionID string) (string, error) {
	if !sessionIDPattern.MatchString(sessionID) {
		return "", errcode.New(errcode.InvalidInput, "invalid session id")
	}
	return filepath.Join(artifactsDir, "sessions", sessionID, FileName), nil
}

// Save compiles the journal and writes the YAML atomically (0600), never outside the project and never over an
// existing file unless Overwrite is set.
func Save(o SaveOptions) (SaveResult, error) {
	switch o.Format {
	case "", "yaml":
	case "typescript":
	default:
		return SaveResult{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("unknown format %q (yaml or typescript)", o.Format))
	}
	ts := o.Format == "typescript"
	if ts && !strings.HasSuffix(o.Out, ".fahis.ts") {
		return SaveResult{}, errcode.New(errcode.InvalidInput, "the output path must end in .fahis.ts")
	}
	if !ts && !strings.HasSuffix(o.Out, ".fahis.yaml") && !strings.HasSuffix(o.Out, ".fahis.yml") {
		return SaveResult{}, errcode.New(errcode.InvalidInput, "the output path must end in .fahis.yaml or .fahis.yml")
	}
	rootDir, rel, err := confine(o)
	if err != nil {
		return SaveResult{}, err
	}
	// Every later lookup, the temporary file, the folders and the publication go through one handle on the
	// project root with the root-relative rel, so a directory swapped for a symlink after confine cannot redirect
	// the export (SPEC §17.4).
	root, err := safefs.OpenExisting(rootDir)
	if err != nil {
		return SaveResult{}, errcode.Wrap(errcode.InvalidInput, "the project root cannot be resolved", err)
	}
	defer root.Close()
	out := root.Path(rel)
	if st, err := root.Lstat(rel); err == nil {
		if !st.Mode().IsRegular() {
			return SaveResult{}, errcode.New(errcode.PolicyDenied, "the output path is not a regular file")
		}
		if !o.Overwrite {
			return SaveResult{}, errcode.New(errcode.InvalidInput, "the output file exists; pass overwrite to replace it")
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return SaveResult{}, errcode.Wrap(errcode.InvalidInput, "the output path could not be checked", err)
	}

	entries, err := Open(o.JournalPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return SaveResult{}, errcode.New(errcode.SessionNotFound, "no journal for this session")
		}
		return SaveResult{}, err
	}
	name := o.Name
	if name == "" {
		name = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(filepath.Base(out), ".fahis.yaml"), ".fahis.yml"), ".fahis.ts")
	}
	res, err := Compile(entries, Options{Name: name, AllowedSecretEnv: o.AllowedSecretEnv, TypeScript: ts})
	if err != nil {
		return SaveResult{}, err
	}
	data := res.YAML
	if ts {
		data = res.TypeScript
	}
	if err := writeAtomic(root, rel, data, o.Overwrite); err != nil {
		return SaveResult{}, err
	}
	return SaveResult{Path: out, Status: res.Status, Warnings: res.Warnings}, nil
}

// confine resolves the output path (symlinks in its directory included) and requires it inside the project. It
// returns the resolved project root and the output path relative to it (slash-separated): the caller opens the
// root once and does everything else through that handle.
func confine(o SaveOptions) (root, rel string, err error) {
	out := o.Out
	if !filepath.IsAbs(out) {
		out = filepath.Join(o.BaseDir, out)
	}
	out, err = filepath.Abs(out)
	if err != nil {
		return "", "", errcode.Wrap(errcode.InvalidInput, "the output path is invalid", err)
	}
	root, err = filepath.EvalSymlinks(o.ProjectRoot)
	if err != nil {
		return "", "", errcode.Wrap(errcode.InvalidInput, "the project root cannot be resolved", err)
	}
	if root, err = filepath.Abs(root); err != nil {
		return "", "", errcode.Wrap(errcode.InvalidInput, "the project root cannot be resolved", err)
	}
	dir, rest := filepath.Dir(out), []string{filepath.Base(out)}
	for {
		real, err := filepath.EvalSymlinks(dir)
		if err == nil {
			dir = real
			break
		}
		if errors.Is(err, fs.ErrNotExist) {
			if li, lerr := os.Lstat(dir); lerr == nil && li.Mode()&os.ModeSymlink != 0 {
				return "", "", errcode.New(errcode.PolicyDenied, dir+" is a dangling symbolic link")
			}
		}
		parent := filepath.Dir(dir)
		if !errors.Is(err, fs.ErrNotExist) || parent == dir {
			return "", "", errcode.Wrap(errcode.InvalidInput, "the output directory cannot be resolved", err)
		}
		rest = append([]string{filepath.Base(dir)}, rest...)
		dir = parent
	}
	resolved := filepath.Join(append([]string{dir}, rest...)...)
	rel, err = filepath.Rel(root, resolved)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", "", errcode.New(errcode.PolicyDenied, "the output path is outside the project")
	}
	return root, filepath.ToSlash(rel), nil
}

// writeAtomic publishes data at rel beneath root (parent folders 0700, file 0600): a synced temporary file in the
// same folder, created through the root handle, is linked into place (no overwrite: an existing rel is refused,
// never replaced) or renamed over rel (overwrite). os.Root has both Link and Rename, so neither step resolves a
// pathname outside the handle.
func writeAtomic(root *safefs.Root, rel string, data []byte, overwrite bool) error {
	failed := func(err error) error {
		return errcode.Wrap(errcode.DriverError, "the output could not be written", err)
	}
	if err := root.MkdirAll(path.Dir(rel), 0o700); err != nil {
		return errcode.Wrap(errcode.DriverError, "the output directory could not be created", err)
	}
	if !overwrite {
		if err := root.WriteNew(rel, data, 0o600); err != nil {
			if errors.Is(err, fs.ErrExist) {
				return errcode.New(errcode.InvalidInput, "the output file exists; pass overwrite to replace it")
			}
			return failed(err)
		}
		return nil
	}
	tmp, err := root.WriteTemp(rel, data, 0o600)
	if err != nil {
		return failed(err)
	}
	if err := renameReplace(root, tmp, rel); err != nil {
		_ = root.Remove(tmp)
		return failed(err)
	}
	return nil
}

// renameReplace renames oldRel over newRel beneath root. On Windows a rename onto a file that another process holds
// open for a moment (an indexer, a virus scanner, an editor) fails with an access error, so it is retried for about
// a second.
func renameReplace(root *safefs.Root, oldRel, newRel string) error {
	err := root.Rename(oldRel, newRel)
	if runtime.GOOS != "windows" {
		return err
	}
	for i := 0; err != nil && i < 20; i++ {
		time.Sleep(50 * time.Millisecond)
		err = root.Rename(oldRel, newRel)
	}
	return err
}
