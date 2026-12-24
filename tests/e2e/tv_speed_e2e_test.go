//go:build e2e && !windows

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// startSpeed starts headless Chrome on examples/tv-speed with query and returns its DevTools port.
func startSpeed(t *testing.T, query string) string {
	t.Helper()
	page := url.URL{Scheme: "file", Path: filepath.Join(repoRoot(t), "examples", "tv-speed", "index.html"), RawQuery: query}
	return startPageChrome(t, page, `document.body && document.body.getAttribute("data-ready")`, "1")
}

// skipWithoutChrome skips a test before it builds anything when there is no browser to drive.
func skipWithoutChrome(t *testing.T) {
	t.Helper()
	if os.Getenv("FAHIS_CHROME") == "" {
		t.Skip("FAHIS_CHROME not set")
	}
}

// The parts of run.json these tests read. Times are pointers: a time that is left out must not read as 0.
type speedKey struct {
	Key        string   `json:"key"`
	MedianMs   *float64 `json:"medianMs"`
	FastestMs  *float64 `json:"fastestMs"`
	SlowestMs  *float64 `json:"slowestMs"`
	P10Ms      *float64 `json:"p10Ms"`
	P90Ms      *float64 `json:"p90Ms"`
	Responses  int      `json:"responses"`
	NoResponse int      `json:"noResponse"`
}

type speedResp struct {
	Browser     string `json:"browser"`
	In          string `json:"in"`
	Presses     int    `json:"presses"`
	LimitMs     int    `json:"limitMs"`
	CPUSlowdown struct {
		Asked    int     `json:"asked"`
		Measured float64 `json:"measured"`
	} `json:"cpuSlowdown"`
	Rounds []struct {
		Keys []speedKey `json:"keys"`
	} `json:"rounds"`
}

type speedLayers struct {
	Browser   string `json:"browser"`
	All       int    `json:"all"`
	Drawing   int    `json:"drawing"`
	MaxLayers int    `json:"maxLayers"`
}

type speedStep struct {
	ID        string       `json:"id"`
	Status    string       `json:"status"`
	ErrorCode string       `json:"errorCode"`
	Message   string       `json:"message"`
	Response  *speedResp   `json:"response"`
	Layers    *speedLayers `json:"layers"`
}

type speedRecord struct {
	ExitCode int `json:"exitCode"`
	Tests    []struct {
		Result                     string `json:"result"`
		RequiredAssertionsExecuted int    `json:"requiredAssertionsExecuted"`
		Attempts                   []struct {
			Steps []speedStep `json:"steps"`
		} `json:"attempts"`
	} `json:"tests"`
}

func fnum(p *float64) string {
	if p == nil {
		return "-"
	}
	return strconv.FormatFloat(*p, 'f', 1, 64)
}

// dump is every number of a response result: browser, slowdown, every round and key.
func (r *speedResp) dump() string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "    browser %s, in %q, presses %d, limit %d, cpuSlowdown asked %d measured %.2f\n",
		r.Browser, r.In, r.Presses, r.LimitMs, r.CPUSlowdown.Asked, r.CPUSlowdown.Measured)
	for i, rd := range r.Rounds {
		for _, k := range rd.Keys {
			fmt.Fprintf(&sb, "    round %d %s: median %s, fastest %s, slowest %s, p10 %s, p90 %s, responses %d, no response %d\n",
				i+1, k.Key, fnum(k.MedianMs), fnum(k.FastestMs), fnum(k.SlowestMs), fnum(k.P10Ms), fnum(k.P90Ms), k.Responses, k.NoResponse)
		}
	}
	return sb.String()
}

// speedRun is one fahis run: its process result, the run.json text and the decoded record.
type speedRun struct {
	res tbResult
	raw string
	rec speedRecord
	out string
}

// runSpeed writes steps as a test file in a project for the page on port, runs it and decodes run.json.
// formats are the --report formats; extra is added to the command line.
func runSpeed(t *testing.T, rig *tbRig, port string, s *tbSteps, formats string, extra ...string) *speedRun {
	t.Helper()
	dir := projectFor(t, "http://127.0.0.1:"+port, "tv-speed", "")
	writeTBTest(t, dir, "speed.fahis.yaml", "speed", s)
	out := t.TempDir()
	args := append([]string{"run", "speed.fahis.yaml", "--target", "tv", "--timeout", "4m", "--report", formats, "--output", out}, extra...)
	r := &speedRun{res: rig.run(dir, args...), out: out}
	r.raw, _ = readRun(t, out)
	if err := json.Unmarshal([]byte(r.raw), &r.rec); err != nil {
		t.Fatalf("run.json: %v", err)
	}
	if len(r.rec.Tests) != 1 || len(r.rec.Tests[0].Attempts) == 0 {
		t.Fatalf("run.json holds %d tests\n%s\nstderr: %s", len(r.rec.Tests), r.raw, r.res.stderr)
	}
	return r
}

// steps are the steps of the last attempt of the one test.
func (r *speedRun) steps() []speedStep {
	at := r.rec.Tests[0].Attempts
	return at[len(at)-1].Steps
}

// step is step n (0-based); it stops the test when the run has fewer.
func (r *speedRun) step(t *testing.T, n int) speedStep {
	t.Helper()
	st := r.steps()
	if n >= len(st) {
		t.Fatalf("the run has %d steps, want step %d\n%s", len(st), n, r.dump())
	}
	return st[n]
}

// dump is what a failure message prints: the exit code and every step with all its numbers.
func (r *speedRun) dump() string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "  exit code %d (record %d), test %s, required assertions %d\n", r.res.code, r.rec.ExitCode,
		r.rec.Tests[0].Result, r.rec.Tests[0].RequiredAssertionsExecuted)
	for _, s := range r.steps() {
		fmt.Fprintf(&sb, "  step %s: %s %s %q\n", s.ID, s.Status, s.ErrorCode, s.Message)
		if s.Response != nil {
			sb.WriteString(s.Response.dump())
		}
		if s.Layers != nil {
			fmt.Fprintf(&sb, "    layers: browser %s, all %d, drawing %d, max %d\n", s.Layers.Browser, s.Layers.All, s.Layers.Drawing, s.Layers.MaxLayers)
		}
	}
	if r.res.stderr != "" {
		fmt.Fprintf(&sb, "  stderr: %s\n", r.res.stderr)
	}
	return sb.String()
}

// check reports a failed condition with the numbers of the run, and returns the condition.
func (r *speedRun) check(t *testing.T, ok bool, format string, args ...any) bool {
	t.Helper()
	if !ok {
		t.Errorf(format+"\n%s", append(args, r.dump())...)
	}
	return ok
}

// passes expects exit 0 and a passed first step with a response.
func (r *speedRun) passes(t *testing.T) *speedResp {
	t.Helper()
	s := r.step(t, 0)
	r.check(t, r.res.code == 0, "exit code %d, want 0", r.res.code)
	r.check(t, s.Status == "passed", "step %s is %s, want passed", s.ID, s.Status)
	if s.Response == nil {
		t.Fatalf("step %s has no response\n%s", s.ID, r.dump())
	}
	return s.Response
}

// failsWith expects step n to fail with code and the exit code to be non-zero.
func (r *speedRun) failsWith(t *testing.T, n int, code string) speedStep {
	t.Helper()
	s := r.step(t, n)
	r.check(t, r.res.code != 0, "exit code 0, want a failure")
	r.check(t, s.Status == "failed" && s.ErrorCode == code, "step %s is %s %s, want failed %s", s.ID, s.Status, s.ErrorCode, code)
	return s
}

// medianBetween expects a median of every key of round 1 in [lo, hi].
func (r *speedRun) medianBetween(t *testing.T, resp *speedResp, lo, hi float64) {
	t.Helper()
	if len(resp.Rounds) == 0 {
		r.check(t, false, "no round in the response")
		return
	}
	if len(resp.Rounds[0].Keys) == 0 {
		r.check(t, false, "no key in round 1")
	}
	for _, k := range resp.Rounds[0].Keys {
		if k.MedianMs == nil {
			r.check(t, false, "%s has no median", k.Key)
			continue
		}
		r.check(t, *k.MedianMs >= lo && *k.MedianMs <= hi, "%s: median %.1f ms is not in %.1f to %.1f ms", k.Key, *k.MedianMs, lo, hi)
	}
}

// noTimes expects every key of every round to have no time at all.
func (r *speedRun) noTimes(t *testing.T, resp *speedResp) {
	t.Helper()
	for i, rd := range resp.Rounds {
		for _, k := range rd.Keys {
			r.check(t, k.MedianMs == nil && k.FastestMs == nil && k.SlowestMs == nil && k.P10Ms == nil && k.P90Ms == nil,
				"round %d %s has a time, want none", i+1, k.Key)
		}
	}
}

func (r *speedRun) logMedians(t *testing.T, resp *speedResp) {
	t.Helper()
	t.Logf("medians of %s:\n%s", resp.Browser, resp.dump())
}

func measureStep(keys string, presses, slow, limit int, in string) string {
	s := fmt.Sprintf("measure_response: {keys: [%s], presses: %d", keys, presses)
	if slow > 0 {
		s += fmt.Sprintf(", cpuSlowdown: %d", slow)
	}
	if limit > 0 {
		s += fmt.Sprintf(", limitMs: %d", limit)
	}
	if in != "" {
		s += ", in: " + in
	}
	return s + "}"
}

// mustExist is the required assertion of a test whose steps have no limit.
func mustExist(s *tbSteps) { s.assert(predExists("grid")) }

func TestSpeedDelay(t *testing.T) {
	skipWithoutChrome(t)
	rig := newTBRig(t)
	for _, slow := range []int{1, 4} {
		t.Run(fmt.Sprintf("cpuSlowdown%d", slow), func(t *testing.T) {
			port := startSpeed(t, "mode=delay")
			s := &tbSteps{}
			s.add(measureStep("RIGHT, LEFT", 10, slow, 0, ""))
			mustExist(s)
			r := runSpeed(t, rig, port, s, "json")
			resp := r.passes(t)
			r.medianBetween(t, resp, 100.0, 120.0)
			r.check(t, resp.CPUSlowdown.Asked == slow, "asked %d, want %d", resp.CPUSlowdown.Asked, slow)
			if slow == 4 {
				r.check(t, resp.CPUSlowdown.Measured >= 1.25, "measured %.2f, want at least 1.25", resp.CPUSlowdown.Measured)
			}
			r.logMedians(t, resp)
		})
	}
}

func TestSpeedKinds(t *testing.T) {
	skipWithoutChrome(t)
	rig := newTBRig(t)
	for _, mode := range []string{"focus", "class", "transform", "scroll", "canvas", "shadow"} {
		t.Run(mode, func(t *testing.T) {
			port := startSpeed(t, "mode="+mode)
			s := &tbSteps{}
			s.add(measureStep("RIGHT, LEFT", 5, 0, 0, ""))
			mustExist(s)
			r := runSpeed(t, rig, port, s, "json")
			resp := r.passes(t)
			if len(resp.Rounds) == 0 || len(resp.Rounds[0].Keys) != 2 {
				r.check(t, false, "want one round with two keys")
				return
			}
			for _, k := range resp.Rounds[0].Keys {
				r.check(t, k.Responses == 5 && k.NoResponse == 0, "%s: %d responses and %d without, want 5 and 0", k.Key, k.Responses, k.NoResponse)
			}
			r.logMedians(t, resp)
		})
	}
}

func TestSpeedDeadKey(t *testing.T) {
	skipWithoutChrome(t)
	rig := newTBRig(t)
	port := startSpeed(t, "mode=dead-left")
	s := &tbSteps{}
	s.add(measureStep("RIGHT, LEFT", 5, 0, 0, ""))
	mustExist(s)
	r := runSpeed(t, rig, port, s, "json")
	st := r.failsWith(t, 0, "ASSERTION_FAILED")
	r.check(t, r.res.code == 1, "exit code %d, want 1", r.res.code)
	r.check(t, strings.Contains(st.Message, "LEFT") && strings.Contains(st.Message, "3 of 3") && !strings.Contains(st.Message, "RIGHT"),
		"the message %q must name LEFT and \"3 of 3\" and not RIGHT", st.Message)
	if st.Response == nil || len(st.Response.Rounds) == 0 {
		r.check(t, false, "no response with a round")
		return
	}
	var names []string
	if len(st.Response.Rounds) == 1 {
		for _, k := range st.Response.Rounds[0].Keys {
			names = append(names, k.Key)
		}
	}
	slices.Sort(names)
	if !r.check(t, len(st.Response.Rounds) == 1 && slices.Equal(names, []string{"LEFT", "RIGHT"}),
		"want exactly one round with the keys LEFT and RIGHT, got %d rounds and keys %v", len(st.Response.Rounds), names) {
		return
	}
	for _, k := range st.Response.Rounds[0].Keys {
		switch k.Key {
		case "LEFT":
			r.check(t, k.NoResponse == 3 && k.Responses == 0, "LEFT: %d without and %d responses, want 3 and 0", k.NoResponse, k.Responses)
		case "RIGHT":
			r.check(t, k.NoResponse == 0 && k.Responses > 0, "RIGHT: %d without and %d responses, want 0 and over 0", k.NoResponse, k.Responses)
		default:
			r.check(t, false, "unexpected key %s", k.Key)
		}
	}
	r.noTimes(t, st.Response)
}

func TestSpeedSelfChanging(t *testing.T) {
	skipWithoutChrome(t)
	rig := newTBRig(t)
	port := startSpeed(t, "mode=delay&clock=1")
	s := &tbSteps{}
	s.add(measureStep("RIGHT, LEFT", 5, 0, 0, ""))
	mustExist(s)
	r := runSpeed(t, rig, port, s, "json")
	st := r.failsWith(t, 0, "PRECONDITION_FAILED")
	r.check(t, strings.Contains(st.Message, `"in"`), "the message %q must tell to use \"in\"", st.Message)
	if st.Response != nil {
		r.noTimes(t, st.Response)
	}
}

func TestSpeedInElement(t *testing.T) {
	skipWithoutChrome(t)
	rig := newTBRig(t)
	in := sel("grid")
	t.Run("delay with a clock", func(t *testing.T) {
		port := startSpeed(t, "mode=delay&clock=1")
		s := &tbSteps{}
		s.add(measureStep("RIGHT, LEFT", 10, 0, 0, in))
		mustExist(s)
		r := runSpeed(t, rig, port, s, "json")
		resp := r.passes(t)
		r.medianBetween(t, resp, 100.0, 120.0)
		r.logMedians(t, resp)
	})
	t.Run("dead with a clock", func(t *testing.T) {
		port := startSpeed(t, "mode=dead&clock=1")
		s := &tbSteps{}
		s.add(measureStep("RIGHT, LEFT", 5, 0, 0, in))
		mustExist(s)
		r := runSpeed(t, rig, port, s, "json")
		st := r.failsWith(t, 0, "ASSERTION_FAILED")
		r.check(t, strings.Contains(st.Message, "3 of 3"), "the message %q must hold \"3 of 3\"", st.Message)
		if st.Response == nil {
			r.check(t, false, "no response")
			return
		}
		r.noTimes(t, st.Response)
	})
	t.Run("clock inside the element", func(t *testing.T) {
		port := startSpeed(t, "mode=delay&gridclock=1")
		s := &tbSteps{}
		s.add(measureStep("RIGHT, LEFT", 5, 0, 0, in))
		mustExist(s)
		r := runSpeed(t, rig, port, s, "json")
		r.failsWith(t, 0, "PRECONDITION_FAILED")
	})
	t.Run("canvas", func(t *testing.T) {
		port := startSpeed(t, "mode=canvas")
		s := &tbSteps{}
		s.add(measureStep("RIGHT, LEFT", 5, 0, 0, sel("canvas-box")))
		mustExist(s)
		r := runSpeed(t, rig, port, s, "json")
		r.failsWith(t, 0, "UNSUPPORTED_CAPABILITY")
	})
}

func TestSpeedLimit(t *testing.T) {
	skipWithoutChrome(t)
	rig := newTBRig(t)
	t.Run("under the limit", func(t *testing.T) {
		port := startSpeed(t, "mode=work&ms=30")
		s := &tbSteps{}
		s.add(measureStep("RIGHT, LEFT", 5, 0, 200, ""))
		r := runSpeed(t, rig, port, s, "json")
		resp := r.passes(t)
		r.check(t, len(resp.Rounds) == 1, "%d rounds, want 1", len(resp.Rounds))
		r.check(t, r.rec.Tests[0].RequiredAssertionsExecuted == 1, "%d required assertions, want 1", r.rec.Tests[0].RequiredAssertionsExecuted)
		r.logMedians(t, resp)
	})
	t.Run("over the limit", func(t *testing.T) {
		port := startSpeed(t, "mode=work&ms=120")
		s := &tbSteps{}
		s.add(measureStep("RIGHT, LEFT", 5, 0, 60, ""))
		r := runSpeed(t, rig, port, s, "json,junit")
		st := r.failsWith(t, 0, "ASSERTION_FAILED")
		r.check(t, r.res.code == 1, "exit code %d, want 1", r.res.code)
		if st.Response == nil || len(st.Response.Rounds) != 2 {
			r.check(t, false, "want a response with two rounds")
			return
		}
		over := map[string]bool{}
		for _, k := range st.Response.Rounds[0].Keys {
			if k.MedianMs != nil && *k.MedianMs > 60 {
				over[k.Key] = true
			}
		}
		for _, k := range st.Response.Rounds[1].Keys {
			r.check(t, over[k.Key], "round 2 holds %s, which was not over the limit in round 1", k.Key)
		}
		re := regexp.MustCompile(`median [0-9.]+ ms, then [0-9.]+ ms; the limit is 60 ms`)
		text := re.FindString(st.Message)
		r.check(t, text != "", "the message %q does not match %s", st.Message, re)
		j := html.UnescapeString(findInRun(t, r.out, "junit.xml"))
		r.check(t, text != "" && strings.Contains(j, text), "junit.xml does not hold %q", text)
	})
}

// findInRun is the text of the first file called name under out.
func findInRun(t *testing.T, out, name string) string {
	t.Helper()
	var text string
	var found bool
	if err := filepath.WalkDir(out, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && d.Name() == name && !found {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			text, found = string(b), true
		}
		return nil
	}); err != nil {
		t.Fatalf("walk %s: %v", out, err)
	}
	if !found {
		t.Fatalf("no %s under %s", name, out)
	}
	return text
}

// speedLoop is a fixed piece of work in the page, timed in ms.
const speedLoop = `(function(){var t=performance.now(),x=0;for(var i=0;i<3e7;i++){x=(x+i*7)%1000003}return performance.now()-t})()`

// loopMedian is the median of five timings of speedLoop after one that is thrown away.
func loopMedian(t *testing.T, port string) float64 {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var ts []float64
	for i := 0; i < 6; i++ {
		txt := evalInPage(ctx, port, speedLoop)
		v, err := strconv.ParseFloat(txt, 64)
		if err != nil {
			t.Fatalf("the loop in the page gave %q", txt)
		}
		if i > 0 {
			ts = append(ts, v)
		}
	}
	slices.Sort(ts)
	return ts[len(ts)/2]
}

func TestSpeedSlowdownEnds(t *testing.T) {
	skipWithoutChrome(t)
	rig := newTBRig(t)
	port := startSpeed(t, "mode=work&ms=120")
	before := loopMedian(t, port)
	s := &tbSteps{}
	s.add(measureStep("RIGHT, LEFT", 5, 6, 60, ""))
	r := runSpeed(t, rig, port, s, "json")
	st := r.failsWith(t, 0, "ASSERTION_FAILED")
	if st.Response != nil {
		r.check(t, st.Response.CPUSlowdown.Measured >= 1.25, "measured %.2f, want at least 1.25: the step was not slowed", st.Response.CPUSlowdown.Measured)
	} else {
		r.check(t, false, "no response")
	}
	after := loopMedian(t, port)
	t.Logf("fixed loop: %.1f ms before the run, %.1f ms after (%.2fx)", before, after, after/before)
	if after > 1.5*before {
		t.Errorf("the page is still slowed: the loop took %.1f ms before the run and %.1f ms after (%.2fx, at most 1.5x)\n%s", before, after, after/before, r.dump())
	}
}

func TestSpeedLayers(t *testing.T) {
	skipWithoutChrome(t)
	rig := newTBRig(t)
	const marker = "MARKER-7391"
	t.Run("class", func(t *testing.T) {
		port := startSpeed(t, "mode=class")
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if got := evalInPage(ctx, port, `document.getElementById("card-3").textContent = "`+marker+`"`); got != marker {
			t.Fatalf("setting the marker gave %q", got)
		}
		s := &tbSteps{}
		s.add("measure_layers: {}")
		s.add("measure_layers: {}")
		mustExist(s)
		r := runSpeed(t, rig, port, s, "json")
		a, b := r.step(t, 0), r.step(t, 1)
		r.check(t, r.res.code == 0, "exit code %d, want 0", r.res.code)
		if a.Layers == nil || b.Layers == nil {
			r.check(t, false, "a step has no layers result")
			return
		}
		r.check(t, a.Layers.Drawing > 0 && a.Layers.All >= a.Layers.Drawing, "layers: all %d, drawing %d", a.Layers.All, a.Layers.Drawing)
		r.check(t, a.Layers.All == b.Layers.All && a.Layers.Drawing == b.Layers.Drawing,
			"the two steps differ: all %d and %d, drawing %d and %d", a.Layers.All, b.Layers.All, a.Layers.Drawing, b.Layers.Drawing)
		t.Logf("layers on %s: all %d, drawing %d", a.Layers.Browser, a.Layers.All, a.Layers.Drawing)
		if got := evalInPage(ctx, port, `document.getElementById("card-3").textContent`); got != marker {
			t.Fatalf("after the run card-3 holds %q, not the marker: the page was reloaded and the test proves nothing", got)
		}
		r.check(t, !strings.Contains(r.raw, marker), "run.json holds the text of a card (%s)", marker)
	})
	t.Run("raised", func(t *testing.T) {
		port := startSpeed(t, "mode=class&raised=1")
		s := &tbSteps{}
		s.add("measure_layers: {}")
		mustExist(s)
		r := runSpeed(t, rig, port, s, "json")
		a := r.step(t, 0)
		r.check(t, r.res.code == 0, "exit code %d, want 0", r.res.code)
		if a.Layers == nil {
			r.check(t, false, "no layers result")
			return
		}
		r.check(t, a.Layers.Drawing >= 60, "%d layers draw, want at least 60", a.Layers.Drawing)
		t.Logf("layers on %s: all %d, drawing %d", a.Layers.Browser, a.Layers.All, a.Layers.Drawing)

		s = &tbSteps{}
		s.add("measure_layers: {maxLayers: 40}")
		r = runSpeed(t, rig, port, s, "json")
		st := r.failsWith(t, 0, "ASSERTION_FAILED")
		if st.Layers == nil {
			r.check(t, false, "no layers result")
			return
		}
		r.check(t, strings.Contains(st.Message, "40") && st.Layers.Browser != "" && strings.Contains(st.Message, st.Layers.Browser),
			"the message %q must hold the maximum 40 and the browser %q", st.Message, st.Layers.Browser)
	})
}

func TestSpeedReports(t *testing.T) {
	skipWithoutChrome(t)
	rig := newTBRig(t)
	port := startSpeed(t, "mode=class")
	sentence := map[string]string{"en": "it is not the TV's speed", "ar": "فهو ليس سرعة التلفاز"}
	for _, lang := range []string{"en", "ar"} {
		t.Run(lang, func(t *testing.T) {
			s := &tbSteps{}
			s.add(measureStep("RIGHT, LEFT", 5, 0, 0, ""))
			s.add("measure_layers: {}")
			mustExist(s)
			r := runSpeed(t, rig, port, s, "json,html,md", "--lang", lang)
			resp := r.passes(t)
			if resp.Browser == "" {
				r.check(t, false, "response.browser is empty")
				return
			}
			for name, text := range map[string]string{
				"report.html": html.UnescapeString(findInRun(t, r.out, "report.html")),
				"report.md":   findInRun(t, r.out, "report.md"),
			} {
				r.check(t, strings.Contains(text, sentence[lang]), "%s (%s) does not hold the sentence %q", name, lang, sentence[lang])
				r.check(t, strings.Contains(text, resp.Browser), "%s (%s) does not hold the browser %q", name, lang, resp.Browser)
			}
		})
	}
}
