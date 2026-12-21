package runner

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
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

// An absence that does not hold fails at once, a later one is not delayed, and one that stops holding fails.
func TestAbsenceWindowOnlyDelaysAPass(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		drv := leavingDriver(driver.IOS, time.Hour, testApp)
		start := time.Now()
		tr := guardRun(t, guardOptions(drv), "3000", tapGo+strings.Replace(absentAssert("absent"), "nothing", "title", 1), "")
		if s := stepByID(lastAttempt(tr), "w"); s.ErrorCode != string(errcode.AssertionFailed) || time.Since(start) >= session.AppLeaveWindow {
			t.Fatalf("took %v, step=%+v", time.Since(start), s)
		}
		start = time.Now()
		second := strings.Replace(absentAssert("absent"), "id: w", "id: w2", 1)
		tr = guardRun(t, guardOptions(drv), "3000", tapGo+absentAssert("absent")+second, "")
		if s := stepByID(lastAttempt(tr), "w2"); tr.Result != Passed || s.DurationMs != 0 {
			t.Fatalf("result=%s step=%+v", tr.Result, s)
		}
	})
}
