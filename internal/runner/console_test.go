package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/webtv"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/target"
)

// consoleDriver is a fake browser driver: the runner's fake driver plus ReadConsole.
type consoleDriver struct {
	*fakeDriver
	mu       sync.Mutex
	calls    int
	read     func(context.Context) (webtv.ConsoleLog, error)
	observed time.Time
}

// Observe calls the fake's and then remembers when the last observation ended.
func (d *consoleDriver) Observe(ctx context.Context, o driver.ObserveOptions) (driver.RawObservation, error) {
	obs, err := d.fakeDriver.Observe(ctx, o)
	d.mu.Lock()
	d.observed = time.Now()
	d.mu.Unlock()
	return obs, err
}

func (d *consoleDriver) lastObserve() time.Time {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.observed
}

func (d *consoleDriver) ReadConsole(ctx context.Context) (webtv.ConsoleLog, error) {
	d.mu.Lock()
	d.calls++
	fn := d.read
	d.mu.Unlock()
	if fn == nil {
		return webtv.ConsoleLog{}, nil
	}
	return fn(ctx)
}

func (d *consoleDriver) callCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.calls
}

// consoleOpener is like measureOpener, on a browser (DevTools) target.
type consoleOpener struct {
	drv  *consoleDriver
	mode string
}

func (o *consoleOpener) Open(_ context.Context, opt target.Options) (*target.Opened, error) {
	d := o.drv
	if d.fakeDriver.caps == nil {
		d.fakeDriver.caps = defaultCaps()
	}
	sess := session.New(opt.SessionID, d, target.RedactPolicy(opt.Config.Privacy), 0)
	return &target.Opened{
		Session: sess, Stepper: sess, Capabilities: d.fakeDriver.caps, Platform: driver.Android, AppID: testApp,
		TargetMode: o.mode, Engine: "Chrome/159.0.1",
	}, nil
}

func newConsole(read func(context.Context) (webtv.ConsoleLog, error)) (*consoleDriver, *consoleOpener) {
	d := &consoleDriver{fakeDriver: &fakeDriver{scene: staticScene(titleNode, goNode)}, read: read}
	return d, &consoleOpener{drv: d, mode: target.TizenModeDevTools}
}

func consoleOptions(op target.Opener, keys, mode string) Options {
	o := testOptions(op)
	o.Config.Privacy.FailureKeys = keys
	o.Config.Privacy.FailureConsole = mode
	return o
}

// directConsoleEvidence calls the console read and the timeline without an attempt, with fixed clocks.
func directConsoleEvidence(t *testing.T, log webtv.ConsoleLog, attemptStart, failedAt time.Time) (*Evidence, *consoleDriver) {
	t.Helper()
	return directConsoleEvidenceWith(t, log, nil, nil, attemptStart, failedAt)
}

// directConsoleEvidenceWith is directConsoleEvidence with the run's secrets and the timeline's key rows. It checks that every
// line is either in a row or counted as cut.
func directConsoleEvidenceWith(t *testing.T, log webtv.ConsoleLog, secrets []string, keyRows []EvidenceRow, attemptStart, failedAt time.Time) (*Evidence, *consoleDriver) {
	t.Helper()
	d := &consoleDriver{fakeDriver: &fakeDriver{}, read: func(context.Context) (webtv.ConsoleLog, error) {
		return log, nil
	}}
	sess := session.New("direct", d, target.RedactPolicy(config.Privacy{}), 0)
	defer sess.Close(context.Background())
	op := &target.Opened{Session: sess, TargetMode: target.TizenModeDevTools}
	o := Options{Config: config.Config{Privacy: config.Privacy{FailureConsole: "all"}}}
	r := &runCtx{o: o, secrets: secrets}
	tl := &timeline{keys: "off", attemptStart: attemptStart, actions: keyRows}
	e := &executor{r: r, tl: tl}
	res := e.readConsole(t.Context(), op, failedAt)
	ev := tl.evidence("bad", failedAt, res)
	checkConsoleSum(t, ev)
	return ev, d
}

// checkConsoleSum checks that the lines of the console rows (their counts) and the cut ones are all the lines seen.
func checkConsoleSum(t *testing.T, ev *Evidence) {
	t.Helper()
	sum := 0
	for _, r := range ev.Rows {
		if r.Kind != "console" {
			continue
		}
		if r.Count > 1 {
			sum += r.Count
		} else {
			sum++
		}
	}
	if ev.Cut != nil {
		sum += ev.Cut.ConsoleLines
	}
	if sum != ev.Counts.ConsoleLines {
		t.Fatalf("rows and cut hold %d lines, counts.consoleLines = %d", sum, ev.Counts.ConsoleLines)
	}
}

func TestConsoleStatusesAndReasons(t *testing.T) {
	t.Run("off", func(t *testing.T) {
		for _, mode := range []string{"off", ""} {
			d, op := newConsole(nil)
			tr := runOne(t, consoleOptions(op, "on", mode), writeTest(t, t.TempDir(), "a.fahis.yaml", "", badTitle))
			if tr.Result != Failed {
				t.Fatalf("result=%s", tr.Result)
			}
			ev := lastAttempt(tr).Evidence
			if ev == nil || ev.Console == nil || ev.Console.Status != "off" || ev.Console.Mode != "" {
				t.Fatalf("mode %q: evidence=%+v", mode, ev)
			}
			if d.callCount() != 0 {
				t.Fatalf("mode %q: ReadConsole called %d times", mode, d.callCount())
			}
		}
	})
	t.Run("read", func(t *testing.T) {
		d, op := newConsole(func(context.Context) (webtv.ConsoleLog, error) {
			return webtv.ConsoleLog{ClockError: 2 * time.Millisecond}, nil
		})
		tr := runOne(t, consoleOptions(op, "off", "all"), writeTest(t, t.TempDir(), "a.fahis.yaml", "", badTitle))
		ev := lastAttempt(tr).Evidence
		if ev == nil || ev.Console == nil || ev.Console.Status != "read" || ev.Console.Mode != "all" {
			t.Fatalf("evidence=%+v", ev)
		}
		if d.callCount() != 1 {
			t.Fatalf("ReadConsole called %d times", d.callCount())
		}
	})
	t.Run("unsupported", func(t *testing.T) {
		d, op := newConsole(nil)
		op.mode = target.TizenModeSDB
		tr := runOne(t, consoleOptions(op, "on", "errors"), writeTest(t, t.TempDir(), "a.fahis.yaml", "", badTitle))
		ev := lastAttempt(tr).Evidence
		if ev == nil || ev.Console == nil || ev.Console.Status != "unsupported" || ev.Console.Mode != "errors" {
			t.Fatalf("evidence=%+v", ev)
		}
		if d.callCount() != 0 {
			t.Fatalf("ReadConsole called %d times", d.callCount())
		}
	})
	t.Run("failed reasons", func(t *testing.T) {
		for _, reason := range []string{webtv.ConsoleNoAnswer, webtv.ConsoleRefused, webtv.ConsoleNoCommand, webtv.ConsoleClosed} {
			t.Run(reason, func(t *testing.T) {
				_, op := newConsole(func(context.Context) (webtv.ConsoleLog, error) {
					return webtv.ConsoleLog{}, &webtv.ConsoleError{Reason: reason}
				})
				tr := runOne(t, consoleOptions(op, "off", "all"), writeTest(t, t.TempDir(), "a.fahis.yaml", "", badTitle))
				ev := lastAttempt(tr).Evidence
				if ev == nil || ev.Console == nil || ev.Console.Status != "failed" || ev.Console.Mode != "all" || ev.Console.Reason != reason {
					t.Fatalf("evidence=%+v", ev)
				}
				for _, r := range ev.Rows {
					if r.Kind == "console" || r.Kind == "page_start" || r.Kind == "page_loaded" {
						t.Fatalf("failed read kept row: %+v", r)
					}
				}
				if ev.Cut != nil {
					t.Fatalf("failed read has cut: %+v", ev.Cut)
				}
			})
		}
		t.Run("other error is closed without its text", func(t *testing.T) {
			_, op := newConsole(func(context.Context) (webtv.ConsoleLog, error) {
				return webtv.ConsoleLog{}, errors.New("PRIVATE-ERROR-TEXT")
			})
			tr := runOne(t, consoleOptions(op, "off", "all"), writeTest(t, t.TempDir(), "a.fahis.yaml", "", badTitle))
			ev := lastAttempt(tr).Evidence
			if ev == nil || ev.Console == nil || ev.Console.Status != "failed" || ev.Console.Reason != webtv.ConsoleClosed {
				t.Fatalf("evidence=%+v", ev)
			}
			b, _ := json.Marshal(tr)
			if strings.Contains(string(b), "PRIVATE-ERROR-TEXT") {
				t.Fatalf("error text in JSON: %s", b)
			}
		})
	})
	t.Run("passed never reads", func(t *testing.T) {
		d, op := newConsole(nil)
		tr := runOne(t, consoleOptions(op, "on", "all"), writeTest(t, t.TempDir(), "a.fahis.yaml", "", assertTitle))
		if tr.Result != Passed {
			t.Fatalf("result=%s", tr.Result)
		}
		requireNoEvidence(t, tr)
		if d.callCount() != 0 {
			t.Fatalf("ReadConsole called %d times on a passed attempt", d.callCount())
		}
	})
}

func TestConsoleBlockingReadIsBoundedAndChangesNothing(t *testing.T) {
	run := func(t *testing.T, mode string) (*TestResult, time.Duration, *consoleDriver) {
		t.Helper()
		d, op := newConsole(func(ctx context.Context) (webtv.ConsoleLog, error) {
			<-ctx.Done()
			return webtv.ConsoleLog{}, ctx.Err()
		})
		o := consoleOptions(op, "on", mode)
		steps := "  - id: press\n    press_dpad:\n      key: RIGHT\n" + badTitle + "finally:\n  - id: fin\n    press_dpad:\n      key: LEFT\n"
		start := time.Now()
		tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", steps))
		return tr, time.Since(start), d
	}
	off, offDur, offDrv := run(t, "off")
	on, onDur, onDrv := run(t, "all")
	if offDrv.callCount() != 0 || onDrv.callCount() != 1 {
		t.Fatalf("ReadConsole calls off=%d on=%d", offDrv.callCount(), onDrv.callCount())
	}
	if onDur-offDur > 2*time.Second {
		t.Fatalf("with the setting on the attempt took %s more than off", onDur-offDur)
	}
	if resultShape(off) != resultShape(on) {
		t.Fatalf("result changed:\noff: %s\non:  %s", resultShape(off), resultShape(on))
	}
	ev := lastAttempt(on).Evidence
	if ev == nil || ev.Console == nil || ev.Console.Status != "failed" || ev.Console.Reason != webtv.ConsoleNoAnswer {
		t.Fatalf("evidence = %+v", ev)
	}
	if s := stepByID(lastAttempt(on), "fin"); s == nil || s.Status != StepPassed {
		t.Fatalf("finally step = %+v", s)
	}
}

func bulkConsoleLog(base time.Time) (webtv.ConsoleLog, []int) {
	var errs []int
	for k := 0; k < 25; k++ {
		errs = append(errs, 10*k)
	}
	isErr := map[int]bool{}
	for _, i := range errs {
		isErr[i] = true
	}
	entries := make([]webtv.ConsoleEntry, 440)
	for i := range entries {
		level := "log"
		if isErr[i] {
			level = "error"
		}
		entries[i] = webtv.ConsoleEntry{
			At: base.Add(-time.Duration(len(entries)-i) * time.Microsecond), Level: level, Source: "console",
			Text: fmt.Sprintf("line-%03d", i),
		}
	}
	return webtv.ConsoleLog{Entries: entries, ClockError: 2 * time.Millisecond}, errs
}

func TestConsoleCutsAndCounts(t *testing.T) {
	bulk := func(t *testing.T, mode string) *Evidence {
		t.Helper()
		d, op := newConsole(nil)
		d.read = func(context.Context) (webtv.ConsoleLog, error) {
			log, _ := bulkConsoleLog(d.lastObserve())
			return log, nil
		}
		tr := runOne(t, consoleOptions(op, "off", mode), writeTest(t, t.TempDir(), "a.fahis.yaml", "", badTitle))
		if tr.Result != Failed {
			t.Fatalf("result=%s", tr.Result)
		}
		return lastAttempt(tr).Evidence
	}
	t.Run("all", func(t *testing.T) {
		ev := bulk(t, "all")
		if ev == nil || ev.Console == nil || ev.Console.Status != "read" {
			t.Fatalf("evidence=%+v", ev)
		}
		if ev.Counts.ConsoleLines != 440 || ev.Counts.PageErrors != 25 {
			t.Fatalf("counts = %+v", ev.Counts)
		}
		if ev.Cut == nil || ev.Cut.ConsoleLines != 320 || ev.Cut.EarlierLines != 0 || ev.Cut.EarlierErrors != 0 || ev.Cut.TooLong != 0 {
			t.Fatalf("cut = %+v", ev.Cut)
		}
		var rows []EvidenceRow
		for _, r := range ev.Rows {
			if r.Kind == "console" {
				rows = append(rows, r)
			}
		}
		if len(rows) != 120 {
			t.Fatalf("console rows = %d", len(rows))
		}
		want := map[string]bool{}
		for i := 340; i < 440; i++ {
			want[fmt.Sprintf("line-%03d", i)] = true
		}
		for k := 5; k < 25; k++ {
			want[fmt.Sprintf("line-%03d", 10*k)] = true
		}
		for _, r := range rows {
			if !want[r.Text] {
				t.Fatalf("unexpected kept row: %+v", r)
			}
			delete(want, r.Text)
		}
		if len(want) != 0 {
			t.Fatalf("missing kept rows: %v", want)
		}
	})
	t.Run("errors", func(t *testing.T) {
		ev := bulk(t, "errors")
		if ev == nil || ev.Console == nil || ev.Console.Status != "read" || ev.Console.Mode != "errors" {
			t.Fatalf("evidence=%+v", ev)
		}
		if ev.Counts.ConsoleLines != 25 || ev.Counts.PageErrors != 25 {
			t.Fatalf("counts = %+v", ev.Counts)
		}
		if ev.Cut != nil && ev.Cut.ConsoleLines != 0 {
			t.Fatalf("cut = %+v", ev.Cut)
		}
		var rows []EvidenceRow
		for _, r := range ev.Rows {
			if r.Kind == "console" {
				rows = append(rows, r)
			}
		}
		if len(rows) != 25 {
			t.Fatalf("console rows = %d", len(rows))
		}
		for _, r := range rows {
			if r.Level != "error" {
				t.Fatalf("non-error line in errors mode: %+v", r)
			}
		}
	})
}

func TestConsoleEarlierLinesAreOnlyCounted(t *testing.T) {
	d, op := newConsole(nil)
	d.read = func(context.Context) (webtv.ConsoleLog, error) {
		base := d.lastObserve()
		entries := []webtv.ConsoleEntry{{At: base, Level: "log", Source: "console", Text: "CURRENT-LINE"}}
		for i := 0; i < 12; i++ {
			level := "log"
			if i < 2 {
				level = "error"
			}
			entries = append(entries, webtv.ConsoleEntry{
				At: base.Add(-time.Hour), Level: level, Source: "console", Text: fmt.Sprintf("EARLIER-LINE-%02d", i),
			})
		}
		return webtv.ConsoleLog{Entries: entries, ClockError: 2 * time.Millisecond}, nil
	}
	tr := runOne(t, consoleOptions(op, "off", "all"), writeTest(t, t.TempDir(), "a.fahis.yaml", "", badTitle))
	ev := lastAttempt(tr).Evidence
	if ev == nil || ev.Cut == nil || ev.Cut.EarlierLines != 12 || ev.Cut.EarlierErrors != 2 || ev.Cut.ConsoleLines != 0 {
		t.Fatalf("evidence = %+v", ev)
	}
	if ev.Counts.ConsoleLines != 1 || ev.Counts.PageErrors != 0 {
		t.Fatalf("counts = %+v", ev.Counts)
	}
	var consoleRows []EvidenceRow
	for _, r := range ev.Rows {
		if r.Kind == "console" {
			consoleRows = append(consoleRows, r)
		}
	}
	if len(consoleRows) != 1 || consoleRows[0].Text != "CURRENT-LINE" {
		t.Fatalf("console rows = %+v", consoleRows)
	}
	b, err := json.Marshal(tr)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "EARLIER-LINE") {
		t.Fatalf("earlier line text in JSON: %s", b)
	}
}

func consoleSecretLog(base time.Time, secret string) webtv.ConsoleLog {
	// The secret crosses the 500-character cut in this line: it is masked before the cut.
	line := "log line " + strings.Repeat("a", 475) + " " + secret
	return webtv.ConsoleLog{ClockError: 2 * time.Millisecond, Entries: []webtv.ConsoleEntry{
		{At: base, Level: "log", Source: "console", Text: line},
		{At: base.Add(time.Microsecond), Level: "error", Source: "exception", Text: "Uncaught Error: " + secret},
		{At: base.Add(2 * time.Microsecond), Level: "error", Source: "exception", Text: "place",
			Places: []webtv.Place{{Func: "fn", URL: "https://host/" + secret, Line: 1, Col: 2}}},
		{At: base.Add(3 * time.Microsecond), Level: "error", Source: "browser", Text: "failed request",
			URL: "https://host/" + secret + "?token=" + secret},
	}}
}

func checkConsoleSecret(t *testing.T, tr *TestResult, secret string) {
	t.Helper()
	b, err := json.Marshal(tr)
	if err != nil {
		t.Fatal(err)
	}
	js := string(b)
	if strings.Contains(js, secret) || strings.Contains(js, secret[:8]) {
		t.Fatalf("secret %q (or a part of it) in TestResult JSON", secret)
	}
	ev := lastAttempt(tr).Evidence
	if ev == nil {
		t.Fatal("no evidence")
	}
	var rows []EvidenceRow
	for _, r := range ev.Rows {
		if r.Kind == "console" {
			rows = append(rows, r)
		}
	}
	if len(rows) != 4 {
		t.Fatalf("console rows = %d: %+v", len(rows), rows)
	}
	var line, message, place, request bool
	for _, r := range rows {
		all := r.Text + " " + strings.Join(r.Places, " ")
		if !strings.Contains(all, redact.Replacement) {
			t.Fatalf("row lacks %s: %+v", redact.Replacement, r)
		}
		switch {
		case r.Source == "console" && strings.Contains(r.Text, "log line"):
			line = true
		case r.Source == "exception" && strings.Contains(r.Text, "Uncaught Error"):
			message = true
		case r.Source == "exception" && len(r.Places) > 0 && strings.Contains(strings.Join(r.Places, " "), redact.Replacement):
			place = true
		case r.Source == "browser" && strings.Contains(r.Text, "failed request"):
			request = true
		}
	}
	if !line || !message || !place || !request {
		t.Fatalf("a row is missing (%v %v %v %v): %+v", line, message, place, request, rows)
	}
}

func TestConsoleMasksTheKnownSecrets(t *testing.T) {
	field := node{id: "field", class: "android.widget.EditText", bounds: driver.Bounds{80, 300, 1000, 400}}
	t.Run("secretEnv", func(t *testing.T) {
		const secret = "EnvSecret-A1b2C3d4"
		t.Setenv("FAHIS_TEST_PASSWORD", secret)
		d, op := newConsole(nil)
		d.read = func(context.Context) (webtv.ConsoleLog, error) { return consoleSecretLog(d.lastObserve(), secret), nil }
		op.drv.fakeDriver.scene = staticScene(titleNode, field, goNode)
		steps := "  - id: type\n    fill:\n      target: {selector: {accessibilityId: field}}\n      secret: pw\n" + badTitle
		tr := runOne(t, consoleOptions(op, "off", "all"), writeTest(t, t.TempDir(), "a.fahis.yaml", "secrets:\n  pw: FAHIS_TEST_PASSWORD\n", steps))
		checkConsoleSecret(t, tr, secret)
	})
	t.Run("typed text", func(t *testing.T) {
		const secret = "TypedSecret-A1b2C3d4"
		d, op := newConsole(nil)
		d.read = func(context.Context) (webtv.ConsoleLog, error) { return consoleSecretLog(d.lastObserve(), secret), nil }
		op.drv.fakeDriver.scene = staticScene(titleNode, field, goNode)
		steps := "  - id: type\n    fill:\n      target: {selector: {accessibilityId: field}}\n      text: " + secret + "\n" + badTitle
		tr := runOne(t, consoleOptions(op, "off", "all"), writeTest(t, t.TempDir(), "a.fahis.yaml", "", steps))
		checkConsoleSecret(t, tr, secret)
	})
	t.Run("sensitive element text", func(t *testing.T) {
		const secret = "ElementSecret-A1b2C3d4"
		d, op := newConsole(nil)
		d.read = func(context.Context) (webtv.ConsoleLog, error) { return consoleSecretLog(d.lastObserve(), secret), nil }
		sensitive := node{id: "sensitive", text: secret, bounds: driver.Bounds{80, 400, 1000, 500}}
		op.drv.fakeDriver.scene = staticScene(titleNode, sensitive, goNode)
		o := consoleOptions(op, "off", "all")
		o.Config.Privacy.SensitiveIDs = []string{"sensitive"}
		tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", badTitle))
		checkConsoleSecret(t, tr, secret)
	})
}

func TestConsoleFailedAtIsBeforeTheRead(t *testing.T) {
	var called time.Time
	d, op := newConsole(nil)
	d.read = func(context.Context) (webtv.ConsoleLog, error) {
		called = time.Now()
		time.Sleep(300 * time.Millisecond)
		return webtv.ConsoleLog{ClockError: 2 * time.Millisecond, Entries: []webtv.ConsoleEntry{
			{At: d.lastObserve(), Level: "log", Source: "console", Text: "BEFORE-FAILURE"},
			{At: time.Now(), Level: "log", Source: "console", Text: "DURING-READ"},
		}}, nil
	}
	tr := runOne(t, consoleOptions(op, "off", "all"), writeTest(t, t.TempDir(), "a.fahis.yaml", "", badTitle))
	ev := lastAttempt(tr).Evidence
	if ev == nil || ev.Console == nil || ev.Console.Status != "read" {
		t.Fatalf("evidence = %+v", ev)
	}
	if !ev.FailedAt.Before(called) {
		t.Fatalf("FailedAt = %s, not before ReadConsole was called at %s", ev.FailedAt, called)
	}
	var texts []string
	for _, r := range ev.Rows {
		if r.Kind == "console" {
			texts = append(texts, r.Text)
		}
	}
	if len(texts) != 1 || texts[0] != "BEFORE-FAILURE" {
		t.Fatalf("console rows = %v", texts)
	}
}

func TestConsoleOrderAndClock(t *testing.T) {
	t.Run("order uncertain within the clock error", func(t *testing.T) {
		for _, c := range []struct {
			offset    time.Duration
			uncertain bool
		}{{-time.Millisecond, true}, {-10 * time.Millisecond, false}} {
			d, op := newConsole(nil)
			var keyAt time.Time
			d.fakeDriver.executeHook = func(int, driver.ResolvedAction) (driver.ActionResult, error) {
				time.Sleep(30 * time.Millisecond)
				keyAt = time.Now().UTC()
				return driver.ActionResult{Outcome: driver.OutcomeConfirmed, DispatchedAt: keyAt}, nil
			}
			d.read = func(context.Context) (webtv.ConsoleLog, error) {
				return webtv.ConsoleLog{ClockError: 2 * time.Millisecond, Entries: []webtv.ConsoleEntry{
					{At: keyAt.Add(c.offset), Level: "log", Source: "console", Text: "line"},
				}}, nil
			}
			steps := "  - id: press\n    press_dpad:\n      key: RIGHT\n" + badTitle
			tr := runOne(t, consoleOptions(op, "on", "all"), writeTest(t, t.TempDir(), "a.fahis.yaml", "", steps))
			ev := lastAttempt(tr).Evidence
			if ev == nil || ev.Console == nil || ev.Console.Approximate {
				t.Fatalf("evidence = %+v", ev)
			}
			var row *EvidenceRow
			for i := range ev.Rows {
				if ev.Rows[i].Kind == "console" {
					row = &ev.Rows[i]
				}
			}
			if row == nil {
				t.Fatalf("no console row: %+v", ev.Rows)
			}
			if row.OrderUncertain != c.uncertain {
				t.Fatalf("offset %s: orderUncertain=%v want %v", c.offset, row.OrderUncertain, c.uncertain)
			}
		}
	})
	t.Run("approximate when unmeasured or over 50 ms", func(t *testing.T) {
		for _, c := range []struct {
			err    time.Duration
			approx bool
			ms     int
		}{{0, true, 0}, {2 * time.Millisecond, false, 2}, {60 * time.Millisecond, true, 60}} {
			_, op := newConsole(func(context.Context) (webtv.ConsoleLog, error) {
				return webtv.ConsoleLog{ClockError: c.err}, nil
			})
			tr := runOne(t, consoleOptions(op, "off", "all"), writeTest(t, t.TempDir(), "a.fahis.yaml", "", badTitle))
			ev := lastAttempt(tr).Evidence
			if ev == nil || ev.Console == nil || ev.Console.Status != "read" {
				t.Fatalf("err %s: evidence = %+v", c.err, ev)
			}
			if ev.Console.Approximate != c.approx || ev.Console.ClockErrorMs != c.ms {
				t.Fatalf("err %s: approximate=%v clockErrorMs=%d, want %v %d", c.err, ev.Console.Approximate, ev.Console.ClockErrorMs, c.approx, c.ms)
			}
			b, _ := json.Marshal(ev.Console)
			if c.ms == 0 && strings.Contains(string(b), "clockErrorMs") {
				t.Fatalf("clockErrorMs 0 is in JSON: %s", b)
			}
		}
	})
}

func TestConsoleFailureWindowAndPageRows(t *testing.T) {
	t.Run("lines after the failure", func(t *testing.T) {
		failedAt := time.Unix(10_000, 0).UTC()
		attemptStart := failedAt.Add(-time.Minute)
		log := webtv.ConsoleLog{ClockError: 2 * time.Millisecond, Entries: []webtv.ConsoleEntry{
			{At: failedAt.Add(time.Millisecond), Level: "error", Source: "console", Text: "IN-1MS"},
			{At: failedAt.Add(10 * time.Millisecond), Level: "error", Source: "console", Text: "OUT-10MS"},
		}}
		ev, _ := directConsoleEvidence(t, log, attemptStart, failedAt)
		var rows []EvidenceRow
		for _, r := range ev.Rows {
			if r.Kind == "console" {
				rows = append(rows, r)
			}
		}
		if len(rows) != 1 || rows[0].Text != "IN-1MS" {
			t.Fatalf("console rows = %+v", rows)
		}
		if rows[0].BeforeMs != 0 || rows[0].OrderUncertain {
			t.Fatalf("row = %+v", rows[0])
		}
		if strings.Contains(resultJSON(t, ev), "OUT-10MS") {
			t.Fatal("the line after the window is in the evidence")
		}
	})
	t.Run("page rows and reload", func(t *testing.T) {
		failedAt := time.Unix(20_000, 0).UTC()
		attemptStart := failedAt.Add(-100 * time.Millisecond)
		log := webtv.ConsoleLog{
			ClockError: 2 * time.Millisecond,
			PageStart:  failedAt.Add(-50 * time.Millisecond),
			PageLoaded: failedAt.Add(-40 * time.Millisecond),
			Entries: []webtv.ConsoleEntry{
				{At: failedAt.Add(-60 * time.Millisecond), Level: "log", Source: "console", Text: "page line"},
			},
		}
		ev, _ := directConsoleEvidence(t, log, attemptStart, failedAt)
		if ev.Console == nil || !ev.Console.Reloaded {
			t.Fatalf("console = %+v", ev.Console)
		}
		kinds := map[string]int{}
		for _, r := range ev.Rows {
			kinds[r.Kind]++
		}
		if kinds["page_start"] != 1 || kinds["page_loaded"] != 1 || kinds["console"] != 1 {
			t.Fatalf("rows = %+v", ev.Rows)
		}
	})
	t.Run("page rows before the attempt and after the window", func(t *testing.T) {
		failedAt := time.Unix(30_000, 0).UTC()
		attemptStart := failedAt.Add(-100 * time.Millisecond)
		log := webtv.ConsoleLog{
			ClockError: 2 * time.Millisecond,
			PageStart:  attemptStart.Add(-10 * time.Millisecond),
			PageLoaded: failedAt.Add(10 * time.Millisecond),
		}
		ev, _ := directConsoleEvidence(t, log, attemptStart, failedAt)
		if ev.Console == nil || ev.Console.Reloaded {
			t.Fatalf("console = %+v", ev.Console)
		}
		kinds := map[string]int{}
		for _, r := range ev.Rows {
			kinds[r.Kind]++
		}
		if kinds["page_start"] != 1 || kinds["page_loaded"] != 0 {
			t.Fatalf("rows = %+v", ev.Rows)
		}
	})
}

func resultJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestConsoleTooManyValues(t *testing.T) {
	t.Run("seen values incomplete", func(t *testing.T) {
		scene := make([]node, 0, 5002)
		scene = append(scene, titleNode, goNode)
		for i := 0; i < 5001; i++ {
			scene = append(scene, node{id: "sensitive", text: fmt.Sprintf("sensitive-value-%05d", i), bounds: driver.Bounds{10, 10, 100, 100}})
		}
		_, op := newConsole(func(context.Context) (webtv.ConsoleLog, error) {
			return webtv.ConsoleLog{ClockError: 2 * time.Millisecond, Entries: []webtv.ConsoleEntry{
				{At: time.Now(), Level: "error", Source: "console", Text: "MUST-NOT-SHOW"},
			}}, nil
		})
		op.drv.fakeDriver.scene = staticScene(scene...)
		o := consoleOptions(op, "off", "all")
		o.Config.Privacy.SensitiveIDs = []string{"sensitive"}
		tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", badTitle))
		ev := lastAttempt(tr).Evidence
		if ev == nil || ev.Console == nil || ev.Console.Status != "failed" || ev.Console.Reason != "too_many_values" {
			t.Fatalf("evidence = %+v", ev)
		}
		if ev.Counts.ConsoleLines != 0 || ev.Counts.PageErrors != 0 || ev.Cut != nil {
			t.Fatalf("counts = %+v cut=%+v", ev.Counts, ev.Cut)
		}
		for _, r := range ev.Rows {
			if r.Kind == "console" || r.Kind == "page_start" || r.Kind == "page_loaded" {
				t.Fatalf("unexpected row: %+v", r)
			}
		}
		if strings.Contains(resultJSON(t, tr), "MUST-NOT-SHOW") {
			t.Fatal("console text is in the JSON")
		}
	})
	t.Run("masker refuses too many values", func(t *testing.T) {
		scene := make([]node, 0, 2502)
		scene = append(scene, titleNode, goNode)
		for i := 0; i < 2500; i++ {
			scene = append(scene, node{id: "sensitive", text: fmt.Sprintf("v%04d é/+?=&%% x", i), bounds: driver.Bounds{10, 10, 100, 100}})
		}
		_, op := newConsole(func(context.Context) (webtv.ConsoleLog, error) {
			return webtv.ConsoleLog{ClockError: 2 * time.Millisecond, Entries: []webtv.ConsoleEntry{
				{At: time.Now(), Level: "error", Source: "console", Text: "MUST-NOT-SHOW"},
			}}, nil
		})
		op.drv.fakeDriver.scene = staticScene(scene...)
		o := consoleOptions(op, "off", "all")
		o.Config.Privacy.SensitiveIDs = []string{"sensitive"}
		tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", badTitle))
		ev := lastAttempt(tr).Evidence
		if ev == nil || ev.Console == nil || ev.Console.Status != "failed" || ev.Console.Reason != "too_many_values" {
			t.Fatalf("evidence = %+v", ev)
		}
		if strings.Contains(resultJSON(t, tr), "MUST-NOT-SHOW") {
			t.Fatal("console text is in the JSON")
		}
	})
}

func TestConsoleKeysOffBothOffAndOtherTargets(t *testing.T) {
	t.Run("keys off console on", func(t *testing.T) {
		d, op := newConsole(func(context.Context) (webtv.ConsoleLog, error) {
			return webtv.ConsoleLog{ClockError: 2 * time.Millisecond, Entries: []webtv.ConsoleEntry{
				{At: time.Now(), Level: "log", Source: "console", Text: "line"},
			}}, nil
		})
		steps := "  - id: press\n    press_dpad:\n      key: RIGHT\n" + badTitle
		tr := runOne(t, consoleOptions(op, "off", "all"), writeTest(t, t.TempDir(), "a.fahis.yaml", "", steps))
		ev := lastAttempt(tr).Evidence
		if ev == nil || ev.Keys != "off" || ev.Counts.Keys != 0 || ev.Counts.NotConfirmed != 0 {
			t.Fatalf("evidence = %+v", ev)
		}
		if d.callCount() != 1 || ev.Console == nil || ev.Console.Status != "read" {
			t.Fatalf("console = %+v calls=%d", ev.Console, d.callCount())
		}
		for _, r := range ev.Rows {
			if r.Kind == "key" || r.Kind == "text" || r.Kind == "measure" {
				t.Fatalf("action row with keys off: %+v", r)
			}
		}
		var stepRows int
		for _, r := range ev.Rows {
			if r.Kind == "step" {
				stepRows++
			}
		}
		if stepRows != 2 {
			t.Fatalf("step rows = %d: %+v", stepRows, ev.Rows)
		}
	})
	t.Run("keys off on a worker target", func(t *testing.T) {
		fo := &fakeOpener{newDrv: func(int) *fakeDriver {
			return &fakeDriver{scene: staticScene(titleNode, goNode)}
		}}
		o := testOptions(workerLike{fo})
		o.Config.Privacy.FailureKeys = "off"
		o.Config.Privacy.FailureConsole = "all"
		steps := "  - id: press\n    press_dpad:\n      key: RIGHT\n" + badTitle
		tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", steps))
		ev := lastAttempt(tr).Evidence
		if ev == nil || ev.Keys != "off" {
			t.Fatalf("evidence = %+v", ev)
		}
		if ev.Console == nil || ev.Console.Status != "unsupported" {
			t.Fatalf("console = %+v", ev.Console)
		}
	})
	t.Run("both off", func(t *testing.T) {
		d, op := newConsole(nil)
		tr := runOne(t, consoleOptions(op, "off", "off"), writeTest(t, t.TempDir(), "a.fahis.yaml", "", badTitle))
		requireNoEvidence(t, tr)
		if d.callCount() != 0 {
			t.Fatalf("ReadConsole called %d times", d.callCount())
		}
	})
	t.Run("android target with the setting on", func(t *testing.T) {
		o := testOptions(newOpener(staticScene(node{id: "title", text: "Other", bounds: titleNode.bounds}, goNode)))
		o.Config.Privacy.FailureKeys = "on"
		p := writeTest(t, t.TempDir(), "a.fahis.yaml", "", "  - id: press\n    press_dpad:\n      key: RIGHT\n"+badTitle+stopApp)
		off := runOne(t, o, p)
		o.Config.Privacy.FailureConsole = "all"
		on := runOne(t, o, p)
		evOff := lastAttempt(off).Evidence
		evOn := lastAttempt(on).Evidence
		if evOff == nil || evOff.Console != nil {
			t.Fatalf("off console = %+v", evOff)
		}
		if evOn == nil || evOn.Console == nil || evOn.Console.Status != "unsupported" || evOn.Console.Mode != "all" {
			t.Fatalf("on console = %+v", evOn)
		}
		if resultShape(off) != resultShape(on) {
			t.Fatalf("run changed:\noff: %s\non:  %s", resultShape(off), resultShape(on))
		}
	})
}

// An error's description is masked before the driver parts its message from its stack.
func TestConsoleKnownValueAcrossAStack(t *testing.T) {
	const secret = "SensitivePhrase\n    at privateFn (https://h.test/private.js:1:2)"
	d := &consoleDriver{fakeDriver: &fakeDriver{}}
	failedAt := time.Unix(10_000, 0).UTC()
	d.read = func(context.Context) (webtv.ConsoleLog, error) {
		return webtv.ConsoleLog{ClockError: time.Millisecond, Entries: []webtv.ConsoleEntry{{
			At: failedAt.Add(-time.Second), Level: "error", Source: "console", Text: "Error: SensitivePhrase",
			Places: []webtv.Place{{Func: "privateFn", URL: "https://h.test/private.js", Line: 1, Col: 2}},
			Render: func(known func(string) (string, bool)) (string, []webtv.Place, bool) {
				all, _ := known("Error: " + secret)
				message, _, _ := strings.Cut(all, "\n")
				return message + " someone@exam", []webtv.Place{{URL: "https://h.test/b.js", Line: 5, Col: 6}}, true
			},
		}}}, nil
	}
	sess := session.New("direct", d, target.RedactPolicy(config.Privacy{}), 0)
	defer sess.Close(context.Background())
	e := &executor{
		r:  &runCtx{o: Options{Config: config.Config{Privacy: config.Privacy{FailureConsole: "all"}}}, secrets: []string{secret}},
		tl: &timeline{keys: "off", attemptStart: failedAt.Add(-time.Minute)},
	}
	res := e.readConsole(t.Context(), &target.Opened{Session: sess, TargetMode: target.TizenModeDevTools}, failedAt)
	if len(res.rows) != 1 || res.rows[0].Text != "Error: [REDACTED] " || !res.rows[0].Shortened || strings.Join(res.rows[0].Places, " ") != "https://h.test/b.js:5:6" {
		t.Fatalf("rows = %+v", res.rows)
	}
}

// A run that is cancelled while the console is read does not wait for the read's own limit.
func TestConsoleReadEndsWithTheRun(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var ended error
	d := &consoleDriver{fakeDriver: &fakeDriver{}, read: func(ctx context.Context) (webtv.ConsoleLog, error) {
		cancel()
		<-ctx.Done()
		ended = ctx.Err()
		return webtv.ConsoleLog{}, ctx.Err()
	}}
	sess := session.New("direct", d, target.RedactPolicy(config.Privacy{}), 0)
	defer sess.Close(context.Background())
	e := &executor{r: &runCtx{o: Options{Config: config.Config{Privacy: config.Privacy{FailureConsole: "all"}}}}, tl: &timeline{keys: "off"}}
	res := e.readConsole(ctx, &target.Opened{Session: sess, TargetMode: target.TizenModeDevTools}, time.Now())
	if !errors.Is(ended, context.Canceled) || res.ev == nil || res.ev.Status != "failed" || len(res.rows) != 0 {
		t.Fatalf("the read ended with %v, evidence %+v", ended, res.ev)
	}
}

func consoleRowsOf(ev *Evidence) []EvidenceRow {
	var rows []EvidenceRow
	for _, r := range ev.Rows {
		if r.Kind == "console" {
			rows = append(rows, r)
		}
	}
	return rows
}

// repeatLog makes a log whose lines stand at base+i ms; the failure is at base+len+100 ms.
type repeatLines struct {
	base    time.Time
	entries []webtv.ConsoleEntry
}

func (l *repeatLines) add(level, text string) {
	l.entries = append(l.entries, webtv.ConsoleEntry{
		At: l.base.Add(time.Duration(len(l.entries)) * time.Millisecond), Level: level, Source: "console", Text: text,
	})
}

func (l *repeatLines) read(t *testing.T, secrets []string, keyRows []EvidenceRow) *Evidence {
	t.Helper()
	failedAt := l.base.Add(time.Duration(len(l.entries)+100) * time.Millisecond)
	log := webtv.ConsoleLog{Entries: l.entries, ClockError: 2 * time.Millisecond}
	ev, _ := directConsoleEvidenceWith(t, log, secrets, keyRows, l.base.Add(-time.Hour), failedAt)
	return ev
}

func newRepeatLines() *repeatLines {
	return &repeatLines{base: time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)}
}

func TestConsoleRepeatedLinesAreOneRow(t *testing.T) {
	t.Run("118 equal lines among 2 others", func(t *testing.T) {
		l := newRepeatLines()
		l.add("log", "before")
		for i := 0; i < 118; i++ {
			l.add("error", "same")
		}
		l.add("log", "after")
		ev := l.read(t, nil, nil)
		rows := consoleRowsOf(ev)
		if len(rows) != 3 || ev.Counts.ConsoleLines != 120 || ev.Cut != nil {
			t.Fatalf("rows=%d counts=%+v cut=%+v", len(rows), ev.Counts, ev.Cut)
		}
		r := rows[1]
		failed := l.base.Add(220 * time.Millisecond)
		if r.Text != "same" || r.Count != 118 || !r.At.Equal(l.base.Add(time.Millisecond)) ||
			r.LastAt == nil || !r.LastAt.Equal(l.base.Add(118*time.Millisecond)) ||
			r.LastBeforeMs == nil || *r.LastBeforeMs != failed.Sub(l.base.Add(118*time.Millisecond)).Milliseconds() {
			t.Fatalf("row = %+v", r)
		}
		if rows[0].Count != 0 || rows[0].LastAt != nil || rows[0].LastBeforeMs != nil {
			t.Fatalf("single row = %+v", rows[0])
		}
	})
	t.Run("5 different lines in turn, 30 rounds", func(t *testing.T) {
		l := newRepeatLines()
		single := 0
		for round := 0; round < 30; round++ {
			for k := 0; k < 5; k++ {
				l.add("log", fmt.Sprintf("loop-%d", k))
			}
			n := 2
			if round >= 24 {
				n = 1
			}
			for j := 0; j < n; j++ {
				l.add("log", fmt.Sprintf("single-%02d", single))
				single++
			}
		}
		ev := l.read(t, nil, nil)
		rows := consoleRowsOf(ev)
		if single != 54 || len(rows) != 59 || ev.Cut != nil {
			t.Fatalf("single=%d rows=%d cut=%+v", single, len(rows), ev.Cut)
		}
		for _, r := range rows {
			if strings.HasPrefix(r.Text, "loop-") != (r.Count == 30) || (r.Count == 0 && !strings.HasPrefix(r.Text, "single-")) {
				t.Fatalf("row = %+v", r)
			}
		}
	})
	t.Run("a different part is its own row", func(t *testing.T) {
		exact := strings.Repeat("word ", 100) // 500 characters
		long := exact + "more"
		cases := map[string][2]webtv.ConsoleEntry{
			"level":     {{Level: "log", Source: "console", Text: "x"}, {Level: "warning", Source: "console", Text: "x"}},
			"source":    {{Level: "error", Source: "console", Text: "x"}, {Level: "error", Source: "exception", Text: "x"}},
			"text":      {{Level: "log", Source: "console", Text: "x"}, {Level: "log", Source: "console", Text: "y"}},
			"place":     {{Level: "error", Source: "exception", Text: "x", Places: []webtv.Place{{Func: "f", URL: "https://h/a.js", Line: 1, Col: 2}}}, {Level: "error", Source: "exception", Text: "x", Places: []webtv.Place{{Func: "f", URL: "https://h/a.js", Line: 1, Col: 3}}}},
			"shortened": {{Level: "log", Source: "console", Text: exact}, {Level: "log", Source: "console", Text: long}},
		}
		for name, pair := range cases {
			t.Run(name, func(t *testing.T) {
				l := newRepeatLines()
				for _, e := range pair {
					l.add(e.Level, e.Text)
					l.entries[len(l.entries)-1].Source = e.Source
					l.entries[len(l.entries)-1].Places = e.Places
				}
				ev := l.read(t, nil, nil)
				if rows := consoleRowsOf(ev); len(rows) != 2 {
					t.Fatalf("rows = %+v", rows)
				}
			})
		}
		t.Run("the same, twice, is one", func(t *testing.T) {
			l := newRepeatLines()
			l.add("log", long)
			l.add("log", long)
			if rows := consoleRowsOf(l.read(t, nil, nil)); len(rows) != 1 || rows[0].Count != 2 || !rows[0].Shortened {
				t.Fatalf("rows = %+v", rows)
			}
		})
	})
	t.Run("lines that differ only in a known secret look alike", func(t *testing.T) {
		secrets := []string{"alphasecret99", "betasecret77"}
		l := newRepeatLines()
		l.add("log", "token alphasecret99 failed at https://host/p?a=1")
		l.add("log", "token betasecret77 failed at https://host/p?a=2")
		ev := l.read(t, secrets, nil)
		rows := consoleRowsOf(ev)
		if len(rows) != 1 || rows[0].Count != 2 {
			t.Fatalf("rows = %+v", rows)
		}
		same := newRepeatLines()
		same.add("log", "token betasecret77 failed at https://host/p?a=2")
		same.add("log", "token betasecret77 failed at https://host/p?a=2")
		if a, b := resultJSON(t, ev), resultJSON(t, same.read(t, secrets, nil)); a != b {
			t.Fatalf("differs from two equal lines:\n%s\n%s", a, b)
		}
	})
	t.Run("two addresses that differ only in the query", func(t *testing.T) {
		l := newRepeatLines()
		l.add("error", "failed https://host/api?id=1")
		l.add("error", "failed https://host/api?id=2")
		ev := l.read(t, nil, nil)
		rows := consoleRowsOf(ev)
		if len(rows) != 1 || rows[0].Count != 2 {
			t.Fatalf("rows = %+v", rows)
		}
		same := newRepeatLines()
		same.add("error", "failed https://host/api?id=2")
		same.add("error", "failed https://host/api?id=2")
		if a, b := resultJSON(t, ev), resultJSON(t, same.read(t, nil, nil)); a != b {
			t.Fatalf("differs from two equal lines:\n%s\n%s", a, b)
		}
	})
	t.Run("short secrets inside a word", func(t *testing.T) {
		l := newRepeatLines()
		l.add("log", "id42x")
		l.add("log", "id77x")
		ev := l.read(t, []string{"42", "77"}, nil)
		rows := consoleRowsOf(ev)
		if len(rows) != 1 || rows[0].Count != 2 {
			t.Fatalf("rows = %+v", rows)
		}
		same := newRepeatLines()
		same.add("log", "id77x")
		same.add("log", "id77x")
		if a, b := resultJSON(t, ev), resultJSON(t, same.read(t, []string{"42", "77"}, nil)); a != b {
			t.Fatalf("differs from two equal lines:\n%s\n%s", a, b)
		}
		if rows := consoleRowsOf(l.read(t, nil, nil)); len(rows) != 2 {
			t.Fatalf("without the secrets: rows = %+v", rows)
		}
	})
	t.Run("the oldest line repeated as the newest is kept at its first time", func(t *testing.T) {
		l := newRepeatLines()
		for i := 0; i < 150; i++ {
			l.add("log", fmt.Sprintf("line-%03d", i))
		}
		l.add("log", "line-000")
		ev := l.read(t, nil, nil)
		rows := consoleRowsOf(ev)
		if len(rows) != 100 || ev.Cut == nil || ev.Cut.ConsoleLines != 50 {
			t.Fatalf("rows=%d cut=%+v", len(rows), ev.Cut)
		}
		r := rows[0]
		if r.Text != "line-000" || r.Count != 2 || !r.At.Equal(l.base) || r.LastAt == nil || !r.LastAt.Equal(l.base.Add(150*time.Millisecond)) {
			t.Fatalf("first row = %+v", r)
		}
		if rows[1].Text != "line-051" {
			t.Fatalf("second row = %+v", rows[1])
		}
	})
	t.Run("old errors after the newest 100", func(t *testing.T) {
		l := newRepeatLines()
		for i := 0; i < 130; i++ {
			l.add("error", fmt.Sprintf("bad-%03d", i))
		}
		for i := 0; i < 100; i++ {
			l.add("log", fmt.Sprintf("ok-%03d", i))
		}
		ev := l.read(t, nil, nil)
		rows := consoleRowsOf(ev)
		var logs, errs []string
		for _, r := range rows {
			if r.Level == "error" {
				errs = append(errs, r.Text)
			} else {
				logs = append(logs, r.Text)
			}
		}
		if len(logs) != 100 || len(errs) != 20 || errs[0] != "bad-110" || errs[19] != "bad-129" {
			t.Fatalf("logs=%d errors=%v", len(logs), errs)
		}
	})
	t.Run("order uncertain by the last line", func(t *testing.T) {
		key := time.Date(2026, 12, 28, 10, 0, 1, 0, time.UTC)
		keyRows := []EvidenceRow{{Kind: "key", At: key, Key: "RIGHT"}}
		for _, c := range []struct {
			name        string
			first, mid  time.Duration
			last        time.Duration
			uncertain   bool
			withMiddles bool
		}{
			{"only the last", -100 * time.Millisecond, 0, time.Millisecond, true, false},
			{"neither, one in the middle", -100 * time.Millisecond, 0, 100 * time.Millisecond, false, true},
		} {
			t.Run(c.name, func(t *testing.T) {
				l := &repeatLines{base: key}
				at := func(d time.Duration) {
					l.entries = append(l.entries, webtv.ConsoleEntry{At: key.Add(d), Level: "log", Source: "console", Text: "same"})
				}
				at(c.first)
				if c.withMiddles {
					at(c.mid)
				}
				at(c.last)
				failedAt := key.Add(time.Second)
				log := webtv.ConsoleLog{Entries: l.entries, ClockError: 2 * time.Millisecond}
				ev, _ := directConsoleEvidenceWith(t, log, nil, keyRows, key.Add(-time.Hour), failedAt)
				rows := consoleRowsOf(ev)
				if len(rows) != 1 || rows[0].Count < 2 || rows[0].OrderUncertain != c.uncertain {
					t.Fatalf("rows = %+v", rows)
				}
			})
		}
	})
	t.Run("lines of one time keep the order of the browser", func(t *testing.T) {
		l := newRepeatLines()
		for i := 0; i < 10; i++ {
			l.add("log", fmt.Sprintf("w-%d", 9-i))
			l.entries[i].At = l.base
		}
		for i, r := range consoleRowsOf(l.read(t, nil, nil)) {
			if r.Text != fmt.Sprintf("w-%d", 9-i) {
				t.Fatalf("row %d = %+v", i, r)
			}
		}
	})
	t.Run("no time to mask", func(t *testing.T) {
		old := consoleWorkWithin
		consoleWorkWithin = 0
		t.Cleanup(func() { consoleWorkWithin = old })
		l := newRepeatLines()
		for i := 0; i < 120; i++ {
			level := "log"
			if i%10 == 0 {
				level = "error"
			}
			l.add(level, fmt.Sprintf("line-%03d", i))
		}
		ev := l.read(t, nil, nil)
		if len(consoleRowsOf(ev)) != 0 || ev.Cut == nil || ev.Cut.ConsoleLines != 120 || ev.Console == nil || !ev.Console.Incomplete ||
			ev.Counts.ConsoleLines != 120 || ev.Counts.PageErrors != 12 {
			t.Fatalf("evidence = %+v cut=%+v console=%+v", ev, ev.Cut, ev.Console)
		}
	})
	t.Run("a log without repeats has no new field", func(t *testing.T) {
		l := newRepeatLines()
		for i := 0; i < 5; i++ {
			l.add("log", fmt.Sprintf("line-%d", i))
		}
		b := resultJSON(t, l.read(t, nil, nil))
		for _, f := range []string{`"count"`, `"lastAt"`, `"lastBeforeFailureMs"`, `"incomplete"`} {
			if strings.Contains(b, f) {
				t.Fatalf("%s in %s", f, b)
			}
		}
	})
}

// How long it takes is only logged: a clock would make the test depend on the machine. That the limit stops the work is
// proven without one, in "no time to mask" and TestQAJoinedTimeOverInTheMiddle.
func TestConsoleManyLinesAndPrivateValues(t *testing.T) {
	var values []string
	const letters = "abcdefghijklmnopqrstuvwxyz0123456789"
	for i := 0; i < 2000; i++ {
		b := make([]byte, 12)
		x := uint64(i)*2654435761 + 12345
		for j := range b {
			x = x*6364136223846793005 + 1442695040888963407
			b[j] = letters[(x>>33)%uint64(len(letters))]
		}
		values = append(values, string(b))
	}
	l := newRepeatLines()
	for i := 0; i < 1000; i++ {
		var line strings.Builder
		for line.Len() < 5000 {
			fmt.Fprintf(&line, "line %d value %s and more filler text here; ", i, values[(i*7+line.Len())%len(values)])
		}
		l.add("log", line.String())
	}
	began := time.Now()
	ev := l.read(t, values, nil)
	took := time.Since(began)
	rows := consoleRowsOf(ev)
	t.Logf("took %v (limit %v): %d rows, %d of 1000 lines cut, incomplete=%v", took, consoleWorkWithin, len(rows), ev.Cut.ConsoleLines, ev.Console.Incomplete)
	b := resultJSON(t, rows)
	for _, v := range values {
		if strings.Contains(b, v) {
			t.Fatalf("private value %q in the rows", v)
		}
	}
}
