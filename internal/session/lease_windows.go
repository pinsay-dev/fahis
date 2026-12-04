//go:build windows

package session

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

func tryLockFile(f *os.File) (bool, error) {
	var ol windows.Overlapped
	err := windows.LockFileEx(
		windows.Handle(f.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY,
		0,
		1,
		0,
		&ol,
	)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return false, nil
	}
	return false, err
}

func unlockFile(f *os.File) error {
	var ol windows.Overlapped
	return windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, &ol)
}

// releaseLockedFile empties the lease file while the OS lock is held and keeps it: Windows refuses to delete a file
// that is open, and this lease's own handle is. Acquire treats the empty record as free. Called by Release before
// it unlocks and closes the file.
func releaseLockedFile(l *Lease) error {
	if l.file == nil {
		return nil
	}
	if err := emptyLockedFile(l.file); err != nil {
		return fmt.Errorf("empty lease file: %w", err)
	}
	return nil
}
