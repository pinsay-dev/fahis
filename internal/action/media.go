package action

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/safefs"
)

// ConfineMedia turns the add_media files (slash-separated paths relative to dir) into absolute host paths. Each
// file must stay inside dir (no "..", no absolute path, no symlink leaving dir), exist, be a regular file of at
// most MaxMediaBytes and have an add_media extension; otherwise INVALID_INPUT.
func ConfineMedia(dir string, files []string) ([]string, error) {
	if dir == "" {
		return nil, errcode.New(errcode.InvalidInput, "add_media needs a test file path")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, "add_media: cannot resolve the folder", err)
	}
	root, err := safefs.OpenExisting(abs)
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, "add_media: cannot open the folder", err)
	}
	defer root.Close()
	out := make([]string, 0, len(files))
	for _, f := range files {
		if !HasMediaExtension(f) {
			return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("add_media file %q must be one of the media types .jpg .jpeg .png .gif .webp .mp4 .mov", f))
		}
		if filepath.IsAbs(f) || strings.HasPrefix(f, "/") || strings.HasPrefix(f, `\\`) {
			return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("add_media file %q must be a relative path inside the folder", f))
		}
		fh, err := root.OpenFile(f, 0, 0)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("add_media file %q does not exist", f))
			}
			return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("add_media file %q is not readable inside the folder", f))
		}
		info, err := fh.Stat()
		_ = fh.Close()
		if err != nil || !info.Mode().IsRegular() {
			return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("add_media file %q is not a regular file", f))
		}
		if info.Size() > MaxMediaBytes {
			return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("add_media file %q exceeds %d MiB", f, MaxMediaBytes>>20))
		}
		out = append(out, filepath.Join(abs, filepath.FromSlash(f)))
	}
	return out, nil
}
