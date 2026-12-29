//go:build e2e && !windows

package e2e

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"html"
	"io/fs"
	"math/big"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver/webtv"
	"github.com/pinsay-dev/fahis/internal/reporter"
	"github.com/pinsay-dev/fahis/internal/runner"
)

func consoleRandom(t *testing.T, alphabet string, n int) string {
	t.Helper()
	out := make([]byte, n)
	max := big.NewInt(int64(len(alphabet)))
	for i := range out {
		x, err := rand.Int(rand.Reader, max)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = alphabet[x.Int64()]
	}
	return string(out)
}

func consoleSecret(t *testing.T) string {
	t.Helper()
	return consoleRandom(t, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789", 24)
}

func consoleEncodedSecret(t *testing.T) string {
	t.Helper()
	return `a b/é"` + consoleRandom(t, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ", 12)
}

func consoleJSONEscape(s string) string {
	b, _ := json.Marshal(s)
	if len(b) < 2 {
		return ""
	}
	return string(b[1 : len(b)-1])
}

func consoleSecretForms(s string) []string {
	r := []rune(s)
	js := consoleJSONEscape(s)
	forms := []string{s, url.QueryEscape(s), url.PathEscape(s), js, consoleJSONEscape(js), html.EscapeString(s), html.EscapeString(js), html.EscapeString(consoleJSONEscape(js))}
	if len(r) >= 10 {
		forms = append(forms, string(r[:10]))
	}
	if len(r) >= 8 {
		forms = append(forms, string(r[len(r)-8:]))
	}
	var out []string
	for _, f := range forms {
		if f != "" && !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	return out
}

func consoleProject(t *testing.T, devtools, mode string) string {
	t.Helper()
	privacy := `{"failureScreenshots":"masked","screenshots":"masked","sensitiveIds":["shown"]`
	if mode != "" {
		privacy += `,"failureConsole":` + jsonQ(mode)
	}
	privacy += "}"
	dir := evidenceProject(t, devtools, privacy)
	p := filepath.Join(dir, "fahis.config.json")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	cfg["allowedSecretEnv"] = []string{"FAHIS_E2E_SECRET"}
	b, err = json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// consoleAllowEnv adds names to allowedSecretEnv of the project's config.
func consoleAllowEnv(t *testing.T, dir string, names []string) {
	t.Helper()
	if len(names) == 0 {
		return
	}
	p := filepath.Join(dir, "fahis.config.json")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	list, _ := cfg["allowedSecretEnv"].([]any)
	for _, n := range names {
		list = append(list, n)
	}
	cfg["allowedSecretEnv"] = list
	b, err = json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeConsoleTest(t *testing.T, dir, file, name string, s *tbSteps, finally string) string {
	t.Helper()
	writeEvidenceTest(t, dir, file, name, s, finally)
	p := filepath.Join(dir, file)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	const anchor = "steps:\n"
	i := strings.Index(string(b), anchor)
	if i < 0 {
		t.Fatalf("%s has no steps section", file)
	}
	out := string(b[:i]) + "secrets:\n  pw: FAHIS_E2E_SECRET\n" + string(b[i:])
	if err := os.WriteFile(p, []byte(out), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

type consoleCase struct {
	query string
	steps func(*tbSteps)
	after string
	extra []string
	mode  string
	env   []string // more names for allowedSecretEnv
}

func (c consoleCase) runWithPort(t *testing.T, rig *tbRig) (evidenceRun, string, string) {
	t.Helper()
	port := startEvidencePage(t, c.query)
	dir := consoleProject(t, "http://127.0.0.1:"+port, c.mode)
	consoleAllowEnv(t, dir, c.env)
	s := &tbSteps{}
	c.steps(s)
	file := writeConsoleTest(t, dir, "console.fahis.yaml", "evidence console", s, c.after)
	r := runEvidence(t, rig, dir, file, c.extra...)
	rig.noToolCalls()
	return r, dir, port
}

func (c consoleCase) run(t *testing.T, rig *tbRig) (evidenceRun, string) {
	t.Helper()
	r, dir, _ := c.runWithPort(t, rig)
	return r, dir
}

func consoleRunDir(r evidenceRun) string {
	return filepath.Join(r.out, r.rec.RunID)
}

func consoleRows(ev *runner.Evidence) []runner.EvidenceRow {
	var rows []runner.EvidenceRow
	for _, r := range ev.Rows {
		if r.Kind == "console" {
			rows = append(rows, r)
		}
	}
	return rows
}

func logConsoleClocks(t *testing.T, what string, rec *reporter.Record) {
	t.Helper()
	for ti := range rec.Tests {
		for ai := range rec.Tests[ti].Attempts {
			ev := rec.Tests[ti].Attempts[ai].Evidence
			if ev != nil && ev.Console != nil && ev.Console.Status == "read" {
				t.Logf("%s: test %d attempt %d: console status read, clockErrorMs=%d approximate=%v",
					what, ti, ai, ev.Console.ClockErrorMs, ev.Console.Approximate)
			}
		}
	}
}

func consoleTestOutcome(t *testing.T, r evidenceRun, idx int) string {
	t.Helper()
	if idx < 0 || idx >= len(r.rec.Tests) {
		t.Fatalf("test %d not in the record (%d tests)", idx, len(r.rec.Tests))
	}
	rec := *r.rec
	tests := make([]reporter.Test, 1)
	tests[0] = r.rec.Tests[idx]
	attempts := make([]reporter.Attempt, len(tests[0].Attempts))
	for i, a := range tests[0].Attempts {
		steps := make([]reporter.Step, 0, len(a.Steps))
		for _, s := range a.Steps {
			if s.ID == "failure-screenshot" {
				continue
			}
			steps = append(steps, s)
		}
		a.Steps = steps
		attempts[i] = a
	}
	tests[0].Attempts = attempts
	rec.Tests = tests
	return evidenceOutcome(t, evidenceRun{out: r.out, res: r.res, raw: r.raw, rec: &rec})
}

func runTwoConsoleTests(t *testing.T, rig *tbRig, dir, first, second string, extra ...string) (evidenceRun, []string) {
	t.Helper()
	out := t.TempDir()
	args := []string{"run", first, second, "--target", "tv", "--report", "json", "--output", out}
	args = append(args, extra...)
	res := rig.run(dir, args...)
	raw, _ := readRun(t, out)
	rec, err := reporter.ParseRecord(strings.NewReader(raw))
	if err != nil {
		t.Fatalf("run.json: %v\n%s\n%s", err, res.stdout, res.stderr)
	}
	if len(rec.Tests) != 2 {
		t.Fatalf("run.json holds %d tests, want 2\n%s\n%s", len(rec.Tests), res.stdout, res.stderr)
	}
	r := evidenceRun{out: out, res: res, raw: raw, rec: rec}
	outcomes := []string{consoleTestOutcome(t, r, 0), consoleTestOutcome(t, r, 1)}
	return r, outcomes
}

func consoleAssertAbsent(t *testing.T, what string, rig *tbRig, dir string, r evidenceRun, needles []string) {
	t.Helper()
	runDir := consoleRunDir(r)
	for i, needle := range needles { // the messages name the form, never the secret
		if needle == "" {
			continue
		}
		if hits := filesHolding(t, runDir, needle); len(hits) > 0 {
			t.Errorf("%s: form %d of the secret found in run files: %v", what, i, hits)
		}
		if strings.Contains(r.res.stdout, needle) || strings.Contains(r.res.stderr, needle) {
			t.Errorf("%s: form %d of the secret found in stdout or stderr", what, i)
		}
	}
	for _, format := range []string{"json", "html", "md", "junit"} {
		for _, lang := range []string{"en", "ar"} {
			text := evidenceQAReport(t, rig, dir, r, format, lang)
			for i, needle := range needles {
				if needle != "" && strings.Contains(text, needle) {
					t.Errorf("%s: form %d of the secret found in the %s report (%s)", what, i, format, lang)
				}
			}
		}
	}
}

func consoleLastAttempt(t *testing.T, rec *reporter.Record, idx int) reporter.Attempt {
	t.Helper()
	if idx < 0 || idx >= len(rec.Tests) || len(rec.Tests[idx].Attempts) == 0 {
		t.Fatalf("test %d has no attempts", idx)
	}
	ats := rec.Tests[idx].Attempts
	return ats[len(ats)-1]
}

func consoleStepsOf(a reporter.Attempt, keep func(reporter.Step) bool) []evidenceStep {
	var out []evidenceStep
	for _, s := range a.Steps {
		if !keep(s) {
			continue
		}
		out = append(out, evidenceStep{ID: s.ID, Op: s.Op, Status: s.Status, ErrorCode: s.ErrorCode, Outcome: s.Outcome, Cleanup: s.Cleanup})
	}
	return out
}

func consoleOwnSteps(a reporter.Attempt) []evidenceStep {
	return consoleStepsOf(a, func(s reporter.Step) bool { return !s.Cleanup && s.ID != "failure-screenshot" })
}

func consoleCleanupSteps(a reporter.Attempt) []evidenceStep {
	return consoleStepsOf(a, func(s reporter.Step) bool { return s.Cleanup })
}

func consoleFailedStep(a reporter.Attempt) (evidenceStep, bool) {
	for _, s := range a.Steps {
		if s.Status == string(runner.StepFailed) && !s.Cleanup && s.ID != "failure-screenshot" {
			return evidenceStep{ID: s.ID, Op: s.Op, Status: s.Status, ErrorCode: s.ErrorCode, Outcome: s.Outcome, Cleanup: s.Cleanup}, true
		}
	}
	return evidenceStep{}, false
}

func consoleDurationMs(t reporter.Test) int64 {
	if len(t.Attempts) == 0 {
		return -1
	}
	return t.Attempts[len(t.Attempts)-1].DurationMs
}

func TestEvidenceConsoleSecretInLines(t *testing.T) {
	skipWithoutChrome(t)
	type way struct {
		name  string
		query func(string) string
		steps func(*tbSteps, string)
	}
	ways := []way{
		{
			name:  "secretEnv fill",
			query: func(s string) string { return url.Values{"mode": {"secrets"}, "s": {s}}.Encode() },
			steps: func(s *tbSteps, _ string) {
				s.add("fill: {target: {selector: " + sel("name") + "}, secret: pw}")
				s.dpad("SELECT")
				s.wait(predText("status", "done"))
				s.assert(predExists(evidenceQAMissing))
			},
		},
		{
			name:  "typed fill",
			query: func(s string) string { return url.Values{"mode": {"secrets"}, "s": {s}}.Encode() },
			steps: func(s *tbSteps, secret string) {
				s.fill("name", secret)
				s.dpad("SELECT")
				s.wait(predText("status", "done"))
				s.assert(predExists(evidenceQAMissing))
			},
		},
		{
			name:  "sensitive element",
			query: func(s string) string { return url.Values{"mode": {"secrets"}, "s": {s}, "show": {"1"}}.Encode() },
			steps: func(s *tbSteps, _ string) {
				s.assert(predExists("shown"))
				s.dpad("SELECT")
				s.wait(predText("status", "done"))
				s.assert(predExists(evidenceQAMissing))
			},
		},
	}
	runWay := func(t *testing.T, name, secret string, q func(string) string, steps func(*tbSteps, string)) {
		t.Helper()
		t.Setenv("FAHIS_E2E_SECRET", secret)
		rig := newTBRig(t)
		c := consoleCase{
			query: q(secret),
			mode:  "all",
			extra: []string{"--report", "json,html,md,junit"},
			steps: func(s *tbSteps) { steps(s, secret) },
		}
		r, dir, port := c.runWithPort(t, rig)
		if r.res.code == 0 || r.rec.ExitCode == 0 {
			t.Fatalf("exit %d, want a failed run\n%s\n%s", r.res.code, r.res.stdout, r.res.stderr)
		}
		ev := r.evidence(t)
		logConsoleClocks(t, name, r.rec)
		if ev.Console == nil || ev.Console.Status != "read" {
			t.Fatalf("console = %+v", ev.Console)
		}
		qVals, _ := url.ParseQuery(c.query)
		if got := qVals.Get("s"); got != secret {
			t.Fatal("the query does not hold S")
		}
		page := evalSpeedPage(t, port, `new URLSearchParams(location.search).get('s') + " " + document.body.textContent`)
		if !strings.Contains(page, secret) {
			t.Fatal("the page does not hold S")
		}
		needles := consoleSecretForms(secret)
		hide := func(v any) string { // a failing test does not print the secret
			s := fmt.Sprintf("%+v", v)
			for _, needle := range needles {
				if needle != "" {
					s = strings.ReplaceAll(s, needle, "<SECRET>")
				}
			}
			return s
		}
		rows := consoleRows(ev)
		for _, row := range rows {
			for n, needle := range needles {
				if strings.Contains(row.Text, needle) {
					t.Errorf("form %d of S is in a row: %s", n, hide(row))
				}
				for _, p := range row.Places {
					if strings.Contains(p, needle) {
						t.Errorf("form %d of S is in a place: %s", n, hide(p))
					}
				}
			}
		}
		for i := 1; i <= 12; i++ {
			marker := fmt.Sprintf("L%d", i)
			re := regexp.MustCompile(`\b` + marker + `\b`)
			var hits []runner.EvidenceRow
			for _, row := range rows {
				if re.MatchString(row.Text) {
					hits = append(hits, row)
				}
			}
			if len(hits) != 1 {
				t.Errorf("marker %s is in %d rows, want 1: %s", marker, len(hits), hide(rows))
				continue
			}
			row := hits[0]
			switch i {
			case 4:
				if row.Text != "L4 Object" {
					t.Errorf("L4 row = %s, want %q", hide(row.Text), "L4 Object")
				}
			case 1, 2, 3, 5, 6, 7, 8:
				if !strings.Contains(row.Text, "[REDACTED]") {
					t.Errorf("%s row has no [REDACTED]: %s", marker, hide(row.Text))
				}
			}
		}
		for i, forbidden := range map[int]string{9: "someone@example.com", 10: "966 50 123", 11: "abc.def", 12: "eyJhbGci"} {
			marker := fmt.Sprintf("L%d", i)
			re := regexp.MustCompile(`\b` + marker + `\b`)
			var hits []runner.EvidenceRow
			for _, row := range rows {
				if re.MatchString(row.Text) {
					hits = append(hits, row)
				}
			}
			if len(hits) != 1 {
				t.Errorf("marker %s is in %d rows, want 1", marker, len(hits))
				continue
			}
			if strings.Contains(hits[0].Text, forbidden) {
				t.Errorf("%s row holds %q: %s", marker, forbidden, hide(hits[0].Text))
			}
		}
		browserRow := false
		for _, row := range rows {
			if row.Source == "browser" && strings.Contains(row.Text, "missing.png") {
				browserRow = true
			}
		}
		if !browserRow {
			t.Errorf("no browser row names missing.png: %s", hide(rows))
		}
		consoleAssertAbsent(t, name, rig, dir, r, needles)
	}
	for _, w := range ways {
		t.Run(w.name, func(t *testing.T) {
			secret := consoleSecret(t)
			runWay(t, w.name, secret, w.query, w.steps)
		})
	}
	t.Run("encoded secret", func(t *testing.T) {
		secret := consoleEncodedSecret(t)
		w := ways[0]
		runWay(t, "encoded secret", secret, w.query, w.steps)
	})
}

func TestEvidenceConsoleCutAfterMasking(t *testing.T) {
	skipWithoutChrome(t)
	secret := consoleSecret(t)
	t.Setenv("FAHIS_E2E_SECRET", secret)
	rig := newTBRig(t)
	c := consoleCase{
		query: url.Values{"mode": {"cut"}, "s": {secret}}.Encode(),
		mode:  "errors",
		extra: []string{"--report", "json,html,md,junit"},
		steps: func(s *tbSteps) {
			s.add("fill: {target: {selector: " + sel("name") + "}, secret: pw}")
			s.dpad("SELECT")
			s.wait(predText("status", "done"))
			s.assert(predExists(evidenceQAMissing))
		},
	}
	r, _ := c.run(t, rig)
	if r.res.code == 0 || r.rec.ExitCode == 0 {
		t.Fatalf("exit %d, want a failed run\n%s\n%s", r.res.code, r.res.stdout, r.res.stderr)
	}
	ev := r.evidence(t)
	logConsoleClocks(t, "cut", r.rec)
	if ev.Console == nil || ev.Console.Status != "read" {
		t.Fatalf("console = %+v", ev.Console)
	}
	rows := consoleRows(ev)
	if len(rows) != 36 {
		t.Fatalf("%d console rows, want 36", len(rows))
	}
	sr := []rune(secret)
	var parts4 []string
	for i := 0; i+4 <= len(sr); i++ {
		parts4 = append(parts4, string(sr[i:i+4]))
	}
	for idx, row := range rows {
		i := 470 + idx
		prefix := fmt.Sprintf("C%d ", i)
		if !strings.HasPrefix(row.Text, prefix) {
			t.Errorf("row %d starts %q, want %q", idx, row.Text, prefix)
		}
		runeLen := len([]rune(row.Text))
		if runeLen > 500 {
			t.Errorf("C%d row has %d characters, over 500", i, runeLen)
		}
		wantShort := i+14 > 500
		if row.Shortened != wantShort {
			t.Errorf("C%d shortened = %v, want %v", i, row.Shortened, wantShort)
		}
		if !wantShort && runeLen != i+14 {
			t.Errorf("C%d row has %d characters, want %d", i, runeLen, i+14)
		}
		if wantShort && runeLen != 500 {
			t.Errorf("C%d shortened row has %d characters, want 500", i, runeLen)
		}
		for _, part := range parts4 {
			if strings.Contains(row.Text, part) {
				t.Errorf("C%d row holds a 4-character part of S: %q in %q", i, part, row.Text)
			}
			for _, p := range row.Places {
				if strings.Contains(p, part) {
					t.Errorf("C%d place holds a 4-character part of S: %q in %q", i, part, p)
				}
			}
		}
	}
	runDir := consoleRunDir(r)
	for i := 0; i+8 <= len(sr); i++ {
		part := string(sr[i : i+8])
		if hits := filesHolding(t, runDir, part); len(hits) > 0 {
			t.Errorf("8-character part %q of S in run files: %v", part, hits)
		}
		if strings.Contains(r.res.stdout, part) || strings.Contains(r.res.stderr, part) {
			t.Errorf("8-character part %q of S in stdout or stderr", part)
		}
	}
}

func TestEvidenceConsoleFlood(t *testing.T) {
	skipWithoutChrome(t)
	rig := newTBRig(t)
	c := consoleCase{
		query: "mode=flood",
		steps: func(s *tbSteps) {
			s.dpad("SELECT")
			s.wait(predText("status", "done"))
			s.assert(predExists(evidenceQAMissing))
		},
	}
	c.mode = "off"
	off, _ := c.run(t, rig)
	if off.res.code == 0 || off.rec.ExitCode == 0 {
		t.Fatalf("off exit %d, want a failed run\n%s\n%s", off.res.code, off.res.stdout, off.res.stderr)
	}
	c.mode = "all"
	on, dir := c.run(t, rig)
	if on.res.code == 0 || on.rec.ExitCode == 0 {
		t.Fatalf("on exit %d, want a failed run\n%s\n%s", on.res.code, on.res.stdout, on.res.stderr)
	}
	if on.res.code != off.res.code || on.rec.ExitCode != off.rec.ExitCode {
		t.Errorf("exit code on=%d (record %d), off=%d (record %d)", on.res.code, on.rec.ExitCode, off.res.code, off.rec.ExitCode)
	}
	ev := on.evidence(t)
	logConsoleClocks(t, "flood", on.rec)
	if ev.Console == nil || ev.Console.Status != "read" || ev.Console.Mode != "all" {
		t.Fatalf("console = %+v", ev.Console)
	}
	if !ev.Console.BrowserFull {
		t.Errorf("browserFull = false")
	}
	rows := consoleRows(ev)
	if len(rows) > 100 || len(rows) == 0 {
		t.Fatalf("%d console rows, want 1 to 100", len(rows))
	}
	if ev.Cut == nil {
		t.Fatalf("cut is nil")
	}
	if ev.Cut.ConsoleLines+len(rows) != ev.Counts.ConsoleLines {
		t.Errorf("cut.consoleLines %d + %d rows != counts.consoleLines %d", ev.Cut.ConsoleLines, len(rows), ev.Counts.ConsoleLines)
	}
	htmlReport := evidenceQAText(evidenceQAReport(t, rig, dir, on, "html", "en"))
	mdReport := evidenceQAReport(t, rig, dir, on, "md", "en")
	cutLine := fmt.Sprintf("%d older lines not shown", ev.Cut.ConsoleLines)
	fullLine := "The browser's list was full: older lines, errors included, are missing or may be."
	evidenceQAHolds(t, "flood HTML", htmlReport, cutLine, fullLine)
	evidenceQAHolds(t, "flood Markdown", mdReport, cutLine, fullLine)
	offMs, onMs := off.attempt(t).DurationMs, on.attempt(t).DurationMs
	t.Logf("flood: off %d ms, on %d ms, added %d ms", offMs, onMs, onMs-offMs)
	if onMs > offMs+2000 {
		t.Errorf("flood attempt took %d ms with the setting on, %d ms off: over 2 s more", onMs, offMs)
	}
}

func TestEvidenceConsoleLongLine(t *testing.T) {
	skipWithoutChrome(t)
	rig := newTBRig(t)
	type twoResult struct {
		r        evidenceRun
		dir      string
		outcomes []string
	}
	run := func(mode string) twoResult {
		port := startEvidencePage(t, url.Values{"mode": {"long"}, "n": {"70"}}.Encode())
		dir := consoleProject(t, "http://127.0.0.1:"+port, mode)
		s1 := &tbSteps{}
		s1.dpad("SELECT")
		s1.wait(predText("status", "done"))
		s1.assert(predExists(evidenceQAMissing))
		writeConsoleTest(t, dir, "a.fahis.yaml", "long first", s1, evidenceFinallyLeft)
		s2 := &tbSteps{}
		s2.dpad("RIGHT")
		s2.assert(predExists("status"))
		writeConsoleTest(t, dir, "b.fahis.yaml", "long second", s2, "")
		r, outcomes := runTwoConsoleTests(t, rig, dir, "a.fahis.yaml", "b.fahis.yaml")
		rig.noToolCalls()
		logConsoleClocks(t, "long "+mode, r.rec)
		return twoResult{r: r, dir: dir, outcomes: outcomes}
	}
	off := run("off")
	on := run("all")
	if on.r.res.code != off.r.res.code || on.r.rec.ExitCode != off.r.rec.ExitCode {
		t.Errorf("exit on=%d (record %d), off=%d (record %d)", on.r.res.code, on.r.rec.ExitCode, off.r.res.code, off.r.rec.ExitCode)
	}
	for i := 0; i < 2; i++ {
		a, b := on.r.rec.Tests[i], off.r.rec.Tests[i]
		if a.Result != b.Result || a.ExitCode != b.ExitCode {
			t.Errorf("test %d: on result=%s exit=%d, off result=%s exit=%d", i, a.Result, a.ExitCode, b.Result, b.ExitCode)
		}
	}
	onA, offA := consoleLastAttempt(t, on.r.rec, 0), consoleLastAttempt(t, off.r.rec, 0)
	if onA.Result != offA.Result || onA.ErrorCode != offA.ErrorCode {
		t.Errorf("first test attempt on result=%s code=%s, off result=%s code=%s", onA.Result, onA.ErrorCode, offA.Result, offA.ErrorCode)
	}
	if !slices.Equal(consoleOwnSteps(onA), consoleOwnSteps(offA)) {
		t.Errorf("first test steps differ:\non:  %+v\noff: %+v", consoleOwnSteps(onA), consoleOwnSteps(offA))
	}
	if !slices.Equal(consoleCleanupSteps(onA), consoleCleanupSteps(offA)) {
		t.Errorf("finally steps differ:\non:  %+v\noff: %+v", consoleCleanupSteps(onA), consoleCleanupSteps(offA))
	}
	onF, onOK := consoleFailedStep(onA)
	offF, offOK := consoleFailedStep(offA)
	if onOK != offOK || onF != offF {
		t.Errorf("failing step on=%+v (%v), off=%+v (%v)", onF, onOK, offF, offOK)
	}
	if on.outcomes[1] != off.outcomes[1] {
		t.Errorf("second test outcome differs:\non:  %s\noff: %s", on.outcomes[1], off.outcomes[1])
	}
	t.Logf("70 MB: off first attempt %d ms, second attempt %d ms, run %d ms, second test %s; on first attempt %d ms, second attempt %d ms, run %d ms, second test %s",
		consoleDurationMs(off.r.rec.Tests[0]), consoleDurationMs(off.r.rec.Tests[1]), off.r.rec.DurationMs, off.r.rec.Tests[1].Result,
		consoleDurationMs(on.r.rec.Tests[0]), consoleDurationMs(on.r.rec.Tests[1]), on.r.rec.DurationMs, on.r.rec.Tests[1].Result)
	if on.r.rec.Tests[0].Device == nil {
		t.Fatalf("device is missing")
	}
	engine := on.r.rec.Tests[0].Device.Engine
	if engine == "" {
		t.Fatalf("device.engine is empty")
	}
	if strings.Contains(engine, "Chrome/63.") {
		if on.r.rec.Tests[1].Result == runner.Passed || off.r.rec.Tests[1].Result == runner.Passed {
			t.Errorf("second test passed on an old browser where the page is gone: on=%s off=%s", on.r.rec.Tests[1].Result, off.r.rec.Tests[1].Result)
		}
		ev := consoleLastAttempt(t, on.r.rec, 0).Evidence
		if ev == nil || ev.Console == nil || ev.Console.Status != "failed" {
			t.Fatalf("on console = %+v", ev)
		}
		htmlReport := evidenceQAText(evidenceQAReport(t, rig, on.dir, on.r, "html", "en"))
		mdReport := evidenceQAReport(t, rig, on.dir, on.r, "md", "en")
		evidenceQAHolds(t, "old browser HTML", htmlReport, "The console could not be read:")
		evidenceQAHolds(t, "old browser Markdown", mdReport, "The console could not be read:")
		return
	}
	if on.r.rec.Tests[1].Result != runner.Passed || off.r.rec.Tests[1].Result != runner.Passed {
		t.Errorf("second test did not pass on Chrome: on=%s off=%s", on.r.rec.Tests[1].Result, off.r.rec.Tests[1].Result)
	}
	ev := consoleLastAttempt(t, on.r.rec, 0).Evidence
	if ev == nil || ev.Console == nil || ev.Console.Status != "read" {
		t.Fatalf("on console = %+v", ev)
	}
	if ev.Cut == nil || ev.Cut.TooLong != 1 {
		t.Errorf("cut = %+v, want tooLong 1", ev.Cut)
	}
}

func TestEvidenceConsoleReload(t *testing.T) {
	skipWithoutChrome(t)
	rig := newTBRig(t)
	c := consoleCase{
		query: "mode=reload",
		mode:  "all",
		extra: []string{"--report", "json,html,md,junit"},
		steps: func(s *tbSteps) {
			s.dpad("SELECT")
			s.wait(predText("status", "done"))
			s.assert(predExists(evidenceQAMissing))
		},
	}
	r, dir := c.run(t, rig)
	if r.res.code == 0 || r.rec.ExitCode == 0 {
		t.Fatalf("exit %d, want a failed run\n%s\n%s", r.res.code, r.res.stdout, r.res.stderr)
	}
	ev := r.evidence(t)
	logConsoleClocks(t, "reload", r.rec)
	if ev.Console == nil || ev.Console.Status != "read" || !ev.Console.Reloaded {
		t.Fatalf("console = %+v", ev.Console)
	}
	if hits := filesHolding(t, consoleRunDir(r), "BEFORE RELOAD"); len(hits) > 0 {
		t.Errorf("BEFORE RELOAD is in run files: %v", hits)
	}
	if strings.Contains(r.res.stdout, "BEFORE RELOAD") || strings.Contains(r.res.stderr, "BEFORE RELOAD") {
		t.Errorf("BEFORE RELOAD is in stdout or stderr")
	}
	rows := consoleRows(ev)
	if len(rows) != 1 || !strings.Contains(rows[0].Text, "AFTER RELOAD") {
		t.Fatalf("console rows = %+v, want one AFTER RELOAD", rows)
	}
	var starts, loaded int
	for _, row := range ev.Rows {
		switch row.Kind {
		case "page_start":
			starts++
		case "page_loaded":
			loaded++
		}
	}
	if starts != 1 || loaded != 1 {
		t.Errorf("page_start rows = %d, page_loaded rows = %d, want 1 and 1", starts, loaded)
	}
	htmlReport := evidenceQAText(evidenceQAReport(t, rig, dir, r, "html", "en"))
	mdReport := evidenceQAReport(t, rig, dir, r, "md", "en")
	reloaded := "The page loaded during this test: lines from before that are lost."
	evidenceQAHolds(t, "reload HTML", htmlReport, reloaded)
	evidenceQAHolds(t, "reload Markdown", mdReport, reloaded)
}

func TestEvidenceConsoleHungPage(t *testing.T) {
	skipWithoutChrome(t)
	rig := newTBRig(t)
	runHang := func(t *testing.T, query, mode, after string, extra ...string) (evidenceRun, string) {
		t.Helper()
		c := consoleCase{
			query: query,
			mode:  mode,
			after: after,
			extra: append([]string{"--timeout", "8s"}, extra...),
			steps: func(s *tbSteps) {
				s.dpad("SELECT")
				s.wait(predExists(evidenceQAMissing))
				s.assert(predExists(evidenceQAMissing))
			},
		}
		return c.run(t, rig)
	}
	t.Run("time without finally", func(t *testing.T) {
		var diffs []int64
		for i := 0; i < 3; i++ {
			off, _ := runHang(t, "mode=hang&n=20000", "off", "")
			on, dir := runHang(t, "mode=hang&n=20000", "all", "")
			if off.res.code == 0 || on.res.code == 0 {
				t.Fatalf("pair %d: off exit %d, on exit %d, want failed runs", i+1, off.res.code, on.res.code)
			}
			ev := on.evidence(t)
			logConsoleClocks(t, fmt.Sprintf("hung pair %d", i+1), on.rec)
			if ev.Console == nil || ev.Console.Status != "failed" || ev.Console.Reason != webtv.ConsoleNoAnswer {
				t.Fatalf("pair %d: console = %+v, want failed %s", i+1, ev.Console, webtv.ConsoleNoAnswer)
			}
			if i == 0 {
				htmlReport := evidenceQAText(evidenceQAReport(t, rig, dir, on, "html", "en"))
				mdReport := evidenceQAReport(t, rig, dir, on, "md", "en")
				evidenceQAHolds(t, "hung HTML", htmlReport, "The console could not be read:")
				if strings.Contains(htmlReport, "The browser holds no console messages from this test.") {
					t.Errorf("hung HTML says no console messages")
				}
				evidenceQAHolds(t, "hung Markdown", mdReport, "The console could not be read:")
				if strings.Contains(mdReport, "The browser holds no console messages from this test.") {
					t.Errorf("hung Markdown says no console messages")
				}
			}
			offMs, onMs := off.attempt(t).DurationMs, on.attempt(t).DurationMs
			t.Logf("hung pair %d: off %d ms, on %d ms, added %d ms", i+1, offMs, onMs, onMs-offMs)
			diffs = append(diffs, onMs-offMs)
		}
		sort.Slice(diffs, func(i, j int) bool { return diffs[i] < diffs[j] })
		median := diffs[len(diffs)/2]
		t.Logf("hung page: median added time %d ms", median)
		if median > 2000 {
			t.Errorf("hung page median added time %d ms, over 2000 ms", median)
		}
	})
	t.Run("finally steps", func(t *testing.T) {
		off, _ := runHang(t, "mode=hang&n=20000", "off", evidenceFinallyLeft)
		on, _ := runHang(t, "mode=hang&n=20000", "all", evidenceFinallyLeft)
		if off.res.code != on.res.code || off.rec.ExitCode != on.rec.ExitCode {
			t.Errorf("exit off=%d (record %d), on=%d (record %d)", off.res.code, off.rec.ExitCode, on.res.code, on.rec.ExitCode)
		}
		offA, onA := consoleLastAttempt(t, off.rec, 0), consoleLastAttempt(t, on.rec, 0)
		if off.rec.Tests[0].Result != on.rec.Tests[0].Result || offA.Result != onA.Result || offA.ErrorCode != onA.ErrorCode {
			t.Errorf("result/code off=%s/%s/%s, on=%s/%s/%s", off.rec.Tests[0].Result, offA.Result, offA.ErrorCode, on.rec.Tests[0].Result, onA.Result, onA.ErrorCode)
		}
		if !slices.Equal(consoleCleanupSteps(offA), consoleCleanupSteps(onA)) {
			t.Errorf("finally steps differ:\noff: %+v\non:  %+v", consoleCleanupSteps(offA), consoleCleanupSteps(onA))
		}
		if !slices.Equal(consoleOwnSteps(offA), consoleOwnSteps(onA)) {
			t.Errorf("test steps differ:\noff: %+v\non:  %+v", consoleOwnSteps(offA), consoleOwnSteps(onA))
		}
		ev := on.evidence(t)
		logConsoleClocks(t, "hung finally", on.rec)
		if ev.Console == nil || ev.Console.Status != "failed" || ev.Console.Reason != webtv.ConsoleNoAnswer {
			t.Errorf("console = %+v", ev.Console)
		}
	})
	t.Run("second test after the hang", func(t *testing.T) {
		run := func(mode string) (evidenceRun, []string) {
			port := startEvidencePage(t, "mode=hang&n=12000")
			dir := consoleProject(t, "http://127.0.0.1:"+port, mode)
			s1 := &tbSteps{}
			s1.dpad("SELECT")
			s1.wait(predExists(evidenceQAMissing))
			s1.assert(predExists(evidenceQAMissing))
			writeConsoleTest(t, dir, "a.fahis.yaml", "hang first", s1, "")
			s2 := &tbSteps{}
			s2.dpad("RIGHT")
			s2.assert(predExists("status"))
			writeConsoleTest(t, dir, "b.fahis.yaml", "hang second", s2, "")
			r, outcomes := runTwoConsoleTests(t, rig, dir, "a.fahis.yaml", "b.fahis.yaml", "--timeout", "8s")
			rig.noToolCalls()
			logConsoleClocks(t, "hang second "+mode, r.rec)
			return r, outcomes
		}
		off, offOut := run("off")
		on, onOut := run("all")
		if off.res.code != on.res.code || off.rec.ExitCode != on.rec.ExitCode {
			t.Errorf("exit off=%d (record %d), on=%d (record %d)", off.res.code, off.rec.ExitCode, on.res.code, on.rec.ExitCode)
		}
		for i := 0; i < 2; i++ {
			if offOut[i] != onOut[i] {
				t.Errorf("test %d outcome differs:\noff: %s\non:  %s", i, offOut[i], onOut[i])
			}
		}
		t.Logf("second test result: off=%s, on=%s", off.rec.Tests[1].Result, on.rec.Tests[1].Result)
		ev := consoleLastAttempt(t, on.rec, 0).Evidence
		if ev == nil || ev.Console == nil || ev.Console.Status != "failed" || ev.Console.Reason != webtv.ConsoleNoAnswer {
			t.Errorf("first test console = %+v", ev)
		}
	})
}

func TestEvidenceConsoleSilentPage(t *testing.T) {
	skipWithoutChrome(t)
	rig := newTBRig(t)
	c := consoleCase{
		query: "mode=plain",
		mode:  "all",
		steps: func(s *tbSteps) {
			s.dpad("SELECT")
			s.wait(predText("status", "done"))
			s.assert(predExists(evidenceQAMissing))
		},
	}
	r, dir := c.run(t, rig)
	if r.res.code == 0 || r.rec.ExitCode == 0 {
		t.Fatalf("exit %d, want a failed run\n%s\n%s", r.res.code, r.res.stdout, r.res.stderr)
	}
	ev := r.evidence(t)
	logConsoleClocks(t, "silent", r.rec)
	if ev.Console == nil || ev.Console.Status != "read" {
		t.Fatalf("console = %+v", ev.Console)
	}
	if rows := consoleRows(ev); len(rows) != 0 {
		t.Errorf("console rows = %+v, want none", rows)
	}
	htmlReport := evidenceQAText(evidenceQAReport(t, rig, dir, r, "html", "en"))
	mdReport := evidenceQAReport(t, rig, dir, r, "md", "en")
	none := "The browser holds no console messages from this test."
	evidenceQAHolds(t, "silent HTML", htmlReport, none)
	evidenceQAHolds(t, "silent Markdown", mdReport, none)
	for what, text := range map[string]string{"HTML": htmlReport, "Markdown": mdReport} {
		if strings.Contains(text, "could not be read") {
			t.Errorf("silent %s says the console could not be read", what)
		}
	}
}

func TestEvidenceConsolePassingRun(t *testing.T) {
	skipWithoutChrome(t)
	for _, mode := range []string{"errors", "all"} {
		t.Run(mode, func(t *testing.T) {
			port := startEvidencePage(t, "mode=plain")
			proxy := startCDPRecorder(t, port)
			rig := newTBRig(t)
			dir := consoleProject(t, "http://127.0.0.1:"+proxy.port, mode)
			s := &tbSteps{}
			s.dpad("RIGHT")
			s.dpad("SELECT")
			s.assert(predFocused("card-1"))
			s.assert(predText("status", "done"))
			file := writeConsoleTest(t, dir, "passing.fahis.yaml", "evidence console passing", s, "")
			r := runEvidence(t, rig, dir, file)
			rig.noToolCalls()
			if r.res.code != 0 || r.rec.ExitCode != 0 || r.rec.Tests[0].Result != runner.Passed {
				t.Fatalf("exit %d (record %d), result %s, want a passed run\n%s\n%s", r.res.code, r.rec.ExitCode, r.rec.Tests[0].Result, r.res.stdout, r.res.stderr)
			}
			pressed := false
			for _, c := range proxy.calls() {
				pressed = pressed || c.Method == "Input.dispatchKeyEvent"
				if !slices.Contains(knownCDPCommands, c.Method) {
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
		})
	}
}

func TestEvidenceConsoleDefaultSettings(t *testing.T) {
	skipWithoutChrome(t)
	secret := consoleSecret(t)
	port := startEvidencePage(t, url.Values{"mode": {"secrets"}, "s": {secret}}.Encode())
	proxy := startCDPRecorder(t, port)
	rig := newTBRig(t)
	dir := consoleProject(t, "http://127.0.0.1:"+proxy.port, "")
	s := &tbSteps{}
	s.dpad("SELECT")
	s.wait(predText("status", "done"))
	s.assert(predExists(evidenceQAMissing))
	file := writeConsoleTest(t, dir, "default.fahis.yaml", "evidence console default", s, "")
	r := runEvidence(t, rig, dir, file, "--report", "json,html,md,junit")
	rig.noToolCalls()
	if r.res.code == 0 || r.rec.ExitCode == 0 {
		t.Fatalf("exit %d, want a failed run\n%s\n%s", r.res.code, r.res.stdout, r.res.stderr)
	}
	ev := r.evidence(t)
	logConsoleClocks(t, "default", r.rec)
	if ev.Console == nil || ev.Console.Status != "off" {
		t.Fatalf("console = %+v", ev.Console)
	}
	if rows := consoleRows(ev); len(rows) != 0 {
		t.Errorf("console rows = %+v, want none", rows)
	}
	if got := proxy.sockets(); got != 1 {
		t.Errorf("%d WebSockets through the relay, want 1", got)
	}
	for _, c := range proxy.calls() {
		if !slices.Contains(knownCDPCommands, c.Method) {
			t.Errorf("new command %s", c.Method)
		}
	}
	htmlReport := evidenceQAText(evidenceQAReport(t, rig, dir, r, "html", "en"))
	mdReport := evidenceQAReport(t, rig, dir, r, "md", "en")
	offLine := `The page's console is not recorded. To record it after a failure, set "privacy": {"failureConsole": "errors"} in fahis.config.json.`
	evidenceQAHolds(t, "default HTML", htmlReport, offLine)
	evidenceQAHolds(t, "default Markdown", mdReport, offLine)
	consoleAssertAbsent(t, "default settings", rig, dir, r, consoleSecretForms(secret))
}

func TestEvidenceConsoleFailingRunThroughRelay(t *testing.T) {
	skipWithoutChrome(t)
	port := startEvidencePage(t, "mode=plain")
	proxy := startCDPRecorder(t, port)
	rig := newTBRig(t)
	dir := consoleProject(t, "http://127.0.0.1:"+proxy.port, "all")
	s := &tbSteps{}
	s.dpad("SELECT")
	s.wait(predText("status", "done"))
	s.assert(predExists(evidenceQAMissing))
	file := writeConsoleTest(t, dir, "failing.fahis.yaml", "evidence console failing relay", s, "")
	r := runEvidence(t, rig, dir, file)
	rig.noToolCalls()
	if r.res.code == 0 || r.rec.ExitCode == 0 {
		t.Fatalf("exit %d, want a failed run\n%s\n%s", r.res.code, r.res.stdout, r.res.stderr)
	}
	ev := r.evidence(t)
	logConsoleClocks(t, "failing relay", r.rec)
	if ev.Console == nil || ev.Console.Status != "read" {
		t.Fatalf("console = %+v", ev.Console)
	}
	if got := proxy.sockets(); got != 2 {
		t.Errorf("%d WebSockets through the relay, want 2", got)
	}
	consoleCommands := []string{"Runtime.evaluate", "Runtime.enable", "Log.enable"}
	var wantExtra []string
	for _, m := range consoleCommands {
		if !slices.Contains(knownCDPCommands, m) {
			wantExtra = append(wantExtra, m)
		}
	}
	slices.Sort(wantExtra)
	seenExtra := map[string]bool{}
	var gotExtra []string
	for _, c := range proxy.calls() {
		if slices.Contains(knownCDPCommands, c.Method) {
			continue
		}
		if c.At.Before(ev.FailedAt) {
			t.Errorf("command %s at %s came before the failure at %s", c.Method, c.At, ev.FailedAt)
		}
		if !seenExtra[c.Method] {
			seenExtra[c.Method] = true
			gotExtra = append(gotExtra, c.Method)
		}
	}
	slices.Sort(gotExtra)
	if !slices.Equal(gotExtra, wantExtra) {
		t.Errorf("commands outside knownCDPCommands = %v, want %v", gotExtra, wantExtra)
	}
}

func TestEvidenceConsoleOrderAndClock(t *testing.T) {
	skipWithoutChrome(t)
	t.Run("echo order", func(t *testing.T) {
		rig := newTBRig(t)
		c := consoleCase{
			query: "mode=echo",
			mode:  "all",
			steps: func(s *tbSteps) {
				s.dpad("RIGHT")
				s.dpad("LEFT")
				s.dpad("UP") // each key once: equal lines are one row
				s.assert(predExists(evidenceQAMissing))
			},
		}
		r, _ := c.run(t, rig)
		if r.res.code == 0 || r.rec.ExitCode == 0 {
			t.Fatalf("exit %d, want a failed run\n%s\n%s", r.res.code, r.res.stdout, r.res.stderr)
		}
		ev := r.evidence(t)
		logConsoleClocks(t, "echo", r.rec)
		if ev.Console == nil || ev.Console.Status != "read" {
			t.Fatalf("console = %+v", ev.Console)
		}
		var keys, lines []runner.EvidenceRow
		for _, row := range ev.Rows {
			if row.Kind == "key" {
				keys = append(keys, row)
			}
			if row.Kind == "console" && strings.HasPrefix(row.Text, "key ") {
				lines = append(lines, row)
			}
		}
		if len(keys) != 3 || len(lines) != 3 {
			t.Fatalf("%d key rows and %d key lines, want 3 and 3: %+v", len(keys), len(lines), ev.Rows)
		}
		wantKeys := []string{"RIGHT", "LEFT", "UP"}
		for i := range keys {
			if keys[i].Key != wantKeys[i] {
				t.Errorf("key row %d = %s, want %s", i, keys[i].Key, wantKeys[i])
			}
			if want := "key " + keys[i].Key; lines[i].Text != want {
				t.Errorf("key line %d = %q, want %q (belongs to key row %d)", i, lines[i].Text, want, i)
			}
			if lines[i].At.Before(keys[i].At) && !lines[i].OrderUncertain {
				t.Errorf("key line %d at %s is before its key row at %s and is not order uncertain", i, lines[i].At, keys[i].At)
			}
		}
	})
	t.Run("fake date", func(t *testing.T) {
		rig := newTBRig(t)
		c := consoleCase{
			query: "mode=fakedate",
			mode:  "all",
			steps: func(s *tbSteps) {
				s.dpad("SELECT")
				s.wait(predText("status", "done"))
				s.assert(predExists(evidenceQAMissing))
			},
		}
		r, _ := c.run(t, rig)
		if r.res.code == 0 || r.rec.ExitCode == 0 {
			t.Fatalf("exit %d, want a failed run\n%s\n%s", r.res.code, r.res.stdout, r.res.stderr)
		}
		ev := r.evidence(t)
		logConsoleClocks(t, "fakedate", r.rec)
		if ev.Console == nil || ev.Console.Status != "read" {
			t.Fatalf("console = %+v", ev.Console)
		}
		var fake []runner.EvidenceRow
		for _, row := range consoleRows(ev) {
			if strings.Contains(row.Text, "FAKE") {
				fake = append(fake, row)
			}
		}
		if len(fake) != 1 {
			t.Fatalf("%d FAKE rows, want 1: %+v", len(fake), consoleRows(ev))
		}
		start := r.rec.StartedAt
		end := start.Add(time.Duration(r.rec.DurationMs) * time.Millisecond)
		if fake[0].At.Before(start.Add(-5*time.Second)) || fake[0].At.After(end.Add(5*time.Second)) {
			t.Errorf("FAKE at %s is not within 5 s of the run (%s to %s)", fake[0].At, start, end)
		}
	})
}

func TestEvidenceConsoleMarkup(t *testing.T) {
	skipWithoutChrome(t)
	rig := newTBRig(t)
	c := consoleCase{
		query: "mode=markup",
		mode:  "all",
		extra: []string{"--report", "json,html,md,junit"},
		steps: func(s *tbSteps) {
			s.dpad("SELECT")
			s.wait(predText("status", "done"))
			s.assert(predExists(evidenceQAMissing))
		},
	}
	r, dir := c.run(t, rig)
	if r.res.code == 0 || r.rec.ExitCode == 0 {
		t.Fatalf("exit %d, want a failed run\n%s\n%s", r.res.code, r.res.stdout, r.res.stderr)
	}
	ev := r.evidence(t)
	logConsoleClocks(t, "markup", r.rec)
	if ev.Console == nil || ev.Console.Status != "read" {
		t.Fatalf("console = %+v", ev.Console)
	}
	rows := consoleRows(ev)
	if len(rows) != 5 {
		t.Fatalf("%d console rows, want 5: %+v", len(rows), rows)
	}
	wantTexts := map[string]bool{
		"<img src=x onerror=alert(1)>": true,
		"```":                          true,
		"# x":                          true,
		"[31m":                         true,
		"abc":                          true,
	}
	for _, row := range rows {
		if !wantTexts[row.Text] {
			t.Errorf("unexpected console row text %q", row.Text)
		}
		delete(wantTexts, row.Text)
	}
	if len(wantTexts) != 0 {
		t.Errorf("missing console row texts: %v", wantTexts)
	}
	needles := []string{"\x1b", "\u202e", `\u001b`, `\u202e`}
	runDir := consoleRunDir(r)
	if err := filepath.WalkDir(runDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || strings.HasSuffix(strings.ToLower(p), ".png") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, needle := range needles {
			if strings.Contains(string(b), needle) {
				t.Errorf("text file %s holds %q", p, needle)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, needle := range needles {
		if strings.Contains(r.res.stdout, needle) || strings.Contains(r.res.stderr, needle) {
			t.Errorf("stdout or stderr holds %q", needle)
		}
	}
	htmlReport := evidenceQAReport(t, rig, dir, r, "html", "en")
	if strings.Contains(htmlReport, "<img src=x") {
		t.Errorf("the HTML holds <img src=x")
	}
	mdReport := evidenceQAReport(t, rig, dir, r, "md", "en")
	lines := strings.Split(mdReport, "\n")
	openAt, closeAt := -1, -1
	var fence string
	for i, line := range lines {
		if strings.HasSuffix(line, "text") {
			ticks := strings.TrimSuffix(line, "text")
			if len(ticks) >= 3 && strings.Trim(ticks, "`") == "" {
				openAt, fence = i, ticks
				break
			}
		}
	}
	if openAt < 0 {
		t.Fatalf("no Markdown timeline fence:\n%s", mdReport)
	}
	if len(fence) <= 3 {
		t.Errorf("Markdown fence %q is not longer than three backticks", fence)
	}
	for i := openAt + 1; i < len(lines); i++ {
		if lines[i] == fence {
			closeAt = i
			break
		}
	}
	if closeAt < 0 {
		t.Fatalf("no closing fence %q:\n%s", fence, mdReport)
	}
	block := strings.Join(lines[openAt+1:closeAt], "\n")
	inside := []string{
		`console, log: <img src=x onerror=alert(1)>`,
		"console, log: ```",
		"console, log: # x",
		"console, log: [31m",
		"console, log: abc",
	}
	for _, s := range inside {
		if !strings.Contains(block, s) {
			t.Errorf("Markdown fence does not hold %q:\n%s", s, mdReport)
		}
		for i, line := range lines {
			if i >= openAt+1 && i < closeAt {
				continue
			}
			if strings.Contains(line, s) {
				t.Errorf("line %d holds %q outside the fence", i+1, s)
			}
		}
	}
}

// consoleRowsSum is what the console rows stand for: their counts, a row of one line as 1.
func consoleRowsSum(rows []runner.EvidenceRow) int {
	n := 0
	for _, r := range rows {
		if r.Count > 1 {
			n += r.Count
		} else {
			n++
		}
	}
	return n
}

func TestEvidenceConsoleRetries(t *testing.T) {
	skipWithoutChrome(t)
	rig := newTBRig(t)
	c := consoleCase{
		query: "mode=retry&n=60",
		mode:  "all",
		steps: func(s *tbSteps) {
			s.dpad("SELECT")
			for i := 0; i < 10; i++ {
				s.add("wait: {predicate: " + predText("seen", fmt.Sprint(i)) + ", timeoutMs: 15000}")
				s.dpad("RIGHT")
			}
			s.add("wait: {predicate: " + predText("status", "done") + ", timeoutMs: 15000}")
			s.assert(predExists(evidenceQAMissing))
		},
	}
	r, dir := c.run(t, rig)
	if r.res.code == 0 || r.rec.ExitCode == 0 {
		t.Fatalf("exit %d, want a failed run\n%s\n%s", r.res.code, r.res.stdout, r.res.stderr)
	}
	ev := r.evidence(t)
	logConsoleClocks(t, "retries", r.rec)
	if ev.Console == nil || ev.Console.Status != "read" {
		t.Fatalf("console = %+v", ev.Console)
	}
	if ev.Console.Incomplete {
		t.Errorf("console.incomplete is set")
	}
	if ev.Cut != nil {
		t.Errorf("cut = %+v, want none", ev.Cut)
	}
	rows := consoleRows(ev)
	var keys []runner.EvidenceRow
	for _, row := range ev.Rows {
		if row.Kind == "key" {
			keys = append(keys, row)
		}
	}
	retry := map[int]runner.EvidenceRow{}
	var notes, keyLines, own []runner.EvidenceRow
	for _, row := range rows {
		switch {
		case strings.HasPrefix(row.Text, "retry failed: missing-"):
			k := int(row.Text[len(row.Text)-1] - '0')
			if _, dup := retry[k]; dup {
				t.Errorf("two rows for %q", row.Text)
			}
			retry[k] = row
		case strings.HasPrefix(row.Text, "note "):
			notes = append(notes, row)
		case strings.HasPrefix(row.Text, "key "):
			keyLines = append(keyLines, row)
		default:
			own = append(own, row)
		}
	}
	if len(retry) != 5 {
		t.Fatalf("%d rows of retry failed, want 5: %+v", len(retry), rows)
	}
	for k := 0; k < 5; k++ {
		row, ok := retry[k]
		if !ok {
			t.Errorf("no row for missing-%d", k)
			continue
		}
		if row.Text != fmt.Sprintf("retry failed: missing-%d", k) || row.Count != 30 {
			t.Errorf("row %q count %d, want count 30", row.Text, row.Count)
		}
		if row.LastAt == nil || !row.LastAt.After(row.At) {
			t.Errorf("row %q: lastAt %v is not after at %s", row.Text, row.LastAt, row.At)
		}
	}
	switch {
	case len(own) == 5:
		for _, row := range own {
			if row.Count != 30 {
				t.Errorf("the browser's row %q has count %d, want 30", row.Text, row.Count)
			}
		}
		t.Logf("the browser names the address: %d rows of its own, e.g. %q", len(own), own[0].Text)
	case len(own) == 1 && own[0].Count == 150:
		t.Logf("the browser names no address: 1 row of its own, count 150: %q", own[0].Text)
	default:
		t.Errorf("the browser's own rows: %d, want 5 with count 30 or 1 with 150: %+v", len(own), own)
	}
	if len(notes) != 54 {
		t.Fatalf("%d note rows, want 54", len(notes))
	}
	for i, row := range notes {
		if want := fmt.Sprintf("note %d", i+1); row.Text != want {
			t.Errorf("note row %d = %q, want %q", i, row.Text, want)
		}
		if row.Count != 0 || row.LastAt != nil {
			t.Errorf("row %q has count %d, lastAt %v", row.Text, row.Count, row.LastAt)
		}
	}
	wantKeys := append([]string{"SELECT"}, strings.Split(strings.Repeat("RIGHT,", 10), ",")[:10]...)
	if len(keys) != 11 || len(keyLines) != 11 {
		t.Fatalf("%d key rows and %d key lines, want 11 and 11", len(keys), len(keyLines))
	}
	for i := range keys {
		if keys[i].Key != wantKeys[i] {
			t.Errorf("key row %d = %s, want %s", i, keys[i].Key, wantKeys[i])
		}
		if want := fmt.Sprintf("key %d %s", i+1, wantKeys[i]); keyLines[i].Text != want {
			t.Errorf("key line %d = %q, want %q", i, keyLines[i].Text, want)
		}
		if keyLines[i].At.Before(keys[i].At) && !keyLines[i].OrderUncertain {
			t.Errorf("key line %d at %s is before its key row at %s and is not order uncertain", i+1, keyLines[i].At, keys[i].At)
		}
		if i+1 < len(keys) && !keyLines[i].At.Before(keys[i+1].At) {
			t.Errorf("key line %d at %s is not before key row %d at %s", i+1, keyLines[i].At, i+2, keys[i+1].At)
		}
	}
	if sum := consoleRowsSum(rows); sum != ev.Counts.ConsoleLines || sum != 365 {
		t.Errorf("rows stand for %d lines, counts.consoleLines = %d, want both 365", sum, ev.Counts.ConsoleLines)
	}

	html := map[string]string{}
	for _, lang := range []string{"en", "ar"} {
		html[lang] = evidenceQAText(evidenceQATimeline(t, evidenceQAReport(t, rig, dir, r, "html", lang)))
	}
	joined := map[string]string{"en": "(×30, last at", "ar": "(×30، وآخرها"}
	for lang, page := range html {
		for k := 0; k < 5; k++ {
			evidenceQAHolds(t, "HTML "+lang, page, fmt.Sprintf("retry failed: missing-%d %s", k, joined[lang]))
		}
	}
	md := evidenceQAReport(t, rig, dir, r, "md", "en")
	mdRows := evidenceQAMarkdownRows(t, md)
	mdRows = slices.DeleteFunc(mdRows, func(row string) bool { return strings.HasPrefix(row, "…") })
	if len(mdRows) < 10 || len(mdRows) > 12 { // the last 10, the last key and the first error after it
		t.Fatalf("Markdown shows %d rows, want 10 to 12", len(mdRows))
	}
	evidenceQAHolds(t, "Markdown", md, fmt.Sprintf("The last 10 of %d rows", len(ev.Rows)))
	// The errors began a minute before the failure and still repeat: a row with fewer than 10 rows whose last line came later is in
	// Markdown, at its first time and in the order of run.json.
	lastOf := func(row runner.EvidenceRow) time.Time {
		if row.LastAt != nil {
			return *row.LastAt
		}
		return row.At
	}
	next, repeating := 0, 0
	for i, row := range ev.Rows {
		later := 0
		for k, other := range ev.Rows {
			if k != i && !lastOf(other).Before(lastOf(row)) {
				later++
			}
		}
		if later >= 10 {
			continue
		}
		words := row.Text
		if row.Count > 1 {
			repeating++
			words = fmt.Sprintf("%s (×%d, last at", row.Text, row.Count)
		}
		for next < len(mdRows) && !(strings.HasPrefix(mdRows[next], row.At.UTC().Format("15:04:05.000")) && strings.Contains(mdRows[next], words)) {
			next++
		}
		if next == len(mdRows) {
			t.Fatalf("Markdown does not have %q at its first time and in its place:\n%s", words, strings.Join(mdRows, "\n"))
		}
		next++
	}
	if repeating < 5 || !strings.Contains(mdRows[len(mdRows)-1], "step started: assert") {
		t.Errorf("%d repeating errors belong in Markdown, want 5 or more, and the failed step last:\n%s", repeating, strings.Join(mdRows, "\n"))
	}
}

func TestEvidenceConsoleManyPrivateValues(t *testing.T) {
	skipWithoutChrome(t)
	var names, values []string
	for i := 0; i < 200; i++ {
		name := fmt.Sprintf("FAHIS_E2E_P%03d", i)
		v := consoleRandom(t, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789", 12)
		t.Setenv(name, v)
		names = append(names, name)
		values = append(values, v)
	}
	t.Setenv("FAHIS_E2E_SECRET", consoleSecret(t))
	rig := newTBRig(t) // after the variables: it copies the environment
	c := consoleCase{
		query: url.Values{"mode": {"flood"}, "n": {"1000"}, "len": {"5000"}, "s": {strings.Join(values, " ")}}.Encode(),
		env:   names,
		steps: func(s *tbSteps) {
			s.dpad("SELECT")
			s.wait(predText("status", "done"))
			s.assert(predExists(evidenceQAMissing))
		},
	}
	c.mode = "off"
	off, offDir, _ := c.runWithPort(t, rig)
	if off.res.code == 0 || off.rec.ExitCode == 0 {
		t.Fatalf("off exit %d, want a failed run\n%s\n%s", off.res.code, off.res.stdout, off.res.stderr)
	}
	consoleAssertAbsent(t, "many values, setting off", rig, offDir, off, values)
	c.mode = "all"
	on, dir, _ := c.runWithPort(t, rig)
	if on.res.code == 0 || on.rec.ExitCode == 0 {
		t.Fatalf("on exit %d, want a failed run\n%s\n%s", on.res.code, on.res.stdout, on.res.stderr)
	}
	ev := on.evidence(t)
	if ev.Console == nil || ev.Console.Status != "read" {
		t.Fatalf("console = %+v", ev.Console)
	}
	rows := consoleRows(ev)
	offMs, onMs := off.attempt(t).DurationMs, on.attempt(t).DurationMs
	t.Logf("many values: off %d ms, on %d ms, added %d ms; %d console rows; incomplete=%v", offMs, onMs, onMs-offMs, len(rows), ev.Console.Incomplete)
	if onMs > offMs+2000 {
		t.Errorf("the attempt took %d ms with the setting on, %d ms off: over 2 s more", onMs, offMs)
	}
	flood := 0
	for _, row := range rows {
		if strings.HasPrefix(row.Text, "flood ") {
			flood++
		}
	}
	if flood == 0 {
		t.Errorf("no flood row among %d console rows", len(rows))
	}
	cutLines := 0
	if ev.Cut != nil {
		cutLines = ev.Cut.ConsoleLines
	}
	if got := consoleRowsSum(rows) + cutLines; got != ev.Counts.ConsoleLines {
		t.Errorf("rows %d + cut %d != counts.consoleLines %d", consoleRowsSum(rows), cutLines, ev.Counts.ConsoleLines)
	}
	consoleAssertAbsent(t, "many values", rig, dir, on, values)
}
