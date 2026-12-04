package android

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
)

func TestPlatformFromCharacteristics(t *testing.T) {
	for in, want := range map[string]driver.Platform{
		"tv":             driver.AndroidTV,
		"tv,nosdcard":    driver.AndroidTV,
		"nosdcard, TV":   driver.AndroidTV,
		"nosdcard":       driver.Android,
		"tablet,sdcard":  driver.Android,
		"television":     driver.Android,
		"":               driver.Android,
		"emulator,tvbox": driver.Android,
	} {
		if got := platformFromCharacteristics(in); got != want {
			t.Errorf("%q -> %s, want %s", in, got, want)
		}
	}
}

func TestDetectPlatform(t *testing.T) {
	const tvFeatures = "feature:android.hardware.touchscreen\nfeature:android.hardware.type.television\nfeature:android.software.leanback\n"
	for name, tc := range map[string]struct {
		chars, features string
		featuresErr     bool
		want            driver.Platform
	}{
		"characteristics say tv":           {"tv,nosdcard\n", "", true, driver.AndroidTV},
		"tv emulator image":                {"emulator\n", tvFeatures, false, driver.AndroidTV},
		"phone":                            {"nosdcard\n", "feature:android.hardware.touchscreen\n", false, driver.Android},
		"phone emulator":                   {"emulator\n", "feature:android.software.leanback_extra\n", false, driver.Android},
		"feature list fails on a phone":    {"emulator\n", "", true, driver.Android},
		"leanback alone is not television": {"emulator\n", "feature:android.software.leanback\n", false, driver.Android},
	} {
		runner := &driverFakeRunner{handler: func(_ context.Context, args []string) ([]byte, []byte, error) {
			switch strings.Join(args, " ") {
			case "-s emulator-5580 shell getprop ro.build.characteristics":
				return []byte(tc.chars), nil, nil
			case "-s emulator-5580 shell pm list features":
				if tc.featuresErr {
					return nil, []byte("error"), errors.New("exit status 1")
				}
				return []byte(tc.features), nil, nil
			}
			t.Errorf("%s: unexpected adb call: %v", name, args)
			return nil, nil, nil
		}}
		got, err := DetectPlatform(context.Background(), NewADB("adb", runner), "emulator-5580")
		if err != nil || got != tc.want {
			t.Errorf("%s: got %s, %v want %s", name, got, err, tc.want)
		}
	}
	// A failing getprop is an error, not a guess.
	bad := &driverFakeRunner{handler: func(context.Context, []string) ([]byte, []byte, error) {
		return nil, []byte("closed"), errors.New("exit status 1")
	}}
	if _, err := DetectPlatform(context.Background(), NewADB("adb", bad), "emulator-5580"); err == nil {
		t.Error("getprop failure must be an error")
	}
}

func TestCapabilitiesTVAndPhone(t *testing.T) {
	type want struct {
		status driver.CapabilityStatus
		reason string
	}
	phone := map[driver.CapabilityName]want{
		driver.CapTap:               {driver.StatusSupported, ""},
		driver.CapLongPress:         {driver.StatusSupported, ""},
		driver.CapPhysicalSwipe:     {driver.StatusSupported, ""},
		driver.CapLogicalNavigation: {driver.StatusSupported, ""},
		driver.CapDPad:              {driver.StatusSupported, ""},
		driver.CapFocus:             {driver.StatusLimited, "focus from accessibility tree"},
	}
	tv := map[driver.CapabilityName]want{
		driver.CapTap:               {driver.StatusLimited, "touch is emulator-only on TV; use dpad"},
		driver.CapLongPress:         {driver.StatusLimited, "touch is emulator-only on TV; use dpad"},
		driver.CapPhysicalSwipe:     {driver.StatusUnsupported, "no touch screen on TV"},
		driver.CapLogicalNavigation: {driver.StatusUnsupported, "no logical navigation on TV; use dpad"},
		driver.CapDPad:              {driver.StatusSupported, ""},
		driver.CapFocus:             {driver.StatusSupported, ""},
	}
	for platform, table := range map[driver.Platform]map[driver.CapabilityName]want{driver.Android: phone, driver.AndroidTV: tv} {
		caps, err := New(Config{Platform: platform}).Capabilities(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if err := caps.Validate(); err != nil {
			t.Fatalf("%s: %v", platform, err)
		}
		for name, w := range table {
			if got := caps.Get(name); got.Status != w.status || got.Reason != w.reason {
				t.Errorf("%s %s = %+v, want %+v", platform, name, got, w)
			}
		}
		// Everything else is the same on both.
		for _, name := range []driver.CapabilityName{driver.CapTree, driver.CapFill, driver.CapScreenshot, driver.CapAppInstall, driver.CapAppReset} {
			if got := caps.Get(name); got.Status != driver.StatusSupported {
				t.Errorf("%s %s = %+v, want supported", platform, name, got)
			}
		}
	}
}

func TestPressKeyDpadCodesAndRepeatOnTV(t *testing.T) {
	var keycodes []int
	uia2, _ := newDriverTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/wd/hub/session/sess-1/appium/device/press_keycode" {
			var body struct {
				Keycode int `json:"keycode"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			keycodes = append(keycodes, body.Keycode)
			writeUIA2JSON(w, nil)
			return
		}
		http.NotFound(w, r)
	})
	d := New(Config{Platform: driver.AndroidTV, Serial: "emulator-5580", UIA2: uia2})
	for _, step := range []struct {
		key    string
		repeat int
		want   []int
	}{
		{"UP", 0, []int{19}}, {"DOWN", 3, []int{20, 20, 20}}, {"LEFT", 1, []int{21}}, {"RIGHT", 2, []int{22, 22}},
		{"SELECT", 1, []int{23}}, {"BACK", 1, []int{4}}, {"HOME", 1, []int{3}},
	} {
		keycodes = nil
		if _, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindPressKey, Key: step.key, Repeat: step.repeat}); err != nil {
			t.Fatalf("%s: %v", step.key, err)
		}
		if len(keycodes) != len(step.want) {
			t.Fatalf("%s x%d: keycodes = %v, want %v", step.key, step.repeat, keycodes, step.want)
		}
		for i, c := range step.want {
			if keycodes[i] != c {
				t.Errorf("%s: keycodes = %v, want %v", step.key, keycodes, step.want)
			}
		}
	}
}
