//go:build e2e && !windows

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/runner"
)

// startConsoleQAPage opens the demo page and adds js to its key handling: it runs at every key, with the made-up secret
// as S, and #seen says "logged" once its late lines are out. Fahis does not reload the page of a browser target.
func startConsoleQAPage(t *testing.T, secret, js string) string {
	t.Helper()
	port := startEvidencePage(t, "mode=plain")
	got := evalSpeedPage(t, port, `(function () {
  var S = `+jsonQ(secret)+`, id = function (x) { return document.getElementById(x); };
  document.addEventListener('keydown', function () {
    `+js+`
    setTimeout(function () { id('seen').textContent = 'logged'; }, 400);
  });
  return 'added';
})()`)
	if got != "added" {
		t.Fatalf("the page did not take the script: %q", got)
	}
	return port
}

func consoleQAProject(t *testing.T, port, mode string) string {
	t.Helper()
	t.Setenv("FAHIS_E2E_SECRET", consoleSecret(t)) // the helpers' test files declare it; no page here logs it
	return consoleProject(t, "http://127.0.0.1:"+port, mode)
}

func consoleQAKeysOff(t *testing.T, dir string) {
	t.Helper()
	p := filepath.Join(dir, "fahis.config.json")
	text := readText(t, p)
	out := strings.Replace(text, `"failureConsole":`, `"failureKeys":"off","failureConsole":`, 1)
	if out == text {
		t.Fatalf("no failureConsole in %s", text)
	}
	if err := os.WriteFile(p, []byte(out), 0o644); err != nil {
		t.Fatal(err)
	}
}

func consoleQARead(t *testing.T, ev *runner.Evidence) []runner.EvidenceRow {
	t.Helper()
	if ev == nil || ev.Console == nil || ev.Console.Status != "read" {
		t.Fatalf("the console was not read: %+v", ev)
	}
	return consoleRows(ev)
}

// consoleQARow is the one row whose text or places hold marker, as text. The page logs each marker once: a second equal line
// would be in the same row.
func consoleQARow(t *testing.T, rows []runner.EvidenceRow, marker string) string {
	t.Helper()
	re := regexp.MustCompile(`\b` + marker + `\b`)
	var hits []string
	for _, r := range rows {
		if s := r.Text + " | " + strings.Join(r.Places, " | "); re.MatchString(s) {
			hits = append(hits, s)
			if r.Count != 0 {
				t.Errorf("%s was logged %d times, want once", marker, r.Count)
			}
		}
	}
	if len(hits) != 1 {
		t.Errorf("%s is in %d rows, want 1", marker, len(hits))
		return ""
	}
	return hits[0]
}

// The secret where a page can put it besides the plain text of a line. AC 11, 13, 19, 20, 22.
func TestEvidenceConsoleQASecretInOddPlaces(t *testing.T) {
	skipWithoutChrome(t)
	secret := consoleSecret(t)
	port := startConsoleQAPage(t, secret, `
    var o = {}; o[S] = function () { return new Error('Q1'); }; console.log(o[S]());
    var s = document.createElement('script');
    s.textContent = "throw new Error('Q2')\n//# sourceURL=" + S + ".js"; document.body.appendChild(s);
    s = document.createElement('script');
    s.src = URL.createObjectURL(new Blob(["throw new Error('Q3 " + S + "')"])); document.body.appendChild(s);
    console.group('Q4 ' + S); console.groupEnd();
    console.assert(false, 'Q5 ' + S);
    console.trace('Q6 ' + S);
    console.count('Q7 ' + S);
    console.log('Q8 %s %c end', S, 'color:' + S);
    console.log('Q9', Symbol(S), [S], new Map([[S, S]]), function () { return S; });
    console.table([{ v: S }]);
    var E = function (m) { var e = new Error(m); Object.setPrototypeOf(e, E.prototype); return e; };
    E.prototype = Object.create(Error.prototype); E.prototype.name = S; console.log(new E('Q10'));
    setTimeout(function () { throw { token: S }; }, 0);
    setTimeout(function () { throw 'Q11 ' + S; }, 0);
    Promise.reject('Q12 ' + S);
    document.title = 'Q13 ' + S; console.log(document.title);
    console.log('Q14 ' + S + S + ' ' + S.slice(0, 12) + '\u00ad' + S.slice(12));
    console.log('Q15 https://h.test/cb#' + S);`)
	dir := consoleQAProject(t, port, "all")
	rig := newTBRig(t)
	s := &tbSteps{}
	s.fill("name", secret)
	s.dpad("SELECT")
	s.wait(predText("seen", "logged"))
	s.assert(predExists(evidenceQAMissing))
	file := writeConsoleTest(t, dir, "odd.fahis.yaml", "evidence console odd places", s, "")
	r := runEvidence(t, rig, dir, file, "--report", "json,html,md,junit", "--log-level", "debug")
	rig.noToolCalls()
	rows := consoleQARead(t, r.evidence(t))
	for i := 1; i <= 15; i++ {
		marker := fmt.Sprintf("Q%d", i)
		row := consoleQARow(t, rows, marker)
		if i == 10 && strings.HasPrefix(row, "Error: Q10 |") {
			continue // Chromium 63 keeps the name the error was made with, so the secret is not in the line
		}
		if i != 9 && i != 15 && row != "" && !strings.Contains(row, "[REDACTED]") {
			t.Errorf("%s has no [REDACTED]", marker)
		}
	}
	if got := consoleQARow(t, rows, "Q9"); !strings.HasPrefix(got, "Q9 Symbol Array(1) Map(1) Function |") {
		t.Errorf("Q9 shows more or less than the types")
	}
	thrown := 0
	for _, row := range rows {
		if row.Source == "exception" && row.Text == "Object" && row.Count == 0 {
			thrown++
		}
	}
	if thrown != 1 {
		t.Errorf("%d rows of the thrown object, want 1 with its type only", thrown)
	}
	needles := consoleSecretForms(secret)
	consoleAssertAbsent(t, "odd places", rig, dir, r, needles)
	home := ""
	for _, kv := range rig.env {
		if v, ok := strings.CutPrefix(kv, "FAHIS_HOME="); ok {
			home = v
		}
	}
	if home == "" {
		t.Fatal("no FAHIS_HOME")
	}
	for i, needle := range needles {
		if hits := filesHolding(t, home, needle); len(hits) > 0 {
			t.Errorf("form %d of the secret is in FAHIS_HOME: %v", i, hits)
		}
	}
}

// "errors" in a browser, on a flaky result: the failed attempt has the error lines only, the passed one nothing; and the
// Arabic page of a real run. AC 2, 11, 23, 30, 31.
func TestEvidenceConsoleQAErrorsModeFlaky(t *testing.T) {
	skipWithoutChrome(t)
	port := startConsoleQAPage(t, "", `
    if (!window.once) {
      window.once = true;
      console.log('N1'); console.info('N2'); console.debug('N3'); console.warn('N4');
      console.error('<b>E1</b>'); console.assert(false, 'E2');
      setTimeout(function () { throw new Error('E3'); }, 0);
      Promise.reject(new Error('E4'));
      new Image().src = 'missing-e5.png';
    }`)
	dir := consoleQAProject(t, port, "errors")
	rig := newTBRig(t)
	s := &tbSteps{}
	s.dpad("SELECT")
	s.wait(predText("seen", "logged"))
	s.assert(predFocused("card-1"))
	file := writeConsoleTest(t, dir, "errors.fahis.yaml", "evidence console errors", s, "finally:\n  - id: fin\n    press_dpad: {key: RIGHT}\n")
	r := runEvidence(t, rig, dir, file, "--retries", "1")
	rig.noToolCalls()
	tr := r.rec.Tests[0]
	if tr.Result != runner.Flaky || len(tr.Attempts) != 2 {
		t.Fatalf("result %s, %d attempts, want flaky, 2", tr.Result, len(tr.Attempts))
	}
	if tr.Attempts[1].Evidence != nil {
		t.Errorf("the passed attempt has evidence")
	}
	ev := tr.Attempts[0].Evidence
	rows := consoleQARead(t, ev)
	if ev.Console.Mode != "errors" || len(rows) != 5 || ev.Counts.PageErrors != 5 || ev.Counts.ConsoleLines != 5 {
		t.Errorf("console %+v, counts %+v, %d rows, want 5 errors", ev.Console, ev.Counts, len(rows))
	}
	want := map[string]string{"E1": "console", "E2": "console", "E3": "exception", "E4": "rejection", "missing-e5.png": "browser"}
	for _, row := range rows {
		for marker, source := range want {
			if row.Level == "error" && row.Source == source && strings.Contains(row.Text, marker) {
				delete(want, marker)
			}
		}
	}
	if len(want) > 0 {
		t.Errorf("missing %v in %+v", want, rows)
	}
	page := evidenceQAReport(t, rig, dir, r, "html", "ar")
	if !strings.Contains(page, `<html lang="ar" dir="rtl">`) {
		t.Errorf("the Arabic page is not right to left")
	}
	_, block, _ := strings.Cut(page, `<div class="timeline">`)
	block, _, ok := strings.Cut(block, "</table>") // evidenceQATimeline ends at the first </div>, which a line's place has
	if !ok {
		t.Fatal("no timeline table in the Arabic page")
	}
	evidenceQAHolds(t, "Arabic HTML", block, `<bdi dir="ltr">&lt;b&gt;E1&lt;/b&gt;</bdi>`)
	evidenceQAHolds(t, "Arabic text", evidenceQAText(block), "أخطاء الصفحة: 5؛ أسطر الكونسول: 5", "الكونسول، خطأ: <b>E1</b>", "خطأ غير مُعالَج",
		"رفض وعد (promise) غير مُعالَج", "رسالة من المتصفح، خطأ", "أخفى فاحِص ما يعرف أنه خاص.", "SELECT")
}

// Lines of an earlier test are counted, not shown; with the keys off the console is still there. AC 10, 12.
func TestEvidenceConsoleQAEarlierTest(t *testing.T) {
	skipWithoutChrome(t)
	port := startConsoleQAPage(t, "", `console.log('EARLIER one'); console.warn('EARLIER two'); console.error('EARLIER three');`)
	dir := consoleQAProject(t, port, "all")
	rig := newTBRig(t)
	consoleQAKeysOff(t, dir)
	first, second := &tbSteps{}, &tbSteps{}
	first.dpad("SELECT")
	first.wait(predText("seen", "logged"))
	second.assert(predExists(evidenceQAMissing))
	first.assert(predExists("grid"))
	writeConsoleTest(t, dir, "a.fahis.yaml", "earlier first", first, "")
	writeConsoleTest(t, dir, "b.fahis.yaml", "earlier second", second, "")
	r, _ := runTwoConsoleTests(t, rig, dir, "a.fahis.yaml", "b.fahis.yaml")
	rig.noToolCalls()
	if r.rec.Tests[0].Result != runner.Passed || r.rec.Tests[1].Result != runner.Failed {
		t.Fatalf("results %s, %s, want passed, failed", r.rec.Tests[0].Result, r.rec.Tests[1].Result)
	}
	ev := consoleLastAttempt(t, r.rec, 1).Evidence
	if rows := consoleQARead(t, ev); len(rows) != 0 || ev.Counts.ConsoleLines != 0 {
		t.Errorf("%d rows, counts %+v, want none", len(rows), ev.Counts)
	}
	if ev.Cut == nil || ev.Cut.EarlierLines != 3 || ev.Cut.EarlierErrors != 1 {
		t.Errorf("cut = %+v, want 3 earlier lines, 1 error", ev.Cut)
	}
	if ev.Keys != "off" || len(evidenceQAKeys(ev)) != 0 {
		t.Errorf("keys = %q", ev.Keys)
	}
	if hits := filesHolding(t, consoleRunDir(r), "EARLIER"); len(hits) > 0 {
		t.Errorf("the earlier test's lines are in %v", hits)
	}
	for _, format := range []string{"html", "md"} {
		text := evidenceQAReport(t, rig, dir, r, format, "en")
		if format == "html" {
			text = evidenceQAText(evidenceQATimeline(t, text))
		}
		evidenceQAHolds(t, format, text, "3 earlier lines, 1 of them errors, not shown: they may belong to another test")
		if strings.Contains(text, "holds no console messages") || strings.Contains(text, "Keys sent:") {
			t.Errorf("%s says there were no messages, or counts keys", format)
		}
	}
}

// The browser's own line of a failed request writes the address its own way. AC 19, 22.
func TestEvidenceConsoleQAFailedRequestPath(t *testing.T) {
	skipWithoutChrome(t)
	secret := consoleSecret(t)
	typed := "p@ " + secret + "!"
	port := startConsoleQAPage(t, typed, `new Image().src = 'http://127.0.0.1:1/media/' + S + '/q1.png';`)
	dir := consoleQAProject(t, port, "all")
	rig := newTBRig(t)
	s := &tbSteps{}
	s.fill("name", typed)
	s.dpad("SELECT")
	s.wait(predText("seen", "logged"))
	s.assert(predExists(evidenceQAMissing))
	file := writeConsoleTest(t, dir, "path.fahis.yaml", "evidence console path", s, "")
	r := runEvidence(t, rig, dir, file)
	rig.noToolCalls()
	if row := consoleQARow(t, consoleQARead(t, r.evidence(t)), `q1\.png`); strings.Contains(row, secret) {
		t.Errorf("the typed text is in the row: %s", strings.ReplaceAll(row, secret, "<SECRET>"))
	}
	if hits := filesHolding(t, consoleRunDir(r), secret); len(hits) > 0 {
		t.Errorf("the typed text is in %d files of the run folder", len(hits))
	}
}

// The page still holds what an earlier attempt or test of the same run typed or showed, and logs it in a later one that
// fails before it types anything. AC 19, 22.
func TestEvidenceConsoleQAValueOfAnEarlierAttempt(t *testing.T) {
	skipWithoutChrome(t)
	check := func(t *testing.T, r evidenceRun, ev *runner.Evidence, secrets map[string]string) {
		t.Helper()
		row := consoleQARow(t, consoleQARead(t, ev), "R1") // the line is there, masked or not
		for what, secret := range secrets {
			if strings.Contains(row, secret) {
				t.Errorf("the %s is in the console row", what)
			}
			if hits := filesHolding(t, consoleRunDir(r), secret); len(hits) > 0 {
				t.Errorf("the %s is in %d files of the run folder", what, len(hits))
			}
		}
	}
	t.Run("retry", func(t *testing.T) {
		typed := consoleSecret(t)
		port := startConsoleQAPage(t, typed, `console.log('R1 ' + S);`)
		dir := consoleQAProject(t, port, "all")
		rig := newTBRig(t)
		s := &tbSteps{}
		s.dpad("SELECT")
		s.assert(predFocused("card-0")) // fails in attempt 2: the field has the focus since attempt 1
		s.fill("name", typed)
		s.assert(predExists(evidenceQAMissing))
		file := writeConsoleTest(t, dir, "retry.fahis.yaml", "evidence console retry", s, "")
		r := runEvidence(t, rig, dir, file, "--retries", "1")
		rig.noToolCalls()
		at := r.rec.Tests[0].Attempts
		if len(at) != 2 || at[0].Evidence == nil || at[0].Evidence.StepID != "s4" || at[1].Evidence == nil || at[1].Evidence.StepID != "s2" {
			t.Fatalf("%d attempts, want 2 that fail at s4 and s2", len(at))
		}
		check(t, r, at[1].Evidence, map[string]string{"text typed in attempt 1": typed})
	})
	t.Run("next test", func(t *testing.T) {
		typed, shown := consoleSecret(t), consoleSecret(t)
		port := startConsoleQAPage(t, typed, `console.log('R1 ' + S + ' ' + window.shownBefore);`)
		evalSpeedPage(t, port, `(function () {
  var el = document.getElementById('shown'); window.shownBefore = el.textContent = `+jsonQ(shown)+`;
  document.addEventListener('input', function () { el.textContent = ''; });
})()`)
		dir := consoleQAProject(t, port, "all")
		rig := newTBRig(t)
		first, second := &tbSteps{}, &tbSteps{}
		first.assert(predExists("shown"))
		first.fill("name", typed)
		first.assert(predExists("grid"))
		second.dpad("SELECT")
		second.assert(predExists(evidenceQAMissing))
		writeConsoleTest(t, dir, "a.fahis.yaml", "evidence console types", first, "")
		writeConsoleTest(t, dir, "b.fahis.yaml", "evidence console later", second, "")
		r, _ := runTwoConsoleTests(t, rig, dir, "a.fahis.yaml", "b.fahis.yaml")
		rig.noToolCalls()
		if r.rec.Tests[0].Result != runner.Passed {
			t.Fatalf("the first test: %s, want passed", r.rec.Tests[0].Result)
		}
		check(t, r, consoleLastAttempt(t, r.rec, 1).Evidence,
			map[string]string{"text the first test typed": typed, "sensitive text shown in the first test": shown})
	})
}

// The same text with other white space: Fahis reads a shown text with its spaces collapsed, the page logs it as it is in
// the page; and a one-line field drops the line break of a typed text (Fahis then fails the fill). AC 19, 22.
func TestEvidenceConsoleQAWhiteSpace(t *testing.T) {
	skipWithoutChrome(t)
	shown, typed := consoleSecret(t), consoleSecret(t)
	port := startConsoleQAPage(t, "", `console.log('W1 ' + id('shown').textContent);`)
	evalSpeedPage(t, port, `(function () {
  document.getElementById('shown').innerHTML = `+jsonQ(shown[:12]+"\n      "+shown[12:]+"&nbsp;x")+`;
  document.getElementById('name').addEventListener('input', function (e) { console.log('W2 ' + e.target.value); });
})()`)
	dir := consoleQAProject(t, port, "all")
	rig := newTBRig(t)
	s := &tbSteps{}
	s.assert(predExists("shown"))
	s.dpad("SELECT")
	s.fill("name", typed[:12]+"\n"+typed[12:])
	file := writeConsoleTest(t, dir, "space.fahis.yaml", "evidence console white space", s, "")
	r := runEvidence(t, rig, dir, file)
	rig.noToolCalls()
	ev := r.evidence(t)
	if ev.StepID != "s3" {
		t.Fatalf("failed at %s, want the fill", ev.StepID)
	}
	rows := consoleQARead(t, ev)
	for _, c := range []struct{ marker, what, secret string }{{"W1", "sensitive text", shown}, {"W2", "typed text", typed}} {
		if row := consoleQARow(t, rows, c.marker); strings.Contains(row, c.secret[:12]) || strings.Contains(row, c.secret[12:]) {
			t.Errorf("%s: the %s is in the row", c.marker, c.what)
		}
	}
}

// Errors that the browser itself builds, from the same place and with two private values in turn: one row for each kind,
// with the same counts in every report, and neither value anywhere. AC 7, 8, 9, 11, 16.
func TestEvidenceConsoleQAJoinedErrors(t *testing.T) {
	skipWithoutChrome(t)
	typed, shown := consoleSecret(t), consoleSecret(t)
	port := startConsoleQAPage(t, typed, `
    if (!window.once) {
      window.once = true;
      var shown = id('shown').textContent;
      var make = function (name, v) { return new Error(name + ' ' + v); };
      var round = function (v) {
        console.error(make('J1', v));
        setTimeout(function () { throw make('J2', v); }, 0);
        Promise.reject(make('J3', v));
        new Image().src = 'missing-j4.png?n=' + i + '&k=' + v; // the browser asks once for one address
        console.log('J5');
      };
      for (var i = 0; i < 6; i++) { round(i % 2 ? shown : S); }
    }`)
	evalSpeedPage(t, port, `document.getElementById('shown').textContent = `+jsonQ(shown))
	dir := consoleQAProject(t, port, "errors")
	rig := newTBRig(t)
	s := &tbSteps{}
	s.assert(predExists("shown"))
	s.fill("name", typed)
	s.dpad("SELECT")
	s.wait(predText("seen", "logged"))
	s.assert(predExists(evidenceQAMissing))
	file := writeConsoleTest(t, dir, "joined.fahis.yaml", "evidence console joined errors", s, "")
	r := runEvidence(t, rig, dir, file, "--report", "json,html,md,junit")
	rig.noToolCalls()
	ev := r.evidence(t)
	rows := consoleQARead(t, ev)
	sources := map[string]string{"console": "J1", "exception": "J2", "rejection": "J3", "browser": ""}
	for _, row := range rows {
		marker, ok := sources[row.Source]
		delete(sources, row.Source)
		if !ok || row.Count != 6 || row.Level != "error" || row.LastAt == nil || row.LastAt.Before(row.At) || !strings.Contains(row.Text, marker) {
			t.Errorf("row = %+v, want one of 6 errors for each source", row)
		}
	}
	if len(sources) > 0 || ev.Counts.PageErrors != 24 || ev.Counts.ConsoleLines != 24 || ev.Cut != nil {
		t.Errorf("no row of %v; counts %+v, cut %+v, want 24 errors in 4 rows", sources, ev.Counts, ev.Cut)
	}
	for lang, joined := range map[string]string{"en": "(×6, last at", "ar": "(×6، وآخرها"} {
		page := evidenceQAText(evidenceQATimeline(t, evidenceQAReport(t, rig, dir, r, "html", lang)))
		md := evidenceQAReport(t, rig, dir, r, "md", lang)
		if h, m := strings.Count(page, joined), strings.Count(md, joined); h != 4 || m != 4 {
			t.Errorf("%s: HTML has %d joined rows, Markdown %d, want 4", lang, h, m)
		}
	}
	evidenceQAHolds(t, "JUnit", evidenceQAReport(t, rig, dir, r, "junit", "en"), "24 page errors")
	consoleAssertAbsent(t, "joined errors", rig, dir, r, append(consoleSecretForms(typed), consoleSecretForms(shown)...))
}
