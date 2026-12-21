package runner

import (
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/target"
)

// On a real iPhone iOS still names the app in front for a moment after the tap that leaves it has returned (measured
// 0.4 to 0.7 s on TestingBot), so an absence checked at once passed on a screen the test was already leaving.

const settingsApp = "com.apple.Preferences"

// leavingDriver is a fake of platform p whose tap makes app the app in front once leaves has passed since the tap; until
// then the app under test is named.
func leavingDriver(p driver.Platform, leaves time.Duration, app string) func(int) *fakeDriver {
	return func(int) *fakeDriver {
		d := &fakeDriver{platform: p, caps: defaultCaps()}
		var tapped time.Time
		d.executeHook = func(int, driver.ResolvedAction) (driver.ActionResult, error) {
			tapped = time.Now()
			return driver.ActionResult{Outcome: driver.OutcomeConfirmed, DispatchedAt: time.Now().UTC()}, nil
		}
		d.scene = func(int) []node {
			if tapped.IsZero() {
				return []node{titleNode, goNode}
			}
			return []node{{id: "title", text: "Leaving", bounds: titleNode.bounds}} // changed at once: no no-change wait
		}
		d.appAt = func(int) string {
			if !tapped.IsZero() && time.Since(tapped) >= leaves {
				return app
			}
			return testApp
		}
		return d
	}
}

const absentNothing = "{kind: absent, selector: {accessibilityId: nothing}}"

// absenceSteps are the places a satisfied absence decides something. Each has a step "w".
var absenceSteps = map[string]string{
	"assert absent": absentAssert("absent"),
	"assert count":  absentAssert("count"),
	"wait":          waitStep(10000, "absent", "nothing") + assertTitleAny,
	"when": "  - id: w\n    run_flow:\n      when: {absent: {accessibilityId: nothing}}\n      steps:\n        - id: x\n          assert:\n            predicate: " +
		absentNothing + "\n" + assertTitleAny,
	"while": "  - id: w\n    repeat:\n      times: 1\n      while: " + absentNothing + "\n      steps:\n        - id: x\n          assert:\n            predicate: " +
		absentNothing + "\n" + assertTitleAny,
	"skipIfAbsent":      "  - id: w\n    tap:\n      target: {selector: {accessibilityId: nothing}}\n    skipIfAbsent: true\n    absentTimeoutMs: 100\n" + assertTitleAny,
	"skipIfAbsent wait": strings.Replace(waitStep(100, "exists", "nothing"), "    wait:\n", "    skipIfAbsent: true\n    wait:\n", 1) + assertTitleAny,
}

func TestAbsenceRightAfterLeavingTheApp(t *testing.T) {
	for name, step := range absenceSteps {
		for _, leaves := range []time.Duration{700 * time.Millisecond, 1300 * time.Millisecond} {
			t.Run(name+" "+leaves.String(), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					drv := leavingDriver(driver.IOS, leaves, settingsApp)
					tr := guardRun(t, guardOptions(drv), "3000", tapGo+step, "")
					s := stepByID(lastAttempt(tr), "w")
					if tr.Result != Failed || s.ErrorCode != string(errcode.PreconditionFailed) ||
						!strings.Contains(s.Message, "not in front") || !strings.Contains(s.Message, "(in front: "+settingsApp+")") {
						t.Fatalf("result=%s step=%+v", tr.Result, s)
					}
				})
			})
		}
	}
}

// The app stays in front: every absence passes, judged on a screen read once the window has ended. Android, and a guard
// that is off, take the first screen as before.
func TestAbsenceAfterAnActionInTheApp(t *testing.T) {
	for name, step := range absenceSteps {
		for _, tc := range []struct {
			name     string
			platform driver.Platform
			guard    string
			app      string
			late     bool // the deciding read waits for the window's end
		}{
			{"ios", driver.IOS, "3000", testApp, true},
			{"android", driver.Android, "3000", testApp, false},
			{"ios guard off", driver.IOS, "0", settingsApp, false},
		} {
			t.Run(name+" "+tc.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					drv := leavingDriver(tc.platform, 700*time.Millisecond, tc.app)
					start := time.Now()
					tr := guardRun(t, guardOptions(drv), tc.guard, tapGo+step, "")
					took := time.Since(start)
					if tr.Result != Passed {
						t.Fatalf("result=%s step=%+v", tr.Result, stepByID(lastAttempt(tr), "w"))
					}
					if tc.late != (took >= session.AppLeaveWindow) || took > session.AppLeaveWindow+time.Second {
						t.Fatalf("took %v, want late=%v", took, tc.late)
					}
				})
			})
		}
	}
}

// An absence that does not hold fails at once, and a later one is not delayed.
func TestAbsenceWindowOnlyDelaysAPass(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		drv := leavingDriver(driver.IOS, time.Hour, testApp)
		start := time.Now()
		tr := guardRun(t, guardOptions(drv), "3000", tapGo+strings.Replace(absentAssert("absent"), "nothing", "title", 1), "")
		if s := stepByID(lastAttempt(tr), "w"); s.ErrorCode != string(errcode.AssertionFailed) || time.Since(start) >= session.AppLeaveWindow {
			t.Fatalf("took %v, step=%+v", time.Since(start), s)
		}
		second := strings.Replace(absentAssert("absent"), "id: w", "id: w2", 1)
		tr = guardRun(t, guardOptions(drv), "3000", tapGo+absentAssert("absent")+second, "")
		if s := stepByID(lastAttempt(tr), "w2"); tr.Result != Passed || s.DurationMs != 0 {
			t.Fatalf("result=%s step=%+v", tr.Result, s)
		}
	})
}

// The window's pause does not use up a wait's timeout: an absence that must stay stable still can, and a wait whose
// element stays ends at its own timeout.
func TestStableAbsenceWaitAfterAnAction(t *testing.T) {
	stable := func(sel string) string {
		return strings.Replace(waitStep(1000, "absent", sel), "timeoutMs: 1000\n", "timeoutMs: 1000\n      stableForMs: 500\n", 1) + assertTitleAny
	}
	for name, tc := range map[string]struct {
		sel, app string
		code     errcode.Code
		took     time.Duration
	}{
		"stays":         {"nothing", testApp, "", session.AppLeaveWindow + 500*time.Millisecond},
		"leaves":        {"nothing", settingsApp, errcode.PreconditionFailed, session.AppLeaveWindow + time.Second},
		"still present": {"title", testApp, errcode.WaitTimeout, time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				tr := guardRun(t, guardOptions(leavingDriver(driver.IOS, 700*time.Millisecond, tc.app)), "3000", tapGo+stable(tc.sel), "")
				s := stepByID(lastAttempt(tr), "w")
				if took := time.Duration(s.DurationMs) * time.Millisecond; s.ErrorCode != string(tc.code) || took < tc.took || took > tc.took+300*time.Millisecond {
					t.Fatalf("result=%s step=%+v", tr.Result, s)
				}
			})
		})
	}
}

// An absence that held at first but not at the window's end fails: the later screen is the one judged.
func TestAbsenceThatEndsInTheWindowFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		drv := leavingDriver(driver.IOS, time.Hour, testApp)
		late := func(i int) *fakeDriver {
			d := drv(i)
			scene, start := d.scene, time.Now()
			d.scene = func(n int) []node {
				if d.executeCount() == 0 {
					start = time.Now()
				} else if time.Since(start) >= 1200*time.Millisecond {
					return []node{titleNode, {id: "nothing", text: "Payment failed", bounds: goNode.bounds}}
				}
				return scene(n)
			}
			return d
		}
		tr := guardRun(t, guardOptions(late), "3000", tapGo+absentAssert("absent"), "")
		if s := stepByID(lastAttempt(tr), "w"); s.ErrorCode != string(errcode.AssertionFailed) {
			t.Fatalf("result=%s step=%+v", tr.Result, s)
		}
	})
}

// slowOpener's reads after the tap take long; the screen is the one at the read's start.
type slowOpener struct {
	*fakeOpener
	long time.Duration
}

func (o slowOpener) Open(ctx context.Context, opt target.Options) (*target.Opened, error) {
	op, err := o.fakeOpener.Open(ctx, opt)
	if err == nil {
		op.Session.Driver = &slowDriver{op.Session.Driver, o.long}
	}
	return op, err
}

type slowDriver struct {
	driver.Driver
	long time.Duration
}

func (d *slowDriver) Observe(ctx context.Context, o driver.ObserveOptions) (driver.RawObservation, error) {
	obs, err := d.Driver.Observe(ctx, o)
	if d.Driver.(*fakeDriver).executeCount() > 0 {
		time.Sleep(d.long)
	}
	return obs, err
}

// A slow read that spans the window's end and did find the element decides a skipIfAbsent wait; it is not thrown away.
func TestSlowSkipIfAbsentWaitKeepsAMatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var tapped time.Time
		op := &fakeOpener{newDrv: func(int) *fakeDriver {
			d := &fakeDriver{platform: driver.IOS, caps: defaultCaps()}
			d.executeHook = func(int, driver.ResolvedAction) (driver.ActionResult, error) {
				tapped = time.Now()
				return driver.ActionResult{Outcome: driver.OutcomeConfirmed, DispatchedAt: time.Now().UTC(), Duration: time.Millisecond}, nil
			}
			d.scene = func(int) []node {
				if at := time.Since(tapped); !tapped.IsZero() && at < 1900*time.Millisecond {
					return []node{{id: "title", text: "Paid", bounds: titleNode.bounds}, {id: "banner", text: "Saved", bounds: goNode.bounds}}
				}
				return []node{titleNode, goNode}
			}
			return d
		}}
		step := strings.Replace(waitStep(100, "exists", "banner"), "    wait:\n", "    skipIfAbsent: true\n    wait:\n", 1)
		o := testOptions(slowOpener{op, 1500 * time.Millisecond})
		o.RunsDir = ""
		tr := guardRun(t, o, "3000", tapGo+step+assertTitleAny, "")
		if s := stepByID(lastAttempt(tr), "w"); s.Status != StepPassed {
			t.Fatalf("result=%s step=%+v", tr.Result, s)
		}
	})
}

// A skipIfAbsent wait whose element is there keeps its own timeout after an action: only a skip waits for the window.
func TestSkipIfAbsentWaitKeepsItsTimeoutWhenTheElementIsThere(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		drv := func(int) *fakeDriver {
			d := &fakeDriver{platform: driver.IOS, caps: defaultCaps()}
			var tapped time.Time
			d.executeHook = func(int, driver.ResolvedAction) (driver.ActionResult, error) {
				tapped = time.Now()
				return driver.ActionResult{Outcome: driver.OutcomeConfirmed, DispatchedAt: time.Now().UTC()}, nil
			}
			d.scene = func(int) []node {
				switch {
				case tapped.IsZero():
					return []node{titleNode, goNode}
				case time.Since(tapped) < time.Second:
					return []node{{id: "title", text: "Paying", bounds: titleNode.bounds}}
				}
				return []node{{id: "title", text: "Paid", bounds: titleNode.bounds}}
			}
			return d
		}
		step := "  - id: w\n    skipIfAbsent: true\n    wait:\n      timeoutMs: 0\n      predicate: {kind: text, selector: {accessibilityId: title}, expected: Paid, match: exact}\n" + assertTitleAny
		tr := guardRun(t, guardOptions(drv), "3000", tapGo+step, "")
		if s := stepByID(lastAttempt(tr), "w"); s.ErrorCode != string(errcode.WaitTimeout) || s.DurationMs >= 1000 {
			t.Fatalf("result=%s step=%+v", tr.Result, s)
		}
	})
}

// At the window's end one sample decides a skipIfAbsent wait: the element is absent (skip), there (the wait runs with
// its own stableForMs and timeout, also when reads are slow), or there and wrong (its own timeout is reported).
func TestSkipIfAbsentWaitDecidesAtTheWindowsEnd(t *testing.T) {
	const exists = "{kind: exists, selector: {accessibilityId: banner}}"
	for name, tc := range map[string]struct {
		pred    string
		appears time.Duration // the banner, since the tap
		read    time.Duration
		status  string
		message string
	}{
		"stable, slow reads":      {exists, 1500 * time.Millisecond, 300 * time.Millisecond, StepPassed, ""},
		"appears after the end":   {exists, 2200 * time.Millisecond, 0, StepSkipped, ""},
		"there with another text": {"{kind: text, selector: {accessibilityId: banner}, expected: Paid, match: exact}", 1500 * time.Millisecond, 0, StepFailed, "not satisfied within 1s; last: mismatch"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var tapped time.Time
				op := &fakeOpener{newDrv: func(int) *fakeDriver {
					d := &fakeDriver{platform: driver.IOS, caps: defaultCaps()}
					d.executeHook = func(int, driver.ResolvedAction) (driver.ActionResult, error) {
						tapped = time.Now()
						return driver.ActionResult{Outcome: driver.OutcomeConfirmed, DispatchedAt: time.Now().UTC(), Duration: time.Millisecond}, nil
					}
					d.scene = func(int) []node {
						switch {
						case tapped.IsZero():
							return []node{titleNode, goNode}
						case time.Since(tapped) < tc.appears:
							return []node{{id: "title", text: "Paying", bounds: titleNode.bounds}}
						}
						return []node{{id: "title", text: "Paying", bounds: titleNode.bounds}, {id: "banner", text: "Saved", bounds: goNode.bounds}}
					}
					return d
				}}
				step := "  - id: w\n    skipIfAbsent: true\n    wait:\n      timeoutMs: 1000\n      stableForMs: 500\n      predicate: " + tc.pred + "\n" + assertTitleAny
				o := testOptions(slowOpener{op, tc.read})
				o.RunsDir = ""
				tr := guardRun(t, o, "3000", tapGo+step, "")
				if s := stepByID(lastAttempt(tr), "w"); s.Status != tc.status || !strings.Contains(s.Message, tc.message) {
					t.Fatalf("result=%s step=%+v", tr.Result, s)
				}
			})
		})
	}
}

// The driver reports the dispatch in UTC, which has no monotonic reading: a change of the host's clock would move the
// window. The end of the dispatch is kept on the monotonic clock.
func TestDispatchEndIsMonotonic(t *testing.T) {
	at := time.Now().Add(-time.Second)
	end := dispatchEnded(driver.ActionResult{DispatchedAt: at.UTC(), Duration: 200 * time.Millisecond})
	if want := at.Add(200 * time.Millisecond); !strings.Contains(end.String(), " m=") || end.Sub(want).Abs() > 50*time.Millisecond {
		t.Fatalf("end %v, want %v with a monotonic reading", end, want)
	}
}
