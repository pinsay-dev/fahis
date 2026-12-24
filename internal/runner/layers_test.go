package runner

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/webtv"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/target"
)

// layersDriver is a fake driver that also reads the layer list.
type layersDriver struct {
	*fakeDriver
	mu    sync.Mutex
	rep   webtv.LayerReport
	err   error
	reads int
}

func (l *layersDriver) MeasureLayers(context.Context) (webtv.LayerReport, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reads++
	return l.rep, l.err
}

type layersOpener struct {
	drv  *layersDriver
	mode string
}

func (o *layersOpener) Open(_ context.Context, opt target.Options) (*target.Opened, error) {
	d := o.drv
	d.fakeDriver.caps = defaultCaps()
	d.fakeDriver.scene = staticScene(titleNode, goNode)
	sess := session.New(opt.SessionID, d, target.RedactPolicy(opt.Config.Privacy), 0)
	return &target.Opened{Session: sess, Stepper: sess, Capabilities: d.fakeDriver.caps, Platform: driver.Android, AppID: testApp,
		TargetMode: o.mode, Engine: "Chrome/159.0.8154.113"}, nil
}

func newLayers(rep webtv.LayerReport) (*layersDriver, *layersOpener) {
	d := &layersDriver{fakeDriver: &fakeDriver{}, rep: rep}
	return d, &layersOpener{drv: d, mode: target.TizenModeDevTools}
}

func layersStep(fields string) string {
	return "  - id: lay\n    measure_layers: {" + fields + "}\n"
}

func stepLay(t *testing.T, tr *TestResult) *StepResult {
	t.Helper()
	s := stepByID(lastAttempt(tr), "lay")
	if s == nil {
		t.Fatalf("no lay step in %v", stepIDs(lastAttempt(tr)))
	}
	return s
}

func report(drawing int) webtv.LayerReport {
	return webtv.LayerReport{All: drawing + 2, Drawing: drawing, EstimatedBytes: 13526630, Largest: []webtv.Layer{
		{Width: 1920, Height: 1080, EstimatedBytes: 8294400, Reasons: []string{"RootScroller"}, Tag: "div", ID: "grid", Class: "row"},
		{Width: 640, Height: 480, EstimatedBytes: 1228800, Reasons: []string{"transform3D", "willChange"}, Tag: "ul", Class: "a b"},
		{Width: 10, Height: 10, EstimatedBytes: 400},
		{Width: 9, Height: 9, EstimatedBytes: 324},
	}}
}

func runLayers(t *testing.T, op *layersOpener, steps string) *TestResult {
	t.Helper()
	return expectRun(t, testOptions(op), "", steps)
}

func TestLayersOverMaximumFails(t *testing.T) {
	d, op := newLayers(report(62))
	tr := runLayers(t, op, layersStep("maxLayers: 40"))
	s := stepLay(t, tr)
	want := "62 layers draw; the maximum is 40 (Chrome/159.0.8154.113). Largest: 1920x1080 div#grid.row (RootScroller), " +
		"640x480 ul.a.b (transform3D + willChange), 10x10 (no element)"
	if tr.Result != Failed || s.Status != StepFailed || s.ErrorCode != "ASSERTION_FAILED" || s.Message != want || d.reads != 1 {
		t.Fatalf("%s reads=%d %+v", tr.Result, d.reads, s)
	}
	if s.Expected != "at most 40 drawing layers" || s.Actual != want || s.Layers == nil || s.Layers.Drawing != 62 || len(s.Layers.Largest) != 4 {
		t.Fatalf("%+v", s)
	}
}

func TestLayersJSON(t *testing.T) {
	_, op := newLayers(report(62))
	tr := runLayers(t, op, layersStep("maxLayers: 100"))
	if tr.Result != Passed {
		t.Fatalf("%s %+v", tr.Result, stepLay(t, tr))
	}
	b, err := json.Marshal(stepLay(t, tr).Layers)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"browser":"Chrome/159.0.8154.113","all":64,"drawing":62,"estimatedBytes":13526630,"maxLayers":100,"largest":[` +
		`{"width":1920,"height":1080,"estimatedBytes":8294400,"reasons":["RootScroller"],"tag":"div","id":"grid","classes":["row"]},`
	if !strings.HasPrefix(string(b), want) || !strings.Contains(string(b), `{"width":10,"height":10,"estimatedBytes":400,"reasons":[]}`) {
		t.Fatalf("%s", b)
	}
}

func TestLayersCountEqualToMaximumPasses(t *testing.T) {
	_, op := newLayers(report(40))
	tr := runLayers(t, op, layersStep("maxLayers: 40"))
	if tr.Result != Passed || tr.RequiredAssertionsExecuted != 1 || len(stepLay(t, tr).Warnings) != 0 {
		t.Fatalf("%s required=%d %+v", tr.Result, tr.RequiredAssertionsExecuted, stepLay(t, tr))
	}
}

func TestLayersNoMaximumIsNoAssertion(t *testing.T) {
	_, op := newLayers(report(5000))
	tr := runLayers(t, op, layersStep("")+assertExists("check", "title"))
	s := stepLay(t, tr)
	if tr.Result != Passed || tr.RequiredAssertionsExecuted != 1 || s.Layers == nil || s.Layers.Drawing != 5000 || s.Layers.MaxLayers != 0 {
		t.Fatalf("%s required=%d %+v", tr.Result, tr.RequiredAssertionsExecuted, s)
	}
	b, _ := json.Marshal(s.Layers)
	if strings.Contains(string(b), "maxLayers") {
		t.Fatalf("%s", b)
	}
}

func TestLayersMaximumCountsOnceRead(t *testing.T) {
	_, op := newLayers(report(5))
	if tr := runLayers(t, op, layersStep("maxLayers: 40")); tr.Result != Passed || tr.RequiredAssertionsExecuted != 1 {
		t.Fatalf("%s required=%d", tr.Result, tr.RequiredAssertionsExecuted)
	}
	// Optional: it does not count.
	_, op = newLayers(report(5))
	tr := runLayers(t, op, layersStep("maxLayers: 40")+"    optional: true\n"+assertExists("check", "title"))
	if tr.Result != Passed || tr.RequiredAssertionsExecuted != 1 {
		t.Fatalf("optional: %s required=%d", tr.Result, tr.RequiredAssertionsExecuted)
	}
	// A read that fails does not count as an executed assertion.
	d, op := newLayers(report(5))
	d.err = errcode.New(errcode.UnsupportedCapability, "this browser sent no layer list")
	tr = runLayers(t, op, layersStep("maxLayers: 40"))
	s := stepLay(t, tr)
	if tr.Result != Failed || s.ErrorCode != "UNSUPPORTED_CAPABILITY" || !strings.Contains(s.Message, "this browser sent no layer list") || tr.RequiredAssertionsExecuted != 0 {
		t.Fatalf("%s required=%d %+v", tr.Result, tr.RequiredAssertionsExecuted, s)
	}
}

func TestLayersRefusedPlatformBeforeAnyStep(t *testing.T) {
	for _, c := range []struct {
		name string
		mode string
	}{{"not devtools", target.TizenModeSDB}, {"no mode", ""}} {
		d, op := newLayers(report(5))
		op.mode = c.mode
		tr := runLayers(t, op, tapGo+layersStep("maxLayers: 40"))
		s := stepLay(t, tr)
		if tr.Result != Failed || s.ErrorCode != "UNSUPPORTED_CAPABILITY" || !strings.Contains(s.Message, "measure_layers works only on a tizen target with devtools") || d.reads != 0 {
			t.Fatalf("%s: %s %+v", c.name, tr.Result, s)
		}
		if st := stepByID(lastAttempt(tr), "go"); st != nil && st.Status == StepPassed {
			t.Errorf("%s: a step ran before the preflight", c.name)
		}
	}
}

func TestLayersOptionalSkipsWhenRefused(t *testing.T) {
	_, op := newLayers(report(5))
	op.mode = target.TizenModeSDB
	o := testOptions(op)
	o.AllowOptional = true
	tr := expectRun(t, o, "", layersStep("maxLayers: 40")+"    optional: true\n"+assertExists("check", "title"))
	if tr.Result != Passed {
		t.Fatalf("%s %+v", tr.Result, lastAttempt(tr).Steps)
	}
}

func TestLayersOptionalSkipsWhenTheBrowserCannot(t *testing.T) {
	for _, allow := range []bool{true, false} {
		d, op := newLayers(webtv.LayerReport{})
		d.err = errcode.New(errcode.UnsupportedCapability, "this browser sent no layer list")
		o := testOptions(op)
		o.AllowOptional = allow
		tr := expectRun(t, o, "", layersStep("maxLayers: 40")+"    optional: true\n"+assertExists("check", "title"))
		s := stepLay(t, tr)
		if allow && (tr.Result != Passed || s.Status != StepSkipped || s.Message != "this browser sent no layer list" || s.Layers != nil || s.Expected != "") {
			t.Errorf("%s %+v", tr.Result, s)
		}
		if !allow && (tr.Result == Passed || s.ErrorCode != "UNSUPPORTED_CAPABILITY") {
			t.Errorf("without --allow-optional: %s %+v", tr.Result, s)
		}
	}
	// A step that is not optional fails, also with --allow-optional.
	d, op := newLayers(webtv.LayerReport{})
	d.err = errcode.New(errcode.UnsupportedCapability, "this browser sent no layer list")
	o := testOptions(op)
	o.AllowOptional = true
	tr := expectRun(t, o, "", layersStep("maxLayers: 40")+assertExists("check", "title"))
	if s := stepLay(t, tr); tr.Result == Passed || s.Status != StepFailed || s.ErrorCode != "UNSUPPORTED_CAPABILITY" {
		t.Errorf("not optional: %s %+v", tr.Result, s)
	}
}

func TestLayersReadingIsNotAnAction(t *testing.T) {
	d, op := newLayers(report(5))
	tr := runLayers(t, op, layersStep("maxLayers: 40"))
	if tr.Result != Passed {
		t.Fatalf("%s", tr.Result)
	}
	if d.fakeDriver.executeCount() != 0 {
		t.Errorf("the driver was asked to act %d times", d.fakeDriver.executeCount())
	}
}

// A secret value that crosses the cut of a long name must not leave its beginning in the result.
func TestLayersNamesAreCutAfterTheSecretIsRemoved(t *testing.T) {
	const secret = "tok-1234567890abcdef"
	t.Setenv("FAHIS_TEST_LAYER_SECRET", secret)
	long := strings.Repeat("a", 90) + secret + "z"
	_, op := newLayers(webtv.LayerReport{All: 1, Drawing: 1, EstimatedBytes: 400, Largest: []webtv.Layer{
		{Width: 10, Height: 10, EstimatedBytes: 400, Tag: long, ID: long, Class: long + " " + strings.Repeat("é", 80)}}})
	o := testOptions(op)
	o.Config.AllowedSecretEnv = []string{"FAHIS_TEST_LAYER_SECRET"}
	s := stepLay(t, expectRun(t, o, "", layersStep("maxLayers: 1")+assertTitle))
	l := s.Layers.Largest[0]
	for _, name := range []string{l.Tag, l.ID, l.Classes[0]} {
		if strings.Contains(name, "tok") || len(name) != 100 {
			t.Errorf("name %q (%d bytes)", name, len(name))
		}
	}
	if len(l.Classes[1]) != 100 {
		t.Errorf("class of %d bytes, want 100", len(l.Classes[1]))
	}
}

// A secret value of several words is several classes: it must be gone before they are split.
func TestLayersSecretOfSeveralClassesIsRemoved(t *testing.T) {
	t.Setenv("FAHIS_TEST_LAYER_SECRET", "correct horse battery")
	_, op := newLayers(webtv.LayerReport{All: 1, Drawing: 1, EstimatedBytes: 400, Largest: []webtv.Layer{
		{Width: 10, Height: 10, EstimatedBytes: 400, Tag: "div", Class: "card correct horse battery on"}}})
	o := testOptions(op)
	o.Config.AllowedSecretEnv = []string{"FAHIS_TEST_LAYER_SECRET"}
	s := stepLay(t, expectRun(t, o, "", layersStep("maxLayers: 1")+assertTitle))
	if got := strings.Join(s.Layers.Largest[0].Classes, ","); got != "card,[REDACTED],on" {
		t.Errorf("classes %s", got)
	}
}

func TestLayersClassLimits(t *testing.T) {
	_, op := newLayers(webtv.LayerReport{All: 1, Drawing: 1, EstimatedBytes: 400, Largest: []webtv.Layer{
		{Width: 10, Height: 10, EstimatedBytes: 400, Tag: "i", Class: "c0\n  c1\tc2 c3 c4 c5 c6 c7 c8 c9 c10 c11"}}})
	s := stepLay(t, runLayers(t, op, layersStep("maxLayers: 1")+assertTitle))
	if got := strings.Join(s.Layers.Largest[0].Classes, ","); got != "c0,c1,c2,c3,c4,c5,c6,c7,c8,c9" {
		t.Errorf("classes %s", got)
	}
}
