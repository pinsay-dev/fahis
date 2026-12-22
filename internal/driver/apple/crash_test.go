package apple

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// ASR-02: the Apple driver never reported a crash, so an "absent" check passed on the home screen an iOS app had
// crashed to, even after Fahis had seen the app. The driver now learns the app's pid while it is in front and
// reports the crash (RawObservation.AppCrash) once that process is gone or replaced, as the Android driver does.

const (
	crashApp    = "dev.pinsay.fahis.demo"
	springboard = "com.apple.springboard"
)

// fakeApps is an AppOps that only records calls.
type fakeApps struct{ calls []string }

func (a *fakeApps) Launch(_ context.Context, id driver.AppID) error {
	a.calls = append(a.calls, "launch "+string(id))
	return nil
}
func (a *fakeApps) LaunchWithArguments(_ context.Context, id driver.AppID, _ []string) error {
	return a.Launch(context.Background(), id)
}
func (a *fakeApps) Terminate(_ context.Context, id driver.AppID) error {
	a.calls = append(a.calls, "terminate "+string(id))
	return nil
}
func (a *fakeApps) OpenURL(context.Context, string, string) error { return nil }
func (a *fakeApps) Reset(context.Context, driver.AppID) error     { return nil }

func crashDriver(t *testing.T) (*Driver, *fakeWDA) {
	t.Helper()
	f := newFakeWDA(t)
	f.png = pngOf(786, 1704)
	f.sourceXML, f.frontXML = sampleXML, springboardXML
	d, err := New(t.Context(), f.session(), Options{Platform: driver.IOS, BundleID: crashApp, Apps: &fakeApps{},
		Now: func() time.Time { return time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC) }})
	if err != nil {
		t.Fatal(err)
	}
	return d, f
}

func observeCrash(t *testing.T, d *Driver) (app, crash string) {
	t.Helper()
	obs, err := d.Observe(t.Context(), driver.ObserveOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return obs.AppID, obs.AppCrash
}

func TestCrashAfterAppWasSeen(t *testing.T) {
	d, f := crashDriver(t)
	f.setFront(crashApp, 4242, 4)
	if app, crash := observeCrash(t, d); app != crashApp || crash != "" {
		t.Fatalf("app in front: app=%q crash=%q", app, crash)
	}
	f.setFront(springboard, 77, 1) // the app's process is gone: iOS shows the home screen
	app, crash := observeCrash(t, d)
	if app != springboard || !strings.Contains(crash, "process 4242 ended") {
		t.Fatalf("after the crash: app=%q crash=%q", app, crash)
	}
	f.setFront(springboard, 77, 1)
	if _, again := observeCrash(t, d); again != crash {
		t.Fatalf("the crash must stay reported: %q", again)
	}
}

func TestCrashAppReplaced(t *testing.T) {
	d, f := crashDriver(t)
	f.setFront(crashApp, 4242, 4)
	observeCrash(t, d)
	f.setFront(crashApp, 5151, 4)
	if _, crash := observeCrash(t, d); !strings.Contains(crash, "process 4242 ended") || !strings.Contains(crash, "5151") {
		t.Fatalf("crash=%q", crash)
	}
}

// Controls: no crash is reported for an app sent to the background, an app never seen in front, a WDA that names
// no pid or cannot tell the app's state, and after the driver itself launched or terminated the app.
func TestNoCrashControls(t *testing.T) {
	t.Run("backgrounded", func(t *testing.T) {
		d, f := crashDriver(t)
		f.setFront(crashApp, 4242, 4)
		observeCrash(t, d)
		for _, state := range []int{2, 3} {
			f.setFront(springboard, 77, state)
			if _, crash := observeCrash(t, d); crash != "" {
				t.Fatalf("state %d: crash=%q", state, crash)
			}
		}
	})
	t.Run("never seen in front", func(t *testing.T) {
		d, f := crashDriver(t)
		f.setFront(springboard, 77, 1)
		if _, crash := observeCrash(t, d); crash != "" {
			t.Fatalf("crash=%q", crash)
		}
	})
	t.Run("state unknown", func(t *testing.T) {
		d, f := crashDriver(t)
		f.setFront(crashApp, 4242, 4)
		observeCrash(t, d)
		f.setFront(springboard, 77, 0) // POST /wda/apps/state is not answered
		if _, crash := observeCrash(t, d); crash != "" {
			t.Fatalf("crash=%q", crash)
		}
	})
	for _, kind := range []driver.ActionKind{driver.KindLaunch, driver.KindTerminate} {
		t.Run("after "+string(kind), func(t *testing.T) {
			d, f := crashDriver(t)
			f.setFront(crashApp, 4242, 4)
			observeCrash(t, d)
			if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: kind}); err != nil {
				t.Fatal(err)
			}
			f.setFront(crashApp, 5151, 4)
			if _, crash := observeCrash(t, d); crash != "" {
				t.Fatalf("new process after %s: crash=%q", kind, crash)
			}
			f.setFront(springboard, 77, 1)
			if _, crash := observeCrash(t, d); !strings.Contains(crash, "process 5151 ended") {
				t.Fatalf("the new process is watched: crash=%q", crash)
			}
		})
	}
}

// A latched crash stays reported when activeAppInfo fails.
func TestCrashLatchedWhenActiveAppInfoFails(t *testing.T) {
	d, f := crashDriver(t)
	f.setFront(crashApp, 4242, 4)
	observeCrash(t, d)
	f.setFront(springboard, 77, 1)
	_, crash := observeCrash(t, d)
	f.setFront("", 0, 0) // activeAppInfo is no longer answered; the session source still is
	if _, again := observeCrash(t, d); crash == "" || again != crash {
		t.Fatalf("crash=%q, then %q", crash, again)
	}
}

// activeAppInfo answering 200 with no bundleId (iOS between apps, a hub) keeps a latched crash, like a failing call.
func TestCrashLatchedWhenActiveAppInfoNamesNoApp(t *testing.T) {
	d, f := crashDriver(t)
	f.setFront(crashApp, 4242, 4)
	observeCrash(t, d)
	f.setFront(springboard, 77, 1)
	_, crash := observeCrash(t, d)
	f.mu.Lock()
	f.activeEmpty = true
	f.mu.Unlock()
	if _, again := observeCrash(t, d); crash == "" || again != crash {
		t.Fatalf("crash=%q, then %q", crash, again)
	}
}

// The driver's own open_link and clear_state of the app reset the pid; a launch or terminate of another app does not.
func TestCrashResetOnlyForTheAppUnderTest(t *testing.T) {
	for _, a := range []driver.ResolvedAction{{Kind: driver.KindOpenLink, URL: "demo://x"}, {Kind: driver.KindClearState}} {
		t.Run(string(a.Kind), func(t *testing.T) {
			d, f := crashDriver(t)
			d.caps[driver.CapDeepLink], d.caps[driver.CapAppReset] = driver.Supported(), driver.Supported()
			f.setFront(crashApp, 4242, 4)
			observeCrash(t, d)
			if _, err := d.Execute(t.Context(), a); err != nil {
				t.Fatal(err)
			}
			f.setFront(crashApp, 5151, 4)
			if _, crash := observeCrash(t, d); crash != "" {
				t.Fatalf("crash=%q", crash)
			}
		})
	}
	for _, kind := range []driver.ActionKind{driver.KindLaunch, driver.KindTerminate} {
		t.Run(string(kind)+" of another app", func(t *testing.T) {
			d, f := crashDriver(t)
			f.setFront(crashApp, 4242, 4)
			observeCrash(t, d)
			if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: kind, TargetApp: "com.apple.Preferences"}); err != nil {
				t.Fatal(err)
			}
			f.setFront(springboard, 77, 1)
			if _, crash := observeCrash(t, d); !strings.Contains(crash, "process 4242 ended") {
				t.Fatalf("crash=%q", crash)
			}
		})
	}
}

// A system alert over the running app is named SpringBoard, like the home screen; apps/state tells them apart.
func TestAppUnderTestInFront(t *testing.T) {
	d, f := crashDriver(t)
	for state, want := range map[int]bool{4: true, 3: false, 1: false} {
		f.setFront(springboard, 77, state)
		if in, err := d.AppUnderTestInFront(t.Context()); err != nil || in != want {
			t.Fatalf("state %d: %v, %v", state, in, err)
		}
	}
	f.setFront(springboard, 77, 0) // apps/state not answered
	if in, err := d.AppUnderTestInFront(t.Context()); err == nil || in {
		t.Fatalf("unknown state: %v, %v", in, err)
	}
}

// After a launch that did not answer, apps/state tells an app that died while starting (1) from one that runs.
func TestAppUnderTestNotRunning(t *testing.T) {
	d, f := crashDriver(t)
	d.launchAsked.Store(true)
	for state, want := range map[int]bool{1: true, 4: false, 3: false} {
		f.setFront(springboard, 77, state)
		if gone, err := d.AppUnderTestNotRunning(t.Context()); err != nil || gone != want {
			t.Fatalf("state %d: %v, %v", state, gone, err)
		}
	}
	f.setFront(springboard, 77, 0) // apps/state not answered
	if gone, err := d.AppUnderTestNotRunning(t.Context()); err == nil || gone {
		t.Fatalf("unknown state: %v, %v", gone, err)
	}
}

func TestAppUnderTestNotRunningNoBundleID(t *testing.T) {
	d, _ := crashDriver(t)
	d.opts.BundleID = ""
	if gone, err := d.AppUnderTestNotRunning(t.Context()); err == nil || gone {
		t.Fatalf("no bundle id: %v, %v", gone, err)
	}
}

// hangDriver is a remote driver on an httptest hub (a real transport, so the request trace fires) that never answers
// an execute script holding the text set with setHang (until the request's context ends) and says apps/state 1
// (not running). The app's URL is set, so a reset runs.
func hangDriver(t *testing.T, hang string) (d *Driver, apps *RemoteApps, setHang func(string)) {
	t.Helper()
	var mu sync.Mutex
	cur := hang
	seen := map[string]int{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		h := cur
		if name, n, ok := strings.Cut(h, "#"); ok { // "name#2": hang from the second call holding name on
			h = ""
			if strings.Contains(string(b), name) {
				seen[name]++
				if k, _ := strconv.Atoi(n); seen[name] >= k {
					h = name
				}
			}
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case h != "" && strings.Contains(string(b), h):
			<-r.Context().Done()
		case strings.HasSuffix(r.URL.Path, "/screenshot"):
			_, _ = io.WriteString(w, `{"value":"`+base64.StdEncoding.EncodeToString(pngOf(786, 1704))+`"}`)
		case strings.HasSuffix(r.URL.Path, "/window/rect"):
			_, _ = io.WriteString(w, `{"value":{"x":0,"y":0,"width":393,"height":852}}`)
		case strings.Contains(string(b), "queryAppState"):
			_, _ = io.WriteString(w, `{"value":1}`)
		default:
			_, _ = io.WriteString(w, `{"value":null}`)
		}
	}))
	t.Cleanup(srv.Close)
	hc := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	c, err := NewRemoteClient(srv.URL+"/wd/hub/", RemoteHub{Authorization: hubAuth}, "abc", hc)
	if err != nil {
		t.Fatal(err)
	}
	apps = &RemoteApps{C: c, AppURL: "tb://app"}
	d, err = New(t.Context(), c, Options{Platform: driver.IOS, BundleID: crashApp, Remote: true, Apps: apps})
	if err != nil {
		t.Fatal(err)
	}
	return d, apps, func(h string) { mu.Lock(); cur = h; mu.Unlock() }
}

func launchAction() driver.ResolvedAction { return driver.ResolvedAction{Kind: driver.KindLaunch} }

// shortCtx is a context that ends after 100 ms.
func shortCtx(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	t.Cleanup(cancel)
	return ctx
}

// K needs the launch command itself to have been sent: a terminate before it that did not answer is no start crash.
func TestAppUnderTestNotRunningTerminateDidNotAnswer(t *testing.T) {
	d, _, _ := hangDriver(t, "terminateApp")
	if err := d.app(shortCtx(t), launchAction()); err == nil {
		t.Fatal("the launch should not have answered")
	}
	gone, err := d.AppUnderTestNotRunning(t.Context())
	if gone || errcode.CodeOf(err) != errcode.UnsupportedCapability || !strings.Contains(err.Error(), "the launch command was not sent") {
		t.Fatalf("terminate unanswered: %v, %v", gone, err)
	}
}

// (c) A plain launch whose launch command hangs: the command was written, so the app's state decides.
func TestAppUnderTestNotRunningLaunchDidNotAnswer(t *testing.T) {
	d, _, _ := hangDriver(t, "launchApp")
	if err := d.app(shortCtx(t), launchAction()); err == nil {
		t.Fatal("the launch should not have answered")
	}
	if gone, err := d.AppUnderTestNotRunning(t.Context()); err != nil || !gone {
		t.Fatalf("launch unanswered: %v, %v", gone, err)
	}
}

// (a) The mark of an earlier launch must not count when a later launch fails or hangs in its reset: the launch the
// test asked for never went out, so "not running" is no crash.
func TestAppUnderTestNotRunningResetDidNotAnswer(t *testing.T) {
	d, apps, setHang := hangDriver(t, "")
	if err := d.app(t.Context(), launchAction()); err != nil || !apps.LaunchSent() {
		t.Fatalf("first launch: err=%v sent=%v", err, apps.LaunchSent())
	}
	setHang("removeApp")
	clear := launchAction()
	clear.ClearState = true
	if err := d.app(shortCtx(t), clear); err == nil {
		t.Fatal("the reset should not have answered")
	}
	gone, err := d.AppUnderTestNotRunning(t.Context())
	if gone || errcode.CodeOf(err) != errcode.UnsupportedCapability || !strings.Contains(err.Error(), "the launch command was not sent") {
		t.Fatalf("reset unanswered: %v, %v", gone, err)
	}
}

// ForgetLaunch drops the evidence of the launch before: until a new launch is asked, "not running" is no crash.
func TestAppUnderTestNotRunningForgetLaunch(t *testing.T) {
	d, apps, _ := hangDriver(t, "")
	if err := d.app(t.Context(), launchAction()); err != nil || !apps.LaunchSent() {
		t.Fatalf("first launch: err=%v sent=%v", err, apps.LaunchSent())
	}
	d.ForgetLaunch()
	gone, err := d.AppUnderTestNotRunning(t.Context())
	if gone || errcode.CodeOf(err) != errcode.UnsupportedCapability || !strings.Contains(err.Error(), "the launch command was not sent") {
		t.Fatalf("after ForgetLaunch: %v, %v", gone, err)
	}
	if err := d.app(t.Context(), launchAction()); err != nil {
		t.Fatalf("second launch: %v", err)
	}
	if gone, err := d.AppUnderTestNotRunning(t.Context()); err != nil || !gone {
		t.Fatalf("after a new launch the state decides: %v, %v", gone, err)
	}
}

// A reset that launches and terminates the app by itself (TestingBot) leaves the app manager's mark true: it must
// not count when the reset then fails.
func TestAppUnderTestNotRunningResetFailsAfterItsOwnLaunch(t *testing.T) {
	d, apps, setHang := hangDriver(t, "")
	setHang("terminateApp#2") // the reset's own launch-then-terminate: the launch goes out, the terminate after it hangs
	clear := launchAction()
	clear.ClearState = true
	if err := d.app(shortCtx(t), clear); err == nil {
		t.Fatal("the reset should not have finished")
	}
	if !apps.LaunchSent() {
		t.Fatal("the reset's own launch should have set the mark")
	}
	gone, err := d.AppUnderTestNotRunning(t.Context())
	if gone || errcode.CodeOf(err) != errcode.UnsupportedCapability {
		t.Fatalf("reset failed: %v, %v", gone, err)
	}
}

// (b) A permission step that fails (TestingBot grants nothing at runtime) also means the launch was never handed over.
func TestAppUnderTestNotRunningPermissionStepFails(t *testing.T) {
	d, apps, _ := hangDriver(t, "")
	if err := d.app(t.Context(), launchAction()); err != nil || !apps.LaunchSent() {
		t.Fatalf("first launch: err=%v sent=%v", err, apps.LaunchSent())
	}
	perm := launchAction()
	perm.Permissions = map[string]string{"camera": "allow"}
	if err := d.app(t.Context(), perm); err == nil {
		t.Fatal("the permission step should have failed")
	}
	gone, err := d.AppUnderTestNotRunning(t.Context())
	if gone || errcode.CodeOf(err) != errcode.UnsupportedCapability {
		t.Fatalf("permission step failed: %v, %v", gone, err)
	}
}
