//go:build windows

package session

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// lockFile takes an exclusive LockFileEx lock on the first byte of f, blocking until it is free. The lock belongs
// to the handle, so two opens of the lock file exclude each other even inside one process; Windows drops the lock
// when its holder exits.
func lockFile(f *os.File) error {
	ol := new(windows.Overlapped)
	if err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, ol); err != nil {
		return fmt.Errorf("lock claim: %w", err)
	}
	return nil
}

// unlockFile is lease_windows.go's (same call).
