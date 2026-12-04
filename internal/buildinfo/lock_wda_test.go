package buildinfo_test

import (
	"slices"
	"testing"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
)

func TestShippedLockHasWDA(t *testing.T) {
	lock, err := buildinfo.LoadLock(fahis.DriversLock)
	if err != nil {
		t.Fatal(err)
	}
	c, ok := lock.Component("appium-webdriveragent")
	if !ok {
		t.Fatal("missing appium-webdriveragent")
	}
	if c.Policy != "download_by_user" {
		t.Errorf("policy = %q, want download_by_user", c.Policy)
	}
	if !slices.Equal(c.HostCompat, []string{"darwin"}) {
		t.Errorf("hostCompat = %v, want [darwin]", c.HostCompat)
	}
}
