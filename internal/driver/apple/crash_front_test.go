package apple

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// fakeGoneWait replaces the wait between two reads of an app whose source says it is gone; no test sleeps for it.
func fakeGoneWait(t *testing.T, f func(n int) bool) *int {
	t.Helper()
	n, old := 0, waitSourceGone
	waitSourceGone = func(context.Context, time.Duration) bool { n++; return f(n) }
	t.Cleanup(func() { waitSourceGone = old })
	return &n
}

func setGoneWait(t *testing.T, d time.Duration) {
	t.Helper()
	old := sourceGoneWait
	sourceGoneWait = d
	t.Cleanup(func() { sourceGoneWait = old })
}

// For a moment after a crash on a simulator WebDriverAgent still names the app in front and running, its session
// source is stale, and the session-less source is already the home screen (measured on iOS 27.2). That home screen was
// reported as the app's own, so an absence check passed on it. The front app is asked again instead.
func TestCrashWhileTheAppIsStillNamedInFront(t *testing.T) {
	for _, seen := range []bool{true, false} {
		d, f := crashDriver(t)
		f.setFront(crashApp, 4242, 4)
		if seen {
			observeCrash(t, d)
		}
		f.sessionSourceError("stale element reference")
		waits := fakeGoneWait(t, func(n int) bool {
			if n == 3 {
				f.setFront(springboard, 77, 1)
			}
			return true
		})
		app, crash := observeCrash(t, d)
		if app != springboard || !strings.Contains(crash, "process 4242 ended") || *waits != 3 {
			t.Errorf("seen before=%v: app=%q crash=%q after %d waits", seen, app, crash, *waits)
		}
	}
}

// The source of an app that stays in front can fail once (a busy app): the next read gives its own tree.
func TestSourceGoneOnceIsReadAgain(t *testing.T) {
	d, f := crashDriver(t)
	f.setFront(crashApp, 4242, 4)
	f.sessionSourceError("unknown error")
	waits := fakeGoneWait(t, func(int) bool {
		f.mu.Lock()
		f.override = nil
		f.mu.Unlock()
		return true
	})
	obs, err := d.Observe(t.Context(), driver.ObserveOptions{})
	if err != nil || obs.AppID != crashApp || obs.AppCrash != "" || obs.NodeCount != 3 || *waits != 1 {
		t.Fatalf("obs=%+v err=%v waits=%d", obs, err, *waits)
	}
}

// A source that stays gone while the app stays named in front is an error, never another screen under the app's name,
// and the reads are bounded; a run that ends during the wait stops them.
func TestSourceGoneForGoodIsAnError(t *testing.T) {
	setGoneWait(t, time.Hour) // only the number of reads ends them here
	for _, wire := range []string{"stale element reference", "unknown error"} {
		t.Run(wire, func(t *testing.T) {
			d, f := crashDriver(t)
			f.setFront(crashApp, 4242, 4)
			f.sessionSourceError(wire)
			waits := fakeGoneWait(t, func(int) bool { return true })
			obs, err := d.Observe(t.Context(), driver.ObserveOptions{})
			if errcode.CodeOf(err) != errcode.DriverError || *waits != sourceGoneReads {
				t.Fatalf("obs=%+v err=%v waits=%d", obs, err, *waits)
			}
			waits = fakeGoneWait(t, func(int) bool { return false })
			if _, err := d.Observe(t.Context(), driver.ObserveOptions{}); err == nil || *waits != 1 {
				t.Fatalf("stopped: err=%v waits=%d", err, *waits)
			}
		})
	}
}

// The read after a hub's app turned out to be starting is asked again too: its source can still be stale.
func TestRemoteStartedAppWithAStaleSourceIsReadAgain(t *testing.T) {
	d, h := crashHubDriver(t)
	h.set("crashed", 0, 1)
	onStartingAppWait(t, func() { h.set("starting", 5151, 4) })
	waits := fakeGoneWait(t, func(int) bool { h.set("running", 5151, 4); return true })
	if app, crash := observeCrash(t, d); app != crashApp || crash != "" || *waits != 1 {
		t.Fatalf("app=%q crash=%q waits=%d", app, crash, *waits)
	}
	h.set("crashed", 0, 1)
	d.resetPID()
	onStartingAppWait(t, func() { h.set("starting", 5151, 4) })
	fakeGoneWait(t, func(int) bool { return true })
	_, err := d.Observe(t.Context(), driver.ObserveOptions{})
	wantCode(t, err, errcode.DriverError) // one unsatisfied poll of a wait, not its end
}

// A read that stalls while the app is asked again ends with the recovery's own limit, not the client's long timeout.
func TestStalledReadOfAGoneSourceIsBounded(t *testing.T) {
	setGoneWait(t, 200*time.Millisecond)
	d, f := crashDriver(t)
	f.setFront(crashApp, 4242, 4)
	f.sessionSourceError("stale element reference")
	fakeGoneWait(t, func(int) bool {
		f.mu.Lock()
		f.override = func(_ http.ResponseWriter, r *http.Request) bool {
			select { // answers nothing until the client gives up
			case <-r.Context().Done():
			case <-time.After(3 * time.Second):
			}
			return true
		}
		f.mu.Unlock()
		return true
	})
	start := time.Now()
	_, err := d.Observe(t.Context(), driver.ObserveOptions{})
	wantCode(t, err, errcode.DriverError)
	if took := time.Since(start); took > 2*time.Second || !strings.Contains(err.Error(), "cannot read its screen") {
		t.Fatalf("took %v, err=%v", took, err)
	}
}

// The caller's own deadline during such a read stays the caller's error.
func TestCallerDeadlineDuringAGoneSourceIsKept(t *testing.T) {
	d, f := crashDriver(t)
	f.setFront(crashApp, 4242, 4)
	f.sessionSourceError("stale element reference")
	ctx, cancel := context.WithCancel(t.Context())
	fakeGoneWait(t, func(int) bool { cancel(); return true })
	if _, err := d.Observe(ctx, driver.ObserveOptions{}); err == nil || strings.Contains(err.Error(), "cannot read its screen") {
		t.Fatalf("err=%v", err)
	}
}

// iOS started the crashed app again and its source stays stale: the crash is reported, not a driver error, so the
// session may still dispatch the launch that recovers from it (driver.ErrAppCrashed).
func TestSourceGoneForGoodAfterACrashReportsTheCrash(t *testing.T) {
	setGoneWait(t, time.Hour)
	d, f := crashDriver(t)
	f.setFront(crashApp, 4242, 4)
	observeCrash(t, d)
	f.setFront(crashApp, 5151, 4)
	f.sessionSourceError("stale element reference")
	fakeGoneWait(t, func(int) bool { return true })
	_, err := d.Observe(t.Context(), driver.ObserveOptions{})
	wantCode(t, err, errcode.PreconditionFailed)
	if !errors.Is(err, driver.ErrAppCrashed) || !strings.Contains(err.Error(), "process 4242 ended") {
		t.Fatalf("err=%v", err)
	}
}
