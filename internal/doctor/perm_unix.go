//go:build unix

package doctor

import (
	"os"

	"golang.org/x/sys/unix"
)

func dirRWX(path string) bool {
	return unix.Access(path, unix.R_OK|unix.W_OK|unix.X_OK) == nil
}

func modeTooBroad(info os.FileInfo) bool {
	return info.Mode().Perm()&0o077 != 0
}
