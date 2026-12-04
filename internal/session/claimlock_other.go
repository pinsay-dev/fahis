//go:build !unix && !windows

package session

import (
	"os"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// lockFile fails closed where no OS file lock is wired: claims (and so emulator starts) are unavailable.
func lockFile(*os.File) error {
	return errcode.New(errcode.UnsupportedCapability, "claim locks are not supported on this platform")
}

func unlockFile(*os.File) error { return nil }
