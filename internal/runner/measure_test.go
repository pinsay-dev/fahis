package runner

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/webtv"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/target"
)

// measureDriver is a fake driver that also measures: it answers each round with the next scripted one.
type measureDriver struct {
	*fakeDriver
	mu        sync.Mutex
	rounds    [][]webtv.KeyTimes // answered in order
	errs      map[int]error      // round index -> error
	block     bool               // MeasureRound waits for its context
	slowErr   error
	measured  float64
	rates     []int
	restores  int
	restErr   error
	roundKeys [][]string
	elements  []string // the handles Element returned
	elemErr   error
}

func (m *measureDriver) SlowCPU(_ context.Context, rate int) (float64, func() error, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rates = append(m.rates, rate)
	restore := func() error {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.restores++
		return m.restErr
	}
	if m.measured == 0 {
		m.measured = float64(rate)
	}
	return m.measured, restore, m.slowErr
}

func (m *measureDriver) MeasureRound(ctx context.Context, o webtv.RoundOptions) ([]webtv.KeyTimes, error) {
	m.mu.Lock()
	i := len(m.roundKeys)
	m.roundKeys = append(m.roundKeys, o.Keys)
	m.mu.Unlock()
	if o.Element != nil {
		h, err := o.Element(ctx)
		m.mu.Lock()
		m.elements, m.elemErr = append(m.elements, h), err
		m.mu.Unlock()
		if err != nil {
			return nil, err
		}
	}
	if m.block {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if err := m.errs[i]; err != nil {
		return nil, err
	}
	if i >= len(m.rounds) {
		return nil, errcode.New(errcode.DriverError, "no more scripted rounds")
	}
	return m.rounds[i], nil
}

func (m *measureDriver) presses() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.roundKeys)
}

type measureOpener struct {
	drv    *measureDriver
	mode   string
	worker bool
}

func (o *measureOpener) Open(_ context.Context, opt target.Options) (*target.Opened, error) {
	d := o.drv
	d.fakeDriver.caps = defaultCaps()
	d.fakeDriver.scene = staticScene(titleNode, goNode, node{id: "grid", text: "grid", bounds: driver.Bounds{80, 400, 1000, 700}})
	sess := session.New(opt.SessionID, d, target.RedactPolicy(opt.Config.Privacy), 0)
	op := &target.Opened{Session: sess, Stepper: sess, Capabilities: d.fakeDriver.caps, Platform: driver.Android, AppID: testApp,
		TargetMode: o.mode, Engine: "Chrome/159.0.1"}
	if o.worker {
		op.Session = nil
	}
	return op, nil
}

func newMeasure(rounds ...[]webtv.KeyTimes) (*measureDriver, *measureOpener) {
	d := &measureDriver{fakeDriver: &fakeDriver{}, rounds: rounds}
	return d, &measureOpener{drv: d, mode: target.TizenModeDevTools}
}

func same(key string, n int, v float64) webtv.KeyTimes {
	k := webtv.KeyTimes{Key: key}
	for range n {
		k.Ms = append(k.Ms, v)
	}
	return k
}

func dead(key string, answered, none int) webtv.KeyTimes {
	k := same(key, answered, 20)
	k.NoResponse = none
	return k
}

func measureStep(fields string) string {
	return "  - id: speed\n    measure_response: {" + fields + "}\n"
}

func runMeasure(t *testing.T, op *measureOpener, extra, steps string) *TestResult {
	t.Helper()
	return expectRun(t, testOptions(op), extra, steps)
}

func stepResp(t *testing.T, tr *TestResult) *StepResult {
	t.Helper()
	s := stepByID(lastAttempt(tr), "speed")
	if s == nil {
		t.Fatalf("no speed step in %v", stepIDs(lastAttempt(tr)))
	}
	return s
}

func TestMeasureNoLimitLeavesRequiredAlone(t *testing.T) {
	_, op := newMeasure([]webtv.KeyTimes{same("RIGHT", 10, 20)})
	tr := runMeasure(t, op, "", measureStep("keys: [RIGHT]")+assertExists("check", "title"))
	if tr.Result != Passed || tr.RequiredAssertionsExecuted != 1 {
		t.Fatalf("%s required=%d %+v", tr.Result, tr.RequiredAssertionsExecuted, stepResp(t, tr))
	}
	r := stepResp(t, tr).Response
	if r == nil || len(r.Rounds) != 1 || *r.Rounds[0].Keys[0].MedianMs != 20 || r.LimitMs != 0 || r.Browser != "Chrome/159.0.1" {
		t.Fatalf("%+v", r)
	}
}

func TestMeasureLimitCountsAsRequired(t *testing.T) {
	_, op := newMeasure([]webtv.KeyTimes{same("RIGHT", 10, 20)})
	tr := runMeasure(t, op, "", measureStep("keys: [RIGHT], limitMs: 100"))
	if tr.Result != Passed || tr.RequiredAssertionsExecuted != 1 {
		t.Fatalf("%s required=%d", tr.Result, tr.RequiredAssertionsExecuted)
	}
	// An optional step with a limit does not count.
	_, op = newMeasure([]webtv.KeyTimes{same("RIGHT", 10, 20)})
	tr = runMeasure(t, op, "", measureStep("keys: [RIGHT], limitMs: 100")+"    optional: true\n"+assertExists("check", "title"))
	if tr.Result != Passed || tr.RequiredAssertionsExecuted != 1 {
		t.Fatalf("optional: %s required=%d", tr.Result, tr.RequiredAssertionsExecuted)
	}
}

func TestMeasureMedianEqualToLimitPasses(t *testing.T) {
	d, op := newMeasure([]webtv.KeyTimes{same("RIGHT", 10, 100)})
	tr := runMeasure(t, op, "", measureStep("keys: [RIGHT], limitMs: 100"))
	if tr.Result != Passed || d.presses() != 1 || len(stepResp(t, tr).Warnings) != 0 {
		t.Fatalf("%s presses=%d %+v", tr.Result, d.presses(), stepResp(t, tr))
	}
}

func TestMeasureJudgesTheMedianItShows(t *testing.T) {
	// The report shows one decimal, and the limit is held against that number: never "100.0 ms; the limit is 100 ms".
	d, op := newMeasure([]webtv.KeyTimes{same("RIGHT", 10, 100.04)})
	tr := runMeasure(t, op, "", measureStep("keys: [RIGHT], limitMs: 100"))
	if s := stepResp(t, tr); tr.Result != Passed || d.presses() != 1 || *s.Response.Rounds[0].Keys[0].MedianMs != 100 {
		t.Fatalf("%s presses=%d %+v", tr.Result, d.presses(), s)
	}
	d, op = newMeasure([]webtv.KeyTimes{same("RIGHT", 10, 100.06)}, []webtv.KeyTimes{same("RIGHT", 10, 100.04)})
	tr = runMeasure(t, op, "", measureStep("keys: [RIGHT], limitMs: 100"))
	if s := stepResp(t, tr); tr.Result != Passed || d.presses() != 2 || len(s.Warnings) != 1 || s.Warnings[0] != "RIGHT: median 100.1 ms, then 100.0 ms: close to the limit of 100 ms" {
		t.Fatalf("round 2: %s presses=%d %+v", tr.Result, d.presses(), s)
	}
	d, op = newMeasure([]webtv.KeyTimes{same("RIGHT", 10, 100.06)}, []webtv.KeyTimes{same("RIGHT", 10, 100.06)})
	tr = runMeasure(t, op, "", measureStep("keys: [RIGHT], limitMs: 100"))
	if s := stepResp(t, tr); tr.Result != Failed || d.presses() != 2 || s.Message != "RIGHT: median 100.1 ms, then 100.1 ms; the limit is 100 ms" || *s.Response.Rounds[0].Keys[0].MedianMs != 100.1 {
		t.Fatalf("%s presses=%d %+v", tr.Result, d.presses(), s)
	}
}

func TestMeasureOverInBothRoundsFails(t *testing.T) {
	d, op := newMeasure(
		[]webtv.KeyTimes{same("RIGHT", 10, 132.4), same("LEFT", 10, 150)},
		[]webtv.KeyTimes{same("RIGHT", 10, 129.8), same("LEFT", 10, 90)})
	tr := runMeasure(t, op, "", measureStep("keys: [RIGHT, LEFT], limitMs: 100"))
	s := stepResp(t, tr)
	want := "RIGHT: median 132.4 ms, then 129.8 ms; the limit is 100 ms"
	if tr.Result != Failed || s.Status != StepFailed || s.ErrorCode != "ASSERTION_FAILED" || s.Message != want {
		t.Fatalf("%s %+v", tr.Result, s)
	}
	if s.Expected != "median of at most 100 ms" || s.Actual != want || s.Outcome != "" {
		t.Fatalf("expected/actual: %+v", s)
	}
	if len(d.roundKeys[1]) != 2 {
		t.Fatalf("round 2 pressed %v, want all keys", d.roundKeys[1])
	}
	if len(s.Response.Rounds) != 2 || len(s.Response.Rounds[1].Keys) != 2 {
		t.Fatalf("rounds %+v", s.Response.Rounds)
	}
	// LEFT was over in round 1 only: a warning, and RIGHT fails the step.
	if len(s.Warnings) != 1 || s.Warnings[0] != "LEFT: median 150.0 ms, then 90.0 ms: close to the limit of 100 ms" {
		t.Fatalf("warnings %v", s.Warnings)
	}
}

func TestMeasureSeveralKeysJoined(t *testing.T) {
	_, op := newMeasure(
		[]webtv.KeyTimes{same("RIGHT", 10, 132.4), same("LEFT", 10, 150)},
		[]webtv.KeyTimes{same("RIGHT", 10, 129.8), same("LEFT", 10, 140)})
	tr := runMeasure(t, op, "", measureStep("keys: [RIGHT, LEFT], limitMs: 100"))
	want := "RIGHT: median 132.4 ms, then 129.8 ms; the limit is 100 ms; LEFT: median 150.0 ms, then 140.0 ms; the limit is 100 ms"
	if s := stepResp(t, tr); s.Message != want {
		t.Fatalf("%q", s.Message)
	}
}

func TestMeasureOverInRoundOneOnlyPassesWithWarning(t *testing.T) {
	d, op := newMeasure(
		[]webtv.KeyTimes{same("RIGHT", 10, 104.1), same("LEFT", 10, 40)},
		[]webtv.KeyTimes{same("RIGHT", 10, 96), same("LEFT", 10, 500)})
	tr := runMeasure(t, op, "", measureStep("keys: [RIGHT, LEFT], limitMs: 100"))
	s := stepResp(t, tr)
	if tr.Result != Passed || len(s.Warnings) != 1 || s.Warnings[0] != "RIGHT: median 104.1 ms, then 96.0 ms: close to the limit of 100 ms" {
		t.Fatalf("%s %+v", tr.Result, s)
	}
	// Round 2 pressed all keys but recorded only the one that was over; LEFT's 500 ms is never judged.
	if len(d.roundKeys[1]) != 2 || len(s.Response.Rounds[1].Keys) != 1 || s.Response.Rounds[1].Keys[0].Key != "RIGHT" {
		t.Fatalf("round 2 %v %+v", d.roundKeys[1], s.Response.Rounds[1])
	}
}

func TestMeasureSlowdownWarning(t *testing.T) {
	d, op := newMeasure([]webtv.KeyTimes{same("RIGHT", 10, 20)})
	d.measured = 2.34
	tr := runMeasure(t, op, "", measureStep("keys: [RIGHT], cpuSlowdown: 4, limitMs: 100"))
	s := stepResp(t, tr)
	if tr.Result != Passed || len(s.Warnings) != 1 || s.Warnings[0] != "cpuSlowdown: asked 4x, measured 2.3x; compare only runs with the same browser and machine" {
		t.Fatalf("%s %+v", tr.Result, s.Warnings)
	}
	if c := s.Response.CPUSlowdown; c.Asked != 4 || c.Measured != 2.3 || d.rates[0] != 4 {
		t.Fatalf("%+v %v", c, d.rates)
	}
	// 3.0 of 4 is exactly 75%: no warning.
	d2, op2 := newMeasure([]webtv.KeyTimes{same("RIGHT", 10, 20)})
	d2.measured = 3
	if tr = runMeasure(t, op2, "", measureStep("keys: [RIGHT], cpuSlowdown: 4, limitMs: 100")); len(stepResp(t, tr).Warnings) != 0 {
		t.Fatalf("%v", stepResp(t, tr).Warnings)
	}
}

func TestMeasureStrongSlowdownWarning(t *testing.T) {
	const want = "cpuSlowdown: asked 4x, measured 6.1x: the times are longer than at 4x; compare only runs with the same browser, the same machine and a similar measured slowdown"
	d, op := newMeasure([]webtv.KeyTimes{same("RIGHT", 10, 20)})
	d.measured = 6.1
	tr := runMeasure(t, op, "", measureStep("keys: [RIGHT], cpuSlowdown: 4, limitMs: 100"))
	if s := stepResp(t, tr); tr.Result != Passed || len(s.Warnings) != 1 || s.Warnings[0] != want {
		t.Fatalf("%s %v", tr.Result, s.Warnings)
	}
	// Exactly 125% of the request is not over it, and 4.9 is not either.
	for _, m := range []float64{5.0, 4.9} {
		dm, opm := newMeasure([]webtv.KeyTimes{same("RIGHT", 10, 20)})
		dm.measured = m
		if trm := runMeasure(t, opm, "", measureStep("keys: [RIGHT], cpuSlowdown: 4, limitMs: 100")); len(stepResp(t, trm).Warnings) != 0 {
			t.Fatalf("measured %v: %v", m, stepResp(t, trm).Warnings)
		}
	}
	// Over the limit in both rounds still fails, and the slowdown warning stays in the report.
	df, opf := newMeasure(
		[]webtv.KeyTimes{same("RIGHT", 10, 132.4)},
		[]webtv.KeyTimes{same("RIGHT", 10, 129.8)})
	df.measured = 6.1
	tr = runMeasure(t, opf, "", measureStep("keys: [RIGHT], cpuSlowdown: 4, limitMs: 100"))
	if s := stepResp(t, tr); tr.Result != Failed || s.ErrorCode != "ASSERTION_FAILED" || len(s.Warnings) != 1 || s.Warnings[0] != want {
		t.Fatalf("%s %+v", tr.Result, s)
	}
	// Asked 1 and measured 1: nothing is slowed, so nothing is warned.
	d1, op1 := newMeasure([]webtv.KeyTimes{same("RIGHT", 10, 20)})
	d1.measured = 1
	if tr = runMeasure(t, op1, "", measureStep("keys: [RIGHT], cpuSlowdown: 1, limitMs: 100")); len(stepResp(t, tr).Warnings) != 0 {
		t.Fatalf("%v", stepResp(t, tr).Warnings)
	}
}

func TestMeasureNoResponseFailsWithCounts(t *testing.T) {
	d, op := newMeasure([]webtv.KeyTimes{dead("LEFT", 0, 3), same("RIGHT", 10, 30)})
	tr := runMeasure(t, op, "", measureStep("keys: [LEFT, RIGHT], limitMs: 100"))
	s := stepResp(t, tr)
	if tr.Result != Failed || s.ErrorCode != "ASSERTION_FAILED" || s.Message != "LEFT: no response within 2 s in 3 of 3 presses" {
		t.Fatalf("%s %+v", tr.Result, s)
	}
	if d.presses() != 1 || s.Expected != "a change within 2 s" || tr.RequiredAssertionsExecuted != 1 {
		t.Fatalf("presses=%d %+v required=%d", d.presses(), s, tr.RequiredAssertionsExecuted)
	}
}

func TestMeasureNoResponseWithInNamesTheLimit(t *testing.T) {
	_, op := newMeasure([]webtv.KeyTimes{dead("LEFT", 0, 3)})
	tr := runMeasure(t, op, "", measureStep("keys: [LEFT], in: {resourceId: grid}")+assertExists("check", "title"))
	want := `LEFT: no response within 2 s in 3 of 3 presses; a change made only by a stylesheet rule or element.animate() is not seen with "in"; moving the focus is seen, also when only a :focus rule changes the look`
	if s := stepResp(t, tr); s.Message != want || s.Response.In != `resourceId="grid"` {
		t.Fatalf("%+v", s)
	}
}

func TestMeasureUnrecordedFirstPressCountsInTheDenominator(t *testing.T) {
	_, op := newMeasure([]webtv.KeyTimes{dead("RIGHT", 10, 1)})
	tr := runMeasure(t, op, "", measureStep("keys: [RIGHT], presses: 10")+assertExists("check", "title"))
	if s := stepResp(t, tr); s.Message != "RIGHT: no response within 2 s in 1 of 11 presses" {
		t.Fatalf("%q", s.Message)
	}
}

func TestMeasureDeadKeyFailsEvenWithLimit2000(t *testing.T) {
	_, op := newMeasure([]webtv.KeyTimes{dead("LEFT", 0, 3)})
	tr := runMeasure(t, op, "", measureStep("keys: [LEFT], limitMs: 2000"))
	if s := stepResp(t, tr); tr.Result != Failed || s.ErrorCode != "ASSERTION_FAILED" || !strings.HasPrefix(s.Message, "LEFT: no response") || len(s.Response.Rounds) != 1 {
		t.Fatalf("%s %+v", tr.Result, s)
	}
}

// fieldsIn lists the five time names found in a round of the marshalled step.
func roundJSON(t *testing.T, s *StepResult, round int) string {
	t.Helper()
	b, err := json.Marshal(s.Response.Rounds[round])
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func noTimes(t *testing.T, js string) {
	t.Helper()
	for _, f := range []string{"medianMs", "fastestMs", "slowestMs", "p10Ms", "p90Ms"} {
		if strings.Contains(js, f) {
			t.Fatalf("%s in %s", f, js)
		}
	}
}

func TestMeasureDeadLeftBesideHealthyRightLeavesNoTimes(t *testing.T) {
	for _, limit := range []string{"", ", limitMs: 100"} {
		_, op := newMeasure([]webtv.KeyTimes{same("RIGHT", 10, 20), dead("LEFT", 0, 3)})
		tr := runMeasure(t, op, "", measureStep("keys: [RIGHT, LEFT]"+limit)+assertExists("check", "title"))
		s := stepResp(t, tr)
		js := roundJSON(t, s, 0)
		noTimes(t, js)
		if tr.Result != Failed || !strings.Contains(js, `"key":"RIGHT"`) || !strings.Contains(js, `"responses":10,"noResponse":0`) ||
			!strings.Contains(js, `"responses":0,"noResponse":3`) {
			t.Fatalf("limit %q: %s %s", limit, tr.Result, js)
		}
	}
}

func TestMeasureDeadOnlyInRoundTwoKeepsRoundOneTimes(t *testing.T) {
	d, op := newMeasure(
		[]webtv.KeyTimes{same("RIGHT", 10, 130), same("LEFT", 10, 20)},
		[]webtv.KeyTimes{same("RIGHT", 10, 20), dead("LEFT", 0, 3)})
	tr := runMeasure(t, op, "", measureStep("keys: [RIGHT, LEFT], limitMs: 100"))
	s := stepResp(t, tr)
	if tr.Result != Failed || s.Message != "LEFT: no response within 2 s in 3 of 3 presses" || d.presses() != 2 {
		t.Fatalf("%s %+v", tr.Result, s)
	}
	if js := roundJSON(t, s, 0); !strings.Contains(js, `"medianMs":130`) {
		t.Fatalf("round 1 lost its times: %s", js)
	}
	js := roundJSON(t, s, 1)
	noTimes(t, js)
	if !strings.Contains(js, `"key":"RIGHT"`) || !strings.Contains(js, `"key":"LEFT"`) || !strings.Contains(js, `"responses":10,"noResponse":0`) {
		t.Fatalf("round 2: %s", js)
	}
}

func TestMeasureErrorAddsNoRound(t *testing.T) {
	d, op := newMeasure([]webtv.KeyTimes{same("RIGHT", 10, 130)})
	d.errs = map[int]error{1: errcode.New(errcode.PreconditionFailed, "the page never rests")}
	tr := runMeasure(t, op, "", measureStep("keys: [RIGHT], limitMs: 100"))
	s := stepResp(t, tr)
	if tr.Result != Failed || s.ErrorCode != "PRECONDITION_FAILED" || len(s.Response.Rounds) != 1 || d.restores != 1 {
		t.Fatalf("%s %+v restores=%d", tr.Result, s, d.restores)
	}
	d, op = newMeasure()
	d.errs = map[int]error{0: errcode.New(errcode.PreconditionFailed, "the page never rests")}
	tr = runMeasure(t, op, "", measureStep("keys: [RIGHT], limitMs: 100"))
	if s := stepResp(t, tr); s.Response == nil || len(s.Response.Rounds) != 0 || !strings.Contains(roundsJSON(t, s), `"rounds":[]`) {
		t.Fatalf("%+v", s)
	}
}

func roundsJSON(t *testing.T, s *StepResult) string {
	b, err := json.Marshal(s.Response)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMeasureSlowCPUErrorStillRestores(t *testing.T) {
	d, op := newMeasure()
	d.slowErr = errcode.New(errcode.UnsupportedCapability, "the slowdown did not take")
	tr := runMeasure(t, op, "", measureStep("keys: [RIGHT], cpuSlowdown: 4")+assertExists("check", "title"))
	if s := stepResp(t, tr); tr.Result != Failed || s.ErrorCode != "UNSUPPORTED_CAPABILITY" || d.restores != 1 || d.presses() != 0 {
		t.Fatalf("%s %+v restores=%d presses=%d", tr.Result, s, d.restores, d.presses())
	}
}

func TestMeasureRestoreRunsAfterPassFailAndCancel(t *testing.T) {
	d, op := newMeasure([]webtv.KeyTimes{same("RIGHT", 10, 20)})
	if tr := runMeasure(t, op, "", measureStep("keys: [RIGHT], limitMs: 100")); tr.Result != Passed || d.restores != 1 {
		t.Fatalf("pass: %s restores=%d", tr.Result, d.restores)
	}
	d, op = newMeasure([]webtv.KeyTimes{dead("RIGHT", 0, 3)})
	if tr := runMeasure(t, op, "", measureStep("keys: [RIGHT], limitMs: 100")); tr.Result != Failed || d.restores != 1 {
		t.Fatalf("fail: %s restores=%d", tr.Result, d.restores)
	}
	d, op = newMeasure()
	d.block = true
	o := testOptions(op)
	o.Timeout = 300 * time.Millisecond
	tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", measureStep("keys: [RIGHT], limitMs: 100")))
	if s := stepResp(t, tr); tr.Result == Passed || s.Status != StepFailed || d.restores != 1 {
		t.Fatalf("cancel: %s %+v restores=%d", tr.Result, s, d.restores)
	}
}

func TestMeasureRefusedOffATizenBrowserBeforeAnyKey(t *testing.T) {
	cases := map[string]func(*measureOpener){
		"android": func(o *measureOpener) { o.mode = "" },
		"sdb":     func(o *measureOpener) { o.mode = target.TizenModeSDB },
		"worker":  func(o *measureOpener) { o.worker = true },
	}
	for name, set := range cases {
		d, op := newMeasure([]webtv.KeyTimes{same("RIGHT", 10, 20)})
		set(op)
		tr := runMeasure(t, op, "", "  - id: first\n    tap: {target: {selector: {accessibilityId: go}}}\n"+measureStep("keys: [RIGHT], limitMs: 100"))
		a := lastAttempt(tr)
		pre := stepByID(a, "speed")
		if tr.Result != Failed || pre == nil || pre.ErrorCode != "UNSUPPORTED_CAPABILITY" ||
			pre.Message != "step speed: measure_response works only on a tizen target with devtools (a browser)" ||
			d.presses() != 0 || len(d.rates) != 0 || d.fakeDriver.executeCount() != 0 || len(a.Steps) != 1 {
			t.Fatalf("%s: %s %+v steps %v presses=%d", name, tr.Result, pre, stepIDs(a), d.presses())
		}
	}
}

func TestMeasureOptionalIsSkippedWithAllowOptional(t *testing.T) {
	d, op := newMeasure([]webtv.KeyTimes{same("RIGHT", 10, 20)})
	op.mode = ""
	o := testOptions(op)
	o.AllowOptional = true
	tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", measureStep("keys: [RIGHT], limitMs: 100")+"    optional: true\n"+assertExists("check", "title")))
	if s := stepResp(t, tr); tr.Result != Passed || s.Status != StepSkipped || d.presses() != 0 {
		t.Fatalf("%s %+v", tr.Result, s)
	}
	// Without --allow-optional the run is refused.
	_, op = newMeasure()
	op.mode = ""
	tr = runMeasure(t, op, "", measureStep("keys: [RIGHT], limitMs: 100")+"    optional: true\n"+assertExists("check", "title"))
	if tr.Result != Failed || stepResp(t, tr).ErrorCode != "UNSUPPORTED_CAPABILITY" {
		t.Fatalf("%s", tr.Result)
	}
}

// The browser is only found to lack something while the step runs: the optional step is skipped there too.
func TestMeasureOptionalIsSkippedWhenTheBrowserCannot(t *testing.T) {
	unsupported := errcode.New(errcode.UnsupportedCapability, "this browser does not support X.y")
	required := measureStep("keys: [RIGHT], cpuSlowdown: 4, limitMs: 100")
	step := required + "    optional: true\n" + assertExists("check", "title")
	for name, set := range map[string]func(*measureDriver){
		"slowdown": func(d *measureDriver) { d.slowErr = unsupported },
		"round":    func(d *measureDriver) { d.errs = map[int]error{0: unsupported} },
	} {
		for _, allow := range []bool{true, false} {
			d, op := newMeasure()
			set(d)
			o := testOptions(op)
			o.AllowOptional = allow
			tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", step))
			s := stepResp(t, tr)
			if allow && (tr.Result != Passed || s.Status != StepSkipped || s.Message != "this browser does not support X.y" || s.Response != nil || d.restores != 1) {
				t.Errorf("%s: %s restores=%d %+v", name, tr.Result, d.restores, s)
			}
			if !allow && (tr.Result == Passed || s.Status != StepFailed || s.ErrorCode != "UNSUPPORTED_CAPABILITY") {
				t.Errorf("%s without --allow-optional: %s %+v", name, tr.Result, s)
			}
		}
	}
	// A step that is not optional fails, also with --allow-optional.
	d, op := newMeasure()
	d.slowErr = unsupported
	o := testOptions(op)
	o.AllowOptional = true
	tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", required+assertExists("check", "title")))
	if s := stepResp(t, tr); tr.Result == Passed || s.Status != StepFailed || s.ErrorCode != "UNSUPPORTED_CAPABILITY" {
		t.Errorf("not optional: %s %+v", tr.Result, s)
	}
	// A skipped step whose page could not be brought back to full speed must not go on in silence.
	d, op = newMeasure()
	d.slowErr, d.restErr = unsupported, errcode.New(errcode.DriverError, "still slow")
	o = testOptions(op)
	o.AllowOptional = true
	tr = runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", step))
	if s := stepResp(t, tr); tr.Result == Passed || s.Status != StepFailed || s.ErrorCode != "DRIVER_ERROR" {
		t.Errorf("restore failed: %s %+v", tr.Result, s)
	}
}

// The page may still be slowed: an expected failure must not turn that into a pass.
func TestMeasureRestoreFailureIsNeverPassedOver(t *testing.T) {
	over := []webtv.KeyTimes{same("RIGHT", 10, 120)}
	for _, broken := range []bool{false, true} {
		d, op := newMeasure(over, over)
		if broken {
			d.restErr = errcode.New(errcode.DriverError, "still slow")
		}
		tr := runMeasure(t, op, "expect: {result: failed}\n", measureStep("keys: [RIGHT], limitMs: 100"))
		s := stepResp(t, tr)
		if s.ErrorCode != "ASSERTION_FAILED" || !strings.HasPrefix(s.Message, "RIGHT: median 120.0 ms") {
			t.Errorf("broken %v: the step's own failure is lost: %+v", broken, s)
		}
		if !broken && (tr.Result != Passed || tr.CleanupError != "") {
			t.Errorf("%s %q, want the expected failure", tr.Result, tr.CleanupError)
		}
		if broken && (tr.Result != InfrastructureError || !strings.Contains(tr.CleanupError, "still slow")) {
			t.Errorf("%s %q, want an infrastructure error that names the slowdown", tr.Result, tr.CleanupError)
		}
		if named := strings.Contains(strings.Join(s.Warnings, "|"), "may still be slowed"); named != broken {
			t.Errorf("broken %v: warnings %q", broken, s.Warnings)
		}
	}
}

// A step skipped before its first key is no action: the end check has nothing to wait for.
func TestMeasureSkippedIsNoAction(t *testing.T) {
	withEndCheck(t, 5*time.Second)
	unsupported := errcode.New(errcode.UnsupportedCapability, "this browser cannot")
	for name, set := range map[string]func(*measureDriver){
		"slowdown": func(d *measureDriver) { d.slowErr = unsupported },
		"round":    func(d *measureDriver) { d.errs = map[int]error{0: unsupported} },
	} {
		d, op := newMeasure()
		set(d)
		o := testOptions(op)
		o.AllowOptional, o.Timeout = true, 2*time.Second
		tr := guardRun(t, o, "1000", measureStep("keys: [RIGHT], cpuSlowdown: 4")+"    optional: true\n"+assertExists("check", "title"), "setup: {reset: none, launch: false}\n")
		if s := stepResp(t, tr); tr.Result != Passed || s.Status != StepSkipped {
			t.Errorf("%s: %s %+v", name, tr.Result, lastAttempt(tr).Steps)
		}
	}
}

func TestMeasureCapturesInIn(t *testing.T) {
	d, op := newMeasure([]webtv.KeyTimes{same("RIGHT", 10, 20)})
	steps := "  - id: remember\n    copy_text: {target: {selector: {accessibilityId: grid}}, from: text, into: g}\n" +
		measureStep(`keys: [RIGHT], limitMs: 100, in: {resourceId: "${g}"}`)
	tr := runMeasure(t, op, "captures: [g]\n", steps)
	s := stepResp(t, tr)
	if tr.Result != Passed || s.Response.In != `resourceId="grid"` || len(d.elements) != 1 || d.elemErr != nil {
		t.Fatalf("%s %+v elements=%v err=%v", tr.Result, s, d.elements, d.elemErr)
	}
}

func TestMeasureInThatMatchesNothingFails(t *testing.T) {
	d, op := newMeasure([]webtv.KeyTimes{same("RIGHT", 10, 20)})
	tr := runMeasure(t, op, "", measureStep("keys: [RIGHT], limitMs: 100, in: {resourceId: nowhere}"))
	if s := stepResp(t, tr); tr.Result != Failed || s.ErrorCode != "ELEMENT_NOT_FOUND" || d.restores != 1 {
		t.Fatalf("%s %+v", tr.Result, s)
	}
}

// The page may have seen the key: another attempt would press it again.
func TestMeasureUncertainKeyIsNeverRetried(t *testing.T) {
	for _, c := range []struct {
		name     string
		errs     map[int]error
		attempts int
		outcome  string
	}{
		{"uncertain in round 1", map[int]error{0: errcode.New(errcode.UncertainOutcome, "key press outcome unknown")}, 1, string(errcode.Unknown)},
		{"uncertain in round 2", map[int]error{1: errcode.New(errcode.UncertainOutcome, "key press outcome unknown")}, 1, string(errcode.Unknown)},
		{"certain", map[int]error{0: errcode.New(errcode.DriverError, "no trace")}, 3, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, op := newMeasure([]webtv.KeyTimes{same("RIGHT", 5, 90)})
			d.errs = c.errs
			o := testOptions(op)
			o.Retries = 2
			tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", measureStep("keys: [RIGHT], presses: 5, limitMs: 50")))
			if tr.Result != InfrastructureError || len(tr.Attempts) != c.attempts {
				t.Fatalf("result=%s attempts=%d, want %d", tr.Result, len(tr.Attempts), c.attempts)
			}
			if got := tr.Attempts[0].Steps; got[len(got)-1].Outcome != c.outcome {
				t.Errorf("outcome %q, want %q", got[len(got)-1].Outcome, c.outcome)
			}
		})
	}
}
