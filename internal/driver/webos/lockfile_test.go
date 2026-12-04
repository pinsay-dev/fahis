package webos

import (
	"slices"
	"testing"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
)

func TestShippedLockWebOSProbe(t *testing.T) {
	lock, err := buildinfo.LoadLock(fahis.DriversLock)
	if err != nil {
		t.Fatal(err)
	}
	c, ok := lock.Component("webos-tools-cli")
	if !ok || c.HostProbe == nil {
		t.Fatal("shipped lock has no webos-tools-cli host probe")
	}
	if c.Version != ExpectedCLIVersion || c.HostProbe.Accepted != ExpectedCLIVersion {
		t.Errorf("version %q accepted %q, want %q", c.Version, c.HostProbe.Accepted, ExpectedCLIVersion)
	}
	want := []string{toolInstall, toolLaunch, toolInspect, toolSetupDevice, toolDevice}
	if !slices.Equal(c.HostProbe.Executables, want) {
		t.Errorf("executables = %v, want %v", c.HostProbe.Executables, want)
	}
	if !slices.Equal(c.HostProbe.Args, []string{"--version"}) {
		t.Errorf("args = %v", c.HostProbe.Args)
	}
}
