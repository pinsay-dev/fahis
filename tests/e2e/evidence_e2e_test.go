//go:build e2e && !windows

package e2e

import (
	"encoding/json"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/reporter"
	"github.com/pinsay-dev/fahis/internal/runner"
)

const (
	evidencePage        = "tv-evidence"
	evidencePrivacyOn   = `{"failureScreenshots":"masked","screenshots":"masked"}`
	evidencePrivacyOff  = `{"failureScreenshots":"masked","screenshots":"masked","failureKeys":"off"}`
	evidenceFinallyLeft = "finally:\n  - id: fin\n    press_dpad: {key: LEFT}\n"
)

// startEvidencePage starts headless Chrome on examples/tv-evidence with query and returns its DevTools port.
func startEvidencePage(t *testing.T, query string) string {
	t.Helper()
	page := url.URL{Scheme: "file", Path: filepath.Join(repoRoot(t), "examples", evidencePage, "index.html"), RawQuery: query}
	return startPageChrome(t, page, `document.body && document.body.getAttribute("data-ready")`, "1")
}

// evidenceProject writes a project folder with one Tizen browser target "tv" and privacy as the privacy object.
func evidenceProject(t *testing.T, devtools, privacy string) string {
	t.Helper()
	dir := t.TempDir()
	cfg := `{"schemaVersion":1,"language":"en","allowedApps":["FahisDemo0.demoweb"],` +
		`"privacy":` + privacy + `,` +
		`"targets":{"tv":{"platform":"tizen","app":"FahisDemo0.demoweb","devtools":` + jsonQ(devtools) + `,"page":` + jsonQ(evidencePage) + `}}}`
	if err := os.WriteFile(filepath.Join(dir, "fahis.config.json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// writeEvidenceTest writes a validated test file with the given steps and, when not empty, a finally section.
func writeEvidenceTest(t *testing.T, dir, file, name string, s *tbSteps, finally string) string {
	t.Helper()
	doc := "schemaVersion: 1\nstatus: validated\nname: " + jsonQ(name) + "\nplatforms: [tizen]\napp:\n  tizen: FahisDemo0.demoweb\n" +
		"setup:\n  reset: none\n  launch: true\nsteps:\n" + s.b.String() + finally
	if err := os.WriteFile(filepath.Join(dir, file), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

type evidenceRun struct {
	out string
	res tbResult
	raw string
	rec *reporter.Record
}

func runEvidence(t *testing.T, rig *tbRig, dir, file string, extra ...string) evidenceRun {
	t.Helper()
	out := t.TempDir()
	args := append([]string{"run", file, "--target", "tv", "--report", "json", "--output", out}, extra...)
	res := rig.run(dir, args...)
	raw, _ := readRun(t, out)
	rec, err := reporter.ParseRecord(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("run.json: %v\n%s\n%s", err, res.stdout, res.stderr)
	}
	if len(rec.Tests) != 1 || len(rec.Tests[0].Attempts) == 0 {
		t.Fatalf("run.json holds %d tests and %d attempts\n%s\n%s", len(rec.Tests), len(rec.Tests[0].Attempts), res.stdout, res.stderr)
	}
	return evidenceRun{out: out, res: res, raw: raw, rec: rec}
}

// attempt is the last attempt of the one test.
func (r evidenceRun) attempt(t *testing.T) reporter.Attempt {
	t.Helper()
	at := r.rec.Tests[0].Attempts
	return at[len(at)-1]
}

// evidence is the failed attempt's evidence; it stops the test when the attempt has none.
func (r evidenceRun) evidence(t *testing.T) *runner.Evidence {
	t.Helper()
	ev := r.attempt(t).Evidence
	if ev == nil {
		t.Fatalf("the attempt has no evidence\n%s\n%s\n%s", r.res.stdout, r.res.stderr, r.raw)
	}
	return ev
}

// filesHolding returns every file under dir whose bytes hold needle.
func filesHolding(t *testing.T, dir, needle string) []string {
	t.Helper()
	var found []string
	if err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if strings.Contains(string(b), needle) {
			found = append(found, p)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return found
}

func TestEvidenceKeysSentBeforeFailure(t *testing.T) {
	skipWithoutChrome(t)
	port := startEvidencePage(t, "mode=plain")
	if got := evalSpeedPage(t, port, `document.title`); got != "tv-evidence plain" {
		t.Fatalf("title = %q, want %q", got, "tv-evidence plain")
	}
	rig := newTBRig(t)
	dir := evidenceProject(t, "http://127.0.0.1:"+port, evidencePrivacyOn)
	const fillText = "zq7-fill-text-91x"
	s := &tbSteps{}
	s.dpad("RIGHT")
	s.dpadN("RIGHT", 2)
	s.dpad("SELECT")
	s.fill("name", fillText)
	s.assert(predExists("missing-element"))
	file := writeEvidenceTest(t, dir, "keys.fahis.yaml", "evidence keys", s, evidenceFinallyLeft)
	r := runEvidence(t, rig, dir, file)
	rig.noToolCalls()
	if r.res.code == 0 || r.rec.ExitCode == 0 || r.rec.Tests[0].Result != runner.Failed {
		t.Fatalf("exit %d (record %d), result %s, want a failed run\n%s\n%s", r.res.code, r.rec.ExitCode, r.rec.Tests[0].Result, r.res.stdout, r.res.stderr)
	}

	at := r.attempt(t)
	ev := r.evidence(t)
	if ev.StepID != "s5" || ev.Keys != "on" || ev.Counts.Keys != 4 || ev.Counts.NotConfirmed != 0 || ev.Cut != nil {
		t.Fatalf("evidence = %+v", ev)
	}
	want := []struct {
		kind, step, op, key string
		repeat              int
		reply               bool
	}{
		{"step", "s1", "press_dpad", "", 0, false},
		{"key", "s1", "", "RIGHT", 0, true},
		{"step", "s2", "press_dpad", "", 0, false},
		{"key", "s2", "", "RIGHT", 2, true},
		{"step", "s3", "press_dpad", "", 0, false},
		{"key", "s3", "", "SELECT", 0, true},
		{"text", "s4", "fill", "", 0, true},
		{"step", "s5", "assert", "", 0, false},
	}
	if len(ev.Rows) != len(want) {
		t.Fatalf("%d rows, want %d: %+v", len(ev.Rows), len(want), ev.Rows)
	}
	start := at.StartedAt
	end := start.Add(time.Duration(at.DurationMs) * time.Millisecond)
	if ev.FailedAt.Before(start) || ev.FailedAt.After(end) {
		t.Errorf("failedAt %v is outside the attempt %v to %v", ev.FailedAt, start, end)
	}
	for i, w := range want {
		row := ev.Rows[i]
		if row.Kind != w.kind || row.Step != w.step || row.Op != w.op || row.Key != w.key || row.Repeat != w.repeat {
			t.Errorf("row %d = %+v, want kind %q step %q op %q key %q repeat %d", i, row, w.kind, w.step, w.op, w.key, w.repeat)
		}
		if row.At.Before(start) || row.At.After(end) {
			t.Errorf("row %d time %v is outside the attempt %v to %v", i, row.At, start, end)
		}
		if row.BeforeMs < 0 {
			t.Errorf("row %d beforeFailureMs = %d", i, row.BeforeMs)
		}
		if got, wantMs := ev.FailedAt.Sub(row.At).Milliseconds(), row.BeforeMs; got < wantMs-1 || got > wantMs+1 {
			t.Errorf("row %d beforeFailureMs = %d, failedAt-row = %d ms", i, wantMs, got)
		}
		if i > 0 && row.At.Before(ev.Rows[i-1].At) {
			t.Errorf("row %d is older than row %d: %+v", i, i-1, ev.Rows)
		}
		if i > 0 && row.BeforeMs > ev.Rows[i-1].BeforeMs {
			t.Errorf("row %d beforeFailureMs = %d is larger than row %d's %d", i, row.BeforeMs, i-1, ev.Rows[i-1].BeforeMs)
		}
		if w.reply {
			if row.Confirmed == nil || !*row.Confirmed || row.ReplyMs == nil || *row.ReplyMs < 0 {
				t.Errorf("row %d is not a confirmed reply in time: %+v", i, row)
			}
		} else if row.Confirmed != nil || row.ReplyMs != nil {
			t.Errorf("step row %d holds a confirmation or reply: %+v", i, row)
		}
	}
	for _, row := range ev.Rows {
		if row.Kind == "key" && row.Key == "LEFT" {
			t.Errorf("the finally key is listed: %+v", row)
		}
		if row.Step == "fin" {
			t.Errorf("the finally step is listed: %+v", row)
		}
	}
	finallySeen := false
	for _, st := range at.Steps {
		if st.ID == "fin" && st.Cleanup && st.Status == runner.StepPassed && st.Op == "press_dpad" {
			finallySeen = true
		}
	}
	if !finallySeen {
		t.Errorf("no passed finally LEFT step in run.json: %+v", at.Steps)
	}

	if hit := filesHolding(t, filepath.Join(r.out, r.rec.RunID), fillText); len(hit) > 0 {
		t.Errorf("the fill text is in run files: %v", hit)
	}
	if strings.Contains(r.res.stdout+r.res.stderr, fillText) {
		t.Errorf("the fill text is in the output:\n%s\n%s", r.res.stdout, r.res.stderr)
	}
	if got := evalSpeedPage(t, port, `document.activeElement ? document.activeElement.id : ""`); got != "card-2" {
		t.Errorf("after finally LEFT the focused element is %q, want card-2", got)
	}
	if got := evalSpeedPage(t, port, `document.getElementById("status").textContent`); got != "done" {
		t.Errorf("status = %q, want done", got)
	}
}

func TestEvidenceBusyPageReply(t *testing.T) {
	skipWithoutChrome(t)
	port := startEvidencePage(t, "mode=busy")
	rig := newTBRig(t)
	dir := evidenceProject(t, "http://127.0.0.1:"+port, evidencePrivacyOn)
	s := &tbSteps{}
	s.dpad("SELECT")
	s.assert(predExists("missing-element"))
	file := writeEvidenceTest(t, dir, "busy.fahis.yaml", "evidence busy", s, evidenceFinallyLeft)
	r := runEvidence(t, rig, dir, file)
	rig.noToolCalls()
	ev := r.evidence(t)
	var selectRow *runner.EvidenceRow
	for i := range ev.Rows {
		if ev.Rows[i].Kind == "key" && ev.Rows[i].Key == "SELECT" {
			selectRow = &ev.Rows[i]
		}
	}
	if selectRow == nil {
		t.Fatalf("no SELECT key row: %+v", ev.Rows)
	}
	if selectRow.Confirmed == nil || !*selectRow.Confirmed || selectRow.ReplyMs == nil {
		t.Fatalf("SELECT row is not a confirmed reply: %+v", *selectRow)
	}
	if *selectRow.ReplyMs < 800 {
		t.Errorf("SELECT replyMs = %d, want at least 800", *selectRow.ReplyMs)
	}
}

func TestEvidenceFocusInFrame(t *testing.T) {
	skipWithoutChrome(t)
	port := startEvidencePage(t, "mode=frame")
	rig := newTBRig(t)
	dir := evidenceProject(t, "http://127.0.0.1:"+port, evidencePrivacyOn)
	s := &tbSteps{}
	s.dpad("RIGHT")
	s.assert(predExists("missing-element"))
	file := writeEvidenceTest(t, dir, "frame.fahis.yaml", "evidence frame", s, evidenceFinallyLeft)
	r := runEvidence(t, rig, dir, file)
	rig.noToolCalls()
	if got := evalSpeedPage(t, port, `document.getElementById("seen").textContent`); got != "0" {
		t.Fatalf("the page saw %s keys, want 0", got)
	}
	ev := r.evidence(t)
	var keyRow *runner.EvidenceRow
	for i := range ev.Rows {
		if ev.Rows[i].Kind == "key" && ev.Rows[i].Key == "RIGHT" {
			keyRow = &ev.Rows[i]
		}
	}
	if keyRow == nil || keyRow.Confirmed == nil || !*keyRow.Confirmed {
		t.Fatalf("the key is not confirmed: %+v", ev.Rows)
	}
	sentence := map[string]string{
		"en": "Whether the page or app received or handled it is unknown.",
		"ar": "ولا يُعرف هل استلمته الصفحة أو التطبيق أو تعامل معه.",
	}
	for _, lang := range []string{"en", "ar"} {
		for _, format := range []string{"html", "md"} {
			out := filepath.Join(t.TempDir(), lang+"."+format)
			rep := rig.run(dir, "report", r.rec.RunID, "--format", format, "--out", out, "--output", r.out, "--lang", lang)
			if rep.code != 0 {
				t.Fatalf("report %s %s: exit %d\n%s\n%s", lang, format, rep.code, rep.stdout, rep.stderr)
			}
			text := readText(t, out)
			if !strings.Contains(text, sentence[lang]) {
				t.Errorf("report %s (%s) does not hold the sentence %q", format, lang, sentence[lang])
			}
		}
	}
}

func TestEvidenceMeasureRow(t *testing.T) {
	skipWithoutChrome(t)
	port := startEvidencePage(t, "mode=plain")
	rig := newTBRig(t)
	dir := evidenceProject(t, "http://127.0.0.1:"+port, evidencePrivacyOn)
	s := &tbSteps{}
	s.add("measure_response: {keys: [RIGHT], presses: 5, in: {resourceId: grid}}")
	s.assert(predExists("missing-element"))
	file := writeEvidenceTest(t, dir, "measure.fahis.yaml", "evidence measure", s, evidenceFinallyLeft)
	r := runEvidence(t, rig, dir, file)
	rig.noToolCalls()
	ev := r.evidence(t)
	var measures []runner.EvidenceRow
	for _, row := range ev.Rows {
		if row.Kind == "measure" {
			measures = append(measures, row)
		}
		if row.Kind == "step" && row.Step == "s1" {
			t.Errorf("the measure step still has a step row: %+v", row)
		}
		if row.Kind == "key" {
			t.Errorf("a measure step listed a key row: %+v", row)
		}
	}
	if len(measures) != 1 {
		t.Fatalf("%d measure rows, want 1: %+v", len(measures), ev.Rows)
	}
	m := measures[0]
	if m.Step != "s1" || !slices.Equal(m.Keys, []string{"RIGHT"}) || m.Presses < 1 {
		t.Errorf("measure row = %+v", m)
	}
}

func TestEvidencePassingRunThroughRelay(t *testing.T) {
	skipWithoutChrome(t)
	port := startEvidencePage(t, "mode=plain")
	proxy := startCDPRecorder(t, port)
	rig := newTBRig(t)
	dir := evidenceProject(t, "http://127.0.0.1:"+proxy.port, evidencePrivacyOn)
	s := &tbSteps{}
	s.dpad("RIGHT")
	s.dpad("SELECT")
	s.assert(predFocused("card-1"))
	s.assert(predText("status", "done"))
	file := writeEvidenceTest(t, dir, "passing.fahis.yaml", "evidence passing", s, "")
	r := runEvidence(t, rig, dir, file)
	rig.noToolCalls()
	if r.res.code != 0 || r.rec.ExitCode != 0 || r.rec.Tests[0].Result != runner.Passed {
		t.Fatalf("exit %d (record %d), result %s, want a passed run\n%s\n%s", r.res.code, r.rec.ExitCode, r.rec.Tests[0].Result, r.res.stdout, r.res.stderr)
	}
	known := []string{"Input.dispatchKeyEvent", "Page.addScriptToEvaluateOnNewDocument", "Page.captureScreenshot", "Page.enable",
		"Page.handleJavaScriptDialog", "Page.reload", "Runtime.compileScript", "Runtime.disable", "Runtime.enable", "Runtime.evaluate"}
	pressed := false
	for _, c := range proxy.calls() {
		pressed = pressed || c.Method == "Input.dispatchKeyEvent"
		if !slices.Contains(known, c.Method) {
			t.Errorf("new command %s", c.Method)
		}
	}
	if !pressed {
		t.Fatalf("the recorder saw no key press in %d commands: this proves nothing", len(proxy.calls()))
	}
	if got := proxy.sockets(); got != 1 {
		t.Errorf("%d WebSockets through the relay, want 1", got)
	}
	if strings.Contains(r.raw, `"evidence"`) {
		t.Errorf("run.json holds evidence: %s", r.raw)
	}
	if ev := r.attempt(t).Evidence; ev != nil {
		t.Errorf("the passed attempt has evidence: %+v", ev)
	}
}

type evidenceOutcomeShape struct {
	ExitCode int
	Result   runner.Result
	Attempts []struct {
		Result    runner.Result
		ErrorCode string
		Steps     []struct {
			ID        string
			Op        string
			Status    string
			ErrorCode string
			Outcome   string
			Cleanup   bool
		}
	}
}

func evidenceOutcome(t *testing.T, r evidenceRun) (string, evidenceOutcomeShape) {
	t.Helper()
	var shape evidenceOutcomeShape
	shape.ExitCode = r.rec.ExitCode
	shape.Result = r.rec.Tests[0].Result
	for _, a := range r.rec.Tests[0].Attempts {
		at := struct {
			Result    runner.Result
			ErrorCode string
			Steps     []struct {
				ID        string
				Op        string
				Status    string
				ErrorCode string
				Outcome   string
				Cleanup   bool
			}
		}{Result: a.Result, ErrorCode: a.ErrorCode}
		for _, s := range a.Steps {
			at.Steps = append(at.Steps, struct {
				ID        string
				Op        string
				Status    string
				ErrorCode string
				Outcome   string
				Cleanup   bool
			}{s.ID, s.Op, s.Status, s.ErrorCode, s.Outcome, s.Cleanup})
		}
		shape.Attempts = append(shape.Attempts, at)
	}
	b, err := json.Marshal(shape)
	if err != nil {
		t.Fatal(err)
	}
	return string(b), shape
}

func TestEvidenceFailureKeysOff(t *testing.T) {
	skipWithoutChrome(t)
	rig := newTBRig(t)
	run := func(t *testing.T, privacy string) evidenceRun {
		t.Helper()
		port := startEvidencePage(t, "mode=plain")
		dir := evidenceProject(t, "http://127.0.0.1:"+port, privacy)
		s := &tbSteps{}
		s.dpad("RIGHT")
		s.assert(predExists("missing-element"))
		file := writeEvidenceTest(t, dir, "off.fahis.yaml", "evidence off", s, evidenceFinallyLeft)
		r := runEvidence(t, rig, dir, file)
		rig.noToolCalls()
		return r
	}
	var onShape string
	var onCode int
	t.Run("on", func(t *testing.T) {
		r := run(t, evidencePrivacyOn)
		if r.res.code == 0 || r.rec.ExitCode == 0 {
			t.Fatalf("exit %d, want a failed run\n%s\n%s", r.res.code, r.res.stdout, r.res.stderr)
		}
		if r.attempt(t).Evidence == nil {
			t.Fatalf("the on run has no evidence\n%s", r.raw)
		}
		onShape, _ = evidenceOutcome(t, r)
		onCode = r.res.code
	})
	t.Run("off", func(t *testing.T) {
		r := run(t, evidencePrivacyOff)
		if r.res.code == 0 || r.rec.ExitCode == 0 {
			t.Fatalf("exit %d, want a failed run\n%s\n%s", r.res.code, r.res.stdout, r.res.stderr)
		}
		if ev := r.attempt(t).Evidence; ev != nil {
			t.Errorf("the off run has evidence: %+v", ev)
		}
		if strings.Contains(r.raw, `"evidence"`) {
			t.Errorf("run.json holds evidence: %s", r.raw)
		}
		if r.res.code != onCode {
			t.Errorf("off exit code %d, on %d", r.res.code, onCode)
		}
		offShape, _ := evidenceOutcome(t, r)
		if offShape != onShape {
			t.Errorf("the off run differs from the on run:\non:  %s\noff: %s", onShape, offShape)
		}
	})
}
