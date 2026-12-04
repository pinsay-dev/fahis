// Package avdguard is the device guard every live, e2e and fixture-capture entry point calls before it runs
// any adb command that changes a device. Only Fahis-created AVDs on an allowlist are used; Pixel_8 (the
// owner's own emulator) is never used, even when listed. The package is imported by tests and the capture tool
// only, never by product code.
package avdguard

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// DefaultAllowlist names the Fahis-created AVDs live tests may run on when FAHIS_E2E_AVD_ALLOWLIST is unset.
const DefaultAllowlist = "Medium_Phone_API_37.0,fahis-api-34,fahis-tv-34"

// AllowlistEnv is the environment variable that overrides DefaultAllowlist.
const AllowlistEnv = "FAHIS_E2E_AVD_ALLOWLIST"

// refused are never used, even when listed: they are the owner's own emulators.
var refused = map[string]bool{"Pixel_8": true}

// RunFunc runs adb with args (everything after the adb binary) and returns its standard output.
type RunFunc func(ctx context.Context, args ...string) ([]byte, error)

// Allowed reports whether live tests may run on an emulator whose AVD name is avd. allowlist is the
// comma-separated allowlist; empty means DefaultAllowlist. An empty avd (a physical device, or an emulator
// console that did not answer) is never allowed.
func Allowed(avd, allowlist string) bool {
	avd = strings.TrimSpace(avd)
	if avd == "" || refused[avd] {
		return false
	}
	if strings.TrimSpace(allowlist) == "" {
		allowlist = DefaultAllowlist
	}
	for _, name := range strings.Split(allowlist, ",") {
		if strings.TrimSpace(name) == avd {
			return true
		}
	}
	return false
}

// ExecRun returns a RunFunc that executes the adb binary at adbPath.
func ExecRun(adbPath string) RunFunc {
	return func(ctx context.Context, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, adbPath, args...).Output()
	}
}

// Require checks the device serial: its AVD name (`adb -s <serial> emu avd name`, the first and only command it
// runs) must be allowed by allowlist (empty: the environment value, then the default). It returns an error
// naming the device and the AVD when the device is refused or cannot be identified.
func Require(ctx context.Context, run RunFunc, serial, allowlist string) error {
	serial = strings.TrimSpace(serial)
	if serial == "" {
		return fmt.Errorf("avdguard: no device serial given")
	}
	if strings.TrimSpace(allowlist) == "" {
		allowlist = os.Getenv(AllowlistEnv)
	}
	out, _ := run(ctx, "-s", serial, "emu", "avd", "name")
	line, _, _ := strings.Cut(strings.ReplaceAll(string(out), "\r", ""), "\n")
	avd := strings.TrimSpace(line)
	if !Allowed(avd, allowlist) {
		return fmt.Errorf("avdguard: refusing device %s (AVD %q not on the Fahis allowlist; set %s, default %s; Pixel_8 is never used)",
			serial, avd, AllowlistEnv, DefaultAllowlist)
	}
	return nil
}

// RequireName checks an AVD name a test is about to start (not a running device).
func RequireName(avd string) error {
	if !Allowed(avd, os.Getenv(AllowlistEnv)) {
		return fmt.Errorf("avdguard: refusing AVD %q (not on the Fahis allowlist; set %s, default %s; Pixel_8 is never used)",
			avd, AllowlistEnv, DefaultAllowlist)
	}
	return nil
}

// RequireSerial is Require for a test, using the adb binary at adbPath; it fails the test when refused.
func RequireSerial(t testing.TB, adbPath, serial string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := Require(ctx, ExecRun(adbPath), serial, ""); err != nil {
		t.Fatal(err)
	}
}

// RequireAVD is RequireName for a test; it fails the test when refused.
func RequireAVD(t testing.TB, avd string) {
	t.Helper()
	if err := RequireName(avd); err != nil {
		t.Fatal(err)
	}
}
