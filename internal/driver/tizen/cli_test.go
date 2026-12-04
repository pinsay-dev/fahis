package tizen

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

type call struct {
	Name string
	Args []string
}

type fakeRunner struct {
	mu    sync.Mutex
	calls []call
	reply func(c call) (string, string, error)
}

func (f *fakeRunner) Run(_ context.Context, name string, args []string, _ io.Reader) ([]byte, []byte, error) {
	c := call{name, append([]string(nil), args...)}
	f.mu.Lock()
	f.calls = append(f.calls, c)
	f.mu.Unlock()
	if f.reply == nil {
		return nil, nil, nil
	}
	o, e, err := f.reply(c)
	return []byte(o), []byte(e), err
}

func (f *fakeRunner) got() []call {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]call(nil), f.calls...)
}

func fakeLook(name string) (string, error) {
	if runtime.GOOS == "windows" {
		return "/fake/" + name + ".exe", nil
	}
	return "/fake/" + name, nil
}

func fakePath(name string) string { p, _ := fakeLook(name); return p }

func testCLI(r *fakeRunner) CLI { return CLI{Run: r, LookPath: fakeLook} }

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func replyWith(out string) func(call) (string, string, error) {
	return func(call) (string, string, error) { return out, "", nil }
}

func wantCalls(t *testing.T, r *fakeRunner, want ...call) {
	t.Helper()
	if got := r.got(); !reflect.DeepEqual(got, want) {
		t.Fatalf("calls\n got %v\nwant %v", got, want)
	}
}

func wantCode(t *testing.T, err error, code errcode.Code) {
	t.Helper()
	if errcode.CodeOf(err) != code {
		t.Fatalf("got %v (%s), want %s", err, errcode.CodeOf(err), code)
	}
}

const (
	testSerial = "0000d85900006200"
	testApp    = driver.AppID("FahisDemo0.demoweb")
)

func TestVersions(t *testing.T) {
	r := &fakeRunner{reply: func(c call) (string, string, error) {
		if c.Name == fakePath("sdb") {
			return fixture(t, "sdb_version.txt"), "", nil
		}
		return "", fixture(t, "tizen_version.txt"), nil // version may print on stderr
	}}
	v, err := testCLI(r).Versions(context.Background())
	if err != nil || v != (ToolVersions{SDB: "4.2.19", TizenCLI: "6.1.2"}) {
		t.Fatalf("v=%+v err=%v", v, err)
	}
	wantCalls(t, r, call{fakePath("sdb"), []string{"version"}}, call{fakePath("tizen"), []string{"version"}})
}

func TestVersionsMissingTool(t *testing.T) {
	for _, missing := range []string{"sdb", "tizen"} {
		r := &fakeRunner{reply: replyWith("v 1.2.3")}
		c := CLI{Run: r, LookPath: func(n string) (string, error) {
			if n == missing {
				return "", errors.New("not found")
			}
			return fakePath(n), nil
		}}
		_, err := c.Versions(context.Background())
		wantCode(t, err, errcode.UnavailableFeature)
		if !strings.Contains(err.Error(), missing) {
			t.Fatalf("error %q does not name %s", err, missing)
		}
	}
}

func TestVersionsGarbage(t *testing.T) {
	r := &fakeRunner{reply: replyWith(fixture(t, "garbage_version.txt"))}
	_, err := testCLI(r).Versions(context.Background())
	wantCode(t, err, errcode.DriverError)
}

func TestDevices(t *testing.T) {
	r := &fakeRunner{reply: replyWith(fixture(t, "devices.txt"))}
	devs, err := testCLI(r).Devices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []driver.Device{
		{ID: testSerial, Platform: driver.Tizen, State: "device", Name: "UN55TV"},
		{ID: "emulator-26101", Platform: driver.Tizen, State: "device", Name: "t-1031-1", Virtual: true},
	}
	if !reflect.DeepEqual(devs, want) {
		t.Fatalf("got %+v", devs)
	}
	wantCalls(t, r, call{fakePath("sdb"), []string{"devices"}})
}

func TestDevicesEmptyAndUnauthorized(t *testing.T) {
	r := &fakeRunner{reply: replyWith(fixture(t, "devices_empty.txt"))}
	devs, err := testCLI(r).Devices(context.Background())
	if err != nil || len(devs) != 0 {
		t.Fatalf("devs=%v err=%v", devs, err)
	}
	r = &fakeRunner{reply: replyWith(fixture(t, "devices_unauthorized.txt"))}
	devs, err = testCLI(r).Devices(context.Background())
	if err != nil || len(devs) != 1 || devs[0].State != "unauthorized" || devs[0].Virtual {
		t.Fatalf("devs=%+v err=%v", devs, err)
	}
}

func TestLaunchTerminateForwardArgv(t *testing.T) {
	r := &fakeRunner{}
	c := testCLI(r)
	ctx := context.Background()
	for _, err := range []error{
		c.Launch(ctx, testSerial, testApp),
		c.Terminate(ctx, testSerial, testApp),
		c.Forward(ctx, testSerial, 9222, 34567),
		c.RemoveForward(ctx, testSerial, 9222),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	wantCalls(t, r,
		call{fakePath("sdb"), []string{"-s", testSerial, "shell", "0", "execute", "FahisDemo0.demoweb"}},
		call{fakePath("sdb"), []string{"-s", testSerial, "shell", "0", "kill", "FahisDemo0"}},
		call{fakePath("sdb"), []string{"-s", testSerial, "forward", "tcp:9222", "tcp:34567"}},
		call{fakePath("sdb"), []string{"-s", testSerial, "forward", "--remove", "tcp:9222"}},
	)
}

func TestDebugLaunch(t *testing.T) {
	r := &fakeRunner{reply: replyWith(fixture(t, "debug_launch.txt"))}
	port, err := testCLI(r).DebugLaunch(context.Background(), testSerial, testApp)
	if err != nil || port != 34567 {
		t.Fatalf("port=%d err=%v", port, err)
	}
	wantCalls(t, r, call{fakePath("sdb"), []string{"-s", testSerial, "shell", "0", "debug", "FahisDemo0.demoweb"}})
}

func TestDebugLaunchBadPorts(t *testing.T) {
	for name, out := range map[string]string{
		"no port":    fixture(t, "debug_launch_noport.txt"),
		"port zero":  "port: 0",
		"port 70000": "port: 70000",
		"six digits": "port: 100000",
	} {
		r := &fakeRunner{reply: replyWith(out)}
		_, err := testCLI(r).DebugLaunch(context.Background(), testSerial, testApp)
		if errcode.CodeOf(err) != errcode.DriverError {
			t.Errorf("%s: got %v", name, err)
		}
	}
	r := &fakeRunner{reply: replyWith(strings.Repeat("x", 500))}
	_, err := testCLI(r).DebugLaunch(context.Background(), testSerial, testApp)
	if err == nil || len(err.Error()) > 400 || strings.Contains(err.Error(), strings.Repeat("x", 201)) {
		t.Fatalf("output not bounded: %v", err)
	}
}

func TestInvalidInputsRejectedBeforeRunning(t *testing.T) {
	r := &fakeRunner{}
	c := testCLI(r)
	ctx := context.Background()
	badSerials := []string{"", "a b", "x;rm", "a/b", strings.Repeat("a", 65), "é"}
	badApps := []driver.AppID{"", "short.app", "FahisDemo0", "FahisDemo0.", "FahisDemo0.a b", "FahisDemo0.a-b", "Fahis-Demo0.demoweb", driver.AppID("FahisDemo0." + strings.Repeat("a", 53))}
	for _, s := range badSerials {
		wantCode(t, c.Launch(ctx, s, testApp), errcode.InvalidInput)
		wantCode(t, c.Terminate(ctx, s, testApp), errcode.InvalidInput)
		wantCode(t, c.Forward(ctx, s, 1, 2), errcode.InvalidInput)
		wantCode(t, c.RemoveForward(ctx, s, 1), errcode.InvalidInput)
		_, err := c.DebugLaunch(ctx, s, testApp)
		wantCode(t, err, errcode.InvalidInput)
		wantCode(t, c.Install(ctx, s, driver.AppArtifact{Path: "x.wgt", ID: testApp}), errcode.InvalidInput)
	}
	for _, a := range badApps {
		wantCode(t, c.Launch(ctx, testSerial, a), errcode.InvalidInput)
		wantCode(t, c.Terminate(ctx, testSerial, a), errcode.InvalidInput)
		_, err := c.DebugLaunch(ctx, testSerial, a)
		wantCode(t, err, errcode.InvalidInput)
		wantCode(t, c.Install(ctx, testSerial, driver.AppArtifact{Path: "x.wgt", ID: a}), errcode.InvalidInput)
	}
	for _, p := range []int{0, -1, 65536} {
		wantCode(t, c.Forward(ctx, testSerial, p, 1), errcode.InvalidInput)
		wantCode(t, c.Forward(ctx, testSerial, 1, p), errcode.InvalidInput)
		wantCode(t, c.RemoveForward(ctx, testSerial, p), errcode.InvalidInput)
	}
	if n := len(r.got()); n != 0 {
		t.Fatalf("%d commands ran", n)
	}
}

func TestToolFailureIsBounded(t *testing.T) {
	r := &fakeRunner{reply: func(call) (string, string, error) {
		return "", strings.Repeat("e", 500), errors.New("exit status 1")
	}}
	err := testCLI(r).Launch(context.Background(), testSerial, testApp)
	wantCode(t, err, errcode.DriverError)
	if len(err.Error()) > 400 {
		t.Fatalf("error too long: %d", len(err.Error()))
	}
}

func TestOutputCap(t *testing.T) {
	r := &fakeRunner{reply: replyWith(strings.Repeat("a", outputCap+1))}
	_, err := testCLI(r).Devices(context.Background())
	wantCode(t, err, errcode.ResourceLimit)
}

func TestAppsReset(t *testing.T) {
	a := Apps{CLI: testCLI(&fakeRunner{}), Serial: testSerial}
	wantCode(t, a.Reset(context.Background(), testApp), errcode.UnsupportedCapability)
}

func TestInstallArgvAndAppsDelegation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "demo.wgt")
	writeWGT(t, path, demoConfig(t), nil)
	r := &fakeRunner{}
	a := Apps{CLI: testCLI(r), Serial: testSerial}
	ctx := context.Background()
	if err := a.Install(ctx, driver.AppArtifact{Path: path, ID: testApp}); err != nil {
		t.Fatal(err)
	}
	if err := a.Launch(ctx, testApp); err != nil {
		t.Fatal(err)
	}
	if err := a.Terminate(ctx, testApp); err != nil {
		t.Fatal(err)
	}
	abs, _ := filepath.Abs(path)
	wantCalls(t, r,
		call{fakePath("tizen"), []string{"install", "-n", "demo.wgt", "-s", testSerial, "--", filepath.Dir(abs)}},
		call{fakePath("sdb"), []string{"-s", testSerial, "shell", "0", "execute", "FahisDemo0.demoweb"}},
		call{fakePath("sdb"), []string{"-s", testSerial, "shell", "0", "kill", "FahisDemo0"}},
	)
}
