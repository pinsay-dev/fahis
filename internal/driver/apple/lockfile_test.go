package apple

import (
	"testing"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
)

func TestWDASourceMatchesDriversLock(t *testing.T) {
	lock, err := buildinfo.LoadLock(fahis.DriversLock)
	if err != nil {
		t.Fatal(err)
	}
	c, ok := lock.Component("appium-webdriveragent")
	if !ok {
		t.Fatal("drivers.lock.json has no appium-webdriveragent component")
	}
	if c.Version != WDASource.Version || c.URL != WDASource.URL || c.SHA256 != WDASource.SHA256 ||
		c.Size != WDASource.Size || c.Source != WDASource.Source || c.License != WDASource.License {
		t.Errorf("lock %+v does not match WDASource %+v", c, WDASource)
	}
}
