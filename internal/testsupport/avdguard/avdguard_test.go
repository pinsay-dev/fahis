package avdguard

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestAllowed(t *testing.T) {
	for _, tc := range []struct {
		avd, list string
		want      bool
	}{
		{"Medium_Phone_API_37.0", "", true},
		{"fahis-api-34", "", true},
		{"Pixel_8", "", false},
		{"Pixel_8", "Pixel_8,Medium_Phone_API_37.0", false},
		{"Other_AVD", "", false},
		{"Other_AVD", " Other_AVD , x", true},
		{"Medium_Phone_API_37.0", "Other_AVD", false},
		{"", "", false},
		{"  ", "  ", false},
	} {
		if got := Allowed(tc.avd, tc.list); got != tc.want {
			t.Errorf("Allowed(%q, %q) = %v, want %v", tc.avd, tc.list, got, tc.want)
		}
	}
}

type fakeAdb struct {
	avd   string
	err   error
	calls [][]string
}

func (f *fakeAdb) run(_ context.Context, args ...string) ([]byte, error) {
	f.calls = append(f.calls, args)
	return []byte(f.avd + "\r\nOK\r\n"), f.err
}

func TestRequireRefusesBeforeAnyOtherCommand(t *testing.T) {
	t.Setenv(AllowlistEnv, "")
	for _, avd := range []string{"Pixel_8", "Other_AVD", ""} {
		f := &fakeAdb{avd: avd}
		err := Require(context.Background(), f.run, "emulator-5554", "")
		if err == nil || !strings.Contains(err.Error(), "refusing device emulator-5554") {
			t.Fatalf("avd %q: err = %v, want refusal", avd, err)
		}
		if len(f.calls) != 1 || strings.Join(f.calls[0], " ") != "-s emulator-5554 emu avd name" {
			t.Fatalf("avd %q: calls = %v, want only the AVD name query", avd, f.calls)
		}
	}
}

func TestRequireRefusesPixel8EvenWhenListed(t *testing.T) {
	f := &fakeAdb{avd: "Pixel_8"}
	if err := Require(context.Background(), f.run, "emulator-5554", "Pixel_8"); err == nil {
		t.Fatal("Pixel_8 allowed")
	}
}

func TestRequireUnreadableAVDIsRefused(t *testing.T) {
	f := &fakeAdb{err: errors.New("offline")}
	f.avd = ""
	if err := Require(context.Background(), f.run, "emulator-5580", ""); err == nil {
		t.Fatal("unidentifiable device allowed")
	}
	if err := Require(context.Background(), f.run, " ", ""); err == nil || len(f.calls) != 1 {
		t.Fatalf("empty serial: err %v, calls %v", err, f.calls)
	}
}

func TestRequireAllowsListedAVD(t *testing.T) {
	t.Setenv(AllowlistEnv, "")
	f := &fakeAdb{avd: "Medium_Phone_API_37.0"}
	if err := Require(context.Background(), f.run, "emulator-5580", ""); err != nil {
		t.Fatal(err)
	}
	t.Setenv(AllowlistEnv, "Custom")
	if err := Require(context.Background(), f.run, "emulator-5580", ""); err == nil {
		t.Fatal("env allowlist ignored")
	}
}

func TestRequireName(t *testing.T) {
	t.Setenv(AllowlistEnv, "")
	if err := RequireName("fahis-api-34"); err != nil {
		t.Fatal(err)
	}
	if err := RequireName("Pixel_8"); err == nil {
		t.Fatal("Pixel_8 allowed")
	}
}
