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
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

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
	mu          sync.Mutex
	devices     map[string][]map[string]any
	runtimes    string
	calls       []string
	wdaAddr     string // what lsof prints after n
	listenerCmd string // what ps prints
	appPath     string // what simctl get_app_container prints; when set, ditto and the simctl reset commands succeed
	// processes are the command lines of the Mac's processes (ps -axo), list after list (the last repeats; nil = ps fails).
	processes []string
	simLog    string // what the simulator's log show prints; the third reading closes asked: two answers were judged
	readings  int
	asked     chan struct{}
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
	if name == "lsof" && f.wdaAddr != "" {
		return []byte("p4242\nn" + f.wdaAddr + "\n"), nil, nil
	}
	if name == "ps" && len(args) > 0 && args[0] == "-axo" {
		if f.processes == nil {
			return nil, []byte("no list"), io.ErrUnexpectedEOF
		}
		list := f.processes[0]
		if len(f.processes) > 1 {
			f.processes = f.processes[1:]
		}
		return []byte(list), nil, nil
	}
	if name == "ps" && f.listenerCmd != "" {
		return []byte(f.listenerCmd + "\n"), nil, nil
	}
	if f.appPath != "" {
		if name == "ditto" {
			return nil, nil, nil
		}
		if name == "xcrun" && len(args) >= 2 && args[0] == "simctl" {
			switch args[1] {
			case "get_app_container":
				return []byte(f.appPath + "\n"), nil, nil
			case "spawn":
				if len(args) > 4 && args[3] == "log" && args[4] == "show" {
					if f.readings++; f.readings == 3 && f.asked != nil {
						close(f.asked)
					}
					return []byte(f.simLog), nil, nil
				}
			case "terminate", "uninstall", "install":
				return nil, nil, nil
			}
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
	// ended: the app is not running, so WDA refuses the calls that need it; state answers apps/state then.
	ended bool
	state int
	// notLaunched: a session for an app is refused as WDA does when the app does not run right after its launch.
	notLaunched bool
	// hold: a session for an app is opened only when this is closed (WDA waits for the app's launch); nil = at once.
	hold <-chan struct{}
	// late: a session for an app is refused with WDA's own timeout, after hold.
	late bool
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
		fail, ended, state := f.failStart, f.ended, f.state
		refused := f.notLaunched && strings.Contains(string(b), "bundleId")
		hold, late := f.hold, f.late && strings.Contains(string(b), "bundleId")
		f.mu.Unlock()
		reply := func(code int, v any) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			_ = json.NewEncoder(w).Encode(map[string]any{"value": v, "sessionId": "w1"})
		}
		switch key {
		case "POST /session":
			if hold != nil && strings.Contains(string(b), "bundleId") {
				select {
				case <-r.Context().Done():
					return
				case <-hold:
				}
			}
			if late {
				reply(408, map[string]any{"error": "timeout", "message": "the launch took too long"})
				return
			}
			if fail {
				reply(500, map[string]any{"error": "session not created", "message": "boom"})
				return
			}
			if refused {
				reply(500, map[string]any{"error": "session not created", "message": "Cannot launch " + appleApp + " application. Make sure the correct bundle identifier has been provided in capabilities and check the device log for possible crash report occurrences"})
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"value": map[string]any{"sessionId": "w1", "capabilities": map[string]any{}}, "sessionId": "w1"})
		case "GET /screenshot", "GET /session/w1/screenshot":
			reply(200, shot)
		case "POST /session/w1/wda/apps/state":
			reply(200, state)
		case "GET /session/w1/window/size":
			if ended {
				reply(400, map[string]any{"error": "invalid element state", "message": "The application under test with bundle id '" + appleApp + "' is not running, possibly crashed"})
				return
			}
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
	port    int
	mu      sync.Mutex
	stops   int
	stopErr error
}

func (p *fakeWDAProc) BaseURL() string { return p.url }
func (p *fakeWDAProc) PGID() int       { return 0 }
func (p *fakeWDAProc) Port() int       { return p.port }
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
	ports  []int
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
	fx.proc = &fakeWDAProc{url: fx.wda.srv.URL, port: fx.wda.srv.Listener.Addr().(*net.TCPAddr).Port}
	fx.run = &fakeSimRunner{
		devices: map[string][]map[string]any{iosRuntimeID: {
			{"udid": appleUDID, "name": appleName, "state": "Booted", "isAvailable": true},
		}},
		runtimes: qualifiedRuntimes(),
	}
	fx.run.wdaAddr = fx.wda.srv.Listener.Addr().String()
	fx.run.listenerCmd = "/x/Library/Developer/CoreSimulator/Devices/" + appleUDID + "/data/Containers/Bundle/Application/1/WebDriverAgentRunner-Runner.app/WebDriverAgentRunner-Runner"
	fx.opener = Apple{Run: fx.run, StartWDA: func(_ context.Context, b apple.WDABuild, udid string, port int, logPath string) (WDAProcess, error) {
		fx.starts++
		fx.ports = append(fx.ports, port)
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
	if o.ClearData == nil || o.Launch == nil || o.Video == nil || len(o.Warnings) != 0 || len(o.Capabilities) == 0 {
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

// An app that ends right after the setup launch, while the session is still being set up, failed the test's tool
// (DRIVER_ERROR, exit code 4) on a simulator. WDA has just launched it and nothing else stopped it, so it crashed. An app
// that runs, or whose state is not known, is not called crashed, nor is one that this session did not launch.
func TestAppleOpenOfAnAppThatEndsAtTheSetupLaunch(t *testing.T) {
	for name, tc := range map[string]struct {
		state  int
		launch bool
		crash  bool
	}{
		"ended": {1, true, true}, "in the background": {3, true, false}, "in front": {4, true, false}, "unknown": {0, true, false}, "not launched by this session": {1, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			fx := newAppleFixture(t)
			fx.wda.ended, fx.wda.state, fx.opts.Launch = true, tc.state, tc.launch
			_, err := fx.opener.Open(t.Context(), fx.opts)
			if errors.Is(err, driver.ErrAppCrashed) != tc.crash || (errcode.CodeOf(err) == errcode.PreconditionFailed) != tc.crash {
				t.Fatalf("%v", err)
			}
			if tc.crash && !strings.Contains(err.Error(), "the app under test crashed (it ended right after the setup launch)") {
				t.Fatalf("%v", err)
			}
			if fx.wda.count("DELETE /session/w1") != 1 || fx.proc.stopCount() != 0 {
				t.Fatalf("session deleted %d times, WDA stopped %d times; want 1, 0 (the next test uses it)", fx.wda.count("DELETE /session/w1"), fx.proc.stopCount())
			}
			leaseFree(t, fx)
		})
	}
}

// WDA refuses the session itself when the app does not run right after its launch (measured on iOS simulators: a crash
// within about a second). It says the same of an app that is not installed, which is no crash.
func TestAppleOpenOfAnAppThatEndsDuringItsLaunch(t *testing.T) {
	for name, tc := range map[string]struct {
		installed bool
		state     int
		crash     bool
	}{
		"ended": {true, 1, true}, "not installed": {false, 1, false}, "it runs": {true, 4, false}, "in the background": {true, 3, false}, "unknown": {true, 0, false},
	} {
		t.Run(name, func(t *testing.T) {
			shortLaunchWait(t)
			fx := newAppleFixture(t)
			fx.wda.notLaunched, fx.wda.state = true, tc.state
			if tc.installed {
				fx.run.appPath = "/x/Demo.app"
			}
			_, err := fx.opener.Open(t.Context(), fx.opts)
			if err == nil || errors.Is(err, driver.ErrAppCrashed) != tc.crash || (errcode.CodeOf(err) == errcode.PreconditionFailed) != tc.crash {
				t.Fatalf("%v", err)
			}
			want := 0
			if tc.installed {
				want = 1
			}
			if fx.wda.count("DELETE /session/w1") != want || fx.proc.stopCount() != 0 {
				t.Fatalf("session deleted %d times (want %d), WDA stopped %d times", fx.wda.count("DELETE /session/w1"), want, fx.proc.stopCount())
			}
			leaseFree(t, fx)
		})
	}
}

// WDA does not answer while it waits for the launch of an app that died before it finished launching. The simulator's log
// says that the app ended, and how (the lines are of an iOS simulator on 2026-12-30). A living app is waited for.
func TestAppleOpenOfAnAppThatDiesBeforeItsLaunchCompletes(t *testing.T) {
	const (
		idle    = "/sbin/launchd\n"
		running = idle + "/x/Demo.app/Demo\n"
		crash   = "[app<" + appleApp + ">:60685] Process exited: <RBSProcessExitContext| specific, status:<RBSProcessExitStatus| domain:signal(2) code:SIGTRAP(5)>>."
		exit    = "[app<" + appleApp + ">:31021] Process exited: <RBSProcessExitContext| voluntary>."
		stopped = "[app<" + appleApp + ">:24117] Process exited: <RBSProcessExitContext| specific, status:<RBSProcessExitStatus| domain:runningboard(15) code:0>>."
	)
	entry := func(at time.Duration, message string) string {
		b, _ := json.Marshal(map[string]string{"timestamp": time.Now().Add(at).Format("2006-01-02 15:04:05.000000-0700"), "eventMessage": message})
		return string(b) + "\n"
	}
	const now, before = time.Hour, -time.Minute // seen from the start of the test: after every launch, and before
	for name, tc := range map[string]struct {
		log       string
		processes []string
		crash     bool
	}{
		"crashed":                        {entry(now, stopped) + entry(now, crash) + `{"count":2,"finished":1}`, []string{idle}, true},
		"ended itself, twice":            {entry(now, exit) + entry(now, exit), []string{idle}, true},
		"only its extension runs":        {entry(now, crash), []string{idle + "/x/Demo.app/PlugIns/W.appex/W\n"}, true},
		"slow":                           {entry(now, stopped), []string{running}, false},
		"started again and alive":        {entry(now, exit), []string{running}, false},
		"started again a moment later":   {entry(now, exit), []string{idle, running}, false},
		"stopped by WDA, not yet begun":  {entry(now, stopped), []string{idle}, false},
		"killed from outside":            {entry(now, strings.Replace(crash, "SIGTRAP(5)", "SIGKILL(9)", 1)) + entry(now, strings.Replace(crash, "SIGTRAP(5)", "SIGTERM(15)", 1)), []string{idle}, false},
		"aborted":                        {entry(now, strings.Replace(crash, "SIGTRAP(5)", "SIGABRT(6)", 1)), []string{idle}, true},
		"an earlier test's crash":        {entry(before, crash), []string{idle}, false},
		"another app's crash":            {entry(now, strings.Replace(crash, appleApp, appleApp+"2", 1)), []string{idle}, false},
		"nothing in the log":             {"", []string{idle}, false},
		"the processes cannot be listed": {entry(now, crash), nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			after, every, gone := startAskAfter, startAskEvery, startGone
			startAskAfter, startAskEvery, startGone = 20*time.Millisecond, 10*time.Millisecond, 20*time.Millisecond
			t.Cleanup(func() { startAskAfter, startAskEvery, startGone = after, every, gone })
			fx := newAppleFixture(t)
			fx.run.appPath, fx.run.processes, fx.run.simLog = "/x/Demo.app", tc.processes, tc.log
			if fx.wda.hold = make(chan struct{}); !tc.crash {
				fx.run.asked = make(chan struct{})
				fx.wda.hold = fx.run.asked
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			o, err := fx.opener.Open(ctx, fx.opts)
			if !tc.crash {
				if err != nil {
					t.Fatal(err)
				}
				if err := o.Session.Close(ctx); err != nil {
					t.Fatal(err)
				}
			} else if !errors.Is(err, driver.ErrAppCrashed) || errcode.CodeOf(err) != errcode.PreconditionFailed || !strings.Contains(err.Error(), "before it finished launching") {
				t.Fatalf("%v", err)
			}
			leaseFree(t, fx)
		})
	}
}

// When the Mac cannot say whether the app ended, the timeout stays a timeout and says so.
func TestAppleOpenSaysWhenTheEndOfTheAppIsNotKnown(t *testing.T) {
	after, every := startAskAfter, startAskEvery
	startAskAfter, startAskEvery = time.Millisecond, time.Millisecond
	t.Cleanup(func() { startAskAfter, startAskEvery = after, every })
	fx := newAppleFixture(t)
	fx.run.appPath, fx.run.simLog = "/x/Demo.app", exitLog() // no processes: ps fails
	fx.run.asked = make(chan struct{})
	fx.wda.hold, fx.wda.late = fx.run.asked, true // WDA gives up after two answers were judged
	_, err := fx.opener.Open(t.Context(), fx.opts)
	wantCode(t, err, errcode.ActionTimeout)
	if errors.Is(err, driver.ErrAppCrashed) || !strings.Contains(err.Error(), "ended is not known: ") {
		t.Fatalf("%v", err)
	}
	leaseFree(t, fx)
}

// exitLog is the simulator's log of an app that ended itself after the start of the test.
func exitLog() string {
	b, _ := json.Marshal(map[string]string{
		"timestamp":    time.Now().Add(time.Hour).Format("2006-01-02 15:04:05.000000-0700"),
		"eventMessage": "[app<" + appleApp + ">:31021] Process exited: <RBSProcessExitContext| voluntary>.",
	})
	return string(b)
}

// Without the app's path no process is known as the app's: that is not known, never an ended app.
func TestAppleStartEndedNeedsTheAppsPath(t *testing.T) {
	after, every, gone := startAskAfter, startAskEvery, startGone
	startAskAfter, startAskEvery, startGone = time.Millisecond, time.Millisecond, time.Millisecond
	t.Cleanup(func() { startAskAfter, startAskEvery, startGone = after, every, gone })
	for name, path := range map[string]string{"simctl fails": "", "simctl prints nothing": " "} {
		t.Run(name, func(t *testing.T) {
			fx := newAppleFixture(t)
			fx.run.appPath, fx.run.simLog, fx.run.processes = path, exitLog(), []string{"/x/Demo.app/Demo\n"}
			if ended, err := startEnded(t.Context(), apple.Simctl{Run: fx.run}, fx.run, appleUDID, appleApp, time.Now()); ended || err == nil {
				t.Fatalf("%v %v", ended, err)
			}
		})
	}
}

// cancelledRunner is a run whose end comes while simctl is asked for the app's path.
type cancelledRunner struct {
	apple.Runner
	cancel func()
}

func (r cancelledRunner) Run(ctx context.Context, name string, args []string, in io.Reader) ([]byte, []byte, error) {
	if slices.Contains(args, "get_app_container") {
		r.cancel()
		return nil, nil, context.Canceled
	}
	return r.Runner.Run(ctx, name, args, in)
}

// The end of the wait stops the question; that is not a reason why the answer is not known.
func TestAppleStartEndedDoesNotReportItsOwnEnd(t *testing.T) {
	after := startAskAfter
	startAskAfter = time.Millisecond
	t.Cleanup(func() { startAskAfter = after })
	fx := newAppleFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	run := cancelledRunner{fx.run, cancel}
	if ended, err := startEnded(ctx, apple.Simctl{Run: run}, run, appleUDID, appleApp, time.Now()); ended || err != nil || ctx.Err() == nil {
		t.Fatalf("%v %v %v", ended, err, ctx.Err())
	}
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

// wrapStartWDA replaces the fixture's StartWDA with one that calls pre first; pre returns (nil, nil) to go on with the
// original.
func (fx *appleFixture) wrapStartWDA(pre func(call int) (WDAProcess, error)) {
	orig := fx.opener.StartWDA
	calls := 0
	fx.opener.StartWDA = func(ctx context.Context, b apple.WDABuild, udid string, port int, logPath string) (WDAProcess, error) {
		calls++
		if w, err := pre(calls); w != nil || err != nil {
			fx.ports = append(fx.ports, port)
			return w, err
		}
		return orig(ctx, b, udid, port, logPath)
	}
}

func takenPortErr() error {
	return errcode.Wrap(errcode.ResourceLimit, "taken", apple.ErrWDAPortTaken)
}

func TestAppleOpenRetriesOnATakenWDAPort(t *testing.T) {
	fx := newAppleFixture(t)
	fx.opener.NoReuse = true
	fx.wrapStartWDA(func(call int) (WDAProcess, error) {
		if call == 1 {
			return nil, takenPortErr()
		}
		return nil, nil
	})
	o, err := fx.opener.Open(t.Context(), fx.opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(fx.ports) != 2 || fx.ports[1] <= fx.ports[0] {
		t.Fatalf("ports = %v", fx.ports)
	}
	if err := o.Session.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestAppleOpenGivesUpAfterFiveTakenPorts(t *testing.T) {
	fx := newAppleFixture(t)
	fx.wrapStartWDA(func(int) (WDAProcess, error) { return nil, takenPortErr() })
	o, err := fx.opener.Open(t.Context(), fx.opts)
	if err == nil || o != nil {
		t.Fatalf("Open = %v, %v", o, err)
	}
	if errcode.CodeOf(err) != errcode.ResourceLimit || !errors.Is(err, apple.ErrWDAPortTaken) {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(err.Error(), "could not start WebDriverAgent for simulator") {
		t.Fatalf("err = %v", err)
	}
	if len(fx.ports) != 5 {
		t.Fatalf("ports = %v", fx.ports)
	}
	var strs []string
	for i, p := range fx.ports {
		if i > 0 && p <= fx.ports[i-1] {
			t.Fatalf("ports not increasing: %v", fx.ports)
		}
		strs = append(strs, strconv.Itoa(p))
	}
	if !strings.Contains(err.Error(), strings.Join(strs, ", ")) {
		t.Fatalf("err = %v, want ports %v", err, strs)
	}
	leaseFree(t, fx)
}

func TestAppleOpenDoesNotRetryOtherStartErrors(t *testing.T) {
	fx := newAppleFixture(t)
	fx.wrapStartWDA(func(int) (WDAProcess, error) { return nil, errcode.New(errcode.DriverError, "boom") })
	if o, err := fx.opener.Open(t.Context(), fx.opts); err == nil || o != nil || errcode.CodeOf(err) != errcode.DriverError {
		t.Fatalf("Open = %v, %v", o, err)
	}
	if len(fx.ports) != 1 {
		t.Fatalf("StartWDA calls = %d", len(fx.ports))
	}
}

func TestAppleOpenDoesNotReuseAForeignListener(t *testing.T) {
	fx := newAppleFixture(t)
	owned := fx.run.listenerCmd
	o, err := fx.opener.Open(t.Context(), fx.opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := o.Session.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if fx.proc.stopCount() != 0 {
		t.Fatalf("stops = %d; the WDA should be kept", fx.proc.stopCount())
	}
	fx.run.mu.Lock()
	fx.run.listenerCmd = "/x/Library/Developer/CoreSimulator/Devices/99999999-1111-2222-3333-444444444444/data/y"
	fx.run.mu.Unlock()
	before := fx.wda.count("GET /status")
	atStart := -1
	orig := fx.opener.StartWDA
	fx.opener.StartWDA = func(ctx context.Context, b apple.WDABuild, udid string, port int, logPath string) (WDAProcess, error) {
		atStart = fx.wda.count("GET /status")
		fx.run.mu.Lock()
		fx.run.listenerCmd = owned
		fx.run.mu.Unlock()
		return orig(ctx, b, udid, port, logPath)
	}
	fx.opts.SessionID = "s2"
	o2, err := fx.opener.Open(t.Context(), fx.opts)
	if err != nil {
		t.Fatal(err)
	}
	if fx.starts != 2 || fx.proc.stopCount() < 1 {
		t.Fatalf("starts = %d, stops = %d", fx.starts, fx.proc.stopCount())
	}
	if atStart != before {
		t.Fatalf("/status went to the foreign listener: %d -> %d", before, atStart)
	}
	if err := o2.Session.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestAppleOpenClearDataReinstallsFromBundleCopy(t *testing.T) {
	fx := newAppleFixture(t)
	fx.opener.NoReuse = true
	fx.opts.Launch = false
	fx.run.appPath = "/sim/Containers/Bundle/Application/1/Demo.app"
	o, err := fx.opener.Open(t.Context(), fx.opts)
	if err != nil {
		t.Fatal(err)
	}
	if o.ClearData == nil {
		t.Fatal("ClearData is nil")
	}
	if body := fx.wda.bodies["POST /session"]; strings.Contains(body, appleApp) {
		t.Fatalf("a Launch=false open must not launch the app: POST /session body = %s", body)
	}
	if err := o.ClearData(t.Context()); err != nil {
		t.Fatal(err)
	}
	fx.run.mu.Lock()
	calls := strings.Join(fx.run.calls, "\n")
	fx.run.mu.Unlock()
	for _, want := range []string{
		"get_app_container " + appleUDID + " " + appleApp + " app",
		"ditto /sim/Containers/Bundle/Application/1/Demo.app ",
		"simctl terminate " + appleUDID + " " + appleApp,
		"simctl uninstall " + appleUDID + " " + appleApp,
		"simctl install " + appleUDID + " ",
	} {
		if !strings.Contains(calls, want) {
			t.Errorf("missing %q in calls:\n%s", want, calls)
		}
	}
	if ti, ui, ii := strings.Index(calls, "simctl terminate"), strings.Index(calls, "simctl uninstall"), strings.Index(calls, "simctl install"); !(ti < ui && ui < ii) {
		t.Errorf("order terminate/uninstall/install wrong:\n%s", calls)
	}
	_ = o.Session.Close(t.Context())
}
