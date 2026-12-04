//go:build windows

package webos

import "os/exec"

// ownProcessGroup does nothing on Windows: there is no process group to own.
func ownProcessGroup(*exec.Cmd) {}

// signalGroup kills the child; Windows has no SIGTERM, so both modes end it.
func signalGroup(cmd *exec.Cmd, _ bool) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}
