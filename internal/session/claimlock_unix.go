//go:build unix

package session

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// lockFile takes an exclusive flock(2) on f, blocking until it is free. flock locks belong to the open file
// description, so two opens of the lock file exclude each other even inside one process; the kernel drops the lock
// when its holder exits.
func lockFile(f *os.File) error {
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		if err != nil {
			return fmt.Errorf("lock claim: %w", err)
		}
		return nil
	}
}

// unlockFile is lease_unix.go's (same call).
