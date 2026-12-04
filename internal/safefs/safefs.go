// Package safefs writes files beneath a root directory through an os.Root handle, so a symlink or a swapped
// directory anywhere below the root can never redirect a write outside it (SPEC §17.4). Relative names are
// slash-separated; a name that leaves the root (through "..", an absolute path or an escaping symlink) fails.
package safefs

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
)

// Root is an open directory handle that confines every operation to the directory it was opened on.
type Root struct {
	r   *os.Root
	dir string // the directory as the caller named it (for building display paths)
}

// Open creates dir (and parents, 0700) if missing and opens it as a root. dir itself may be a symlink: it is the
// caller's choice of root; only what lies below it is confined.
func Open(dir string) (*Root, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &Root{r: r, dir: dir}, nil
}

// OpenExisting opens dir as a root without creating it (a missing dir fails with an error matching
// fs.ErrNotExist). As with Open, dir itself may be a symlink; only what lies below it is confined.
func OpenExisting(dir string) (*Root, error) {
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	return &Root{r: r, dir: dir}, nil
}

// OpenStrict is Open, but refuses a dir that is itself a symlink.
func OpenStrict(dir string) (*Root, error) {
	if fi, err := os.Lstat(dir); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
		return nil, &fs.PathError{Op: "openroot", Path: dir, Err: errors.New("root is a symlink")}
	}
	return Open(dir)
}

// Close releases the handle.
func (r *Root) Close() error { return r.r.Close() }

// Path joins the root as named by the caller with rel (for messages and records; never used to write).
func (r *Root) Path(rel string) string { return filepath.Join(r.dir, filepath.FromSlash(rel)) }

func osName(rel string) string { return filepath.FromSlash(rel) }

// MkdirAll creates rel and its missing parents beneath the root.
func (r *Root) MkdirAll(rel string, perm os.FileMode) error {
	return r.r.MkdirAll(osName(rel), perm)
}

// OpenFile opens rel beneath the root with the given flags.
func (r *Root) OpenFile(rel string, flag int, perm os.FileMode) (*os.File, error) {
	return r.r.OpenFile(osName(rel), flag, perm)
}

// CreateExcl creates rel (which must not exist) for writing with perm.
func (r *Root) CreateExcl(rel string, perm os.FileMode) (*os.File, error) {
	return r.r.OpenFile(osName(rel), os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
}

// Lstat describes rel without following a final symlink.
func (r *Root) Lstat(rel string) (fs.FileInfo, error) { return r.r.Lstat(osName(rel)) }

// Remove removes rel.
func (r *Root) Remove(rel string) error { return r.r.Remove(osName(rel)) }

// Rename renames oldRel to newRel, both beneath the root; an existing newRel is replaced.
func (r *Root) Rename(oldRel, newRel string) error { return r.r.Rename(osName(oldRel), osName(newRel)) }

// WriteTemp writes data (synced, mode exactly perm) to a new temporary file next to rel and returns the
// temporary file's name relative to the root. The caller publishes it (Rename, or WriteNew's link) and removes
// it on failure.
func (r *Root) WriteTemp(rel string, data []byte, perm os.FileMode) (string, error) {
	return r.writeTemp(rel, data, perm)
}

// writeTemp writes data to a new temporary file next to rel (same directory, perm) and returns its name.
func (r *Root) writeTemp(rel string, data []byte, perm os.FileMode) (string, error) {
	dir := path.Dir(rel)
	for range 10 {
		var b [8]byte
		if _, err := rand.Read(b[:]); err != nil {
			return "", err
		}
		tmp := path.Join(dir, ".tmp-"+hex.EncodeToString(b[:]))
		f, err := r.CreateExcl(tmp, perm)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, werr := f.Write(data)
		if werr == nil {
			werr = f.Sync()
		}
		cerr := f.Close()
		if werr == nil {
			werr = cerr
		}
		if werr == nil {
			// Creation honours the umask; the file mode is exactly perm.
			werr = r.r.Chmod(osName(tmp), perm)
		}
		if werr != nil {
			_ = r.Remove(tmp)
			return "", werr
		}
		return tmp, nil
	}
	return "", fmt.Errorf("safefs: no free temporary name next to %s", rel)
}

// WriteFileAtomic writes data to rel through a temporary file in the same directory renamed into place, so rel
// appears whole or not at all. An existing rel is replaced.
func (r *Root) WriteFileAtomic(rel string, data []byte, perm os.FileMode) error {
	tmp, err := r.writeTemp(rel, data, perm)
	if err != nil {
		return err
	}
	if err := r.r.Rename(osName(tmp), osName(rel)); err != nil {
		_ = r.Remove(tmp)
		return err
	}
	return nil
}

// WriteNew writes data to rel, which must not exist yet: a temporary file in the same directory is linked into
// place, so rel appears whole or not at all and an existing file (or symlink) is never replaced. An existing rel
// fails with an error matching fs.ErrExist.
func (r *Root) WriteNew(rel string, data []byte, perm os.FileMode) error {
	tmp, err := r.writeTemp(rel, data, perm)
	if err != nil {
		return err
	}
	defer r.Remove(tmp)
	return r.r.Link(osName(tmp), osName(rel))
}
