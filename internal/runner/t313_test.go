package runner

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

func tinyPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for x := 0; x < 4; x++ {
		img.Set(x, x, color.White)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func shotOptions(t *testing.T, policy string, drv func(int) *fakeDriver) Options {
	t.Helper()
	o := testOptions(&fakeOpener{newDrv: drv})
	o.RunsDir = t.TempDir()
	o.Config.Privacy.FailureScreenshots = policy
	return o
}

func shotCaps() driver.Capabilities {
	c := defaultCaps()
	c[driver.CapScreenshot] = driver.Supported()
	return c
}

func shotDriver(t *testing.T) func(int) *fakeDriver {
	pngBytes := tinyPNG(t)
	return func(int) *fakeDriver {
		return &fakeDriver{scene: staticScene(titleNode, goNode), screenshot: pngBytes, caps: shotCaps()}
	}
}

func failureShots(tr *TestResult) []Artifact {
	var out []Artifact
	for _, a := range tr.Artifacts {
		if a.Kind == "failure_screenshot" {
			out = append(out, a)
		}
	}
	return out
}

func runShot(t *testing.T, o Options, extra, steps string) (*RunResult, *TestResult) {
	t.Helper()
	p := writeTest(t, t.TempDir(), "a.fahis.yaml", extra, steps)
	res, err := Run(context.Background(), []string{p}, o)
	if err != nil {
		t.Fatal(err)
	}
	return res, &res.Tests[0]
}

func TestFailureScreenshotTaken(t *testing.T) {
	o := shotOptions(t, "masked", shotDriver(t))
	res, tr := runShot(t, o, "", badTitle+assertTitle)
	shots := failureShots(tr)
	if tr.Result != Failed || len(shots) != 1 {
		t.Fatalf("result=%s shots=%+v", tr.Result, shots)
	}
	a := shots[0]
	if a.StepID != "bad" || a.MimeType != "image/png" || !strings.HasPrefix(a.Path, "failures/") || !strings.HasSuffix(a.Path, ".png") {
		t.Fatalf("artifact = %+v", a)
	}
	if _, err := os.Stat(filepath.Join(o.RunsDir, res.RunID, filepath.FromSlash(a.Path))); err != nil {
		t.Fatalf("file: %v", err)
	}
	if res.Privacy.FailureScreenshots != "masked" {
		t.Fatalf("privacy = %+v", res.Privacy)
	}
	s := stepByID(lastAttempt(tr), "bad")
	if s.Expected == "" || s.Actual != "Welcome" {
		t.Fatalf("evidence = %+v", s)
	}
}

func TestFailureScreenshotOffAndPassing(t *testing.T) {
	_, tr := runShot(t, shotOptions(t, "off", shotDriver(t)), "", badTitle+assertTitle)
	if tr.Result != Failed || len(failureShots(tr)) != 0 || stepByID(lastAttempt(tr), "failure-screenshot") != nil {
		t.Fatalf("off: %+v %+v", tr.Artifacts, lastAttempt(tr).Steps)
	}
	_, tr = runShot(t, shotOptions(t, "masked", shotDriver(t)), "", assertTitle)
	if tr.Result != Passed || len(failureShots(tr)) != 0 {
		t.Fatalf("passing: %s %+v", tr.Result, tr.Artifacts)
	}
}

func TestFailureScreenshotMaskingFailure(t *testing.T) {
	// A driver whose screenshot is not a PNG: masking cannot be established.
	o := shotOptions(t, "masked", func(int) *fakeDriver {
		return &fakeDriver{scene: staticScene(titleNode, goNode), screenshot: []byte("not a png"), caps: shotCaps()}
	})
	_, tr := runShot(t, o, "", badTitle+assertTitle)
	a := lastAttempt(tr)
	s := stepByID(a, "failure-screenshot")
	if tr.Result != Failed || a.ErrorCode != "ASSERTION_FAILED" || len(failureShots(tr)) != 0 || s == nil ||
		s.Status != StepSkipped || !strings.Contains(s.Message, "masking could not be established") {
		t.Fatalf("result=%s code=%s step=%+v", tr.Result, a.ErrorCode, s)
	}
	// The skipped step comes right after the failed one.
	for i, st := range a.Steps {
		if st.ID == "bad" && a.Steps[i+1].ID != "failure-screenshot" {
			t.Fatalf("order: %+v", a.Steps)
		}
	}
}

func TestFailureScreenshotOnExpectedFailure(t *testing.T) {
	_, tr := runShot(t, shotOptions(t, "masked", shotDriver(t)), "expect: {result: failed, step: bad}\n", badTitle+assertTitle)
	if tr.Result != Passed || len(failureShots(tr)) != 1 {
		t.Fatalf("result=%s shots=%+v", tr.Result, tr.Artifacts)
	}
}

func TestDescribeFailureForActionTarget(t *testing.T) {
	o := shotOptions(t, "off", shotDriver(t))
	_, tr := runShot(t, o, "", "  - id: tap-missing\n    tap:\n      target: {selector: {accessibilityId: gone}}\n"+assertTitle)
	s := stepByID(lastAttempt(tr), "tap-missing")
	if s.Status != StepFailed || s.Expected != `one actionable element accessibilityId="gone"` || !strings.Contains(s.Actual, "0 elements") {
		t.Fatalf("step = %+v", s)
	}
}

func appSwitch(after int, app string) func(int) *fakeDriver {
	return func(int) *fakeDriver {
		return &fakeDriver{scene: staticScene(titleNode, goNode), appAt: func(n int) string {
			if n > after {
				return app
			}
			return testApp
		}}
	}
}

const launcher = "com.android.launcher3"

func guardOptions(drv func(int) *fakeDriver) Options {
	o := testOptions(&fakeOpener{newDrv: drv})
	o.RunsDir = ""
	return o
}

func waitStep(timeoutMs int, kind, sel string) string {
	return "  - id: w\n    wait:\n      timeoutMs: " + strconv.Itoa(timeoutMs) + "\n      predicate: {kind: " + kind + ", selector: {accessibilityId: " + sel + "}}\n"
}

func TestGuardEndsWaitFast(t *testing.T) {
	start := time.Now()
	// foregroundGuardMs 1000 (the shortest allowed) keeps the test short; timeoutMs 30000 is what the guard cuts.
	tr := guardRun(t, guardOptions(appSwitch(1, launcher)), "1000", waitStep(30000, "exists", "nothing")+assertTitle, "")
	s := stepByID(lastAttempt(tr), "w")
	if time.Since(start) > 5*time.Second || tr.Result != Failed || s.ErrorCode != string(errcode.PreconditionFailed) ||
		!strings.Contains(s.Message, launcher) {
		t.Fatalf("took %v, result=%s step=%+v", time.Since(start), tr.Result, s)
	}
}

func guardRun(t *testing.T, o Options, guardMs string, steps string, extraTop string) *TestResult {
	t.Helper()
	p := writeTest(t, t.TempDir(), "a.fahis.yaml", extraTop, steps)
	b, _ := os.ReadFile(p)
	if guardMs != "" {
		b = []byte(strings.Replace(string(b), "  actionTimeoutMs: 300\n", "  actionTimeoutMs: 300\n  foregroundGuardMs: "+guardMs+"\n", 1))
		_ = os.WriteFile(p, b, 0o644)
	}
	res, err := Run(context.Background(), []string{p}, o)
	if err != nil {
		t.Fatal(err)
	}
	return &res.Tests[0]
}

func TestGuardOffWaitsFullTimeout(t *testing.T) {
	tr := guardRun(t, guardOptions(appSwitch(1, launcher)), "0", waitStep(1500, "exists", "nothing")+assertTitle, "")
	s := stepByID(lastAttempt(tr), "w")
	if s.ErrorCode != string(errcode.WaitTimeout) {
		t.Fatalf("step = %+v", s)
	}
}

func TestGuardAllowedAppAndEmptyAppID(t *testing.T) {
	o := guardOptions(appSwitch(1, launcher))
	o.Config.AllowedApps = append(o.Config.AllowedApps, launcher)
	tr := guardRun(t, o, "1000", waitStep(1500, "exists", "nothing")+assertTitle, "")
	if s := stepByID(lastAttempt(tr), "w"); s.ErrorCode != string(errcode.WaitTimeout) {
		t.Fatalf("allowed app: %+v", s)
	}
	tr = guardRun(t, guardOptions(appSwitch(1, "")), "1000", waitStep(1500, "exists", "nothing")+assertTitle, "")
	if s := stepByID(lastAttempt(tr), "w"); s.ErrorCode != string(errcode.WaitTimeout) {
		t.Fatalf("empty app id: %+v", s)
	}
}

func TestGuardSatisfiedPredicateWins(t *testing.T) {
	// The wait's target is on screen while the foreign app is in front for longer than the grace.
	tr := guardRun(t, guardOptions(appSwitch(0, launcher)), "1000",
		"  - id: w\n    wait:\n      timeoutMs: 3000\n      stableForMs: 1200\n      predicate: {kind: exists, selector: {accessibilityId: title}}\n  - id: check\n    assert:\n      predicate: {kind: exists, selector: {accessibilityId: title}}\n", "")
	if s := stepByID(lastAttempt(tr), "w"); s.Status != StepPassed {
		t.Fatalf("step = %+v", s)
	}
}

func TestFgGuardUnit(t *testing.T) {
	now := time.Unix(0, 0)
	g := &fgGuard{allowed: map[string]bool{"app": true}, grace: 3 * time.Second, now: func() time.Time { return now }}
	snap := func(id string) *snapshot.Snapshot { return &snapshot.Snapshot{Metadata: snapshot.Metadata{AppID: id}} }
	if g.see(snap("app")) != nil || g.see(snap("")) != nil {
		t.Fatal("app or empty must not trip")
	}
	if g.see(snap("other")) != nil {
		t.Fatal("first foreign observation must not trip")
	}
	now = now.Add(2900 * time.Millisecond)
	if g.see(snap("other")) != nil {
		t.Fatal("before grace")
	}
	now = now.Add(100 * time.Millisecond)
	err := g.see(snap("other"))
	if errcode.CodeOf(err) != errcode.PreconditionFailed || !strings.Contains(err.Error(), "not in front for 3.0 s (in front: other)") {
		t.Fatalf("err = %v", err)
	}
	// The app coming back resets the clock.
	if g.see(snap("app")) != nil || g.see(snap("other")) != nil {
		t.Fatal("reset")
	}
}

func TestBoundedDriverCall(t *testing.T) {
	var hang bool
	o := testOptions(&fakeOpener{newDrv: func(int) *fakeDriver {
		return &fakeDriver{scene: staticScene(titleNode, goNode), executeCtx: func(ctx context.Context, _ driver.ResolvedAction) (driver.ActionResult, error) {
			if hang {
				<-ctx.Done()
				return driver.ActionResult{}, ctx.Err()
			}
			return driver.ActionResult{Outcome: driver.OutcomeConfirmed}, nil
		}}
	}})
	dir := t.TempDir()
	hangP := writeTest(t, dir, "a.fahis.yaml", "", tapGo+assertTitle)
	b, _ := os.ReadFile(hangP)
	_ = os.WriteFile(hangP, []byte(strings.Replace(string(b), "actionTimeoutMs: 300", "actionTimeoutMs: 600", 1)), 0o644)
	okP := writeTest(t, dir, "b.fahis.yaml", "", assertTitle)
	hang = true
	start := time.Now()
	res, err := Run(context.Background(), []string{hangP, okP}, o)
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 7*time.Second {
		t.Fatalf("took %v", d)
	}
	var hung, passed *TestResult
	for i := range res.Tests {
		if strings.HasSuffix(res.Tests[i].Path, "a.fahis.yaml") {
			hung = &res.Tests[i]
		} else {
			passed = &res.Tests[i]
		}
	}
	s := stepByID(lastAttempt(hung), "go")
	if s.ErrorCode != string(errcode.ActionTimeout) || s.Outcome != "unknown" ||
		s.Message != "the driver did not answer within 6 s (actionTimeoutMs + 5 s); the action may or may not have happened" {
		t.Fatalf("step = %+v", s)
	}
	if passed.Result != Passed {
		t.Fatalf("next test: %s", passed.Result)
	}
}
