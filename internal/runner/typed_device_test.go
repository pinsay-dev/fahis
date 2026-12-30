package runner

import (
	"testing"

	"github.com/pinsay-dev/fahis/internal/target"
)

// Two targets on one device share what was typed there; two cloud phones of one model do not.
func TestTypedDevice(t *testing.T) {
	cloud := func(id string) *target.Opened {
		return &target.Opened{Serial: "Galaxy S23", Cloud: &target.CloudInfo{Provider: "testingbot", SessionID: id}}
	}
	if a, b := typedDevice(cloud("one"), "t"), typedDevice(cloud("two"), "t"); a == b {
		t.Errorf("two cloud phones are both %q", a)
	}
	if a, b := typedDevice(cloud("one"), "t"), typedDevice(cloud("one"), "u"); a != b {
		t.Errorf("one cloud phone is %q and %q", a, b)
	}
	local := &target.Opened{Serial: "emulator-5580"}
	if a, b := typedDevice(local, "t"), typedDevice(local, "u"); a != b {
		t.Errorf("one device is %q and %q", a, b)
	}
	if a, b := typedDevice(&target.Opened{}, "t"), typedDevice(&target.Opened{}, "u"); a == b {
		t.Errorf("two targets without a serial are both %q", a)
	}
}
