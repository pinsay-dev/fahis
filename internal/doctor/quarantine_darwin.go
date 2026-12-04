//go:build darwin

package doctor

import (
	"errors"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// hasQuarantine reports whether path (after resolving symlinks) carries the com.apple.quarantine attribute.
func hasQuarantine(path string) (bool, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false, err
	}
	sz, err := unix.Getxattr(resolved, "com.apple.quarantine", nil)
	switch {
	case err == nil:
		return sz >= 0, nil
	case errors.Is(err, unix.ENOATTR):
		return false, nil
	default:
		return false, err
	}
}
