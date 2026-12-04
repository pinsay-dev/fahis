package action

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/safefs"
)

// openMedia opens one add_media file beneath root without following a symlink out of it and without waiting on a
// FIFO, and checks on the opened handle that it is a regular file. The caller closes the handle.
func openMedia(root *safefs.Root, f string) (*os.File, os.FileInfo, error) {
	fh, err := root.OpenFile(f, os.O_RDONLY|openNonBlock, 0)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("add_media file %q does not exist", f))
		}
		return nil, nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("add_media file %q is not readable inside the folder", f))
	}
	info, err := fh.Stat()
	if err != nil || !info.Mode().IsRegular() {
		_ = fh.Close()
		return nil, nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("add_media file %q is not a regular file", f))
	}
	return fh, info, nil
}

func checkMediaName(f string) error {
	if !HasMediaExtension(f) {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("add_media file %q must be one of the media types .jpg .jpeg .png .gif .webp .mp4 .mov", f))
	}
	if filepath.IsAbs(f) || strings.HasPrefix(f, "/") || strings.HasPrefix(f, `\\`) {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("add_media file %q must be a relative path inside the folder", f))
	}
	return nil
}

// ConfineMedia validates the add_media files (slash-separated paths relative to dir): each must stay inside dir (no
// "..", no absolute path, no symlink leaving dir), exist, be a regular file (checked on a nonblocking handle) of at
// most MaxMediaBytes and have an add_media extension; otherwise INVALID_INPUT. It returns the absolute folder and
// the relative names; the bytes are read again at upload time by StageMedia.
func ConfineMedia(dir string, files []string) (string, []string, error) {
	if dir == "" {
		return "", nil, errcode.New(errcode.InvalidInput, "add_media needs a test file path")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", nil, errcode.Wrap(errcode.InvalidInput, "add_media: cannot resolve the folder", err)
	}
	root, err := safefs.OpenExisting(abs)
	if err != nil {
		return "", nil, errcode.Wrap(errcode.InvalidInput, "add_media: cannot open the folder", err)
	}
	defer root.Close()
	out := make([]string, 0, len(files))
	for _, f := range files {
		if err := checkMediaName(f); err != nil {
			return "", nil, err
		}
		fh, info, err := openMedia(root, f)
		if err != nil {
			return "", nil, err
		}
		_ = fh.Close()
		if info.Size() > MaxMediaBytes {
			return "", nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("add_media file %q exceeds %d MiB", f, MaxMediaBytes>>20))
		}
		out = append(out, f)
	}
	return abs, out, nil
}

// StageMedia copies each file (relative to root) through a confined, nonblocking, regular-file open into a private
// temporary folder under its original base name and returns the staged paths. Adb and simctl get only these
// paths, never the originals, so a file swapped after validation cannot redirect the upload. cleanup removes the
// folder; it is safe to call after an error too.
func StageMedia(ctx context.Context, root string, files []string) (paths []string, cleanup func(), err error) {
	cleanup = func() {}
	if root == "" || len(files) == 0 {
		return nil, cleanup, errcode.New(errcode.InvalidInput, "add_media needs a folder and files")
	}
	rt, err := safefs.OpenExisting(root)
	if err != nil {
		return nil, cleanup, errcode.Wrap(errcode.InvalidInput, "add_media: cannot open the folder", err)
	}
	defer rt.Close()
	tmp, err := os.MkdirTemp("", "fahis-media-*")
	if err != nil {
		return nil, cleanup, errcode.Wrap(errcode.DriverError, "add_media: cannot create a staging folder", err)
	}
	cleanup = func() { _ = os.RemoveAll(tmp) }
	fail := func(err error) ([]string, func(), error) {
		cleanup()
		return nil, func() {}, err
	}
	for i, f := range files {
		if err := ctx.Err(); err != nil {
			return fail(errcode.Wrap(errcode.DriverError, "add_media: cancelled", err))
		}
		if err := checkMediaName(f); err != nil {
			return fail(err)
		}
		fh, _, err := openMedia(rt, f)
		if err != nil {
			return fail(err)
		}
		// One folder per file keeps two files with the same base name apart.
		dir := filepath.Join(tmp, fmt.Sprint(i))
		dst := filepath.Join(dir, filepath.Base(filepath.FromSlash(f)))
		err = copyBounded(fh, dir, dst, f)
		_ = fh.Close()
		if err != nil {
			return fail(err)
		}
		paths = append(paths, dst)
	}
	return paths, cleanup, nil
}

func copyBounded(src *os.File, dir, dst, name string) error {
	if err := os.Mkdir(dir, 0o700); err != nil {
		return errcode.Wrap(errcode.DriverError, "add_media: cannot stage the file", err)
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return errcode.Wrap(errcode.DriverError, "add_media: cannot stage the file", err)
	}
	n, err := io.Copy(out, io.LimitReader(src, MaxMediaBytes+1))
	cerr := out.Close()
	if err != nil {
		return errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("add_media: cannot read %s", name), err)
	}
	if n > MaxMediaBytes {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("add_media: %s is larger than %d MiB", name, MaxMediaBytes>>20))
	}
	if cerr != nil {
		return errcode.Wrap(errcode.DriverError, "add_media: cannot stage the file", cerr)
	}
	return nil
}
