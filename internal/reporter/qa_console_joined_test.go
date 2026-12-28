package reporter

import (
	"bytes"
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/i18n"
	"github.com/pinsay-dev/fahis/internal/runner"
)

// qaJoinedEvidence: 2 joined rows and 5 of one line stand for 154 lines, 9 are not shown; 160 of the 163 are errors.
func qaJoinedEvidence(step string) *runner.Evidence {
	ev := tlConsoleJoinedEvidence()
	ev.StepID = step
	ev.Counts = runner.EvidenceCounts{Keys: 1, PageErrors: 160, ConsoleLines: 163}
	ev.Cut = &runner.EvidenceCut{ConsoleLines: 9, EarlierLines: 4, EarlierErrors: 2, TooLong: 3}
	ev.Rows = append(ev.Rows[:1:1], tlJoinedRow(1400, 31, 200, func(r *runner.EvidenceRow) { r.Text = "once more" }))
	for i := range 5 {
		ev.Rows = append(ev.Rows, tlRow("console", 100-i, func(r *runner.EvidenceRow) { r.Source, r.Level, r.Text = "console", "log", fmt.Sprint("single ", i) }))
	}
	return ev
}

var (
	qaTag    = regexp.MustCompile(`<[^>]*>`)
	qaCounts = map[i18n.Lang][2]*regexp.Regexp{
		i18n.EN: {regexp.MustCompile(`Page errors: (\d+); console lines: (\d+)`), regexp.MustCompile(`(\d+) older lines not shown`)},
		i18n.AR: {regexp.MustCompile(`أخطاء الصفحة: (\d+)؛ أسطر الكونسول: (\d+)`), regexp.MustCompile(`لم يُعرض (\d+) من الأسطر الأقدم`)},
	}
	qaTimes = regexp.MustCompile(`\(×(\d+)[,،]`)
)

// A reader who adds up a report gets its own total, the same in every format, also for a flaky test and for a failure
// that was expected. AC 9, 11, 16.
func TestQAJoinedReportsSayTheSameNumbers(t *testing.T) {
	flaky, expected := tlFlakyTest(), tlExpectedTest()
	flaky.Attempts[0].Evidence, expected.Attempts[0].Evidence = qaJoinedEvidence("a1"), qaJoinedEvidence("bad")
	for name, tr := range map[string]runner.TestResult{"failed": tlConsoleTest("joined", qaJoinedEvidence("s4")), "flaky": flaky, "expected": expected} {
		rec := BuildRecord(run(tr))
		number := func(s string) int {
			n, err := strconv.Atoi(s)
			if err != nil {
				t.Fatal(err)
			}
			return n
		}
		for lang, re := range qaCounts {
			for _, format := range []string{"html", "md"} {
				what := fmt.Sprintf("%s %s %s", name, format, lang)
				b, err := Render(rec, format, RenderOptions{Lang: lang})
				if err != nil {
					t.Fatal(err)
				}
				text := string(b)
				if format == "html" {
					text = html.UnescapeString(qaTag.ReplaceAllString(string(timelineHTML(b)), ""))
				}
				total, cut, joined := re[0].FindStringSubmatch(text), re[1].FindStringSubmatch(text), qaTimes.FindAllStringSubmatch(text, -1)
				if total == nil || cut == nil {
					t.Errorf("%s has no counts:\n%s", what, text)
					continue
				}
				sum := number(cut[1]) + strings.Count(text, "single ")
				for _, m := range joined {
					sum += number(m[1])
				}
				if len(joined) != 2 || sum != 163 || number(total[2]) != 163 || number(total[1]) != 160 {
					t.Errorf("%s: %d joined rows; rows and lines not shown make %d, the report says %s lines and %s errors", what, len(joined), sum, total[2], total[1])
				}
			}
		}
		x, err := RenderJUnit(rec)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(x, []byte("before the failure: 1 key sent, 160 page errors")) {
			t.Errorf("%s: JUnit does not say 160 page errors:\n%s", name, x)
		}
	}
}

// fahis report of a record written before lines were joined: three equal rows stay three, and the record stays as it is. AC 15.
func TestQAJoinedNotInAnOldRecord(t *testing.T) {
	ev := tlConsoleJoinedEvidence()
	ev.Counts = runner.EvidenceCounts{PageErrors: 3, ConsoleLines: 3}
	ev.Rows = nil
	for i := range 3 {
		ev.Rows = append(ev.Rows, tlRow("console", 900-300*i, func(r *runner.EvidenceRow) { r.Source, r.Level, r.Text = "console", "error", "retry failed" }))
	}
	old, err := Render(BuildRecord(run(tlConsoleTest("old", ev))), "json", RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"count", "lastAt", "lastBeforeFailureMs", "incomplete"} {
		if bytes.Contains(old, []byte(strconv.Quote(field)+":")) {
			t.Fatalf("the record is not one of 0.1.22, it has %s", field)
		}
	}
	rec, err := ParseRecord(bytes.NewReader(old))
	if err != nil {
		t.Fatal(err)
	}
	for _, lang := range []i18n.Lang{i18n.EN, i18n.AR} {
		for _, format := range []string{"html", "md"} {
			b, err := Render(rec, format, RenderOptions{Lang: lang})
			if err != nil {
				t.Fatal(err)
			}
			if n := bytes.Count(b, []byte("retry failed")); n != 3 || bytes.Contains(b, []byte("×")) {
				t.Errorf("%s %s shows the line %d times, want 3 rows without a count", format, lang, n)
			}
		}
	}
	again, err := Render(rec, "json", RenderOptions{})
	if err != nil || !bytes.Equal(again, old) {
		t.Errorf("the record changed (%v):\n%s", err, again)
	}
}
