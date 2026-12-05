package target

import (
	"context"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver/android"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func TestAndroidSerialDevicePassesThrough(t *testing.T) {
	f := &fakeRunner{}
	adb := android.NewADB("adb", f)
	got, err := AndroidSerial(context.Background(), adb, config.Target{Platform: "android", Device: "R58M"})
	if err != nil || got != "R58M" {
		t.Fatalf("got %q, %v", got, err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("adb called for a device target: %v", f.calls)
	}
}

func TestAndroidSerialAVDSecondEmulatorMatches(t *testing.T) {
	f := &fakeRunner{
		devices: "emulator-5554\tdevice\nemulator-5556\tdevice\nR58M\tdevice\n",
		avds:    map[string]string{"emulator-5554": "Other_AVD", "emulator-5556": "Pixel_8"},
	}
	adb := android.NewADB("adb", f)
	got, err := AndroidSerial(context.Background(), adb, config.Target{Platform: "android", AVD: "Pixel_8"})
	if err != nil || got != "emulator-5556" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestAndroidSerialAVDNotRunning(t *testing.T) {
	f := &fakeRunner{devices: "emulator-5554\tdevice\n", avds: map[string]string{"emulator-5554": "Other_AVD"}}
	adb := android.NewADB("adb", f)
	_, err := AndroidSerial(context.Background(), adb, config.Target{Platform: "android", AVD: "Pixel_8"})
	wantCode(t, err, errcode.PrerequisiteMissing)
	if !strings.Contains(err.Error(), "the emulator for AVD \"Pixel_8\" is not running; start it with `fahis device start Pixel_8`") {
		t.Fatalf("message: %v", err)
	}
}

func TestAndroidOpenResolvesAVDBeforeLease(t *testing.T) {
	f := &fakeRunner{devices: "emulator-5554\tdevice\n", avds: map[string]string{"emulator-5554": "Other_AVD"}}
	tg := config.Target{Platform: "android", AVD: "Pixel_8", App: demoApp}
	c := cfg(map[string]config.Target{"a": tg}, demoApp)
	_, err := opener(f).Open(context.Background(), opts(t, c))
	wantCode(t, err, errcode.PrerequisiteMissing)
}
