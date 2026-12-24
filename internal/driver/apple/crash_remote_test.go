package apple

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/session"
)

// A crash on a real iPhone behind an Appium hub. Unlike on a simulator, the hub then names no app in front: both
// activeAppInfo and /source answer "invalid element state … is not running, possibly crashed" until the app is
// started or terminated (measured on TestingBot, iPhone 16, iOS 26.5). Fahis reported that as a nameless DRIVER_ERROR.

// crashHub answers like the hub for an app that runs, crashed, or was terminated by the driver.
type crashHub struct {
	mu    sync.Mutex
	app   string // "running", "crashed", "terminated", "starting" (in front, its source stale)
	pid   int
	state int // queryAppState (0 = an error)
}

func (h *crashHub) set(app string, pid, state int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.app, h.pid, h.state = app, pid, state
}

func (h *crashHub) serve(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	h.mu.Lock()
	app, pid, state := h.app, h.pid, h.state
	h.mu.Unlock()
	value := func(v any) { writeJSON(w, 200, map[string]any{"value": v}) }
	fail := func(name, msg string) {
		writeJSON(w, 400, map[string]any{"value": map[string]any{"error": name, "message": msg, "stacktrace": "ProxyRequestError: x"}})
	}
	crashed := func() {
		fail("invalid element state", "The application under test with bundle id '"+crashApp+"' is not running, possibly crashed")
	}
	var body struct{ Script string }
	_ = json.Unmarshal(b, &body)
	switch {
	case strings.HasSuffix(r.URL.Path, "/screenshot"):
		value(base64.StdEncoding.EncodeToString(pngOf(786, 1704)))
	case strings.HasSuffix(r.URL.Path, "/window/rect"):
		value(map[string]any{"x": 0, "y": 0, "width": 393, "height": 852})
	case strings.HasSuffix(r.URL.Path, "/source") && app == "crashed", body.Script == "mobile: activeAppInfo" && app == "crashed":
		crashed()
	case strings.HasSuffix(r.URL.Path, "/source") && app == "terminated":
		value(springboardXML)
	case strings.HasSuffix(r.URL.Path, "/source") && app == "starting":
		fail("stale element reference", "x")
	case strings.HasSuffix(r.URL.Path, "/source"):
		value(sampleXML)
	case body.Script == "mobile: activeAppInfo" && app == "terminated":
		value(map[string]any{"bundleId": springboard, "pid": 35})
	case body.Script == "mobile: activeAppInfo":
		value(map[string]any{"bundleId": crashApp, "pid": pid})
	case body.Script == "mobile: queryAppState" && state == 0:
		fail("unknown error", "boom")
	case body.Script == "mobile: queryAppState":
		value(state)
	default:
		value(nil)
	}
}

// onStartingAppWait runs f in place of the wait for an app that may be starting, and counts the waits.
func onStartingAppWait(t *testing.T, f func()) *int {
	t.Helper()
	old, n := waitStartingApp, 0
	waitStartingApp = func(_ context.Context, d time.Duration) bool {
		if d != startingAppWait {
			t.Errorf("waited %v, want %v", d, startingAppWait)
		}
		n++
		f()
		return true
	}
	t.Cleanup(func() { waitStartingApp = old })
	return &n
}

func crashHubDriver(t *testing.T) (*Driver, *crashHub) {
	t.Helper()
	onStartingAppWait(t, func() {}) // the app does not start meanwhile
	h := &crashHub{app: "running", pid: 4242, state: 4}
	srv := httptest.NewTLSServer(http.HandlerFunc(h.serve))
	t.Cleanup(srv.Close)
	hc := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	c, err := NewRemoteClient(srv.URL+"/wd/hub/", RemoteHub{Authorization: hubAuth}, "abc", hc)
	if err != nil {
		t.Fatal(err)
	}
	d, err := New(t.Context(), c, Options{Platform: driver.IOS, BundleID: crashApp, Remote: true, Apps: &RemoteApps{C: c}})
	if err != nil {
		t.Fatal(err)
	}
	return d, h
}

func wantCrash(t *testing.T, d *Driver, detail string) {
	t.Helper()
	_, err := d.Observe(t.Context(), driver.ObserveOptions{})
	ec, ok := errcode.As(err)
	if !ok || ec.Code != errcode.PreconditionFailed || !strings.Contains(ec.Message, "the app under test crashed") || !strings.Contains(ec.Message, detail) {
		t.Fatalf("Observe after the crash: %v, want PRECONDITION_FAILED, a crash and %q", err, detail)
	}
}

func TestRemoteCrashAfterAppWasSeen(t *testing.T) {
	d, h := crashHubDriver(t)
	if app, crash := observeCrash(t, d); app != crashApp || crash != "" {
		t.Fatalf("app in front: app=%q crash=%q", app, crash)
	}
	h.set("crashed", 0, 1)
	wantCrash(t, d, "process 4242 ended")
	wantCrash(t, d, "process 4242 ended")
	h.set("crashed", 0, 0) // the crash stays reported when the app's state cannot be read any more
	wantCrash(t, d, "process 4242 ended")
}

func TestRemoteCrashBeforeAppWasSeen(t *testing.T) {
	d, h := crashHubDriver(t)
	h.set("crashed", 0, 1)
	wantCrash(t, d, "before Fahis saw it")
}

// Terminating or launching the app again ends the crash; what the driver itself stopped is no crash.
func TestRemoteCrashEndsWithTerminateAndLaunch(t *testing.T) {
	d, h := crashHubDriver(t)
	observeCrash(t, d)
	h.set("crashed", 0, 1)
	wantCrash(t, d, "process 4242 ended")
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindTerminate}); err != nil {
		t.Fatal(err)
	}
	h.set("terminated", 0, 1)
	if app, crash := observeCrash(t, d); app != springboard || crash != "" {
		t.Fatalf("after terminate: app=%q crash=%q", app, crash)
	}
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindLaunch}); err != nil {
		t.Fatal(err)
	}
	h.set("running", 5151, 4)
	if app, crash := observeCrash(t, d); app != crashApp || crash != "" {
		t.Fatalf("after launch: app=%q crash=%q", app, crash)
	}
}

// Without the hub's word that the app is not running, the refused read is no crash: DRIVER_ERROR, one more poll.
func TestRemoteNoCrashWithoutState(t *testing.T) {
	for _, state := range []int{0, 2, 4} {
		d, h := crashHubDriver(t)
		observeCrash(t, d)
		h.set("crashed", 0, state)
		_, err := d.Observe(t.Context(), driver.ObserveOptions{})
		wantCode(t, err, errcode.DriverError)
	}
}

// The hub's text never enters an error: it is matched, and a fixed text is reported.
func TestRemoteCrashErrorHasNoServerText(t *testing.T) {
	d, h := crashHubDriver(t)
	h.set("crashed", 0, 1)
	_, err := d.c.Source(t.Context())
	wantCode(t, err, errcode.DriverError)
	if strings.Contains(err.Error(), crashApp) || strings.Contains(err.Error(), "ProxyRequestError") {
		t.Fatalf("server text in %v", err)
	}
}

// An app that is starting (a deep link into the crashed app, a slow launch) is not running for a moment: that is no
// crash, and nothing of it sticks to the screen that follows.
func TestRemoteStartingAppIsNoCrash(t *testing.T) {
	d, h := crashHubDriver(t)
	h.set("crashed", 0, 1)
	waits := onStartingAppWait(t, func() { h.set("running", 5151, 4) })
	if app, crash := observeCrash(t, d); app != crashApp || crash != "" {
		t.Fatalf("starting app: app=%q crash=%q", app, crash)
	}
	if *waits != 1 {
		t.Fatalf("waited %d times for the starting app, want 1", *waits)
	}
	if app, crash := observeCrash(t, d); app != crashApp || crash != "" {
		t.Fatalf("started app: app=%q crash=%q", app, crash)
	}
	h.set("crashed", 0, 1)
	wantCrash(t, d, "process 5151 ended")
}

// The step that starts the app reads the screen once, right after: it must get the started app's screen.
func TestRemoteLaunchWhileTheAppStarts(t *testing.T) {
	d, h := crashHubDriver(t)
	h.set("crashed", 0, 1)
	waits := onStartingAppWait(t, func() { h.set("running", 5151, 4) })
	s := session.New("sess_start", d, redact.Policy{}, time.Minute)
	t.Cleanup(func() { _ = s.Close(context.Background()) })
	_, after, err := s.Do(t.Context(), action.Action{Op: action.OpLaunch, AppID: crashApp}, action.Policy{AllowedApps: []string{crashApp}})
	if err != nil || after == nil || after.AppID != crashApp || after.AppCrash != "" {
		t.Fatalf("launch while the app starts: %+v, %v", after, err)
	}
	if *waits == 0 {
		t.Fatal("the read did not wait for the starting app")
	}
}

// A crash before the app was seen is reported by every read, but does not outlive the app coming to the front.
func TestRemoteCrashBeforeAppWasSeenIsNotLatched(t *testing.T) {
	d, h := crashHubDriver(t)
	h.set("crashed", 0, 1)
	wantCrash(t, d, "before Fahis saw it")
	wantCrash(t, d, "before Fahis saw it")
	h.set("running", 5151, 4)
	if app, crash := observeCrash(t, d); app != crashApp || crash != "" {
		t.Fatalf("app in front again: app=%q crash=%q", app, crash)
	}
}

// On a simulator simctl terminates the app behind WebDriverAgent's back, which then refuses /source in the same words:
// that is never a crash (checkCrash finds the real ones there).
func TestLocalRefusalIsNoCrash(t *testing.T) {
	d, f := crashDriver(t)
	f.setFront(crashApp, 4242, 4)
	observeCrash(t, d)
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindTerminate}); err != nil {
		t.Fatal(err)
	}
	f.setFront("", 0, 1) // activeAppInfo fails for a moment
	f.mu.Lock()
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.HasSuffix(r.URL.Path, "/source") {
			return false
		}
		writeJSON(w, 400, map[string]any{"value": map[string]any{"error": "invalid element state",
			"message": "The application under test with bundle id '" + crashApp + "' is not running, possibly crashed"}})
		return true
	}
	f.mu.Unlock()
	_, err := d.Observe(t.Context(), driver.ObserveOptions{})
	wantCode(t, err, errcode.DriverError)
	f.mu.Lock()
	f.override = nil
	f.mu.Unlock()
	f.setFront(springboard, 77, 1)
	if app, crash := observeCrash(t, d); app != springboard || crash != "" {
		t.Fatalf("after terminate: app=%q crash=%q", app, crash)
	}
}

// newOnCrashHub opens a driver on a hub whose /window/rect refuses as after a crash (measured on TestingBot, iPhone 16:
// a crash landed while the next test's session was set up; DRIVER_ERROR, exit code 4) while queryAppState says state.
// starts: the app runs again while the driver waits.
func newOnCrashHub(t *testing.T, state int, starts bool) (*Driver, error) {
	t.Helper()
	h := &crashHub{app: "crashed", state: state}
	onStartingAppWait(t, func() {
		if starts {
			h.set("running", 4243, 4)
		}
	})
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		refuse := h.app == "crashed" && strings.HasSuffix(r.URL.Path, "/window/rect")
		h.mu.Unlock()
		if refuse {
			r.URL.Path = strings.TrimSuffix(r.URL.Path, "/window/rect") + "/source"
		}
		h.serve(w, r)
	}))
	t.Cleanup(srv.Close)
	hc := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	c, err := NewRemoteClient(srv.URL+"/wd/hub/", RemoteHub{Authorization: hubAuth}, "abc", hc)
	if err != nil {
		t.Fatal(err)
	}
	return New(t.Context(), c, Options{Platform: driver.IOS, BundleID: crashApp, Remote: true, Apps: &RemoteApps{C: c}})
}

func TestRemoteCrashWhileTheSessionIsSetUp(t *testing.T) {
	_, err := newOnCrashHub(t, AppStateNotRunning, false)
	if ec, ok := errcode.As(err); !ok || ec.Code != errcode.PreconditionFailed || !errors.Is(err, driver.ErrAppCrashed) ||
		!strings.Contains(ec.Message, "the app under test crashed (it ended while the session was being set up") {
		t.Fatalf("New: %v", err)
	}
}

// An app that is starting is not a crash: the read is done again. One whose state says it runs, or is not known, is not
// called crashed either.
func TestRemoteSessionSetUpOfALiveAppIsNoCrash(t *testing.T) {
	if d, err := newOnCrashHub(t, AppStateNotRunning, true); err != nil || d.Scale() != 2 {
		t.Fatalf("the app started meanwhile: %v", err)
	}
	for _, state := range []int{0, 2, 3, 4} {
		if _, err := newOnCrashHub(t, state, false); errcode.CodeOf(err) != errcode.DriverError || errors.Is(err, driver.ErrAppCrashed) {
			t.Fatalf("state %d: %v, want the refusal as it was (DRIVER_ERROR)", state, err)
		}
	}
}
