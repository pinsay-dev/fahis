package runner

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/target"
)

// cloudOpener is a fake TestingBot opener: it records Options, the order of Report and Close, and how many
// sessions are open at once.
type cloudOpener struct {
	mu       sync.Mutex
	opts     []target.Options
	events   []string
	outcomes []target.CloudOutcome
	cur, max atomic.Int64
	hold     time.Duration
	failExec bool // every executed action (a finally terminate) fails
}

func (o *cloudOpener) Open(_ context.Context, opt target.Options) (*target.Opened, error) {
	o.mu.Lock()
	o.opts = append(o.opts, opt)
	o.mu.Unlock()
	c := o.cur.Add(1)
	for m := o.max.Load(); c > m && !o.max.CompareAndSwap(m, c); m = o.max.Load() {
	}
	time.Sleep(o.hold)
	fd := &fakeDriver{scene: staticScene(titleNode), caps: defaultCaps()}
	if o.failExec {
		fd.executeCtx = func(context.Context, driver.ResolvedAction) (driver.ActionResult, error) {
			return driver.ActionResult{}, errors.New("terminate failed")
		}
	}
	d := &trackDriver{fakeDriver: fd, onClose: func() {
		o.mu.Lock()
		o.events = append(o.events, "close")
		o.mu.Unlock()
		o.cur.Add(-1)
	}}
	return &target.Opened{
		Session:      session.New(opt.SessionID, d, target.RedactPolicy(opt.Config.Privacy), 0),
		Capabilities: d.caps, Platform: driver.Android, AppID: testApp, Serial: "tb-serial",
		Cloud: &target.CloudInfo{Provider: "testingbot", SessionID: "sid1", DeviceName: "Galaxy S23", OSVersion: "Android 14",
			Model: "SM-S911B", Serial: "tb-serial", DashboardURL: "https://testingbot.com/members/tests/sid1"},
		Report: func(_ context.Context, out target.CloudOutcome) {
			o.mu.Lock()
			o.events = append(o.events, "report")
			o.outcomes = append(o.outcomes, out)
			o.mu.Unlock()
		},
	}, nil
}

func cloudOptions(op target.Opener) Options {
	o := testOptions(op)
	o.Config.Targets = map[string]config.Target{"tb": {Platform: "android", App: testApp, TestingBot: &config.TestingBot{Device: "Galaxy S23"}}}
	o.Targets = []string{"tb"}
	return o
}

const failTitle = `  - id: check
    assert:
      predicate:
        kind: text
        selector: {accessibilityId: title}
        expected: Nope
        match: exact
`

func TestCloudReportsEveryAttemptAndDevice(t *testing.T) {
	dir := t.TempDir()
	pass := writeTest(t, dir, "a_pass.fahis.yaml", "", assertTitle)
	fail := writeTest(t, dir, "b_fail.fahis.yaml", "", failTitle)
	op := &cloudOpener{}
	res, err := Run(context.Background(), []string{pass, fail}, cloudOptions(op))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tests) != 2 || res.Tests[0].Result != Passed || res.Tests[1].Result != Failed {
		t.Fatalf("results: %+v", res.Tests)
	}
	if len(op.outcomes) != 2 {
		t.Fatalf("outcomes: %+v", op.outcomes)
	}
	for i, want := range []struct {
		path string
		ok   bool
	}{{res.Tests[0].Path, true}, {res.Tests[1].Path, false}} {
		got := op.outcomes[i]
		if got.TestName != want.path || got.Passed != want.ok || !strings.HasSuffix(got.TestName, []string{"a_pass.fahis.yaml", "b_fail.fahis.yaml"}[i]) {
			t.Errorf("outcome %d = %+v, want %+v", i, got, want)
		}
		if op.opts[i].TestName != want.path {
			t.Errorf("Options.TestName %d = %q, want %q", i, op.opts[i].TestName, want.path)
		}
	}
	if res.Tests[1].Attempts[0].ErrorCode == "" || op.outcomes[1].Message != res.Tests[1].Attempts[0].ErrorCode {
		t.Errorf("failure message %q, attempt code %q", op.outcomes[1].Message, res.Tests[1].Attempts[0].ErrorCode)
	}
	if strings.Join(op.events, ",") != "report,close,report,close" {
		t.Errorf("Report must precede Close: %v", op.events)
	}
	b, _ := json.Marshal(res.Tests[0].Device)
	var m map[string]string
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"serial": "tb-serial", "os": "Android 14", "model": "SM-S911B", "name": "Galaxy S23",
		"provider": "testingbot", "sessionId": "sid1", "dashboardUrl": "https://testingbot.com/members/tests/sid1"}
	for k, v := range want {
		if m[k] != v {
			t.Errorf("device[%s] = %q, want %q (%s)", k, m[k], v, b)
		}
	}
}

func TestLocalDeviceHasNoCloudFields(t *testing.T) {
	op := newOpener(staticScene(titleNode))
	tr := runOne(t, testOptions(op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle))
	if tr.Device != nil && (tr.Device.Provider != "" || tr.Device.SessionID != "") {
		t.Fatalf("device: %+v", tr.Device)
	}
}

type deviceOpener struct {
	serial, mode, engine string
}

func (o *deviceOpener) Open(_ context.Context, opt target.Options) (*target.Opened, error) {
	d := &fakeDriver{scene: staticScene(titleNode), caps: defaultCaps()}
	return &target.Opened{
		Session:      session.New(opt.SessionID, d, target.RedactPolicy(opt.Config.Privacy), 0),
		Capabilities: d.caps, Platform: driver.Android, AppID: testApp,
		Serial: o.serial, TargetMode: o.mode, Engine: o.engine,
	}, nil
}

func TestReportDeviceModeAndEngine(t *testing.T) {
	path := writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle)
	op := &deviceOpener{serial: "http://127.0.0.1:9222", mode: "devtools", engine: "Chrome/63.0.3239.0"}
	tr := runOne(t, testOptions(op), path)
	want := Device{Serial: "http://127.0.0.1:9222", Mode: "devtools", Engine: "Chrome/63.0.3239.0"}
	if tr.Device == nil || *tr.Device != want {
		t.Fatalf("device = %+v, want %+v", tr.Device, want)
	}
	b, err := json.Marshal(tr.Device)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"mode":"devtools","engine":"Chrome/63.0.3239.0"`) {
		t.Errorf("device json = %s", b)
	}

	tr = runOne(t, testOptions(&deviceOpener{serial: "emulator-5580"}), path)
	if want := (Device{Serial: "emulator-5580"}); tr.Device == nil || *tr.Device != want {
		t.Fatalf("device = %+v, want %+v", tr.Device, want)
	}
	b, err = json.Marshal(tr.Device)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]string
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"mode", "engine"} {
		if _, has := m[k]; has {
			t.Errorf("device json = %s, want no %q", b, k)
		}
	}
}

func TestRequestForTestingBotSharesOneKey(t *testing.T) {
	o := cloudOptions(&cloudOpener{})
	got := o.requestFor(loadedTest{path: "x.fahis.yaml"}, "tb")
	if got.Device != "testingbot/tb" {
		t.Fatalf("device key %q", got.Device)
	}
}

func TestTestingBotTargetRunsOneTestAtATime(t *testing.T) {
	dir := t.TempDir()
	var files []string
	for _, n := range []string{"a", "b", "c", "d"} {
		files = append(files, writeTest(t, dir, filepath.Base(n)+".fahis.yaml", "", assertTitle))
	}
	op := &cloudOpener{hold: 20 * time.Millisecond}
	o := withScheduler(cloudOptions(op), "4", plentySource())
	res, err := Run(context.Background(), files, o)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tests) != 4 || op.max.Load() != 1 {
		t.Fatalf("tests %d, max open at once %d", len(res.Tests), op.max.Load())
	}
}

func TestCloudReportsExpectedFailureAsPassed(t *testing.T) {
	dir := t.TempDir()
	x := writeTest(t, dir, "a_expect.fahis.yaml", "expect:\n  result: failed\n  step: check\n  errorCode: ASSERTION_FAILED\n", failTitle)
	y := writeTest(t, dir, "b_expect_missed.fahis.yaml", "expect:\n  result: failed\n  step: check\n", assertTitle)
	op := &cloudOpener{}
	res, err := Run(context.Background(), []string{x, y}, cloudOptions(op))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tests) != 2 || res.Tests[0].Result != Passed || res.Tests[1].Result != Failed {
		t.Fatalf("results: %+v", res.Tests)
	}
	if len(op.outcomes) != 2 || !op.outcomes[0].Passed || op.outcomes[1].Passed || op.outcomes[0].Message != "" {
		t.Fatalf("outcomes: %+v", op.outcomes)
	}
}

func TestCloudVerdictFollowsFailedFinally(t *testing.T) {
	dir := t.TempDir()
	good := writeTest(t, dir, "a_good_finally.fahis.yaml", "", assertTitle+stopApp)
	bad := writeTest(t, dir, "b_bad_finally.fahis.yaml", "", assertTitle+stopApp)
	ok := &cloudOpener{}
	if _, err := Run(context.Background(), []string{good}, cloudOptions(ok)); err != nil {
		t.Fatal(err)
	}
	if len(ok.outcomes) != 1 || !ok.outcomes[0].Passed {
		t.Errorf("passing finally: %+v", ok.outcomes)
	}
	op := &cloudOpener{failExec: true}
	if _, err := Run(context.Background(), []string{bad}, cloudOptions(op)); err != nil {
		t.Fatal(err)
	}
	if len(op.outcomes) != 1 || op.outcomes[0].Passed || op.outcomes[0].Message != "DRIVER_ERROR" {
		t.Errorf("failed finally: %+v", op.outcomes)
	}
}
