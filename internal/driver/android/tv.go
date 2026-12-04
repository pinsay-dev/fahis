package android

import (
	"context"
	"strings"

	"github.com/pinsay-dev/fahis/internal/driver"
)

// DetectPlatform reads ro.build.characteristics from serial: a comma-separated list containing the word "tv"
// means Android TV (SPEC §5.2). The Google Android TV emulator images report "emulator" there, so a device whose
// characteristics do not say tv is also Android TV when it declares android.hardware.type.television. Anything
// else is a phone or tablet.
func DetectPlatform(ctx context.Context, adb *ADB, serial string) (driver.Platform, error) {
	v, err := adb.GetProp(ctx, serial, "ro.build.characteristics")
	if err != nil {
		return "", err
	}
	if platformFromCharacteristics(v) == driver.AndroidTV {
		return driver.AndroidTV, nil
	}
	// A failing feature list leaves the characteristics' answer: the device is connected and answered getprop.
	if out, err := adb.Shell(ctx, serial, "pm", "list", "features"); err == nil && hasTelevisionFeature(string(out)) {
		return driver.AndroidTV, nil
	}
	return driver.Android, nil
}

func hasTelevisionFeature(features string) bool {
	for _, line := range strings.Split(features, "\n") {
		if strings.TrimSpace(line) == "feature:android.hardware.type.television" {
			return true
		}
	}
	return false
}

func platformFromCharacteristics(v string) driver.Platform {
	for _, c := range strings.Split(v, ",") {
		if strings.EqualFold(strings.TrimSpace(c), "tv") {
			return driver.AndroidTV
		}
	}
	return driver.Android
}

// applyTVCapabilities adjusts the phone capability table for Android TV: input is the DPAD and the focused
// element; the touch screen only exists on emulators and there is no logical navigation.
func applyTVCapabilities(caps driver.Capabilities) {
	caps[driver.CapDPad] = driver.Supported()
	caps[driver.CapFocus] = driver.Supported()
	caps[driver.CapTap] = driver.Limited("touch is emulator-only on TV; use dpad")
	caps[driver.CapLongPress] = driver.Limited("touch is emulator-only on TV; use dpad")
	caps[driver.CapPhysicalSwipe] = driver.Unsupported("no touch screen on TV")
	caps[driver.CapLogicalNavigation] = driver.Unsupported("no logical navigation on TV; use dpad")
}
