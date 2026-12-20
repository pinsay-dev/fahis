package runner

import (
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
)

// tapChangeOpener taps "go" on a fake of platform p whose scene, once the tap was dispatched, is changed(n) for
// the n-th observation after it (nil: the scene never changes).
func tapChangeOpener(p driver.Platform, changed func(n int) bool) *fakeOpener {
	return &fakeOpener{newDrv: func(int) *fakeDriver {
		d := &fakeDriver{platform: p}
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

// TestIOSTapNoChangeWarns (L4, CEO d-01ma8j4ph3e2tw01d3ztq9g7vg option 2): on iOS a touchable layer that is not in
// the accessibility tree can take an element tap while Fahis sees the target uncovered. The step still passes, but a
// tap after which the app's tree did not change within about 1 s carries a warning saying so. A tap that changes the
// tree at once or later in the window, and any tap on Android (its covered check refuses such taps), have none.
func TestIOSTapNoChangeWarns(t *testing.T) {
	old := tapChangeWindow
	tapChangeWindow = 150 * time.Millisecond
	t.Cleanup(func() { tapChangeWindow = old })

	tests := []struct {
		name     string
		platform driver.Platform
		changed  func(n int) bool
		wantWarn bool
	}{
		{"ios unchanged", driver.IOS, nil, true},
		{"ios changed at once", driver.IOS, func(int) bool { return true }, false},
		{"ios changed within the window", driver.IOS, func(n int) bool { return n > 1 }, false},
		{"android unchanged", driver.Android, nil, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			op := tapChangeOpener(tc.platform, tc.changed)
			start := time.Now()
			tr := runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", tapGo+assertTitleAny))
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
			if tc.wantWarn && time.Since(start) < tapChangeWindow {
				t.Fatalf("warned after %v, before the %v window ended", time.Since(start), tapChangeWindow)
			}
			if got := op.driverAt(0).executeCount(); got != 1 {
				t.Fatalf("dispatched %d times, want 1", got)
			}
		})
	}
}

const assertTitleAny = `  - id: check
    assert:
      predicate:
        kind: exists
        selector: {accessibilityId: title}
`
