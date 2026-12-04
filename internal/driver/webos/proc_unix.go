//go:build !windows

package webos

import (
	"os/exec"
	"syscall"
)

// ownProcessGroup starts the child in its own process group so one signal reaches its descendants too.
func ownProcessGroup(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// signalGroup sends the signal to the child's whole process group; term selects SIGTERM, else SIGKILL.
func signalGroup(cmd *exec.Cmd, term bool) {
	if cmd.Process == nil {
		return
	}
	sig := syscall.SIGKILL
	if term {
		sig = syscall.SIGTERM
	}
	if syscall.Kill(-cmd.Process.Pid, sig) != nil {
		_ = cmd.Process.Signal(sig)
	}
}
