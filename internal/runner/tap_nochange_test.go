package runner

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/snapshot"
	"github.com/pinsay-dev/fahis/internal/target"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

// tapChangeOpener taps "go" on a fake of platform p whose scene, once the tap was dispatched, is changed(n) for
// the n-th observation after it (nil: the scene never changes).
func tapChangeOpener(p driver.Platform, changed func(n int) bool) *fakeOpener {
	return &fakeOpener{newDrv: func(int) *fakeDriver {
		d := &fakeDriver{platform: p, caps: defaultCaps()}
		d.caps[driver.CapLongPress] = driver.Supported()
		after := 0
		d.scene = func(int) []node {
			if d.executeCount() == 0 {
				return []node{titleNode, goNode}
			}
			after++
			if changed != nil && changed(after) {
				return []node{{id: "title", text: "Paid", bounds: titleNode.bounds}, goNode}
			}
			return []node{titleNode, goNode}
		}
		return d
	}}
}

const longPressGo = `  - id: go
    long_press:
      target: {selector: {accessibilityId: go}}
`

// TestIOSTapNoChangeWarns (L4, CEO d-01ma8j4ph3e2tw01d3ztq9g7vg option 2): on iOS a touchable layer that is not in
// the accessibility tree can take an element tap while Fahis sees the target uncovered. The step still passes, but a
// tap after which the app's tree did not change within about 1 s carries a warning saying so. A tap that changes the
// tree at once or later in the window, and any tap on Android (its covered check refuses such taps), have none.
func TestIOSTapNoChangeWarns(t *testing.T) {
	var waited []time.Duration
	fakeTapWait(t, func(_ context.Context, d time.Duration) bool { waited = append(waited, d); return true })

	tests := []struct {
		name     string
		platform driver.Platform
		changed  func(n int) bool
		wantWarn bool
		worker   bool   // a session without DoWith, as a remote worker's
		step     string // default tapGo
	}{
		{name: "ios unchanged", platform: driver.IOS, wantWarn: true},
		{name: "ios changed at once", platform: driver.IOS, changed: func(int) bool { return true }},
		{name: "ios changed within the window", platform: driver.IOS, changed: func(n int) bool { return n > 1 }},
		{name: "android unchanged", platform: driver.Android},
		{name: "ios worker unchanged", platform: driver.IOS, wantWarn: true, worker: true},
		{name: "ios worker changed at once", platform: driver.IOS, changed: func(int) bool { return true }, worker: true},
		{name: "ios long_press unchanged", platform: driver.IOS, step: longPressGo},
	}
	observes := map[string]int{}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			op := tapChangeOpener(tc.platform, tc.changed)
			opts := testOptions(op)
			if tc.worker {
				opts = testOptions(plainOpener{op})
			}
			step := tc.step
			if step == "" {
				step = tapGo
			}
			waited = nil
			tr := runOne(t, opts, writeTest(t, t.TempDir(), "a.fahis.yaml", "", step+assertTitleAny))
			a := lastAttempt(tr)
			s := stepByID(a, "go")
			if s == nil || s.Status != StepPassed {
				t.Fatalf("result=%s step=%+v: the tap must still pass", tr.Result, s)
			}
			warned := false
			for _, w := range s.Warnings {
				if strings.HasPrefix(w, WarnTapNoChange) {
					warned = true
				}
			}
			if warned != tc.wantWarn {
				t.Fatalf("warnings %q: warned %v, want %v", s.Warnings, warned, tc.wantWarn)
			}
			if tc.wantWarn && (len(waited) != 1 || waited[0] <= 0 || waited[0] > tapChangeWindow) {
				t.Fatalf("waited %v before the late read, want once, up to the %v window", waited, tapChangeWindow)
			}
			if got := op.driverAt(0).executeCount(); got != 1 {
				t.Fatalf("dispatched %d times, want 1", got)
			}
			op.driverAt(0).mu.Lock()
			observes[tc.name] = op.driverAt(0).observes
			op.driverAt(0).mu.Unlock()
		})
	}
	// A tap whose tree changed at once costs no read more than a tap on Android, which is never checked.
	if observes["ios changed at once"] != observes["android unchanged"] {
		t.Fatalf("observations: ios changed at once %d, android %d: a changed tap must not read again",
			observes["ios changed at once"], observes["android unchanged"])
	}
}

// fakeTapWait replaces the wait for the tap's change window for one test: no test sleeps for it.
func fakeTapWait(t *testing.T, f func(ctx context.Context, d time.Duration) bool) {
	old := waitTapWindow
	waitTapWindow = f
	t.Cleanup(func() { waitTapWindow = old })
}

// observeStub is a session whose Observe runs during (if set), then returns snap or err, and counts its calls.
type observeStub struct {
	target.Stepper
	snap   *snapshot.Snapshot
	err    error
	calls  int
	during func()
}

func (o *observeStub) Observe(context.Context) (*snapshot.Snapshot, error) {
	o.calls++
	if o.during != nil {
		o.during()
	}
	return o.snap, o.err
}

// tapUnchanged never turns a late read that failed, or a run that was stopped, into a warning, and a stopped run
// reads nothing more.
func TestTapUnchangedFailedOrCancelled(t *testing.T) {
	snap := &snapshot.Snapshot{SnapshotID: "s1", Platform: driver.IOS, AppID: "app", Complete: true}
	same := *snap
	same.SnapshotID = "s2"

	stub := &observeStub{snap: &same}
	e := &executor{sess: stub, t: &testspec.Test{}}
	if !e.tapUnchanged(context.Background(), snap, &same, time.Now().Add(-time.Hour)) || stub.calls != 1 {
		t.Fatalf("an unchanged tree read late: no warning (calls %d)", stub.calls)
	}

	stub = &observeStub{err: errors.New("hierarchy read failed")}
	e.sess = stub
	if e.tapUnchanged(context.Background(), snap, &same, time.Now().Add(-time.Hour)) {
		t.Fatal("a failed late read gave a warning")
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	stub = &observeStub{snap: &same}
	e.sess = stub
	if e.tapUnchanged(ctx, snap, &same, time.Now().Add(-time.Hour)) || stub.calls != 0 {
		t.Fatalf("a stopped run (window over): warned or read again (calls %d)", stub.calls)
	}

	ctx, cancel = context.WithCancel(context.Background())
	stub = &observeStub{snap: &same}
	e.sess = stub
	fakeTapWait(t, func(ctx context.Context, _ time.Duration) bool { cancel(); <-ctx.Done(); return false })
	if e.tapUnchanged(ctx, snap, &same, time.Now().Add(time.Hour)) || stub.calls != 0 {
		t.Fatalf("a run stopped in the window: warned or read again (calls %d)", stub.calls)
	}

	// The run stopped during the late read, which still returned a screen: no warning.
	ctx, cancel = context.WithCancel(context.Background())
	stub = &observeStub{snap: &same, during: cancel}
	e.sess = stub
	if e.tapUnchanged(ctx, snap, &same, time.Now().Add(-time.Hour)) || stub.calls != 1 {
		t.Fatalf("a run stopped during the late read: warned (calls %d)", stub.calls)
	}

	// Too little of the run's time is left for the window and the read: the check is skipped, so the hint never
	// eats the time of the steps that check the tap's effect.
	ctx, cancel = context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	stub = &observeStub{snap: &same}
	e.sess = stub
	fakeTapWait(t, func(context.Context, time.Duration) bool { t.Fatal("waited with too little time left"); return false })
	if e.tapUnchanged(ctx, snap, &same, time.Now()) || stub.calls != 0 {
		t.Fatalf("too little time left: warned or read again (calls %d)", stub.calls)
	}

	// No read after the tap (none came back): the late read decides.
	stub = &observeStub{snap: &same}
	e.sess = stub
	if !e.tapUnchanged(context.Background(), snap, nil, time.Now().Add(-time.Hour)) || stub.calls != 1 {
		t.Fatalf("no read after the tap: no late read (calls %d)", stub.calls)
	}
}

const assertTitleAny = `  - id: check
    assert:
      predicate:
        kind: exists
        selector: {accessibilityId: title}
`
