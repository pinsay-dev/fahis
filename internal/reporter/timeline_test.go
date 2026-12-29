package reporter

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/i18n"
	"github.com/pinsay-dev/fahis/internal/runner"
)

var tlFailedAt = time.Date(2026, 12, 24, 15, 4, 6, 204000000, time.UTC)

func tlRow(kind string, beforeMs int, fill func(*runner.EvidenceRow)) runner.EvidenceRow {
	r := runner.EvidenceRow{Kind: kind, At: tlFailedAt.Add(-time.Duration(beforeMs) * time.Millisecond), BeforeMs: int64(beforeMs)}
	if fill != nil {
		fill(&r)
	}
	return r
}

func tlBool(v bool) *bool { return &v }

func tlMs(v int64) *int64 { return &v }

func tlBrowserEvidence() *runner.Evidence {
	return &runner.Evidence{
		StepID: "s4", FailedAt: tlFailedAt, Keys: "on",
		Counts: runner.EvidenceCounts{Keys: 4, NotConfirmed: 1},
		Rows: []runner.EvidenceRow{
			tlRow("step", 2404, func(r *runner.EvidenceRow) { r.Step, r.Op = "s1", "press_dpad" }),
			tlRow("key", 2304, func(r *runner.EvidenceRow) {
				r.Step, r.Key, r.Repeat, r.Confirmed, r.ReplyMs = "s1", "RIGHT", 3, tlBool(true), tlMs(12)
			}),
			tlRow("text", 1704, func(r *runner.EvidenceRow) {
				r.Step, r.Op, r.Confirmed, r.ReplyMs = "s2", "fill", tlBool(true), tlMs(7)
			}),
			tlRow("text", 1504, func(r *runner.EvidenceRow) {
				r.Step, r.Op, r.Confirmed, r.ReplyMs = "s2b", "erase_text", tlBool(true), tlMs(0)
			}),
			tlRow("key", 1204, func(r *runner.EvidenceRow) {
				r.Step, r.Key, r.Confirmed, r.ReplyMs = "s3", "SELECT", tlBool(true), tlMs(5)
			}),
			tlRow("key", 904, func(r *runner.EvidenceRow) {
				r.Step, r.Key, r.Confirmed = "s3", "LEFT", tlBool(false)
			}),
			tlRow("measure", 704, func(r *runner.EvidenceRow) {
				r.Step, r.Keys, r.Presses = "speed", []string{"RIGHT", "SELECT"}, 10
			}),
			tlRow("measure", 504, func(r *runner.EvidenceRow) {
				r.Step, r.Keys = "speed2", []string{"UP"}
			}),
			tlRow("step", 204, func(r *runner.EvidenceRow) { r.Step, r.Op = "s4", "assert" }),
		},
	}
}

func tlBrowserTest() runner.TestResult {
	tr := test("tests/tv.fahis.yaml", "tv", runner.Failed,
		attempt(1, runner.Failed, "ASSERTION_FAILED", step("s1", "press_dpad", runner.StepPassed), failedStep("s4", "ASSERTION_FAILED", "title is not visible")))
	tr.Device = &runner.Device{Serial: "http://127.0.0.1:9222", Mode: "devtools", Engine: "Chrome/159"}
	tr.Attempts[0].Evidence = tlBrowserEvidence()
	return tr
}

func tlAndroidTest() runner.TestResult {
	tr := test("tests/phone.fahis.yaml", "phone", runner.Failed,
		attempt(1, runner.Failed, "ASSERTION_FAILED", failedStep("s4", "ASSERTION_FAILED", "title is not visible")))
	tr.Attempts[0].Evidence = tlBrowserEvidence()
	return tr
}

func tlWorkerTest() runner.TestResult {
	ev := &runner.Evidence{
		StepID: "s3", FailedAt: tlFailedAt, Keys: "unavailable",
		Rows: []runner.EvidenceRow{
			tlRow("step", 1504, func(r *runner.EvidenceRow) { r.Step, r.Op = "s2", "assert" }),
			tlRow("step", 204, func(r *runner.EvidenceRow) { r.Step, r.Op = "s3", "assert" }),
		},
	}
	tr := test("tests/worker.fahis.yaml", "worker", runner.Failed,
		attempt(1, runner.Failed, "ASSERTION_FAILED", failedStep("s3", "ASSERTION_FAILED", "title is not visible")))
	tr.Device = nil
	tr.Attempts[0].Evidence = ev
	return tr
}

func tlNoneTest() runner.TestResult {
	ev := &runner.Evidence{
		StepID: "s3", FailedAt: tlFailedAt, Keys: "on",
		Rows: []runner.EvidenceRow{
			tlRow("step", 1504, func(r *runner.EvidenceRow) { r.Step, r.Op = "s2", "assert" }),
			tlRow("step", 204, func(r *runner.EvidenceRow) { r.Step, r.Op = "s3", "assert" }),
		},
	}
	tr := test("tests/none.fahis.yaml", "none", runner.Failed,
		attempt(1, runner.Failed, "ASSERTION_FAILED", failedStep("s3", "ASSERTION_FAILED", "title is not visible")))
	tr.Attempts[0].Evidence = ev
	return tr
}

func tlCutTest() runner.TestResult {
	var rows []runner.EvidenceRow
	for i := 0; i < 11; i++ {
		id := fmt.Sprintf("s%d", i+1)
		rows = append(rows, tlRow("key", 3000-i*200, func(r *runner.EvidenceRow) {
			r.Step, r.Key, r.Confirmed, r.ReplyMs = id, "RIGHT", tlBool(true), tlMs(3)
		}))
	}
	rows = append(rows, tlRow("step", 204, func(r *runner.EvidenceRow) { r.Step, r.Op = "check", "assert" }))
	ev := &runner.Evidence{
		StepID: "check", FailedAt: tlFailedAt, Keys: "on",
		Counts: runner.EvidenceCounts{Keys: 250, NotConfirmed: 3},
		Cut:    &runner.EvidenceCut{KeyRows: 50, StepRows: 2},
		Rows:   rows,
	}
	tr := test("tests/cut.fahis.yaml", "cut", runner.Failed,
		attempt(1, runner.Failed, "ASSERTION_FAILED", failedStep("check", "ASSERTION_FAILED", "title is not visible")))
	tr.Attempts[0].Evidence = ev
	return tr
}

func tlFlakyTest() runner.TestResult {
	tr := test("tests/search.fahis.yaml", "search", runner.Flaky,
		attempt(1, runner.Failed, "ASSERTION_FAILED", failedStep("a1", "ASSERTION_FAILED", "the element changed")),
		attempt(2, runner.Passed, "", step("a1", "assert", runner.StepPassed)))
	tr.Attempts[0].Evidence = &runner.Evidence{
		StepID: "a1", FailedAt: tlFailedAt, Keys: "on", Counts: runner.EvidenceCounts{Keys: 1},
		Rows: []runner.EvidenceRow{
			tlRow("step", 500, func(r *runner.EvidenceRow) { r.Step, r.Op = "a1", "assert" }),
			tlRow("key", 300, func(r *runner.EvidenceRow) {
				r.Step, r.Key, r.Confirmed, r.ReplyMs = "s1", "SELECT", tlBool(true), tlMs(5)
			}),
		},
	}
	return tr
}

func tlExpectedTest() runner.TestResult {
	tr := test("tests/expect.fahis.yaml", "expectfail", runner.Passed,
		attempt(1, runner.Passed, "", failedStep("bad", "ASSERTION_FAILED", "title is not visible")))
	tr.Expectation = &runner.Expectation{Result: "failed", Step: "bad", Matched: true,
		ActualStep: "bad", ActualCode: "ASSERTION_FAILED", ActualMessage: "title is not visible"}
	tr.Attempts[0].Evidence = &runner.Evidence{
		StepID: "bad", FailedAt: tlFailedAt, Keys: "on", Counts: runner.EvidenceCounts{Keys: 1},
		Rows: []runner.EvidenceRow{
			tlRow("step", 500, func(r *runner.EvidenceRow) { r.Step, r.Op = "bad", "assert" }),
			tlRow("key", 300, func(r *runner.EvidenceRow) {
				r.Step, r.Key, r.Confirmed, r.ReplyMs = "s1", "RIGHT", tlBool(true), tlMs(4)
			}),
		},
	}
	return tr
}

func tlConsoleTest(name string, ev *runner.Evidence) runner.TestResult {
	tr := test("tests/"+name+".fahis.yaml", name, runner.Failed,
		attempt(1, runner.Failed, "ASSERTION_FAILED", failedStep("s4", "ASSERTION_FAILED", "title is not visible")))
	tr.Device = &runner.Device{Serial: "http://127.0.0.1:9222", Mode: "devtools", Engine: "Chrome/159"}
	tr.Attempts[0].Evidence = ev
	return tr
}

func tlAllConsoleEvidence() *runner.Evidence {
	return &runner.Evidence{
		StepID: "s4", FailedAt: tlFailedAt, Keys: "on",
		Counts:  runner.EvidenceCounts{Keys: 8, NotConfirmed: 1, PageErrors: 3, ConsoleLines: 10},
		Console: &runner.ConsoleEvidence{Status: "read", Mode: "all", ClockErrorMs: 2},
		Rows: []runner.EvidenceRow{
			tlRow("console", 1500, func(r *runner.EvidenceRow) {
				r.Source, r.Level, r.Text = "console", "error", "Boom"
				r.Places = []string{"main (main.js:12:3)"}
			}),
			tlRow("console", 1400, func(r *runner.EvidenceRow) { r.Source, r.Level, r.Text = "console", "warning", "careful" }),
			tlRow("console", 1300, func(r *runner.EvidenceRow) { r.Source, r.Level, r.Text = "console", "info", "info line" }),
			tlRow("console", 1200, func(r *runner.EvidenceRow) {
				r.Source, r.Level, r.Text, r.Shortened = "console", "log", "log line", true
			}),
			tlRow("console", 1100, func(r *runner.EvidenceRow) { r.Source, r.Level, r.Text = "console", "debug", "debug line" }),
			tlRow("console", 1000, func(r *runner.EvidenceRow) { r.Source, r.Level, r.Text = "console", "trace", "unknown level" }),
			tlRow("console", 900, func(r *runner.EvidenceRow) {
				r.Source, r.Level, r.Text = "exception", "error", "Uncaught TypeError: x is undefined"
				r.Places = []string{"run (page.js:4:9)"}
			}),
			tlRow("console", 800, func(r *runner.EvidenceRow) {
				r.Source, r.Level, r.Text = "rejection", "error", "Unhandled rejection: nope"
			}),
			tlRow("console", 700, func(r *runner.EvidenceRow) {
				r.Source, r.Level, r.Text = "browser", "warning", "Resource blocked"
			}),
			tlRow("console", 600, func(r *runner.EvidenceRow) { r.Source, r.Level, r.Text = "network", "debug", "unknown source" }),
		},
	}
}

func tlConsoleCutEvidence() *runner.Evidence {
	return &runner.Evidence{
		StepID: "s4", FailedAt: tlFailedAt, Keys: "on",
		Counts:  runner.EvidenceCounts{Keys: 2, PageErrors: 2, ConsoleLines: 342},
		Cut:     &runner.EvidenceCut{KeyRows: 3, StepRows: 2, ConsoleLines: 340, EarlierLines: 12, EarlierErrors: 2, TooLong: 1},
		Console: &runner.ConsoleEvidence{Status: "read", Mode: "all", ClockErrorMs: 2, BrowserFull: true},
		Rows: []runner.EvidenceRow{
			tlRow("console", 800, func(r *runner.EvidenceRow) { r.Source, r.Level, r.Text = "console", "error", "kept error" }),
			tlRow("console", 600, func(r *runner.EvidenceRow) { r.Source, r.Level, r.Text = "console", "log", "kept log" }),
		},
	}
}

func tlConsoleReloadEvidence() *runner.Evidence {
	return &runner.Evidence{
		StepID: "s4", FailedAt: tlFailedAt, Keys: "on",
		Counts:  runner.EvidenceCounts{Keys: 1, PageErrors: 1, ConsoleLines: 1},
		Console: &runner.ConsoleEvidence{Status: "read", Mode: "all", ClockErrorMs: 1, Reloaded: true},
		Rows: []runner.EvidenceRow{
			tlRow("page_start", 2500, nil),
			tlRow("page_loaded", 400, nil),
			tlRow("console", 300, func(r *runner.EvidenceRow) { r.Source, r.Level, r.Text = "console", "error", "after reload" }),
		},
	}
}

func tlConsoleUncertainEvidence() *runner.Evidence {
	return &runner.Evidence{
		StepID: "s4", FailedAt: tlFailedAt, Keys: "on",
		Counts:  runner.EvidenceCounts{Keys: 1, PageErrors: 1, ConsoleLines: 1},
		Console: &runner.ConsoleEvidence{Status: "read", Mode: "all", ClockErrorMs: 2},
		Rows: []runner.EvidenceRow{
			tlRow("key", 1200, func(r *runner.EvidenceRow) {
				r.Step, r.Key, r.Confirmed, r.ReplyMs, r.OrderUncertain = "s3", "LEFT", tlBool(true), tlMs(5), true
			}),
			tlRow("console", 300, func(r *runner.EvidenceRow) {
				r.Source, r.Level, r.Text, r.Shortened, r.OrderUncertain = "console", "error", "late line", true, true
			}),
		},
	}
}

func tlConsoleApproxEvidence() *runner.Evidence {
	return &runner.Evidence{
		StepID: "s4", FailedAt: tlFailedAt, Keys: "on",
		Counts:  runner.EvidenceCounts{Keys: 2, PageErrors: 1, ConsoleLines: 1},
		Console: &runner.ConsoleEvidence{Status: "read", Mode: "all", Approximate: true},
		Rows: []runner.EvidenceRow{
			tlRow("page_start", 1000, func(r *runner.EvidenceRow) { r.OrderUncertain = true }),
			tlRow("page_loaded", 500, func(r *runner.EvidenceRow) { r.OrderUncertain = true }),
			tlRow("console", 300, func(r *runner.EvidenceRow) {
				r.Source, r.Level, r.Text, r.OrderUncertain = "console", "error", "approx line", true
			}),
		},
	}
}

func tlConsoleKeysOffEvidence() *runner.Evidence {
	return &runner.Evidence{
		StepID: "s4", FailedAt: tlFailedAt, Keys: "off",
		Counts:  runner.EvidenceCounts{PageErrors: 1, ConsoleLines: 2},
		Console: &runner.ConsoleEvidence{Status: "read", Mode: "all", ClockErrorMs: 2},
		Rows: []runner.EvidenceRow{
			tlRow("step", 1500, func(r *runner.EvidenceRow) { r.Step, r.Op = "s2", "assert" }),
			tlRow("console", 800, func(r *runner.EvidenceRow) { r.Source, r.Level, r.Text = "console", "error", "boom" }),
			tlRow("console", 600, func(r *runner.EvidenceRow) { r.Source, r.Level, r.Text = "console", "log", "later" }),
			tlRow("step", 204, func(r *runner.EvidenceRow) { r.Step, r.Op = "s4", "assert" }),
		},
	}
}

func tlConsoleOffEvidence() *runner.Evidence {
	return &runner.Evidence{
		StepID: "s4", FailedAt: tlFailedAt, Keys: "on",
		Counts:  runner.EvidenceCounts{Keys: 1},
		Console: &runner.ConsoleEvidence{Status: "off"},
		Rows: []runner.EvidenceRow{
			tlRow("step", 500, func(r *runner.EvidenceRow) { r.Step, r.Op = "s1", "press_dpad" }),
			tlRow("key", 300, func(r *runner.EvidenceRow) {
				r.Step, r.Key, r.Confirmed, r.ReplyMs = "s1", "RIGHT", tlBool(true), tlMs(5)
			}),
			tlRow("step", 204, func(r *runner.EvidenceRow) { r.Step, r.Op = "s4", "assert" }),
		},
	}
}

func tlConsoleUnsupportedEvidence() *runner.Evidence {
	return &runner.Evidence{
		StepID: "s4", FailedAt: tlFailedAt, Keys: "on",
		Counts:  runner.EvidenceCounts{Keys: 1},
		Console: &runner.ConsoleEvidence{Status: "unsupported", Mode: "all"},
		Rows: []runner.EvidenceRow{
			tlRow("step", 500, func(r *runner.EvidenceRow) { r.Step, r.Op = "s1", "press_dpad" }),
			tlRow("key", 300, func(r *runner.EvidenceRow) {
				r.Step, r.Key, r.Confirmed, r.ReplyMs = "s1", "RIGHT", tlBool(true), tlMs(5)
			}),
			tlRow("step", 204, func(r *runner.EvidenceRow) { r.Step, r.Op = "s4", "assert" }),
		},
	}
}

func tlConsoleNoRowsEvidence(mode string) *runner.Evidence {
	return &runner.Evidence{
		StepID: "s4", FailedAt: tlFailedAt, Keys: "on",
		Counts:  runner.EvidenceCounts{Keys: 1},
		Console: &runner.ConsoleEvidence{Status: "read", Mode: mode, ClockErrorMs: 2},
		Rows: []runner.EvidenceRow{
			tlRow("step", 500, func(r *runner.EvidenceRow) { r.Step, r.Op = "s1", "press_dpad" }),
			tlRow("key", 300, func(r *runner.EvidenceRow) {
				r.Step, r.Key, r.Confirmed, r.ReplyMs = "s1", "RIGHT", tlBool(true), tlMs(5)
			}),
			tlRow("step", 204, func(r *runner.EvidenceRow) { r.Step, r.Op = "s4", "assert" }),
		},
	}
}

func tlConsoleNoRowsEvidenceOff() *runner.Evidence {
	return &runner.Evidence{
		StepID: "s4", FailedAt: tlFailedAt, Keys: "off",
		Console: &runner.ConsoleEvidence{Status: "read", Mode: "all", ClockErrorMs: 2},
	}
}

func tlConsoleFailedEvidence(reason string) *runner.Evidence {
	return &runner.Evidence{
		StepID: "s4", FailedAt: tlFailedAt, Keys: "on",
		Counts:  runner.EvidenceCounts{Keys: 8, NotConfirmed: 1},
		Console: &runner.ConsoleEvidence{Status: "failed", Mode: "all", Reason: reason},
		Rows: []runner.EvidenceRow{
			tlRow("key", 300, func(r *runner.EvidenceRow) {
				r.Step, r.Key, r.Confirmed, r.ReplyMs = "s3", "SELECT", tlBool(true), tlMs(5)
			}),
		},
	}
}

func tlJoinedRow(beforeMs, count int, lastBeforeMs int64, fill func(*runner.EvidenceRow)) runner.EvidenceRow {
	return tlRow("console", beforeMs, func(r *runner.EvidenceRow) {
		last := tlFailedAt.Add(-time.Duration(lastBeforeMs) * time.Millisecond)
		r.Source, r.Level, r.Text = "console", "error", "retry failed"
		r.Count, r.LastAt, r.LastBeforeMs = count, &last, tlMs(lastBeforeMs)
		if fill != nil {
			fill(r)
		}
	})
}

func tlConsoleJoinedEvidence() *runner.Evidence {
	return &runner.Evidence{
		StepID: "s4", FailedAt: tlFailedAt, Keys: "on",
		Counts:  runner.EvidenceCounts{PageErrors: 119, ConsoleLines: 120},
		Console: &runner.ConsoleEvidence{Status: "read", Mode: "all", ClockErrorMs: 2},
		Rows: []runner.EvidenceRow{
			tlJoinedRow(1500, 118, 900, func(r *runner.EvidenceRow) { r.Places = []string{"load (app.js:7:1)"} }),
			tlRow("console", 700, func(r *runner.EvidenceRow) { r.Source, r.Level, r.Text = "console", "log", "came once" }),
		},
	}
}

func tlConsoleJoinedUncertainEvidence() *runner.Evidence {
	return &runner.Evidence{
		StepID: "s4", FailedAt: tlFailedAt, Keys: "on",
		Counts:  runner.EvidenceCounts{Keys: 1, PageErrors: 3, ConsoleLines: 3},
		Console: &runner.ConsoleEvidence{Status: "read", Mode: "all", ClockErrorMs: 2},
		Rows: []runner.EvidenceRow{
			tlRow("key", 1200, func(r *runner.EvidenceRow) {
				r.Step, r.Key, r.Confirmed, r.ReplyMs, r.OrderUncertain = "s3", "LEFT", tlBool(true), tlMs(5), true
			}),
			tlJoinedRow(300, 3, 100, func(r *runner.EvidenceRow) { r.OrderUncertain = true }),
		},
	}
}

func tlConsoleJoinedShortenedEvidence() *runner.Evidence {
	return &runner.Evidence{
		StepID: "s4", FailedAt: tlFailedAt, Keys: "on",
		Counts:  runner.EvidenceCounts{PageErrors: 2, ConsoleLines: 2},
		Console: &runner.ConsoleEvidence{Status: "read", Mode: "all", ClockErrorMs: 2},
		Rows: []runner.EvidenceRow{
			tlJoinedRow(800, 2, 400, func(r *runner.EvidenceRow) { r.Shortened = true }),
		},
	}
}

func tlConsoleIncompleteEvidence() *runner.Evidence {
	ev := tlConsoleJoinedEvidence()
	ev.Console.Incomplete = true
	return ev
}

func tlConsoleIncompleteNoRowsEvidence() *runner.Evidence {
	ev := tlConsoleNoRowsEvidence("all")
	ev.Console.Incomplete = true
	ev.Counts.ConsoleLines, ev.Counts.PageErrors = 1000, 4 // all of them only counted
	ev.Cut = &runner.EvidenceCut{ConsoleLines: 1000}
	return ev
}

func timelineCases() []struct {
	name string
	run  *runner.RunResult
} {
	return []struct {
		name string
		run  *runner.RunResult
	}{
		{"browser", run(tlBrowserTest())},
		{"android", run(tlAndroidTest())},
		{"worker", run(tlWorkerTest())},
		{"none", run(tlNoneTest())},
		{"cut", run(tlCutTest())},
		{"flaky", run(tlFlakyTest())},
		{"expected", run(tlExpectedTest())},
		{"all", run(tlConsoleTest("all", tlAllConsoleEvidence()))},
		{"console_cut", run(tlConsoleTest("cut", tlConsoleCutEvidence()))},
		{"console_reload", run(tlConsoleTest("reload", tlConsoleReloadEvidence()))},
		{"console_uncertain", run(tlConsoleTest("uncertain", tlConsoleUncertainEvidence()))},
		{"console_approx", run(tlConsoleTest("approx", tlConsoleApproxEvidence()))},
		{"console_keys_off", run(tlConsoleTest("keys_off", tlConsoleKeysOffEvidence()))},
		{"console_off", run(tlConsoleTest("off", tlConsoleOffEvidence()))},
		{"console_unsupported", run(tlConsoleTest("unsupported", tlConsoleUnsupportedEvidence()))},
		{"console_none", run(tlConsoleTest("none", tlConsoleNoRowsEvidence("all")))},
		{"console_none_errors", run(tlConsoleTest("none_errors", tlConsoleNoRowsEvidence("errors")))},
		{"console_no_rows", run(tlConsoleTest("no_rows", tlConsoleNoRowsEvidenceOff()))},
		{"console_failed_no_answer", run(tlConsoleTest("failed_no_answer", tlConsoleFailedEvidence("no_answer")))},
		{"console_failed_refused", run(tlConsoleTest("failed_refused", tlConsoleFailedEvidence("refused")))},
		{"console_failed_no_command", run(tlConsoleTest("failed_no_command", tlConsoleFailedEvidence("no_command")))},
		{"console_failed_closed", run(tlConsoleTest("failed_closed", tlConsoleFailedEvidence("closed")))},
		{"console_failed_too_many_values", run(tlConsoleTest("failed_too_many_values", tlConsoleFailedEvidence("too_many_values")))},
		{"console_failed_unknown", run(tlConsoleTest("failed_unknown", tlConsoleFailedEvidence("browser_busy")))},
		{"console_joined", run(tlConsoleTest("joined", tlConsoleJoinedEvidence()))},
		{"console_joined_uncertain", run(tlConsoleTest("joined_uncertain", tlConsoleJoinedUncertainEvidence()))},
		{"console_joined_shortened", run(tlConsoleTest("joined_shortened", tlConsoleJoinedShortenedEvidence()))},
		{"console_incomplete", run(tlConsoleTest("incomplete", tlConsoleIncompleteEvidence()))},
		{"console_incomplete_no_rows", run(tlConsoleTest("incomplete_no_rows", tlConsoleIncompleteNoRowsEvidence()))},
	}
}

func timelineHTML(page []byte) []byte {
	const start = `<tr><td colspan="8"><div class="timeline">`
	s := string(page)
	var out []string
	for off := 0; off < len(s); {
		i := strings.Index(s[off:], start)
		if i < 0 {
			break
		}
		i += off
		depth := 1
		j := i + len(start)
		for j < len(s) && depth > 0 {
			open := strings.Index(s[j:], "<div")
			close := strings.Index(s[j:], "</div")
			if close < 0 {
				break
			}
			if open >= 0 && open < close {
				depth++
				j += open + len("<div")
				continue
			}
			depth--
			j += close + len("</div>")
			if depth == 0 {
				if strings.HasPrefix(s[j:], "</td></tr>") {
					j += len("</td></tr>")
				}
				out = append(out, strings.ReplaceAll(s[i:j], "><", ">\n<"))
				off = j
				break
			}
		}
		if depth > 0 {
			off = len(s)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return []byte(strings.Join(out, "\n") + "\n")
}

func timelineGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	p := filepath.Join("testdata", "timeline", name)
	if os.Getenv("FAHIS_WRITE_TIMELINE_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s differs from its golden file:\n%s", name, got)
	}
}

func TestTimelineGoldens(t *testing.T) {
	for _, c := range timelineCases() {
		rec := BuildRecord(c.run)
		for _, lang := range []i18n.Lang{i18n.EN, i18n.AR} {
			md, err := Render(rec, "md", RenderOptions{Lang: lang})
			if err != nil {
				t.Fatal(err)
			}
			page, err := Render(rec, "html", RenderOptions{Lang: lang})
			if err != nil {
				t.Fatal(err)
			}
			timelineGolden(t, fmt.Sprintf("%s.%s.md", c.name, lang), md)
			timelineGolden(t, fmt.Sprintf("%s.%s.html", c.name, lang), timelineHTML(page))
		}
	}
}

// The reports of a record without evidence are byte-identical to what the branch's last commit (8dc9e83) wrote.
func TestTimelineLeavesReportsWithoutEvidenceAlone(t *testing.T) {
	rec := mixedAllRecord()
	for _, c := range []struct {
		format string
		lang   i18n.Lang
		sha    string
	}{
		{"html", i18n.AR, "e79714c9354d41ba43ed867a6a2411496cb24766c085ea8506a6b2af355e6e0b"},
		{"html", i18n.EN, "d07fca0eddd7cc409bfa24d4144dac0d63e815be17e68da2c6ac63073abfb149"},
		{"md", i18n.AR, "ef6eba48b818b27a9dba3024e43fadcbdccd394def8ef59bf3b73b57ef7aea42"},
		{"md", i18n.EN, "ede4f6e425294b1df0ac76e6c8de3225e487d888c72a2c448edcd5fc7f327ea1"},
		{"junit", "", "460eed45353f1bed4c264fbb53880c149aa7dd9927ed9ac88a250a3192570719"},
	} {
		b, err := Render(rec, c.format, RenderOptions{Lang: c.lang})
		if err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprintf("%x", sha256.Sum256(b)); got != c.sha {
			t.Errorf("%s %s: sha256 %s, want %s", c.format, c.lang, got, c.sha)
		}
	}
}

func TestTimelineTextsNeverClaimReceivedOrHandled(t *testing.T) {
	want := []string{"tl.title", "tl.time", "tl.before", "tl.what", "tl.step", "tl.kind.step", "tl.kind.key",
		"tl.key.no", "tl.kind.fill", "tl.kind.erase", "tl.text.no", "tl.kind.measure", "tl.measure.none",
		"tl.reply.browser", "tl.reply.device", "tl.reply.browser.fast", "tl.reply.device.fast", "tl.note", "tl.count", "tl.none", "tl.unavailable",
		"tl.cut.keys", "tl.cut.steps", "tl.last", "tl.last.more", "tl.gap", "tl.gap.one",
		"tl.page_start", "tl.page_loaded", "tl.src.console", "tl.src.exception", "tl.src.rejection", "tl.src.browser",
		"tl.lvl.error", "tl.lvl.warning", "tl.lvl.info", "tl.lvl.log", "tl.lvl.debug", "tl.short", "tl.order",
		"tl.c.count", "tl.c.off", "tl.c.none", "tl.c.none.errors", "tl.c.failed",
		"tl.r.no_answer", "tl.r.refused", "tl.r.no_command", "tl.r.closed", "tl.r.too_many_values",
		"tl.c.unsupported", "tl.c.keeps", "tl.c.full", "tl.c.reloaded", "tl.c.clock", "tl.c.approx",
		"tl.c.cut", "tl.c.earlier", "tl.c.long", "tl.c.private", "tl.c.uncertain", "tl.joined", "tl.c.incomplete"}
	for _, lang := range []i18n.Lang{i18n.EN, i18n.AR} {
		for _, k := range want {
			if htmlText[lang][k] == "" {
				t.Errorf("%s: missing %s", lang, k)
			}
		}
		for k, v := range htmlText[lang] {
			if !strings.HasPrefix(k, "tl.") || k == "tl.note" {
				continue
			}
			for _, term := range []string{"received", "handled", "استلم", "تعامل"} {
				if strings.Contains(strings.ReplaceAll(v, "unhandled", ""), term) {
					t.Errorf("%s %s holds %q", lang, k, term)
				}
			}
		}
	}
}

func TestTimelineRecordRoundTrips(t *testing.T) {
	for _, c := range timelineCases() {
		rec := BuildRecord(c.run)
		data, err := rec.MarshalCanonical()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(data, []byte(`"evidence"`)) {
			t.Fatalf("%s: the record writes no evidence", c.name)
		}
		back, err := ParseRecord(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		ev := rec.Tests[0].Attempts[0].Evidence
		backEv := back.Tests[0].Attempts[0].Evidence
		if !reflect.DeepEqual(ev, backEv) {
			t.Fatalf("%s: evidence changed on the way back:\n%+v\n%+v", c.name, ev, backEv)
		}
		again, err := back.MarshalCanonical()
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !bytes.Equal(data, again) {
			t.Fatalf("%s: the record changed on the way back", c.name)
		}
	}
}

func TestTimelineJoinedRowRoundTrips(t *testing.T) {
	want := tlFailedAt.Add(-900 * time.Millisecond)
	build := func(joined bool) (runner.TestResult, *runner.EvidenceRow) {
		tr := tlBrowserTest()
		last := want
		ev := &runner.Evidence{
			StepID: "s4", FailedAt: tlFailedAt, Keys: "on",
			Console: &runner.ConsoleEvidence{Status: "read", Mode: "all", Incomplete: joined},
			Rows: []runner.EvidenceRow{
				tlRow("console", 1000, func(r *runner.EvidenceRow) {
					r.Step, r.Level, r.Text = "s2", "error", "boom"
					if joined {
						r.Count, r.LastAt, r.LastBeforeMs = 118, &last, tlMs(900)
					}
				}),
			},
		}
		tr.Attempts[0].Evidence = ev
		return tr, &ev.Rows[0]
	}

	tr, src := build(true)
	r := run(tr)
	rec := BuildRecord(r)
	data, err := rec.MarshalCanonical()
	if err != nil {
		t.Fatal(err)
	}
	back, err := ParseRecord(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	ev := rec.Tests[0].Attempts[0].Evidence
	backEv := back.Tests[0].Attempts[0].Evidence
	if !reflect.DeepEqual(ev, backEv) {
		t.Fatalf("evidence changed on the way back:\n%+v\n%+v", ev, backEv)
	}
	row := backEv.Rows[0]
	if row.Count != 118 || row.LastAt == nil || !row.LastAt.Equal(want) || row.LastBeforeMs == nil || *row.LastBeforeMs != 900 || !backEv.Console.Incomplete {
		t.Fatalf("the joined row lost a field: %+v, console %+v", row, backEv.Console)
	}

	dst := &ev.Rows[0]
	if dst.LastAt == src.LastAt || dst.LastBeforeMs == src.LastBeforeMs {
		t.Fatal("the record shares a pointer with the run result")
	}
	*src.LastAt = want.Add(time.Hour)
	*src.LastBeforeMs = 1
	if !dst.LastAt.Equal(want) || *dst.LastBeforeMs != 900 {
		t.Fatalf("the record changed with the run result: %v %d", dst.LastAt, *dst.LastBeforeMs)
	}

	tr2, _ := build(false)
	plain, err := BuildRecord(run(tr2)).MarshalCanonical()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"count", "lastAt", "lastBeforeFailureMs", "incomplete"} {
		if bytes.Contains(plain, []byte(`"`+name+`"`)) {
			t.Fatalf("a row without them writes %q:\n%s", name, plain)
		}
	}
}

func TestTimelineEvidenceIsCopiedAndScrubbed(t *testing.T) {
	tr := tlBrowserTest()
	tr.Attempts[0].Evidence = &runner.Evidence{
		StepID: "s", FailedAt: tlFailedAt, Keys: "on", Counts: runner.EvidenceCounts{Keys: 1},
		Rows: []runner.EvidenceRow{
			{Kind: "step", At: tlFailedAt, BeforeMs: 10, Step: "st", Op: "press_dpad"},
			{Kind: "key", At: tlFailedAt, BeforeMs: 5, Step: "s1", Key: "KEY tok-secret", Keys: []string{"K tok-secret"},
				Confirmed: tlBool(true), ReplyMs: tlMs(5)},
		},
	}
	r := run(tr)
	r.SecretValues = []string{"tok-secret"}
	rec := BuildRecord(r)
	data, err := rec.MarshalCanonical()
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("tok-secret")) {
		t.Fatalf("the secret is in the record:\n%s", data)
	}
	if !bytes.Contains(data, []byte("[REDACTED]")) {
		t.Fatalf("no [REDACTED] in the record:\n%s", data)
	}
	src := &r.Tests[0].Attempts[0].Evidence.Rows[1]
	dst := &rec.Tests[0].Attempts[0].Evidence.Rows[1]
	if !strings.Contains(dst.Keys[0], "[REDACTED]") {
		t.Fatalf("row Keys = %v", dst.Keys)
	}
	dst.Keys[0] = "changed"
	*dst.ReplyMs = 99
	if src.Keys[0] == "changed" || *src.ReplyMs == 99 {
		t.Fatal("the record shares memory with the runner")
	}
}

// The timeline row needs a failed step with the evidence's step id; otherwise it goes after the attempt's table.
func TestTimelineHTMLNeedsAFailedStep(t *testing.T) {
	tr := test("tests/fallback.fahis.yaml", "fallback", runner.Failed,
		attempt(1, runner.Failed, "ASSERTION_FAILED", step("s1", "tap", runner.StepPassed),
			failedStep("s2", "ASSERTION_FAILED", "title is not visible")))
	tr.Attempts[0].Evidence = &runner.Evidence{
		StepID: "s1", FailedAt: tlFailedAt, Keys: "on",
		Rows: []runner.EvidenceRow{tlRow("step", 100, func(r *runner.EvidenceRow) { r.Step, r.Op = "s1", "tap" })},
	}
	page, err := Render(BuildRecord(run(tr)), "html", RenderOptions{Lang: i18n.EN})
	if err != nil {
		t.Fatal(err)
	}
	s := string(page)
	tl := strings.Index(s, `<div class="timeline">`)
	step2 := strings.Index(s, `<tr><td><bdi>s2</bdi>`)
	if tl < 0 || step2 < 0 {
		t.Fatalf("missing timeline (%d) or step s2 (%d)", tl, step2)
	}
	if tl < step2 {
		t.Fatalf("the timeline is at %d, before the failed step's row at %d", tl, step2)
	}
	if !strings.Contains(s, `</table><table><tbody><tr><td colspan="8"><div class="timeline">`) {
		t.Fatalf("the timeline is not after the attempt's table (at %d, step s2 at %d)", tl, step2)
	}
}

// The failed step's id may hold a secret value: the evidence keeps it so the reports find the step.
func TestTimelineStepIDHoldsASecretValue(t *testing.T) {
	tr := tlBrowserTest()
	r := run(tr)
	r.SecretValues = []string{"s4"}
	rec := BuildRecord(r)
	page, err := Render(rec, "html", RenderOptions{Lang: i18n.EN})
	if err != nil {
		t.Fatal(err)
	}
	s := string(page)
	step := strings.Index(s, `<tr><td><bdi>s4</bdi>`)
	tl := strings.Index(s, `<div class="timeline">`)
	if step < 0 || tl < 0 {
		t.Fatalf("missing failed step (%d) or timeline (%d)", step, tl)
	}
	if tl < step {
		t.Fatalf("the timeline is at %d, before the failed step's row at %d", tl, step)
	}
	if strings.Contains(s, `</table><table><tbody><tr><td colspan="8"><div class="timeline">`) {
		t.Fatalf("the timeline is after the attempt's table, not under the failed step")
	}
	x, err := RenderJUnit(rec)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(x), "before the failure: 4 keys sent, 1 not confirmed") {
		t.Fatalf("no counts line in:\n%s", x)
	}
}

func TestTimelineJUnitExpectedFailure(t *testing.T) {
	tr := tlExpectedTest()
	x, err := RenderJUnit(BuildRecord(run(tr)))
	if err != nil {
		t.Fatal(err)
	}
	s := string(x)
	if !strings.Contains(s, "<system-out>") || !strings.Contains(s, "attempt 1: before the failure: 1 key sent") {
		t.Fatalf("no expected counts in system-out:\n%s", x)
	}
	if strings.Contains(s, "<failure") {
		t.Fatalf("an expected failure has a failure element:\n%s", x)
	}
	tr.Attempts[0].Evidence = nil
	x, err = RenderJUnit(BuildRecord(run(tr)))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(x), "before the failure") {
		t.Fatalf("no evidence but a counts line:\n%s", x)
	}
}

func TestTimelineHTMLFollowsMeasureRow(t *testing.T) {
	tr := test("tests/place.fahis.yaml", "place", runner.Failed,
		attempt(1, runner.Failed, "ASSERTION_FAILED", failedStep("m1", "ASSERTION_FAILED", "step m1: RIGHT: median 120.5 ms")))
	tr.Attempts[0].Steps[0].Op = "measure_response"
	tr.Attempts[0].Steps[0].Response = &runner.ResponseResult{Browser: "Chrome/159", Presses: 1, CPUSlowdown: runner.SlowdownResult{Asked: 1, Measured: 1},
		Rounds: []runner.RoundResult{{Keys: []runner.KeyResult{timedKey("RIGHT", 10, 9, 11, 9.5, 10.5, 1)}}}}
	tr.Attempts[0].Evidence = &runner.Evidence{
		StepID: "m1", FailedAt: tlFailedAt, Keys: "on",
		Rows: []runner.EvidenceRow{tlRow("step", 100, func(r *runner.EvidenceRow) { r.Step, r.Op = "m1", "measure_response" })},
	}
	page, err := Render(BuildRecord(run(tr)), "html", RenderOptions{Lang: i18n.EN})
	if err != nil {
		t.Fatal(err)
	}
	s := string(page)
	stepRow := strings.Index(s, `<tr><td><bdi>m1</bdi>`)
	measure := strings.Index(s, `<div class="measure">`)
	tl := strings.Index(s, `<div class="timeline">`)
	if stepRow < 0 || measure < 0 || tl < 0 || !(stepRow < measure && measure < tl) {
		t.Fatalf("order step=%d measure=%d timeline=%d", stepRow, measure, tl)
	}
}

func TestTimelineMarkdownFence(t *testing.T) {
	tr := test("tests/fence.fahis.yaml", "fence", runner.Failed,
		attempt(1, runner.Failed, "ASSERTION_FAILED", failedStep("s1", "ASSERTION_FAILED", "title is not visible")))
	tr.Attempts[0].Evidence = &runner.Evidence{
		StepID: "s1", FailedAt: tlFailedAt, Keys: "on", Counts: runner.EvidenceCounts{Keys: 1},
		Rows: []runner.EvidenceRow{
			tlRow("step", 500, func(r *runner.EvidenceRow) { r.Step, r.Op = "s1", "assert" }),
			tlRow("key", 300, func(r *runner.EvidenceRow) {
				r.Step, r.Key, r.Confirmed, r.ReplyMs = "s1", "A```B", tlBool(true), tlMs(5)
			}),
		},
	}
	md, err := Render(BuildRecord(run(tr)), "md", RenderOptions{Lang: i18n.EN})
	if err != nil {
		t.Fatal(err)
	}
	s := string(md)
	lines := strings.Split(s, "\n")
	open, close := false, false
	for _, l := range lines {
		if l == "````text" {
			open = true
		}
		if l == "````" {
			close = true
		}
		if l == "```text" {
			t.Fatalf("the fence is not longer than the backticks in the rows:\n%s", s)
		}
	}
	if !open || !close {
		t.Fatalf("no four-backtick fence around the rows:\n%s", s)
	}
	if !strings.Contains(s, "A```B") {
		t.Fatalf("the row was changed:\n%s", s)
	}
}

func TestTimelineJUnitDetail(t *testing.T) {
	x, err := RenderJUnit(BuildRecord(run(tlBrowserTest())))
	if err != nil {
		t.Fatal(err)
	}
	s := string(x)
	if !strings.Contains(s, "before the failure: 4 keys sent, 1 not confirmed") {
		t.Fatalf("no counts line in:\n%s", x)
	}
	if strings.Contains(s, "RIGHT") || strings.Contains(s, "SELECT") || strings.Contains(s, "15:04:05") {
		t.Fatalf("junit shows a key name or a time:\n%s", x)
	}
	tr := tlBrowserTest()
	tr.Attempts[0].Evidence.Counts = runner.EvidenceCounts{Keys: 8}
	x, err = RenderJUnit(BuildRecord(run(tr)))
	if err != nil {
		t.Fatal(err)
	}
	if s := string(x); !strings.Contains(s, "before the failure: 8 keys sent") || strings.Contains(s, "not confirmed") {
		t.Fatalf("a zero not-confirmed count is shown:\n%s", x)
	}
	tr = tlBrowserTest()
	tr.Attempts[0].Evidence.Counts = runner.EvidenceCounts{Keys: 1}
	x, err = RenderJUnit(BuildRecord(run(tr)))
	if err != nil {
		t.Fatal(err)
	}
	if s := string(x); !strings.Contains(s, "before the failure: 1 key sent") || strings.Contains(s, "1 keys sent") {
		t.Fatalf("one key is not \"1 key sent\":\n%s", x)
	}
	tr = tlBrowserTest()
	tr.Attempts[0].Evidence.Counts = runner.EvidenceCounts{NotConfirmed: 1}
	x, err = RenderJUnit(BuildRecord(run(tr)))
	if err != nil {
		t.Fatal(err)
	}
	if s := string(x); !strings.Contains(s, "before the failure: 0 keys sent, 1 not confirmed") {
		t.Fatalf("zero keys with one not confirmed is wrong:\n%s", x)
	}
	tr = tlBrowserTest()
	tr.Attempts[0].Evidence.Counts = runner.EvidenceCounts{}
	x, err = RenderJUnit(BuildRecord(run(tr)))
	if err != nil {
		t.Fatal(err)
	}
	if s := string(x); !strings.Contains(s, "before the failure: no press_dpad or press_key sent") || strings.Contains(s, "0 keys sent") {
		t.Fatalf("zero counts are wrong:\n%s", x)
	}
	x, err = RenderJUnit(BuildRecord(run(tlWorkerTest())))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(x), "before the failure: sent keys not available on a worker target") {
		t.Fatalf("no worker line in:\n%s", x)
	}
}

func TestTimelineConsoleEvidenceIsCopiedAndScrubbed(t *testing.T) {
	tr := tlConsoleTest("copy", &runner.Evidence{
		StepID: "s4", FailedAt: tlFailedAt, Keys: "on",
		Counts:  runner.EvidenceCounts{PageErrors: 1, ConsoleLines: 1},
		Console: &runner.ConsoleEvidence{Status: "read", Mode: "all", ClockErrorMs: 2},
		Rows: []runner.EvidenceRow{
			tlRow("console", 300, func(r *runner.EvidenceRow) {
				r.Source, r.Level = "console", "error"
				r.Text, r.Places = "boom tok-secret", []string{"run (tok-secret.js:1:1)"}
			}),
		},
	})
	r := run(tr)
	r.SecretValues = []string{"tok-secret"}
	rec := BuildRecord(r)
	data, err := rec.MarshalCanonical()
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("tok-secret")) {
		t.Fatalf("the secret is in the record:\n%s", data)
	}
	if !bytes.Contains(data, []byte("[REDACTED]")) {
		t.Fatalf("no [REDACTED] in the record:\n%s", data)
	}
	src := r.Tests[0].Attempts[0].Evidence
	dst := rec.Tests[0].Attempts[0].Evidence
	if src.Console == dst.Console {
		t.Fatal("the console evidence is shared with the runner")
	}
	if src.Rows[0].Places[0] == dst.Rows[0].Places[0] {
		t.Fatal("the places are not copied")
	}
	dst.Console.Status = "changed"
	dst.Rows[0].Text = "changed"
	dst.Rows[0].Places[0] = "changed"
	if src.Console.Status == "changed" || src.Rows[0].Text == "changed" || src.Rows[0].Places[0] == "changed" {
		t.Fatal("the record shares memory with the runner")
	}
}

func TestTimelineConsoleTextCannotChangeAReport(t *testing.T) {
	nasty := []string{"<script>alert(1)</script>", "</bdi></td>", "`````", "| a |", "[x](javascript:1)"}
	joined := strings.Join(nasty, " ")
	tr := tlConsoleTest("markup", &runner.Evidence{
		StepID: "s4", FailedAt: tlFailedAt, Keys: "on",
		Counts:  runner.EvidenceCounts{PageErrors: 1, ConsoleLines: 1},
		Console: &runner.ConsoleEvidence{Status: "read", Mode: "all", ClockErrorMs: 2},
		Rows: []runner.EvidenceRow{
			tlRow("console", 300, func(r *runner.EvidenceRow) {
				r.Source, r.Level, r.Text, r.Places = "console", "error", joined, []string{joined}
			}),
		},
	})
	rec := BuildRecord(run(tr))
	for _, lang := range []i18n.Lang{i18n.EN, i18n.AR} {
		page, err := Render(rec, "html", RenderOptions{Lang: lang})
		if err != nil {
			t.Fatal(err)
		}
		s := string(page)
		for _, bad := range []string{"<script", `href="javascript:`, "</bdi></td> `````"} {
			if strings.Contains(s, bad) {
				t.Fatalf("%s: HTML holds %q:\n%s", lang, bad, s)
			}
		}
		for _, good := range []string{"&lt;script&gt;alert(1)&lt;/script&gt;", "&lt;/bdi&gt;&lt;/td&gt; `````"} {
			if !strings.Contains(s, good) {
				t.Fatalf("%s: HTML lacks escaped %q:\n%s", lang, good, s)
			}
		}
		md, err := Render(rec, "md", RenderOptions{Lang: lang})
		if err != nil {
			t.Fatal(err)
		}
		m := string(md)
		const fence = "``````"
		start := strings.Index(m, fence+"text\n")
		if start < 0 {
			t.Fatalf("%s: no six-backtick fence:\n%s", lang, m)
		}
		rest := m[start+len(fence+"text\n"):]
		end := strings.Index(rest, "\n"+fence+"\n")
		if end < 0 {
			t.Fatalf("%s: no closing six-backtick fence:\n%s", lang, m)
		}
		block := rest[:end]
		for _, n := range nasty {
			if !strings.Contains(block, n) {
				t.Fatalf("%s: %q is not inside the fenced block:\n%s", lang, n, m)
			}
		}
		if strings.Contains(m[:start], "[x](javascript:1)") || strings.Contains(rest[end:], "[x](javascript:1)") {
			t.Fatalf("%s: a line escaped the fenced block:\n%s", lang, m)
		}
	}
}

func TestTimelineConsoleNoneOnlyWhenRead(t *testing.T) {
	none := htmlText[i18n.EN]["tl.c.none"]
	for _, ev := range []*runner.Evidence{
		tlConsoleOffEvidence(),
		tlConsoleFailedEvidence("no_answer"),
		tlConsoleUnsupportedEvidence(),
	} {
		tr := tlConsoleTest("none-check", ev)
		rec := BuildRecord(run(tr))
		for _, format := range []string{"html", "md"} {
			b, err := Render(rec, format, RenderOptions{Lang: i18n.EN})
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(b), none) {
				t.Fatalf("%s status %s shows %q:\n%s", format, ev.Console.Status, none, b)
			}
		}
	}
	tr := tlConsoleTest("none-read", tlConsoleNoRowsEvidence("all"))
	rec := BuildRecord(run(tr))
	b, err := Render(rec, "md", RenderOptions{Lang: i18n.EN})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), none) {
		t.Fatalf("read with no rows and no cut lacks %q:\n%s", none, b)
	}
}

func TestTimelineJUnitConsole(t *testing.T) {
	cases := []struct {
		name string
		ev   *runner.Evidence
		want string
	}{
		{"read both", &runner.Evidence{StepID: "s4", FailedAt: tlFailedAt, Keys: "on",
			Counts:  runner.EvidenceCounts{Keys: 8, PageErrors: 2},
			Console: &runner.ConsoleEvidence{Status: "read", Mode: "all"},
			Rows: []runner.EvidenceRow{tlRow("console", 300, func(r *runner.EvidenceRow) {
				r.Source, r.Level, r.Text, r.Places = "console", "error", "secret text", []string{"secret address"}
			})}},
			"before the failure: 8 keys sent, 2 page errors"},
		{"read one", &runner.Evidence{StepID: "s4", FailedAt: tlFailedAt, Keys: "off",
			Counts:  runner.EvidenceCounts{PageErrors: 1},
			Console: &runner.ConsoleEvidence{Status: "read", Mode: "errors"},
			Rows:    []runner.EvidenceRow{tlRow("console", 300, nil)}},
			"before the failure: 1 page error"},
		{"read zero keys off", &runner.Evidence{StepID: "s4", FailedAt: tlFailedAt, Keys: "off",
			Console: &runner.ConsoleEvidence{Status: "read", Mode: "all"},
			Rows:    []runner.EvidenceRow{}},
			"before the failure: 0 page errors"},
		{"failed keys on", &runner.Evidence{StepID: "s4", FailedAt: tlFailedAt, Keys: "on",
			Counts:  runner.EvidenceCounts{Keys: 8, PageErrors: 2},
			Console: &runner.ConsoleEvidence{Status: "failed", Mode: "all", Reason: "no_answer"}},
			"before the failure: 8 keys sent, console not read"},
		{"failed keys off", &runner.Evidence{StepID: "s4", FailedAt: tlFailedAt, Keys: "off",
			Console: &runner.ConsoleEvidence{Status: "failed", Mode: "all", Reason: "refused"}},
			"before the failure: console not read"},
		{"unsupported keys off", &runner.Evidence{StepID: "s4", FailedAt: tlFailedAt, Keys: "off",
			Console: &runner.ConsoleEvidence{Status: "unsupported", Mode: "all"}},
			"before the failure: console not recorded on this target"},
		{"off", &runner.Evidence{StepID: "s4", FailedAt: tlFailedAt, Keys: "on",
			Counts:  runner.EvidenceCounts{Keys: 8},
			Console: &runner.ConsoleEvidence{Status: "off"}},
			"before the failure: 8 keys sent&#xA;"},
	}
	for _, c := range cases {
		tr := tlConsoleTest("junit", c.ev)
		x, err := RenderJUnit(BuildRecord(run(tr)))
		if err != nil {
			t.Fatal(err)
		}
		s := string(x)
		if !strings.Contains(s, c.want) {
			t.Fatalf("%s: no %q in:\n%s", c.name, c.want, s)
		}
		for _, bad := range []string{"secret text", "secret address", "console not read,", "page error,"} {
			if strings.Contains(s, bad) {
				t.Fatalf("%s: JUnit holds %q:\n%s", c.name, bad, s)
			}
		}
	}
}

func TestTimelineConsoleCountsOfOne(t *testing.T) {
	text := func(lang i18n.Lang, n int) string {
		ev := &runner.Evidence{Cut: &runner.EvidenceCut{ConsoleLines: n, EarlierLines: n, TooLong: n}}
		lines, _ := tlConsoleView(htmlText[lang], ev, &runner.ConsoleEvidence{Status: "read"})
		var b strings.Builder
		for _, l := range lines {
			for _, p := range l {
				b.WriteString(p.Text)
			}
			b.WriteString("\n")
		}
		return b.String()
	}
	for n, want := range map[int][]string{
		1: {"1 older line not shown\n", "1 earlier line, 0 of them errors, not shown: it may", "1 line longer than 1 MB was not read\n"},
		2: {"2 older lines not shown\n", "2 earlier lines, 0 of them errors, not shown: they may", "2 lines longer than 1 MB were not read\n"},
	} {
		got := text(i18n.EN, n)
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("%d: no %q in:\n%s", n, w, got)
			}
		}
	}
	if got := text(i18n.AR, 1); !strings.Contains(got, "لم يُقرأ 1 من الأسطر الأطول من 1 ميغابايت") {
		t.Errorf("Arabic:\n%s", got)
	}
}

func TestTimelineEmptyConsoleLineKeepsItsLabel(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.EN, i18n.AR} {
		tbl := htmlText[lang]
		r := tlRow("console", 5, func(r *runner.EvidenceRow) {
			r.Source, r.Level, r.Text, r.OrderUncertain, r.Shortened = "console", "log", "", true, true
		})
		var b strings.Builder
		for _, p := range tlWhat(tbl, "", "", r) {
			b.WriteString(p.Text)
		}
		for _, key := range []string{"tl.order", "tl.short"} {
			if !strings.Contains(b.String(), tbl[key]) {
				t.Errorf("%s: no %q in %q", lang, tbl[key], b.String())
			}
		}
	}
}

func TestTimelineJoinedRowWords(t *testing.T) {
	want := map[i18n.Lang]string{
		i18n.EN: "console, error: retry failed (×118, last at 14:59:59.100, 0.900 s before the failure)",
		i18n.AR: "(×118، وآخرها 14:59:59.100، قبل الفشل بـ 0.900 ث)",
	}
	for lang, w := range want {
		r := tlJoinedRow(1500, 118, 900, nil)
		r.At = tlFailedAt.Add(-1500 * time.Millisecond)
		last := time.Date(2026, 12, 20, 14, 59, 59, 100_000_000, time.UTC)
		r.LastAt = &last
		got := tlPlain(tlWhat(htmlText[lang], "", "", r))
		if !strings.Contains(got, w) {
			t.Errorf("%s: no %q in %q", lang, w, got)
		}
		r.OrderUncertain = true
		got = tlPlain(tlWhat(htmlText[lang], "", "", r))
		if !strings.HasSuffix(got, " ("+htmlText[lang]["tl.order"]+")") || !strings.Contains(got, w) {
			t.Errorf("%s: order uncertain is not last in %q", lang, got)
		}
	}
}

func TestTimelineJoinedNeedsMoreThanOne(t *testing.T) {
	last := tlFailedAt.Add(-time.Second)
	for _, count := range []int{0, 1} {
		r := tlRow("console", 2000, func(r *runner.EvidenceRow) {
			r.Source, r.Level, r.Text = "console", "log", "once"
			r.Count, r.LastAt, r.LastBeforeMs = count, &last, tlMs(1000)
		})
		for _, lang := range []i18n.Lang{i18n.EN, i18n.AR} {
			got := tlPlain(tlWhat(htmlText[lang], "", "", r))
			if strings.Contains(got, "×") || strings.Contains(got, "(") {
				t.Errorf("%s count %d: %q", lang, count, got)
			}
		}
	}
	// A count with no last time is not joined either.
	r := tlRow("console", 2000, func(r *runner.EvidenceRow) { r.Source, r.Level, r.Text, r.Count = "console", "log", "once", 5 })
	if got := tlPlain(tlWhat(htmlText[i18n.EN], "", "", r)); strings.Contains(got, "×") {
		t.Errorf("no last time: %q", got)
	}
}

func TestTimelineJoinedTextCannotChangeTheReport(t *testing.T) {
	evil := "</td><script>x()</script> ``` \u202e*bold*"
	ev := tlConsoleJoinedEvidence()
	ev.Rows[0].Text = evil
	tr := tlConsoleTest("joined_evil", ev)
	rec := BuildRecord(run(tr))
	for _, lang := range []i18n.Lang{i18n.EN, i18n.AR} {
		page, err := Render(rec, "html", RenderOptions{Lang: lang})
		if err != nil {
			t.Fatal(err)
		}
		got := string(page)
		if strings.Contains(got, "<script>x()") || strings.Contains(got, "</td><script>") {
			t.Errorf("%s: the page holds raw markup", lang)
		}
		if !strings.Contains(got, "&lt;/td&gt;&lt;script&gt;x()&lt;/script&gt;") {
			t.Errorf("%s: the text is not shown escaped", lang)
		}
		if !strings.Contains(got, "\u202e*bold*</bdi>") {
			t.Errorf("%s: U+202E is not isolated in its own part", lang)
		}
		if !strings.Contains(got, `<bdi dir="ltr">×118</bdi>`) {
			t.Errorf("%s: the count is not one left to right value", lang)
		}
		md, err := Render(rec, "md", RenderOptions{Lang: lang})
		if err != nil {
			t.Fatal(err)
		}
		s := string(md)
		if !strings.Contains(s, "````text") {
			t.Errorf("%s: the fence is not longer than the backticks in the text:\n%s", lang, s)
		}
	}
}

func TestTimelineJoinedMarkdownKeepsTheLastTenRows(t *testing.T) {
	ev := tlConsoleJoinedEvidence()
	ev.Rows = nil
	for i := 0; i < 12; i++ {
		ev.Rows = append(ev.Rows, tlJoinedRow(2000-i*100, i+2, int64(1900-i*100), func(r *runner.EvidenceRow) {
			r.Text = fmt.Sprintf("line %02d", i)
		}))
	}
	md, err := Render(BuildRecord(run(tlConsoleTest("joined_many", ev))), "md", RenderOptions{Lang: i18n.EN})
	if err != nil {
		t.Fatal(err)
	}
	s := string(md)
	if strings.Contains(s, "line 01") || !strings.Contains(s, "line 02") || !strings.Contains(s, "line 11") || !strings.Contains(s, "×13,") {
		t.Errorf("Markdown rows:\n%s", s)
	}
}

// tlMarkdownRows renders ev and gives the rows of its Markdown block.
func tlMarkdownRows(t *testing.T, ev *runner.Evidence) []string {
	t.Helper()
	md, err := Render(BuildRecord(run(tlConsoleTest("rows", ev))), "md", RenderOptions{Lang: i18n.EN})
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := strings.Cut(string(md), "```text\n")
	block, _, ok := strings.Cut(rest, "\n```\n")
	if !ok {
		t.Fatalf("no rows in the Markdown:\n%s", md)
	}
	return strings.Split(block, "\n")
}

func tlWantRows(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("Markdown has %d rows, want %d:\n%s", len(got), len(want), strings.Join(got, "\n"))
	}
	for i := range want {
		if !strings.Contains(got[i], want[i]) {
			t.Errorf("row %d = %q, want it to hold %q", i, got[i], want[i])
		}
	}
}

// Errors that began long ago and still repeat are among Markdown's 10 rows, each at its first time.
func TestTimelineMarkdownChoosesRowsByTheirLastTime(t *testing.T) {
	ev := tlConsoleJoinedEvidence()
	ev.Rows = nil
	var want []string
	for i := range 5 {
		text := fmt.Sprintf("missing-%d", i)
		ev.Rows = append(ev.Rows, tlJoinedRow(60000-i*400, 30, int64(1700-i*400), func(r *runner.EvidenceRow) { r.Text = text }))
		want = append(want, fmt.Sprintf("-%.3f s", float64(60000-i*400)/1000))
	}
	ev.Rows = append(ev.Rows, tlJoinedRow(50000, 2, 40000, func(r *runner.EvidenceRow) { r.Text = "stopped long ago" }))
	for i := range 12 {
		ev.Rows = append(ev.Rows, tlRow("console", 14000-i*1000, func(r *runner.EvidenceRow) { r.Source, r.Level, r.Text = "console", "log", fmt.Sprintf("note %02d", i) }))
	}
	ev.Rows = append(ev.Rows, tlRow("step", 0, func(r *runner.EvidenceRow) { r.Step, r.Op = "s4", "assert" }))
	got := tlMarkdownRows(t, ev)
	tlWantRows(t, got, append(want, "note 08", "note 09", "note 10", "note 11", "step started: assert"))
	for i := range 5 {
		tlWantRows(t, got[i:i+1], []string{fmt.Sprintf("missing-%d (×30, last at", i)})
	}
}

// Rows that repeat after the failed step began do not push that step's row out.
func TestTimelineMarkdownKeepsTheFailedStep(t *testing.T) {
	for _, kind := range []string{"step", "text", "measure"} {
		ev := tlConsoleJoinedEvidence()
		ev.Rows = nil
		want := []string{"", "", "", "", "", "", "", "", "", "s4  "}
		for i := range 12 {
			text := fmt.Sprintf("again %02d", i)
			ev.Rows = append(ev.Rows, tlJoinedRow(9000-i*100, 5, int64(1200-i*100), func(r *runner.EvidenceRow) { r.Text = text }))
			if i >= 3 {
				want[i-3] = text
			}
		}
		ev.Rows = append(ev.Rows, tlRow(kind, 5000, func(r *runner.EvidenceRow) { r.Step, r.Op, r.Keys, r.Presses = "s4", "fill", []string{"RIGHT"}, 1 }))
		tlWantRows(t, tlMarkdownRows(t, ev), want)
	}
}

// A failed key step has two rows, its start and the key: both stay, also when only the key is among the last rows.
func TestTimelineMarkdownKeepsTheFailedKey(t *testing.T) {
	for _, stepAt := range []int{9500, 5100} {
		ev := tlConsoleJoinedEvidence()
		ev.Rows = nil
		step := tlRow("step", stepAt, func(r *runner.EvidenceRow) { r.Step, r.Op = "s4", "press_dpad" })
		if stepAt == 9500 {
			ev.Rows = append(ev.Rows, step)
		}
		for i := range 12 {
			ev.Rows = append(ev.Rows, tlJoinedRow(9000-i*100, 5, int64(1200-i*100), func(r *runner.EvidenceRow) { r.Text = fmt.Sprintf("again %02d", i) }))
		}
		var want []string
		first := 3
		if stepAt != 9500 {
			ev.Rows, first = append(ev.Rows, step), 4
		}
		for i := first; i < 12; i++ {
			want = append(want, fmt.Sprintf("again %02d", i))
		}
		if stepAt != 9500 {
			want = append(want, "step started: press_dpad")
		}
		ev.Rows = append(ev.Rows, tlRow("key", 5000, func(r *runner.EvidenceRow) { r.Step, r.Key, r.Confirmed = "s4", "DOWN", tlBool(false) }))
		tlWantRows(t, tlMarkdownRows(t, ev), append(want, "key DOWN"))
	}
}

// Without a joined row the choice is that of 0.1.22: the last 10 rows as they stand, also when the failed step is not one.
func TestTimelineMarkdownWithoutRepeatsKeepsThePlace(t *testing.T) {
	ev := tlConsoleJoinedEvidence()
	ev.Rows = []runner.EvidenceRow{tlRow("step", 3000, func(r *runner.EvidenceRow) { r.Step, r.Op = "s4", "wait" })}
	var want []string
	for i := range 14 {
		text := fmt.Sprintf("line %02d", i)
		ev.Rows = append(ev.Rows, tlRow("console", 1000, func(r *runner.EvidenceRow) { r.Source, r.Level, r.Text = "console", "log", text }))
		if i >= 4 {
			want = append(want, text)
		}
	}
	tlWantRows(t, tlMarkdownRows(t, ev), want)
}

func TestTimelineIncompleteLineFollowsTheCount(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.EN, i18n.AR} {
		tbl := htmlText[lang]
		ev := &runner.Evidence{}
		lines, _ := tlConsoleView(tbl, ev, &runner.ConsoleEvidence{Status: "read", Incomplete: true})
		if len(lines) < 2 || tlPlain(lines[1]) != tbl["tl.c.incomplete"] || tbl["tl.c.incomplete"] == "" {
			t.Errorf("%s: %v", lang, lines)
		}
		lines, _ = tlConsoleView(tbl, ev, &runner.ConsoleEvidence{Status: "read"})
		for _, l := range lines {
			if tlPlain(l) == tbl["tl.c.incomplete"] {
				t.Errorf("%s: the line shows without Incomplete", lang)
			}
		}
	}
}

func tlExtraKey(beforeMs int) runner.EvidenceRow {
	return tlRow("key", beforeMs, func(r *runner.EvidenceRow) { r.Step, r.Key, r.Confirmed = "s4", "DOWN", tlBool(false) })
}

func tlExtraError(beforeMs int, text string) runner.EvidenceRow {
	return tlRow("console", beforeMs, func(r *runner.EvidenceRow) { r.Source, r.Level, r.Text = "console", "error", text })
}

func tlExtraNote(beforeMs int, text string) runner.EvidenceRow {
	return tlRow("console", beforeMs, func(r *runner.EvidenceRow) { r.Source, r.Level, r.Text = "console", "log", text })
}

// tlRepeating is ten errors that repeat until the failure: the last rows of a page that keeps failing.
func tlRepeating() []runner.EvidenceRow {
	var rows []runner.EvidenceRow
	for i := range 10 {
		text := fmt.Sprintf("again %02d", i)
		rows = append(rows, tlJoinedRow(3000-i*100, 5, int64(1000-i*50), func(r *runner.EvidenceRow) { r.Text = text }))
	}
	return rows
}

func tlExtraEvidence(rows ...runner.EvidenceRow) *runner.Evidence {
	ev := tlConsoleJoinedEvidence()
	ev.Rows = rows
	return ev
}

func mustRenderMarkdown(t *testing.T, ev *runner.Evidence, lang i18n.Lang) []byte {
	t.Helper()
	md, err := Render(BuildRecord(run(tlConsoleTest("rows", ev))), "md", RenderOptions{Lang: lang})
	if err != nil {
		t.Fatal(err)
	}
	return md
}

// The last key sent and the first error after it stay in Markdown, 2 rows before ten repeating errors.
func TestTimelineMarkdownAddsTheLastKeyAndTheFirstError(t *testing.T) {
	ev := tlExtraEvidence(append([]runner.EvidenceRow{tlExtraKey(5000), tlExtraError(4900, "first failure")}, tlRepeating()...)...)
	want := []string{"key DOWN", "first failure"}
	for i := range 10 {
		want = append(want, fmt.Sprintf("again %02d", i))
	}
	tlWantRows(t, tlMarkdownRows(t, ev), want)
}

// With 100 rows in between, Markdown still shows 12 rows and one line that says how many it left out.
func TestTimelineMarkdownAddsTheKeyAndErrorAcrossAGap(t *testing.T) {
	rows := []runner.EvidenceRow{tlExtraKey(5000), tlExtraError(4900, "first failure")}
	for i := range 100 {
		rows = append(rows, tlExtraNote(4800-i*10, fmt.Sprintf("note %03d", i)))
	}
	ev := tlExtraEvidence(append(rows, tlRepeating()...)...)
	want := []string{"key DOWN", "first failure", "100 rows not shown"}
	for i := range 10 {
		want = append(want, fmt.Sprintf("again %02d", i))
	}
	tlWantRows(t, tlMarkdownRows(t, ev), want)
}

// One row left out between the key and the error gives the singular form.
func TestTimelineMarkdownGapOfOneRow(t *testing.T) {
	ev := tlExtraEvidence(append([]runner.EvidenceRow{tlExtraKey(5000), tlExtraNote(4950, "between"), tlExtraError(4900, "first failure")}, tlRepeating()...)...)
	want := []string{"key DOWN", "1 row not shown", "first failure"}
	for i := range 10 {
		want = append(want, fmt.Sprintf("again %02d", i))
	}
	tlWantRows(t, tlMarkdownRows(t, ev), want)
}

// When the key and the error are already among the last ten rows, nothing is added and no line is printed.
func TestTimelineMarkdownKeyAndErrorAlreadyShownAddNothing(t *testing.T) {
	rows := []runner.EvidenceRow{tlExtraNote(9000, "old 0"), tlExtraNote(8000, "old 1"), tlExtraKey(1200), tlExtraError(1100, "first failure")}
	want := []string{"key DOWN", "first failure"}
	for i := range 8 {
		text := fmt.Sprintf("late %d", i)
		rows = append(rows, tlExtraNote(1000-i*100, text))
		want = append(want, text)
	}
	ev := tlExtraEvidence(rows...)
	md := string(mustRenderMarkdown(t, ev, i18n.EN))
	tlWantRows(t, tlMarkdownRows(t, ev), want)
	if !strings.Contains(md, "The last 10 of 12 rows; all are in run.json") || strings.Contains(md, "not shown") {
		t.Errorf("Markdown changed although the key and the error are shown:\n%s", md)
	}
}

// Without a key row nothing is added: the last ten rows as they stand.
func TestTimelineMarkdownWithoutKeysAddsNothing(t *testing.T) {
	ev := tlExtraEvidence(append([]runner.EvidenceRow{tlExtraError(9000, "early"), tlExtraNote(8000, "mid")}, tlRepeating()...)...)
	ev.Keys = "off"
	var want []string
	for i := range 10 {
		want = append(want, fmt.Sprintf("again %02d", i))
	}
	md := string(mustRenderMarkdown(t, ev, i18n.EN))
	tlWantRows(t, tlMarkdownRows(t, ev), want)
	if strings.Contains(md, "not shown") || !strings.Contains(md, "The last 10 of 12 rows; all are in run.json") {
		t.Errorf("Markdown without keys:\n%s", md)
	}
}

func TestTimelineMarkdownAddedRowsInArabic(t *testing.T) {
	rows := []runner.EvidenceRow{tlExtraKey(5000), tlExtraError(4900, "first failure")}
	for i := range 100 {
		rows = append(rows, tlExtraNote(4800-i*10, fmt.Sprintf("note %03d", i)))
	}
	md := string(mustRenderMarkdown(t, tlExtraEvidence(append(rows, tlRepeating()...)...), i18n.AR))
	for _, want := range []string{"… لم يُعرض 100 من الصفوف", "آخر 10 من 112 صفاً، وقبلها آخر مفتاح أو نص أُرسل وأول خطأ بعده إن لم يكونا بينها؛ وكلها في run.json وتقرير HTML."} {
		if !strings.Contains(md, want) {
			t.Errorf("Arabic Markdown lacks %q:\n%s", want, md)
		}
	}
}
