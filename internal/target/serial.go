package target

import (
	"context"
	"fmt"
	"strings"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver/android"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// AndroidSerial is the adb serial of an Android target: Device when set, else the connected emulator that runs the
// target's AVD (`adb -s S emu avd name`, first line). An AVD whose emulator is not running is PREREQUISITE_MISSING.
func AndroidSerial(ctx context.Context, adb *android.ADB, t config.Target) (string, error) {
	if strings.TrimSpace(t.Device) != "" || t.AVD == "" {
		return t.Device, nil
	}
	devs, err := adb.Devices(ctx)
	if err != nil {
		return "", err
	}
	runner := adb.Runner
	if runner == nil {
		runner = android.ExecRunner{}
	}
	for _, d := range devs {
		serial := string(d.ID)
		if !strings.HasPrefix(serial, "emulator-") || d.State != "device" {
			continue
		}
		out, _, err := runner.Run(ctx, adb.Path, []string{"-s", serial, "emu", "avd", "name"}, nil)
		if err != nil {
			continue
		}
		name, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
		if strings.TrimSpace(name) == t.AVD {
			return serial, nil
		}
	}
	return "", errcode.New(errcode.PrerequisiteMissing, fmt.Sprintf("the emulator for AVD %q is not running; start it with `fahis device start %s`", t.AVD, t.AVD))
}
