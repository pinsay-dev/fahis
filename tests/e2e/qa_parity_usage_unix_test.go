//go:build e2e && (darwin || linux)

package e2e

import (
	"os"
	"runtime"
	"syscall"
)

func qaUsageOf(ps *os.ProcessState) *qaUsage {
	if ps == nil {
		return nil
	}
	u := &qaUsage{CPU: ps.UserTime() + ps.SystemTime()}
	if ru, ok := ps.SysUsage().(*syscall.Rusage); ok {
		u.PeakRSS = int64(ru.Maxrss)
		if runtime.GOOS == "linux" {
			u.PeakRSS *= 1024 // KiB on Linux, bytes on macOS
		}
	}
	return u
}
