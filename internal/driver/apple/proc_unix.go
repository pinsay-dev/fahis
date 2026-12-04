//go:build !windows

package apple

import (
	"errors"
	"os/exec"
	"syscall"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// setProcessGroup makes cmd the leader of its own process group.
func setProcessGroup(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return nil
}

// groupAlive reports whether any process of group pgid still exists (a zombie counts until it is reaped).
func groupAlive(pgid int) bool {
	if pgid <= 0 {
		return false
	}
	return !errors.Is(syscall.Kill(-pgid, 0), syscall.ESRCH)
}

func signalGroup(pgid int, sig syscall.Signal) error {
	if pgid <= 0 {
		return nil
	}
	if err := syscall.Kill(-pgid, sig); err != nil && !errors.Is(err, syscall.ESRCH) {
		return errcode.Wrap(errcode.DriverError, "cannot signal the WDA process group", err)
	}
	return nil
}

func termGroup(pgid int) error { return signalGroup(pgid, syscall.SIGTERM) }

func killGroup(pgid int) error { return signalGroup(pgid, syscall.SIGKILL) }

// StopProcessGroup ends the process group pgid the way WDAProcess.Stop does: SIGTERM, a grace period, then SIGKILL.
// A group that is already gone is not an error.
func StopProcessGroup(pgid int) error { return stopGroup(pgid) }
