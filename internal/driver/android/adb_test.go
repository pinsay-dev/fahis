package android

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

type recordedCall struct {
	name  string
	args  []string
	stdin string
}

type scriptedResult struct {
	stdout []byte
	stderr []byte
	err    error
}

type fakeRunner struct {
	calls   []recordedCall
	results []scriptedResult
}

func (f *fakeRunner) Run(_ context.Context, name string, args []string, stdin io.Reader) ([]byte, []byte, error) {
	var in string
	if stdin != nil {
		b, _ := io.ReadAll(stdin)
		in = string(b)
	}
	cp := append([]string(nil), args...)
	f.calls = append(f.calls, recordedCall{name: name, args: cp, stdin: in})
	if len(f.results) == 0 {
		return nil, nil, nil
	}
	res := f.results[0]
	f.results = f.results[1:]
	return res.stdout, res.stderr, res.err
}

func TestDevices(t *testing.T) {
	fixturePath := filepath.Join("..", "..", "..", "testdata", "android", "adb", "devices_l.txt")
	data, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	fake := &fakeRunner{
		results: []scriptedResult{{stdout: data}},
	}
	adb := NewADB("/usr/bin/adb", fake)

	got, err := adb.Devices(context.Background())
	if err != nil {
		t.Fatalf("Devices: %v", err)
	}

	want := []driver.Device{
		{
			ID:        "emulator-5554",
			Platform:  driver.Android,
			State:     "device",
			Model:     "sdk_gphone64_arm64",
			Product:   "sdk_gphone64_arm64",
			Transport: "1",
			Virtual:   true,
		},
		{
			ID:        "R58N12345",
			Platform:  driver.Android,
			State:     "unauthorized",
			Transport: "2",
			Virtual:   false,
		},
		{
			ID:        "192.168.1.20:5555",
			Platform:  driver.Android,
			State:     "offline",
			Transport: "3",
			Virtual:   false,
		},
	}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Devices mismatch:\ngot:  %+v\nwant: %+v", got, want)
	}
	if len(fake.calls) != 1 || !reflect.DeepEqual(fake.calls[0].args, []string{"devices", "-l"}) {
		t.Fatalf("unexpected adb call: %+v", fake.calls)
	}
}

func TestQuoteRemote(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{in: "abc", want: "abc"},
		{in: "a b", want: "'a b'"},
		{in: "it's", want: `'it'\''s'`},
		{in: "مرحبا", want: "'مرحبا'"},
		{in: "$(reboot)", want: "'$(reboot)'"},
		{in: "`id`", want: "'`id`'"},
		{in: "a;b", want: "'a;b'"},
		{in: "", want: "''"},
	}

	for _, tc := range tests {
		if got := QuoteRemote(tc.in); got != tc.want {
			t.Errorf("QuoteRemote(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestShell(t *testing.T) {
	fake := &fakeRunner{}
	adb := NewADB("adb", fake)

	if _, err := adb.Shell(context.Background(), "S", "am", "start", "-n", "a/.B"); err != nil {
		t.Fatalf("Shell: %v", err)
	}
	want1 := []string{"-s", "S", "shell", "am start -n a/.B"}
	if !reflect.DeepEqual(fake.calls[0].args, want1) {
		t.Fatalf("Shell argv = %q, want %q", fake.calls[0].args, want1)
	}

	if _, err := adb.Shell(context.Background(), "S", "am", "start", "-n", "a/.B", "x y"); err != nil {
		t.Fatalf("Shell with spaces: %v", err)
	}
	want2 := []string{"-s", "S", "shell", "am start -n a/.B 'x y'"}
	if !reflect.DeepEqual(fake.calls[1].args, want2) {
		t.Fatalf("Shell with spaces argv = %q, want %q", fake.calls[1].args, want2)
	}

	if _, err := adb.Shell(context.Background(), "S", "x y"); err != nil {
		t.Fatalf("Shell single quoted arg: %v", err)
	}
	want3 := []string{"-s", "S", "shell", "'x y'"}
	if !reflect.DeepEqual(fake.calls[2].args, want3) {
		t.Fatalf("Shell single arg argv = %q, want %q", fake.calls[2].args, want3)
	}

	if _, err := adb.ShellStdin(context.Background(), "S", strings.NewReader("payload"), "cat"); err != nil {
		t.Fatalf("ShellStdin: %v", err)
	}
	if fake.calls[3].stdin != "payload" {
		t.Fatalf("ShellStdin stdin = %q, want %q", fake.calls[3].stdin, "payload")
	}
}

func TestEmptySerial(t *testing.T) {
	fake := &fakeRunner{}
	adb := NewADB("adb", fake)

	_, err := adb.Shell(context.Background(), "", "id")
	if errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("empty serial code = %q, want %q", errcode.CodeOf(err), errcode.InvalidInput)
	}
	if len(fake.calls) != 0 {
		t.Fatalf("adb should not be invoked on empty serial, got %d calls", len(fake.calls))
	}
}

func TestForwardOwnership(t *testing.T) {
	dev := newFakeDevice()
	adb := NewADB("adb", dev)
	ctx := context.Background()

	err := adb.RemoveForward(ctx, "S1", "tcp:9999")
	if errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("RemoveForward non-owned code = %q, want %q", errcode.CodeOf(err), errcode.PolicyDenied)
	}
	if len(dev.snapshot()) != 0 {
		t.Fatalf("RemoveForward on non-owned spec ran adb: %+v", dev.snapshot())
	}

	if err := adb.Forward(ctx, "S1", "tcp:6790", "tcp:6790"); err != nil {
		t.Fatalf("Forward 1: %v", err)
	}
	if err := adb.Forward(ctx, "S2", "tcp:6791", "tcp:6790"); err != nil {
		t.Fatalf("Forward 2: %v", err)
	}
	wantFwd := []string{"-s", "S1", "forward", "--no-rebind", "tcp:6790", "tcp:6790"}
	if !reflect.DeepEqual(dev.snapshot()[0], wantFwd) {
		t.Fatalf("forward argv = %q, want %q", dev.snapshot()[0], wantFwd)
	}

	// Wrong serial for an owned local spec is also denied without running adb.
	if err := adb.RemoveForward(ctx, "S2", "tcp:6790"); errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("RemoveForward wrong serial code = %q, want %q", errcode.CodeOf(err), errcode.PolicyDenied)
	}
	if n := len(dev.snapshot()); n != 2 {
		t.Fatalf("expected 2 calls before RemoveOwnedForwards, got %d", n)
	}

	if err := adb.RemoveOwnedForwards(ctx); err != nil {
		t.Fatalf("RemoveOwnedForwards: %v", err)
	}
	isRemove := func(c []string) bool { return argsHave(c, "forward", "--remove") }
	if n := dev.countCalls(isRemove); n != 2 {
		t.Fatalf("remove calls = %d, want 2: %v", n, dev.snapshot())
	}
	if len(dev.forwards) != 0 {
		t.Fatalf("forwards left: %v", dev.forwards)
	}

	// Subsequent RemoveOwnedForwards does nothing.
	before := len(dev.snapshot())
	if err := adb.RemoveOwnedForwards(ctx); err != nil {
		t.Fatalf("second RemoveOwnedForwards: %v", err)
	}
	if len(dev.snapshot()) != before {
		t.Fatalf("expected no additional calls, got %v", dev.snapshot()[before:])
	}
}

// Finding 10: an explicit local endpoint that is already bound is never taken over and never becomes "owned".
func TestForwardNeverRebindsExistingEndpoint(t *testing.T) {
	dev := newFakeDevice()
	dev.forwards["tcp:7000"] = fakeFwd{"other-serial", "tcp:1234"}
	adb := NewADB("adb", dev)
	ctx := context.Background()

	if err := adb.Forward(ctx, "S1", "tcp:7000", "tcp:6790"); err == nil {
		t.Fatal("Forward over an existing endpoint succeeded")
	}
	if f, _ := dev.forward("tcp:7000"); f.serial != "other-serial" || f.remote != "tcp:1234" {
		t.Fatalf("existing forward was taken over: %+v", f)
	}
	if err := adb.RemoveOwnedForwards(ctx); err != nil {
		t.Fatalf("RemoveOwnedForwards: %v", err)
	}
	if _, ok := dev.forward("tcp:7000"); !ok {
		t.Fatal("cleanup removed somebody else's forward")
	}
}

// Finding 10: adb allocates the port; the exact mapping is owned. When another client replaces the mapping on that
// local port, cleanup leaves it in place.
func TestForwardAnyAndReplacedMappingIsLeftAlone(t *testing.T) {
	dev := newFakeDevice()
	adb := NewADB("adb", dev)
	ctx := context.Background()

	port, err := adb.ForwardAny(ctx, "S1", "tcp:6790")
	if err != nil {
		t.Fatalf("ForwardAny: %v", err)
	}
	want := []string{"-s", "S1", "forward", "--no-rebind", "tcp:0", "tcp:6790"}
	if !reflect.DeepEqual(dev.snapshot()[0], want) {
		t.Fatalf("argv = %q, want %q", dev.snapshot()[0], want)
	}
	local := fmt.Sprintf("tcp:%d", port)
	if f, ok := dev.forward(local); !ok || f.serial != "S1" || f.remote != "tcp:6790" {
		t.Fatalf("forward for printed port %d missing: %+v", port, dev.forwards)
	}

	// Another client takes over the same local endpoint.
	dev.mu.Lock()
	dev.forwards[local] = fakeFwd{"S9", "tcp:5000"}
	dev.mu.Unlock()

	err = adb.RemoveForward(ctx, "S1", local)
	if errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("code = %v, want POLICY_DENIED (err=%v)", errcode.CodeOf(err), err)
	}
	if n := dev.countCalls(func(c []string) bool { return argsHave(c, "forward", "--remove") }); n != 0 {
		t.Fatalf("removed a forward we no longer own: %v", dev.snapshot())
	}
	if f, _ := dev.forward(local); f.serial != "S9" {
		t.Fatalf("other client's mapping changed: %+v", f)
	}
	// It is no longer ours, so RemoveOwnedForwards does not touch it.
	if err := adb.RemoveOwnedForwards(ctx); err != nil {
		t.Fatalf("RemoveOwnedForwards: %v", err)
	}
}

func TestFindADB(t *testing.T) {
	fahisHome := t.TempDir()
	fakeADB := filepath.Join(fahisHome, "android-sdk", "platform-tools", "adb")
	if err := os.MkdirAll(filepath.Dir(fakeADB), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(fakeADB, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write fake adb: %v", err)
	}

	pathDir := t.TempDir()
	pathADB := filepath.Join(pathDir, "adb")
	if err := os.WriteFile(pathADB, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("write path adb: %v", err)
	}
	t.Setenv("PATH", pathDir)

	env := func(k string) string {
		if k == "FAHIS_HOME" {
			return fahisHome
		}
		return ""
	}

	got, err := FindADB(env, "darwin", t.TempDir())
	if err != nil {
		t.Fatalf("FindADB: %v", err)
	}
	if got != fakeADB {
		t.Fatalf("FindADB = %q, want %q", got, fakeADB)
	}

	// When nothing exists anywhere, returns UnsupportedCapability.
	t.Setenv("PATH", t.TempDir())
	_, err = FindADB(func(string) string { return "" }, "linux", t.TempDir())
	if errcode.CodeOf(err) != errcode.UnsupportedCapability {
		t.Fatalf("FindADB missing code = %q, want %q", errcode.CodeOf(err), errcode.UnsupportedCapability)
	}
}

func TestFindADBDefaultFahisHome(t *testing.T) {
	bin, goos := "adb", "linux"
	if runtime.GOOS == "windows" {
		bin, goos = "adb.exe", "windows"
	}
	userHome := t.TempDir()
	managed := filepath.Join(userHome, ".fahis", "android-sdk", "platform-tools", bin)
	if err := os.MkdirAll(filepath.Dir(managed), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(managed, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())

	onlyHome := func(k string) string {
		if k == "HOME" {
			return userHome
		}
		return ""
	}
	got, err := FindADB(onlyHome, goos, t.TempDir())
	if err != nil || got != managed {
		t.Fatalf("FindADB = %q, %v; want %q", got, err, managed)
	}
	// The home parameter alone also finds it.
	got, err = FindADB(func(string) string { return "" }, goos, userHome)
	if err != nil || got != managed {
		t.Fatalf("FindADB via home param = %q, %v; want %q", got, err, managed)
	}

	// An explicit FAHIS_HOME wins: the default home is not used.
	other := t.TempDir()
	explicit := func(k string) string {
		switch k {
		case "HOME":
			return userHome
		case "FAHIS_HOME":
			return other
		}
		return ""
	}
	if got, err := FindADB(explicit, goos, userHome); err == nil {
		t.Fatalf("FindADB with explicit FAHIS_HOME = %q, want not found", got)
	}
}

func TestErrorsAndHelpers(t *testing.T) {
	t.Run("non-zero exit", func(t *testing.T) {
		fake := &fakeRunner{
			results: []scriptedResult{{
				stderr: []byte("error: device offline\n"),
				err:    errors.New("exit status 1"),
			}},
		}
		adb := NewADB("adb", fake)
		_, err := adb.GetProp(context.Background(), "S1", "ro.build.version.sdk")
		e, ok := errcode.As(err)
		if !ok || e.Code != errcode.DriverError {
			t.Fatalf("err = %v, want DriverError", err)
		}
		if e.Message != "adb shell: error: device offline" {
			t.Fatalf("message = %q, want %q", e.Message, "adb shell: error: device offline")
		}
	})

	t.Run("deadline exceeded", func(t *testing.T) {
		fake := &fakeRunner{
			results: []scriptedResult{{err: context.DeadlineExceeded}},
		}
		adb := NewADB("adb", fake)
		_, err := adb.ExecOut(context.Background(), "S1", "screencap", "-p")
		e, ok := errcode.As(err)
		if !ok || e.Code != errcode.ActionTimeout || e.Outcome != errcode.Unknown {
			t.Fatalf("err = %+v, want ActionTimeout with Outcome unknown", err)
		}
	})

	t.Run("install and getprop", func(t *testing.T) {
		fake := &fakeRunner{
			results: []scriptedResult{
				{},
				{stdout: []byte("35\n")},
			},
		}
		adb := NewADB("adb", fake)
		if err := adb.Install(context.Background(), "S1", "/tmp/app.apk", true, true); err != nil {
			t.Fatalf("Install: %v", err)
		}
		wantInstall := []string{"-s", "S1", "install", "-r", "-g", "/tmp/app.apk"}
		if !reflect.DeepEqual(fake.calls[0].args, wantInstall) {
			t.Fatalf("Install argv = %q, want %q", fake.calls[0].args, wantInstall)
		}
		val, err := adb.GetProp(context.Background(), "S1", "ro.build.version.sdk")
		if err != nil {
			t.Fatalf("GetProp: %v", err)
		}
		if val != "35" {
			t.Fatalf("GetProp = %q, want %q", val, "35")
		}
	})
}

func TestADBUninstall(t *testing.T) {
	ctx := context.Background()

	t.Run("ok", func(t *testing.T) {
		dev := newFakeDevice()
		dev.installed["pkg.x"] = []byte("apk")
		adb := NewADB("adb", dev)
		if err := adb.Uninstall(ctx, "emulator-5556", "pkg.x"); err != nil {
			t.Fatalf("Uninstall: %v", err)
		}
		want := []string{"-s", "emulator-5556", "uninstall", "pkg.x"}
		if !reflect.DeepEqual(dev.snapshot()[0], want) {
			t.Fatalf("uninstall argv = %q, want %q", dev.snapshot()[0], want)
		}
		if _, ok := dev.installed["pkg.x"]; ok {
			t.Fatal("package still installed after uninstall")
		}
	})

	t.Run("stdout failure", func(t *testing.T) {
		dev := newFakeDevice()
		dev.uninstallOut = "Failure [DELETE_FAILED_INTERNAL_ERROR]"
		adb := NewADB("adb", dev)
		if err := adb.Uninstall(ctx, "emulator-5556", "pkg.x"); errcode.CodeOf(err) != errcode.DriverError {
			t.Fatalf("code = %v, want DRIVER_ERROR (err=%v)", errcode.CodeOf(err), err)
		}
	})

	t.Run("empty package", func(t *testing.T) {
		dev := newFakeDevice()
		adb := NewADB("adb", dev)
		if err := adb.Uninstall(ctx, "emulator-5556", "  "); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Fatalf("code = %v, want INVALID_INPUT (err=%v)", errcode.CodeOf(err), err)
		}
		if len(dev.snapshot()) != 0 {
			t.Fatalf("adb ran for an empty package name: %v", dev.snapshot())
		}
	})
}

func TestRunKeepsCodedRunnerError(t *testing.T) {
	coded := errcode.Wrap(errcode.UnsupportedCapability, "x", ErrNotStarted)
	adb := NewADB("adb", &fakeRunner{results: []scriptedResult{{err: coded}}})
	_, err := adb.Shell(context.Background(), "S", "pm", "grant")
	if got := errcode.CodeOf(err); got != errcode.UnsupportedCapability {
		t.Fatalf("code = %s, want UNSUPPORTED_CAPABILITY (err %v)", got, err)
	}
	if !errors.Is(err, ErrNotStarted) {
		t.Fatalf("err does not wrap ErrNotStarted: %v", err)
	}
}
