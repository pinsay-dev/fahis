package runner

import (
	"context"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/target"
)

// scrollDriver is a fakeDriver whose tree depends on the number of swipes executed so far: scene(k) lists the
// children of the root after k swipes.
type scrollDriver struct {
	*fakeDriver
	scene func(k int) []*driver.RawNode
	// crashFrom, when positive, reports a crash of the app under test once that many actions ran, on every read after
	// the stepReads-th one made since (counted, not timed: the reads of the steps, then the end check's). stepReads is
	// what the same test reads with the end check off; 0 means not learned, and no crash is reported.
	crashFrom       int
	stepReads       int
	afterCrashPoint int // reads made since crashFrom actions ran
}

func (d *scrollDriver) Observe(context.Context, driver.ObserveOptions) (driver.RawObservation, error) {
	root := &driver.RawNode{Class: "android.widget.FrameLayout", Package: testApp, Enabled: true, Displayed: bptr(true),
		Bounds: driver.Bounds{0, 0, 1080, 2400}, Children: d.scene(d.executeCount())}
	raw := driver.RawObservation{
		Platform: driver.Android, AppID: testApp, Context: driver.ContextNative, Window: "Main",
		Viewport: driver.Viewport{Width: 1080, Height: 2400, Unit: "px"}, Root: root, CapturedAt: time.Now().UTC(),
	}
	if d.crashFrom > 0 && d.executeCount() >= d.crashFrom {
		// The crash shows only to the reads after the steps' own: the end check's.
		d.afterCrashPoint++
		if d.stepReads > 0 && d.afterCrashPoint > d.stepReads {
			raw.AppCrash = "process 1 ended"
		}
	}
	return raw, nil
}

type scrollOpener struct{ drv *scrollDriver }

func (o *scrollOpener) Open(_ context.Context, opt target.Options) (*target.Opened, error) {
	return &target.Opened{
		Session:      session.New(opt.SessionID, o.drv, target.RedactPolicy(opt.Config.Privacy), 0),
		Capabilities: o.drv.caps, Platform: driver.Android, AppID: testApp,
	}, nil
}

func newScrollOpener(scene func(k int) []*driver.RawNode) *scrollOpener {
	caps := defaultCaps()
	caps[driver.CapPhysicalSwipe] = driver.Supported()
	return &scrollOpener{drv: &scrollDriver{fakeDriver: &fakeDriver{caps: caps}, scene: scene}}
}

func rawView(id, text string, b driver.Bounds, kids ...*driver.RawNode) *driver.RawNode {
	return &driver.RawNode{Class: "android.widget.Button", Package: testApp, ResourceID: id, Text: text, Bounds: b,
		Enabled: true, Displayed: bptr(true), Clickable: true, Focusable: true, Children: kids}
}

func rawScroll(id string, b driver.Bounds, kids ...*driver.RawNode) *driver.RawNode {
	return &driver.RawNode{Class: "android.widget.ScrollView", Package: testApp, ResourceID: id, Bounds: b,
		Enabled: true, Displayed: bptr(true), Scrollable: true, Children: kids}
}

// movingFeed is a feed whose "row" moves with every swipe (up to moves swipes) and shows "goal" from swipe
// showAt on (never when showAt < 0).
func movingFeed(moves, showAt int) func(k int) []*driver.RawNode {
	return func(k int) []*driver.RawNode {
		m := min(k, moves)
		out := []*driver.RawNode{rawView("row", "Row", driver.Bounds{80, 1800 - 100*m, 1000, 1900 - 100*m})}
		if showAt >= 0 && k >= showAt {
			out = append(out, rawView("goal", "Goal", driver.Bounds{80, 300, 1000, 400}))
		}
		return out
	}
}

const swipeUntilBody = "  - id: scroll\n    swipe:\n      direction: up\n"

func swipeStep(until, extra string) string {
	return swipeUntilBody + extra + "      until: " + until + "\n"
}

func runSwipe(t *testing.T, op *scrollOpener, steps string) *StepResult {
	t.Helper()
	// A validated test needs a required assertion: it runs last (and is not run when the swipe fails).
	steps += "  - id: done\n    assert:\n      predicate: {kind: exists, selector: {resourceId: row}}\n"
	path := writeTest(t, t.TempDir(), "su.fahis.yaml", "", steps)
	tr := runOne(t, testOptions(op), path)
	sr := stepByID(lastAttempt(tr), "scroll")
	if sr == nil {
		t.Fatalf("no scroll step in %+v", lastAttempt(tr).Steps)
	}
	return sr
}

func TestSwipeUntilAlreadyVisible(t *testing.T) {
	op := newScrollOpener(movingFeed(5, 0))
	sr := runSwipe(t, op, swipeStep("{selector: {resourceId: goal}}", ""))
	if sr.Status != StepPassed || sr.Iterations != 0 || sr.Message != "visible after 0 swipes" {
		t.Fatalf("step = %+v", sr)
	}
	if n := op.drv.executeCount(); n != 0 {
		t.Fatalf("%d swipes dispatched, want 0", n)
	}
}

func TestSwipeUntilVisibleAfterThree(t *testing.T) {
	op := newScrollOpener(movingFeed(9, 3))
	sr := runSwipe(t, op, swipeStep("{selector: {resourceId: goal}}", ""))
	if sr.Status != StepPassed || sr.Iterations != 3 || sr.Message != "visible after 3 swipes" {
		t.Fatalf("step = %+v", sr)
	}
	if n := op.drv.executeCount(); n != 3 {
		t.Fatalf("%d swipes dispatched, want 3", n)
	}
}

// partlyVisible shows "goal" half below the screen at swipe 0 and fully on screen from swipe 1.
func partlyVisible(k int) []*driver.RawNode {
	goal := rawView("goal", "Goal", driver.Bounds{80, 2300, 1000, 2500})
	if k >= 1 {
		goal = rawView("goal", "Goal", driver.Bounds{80, 1500, 1000, 1700})
	}
	return []*driver.RawNode{rawView("row", "Row", driver.Bounds{80, 100, 1000, 200 + k}), goal}
}

func TestSwipeUntilFully(t *testing.T) {
	t.Run("fully keeps swiping past a partial view", func(t *testing.T) {
		op := newScrollOpener(partlyVisible)
		sr := runSwipe(t, op, swipeStep("{selector: {resourceId: goal}}", ""))
		if sr.Status != StepPassed || sr.Iterations != 1 {
			t.Fatalf("step = %+v", sr)
		}
	})
	t.Run("fully false passes on the partial view", func(t *testing.T) {
		op := newScrollOpener(partlyVisible)
		sr := runSwipe(t, op, swipeStep("{selector: {resourceId: goal}, fully: false}", ""))
		if sr.Status != StepPassed || sr.Iterations != 0 || op.drv.executeCount() != 0 {
			t.Fatalf("step = %+v, swipes %d", sr, op.drv.executeCount())
		}
	})
}

func TestSwipeUntilEndOfContent(t *testing.T) {
	op := newScrollOpener(movingFeed(2, -1))
	sr := runSwipe(t, op, swipeStep("{selector: {resourceId: goal}}", ""))
	want := `reached the end after 3 swipes; resourceId="goal" not found`
	if sr.Status != StepFailed || sr.ErrorCode != string(errcode.ElementNotFound) || sr.Message != want {
		t.Fatalf("step = %+v, want message %q", sr, want)
	}
	if sr.Iterations != 3 || op.drv.executeCount() != 3 {
		t.Fatalf("iterations %d, dispatched %d, want 3 and 3", sr.Iterations, op.drv.executeCount())
	}
}

// withIndicator adds a system scroll indicator whose bounds change with every swipe (iOS moves it with the content
// and keeps moving it after the content has stopped); system is whether the driver marks it as one.
func withIndicator(feed func(k int) []*driver.RawNode, system bool) func(k int) []*driver.RawNode {
	return func(k int) []*driver.RawNode {
		ind := rawView("", "0%", driver.Bounds{0, 60 + k, 30, 800})
		ind.ScrollIndicator, ind.Clickable = system, false
		return append(feed(k), ind)
	}
}

func TestSwipeUntilEndIgnoresScrollIndicators(t *testing.T) {
	op := newScrollOpener(withIndicator(movingFeed(2, -1), true))
	sr := runSwipe(t, op, swipeStep("{selector: {resourceId: goal}}", "      maxSwipes: 8\n"))
	if sr.Status != StepFailed || !contains(sr.Message, "reached the end after 3 swipes") || sr.Iterations != 3 {
		t.Fatalf("step = %+v", sr)
	}
	// The same screen with an indicator the driver does not mark never settles: it runs to the swipe limit.
	op = newScrollOpener(withIndicator(movingFeed(2, -1), false))
	sr = runSwipe(t, op, swipeStep("{selector: {resourceId: goal}}", "      maxSwipes: 8\n"))
	if sr.Status != StepFailed || sr.Iterations != 8 || !contains(sr.Message, "not visible after 8 swipes") {
		t.Fatalf("unmarked indicator: step = %+v", sr)
	}
}

func TestSwipeUntilMaxSwipes(t *testing.T) {
	op := newScrollOpener(movingFeed(100, -1))
	sr := runSwipe(t, op, swipeStep("{selector: {text: {value: Goalx}}}", "      maxSwipes: 4\n"))
	if sr.Status != StepFailed || sr.ErrorCode != string(errcode.ElementNotFound) ||
		!contains(sr.Message, "not visible after 4 swipes") {
		t.Fatalf("step = %+v", sr)
	}
	if sr.Iterations != 4 || op.drv.executeCount() != 4 {
		t.Fatalf("iterations %d, dispatched %d, want 4 and 4", sr.Iterations, op.drv.executeCount())
	}
}

func TestSwipeUntilNearestEvidence(t *testing.T) {
	op := newScrollOpener(func(k int) []*driver.RawNode {
		return []*driver.RawNode{rawView("row", "Goal", driver.Bounds{80, 1800 - 100*min(k, 1), 1000, 1900 - 100*min(k, 1)})}
	})
	sr := runSwipe(t, op, swipeStep(`{selector: {text: {value: Goat}}}`, "      maxSwipes: 2\n"))
	if sr.Status != StepFailed || !contains(sr.Message, "nearest: ") {
		t.Fatalf("step = %+v", sr)
	}
}

// listScene is a scroll container holding a row; the goal appears from swipe 2 on.
func listScene(k int) []*driver.RawNode {
	row := rawView("row", "Row", driver.Bounds{80, 500 - 40*min(k, 3), 1000, 600 - 40*min(k, 3)})
	rows := []*driver.RawNode{row}
	if k >= 2 {
		rows = append(rows, rawView("goal", "Goal", driver.Bounds{80, 300, 1000, 400}))
	}
	return []*driver.RawNode{rawScroll("list", driver.Bounds{0, 400, 1080, 2000}, rows...)}
}

func TestSwipeUntilUsesTheScrollContainer(t *testing.T) {
	op := newScrollOpener(listScene)
	sr := runSwipe(t, op, swipeStep("{selector: {resourceId: goal}}",
		"      target: {selector: {resourceId: row}}\n"))
	if sr.Status != StepPassed || sr.Iterations != 2 {
		t.Fatalf("step = %+v", sr)
	}
	if len(op.drv.executed) != 2 {
		t.Fatalf("%d swipes, want 2", len(op.drv.executed))
	}
	for i, ra := range op.drv.executed {
		// container {0,400,1080,2000}: centre (540,1200), half-travel round(1600*0.6/2) = 480.
		if ra.Kind != driver.KindSwipe || ra.Bounds != (driver.Bounds{0, 400, 1080, 2000}) ||
			ra.From != [2]int{540, 1680} || ra.To != [2]int{540, 720} {
			t.Fatalf("swipe %d = kind %s bounds %v from %v to %v", i, ra.Kind, ra.Bounds, ra.From, ra.To)
		}
	}
}

func TestSwipeUntilTargetWithoutContainerUsesItsOwnBounds(t *testing.T) {
	op := newScrollOpener(movingFeed(9, 1))
	sr := runSwipe(t, op, swipeStep("{selector: {resourceId: goal}}",
		"      target: {selector: {resourceId: row}}\n"))
	if sr.Status != StepPassed || sr.Iterations != 1 {
		t.Fatalf("step = %+v", sr)
	}
	ra := op.drv.executed[0]
	// row {80,1800,1000,1900}: centre (540,1850), half-travel round(100*0.6/2) = 30.
	if ra.Bounds != (driver.Bounds{80, 1800, 1000, 1900}) || ra.From != [2]int{540, 1880} || ra.To != [2]int{540, 1820} {
		t.Fatalf("swipe = bounds %v from %v to %v", ra.Bounds, ra.From, ra.To)
	}
}

func TestSwipeUntilWithoutTargetSwipesTheViewport(t *testing.T) {
	op := newScrollOpener(movingFeed(9, 1))
	sr := runSwipe(t, op, swipeStep("{selector: {resourceId: goal}}", ""))
	if sr.Status != StepPassed {
		t.Fatalf("step = %+v", sr)
	}
	ra := op.drv.executed[0]
	// viewport 1080x2400: centre (540,1200), half-travel round(2400*0.6/2) = 720.
	if ra.From != [2]int{540, 1920} || ra.To != [2]int{540, 480} {
		t.Fatalf("swipe = from %v to %v", ra.From, ra.To)
	}
}

func TestSwipeUntilSurfaceLeavesTheScreen(t *testing.T) {
	op := newScrollOpener(func(k int) []*driver.RawNode {
		if k >= 1 {
			return []*driver.RawNode{rawView("other", "Other", driver.Bounds{80, 300, 1000, 400})}
		}
		return listScene(0)
	})
	sr := runSwipe(t, op, swipeStep("{selector: {resourceId: goal}}",
		"      target: {selector: {resourceId: row}}\n"))
	if sr.Status != StepFailed || sr.ErrorCode != string(errcode.ElementNotFound) ||
		!contains(sr.Message, "swipe surface left the screen after 1 swipes") {
		t.Fatalf("step = %+v", sr)
	}
}

// A swipe with until after a terminate is a mutating action of its own: the end check runs after it.
func TestSwipeUntilAfterTerminateStillGetsTheEndCheck(t *testing.T) {
	steps := "  - id: done\n    assert:\n      predicate: {kind: exists, selector: {resourceId: row}}\n" +
		"  - id: bye\n    terminate:\n      appId: \"$app\"\n" +
		swipeStep("{selector: {resourceId: goal}}", "")
	run := func(op *scrollOpener) *TestResult {
		o := testOptions(op)
		o.RunsDir = ""
		return runOne(t, o, writeTest(t, t.TempDir(), "su.fahis.yaml", "", steps))
	}
	withEndCheck(t, -1)
	learn := newScrollOpener(movingFeed(9, 2))
	learn.drv.crashFrom = 2
	if tr := run(learn); tr.Result != Passed {
		t.Fatalf("the learning run did not pass: %s", tr.Result)
	}
	withEndCheck(t, 400*time.Millisecond)
	op := newScrollOpener(movingFeed(9, 2))
	op.drv.crashFrom = 2
	op.drv.stepReads = learn.drv.afterCrashPoint
	tr := run(op)
	if s := endStepOf(t, tr); tr.Result != Failed || s == nil || s.ErrorCode != string(errcode.PreconditionFailed) {
		t.Fatalf("result=%s end-check=%+v steps=%+v", tr.Result, s, lastAttempt(tr).Steps)
	}
}
