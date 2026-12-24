package reporter

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/i18n"
	"github.com/pinsay-dev/fahis/internal/runner"
)

func f(v float64) *float64 { return &v }

func timedKey(key string, med, lo, hi, p10, p90 float64, n int) runner.KeyResult {
	return runner.KeyResult{Key: key, MedianMs: f(med), FastestMs: f(lo), SlowestMs: f(hi), P10Ms: f(p10), P90Ms: f(p90), Responses: n}
}

func responseStep(res *runner.ResponseResult, status, code, msg string, warns ...string) runner.StepResult {
	return runner.StepResult{ID: "m1", Op: "measure_response", Status: status, ErrorCode: code, Message: msg, DurationMs: 4000, Response: res, Warnings: warns}
}

func measureTest(name string, res runner.Result, st runner.StepResult) runner.TestResult {
	return test("tests/"+name+".fahis.yaml", name, res, attempt(1, res, st.ErrorCode, st))
}

type measureCase struct {
	name   string
	run    *runner.RunResult
	secret string
}

func measureCases() []measureCase {
	browser := "Chrome/63.0.3239.0"
	// A pass without a limit.
	nolimit := &runner.ResponseResult{Browser: browser, Presses: 5, CPUSlowdown: runner.SlowdownResult{Asked: 1, Measured: 1},
		Rounds: []runner.RoundResult{{Keys: []runner.KeyResult{timedKey("RIGHT", 22.3, 20.1, 26, 20.6, 24.8, 5), timedKey("ENTER", 8, 7.5, 9.1, 7.6, 8.9, 5)}}}}
	// Over the limit once: round 2 is under it.
	once := &runner.ResponseResult{Browser: browser, In: "#grid", Presses: 5, LimitMs: 100, CPUSlowdown: runner.SlowdownResult{Asked: 4, Measured: 2.3},
		Rounds: []runner.RoundResult{
			{Keys: []runner.KeyResult{timedKey("RIGHT", 120.5, 110, 140.2, 111, 135, 5), timedKey("LEFT", 40, 38, 45, 38.5, 44, 5)}},
			{Keys: []runner.KeyResult{timedKey("RIGHT", 96.4, 90, 101.3, 91, 100, 5)}}}}
	// Over the limit twice.
	twice := &runner.ResponseResult{Browser: browser, Presses: 5, LimitMs: 100, CPUSlowdown: runner.SlowdownResult{Asked: 4, Measured: 3.9},
		Rounds: []runner.RoundResult{
			{Keys: []runner.KeyResult{timedKey("RIGHT", 120.5, 110, 140.2, 111, 135, 5)}},
			{Keys: []runner.KeyResult{timedKey("RIGHT", 131, 120, 150, 121, 148, 5)}}}}
	// A dead LEFT beside RIGHT: no time for either.
	dead := &runner.ResponseResult{Browser: browser, Presses: 3, LimitMs: 100, CPUSlowdown: runner.SlowdownResult{Asked: 1, Measured: 1},
		Rounds: []runner.RoundResult{{Keys: []runner.KeyResult{{Key: "LEFT", NoResponse: 3}, {Key: "RIGHT", Responses: 3}}}}}
	// Failed before the slowdown was measured.
	early := &runner.ResponseResult{Browser: browser, Presses: 5, LimitMs: 100, CPUSlowdown: runner.SlowdownResult{Asked: 4}, Rounds: []runner.RoundResult{}}
	// Layers over the maximum: a 28768-byte layer, one without an owner, one over 1 MiB.
	layers := &runner.LayersResult{Browser: browser, All: 14, Drawing: 11, EstimatedBytes: 8493465, MaxLayers: 10,
		Largest: []runner.LayerResult{
			{Width: 1920, Height: 1080, EstimatedBytes: 8294400, Reasons: []string{"RootScroller", "ScrollsOverflow"}, Tag: "div", ID: "grid", Classes: []string{"row"}},
			{Width: 120, Height: 60, EstimatedBytes: 28768, Reasons: []string{}},
			{Width: 10, Height: 10, EstimatedBytes: 400, Reasons: []string{"WillChangeTransform"}, Tag: "span"}}}
	layersOK := &runner.LayersResult{Browser: browser, All: 3, Drawing: 2, EstimatedBytes: 1000, Largest: []runner.LayerResult{}}
	// A secret inside a class name, the watched element and the browser.
	leak := &runner.LayersResult{Browser: browser + " tok-9f3a", All: 2, Drawing: 1, EstimatedBytes: 2048, MaxLayers: 5,
		Largest: []runner.LayerResult{{Width: 8, Height: 8, EstimatedBytes: 2048, Reasons: []string{"Opacity"}, Tag: "div", ID: "id-tok-9f3a", Classes: []string{"user-tok-9f3a", "row"}}}}
	leakResp := &runner.ResponseResult{Browser: browser, In: "#tok-9f3a", Presses: 1, CPUSlowdown: runner.SlowdownResult{Asked: 1, Measured: 1},
		Rounds: []runner.RoundResult{{Keys: []runner.KeyResult{timedKey("UP", 5, 5, 5, 5, 5, 1)}}}}

	over := "step m1: RIGHT: median 120.5 ms, then 131.0 ms; the limit is 100 ms"
	secret := "tok-9f3a"
	secretRun := run(measureTest("leak", runner.Passed, runner.StepResult{ID: "m2", Op: "measure_layers", Status: runner.StepPassed, Layers: leak}),
		measureTest("leakr", runner.Passed, responseStep(leakResp, runner.StepPassed, "", "")))
	secretRun.SecretValues = []string{secret}
	return []measureCase{
		{name: "nolimit", run: run(measureTest("nolimit", runner.Passed, responseStep(nolimit, runner.StepPassed, "", "")))},
		{name: "over_once", run: run(measureTest("once", runner.Passed, responseStep(once, runner.StepPassed, "", "",
			"RIGHT: median 120.5 ms, then 96.4 ms: close to the limit of 100 ms")))},
		{name: "over_twice", run: run(measureTest("twice", runner.Failed, responseStep(twice, runner.StepFailed, "ASSERTION_FAILED", over)))},
		{name: "no_response", run: run(measureTest("dead", runner.Failed, responseStep(dead, runner.StepFailed, "ASSERTION_FAILED", "LEFT: no response within 2 s in 3 of 3 presses")))},
		{name: "not_measured", run: run(measureTest("early", runner.InfrastructureError, responseStep(early, runner.StepFailed, "DRIVER_ERROR", "the browser went away")))},
		{name: "layers_over", run: run(measureTest("layers", runner.Failed, runner.StepResult{ID: "m2", Op: "measure_layers", Status: runner.StepFailed,
			ErrorCode: "ASSERTION_FAILED", Message: "11 layers draw; the maximum is 10", Layers: layers}))},
		{name: "layers_empty", run: run(measureTest("layersok", runner.Passed, runner.StepResult{ID: "m3", Op: "measure_layers", Status: runner.StepPassed, Layers: layersOK}))},
		{name: "secret", run: secretRun, secret: secret},
	}
}

var measureBlock = regexp.MustCompile(`(?s)<div class="measure">.*?</div></td>`)

// htmlBlocks is the new block of every step of a page, one tag per line.
func htmlBlocks(page []byte) []byte {
	var out []string
	for _, m := range measureBlock.FindAll(page, -1) {
		out = append(out, strings.ReplaceAll(strings.TrimSuffix(string(m), "</td>"), "><", ">\n<"))
	}
	if len(out) == 0 {
		return nil
	}
	return []byte(strings.Join(out, "\n") + "\n")
}

func measureGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	p := filepath.Join("testdata", "measure", name)
	if os.Getenv("FAHIS_WRITE_MEASURE_GOLDEN") == "1" {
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

func TestMeasureGoldens(t *testing.T) {
	for _, c := range measureCases() {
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
			if c.secret != "" {
				for _, out := range [][]byte{md, page} {
					if bytes.Contains(out, []byte(c.secret)) {
						t.Fatalf("%s %s: the secret value is in the report", c.name, lang)
					}
				}
			}
			measureGolden(t, fmt.Sprintf("%s.%s.md", c.name, lang), md)
			measureGolden(t, fmt.Sprintf("%s.%s.html", c.name, lang), htmlBlocks(page))
		}
	}
}

func TestMeasureOldRecordStillRenders(t *testing.T) {
	data, err := mixedAllRecord().MarshalCanonical()
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte(`"response"`)) || bytes.Contains(data, []byte(`"layers"`)) {
		t.Fatal("a step without a result writes the new members")
	}
	rec, err := ParseRecord(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for _, lang := range []i18n.Lang{i18n.EN, i18n.AR} {
		page, err := Render(rec, "html", RenderOptions{Lang: lang})
		if err != nil || htmlBlocks(page) != nil {
			t.Fatalf("html %s: %v", lang, err)
		}
		md, err := Render(rec, "md", RenderOptions{Lang: lang})
		if err != nil {
			t.Fatalf("md %s: %v", lang, err)
		}
		if strings.Contains(string(md), "## "+htmlText[lang]["rt.title"]) || strings.Contains(string(md), "## "+htmlText[lang]["ly.title"]) {
			t.Fatalf("md %s: a section without a result", lang)
		}
	}
}

// The reports of a record without the two results are byte-identical to what 04c1607 wrote.
func TestMeasureLeavesOtherReportsAlone(t *testing.T) {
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
		{"json", "", "25fae2b57aca9811f78bc4a9da54770d1f220ccf8e58c6456745a761ead6b9c8"},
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

func TestMeasureRecordRoundTrips(t *testing.T) {
	for _, c := range measureCases() {
		rec := BuildRecord(c.run)
		data, err := rec.MarshalCanonical()
		if err != nil {
			t.Fatal(err)
		}
		back, err := ParseRecord(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		again, err := back.MarshalCanonical()
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !bytes.Equal(data, again) {
			t.Fatalf("%s: the record changed on the way back", c.name)
		}
		if c.secret != "" && bytes.Contains(data, []byte(c.secret)) {
			t.Fatalf("%s: the secret value is in the record", c.name)
		}
	}
}

func TestMeasureRecordCopiesDeeply(t *testing.T) {
	c := measureCases()[1]
	rec := BuildRecord(c.run)
	src := c.run.Tests[0].Attempts[0].Steps[0].Response
	*rec.Tests[0].Attempts[0].Steps[0].Response.Rounds[0].Keys[0].MedianMs = 1
	if *src.Rounds[0].Keys[0].MedianMs == 1 {
		t.Fatal("the record shares the runner's numbers")
	}
}

func TestMeasureJUnitDetail(t *testing.T) {
	cs := measureCases()
	for _, c := range []struct {
		i    int
		want []string
	}{
		{2, []string{"cpu slowdown: asked 4x, measured 3.9x", "browser: Chrome/63.0.3239.0"}},
		{4, []string{"cpu slowdown: asked 4x&#xA;", "browser: Chrome/63.0.3239.0"}},
		{5, []string{"browser: Chrome/63.0.3239.0"}},
	} {
		x, err := RenderJUnit(BuildRecord(cs[c.i].run))
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range c.want {
			if !strings.Contains(string(x), w) {
				t.Errorf("%s: no %q in\n%s", cs[c.i].name, w, x)
			}
		}
		if strings.Contains(string(x), "measured 0") {
			t.Errorf("%s: a slowdown of 0 is shown", cs[c.i].name)
		}
	}
	x, err := RenderJUnit(BuildRecord(cs[1].run)) // a pass: no detail at all
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(x), "cpu slowdown") {
		t.Error("a passing step has detail")
	}
}

func TestMemoryText(t *testing.T) {
	tbl := htmlText[i18n.EN]
	for b, want := range map[int64]string{0: "0 KB", 1: "1 KB", 28768: "29 KB", 1048575: "1024 KB", 1 << 20: "1.0 MB", 8294400: "7.9 MB"} {
		if got := memText(tbl, b); got != want {
			t.Errorf("%d: %q, want %q", b, got, want)
		}
	}
	if got := memText(htmlText[i18n.AR], 8294400); got != "7.9 ميغابايت" {
		t.Error(got)
	}
	if got := memText(htmlText[i18n.AR], 28768); got != "29 كيلوبايت" {
		t.Error(got)
	}
}

// The block is a row of its own over the whole table, right after its step's row, never inside the message cell.
func TestMeasureBlockHasARowOfItsOwn(t *testing.T) {
	const open = `</tr><tr><td colspan="8"><div class="measure">`
	for _, c := range measureCases() {
		page, err := Render(BuildRecord(c.run), "html", RenderOptions{Lang: i18n.EN})
		if err != nil {
			t.Fatal(err)
		}
		s := string(page)
		blocks, own := strings.Count(s, `class="measure"`), strings.Count(s, open)
		if blocks == 0 || own != blocks {
			t.Errorf("%s: %d rows of their own for %d blocks", c.name, own, blocks)
		}
		for _, row := range strings.Split(s, open)[:own] {
			if i := strings.LastIndex(row, "<tr>"); i < 0 || !strings.HasPrefix(row[i:], "<tr><td><bdi>m") {
				t.Errorf("%s: the block does not follow the row of its step", c.name)
			}
		}
		for _, rest := range strings.Split(s, open)[1:] {
			if !strings.Contains(rest, "</div></td></tr>") {
				t.Errorf("%s: the block row is not one cell", c.name)
			}
		}
	}
}

// Names come from the page: Markdown shows them as they are, and a secret in any of them is removed.
func TestMeasureMarkdownShowsPageTextAsItIs(t *testing.T) {
	layers := &runner.LayersResult{Browser: "Chrome/159", All: 1, Drawing: 1, EstimatedBytes: 400, Largest: []runner.LayerResult{
		{Width: 10, Height: 10, EstimatedBytes: 400, Reasons: []string{"because tok-9f3a"}, Tag: "div", ID: "**a**<br>|[x](y)", Classes: []string{"my_row_1", "`c`"}}}}
	resp := &runner.ResponseResult{Browser: "Chrome/159", In: `resourceId="*g*"`, Presses: 1, CPUSlowdown: runner.SlowdownResult{Asked: 1, Measured: 1},
		Rounds: []runner.RoundResult{{Keys: []runner.KeyResult{timedKey("UP", 5, 5, 5, 5, 5, 1)}}}}
	r := run(measureTest("names", runner.Passed, runner.StepResult{ID: "m", Op: "measure_layers", Status: runner.StepPassed, Layers: layers}),
		measureTest("in", runner.Passed, responseStep(resp, runner.StepPassed, "", "")))
	r.SecretValues = []string{"tok-9f3a"}
	md, err := Render(BuildRecord(r), "md", RenderOptions{Lang: i18n.EN})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`div#\*\*a\*\*\<br\>\|\[x\](y).my\_row\_1.` + "\\`c\\`", `resourceId="\*g\*"`, "because \\[REDACTED\\]"} {
		if !strings.Contains(string(md), want) {
			t.Errorf("no %s in:\n%s", want, md)
		}
	}
	if strings.Contains(string(md), "tok-9f3a") {
		t.Error("the secret value is in the report")
	}
}

// The page can call an element [REDACTED](address): the report must not make a link of it.
func TestMeasureMarkdownMarkIsNeverALink(t *testing.T) {
	if got := mdLiteral("div#[REDACTED](https://example.com)"); got != `div#\[REDACTED\](https://example.com)` {
		t.Errorf("%s", got)
	}
}
