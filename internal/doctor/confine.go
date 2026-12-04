package doctor

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// Fahis changes files only inside its own SDK directory (SPEC §16.2, §16.3, §17.4). Every write, removal and rename
// of the installer and the AVD writer goes through an *os.Root opened on a directory that was checked to be a real
// directory, with paths relative to it, so a symlink can never carry a change outside. Before a directory is
// replaced, each component of its path is also checked with Lstat, so a symlink inside the tree is refused with a
// clear message instead of os.Root's error.

func symlinkDenied(rel string) error {
	return errcode.New(errcode.PolicyDenied,
		fmt.Sprintf("%s is a symbolic link; Fahis only changes its own SDK directory", filepath.ToSlash(rel)))
}

// openRealDir opens dir as an *os.Root after checking that dir itself is a real directory and not a symlink (its
// parents may be symlinks: that is where the user chose to put it). With create, a missing dir is made with
// os.Mkdir, never through a symlink. shown names the directory in errors.
func openRealDir(dir, shown string, create bool) (*os.Root, error) {
	info, err := os.Lstat(dir)
	if create && errors.Is(err, fs.ErrNotExist) {
		if err := os.Mkdir(dir, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, errcode.Wrap(errcode.DriverError, "create "+shown, err)
		}
		info, err = os.Lstat(dir)
	}
	if err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "inspect "+shown, err)
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return nil, symlinkDenied(shown)
	}
	if !info.IsDir() {
		return nil, errcode.New(errcode.PolicyDenied, fmt.Sprintf("%s is not a directory", shown))
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "open "+shown, err)
	}
	// The directory opened must be the one inspected (not a symlink swapped in between).
	if got, err := root.Stat("."); err != nil || !os.SameFile(info, got) {
		_ = root.Close()
		return nil, errcode.New(errcode.PolicyDenied, fmt.Sprintf("%s changed while it was opened", shown))
	}
	return root, nil
}

// checkNoLinks Lstats each component of rel inside root, outermost first: a symlink is POLICY_DENIED, a missing
// component ends the walk (nothing below it exists yet).
func checkNoLinks(root *os.Root, rel string) error {
	cur := ""
	for _, part := range strings.Split(filepath.ToSlash(filepath.Clean(rel)), "/") {
		cur = filepath.Join(cur, part)
		info, err := root.Lstat(cur)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return errcode.Wrap(errcode.PolicyDenied, "inspect "+filepath.ToSlash(cur), err)
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return symlinkDenied(cur)
		}
	}
	return nil
}

// tempName is a fresh name for a temporary file or directory beside rel.
func tempName(dir, prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return filepath.Join(dir, prefix+hex.EncodeToString(b[:]))
}

// writeFileAtomic writes data to an exclusively created temporary file beside rel inside root and renames it into
// place. A symlink at rel is replaced, never followed.
func writeFileAtomic(root *os.Root, rel string, data []byte, perm os.FileMode) error {
	tmp := tempName(filepath.Dir(rel), ".tmp-")
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return errcode.Wrap(errcode.DriverError, "create temporary file", err)
	}
	_, werr := f.Write(data)
	cerr := f.Close()
	if err := firstErr(werr, cerr, root.Chmod(tmp, perm)); err != nil {
		_ = root.Remove(tmp)
		return errcode.Wrap(errcode.DriverError, "write "+filepath.Base(rel), err)
	}
	if err := root.Rename(tmp, rel); err != nil {
		_ = root.Remove(tmp)
		return errcode.Wrap(errcode.DriverError, "publish "+filepath.Base(rel), err)
	}
	return nil
}

func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}
