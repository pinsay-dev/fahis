package target

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/apple"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
)

const (
	appleApp     = "dev.pinsay.fahis.demo.nativeios"
	appleUDID    = "AAAAAAAA-1111-2222-3333-444444444444"
	appleName    = "fahis-ios-27-2"
	iosRuntimeID = "com.apple.CoreSimulator.SimRuntime.iOS-27-2"
)

type fakeSimRunner struct {
	mu       sync.Mutex
	devices  map[string][]map[string]any
	runtimes string
	calls    []string
}

func (f *fakeSimRunner) Run(_ context.Context, name string, args []string, _ io.Reader) ([]byte, []byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	if name == "xcrun" && len(args) >= 4 && args[0] == "simctl" && args[1] == "list" {
		switch args[3] {
		case "devices":
			b, _ := json.Marshal(map[string]any{"devices": f.devices})
			return b, nil, nil
		case "runtimes":
			return []byte(f.runtimes), nil, nil
		}
	}
	return nil, []byte("unexpected command"), io.ErrUnexpectedEOF
}

func qualifiedRuntimes() string {
	return `{"runtimes":[{"identifier":"` + iosRuntimeID + `","version":"27.2","buildversion":"24B8117","name":"iOS 27.2","isAvailable":true}]}`
}

// fakeWDAServer answers the WDA routes the Apple driver uses on one session.
type fakeWDAServer struct {
	srv       *httptest.Server
	mu        sync.Mutex
	reqs      []string
	bodies    map[string]string
	failStart bool
}

func newFakeWDAServer(t *testing.T) *fakeWDAServer {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 20, 40))); err != nil {
		t.Fatal(err)
	}
	shot := base64.StdEncoding.EncodeToString(buf.Bytes())
	f := &fakeWDAServer{bodies: map[string]string{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		key := r.Method + " " + r.URL.Path
		f.reqs = append(f.reqs, key)
		f.bodies[key] = string(b)
		fail := f.failStart
		f.mu.Unlock()
		reply := func(code int, v any) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			_ = json.NewEncoder(w).Encode(map[string]any{"value": v, "sessionId": "w1"})
		}
		switch key {
		case "POST /session":
			if fail {
				reply(500, map[string]any{"error": "session not created", "message": "boom"})
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"value": map[string]any{"sessionId": "w1", "capabilities": map[string]any{}}, "sessionId": "w1"})
		case "GET /screenshot", "GET /session/w1/screenshot":
			reply(200, shot)
		case "GET /session/w1/window/size":
			reply(200, map[string]any{"width": 10, "height": 20})
		case "POST /session/w1/appium/settings":
			reply(200, map[string]any{"snapshotMaxDepth": 62})
		case "GET /session/w1/source":
			reply(200, "<XCUIElementTypeApplication/>")
		case "DELETE /session/w1":
			reply(200, nil)
		case "GET /status":
			reply(200, map[string]any{"ready": true, "message": "WebDriverAgent is ready to accept commands"})
		default:
			reply(404, map[string]any{"error": "unknown command", "message": key})
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeWDAServer) count(key string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.reqs {
		if r == key {
			n++
		}
	}
	return n
}

type fakeWDAProc struct {
	url     string
	mu      sync.Mutex
	stops   int
	stopErr error
}

func (p *fakeWDAProc) BaseURL() string { return p.url }
func (p *fakeWDAProc) Stop() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stops++
	return p.stopErr
}
func (p *fakeWDAProc) stopCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stops
}

type appleFixture struct {
	opener Apple
	run    *fakeSimRunner
	wda    *fakeWDAServer
	proc   *fakeWDAProc
	opts   Options
	starts int
	t      *testing.T
}

func newAppleFixture(t *testing.T) *appleFixture {
	t.Helper()
	old := appleGOOS
	appleGOOS = "darwin"
	t.Cleanup(func() { appleGOOS = old })

	fx := &appleFixture{wda: newFakeWDAServer(t), t: t}
	// The pool is per process: stop what a test kept before its fake WDA server closes.
	t.Cleanup(func() {
		if err := ShutdownApple(); err != nil {
			t.Errorf("ShutdownApple: %v", err)
		}
	})
	fx.proc = &fakeWDAProc{url: fx.wda.srv.URL}
	fx.run = &fakeSimRunner{
		devices: map[string][]map[string]any{iosRuntimeID: {
			{"udid": appleUDID, "name": appleName, "state": "Booted", "isAvailable": true},
		}},
		runtimes: qualifiedRuntimes(),
	}
	fx.opener = Apple{Run: fx.run, StartWDA: func(_ context.Context, b apple.WDABuild, udid string, port int, logPath string) (WDAProcess, error) {
		fx.starts++
		if udid != appleUDID || port < 8100 || port > 8199 || !strings.HasSuffix(logPath, filepath.Join("logs", "wda-"+appleUDID+".log")) {
			t.Errorf("StartWDA(%s, %d, %s)", udid, port, logPath)
		}
		return fx.proc, nil
	}}

	home := t.TempDir()
	dir := filepath.Join(home, "cache", "wda", apple.WDASource.Version)
	mustMkdir(t, filepath.Join(dir, "package", "WebDriverAgent.xcodeproj"))
	mustWrite(t, filepath.Join(dir, ".verified"), apple.WDASource.SHA256+"\n")
	prod := filepath.Join(dir, "dd-ios", "Build", "Products")
	mustMkdir(t, prod)
	mustWrite(t, filepath.Join(prod, "WebDriverAgentRunner_iphonesimulator27.2-arm64.xctestrun"), "x")

	fx.opts = Options{
		Config: config.Config{
			AllowedApps: []string{appleApp},
			Targets:     map[string]config.Target{"ios": {Platform: "ios", Device: appleUDID, App: appleApp}},
		},
		TargetName: "ios", SessionID: "s1", Home: home, Launch: true,
	}
	return fx
}

func mustMkdir(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
}

func mustWrite(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (fx *appleFixture) setTarget(mut func(*config.Target)) {
	tg := fx.opts.Config.Targets["ios"]
	mut(&tg)
	fx.opts.Config.Targets["ios"] = tg
}

func (fx *appleFixture) setDevice(mut func(map[string]any)) {
	mut(fx.run.devices[iosRuntimeID][0])
}

func leaseFree(t *testing.T, fx *appleFixture) {
	t.Helper()
	l, err := session.LeaseStore{Dir: session.LeaseDir(fx.opts.Home)}.Acquire(appleUDID, "check")
	if err != nil {
		t.Fatalf("lease not free: %v", err)
	}
	_ = l.Release()
}

func TestAppleOpenLaunchTrue(t *testing.T) {
	fx := newAppleFixture(t)
	fx.opener.NoReuse = true
	o, err := fx.opener.Open(t.Context(), fx.opts)
	if err != nil {
		t.Fatal(err)
	}
	if o.Session == nil || o.Stepper == nil || o.Platform != driver.IOS || o.AppID != driver.AppID(appleApp) || o.Serial != appleUDID {
		t.Fatalf("opened = %+v", o)
	}
	if o.ClearData != nil || o.Launch == nil || o.Video == nil || len(o.Warnings) != 0 || len(o.Capabilities) == 0 {
		t.Fatalf("opened = %+v", o)
	}
	if body := fx.wda.bodies["POST /session"]; !strings.Contains(body, `"bundleId":"`+appleApp+`"`) {
		t.Fatalf("POST /session body = %s", body)
	}
	if fx.starts != 1 {
		t.Fatalf("StartWDA calls = %d", fx.starts)
	}
	if err := o.Session.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if fx.wda.count("DELETE /session/w1") != 1 || fx.proc.stopCount() != 1 {
		t.Fatalf("delete = %d, stops = %d", fx.wda.count("DELETE /session/w1"), fx.proc.stopCount())
	}
	leaseFree(t, fx)
}

func TestAppleOpenLaunchFalseAttached(t *testing.T) {
	fx := newAppleFixture(t)
	fx.opts.Launch = false
	o, err := fx.opener.Open(t.Context(), fx.opts)
	if err != nil {
		t.Fatal(err)
	}
	if body := fx.wda.bodies["POST /session"]; strings.Contains(body, "bundleId") || !strings.Contains(body, `"alwaysMatch":{}`) {
		t.Fatalf("POST /session body = %s", body)
	}
	if err := o.Session.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestAppleOpenReadOnlyLaunchRefused(t *testing.T) {
	fx := newAppleFixture(t)
	fx.opts.ReadOnly = true
	_, err := fx.opener.Open(t.Context(), fx.opts)
	wantCode(t, err, errcode.InvalidInput)
	fx.opts.Launch = false
	o, err := fx.opener.Open(t.Context(), fx.opts)
	if err != nil {
		t.Fatal(err)
	}
	_ = o.Session.Close(t.Context())
}

func TestAppleOpenRefusals(t *testing.T) {
	cases := []struct {
		name  string
		setup func(fx *appleFixture)
		code  errcode.Code
	}{
		{"not macOS", func(fx *appleFixture) { appleGOOS = "linux" }, errcode.UnsupportedCapability},
		{"tvos target", func(fx *appleFixture) { fx.setTarget(func(tg *config.Target) { tg.Platform = "tvos" }) }, errcode.UnsupportedCapability},
		{"app not allowed", func(fx *appleFixture) { fx.opts.Config.AllowedApps = []string{"other.app"} }, errcode.PolicyDenied},
		{"device not found", func(fx *appleFixture) { fx.setTarget(func(tg *config.Target) { tg.Device = "fahis-nope" }) }, errcode.InvalidInput},
		{"no device", func(fx *appleFixture) { fx.setTarget(func(tg *config.Target) { tg.Device = "" }) }, errcode.InvalidInput},
		{"not a fahis simulator", func(fx *appleFixture) { fx.setDevice(func(d map[string]any) { d["name"] = "iPhone 18 Pro" }) }, errcode.PolicyDenied},
		{"shutdown", func(fx *appleFixture) { fx.setDevice(func(d map[string]any) { d["state"] = "Shutdown" }) }, errcode.PrerequisiteMissing},
		{"unavailable", func(fx *appleFixture) { fx.setDevice(func(d map[string]any) { d["isAvailable"] = false }) }, errcode.PrerequisiteMissing},
		{"WDA not built", func(fx *appleFixture) {
			if err := os.RemoveAll(filepath.Join(fx.opts.Home, "cache", "wda", apple.WDASource.Version, "dd-ios")); err != nil {
				t.Fatal(err)
			}
		}, errcode.PrerequisiteMissing},
		{"WDA source missing", func(fx *appleFixture) {
			if err := os.RemoveAll(filepath.Join(fx.opts.Home, "cache", "wda")); err != nil {
				t.Fatal(err)
			}
		}, errcode.PrerequisiteMissing},
		{"device held", func(fx *appleFixture) {
			l, err := session.LeaseStore{Dir: session.LeaseDir(fx.opts.Home)}.Acquire(appleUDID, "other")
			if err != nil {
				fx.t.Fatal(err)
			}
			// Released before the subtest's TempDir is removed (Cleanup runs last-in, first-out).
			fx.t.Cleanup(func() { _ = l.Release() })
		}, errcode.SessionBusy},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fx := newAppleFixture(t)
			tc.setup(fx)
			o, err := fx.opener.Open(t.Context(), fx.opts)
			wantCode(t, err, tc.code)
			if o != nil {
				t.Fatal("opened despite error")
			}
			if fx.starts != 0 || fx.proc.stopCount() != 0 || fx.wda.count("POST /session") != 0 {
				t.Fatalf("something started: starts=%d stops=%d", fx.starts, fx.proc.stopCount())
			}
			if tc.name != "device held" {
				leaseFree(t, fx)
			}
		})
	}
}

func TestAppleOpenDeviceByNameAndUnqualifiedRuntime(t *testing.T) {
	fx := newAppleFixture(t)
	fx.setTarget(func(tg *config.Target) { tg.Device = appleName })
	fx.run.runtimes = `{"runtimes":[{"identifier":"` + iosRuntimeID + `","version":"27.9","buildversion":"24Z1","name":"iOS 27.9","isAvailable":true}]}`
	o, err := fx.opener.Open(t.Context(), fx.opts)
	if err != nil {
		t.Fatal(err)
	}
	defer o.Session.Close(t.Context())
	if o.Serial != appleUDID {
		t.Fatalf("Serial = %q", o.Serial)
	}
	want := "iOS runtime 27.9 (24Z1) is not qualified; results are unqualified"
	if len(o.Warnings) != 1 || o.Warnings[0] != want {
		t.Fatalf("warnings = %v", o.Warnings)
	}
}

func TestAppleOpenCreateSessionFailure(t *testing.T) {
	fx := newAppleFixture(t)
	fx.opener.NoReuse = true
	fx.wda.failStart = true
	o, err := fx.opener.Open(t.Context(), fx.opts)
	if err == nil || o != nil {
		t.Fatalf("Open = %v, %v", o, err)
	}
	if fx.proc.stopCount() != 1 {
		t.Fatalf("stops = %d, want 1", fx.proc.stopCount())
	}
	leaseFree(t, fx)
}

// The open fails after WDA started and WDA then cannot be stopped: the error says both, and the record stays for
// the next open to reclaim.
func TestAppleOpenCleanupStopFailureIsReported(t *testing.T) {
	fx := newAppleFixture(t)
	fx.opener.NoReuse = true
	fx.wda.failStart = true
	fx.proc.mu.Lock()
	fx.proc.stopErr = errors.New("WDA process group 4242 is still alive after SIGKILL")
	fx.proc.mu.Unlock()
	o, err := fx.opener.Open(t.Context(), fx.opts)
	if err == nil || o != nil {
		t.Fatalf("Open = %v, %v", o, err)
	}
	if !strings.Contains(err.Error(), "still alive after SIGKILL") || fx.proc.stopCount() != 1 {
		t.Fatalf("err = %v, stops = %d", err, fx.proc.stopCount())
	}
	if rec, rerr := readWDARecord(fx.opts.Home, appleUDID); rerr != nil || rec.OwnerPID != os.Getpid() {
		t.Fatalf("record = %+v, %v", rec, rerr)
	}
	leaseFree(t, fx)
	fx.proc.mu.Lock()
	fx.proc.stopErr = nil
	fx.proc.mu.Unlock()
	_ = os.Remove(wdaRecordPath(fx.opts.Home, appleUDID))
}

func TestAppleOpenReusesWDAAcrossSessions(t *testing.T) {
	fx := newAppleFixture(t)
	for i, id := range []string{"s1", "s2"} {
		fx.opts.SessionID = id
		o, err := fx.opener.Open(t.Context(), fx.opts)
		if err != nil {
			t.Fatalf("open %d: %v", i+1, err)
		}
		if err := o.Session.Close(t.Context()); err != nil {
			t.Fatalf("close %d: %v", i+1, err)
		}
		leaseFree(t, fx)
	}
	if fx.starts != 1 || fx.proc.stopCount() != 0 {
		t.Fatalf("starts = %d, stops = %d; want 1, 0", fx.starts, fx.proc.stopCount())
	}
	if fx.wda.count("POST /session") != 2 || fx.wda.count("DELETE /session/w1") != 2 || fx.wda.count("GET /status") != 1 {
		t.Fatalf("requests = %v", fx.wda.reqs)
	}
	rec, err := readWDARecord(fx.opts.Home, appleUDID)
	if err != nil || rec.OwnerPID != os.Getpid() || rec.UDID != appleUDID {
		t.Fatalf("record = %+v, %v", rec, err)
	}
	if err := ShutdownApple(); err != nil {
		t.Fatal(err)
	}
	if fx.proc.stopCount() != 1 {
		t.Fatalf("stops after ShutdownApple = %d", fx.proc.stopCount())
	}
	if _, err := os.Stat(wdaRecordPath(fx.opts.Home, appleUDID)); !os.IsNotExist(err) {
		t.Fatalf("record still there: %v", err)
	}
}

func TestAppleOpenCreateSessionFailureKeepsAnsweringWDA(t *testing.T) {
	fx := newAppleFixture(t)
	fx.wda.failStart = true
	if o, err := fx.opener.Open(t.Context(), fx.opts); err == nil || o != nil {
		t.Fatalf("Open = %v, %v", o, err)
	}
	if fx.proc.stopCount() != 0 {
		t.Fatalf("stops = %d, want 0 (WDA answered)", fx.proc.stopCount())
	}
	leaseFree(t, fx)
	fx.wda.mu.Lock()
	fx.wda.failStart = false
	fx.wda.mu.Unlock()
	o, err := fx.opener.Open(t.Context(), fx.opts)
	if err != nil {
		t.Fatal(err)
	}
	_ = o.Session.Close(t.Context())
	if fx.starts != 1 {
		t.Fatalf("starts = %d, want 1", fx.starts)
	}
}
