package apple

import (
	"os/exec"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func macOSOnly() error {
	return errcode.New(errcode.UnsupportedCapability, "Apple automation runs on macOS only")
}

func setProcessGroup(*exec.Cmd) error { return macOSOnly() }

func groupAlive(int) bool { return false }

func termGroup(int) error { return macOSOnly() }

func killGroup(int) error { return macOSOnly() }

// StopProcessGroup is unavailable off macOS.
func StopProcessGroup(int) error {
	return errcode.New(errcode.UnsupportedCapability, "stopping a WDA process group needs a macOS host")
}
