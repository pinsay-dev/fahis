package testingbot_test

import (
	"context"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/testingbot"
	"github.com/pinsay-dev/fahis/internal/testingbot/tbtest"
)

func TestResolveGlobAndVersionDotZero(t *testing.T) {
	s := tbtest.New(t)
	sel, err := testingbot.Resolve(context.Background(), newAPI(s), "android", config.TestingBot{Device: "Galaxy S2*", Version: "13"})
	if err != nil || sel.Device.ID != 23 || sel.Matches != 1 || sel.AllBusy {
		t.Fatalf("Resolve = %+v, %v", sel, err)
	}
}

func TestResolveCaseInsensitiveAllBusy(t *testing.T) {
	s := tbtest.New(t)
	sel, err := testingbot.Resolve(context.Background(), newAPI(s), "android", config.TestingBot{Device: "pixel 8"})
	if err != nil || sel.Device.ID != 46 || !sel.AllBusy {
		t.Fatalf("Resolve = %+v, %v", sel, err)
	}
}

func TestResolveNoMatch(t *testing.T) {
	s := tbtest.New(t)
	_, err := testingbot.Resolve(context.Background(), newAPI(s), "android", config.TestingBot{Device: "iPhone*"})
	e := wantCode(t, err, errcode.InvalidInput)
	want := "no TestingBot android device matches device=iPhone* version=; available names: Galaxy S23, Pixel 8"
	if e.Message != want {
		t.Fatalf("message = %q, want %q", e.Message, want)
	}
}

func TestResolvePrefersAvailableThenID(t *testing.T) {
	s := tbtest.New(t)
	s.Devices = append(s.Devices,
		testingbot.Device{ID: 5, Name: "Pixel 7", PlatformName: "Android", Version: "14", Available: false},
		testingbot.Device{ID: 9, Name: "Pixel 7a", PlatformName: "Android", Version: "14", Available: true},
		testingbot.Device{ID: 7, Name: "Pixel 7 Pro", PlatformName: "Android", Version: "14", Available: true},
	)
	sel, err := testingbot.Resolve(context.Background(), newAPI(s), "android", config.TestingBot{Device: "Pixel 7*"})
	if err != nil || sel.Device.ID != 7 || sel.Matches != 3 || sel.AllBusy {
		t.Fatalf("Resolve = %+v, %v", sel, err)
	}
}

func TestResolveDeviceID(t *testing.T) {
	s := tbtest.New(t)
	sel, err := testingbot.Resolve(context.Background(), newAPI(s), "android", config.TestingBot{DeviceID: 46})
	if err != nil || sel.Device.Name != "Pixel 8" || !sel.AllBusy {
		t.Fatalf("Resolve = %+v, %v", sel, err)
	}
	last := s.Requests[len(s.Requests)-1]
	if last.Path != "/v1/devices/46" {
		t.Fatalf("last request %s", last.Path)
	}
	_, err = testingbot.Resolve(context.Background(), newAPI(s), "android", config.TestingBot{DeviceID: 999})
	e := wantCode(t, err, errcode.InvalidInput)
	if e.Message != "no TestingBot device has id 999 (fahis devices --testingbot lists them)" {
		t.Fatalf("message = %q", e.Message)
	}
}

func TestResolveDeviceIDWrongPlatform(t *testing.T) {
	s := tbtest.New(t)
	s.Devices = append(s.Devices, testingbot.Device{ID: 77, Name: "iPhone 15", PlatformName: "iOS", Version: "17"})
	_, err := testingbot.Resolve(context.Background(), newAPI(s), "android", config.TestingBot{DeviceID: 77})
	e := wantCode(t, err, errcode.InvalidInput)
	if e.Message != "TestingBot device 77 is iOS, not android" {
		t.Fatalf("message = %q", e.Message)
	}
}

func TestResolveGlobLiterals(t *testing.T) {
	s := tbtest.New(t)
	s.Devices = []testingbot.Device{
		{ID: 1, Name: "Galaxy S23 (5G) [x]", PlatformName: "Android", Version: "13.0", Available: true},
		{ID: 2, Name: "GalaxyXS23", PlatformName: "Android", Version: "13.0", Available: true},
	}
	for pat, want := range map[string]int{
		"Galaxy S23 (5G) [x]": 1,
		"Galaxy S23 (*) [*]":  1,
		"Galaxy.S23*":         0,
		"Galaxy S23 [x]*":     0,
		"Galaxy*":             2,
	} {
		sel, err := testingbot.Resolve(context.Background(), newAPI(s), "android", config.TestingBot{Device: pat})
		if want == 0 {
			if err == nil || !strings.Contains(err.Error(), "no TestingBot") {
				t.Fatalf("%q: want no match, got %+v, %v", pat, sel, err)
			}
			continue
		}
		if err != nil || sel.Matches != want {
			t.Fatalf("%q: %+v, %v", pat, sel, err)
		}
	}
}
