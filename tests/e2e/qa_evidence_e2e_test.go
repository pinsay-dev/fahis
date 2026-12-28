//go:build e2e && !windows

package e2e

import (
	"fmt"
	"html"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/runner"
)

const evidenceQAMissing = "missing-element"

// evidenceQACase is one test file run against a fresh browser.
type evidenceQACase struct {
	query  string // of examples/tv-evidence
	steps  func(*tbSteps)
	after  string // finally, and any other top-level section
	extra  []string
	config string // the privacy object; "" is evidencePrivacyOn
}

func (c evidenceQACase) run(t *testing.T, rig *tbRig) (evidenceRun, string) {
	t.Helper()
	port := startEvidencePage(t, c.query)
	config := c.config
	if config == "" {
		config = evidencePrivacyOn
	}
	dir := evidenceProject(t, "http://127.0.0.1:"+port, config)
	s := &tbSteps{}
	c.steps(s)
	file := writeEvidenceTest(t, dir, "qa.fahis.yaml", "evidence qa", s, c.after)
	r := runEvidence(t, rig, dir, file, c.extra...)
	rig.noToolCalls()
	return r, dir
}

// onAndOff runs the case with the setting on and off, each on a fresh browser, and wants the same verdict, codes, steps
// and finally, an attempt at most 2 s longer, and no evidence with the setting off. It returns the run with it on
// and its project folder.
func (c evidenceQACase) onAndOff(t *testing.T, rig *tbRig) (evidenceRun, string) {
	t.Helper()
	on, dir := c.run(t, rig)
	c.config = evidencePrivacyOff
	off, _ := c.run(t, rig)
	if strings.Contains(off.raw, `"evidence"`) {
		t.Errorf("failureKeys off: run.json holds evidence: %s", off.raw)
	}
	if on.res.code != off.res.code {
		t.Errorf("exit code %d with the setting on, %d off", on.res.code, off.res.code)
	}
	if a, b := evidenceOutcome(t, on), evidenceOutcome(t, off); a != b {
		t.Errorf("the outcome differs:\non:  %s\noff: %s", a, b)
	}
	if a, b := on.rec.Tests[0].CleanupError, off.rec.Tests[0].CleanupError; a != b {
		t.Errorf("the clean-up error differs:\non:  %s\noff: %s", a, b)
	}
	onMs, offMs := on.attempt(t).DurationMs, off.attempt(t).DurationMs
	t.Logf("the last attempt took %d ms with the setting on, %d ms off", onMs, offMs)
	if onMs > offMs+2000 {
		t.Errorf("the attempt took %d ms with the setting on, %d ms off: over 2 s more", onMs, offMs)
	}
	return on, dir
}

// evidenceQAReport is what `fahis report` makes of the run afterwards.
func evidenceQAReport(t *testing.T, rig *tbRig, dir string, r evidenceRun, format, lang string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), "report."+format)
	res := rig.run(dir, "report", r.rec.RunID, "--format", format, "--out", out, "--output", r.out, "--lang", lang)
	if res.code != 0 {
		t.Fatalf("report %s %s: exit %d\n%s\n%s", format, lang, res.code, res.stdout, res.stderr)
	}
	return readText(t, out)
}

var (
	evidenceQATag = regexp.MustCompile(`<[^>]*>`)
	evidenceQADiv = regexp.MustCompile(`</?div\b`)
)

// evidenceQATimeline is the timeline of an HTML report, as markup.
func evidenceQATimeline(t *testing.T, page string) string {
	t.Helper()
	_, rest, ok := strings.Cut(page, `<div class="timeline">`)
	end, open := -1, 1 // a line's places are blocks of their own
	for _, p := range evidenceQADiv.FindAllStringIndex(rest, -1) {
		if rest[p[0]+1] == '/' {
			open--
		} else {
			open++
		}
		if open == 0 {
			end = p[0]
			break
		}
	}
	if !ok || end < 0 || strings.Contains(rest, `<div class="timeline">`) {
		t.Fatalf("the HTML report does not hold exactly one timeline")
	}
	return rest[:end]
}

// evidenceQAText is markup as a reader sees it.
func evidenceQAText(markup string) string {
	return html.UnescapeString(evidenceQATag.ReplaceAllString(markup, ""))
}

// evidenceQAMarkdownRows are the rows between the fences of a Markdown report's timeline.
func evidenceQAMarkdownRows(t *testing.T, md string) []string {
	t.Helper()
	_, rest, ok := strings.Cut(md, "```text\n")
	block, _, end := strings.Cut(rest, "\n```\n")
	if !ok || !end {
		t.Fatalf("no timeline block in the Markdown report:\n%s", md)
	}
	return strings.Split(block, "\n")
}

func evidenceQAHolds(t *testing.T, what, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("%s does not hold %q:\n%s", what, w, text)
		}
	}
}

func evidenceQAKeys(ev *runner.Evidence) []runner.EvidenceRow {
	var rows []runner.EvidenceRow
	for _, r := range ev.Rows {
		if r.Kind == "key" {
			rows = append(rows, r)
		}
	}
	return rows
}

// Attempt 1 fails, its finally presses SELECT, which sets the page's status to done, so attempt 2 passes.
func TestEvidenceQARetryThatPasses(t *testing.T) {
	skipWithoutChrome(t)
	rig := newTBRig(t)
	r, _ := evidenceQACase{
		query: "mode=plain",
		steps: func(s *tbSteps) {
			s.dpad("RIGHT")
			s.assert(predText("status", "done"))
		},
		after: "finally:\n  - id: fin\n    press_dpad: {key: SELECT}\n",
		extra: []string{"--retries", "1"},
	}.onAndOff(t, rig)
	tr := r.rec.Tests[0]
	if r.res.code != 1 || tr.Result != runner.Flaky || len(tr.Attempts) != 2 { // docs/en/cli.md: a flaky result exits 1
		t.Fatalf("exit %d, result %s, %d attempts, want 1, flaky, 2\n%s", r.res.code, tr.Result, len(tr.Attempts), r.raw)
	}
	ev := tr.Attempts[0].Evidence
	if ev == nil || ev.StepID != "s2" || ev.Counts.Keys != 1 {
		t.Fatalf("the failed attempt's evidence = %+v", ev)
	}
	if keys := evidenceQAKeys(ev); len(keys) != 1 || keys[0].Key != "RIGHT" {
		t.Errorf("key rows = %+v, want RIGHT only", keys)
	}
	if tr.Attempts[1].Evidence != nil {
		t.Errorf("the passed attempt has evidence: %+v", tr.Attempts[1].Evidence)
	}
}

func TestEvidenceQAExpectedFailure(t *testing.T) {
	skipWithoutChrome(t)
	rig := newTBRig(t)
	r, _ := evidenceQACase{
		query: "mode=plain",
		steps: func(s *tbSteps) {
			s.dpad("RIGHT")
			s.assert(predExists(evidenceQAMissing))
		},
		after: "expect: {result: failed, step: s2}\n",
	}.onAndOff(t, rig)
	if r.res.code != 0 || r.rec.Tests[0].Result != runner.Passed {
		t.Fatalf("exit %d, result %s, want 0, passed\n%s", r.res.code, r.rec.Tests[0].Result, r.raw)
	}
	if ev := r.evidence(t); ev.StepID != "s2" || ev.Counts.Keys != 1 {
		t.Errorf("evidence = %+v", ev)
	}
}

// Every step passes, then the page hangs: the test's time ends in the end check. The page stays hung for the whole
// attempt and there is no finally to wait for it, so time added to the attempt cannot hide in that wait.
func TestEvidenceQAHungPageEndCheck(t *testing.T) {
	skipWithoutChrome(t)
	rig := newTBRig(t)
	r, _ := evidenceQACase{
		query: "mode=hang&n=20000",
		steps: func(s *tbSteps) {
			s.assert(predExists("grid"))
			s.dpad("SELECT")
		},
		extra: []string{"--timeout", "6s"},
	}.onAndOff(t, rig)
	if r.res.code == 0 {
		t.Fatalf("exit 0, want a failed run\n%s", r.raw)
	}
	ev := r.evidence(t)
	keys := evidenceQAKeys(ev)
	if ev.StepID != "end-check" || ev.Counts.Keys != 1 || len(keys) != 1 || keys[0].Key != "SELECT" {
		t.Errorf("evidence = %+v", ev)
	}
}

// The page hangs in SELECT's own handler, so the browser does not reply to that key before the test's time ends.
func TestEvidenceQAKeyWithoutReply(t *testing.T) {
	skipWithoutChrome(t)
	rig := newTBRig(t)
	r, dir := evidenceQACase{
		query: "mode=busy&n=12000",
		steps: func(s *tbSteps) {
			s.dpad("RIGHT")
			s.dpad("SELECT")
			s.assert(predExists("grid"))
		},
		after: evidenceFinallyLeft,
		extra: []string{"--timeout", "6s"},
	}.onAndOff(t, rig)
	ev := r.evidence(t)
	if r.res.code == 0 || ev.StepID != "s2" || ev.Counts.Keys != 1 || ev.Counts.NotConfirmed != 1 {
		t.Fatalf("exit %d, evidence = %+v", r.res.code, ev)
	}
	keys := evidenceQAKeys(ev)
	if len(keys) != 2 || keys[1].Key != "SELECT" || keys[1].Confirmed == nil || *keys[1].Confirmed || keys[1].ReplyMs != nil {
		t.Errorf("key rows = %+v, want SELECT not confirmed and without a reply time", keys)
	}
	page := evidenceQAText(evidenceQATimeline(t, evidenceQAReport(t, rig, dir, r, "html", "en")))
	md := evidenceQAReport(t, rig, dir, r, "md", "en")
	for what, text := range map[string]string{"HTML": page, "Markdown": md} {
		evidenceQAHolds(t, what, text, "Keys sent: 1; not confirmed: 1", "key sent: RIGHT", "key SELECT: not confirmed")
		if strings.Contains(text, "key sent: SELECT") {
			t.Errorf("%s says SELECT was sent:\n%s", what, text)
		}
	}
	evidenceQAHolds(t, "JUnit", evidenceQAReport(t, rig, dir, r, "junit", "en"), "before the failure: 1 key sent, 1 not confirmed")
}

func TestEvidenceQAOver200Keys(t *testing.T) {
	skipWithoutChrome(t)
	rig := newTBRig(t)
	r, dir := evidenceQACase{
		query: "mode=plain",
		steps: func(s *tbSteps) {
			s.add("repeat: {times: 70, steps: [{id: in, repeat: {times: 3, steps: [{id: k, press_dpad: {key: RIGHT, repeat: 2}}]}}]}")
			s.assert(predExists(evidenceQAMissing))
		},
	}.run(t, rig)
	ev := r.evidence(t)
	keys := evidenceQAKeys(ev)
	if ev.Counts.Keys != 420 || ev.Cut == nil || ev.Cut.KeyRows != 10 || len(keys) != 200 {
		t.Fatalf("counts %+v, cut %+v, %d key rows, want 420 keys, 10 cut, 200 rows", ev.Counts, ev.Cut, len(keys))
	}
	if first, last := keys[0].Step, keys[199].Step; first != "s1[4]/in[2]/k" || last != "s1[70]/in[3]/k" {
		t.Errorf("the rows run from %s to %s, want the last 200", first, last)
	}
	page := evidenceQAText(evidenceQATimeline(t, evidenceQAReport(t, rig, dir, r, "html", "en")))
	md := evidenceQAReport(t, rig, dir, r, "md", "en")
	for what, text := range map[string]string{"HTML": page, "Markdown": md} {
		evidenceQAHolds(t, what, text, "Keys sent: 420; not confirmed: 0", "10 older keys, text entries and measurements not shown",
			fmt.Sprintf("%d older step starts not shown", ev.Cut.StepRows))
	}
	if n := strings.Count(page, "key sent: RIGHT ×2"); n != 200 {
		t.Errorf("the HTML shows %d key rows, want 200", n)
	}
}

// One failed run with every kind of key and text command, inside blocks too, and all its reports.
func TestEvidenceQAReportsOfAFailedRun(t *testing.T) {
	skipWithoutChrome(t)
	rig := newTBRig(t)
	typed := "zq8-" + strings.Repeat("typed-", 100) + "x7" // 606 characters
	r, dir := evidenceQACase{
		query: "mode=plain",
		steps: func(s *tbSteps) {
			s.dpadN("RIGHT", 2)
			s.fill("name", typed)
			s.erase("name", 3)
			s.pressKey("backspace")
			s.add("repeat: {times: 2, steps: [{id: k, press_dpad: {key: LEFT}}]}")
			s.add("run_flow: {steps: [{id: k, press_key: {key: enter}}]}")
			s.assert(predExists(evidenceQAMissing))
		},
		after: evidenceFinallyLeft,
		extra: []string{"--report", "junit,html,md"},
	}.run(t, rig)
	ev := r.evidence(t)
	var got []string
	for _, row := range ev.Rows {
		if row.Kind == "step" {
			continue
		}
		if row.Confirmed == nil || !*row.Confirmed || row.ReplyMs == nil {
			t.Errorf("not confirmed: %+v", row)
		}
		got = append(got, fmt.Sprintf("%s %s %s%s %d", row.Step, row.Kind, row.Op, row.Key, row.Repeat))
	}
	want := []string{"s1 key RIGHT 2", "s2 text fill 0", "s3 text erase_text 0", "s4 key DEL 0", "s5[1]/k key LEFT 0", "s5[2]/k key LEFT 0", "s6/k key ENTER 0"}
	if !slices.Equal(got, want) {
		t.Errorf("rows = %q, want %q", got, want)
	}
	if ev.StepID != "s7" || ev.Counts.Keys != 6 || ev.Counts.NotConfirmed != 0 {
		t.Errorf("evidence = %+v", ev)
	}

	pages := map[string]string{}
	md := map[string]string{}
	for _, lang := range []string{"en", "ar"} {
		pages[lang] = evidenceQAReport(t, rig, dir, r, "html", lang)
		md[lang] = evidenceQAReport(t, rig, dir, r, "md", lang)
	}
	junit := html.UnescapeString(evidenceQAReport(t, rig, dir, r, "junit", "en"))
	for what, text := range map[string]string{"html en": pages["en"], "html ar": pages["ar"], "md en": md["en"], "md ar": md["ar"],
		"junit": junit, "json": evidenceQAReport(t, rig, dir, r, "json", "en")} {
		if strings.Contains(text, typed[:12]) {
			t.Errorf("fahis report %s holds the typed text", what)
		}
	}
	if hit := filesHolding(t, r.out, typed[:12]); len(hit) > 0 || strings.Contains(r.res.stdout+r.res.stderr, typed[:12]) {
		t.Errorf("the typed text is in the output or in %v", hit)
	}
	for _, st := range r.attempt(t).Steps {
		if s := fmt.Sprint(st.Message, st.Expected, st.Actual, st.Detail); st.ID == "s2" && strings.Contains(s, "606") {
			t.Errorf("the fill step tells the length: %s", s)
		}
	}

	// The whole row of a fill is fixed: neither the text nor its length has a place in it.
	fill := regexp.MustCompile(`<bdi dir="ltr">s2</bdi></td><td>text sent \(not shown\), the browser replied in (<bdi dir="ltr">\d+</bdi> ms|under 1 ms)</td></tr>`)
	if en := evidenceQATimeline(t, pages["en"]); !fill.MatchString(en) {
		t.Errorf("no such row of the fill in the HTML:\n%s", en)
	}
	if rows := evidenceQAMarkdownRows(t, md["en"]); len(ev.Rows) <= 10 || len(rows) != 10 {
		t.Errorf("Markdown shows %d of %d rows, want the last 10 of more", len(rows), len(ev.Rows))
	}
	evidenceQAHolds(t, "Markdown", md["en"], "Keys sent: 6; not confirmed: 0", fmt.Sprintf("The last 10 of %d rows", len(ev.Rows)))

	evidenceQAHolds(t, "JUnit", junit, "before the failure: 6 keys sent\n")
	for _, no := range []string{"RIGHT", "LEFT", "ENTER", "DEL"} {
		if strings.Contains(junit, no) {
			t.Errorf("JUnit names the key %s:\n%s", no, junit)
		}
	}

	if !strings.Contains(pages["ar"], `<html lang="ar" dir="rtl">`) {
		t.Errorf("the Arabic page is not right to left")
	}
	ar := evidenceQATimeline(t, pages["ar"])
	evidenceQAHolds(t, "Arabic HTML", ar, `أُرسل المفتاح: <bdi dir="ltr">RIGHT ×2</bdi>`, `أُرسل المفتاح: <bdi dir="ltr">ENTER</bdi>`,
		`<bdi dir="ltr">s5[2]/k</bdi>`, "أُرسل نص (لا يُعرض)", "أُرسل طلب مسح")
}

func TestEvidenceQAFailureOnlyInFinally(t *testing.T) {
	skipWithoutChrome(t)
	rig := newTBRig(t)
	r, _ := evidenceQACase{
		query: "mode=plain",
		steps: func(s *tbSteps) {
			s.dpad("RIGHT")
			s.assert(predFocused("card-1"))
		},
		after: "finally:\n  - id: fin\n    press_dpad: {key: HOME}\n",
	}.run(t, rig)
	if r.res.code == 0 || r.rec.Tests[0].CleanupError == "" {
		t.Fatalf("exit %d, clean-up error %q, want a failed finally\n%s", r.res.code, r.rec.Tests[0].CleanupError, r.raw)
	}
	if strings.Contains(r.raw, `"evidence"`) {
		t.Errorf("a failure only in finally has evidence: %s", r.raw)
	}
}
