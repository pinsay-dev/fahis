package webos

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
	testDevice = "tv1"
	testApp    = driver.AppID("dev.pinsay.fahis.demoweb")
)

// versionReply answers each tool's --version from its recorded file; tools in old report 3.2.5.
func versionReply(t *testing.T, old ...string) func(call) (string, string, error) {
	return func(c call) (string, string, error) {
		tool := strings.TrimSuffix(strings.TrimPrefix(c.Name, "/fake/"), ".exe")
		for _, o := range old {
			if o == tool {
				return fixture(t, "ares-version-old.txt"), "", nil
			}
		}
		return fixture(t, tool+"-version.txt"), "", nil
	}
}

func TestVersionsQualified(t *testing.T) {
	r := &fakeRunner{reply: versionReply(t)}
	v, err := testCLI(r).Versions(context.Background())
	want := ToolVersions{"3.2.6", "3.2.6", "3.2.6", "3.2.6", "3.2.6"}
	if err != nil || v != want || !v.Qualified() {
		t.Fatalf("v=%+v err=%v", v, err)
	}
	wantCalls(t, r,
		call{fakePath("ares-install"), []string{"--version"}},
		call{fakePath("ares-launch"), []string{"--version"}},
		call{fakePath("ares-inspect"), []string{"--version"}},
		call{fakePath("ares-setup-device"), []string{"--version"}},
		call{fakePath("ares-device"), []string{"--version"}},
	)
}

func TestVersionsOtherVersionIsNotAnError(t *testing.T) {
	r := &fakeRunner{reply: versionReply(t, "ares-inspect")}
	v, err := testCLI(r).Versions(context.Background())
	if err != nil || v.Inspect != "3.2.5" || v.Install != "3.2.6" || v.Qualified() {
		t.Fatalf("v=%+v err=%v", v, err)
	}
}

func TestVersionsMissingTool(t *testing.T) {
	for _, missing := range []string{toolInstall, toolLaunch, toolInspect, toolSetupDevice, toolDevice} {
		r := &fakeRunner{reply: versionReply(t)}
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
	r := &fakeRunner{reply: replyWith("no digits here")}
	_, err := testCLI(r).Versions(context.Background())
	wantCode(t, err, errcode.DriverError)
}

func TestDevicesFromRecordedTable(t *testing.T) {
	r := &fakeRunner{reply: replyWith(fixture(t, "devices.txt"))}
	devs, err := testCLI(r).Devices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []driver.Device{
		{ID: "tv2", Platform: driver.WebOS, State: "configured", Name: "tv2"},
		{ID: "tv1", Platform: driver.WebOS, State: "configured", Name: "tv1"},
		{ID: "emulator", Platform: driver.WebOS, State: "configured", Name: "emulator"},
	}
	if !reflect.DeepEqual(devs, want) {
		t.Fatalf("got %+v", devs)
	}
	wantCalls(t, r, call{fakePath("ares-setup-device"), []string{"--list"}})
}

func TestDevicesEmpty(t *testing.T) {
	r := &fakeRunner{reply: replyWith("")}
	devs, err := testCLI(r).Devices(context.Background())
	if err != nil || len(devs) != 0 || devs == nil {
		t.Fatalf("devs=%v err=%v", devs, err)
	}
}

func TestLaunchAndClose(t *testing.T) {
	r := &fakeRunner{reply: replyWith(fixture(t, "launch_ok.txt"))}
	a := Apps{CLI: testCLI(r), Device: testDevice}
	ctx := context.Background()
	if err := a.Launch(ctx, testApp); err != nil {
		t.Fatal(err)
	}
	if err := a.Terminate(ctx, testApp); err != nil {
		t.Fatal(err)
	}
	wantCalls(t, r,
		call{fakePath("ares-launch"), []string{"-d", testDevice, string(testApp)}},
		call{fakePath("ares-launch"), []string{"-d", testDevice, "--close", string(testApp)}},
	)
	wantCode(t, a.Reset(ctx, testApp), errcode.UnsupportedCapability)
}

func TestToolFailureIsDriverError(t *testing.T) {
	r := &fakeRunner{reply: func(call) (string, string, error) {
		return "", "ERR! Unable to connect to device tv1\n", errors.New("exit status 1")
	}}
	err := testCLI(r).Launch(context.Background(), testDevice, testApp)
	wantCode(t, err, errcode.DriverError)
	if !strings.Contains(err.Error(), "Unable to connect") {
		t.Fatalf("error lacks stderr snippet: %v", err)
	}
}

func TestOutputCap(t *testing.T) {
	r := &fakeRunner{reply: replyWith(strings.Repeat("x", outputCap+1))}
	wantCode(t, testCLI(r).Launch(context.Background(), testDevice, testApp), errcode.ResourceLimit)
}

func TestInvalidIDsRejectedBeforeRunning(t *testing.T) {
	r := &fakeRunner{}
	c := testCLI(r)
	ctx := context.Background()
	for _, dev := range []string{"", "tv 1", "tv1;rm", strings.Repeat("a", 65), "tv/1"} {
		wantCode(t, c.Launch(ctx, dev, testApp), errcode.InvalidInput)
		wantCode(t, c.Close(ctx, dev, testApp), errcode.InvalidInput)
		wantCode(t, c.Install(ctx, dev, driver.AppArtifact{Path: "x.ipk", ID: testApp}), errcode.InvalidInput)
		if _, err := c.startInspector(ctx, dev, testApp); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Fatalf("inspector device %q: %v", dev, err)
		}
	}
	for _, id := range []string{"", "Dev.App", "-x", ".app", "a b", "a;b", strings.Repeat("a", 129)} {
		wantCode(t, c.Launch(ctx, testDevice, driver.AppID(id)), errcode.InvalidInput)
		wantCode(t, c.Close(ctx, testDevice, driver.AppID(id)), errcode.InvalidInput)
		wantCode(t, c.Install(ctx, testDevice, driver.AppArtifact{Path: "x.ipk", ID: driver.AppID(id)}), errcode.InvalidInput)
		if _, err := c.startInspector(ctx, testDevice, driver.AppID(id)); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Fatalf("inspector app %q: %v", id, err)
		}
	}
	wantCode(t, c.Install(ctx, testDevice, driver.AppArtifact{Path: "x.zip", ID: testApp}), errcode.InvalidInput)
	if len(r.got()) != 0 {
		t.Fatalf("commands ran: %v", r.got())
	}
}

func TestInstallArgvAndIdentityFirst(t *testing.T) {
	dir := t.TempDir()
	good := writeIPK(t, dir, "good.ipk", defaultIPK(string(testApp)))
	r := &fakeRunner{reply: replyWith(fixture(t, "install_ok.txt"))}
	c := testCLI(r)
	ctx := context.Background()
	if err := c.Install(ctx, testDevice, driver.AppArtifact{Path: good, ID: testApp}); err != nil {
		t.Fatal(err)
	}
	wantCalls(t, r, call{fakePath("ares-install"), []string{"-d", testDevice, good}})

	bad := writeIPK(t, dir, "bad.ipk", defaultIPK("dev.other.app"))
	r2 := &fakeRunner{}
	err := testCLI(r2).Install(ctx, testDevice, driver.AppArtifact{Path: bad, ID: testApp})
	wantCode(t, err, errcode.PolicyDenied)
	if len(r2.got()) != 0 {
		t.Fatalf("device command ran before identity check: %v", r2.got())
	}
}

func TestDeviceNameMustStartWithLetterOrDigit(t *testing.T) {
	for _, bad := range []string{"-o", "-r", "--open", "---", "-", ".tv", "_tv", "", strings.Repeat("a", 65)} {
		r := &fakeRunner{}
		c := testCLI(r)
		if err := c.Launch(context.Background(), bad, testApp); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("Launch(%q): %v", bad, err)
		}
		if _, err := c.startInspector(context.Background(), bad, testApp); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("startInspector(%q): %v", bad, err)
		}
		if len(r.got()) != 0 {
			t.Errorf("%q ran %v", bad, r.got())
		}
	}
	for _, ok := range []string{"tv1", "0tv", "a", "tv-1.x_y", strings.Repeat("a", 64)} {
		if err := checkDevice(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
}

func TestDevicesIgnoresSeparatorLines(t *testing.T) {
	out := "name  deviceinfo  connection\n----  ----------  ----------\ntv1  a@b:22  ssh\n---\n-------------  ----\nemulator  a@127.0.0.1:22  ssh\n"
	devs, err := testCLI(&fakeRunner{reply: replyWith(out)}).Devices(context.Background())
	if err != nil || len(devs) != 2 || devs[0].Name != "tv1" || devs[1].Name != "emulator" {
		t.Fatalf("%+v %v", devs, err)
	}
}
