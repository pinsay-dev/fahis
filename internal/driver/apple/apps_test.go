package apple

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const testUDID = "BFB8835A-24D4-47EC-A3A5-F7D77B76D3C1"

// scriptRunner records every program run and answers from reply.
type scriptRunner struct {
	mu    sync.Mutex
	calls []call
	reply func(name string, args []string) ([]byte, []byte, error)
}

func (r *scriptRunner) Run(ctx context.Context, name string, args []string, _ io.Reader) ([]byte, []byte, error) {
	r.mu.Lock()
	r.calls = append(r.calls, call{name, append([]string(nil), args...)})
	r.mu.Unlock()
	if name == "xcrun" && len(args) > 1 && args[1] == "launch" {
		processStarted(ctx) // the fake stands for a `simctl launch` process that started
	}
	if r.reply != nil {
		return r.reply(name, args)
	}
	return nil, nil, nil
}

// got returns the recorded calls except the read-only "simctl list" ownership lookups.
func (r *scriptRunner) got() []call {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []call
	for _, c := range r.calls {
		if c.Name == "xcrun" && len(c.Args) > 1 && c.Args[1] == "list" {
			continue
		}
		out = append(out, c)
	}
	return out
}

// ownedDevicesJSON is the "simctl list devices -j" answer with one Fahis simulator and one foreign one.
const ownedDevicesJSON = `{"devices":{"com.apple.CoreSimulator.SimRuntime.iOS-27-2":[` +
	`{"udid":"` + testUDID + `","name":"fahis-ios-27-2","state":"Booted","isAvailable":true},` +
	`{"udid":"` + otherUDID + `","name":"My iPhone","state":"Booted","isAvailable":true}]}}`

func fakeApp(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "Runner.app")
	if err := os.Mkdir(p, 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func newApps(bundleID string) (*Apps, *scriptRunner) {
	r := &scriptRunner{reply: func(name string, args []string) ([]byte, []byte, error) {
		if name == "plutil" {
			return []byte(bundleID + "\n"), nil, nil
		}
		if name == "xcrun" && len(args) > 1 && args[1] == "list" {
			return []byte(ownedDevicesJSON), nil, nil
		}
		return nil, nil, nil
	}}
	return &Apps{Sim: Simctl{Run: r}, Run: r, UDID: testUDID}, r
}

func TestAppsInstall(t *testing.T) {
	app := fakeApp(t)
	a, r := newApps("dev.pinsay.fahis.demo")
	if err := a.Install(t.Context(), driver.AppArtifact{Path: app, ID: "dev.pinsay.fahis.demo"}); err != nil {
		t.Fatal(err)
	}
	c := r.got()
	if len(c) != 2 || c[0].Name != "plutil" || c[1].Name != "xcrun" {
		t.Fatalf("calls = %+v", c)
	}
	if want := []string{"-extract", "CFBundleIdentifier", "raw", "-o", "-", filepath.Join(app, "Info.plist")}; strings.Join(c[0].Args, " ") != strings.Join(want, " ") {
		t.Fatalf("plutil args = %v", c[0].Args)
	}
	if want := []string{"simctl", "install", testUDID, app}; strings.Join(c[1].Args, " ") != strings.Join(want, " ") {
		t.Fatalf("simctl args = %v", c[1].Args)
	}
}

func TestAppsInstallIdentityMismatch(t *testing.T) {
	a, r := newApps("com.other.app")
	err := a.Install(t.Context(), driver.AppArtifact{Path: fakeApp(t), ID: "dev.pinsay.fahis.demo"})
	if errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("err = %v", err)
	}
	for _, c := range r.got() {
		if c.Name == "xcrun" {
			t.Fatalf("simctl ran after identity mismatch: %+v", c)
		}
	}
}

func TestAppsInstallBadPath(t *testing.T) {
	a, r := newApps("x.y")
	dir := t.TempDir()
	file := filepath.Join(dir, "f.app")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]string{"empty": "", "not app": dir, "file": file, "missing": filepath.Join(dir, "no.app")} {
		if err := a.Install(t.Context(), driver.AppArtifact{Path: p, ID: "x.y"}); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if len(r.got()) != 0 {
		t.Fatalf("programs ran: %+v", r.got())
	}
}

func TestAppsInstallPlutilFailure(t *testing.T) {
	app := fakeApp(t)
	r := &scriptRunner{reply: func(string, []string) ([]byte, []byte, error) { return nil, []byte("boom"), errors.New("exit 1") }}
	a := &Apps{Sim: Simctl{Run: r}, Run: r, UDID: testUDID}
	if err := a.Install(t.Context(), driver.AppArtifact{Path: app, ID: "x.y"}); errcode.CodeOf(err) != errcode.DriverError {
		t.Fatalf("err = %v", err)
	}
}

func TestAppsLaunchTerminate(t *testing.T) {
	a, r := newApps("x.y")
	if err := a.Launch(t.Context(), "dev.pinsay.fahis.demo"); err != nil {
		t.Fatal(err)
	}
	if err := a.Terminate(t.Context(), "dev.pinsay.fahis.demo"); err != nil {
		t.Fatal(err)
	}
	c := r.got()
	if len(c) != 2 || c[0].Args[1] != "launch" || c[1].Args[1] != "terminate" || c[0].Args[3] != "dev.pinsay.fahis.demo" {
		t.Fatalf("calls = %+v", c)
	}
}

func TestAppsInstallRejectsBeforeRunning(t *testing.T) {
	app := fakeApp(t)
	for name, tc := range map[string]struct {
		art  driver.AppArtifact
		udid string
	}{
		"empty id":     {driver.AppArtifact{Path: app, ID: ""}, testUDID},
		"bad id":       {driver.AppArtifact{Path: app, ID: "a b"}, testUDID},
		"invalid UDID": {driver.AppArtifact{Path: app, ID: "x.y"}, "booted"},
	} {
		a, r := newApps("x.y")
		a.UDID = tc.udid
		wantCode(t, a.Install(t.Context(), tc.art), errcode.InvalidInput)
		if len(r.got()) != 0 {
			t.Errorf("%s: programs ran: %+v", name, r.got())
		}
	}
}

func TestAppsInstallEmptyBundleIdentifier(t *testing.T) {
	for _, plist := range []string{"", "  \n\t"} {
		a, r := newApps(plist)
		wantCode(t, a.Install(t.Context(), driver.AppArtifact{Path: fakeApp(t), ID: "x.y"}), errcode.PolicyDenied)
		for _, c := range r.got() {
			if c.Name == "xcrun" {
				t.Fatalf("simctl ran with an empty identifier: %+v", c)
			}
		}
	}
}

func TestAppsMutationsRequireOwnedSimulator(t *testing.T) {
	a, r := newApps("x.y")
	a.UDID = otherUDID
	wantCode(t, a.Install(t.Context(), driver.AppArtifact{Path: fakeApp(t), ID: "x.y"}), errcode.PolicyDenied)
	wantCode(t, a.Launch(t.Context(), "x.y"), errcode.PolicyDenied)
	wantCode(t, a.Terminate(t.Context(), "x.y"), errcode.PolicyDenied)
	for _, c := range r.got() {
		if c.Name == "xcrun" {
			t.Fatalf("simctl mutated a foreign simulator: %+v", c)
		}
	}
}
