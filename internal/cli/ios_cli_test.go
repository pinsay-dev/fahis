package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

const (
	iosFahisUDID = "AAAAAAAA-1111-2222-3333-444444444444"
	iosOtherUDID = "B5BA5142-8940-4A41-9100-FB90BD1C3102"
	iosDownUDID  = "CCCCCCCC-1111-2222-3333-444444444444"
	iosNewUDID   = "DDDDDDDD-1111-2222-3333-444444444444"
	iosRuntime   = "com.apple.CoreSimulator.SimRuntime.iOS-27-2"
	iosApp       = "dev.test.app"
)

// iosFake answers the simctl and plutil calls the iOS commands make.
type iosFake struct {
	mu    sync.Mutex
	calls []string
	devs  []map[string]any
}

func newIOSFake() *iosFake {
	return &iosFake{devs: []map[string]any{
		{"udid": iosFahisUDID, "name": "fahis-ios-27-2", "state": "Booted", "isAvailable": true},
		{"udid": iosOtherUDID, "name": "iPhone 18 Pro", "state": "Booted", "isAvailable": true},
		{"udid": iosDownUDID, "name": "fahis-idle", "state": "Shutdown", "isAvailable": true},
	}}
}

func (f *iosFake) Run(_ context.Context, name string, args []string, _ io.Reader) ([]byte, []byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	if name == "plutil" {
		return []byte(iosApp + "\n"), nil, nil
	}
	if name != "xcrun" || len(args) < 2 || args[0] != "simctl" {
		return nil, []byte("unexpected command"), errors.New("unexpected command")
	}
	switch args[1] {
	case "list":
		switch args[3] {
		case "devices":
			b, _ := json.Marshal(map[string]any{"devices": map[string]any{iosRuntime: f.devs}})
			return b, nil, nil
		case "runtimes":
			return []byte(`{"runtimes":[{"identifier":"` + iosRuntime + `","version":"27.2","buildversion":"24B8117","name":"iOS 27.2","isAvailable":true}]}`), nil, nil
		case "devicetypes":
			return []byte(`{"devicetypes":[{"identifier":"com.apple.CoreSimulator.SimDeviceType.iPhone-17"}]}`), nil, nil
		}
	case "create":
		f.devs = append(f.devs, map[string]any{"udid": iosNewUDID, "name": args[2], "state": "Shutdown", "isAvailable": true})
		return []byte(iosNewUDID + "\n"), nil, nil
	case "boot":
		for _, d := range f.devs {
			if d["udid"] == args[2] {
				d["state"] = "Booted"
			}
		}
		return nil, nil, nil
	case "bootstatus", "install", "launch", "terminate":
		return nil, nil, nil
	}
	return nil, []byte("unexpected simctl call"), errors.New("unexpected simctl call")
}

func (f *iosFake) recorded() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

// mutations lists the simctl calls that change a simulator.
func (f *iosFake) mutations() []string {
	var out []string
	for _, c := range f.recorded() {
		for _, v := range []string{"create", "boot", "install", "launch", "terminate", "shutdown"} {
			if strings.HasPrefix(c, "xcrun simctl "+v+" ") {
				out = append(out, c)
			}
		}
	}
	return out
}

func runIOS(t *testing.T, goos string, f *iosFake, args ...string) (int, string, string) {
	t.Helper()
	isolateEnv(t)
	var stdout, stderr bytes.Buffer
	code := execute(context.Background(), append(args, "--lang", "en"), &stdout, &stderr, deps{goos: goos, appleRunner: f})
	return code, stdout.String(), stderr.String()
}

func iosConfig(t *testing.T, device string) string {
	t.Helper()
	return writeConfig(t, `{"schemaVersion":1,"allowedApps":["`+iosApp+`"],"targets":{"sim":{"platform":"ios","device":"`+device+`","app":"`+iosApp+`"}}}`)
}

func fakeApp(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "Demo.app")
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p, "Info.plist"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDevicesListsBootedIOSSimulators(t *testing.T) {
	f := newIOSFake()
	code, out, errOut := runIOS(t, "darwin", f, "devices", "--platform", "ios")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	for _, want := range []string{iosFahisUDID + "\tios\tBooted\tvirtual\tfahis-ios-27-2", iosOtherUDID + "\tios\tBooted\tvirtual\tiPhone 18 Pro"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, iosDownUDID) {
		t.Errorf("shut-down simulator listed without --all:\n%s", out)
	}
	if len(f.mutations()) != 0 {
		t.Errorf("listing mutated: %v", f.mutations())
	}

	_, out, _ = runIOS(t, "darwin", f, "devices", "--platform", "ios", "--all")
	if !strings.Contains(out, iosDownUDID) {
		t.Errorf("--all hides the shut-down simulator:\n%s", out)
	}

	_, out, _ = runIOS(t, "darwin", f, "devices", "--platform", "ios", "--json")
	var rep devicesReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil || len(rep.Devices) != 2 {
		t.Errorf("json = %s (%v)", out, err)
	}
}

func TestDevicesIOSNeedsMacOS(t *testing.T) {
	f := newIOSFake()
	code, out, _ := runIOS(t, "linux", f, "devices", "--platform", "ios")
	if code != 0 || !strings.Contains(out, "iOS simulators need a macOS host") || strings.Contains(out, "phase") {
		t.Errorf("exit %d output %q", code, out)
	}
	if len(f.recorded()) != 0 {
		t.Errorf("calls on linux: %v", f.recorded())
	}
}

func TestDeviceStartIOS(t *testing.T) {
	f := newIOSFake()
	code, _, errOut := runIOS(t, "darwin", f, "device", "start", "iPhone 18 Pro", "--platform", "ios")
	if code != errcode.ExitSecurity || !strings.Contains(errOut, "Policy denied") {
		t.Errorf("non-fahis name: exit %d stderr %q", code, errOut)
	}
	if len(f.mutations()) != 0 {
		t.Errorf("mutated: %v", f.mutations())
	}

	code, out, errOut := runIOS(t, "darwin", f, "device", "start", "fahis-fresh", "--platform", "ios")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !strings.Contains(out, iosNewUDID+"\tios\tBooted\tfahis-fresh") {
		t.Errorf("output = %q", out)
	}
	want := []string{
		"xcrun simctl create fahis-fresh com.apple.CoreSimulator.SimDeviceType.iPhone-17 " + iosRuntime,
		"xcrun simctl boot " + iosNewUDID,
	}
	got := f.mutations()
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("mutations = %v, want %v", got, want)
	}

	code, _, errOut = runIOS(t, "linux", newIOSFake(), "device", "start", "fahis-fresh", "--platform", "ios")
	if code != errcode.ExitPrerequisite || !strings.Contains(errOut, "iOS simulators need a macOS host") {
		t.Errorf("linux: exit %d stderr %q", code, errOut)
	}
}

func TestAppCommandsOnIOSSimulator(t *testing.T) {
	f := newIOSFake()
	cfg := iosConfig(t, "fahis-ios-27-2")
	app := fakeApp(t)

	for _, args := range [][]string{
		{"app", "install", app, "--config", cfg},
		{"app", "launch", iosApp, "--config", cfg},
		{"app", "stop", iosApp, "--config", cfg},
	} {
		if code, _, errOut := runIOS(t, "darwin", f, args...); code != 0 {
			t.Fatalf("%v: exit %d: %s", args, code, errOut)
		}
	}
	abs, _ := filepath.Abs(app)
	want := []string{
		"xcrun simctl install " + iosFahisUDID + " " + abs,
		"xcrun simctl launch " + iosFahisUDID + " " + iosApp,
		"xcrun simctl terminate " + iosFahisUDID + " " + iosApp,
	}
	got := f.mutations()
	if len(got) != 3 {
		t.Fatalf("mutations = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("call %d = %q, want %q", i, got[i], want[i])
		}
	}

	if code, _, errOut := runIOS(t, "darwin", f, "app", "launch", "com.other.app", "--config", cfg); code != errcode.ExitSecurity {
		t.Errorf("app outside allowedApps: exit %d stderr %q", code, errOut)
	}
}

func TestAppCommandsRefuseNonFahisSimulator(t *testing.T) {
	f := newIOSFake()
	cfg := iosConfig(t, "iPhone 18 Pro")
	app := fakeApp(t)
	for _, args := range [][]string{
		{"app", "install", app, "--config", cfg},
		{"app", "launch", iosApp, "--config", cfg},
		{"app", "stop", iosApp, "--config", cfg},
	} {
		if code, _, errOut := runIOS(t, "darwin", f, args...); code != errcode.ExitSecurity {
			t.Errorf("%v: exit %d stderr %q", args, code, errOut)
		}
	}
	if len(f.mutations()) != 0 {
		t.Errorf("mutated: %v", f.mutations())
	}
}

func TestAppCommandsOnIOSNeedMacOS(t *testing.T) {
	f := newIOSFake()
	cfg := iosConfig(t, "fahis-ios-27-2")
	for _, args := range [][]string{
		{"app", "install", fakeApp(t), "--config", cfg},
		{"app", "launch", iosApp, "--config", cfg},
		{"app", "stop", iosApp, "--config", cfg},
	} {
		code, _, errOut := runIOS(t, "linux", f, args...)
		if code != errcode.ExitPrerequisite || !strings.Contains(errOut, "iOS simulators need a macOS host") {
			t.Errorf("%v: exit %d stderr %q", args, code, errOut)
		}
	}
	if len(f.recorded()) != 0 {
		t.Errorf("calls on linux: %v", f.recorded())
	}
}

type failingADB struct{}

func (failingADB) Run(context.Context, string, []string, io.Reader) ([]byte, []byte, error) {
	return nil, []byte("adb broke"), errors.New("adb broke")
}

func runIOSNoADB(t *testing.T, f *iosFake, args ...string) (int, string, string) {
	t.Helper()
	isolateEnv(t)
	home := t.TempDir()
	adbPath := filepath.Join(home, "android-sdk", "platform-tools", "adb")
	if err := os.MkdirAll(filepath.Dir(adbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(adbPath, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	getenv := func(k string) string {
		if k == "FAHIS_HOME" {
			return home
		}
		return ""
	}
	var stdout, stderr bytes.Buffer
	code := execute(context.Background(), append(args, "--lang", "en"), &stdout, &stderr,
		deps{goos: "darwin", appleRunner: f, runner: failingADB{}, getenv: getenv})
	return code, stdout.String(), stderr.String()
}

func TestDevicesListsIOSWhenADBFails(t *testing.T) {
	code, out, errOut := runIOSNoADB(t, newIOSFake(), "devices")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !strings.Contains(out, iosFahisUDID+"\tios\tBooted\tvirtual\tfahis-ios-27-2") {
		t.Errorf("iOS row missing:\n%s", out)
	}
	if !strings.Contains(errOut, "warning: Android devices not listed:") {
		t.Errorf("no Android warning on stderr: %q", errOut)
	}

	code, _, errOut = runIOSNoADB(t, newIOSFake(), "devices", "--platform", "android")
	if code == 0 {
		t.Errorf("--platform android with adb failing exited 0 (stderr %q)", errOut)
	}
}
