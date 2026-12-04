package tizen_test

import (
	"slices"
	"testing"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
)

func TestShippedLockTizenProbe(t *testing.T) {
	lock, err := buildinfo.LoadLock(fahis.DriversLock)
	if err != nil {
		t.Fatal(err)
	}
	c, ok := lock.Component("tizen-studio-cli")
	if !ok || c.HostProbe == nil {
		t.Fatal("shipped lock has no tizen-studio-cli host probe")
	}
	if !slices.Equal(c.HostProbe.Executables, []string{"sdb", "tizen"}) {
		t.Errorf("executables = %v", c.HostProbe.Executables)
	}
	if !slices.Equal(c.HostProbe.Args, []string{"version"}) {
		t.Errorf("args = %v", c.HostProbe.Args)
	}
}
