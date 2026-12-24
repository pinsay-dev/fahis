//go:build e2e && !windows

package e2e

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// Acceptance tests for measure_response and measure_layers: mostly pages on which a careless check would pass. They
// sit beside the feature's own TestSpeed* tests and do not repeat them.

const (
	speedDemo = "tv-speed"    // examples/tv-speed
	speedQA   = "tv-speed-qa" // testdata/tv-speed-qa
)

// speedCase is one test file and the page it runs on.
type speedCase struct {
	page, query string
	steps       []string
}

// speedCases holds every test file of this suite, so that TestSpeedQAValidateAccepts checks them all without a browser.
var speedCases = map[string]speedCase{
	"counts":         {speedQA, "mode=class", []string{"measure_response: {keys: [RIGHT, LEFT], presses: 5}"}},
	"dead-limit":     {speedQA, "mode=dead", []string{"measure_response: {keys: [RIGHT], presses: 5, limitMs: 2000}"}},
	"some-dead":      {speedQA, "mode=class&skip=4", []string{"measure_response: {keys: [RIGHT], presses: 10, limitMs: 2000}"}},
	"late":           {speedDemo, "mode=delay&ms=3000", []string{"measure_response: {keys: [RIGHT], presses: 5, limitMs: 2000}"}},
	"very-late":      {speedDemo, "mode=delay&ms=5500", []string{"measure_response: {keys: [RIGHT], presses: 5, limitMs: 2000}"}},
	"preview":        {speedQA, "mode=preview", []string{"measure_response: {keys: [RIGHT, LEFT], presses: 5}"}},
	"unseen":         {speedQA, "mode=unseen", []string{"measure_response: {keys: [RIGHT], presses: 5}"}},
	"unseen-in":      {speedQA, "mode=unseen", []string{"measure_response: {keys: [RIGHT], presses: 5, in: {resourceId: grid}}"}},
	"elsewhere-in":   {speedQA, "mode=class", []string{"measure_response: {keys: [RIGHT], presses: 5, in: {resourceId: other}}"}},
	"slow-clock":     {speedQA, "mode=dead&clock=1000", []string{"measure_response: {keys: [RIGHT], presses: 5}"}},
	"slow-clock-in":  {speedQA, "mode=dead&gridclock=1000", []string{"measure_response: {keys: [RIGHT], presses: 5, in: {resourceId: grid}}"}},
	"clock-2300":     {speedQA, "mode=dead&clock=2300", []string{"measure_response: {keys: [RIGHT], presses: 5, limitMs: 2000}"}},
	"in-focus":       {speedDemo, "mode=focus", []string{"measure_response: {keys: [RIGHT], presses: 5, in: {resourceId: grid}}"}},
	"in-transform":   {speedDemo, "mode=transform", []string{"measure_response: {keys: [RIGHT], presses: 5, in: {resourceId: grid}}"}},
	"in-scroll":      {speedDemo, "mode=scroll", []string{"measure_response: {keys: [RIGHT], presses: 5, in: {resourceId: list}}"}},
	"in-shadow":      {speedDemo, "mode=shadow", []string{"measure_response: {keys: [RIGHT], presses: 5, in: {resourceId: host}}"}},
	"in-rerender":    {speedQA, "mode=rerender", []string{"measure_response: {keys: [RIGHT], presses: 5, in: {resourceId: grid}}"}},
	"slowdown":       {speedQA, "mode=loop", []string{"measure_response: {keys: [RIGHT], presses: 11}", "measure_response: {keys: [RIGHT], presses: 11, cpuSlowdown: 4}"}},
	"stopped":        {speedQA, "mode=class", []string{"measure_response: {keys: [RIGHT, LEFT], presses: 50, cpuSlowdown: 6}"}},
	"layers":         {speedDemo, "mode=class&raised=1", []string{"measure_layers: {maxLayers: 10000}"}},
	"layers-ten":     {speedQA, "mode=class", slices.Repeat([]string{"measure_layers: {}"}, 10)},
	"both":           {speedQA, "mode=class", []string{"measure_layers: {}", "measure_response: {keys: [RIGHT], presses: 5, cpuSlowdown: 2}", "measure_layers: {}"}},
	"without-either": {speedQA, "mode=class", []string{"press_dpad: {key: RIGHT}", "assert: {predicate: {kind: visible, selector: {resourceId: card-1}}}"}},
}

// writeSpeedCase writes the test file of c into dir. An assertion comes first: without a limit, a measure step is none,
// and a validated test needs one.
func writeSpeedCase(t *testing.T, dir, name string, c speedCase) string {
	t.Helper()
	s := &tbSteps{}
	s.assert(predExists("grid"))
	for _, body := range c.steps {
		s.add(body)
	}
	file := name + ".fahis.yaml"
	writeTBTest(t, dir, file, name, s)
	return file
}

type qaSpeedKey struct {
	Key        string   `json:"key"`
	MedianMs   *float64 `json:"medianMs"`
	FastestMs  *float64 `json:"fastestMs"`
	SlowestMs  *float64 `json:"slowestMs"`
	P10Ms      *float64 `json:"p10Ms"`
	P90Ms      *float64 `json:"p90Ms"`
	Responses  int      `json:"responses"`
	NoResponse int      `json:"noResponse"`
}

type qaSpeedLayers struct {
	Browser        string `json:"browser"`
	All            int    `json:"all"`
	Drawing        int    `json:"drawing"`
	EstimatedBytes int64  `json:"estimatedBytes"`
	Largest        []struct {
		Width          int      `json:"width"`
		Height         int      `json:"height"`
		EstimatedBytes int64    `json:"estimatedBytes"`
		Reasons        []string `json:"reasons"`
		Tag            string   `json:"tag"`
		ID             string   `json:"id"`
		Classes        []string `json:"classes"`
	} `json:"largest"`
}

type qaSpeedStep struct {
	Op        string `json:"op"`
	Status    string `json:"status"`
	ErrorCode string `json:"errorCode"`
	Message   string `json:"message"`
	Response  *struct {
		Browser     string `json:"browser"`
		CPUSlowdown struct {
			Asked    float64 `json:"asked"`
			Measured float64 `json:"measured"`
		} `json:"cpuSlowdown"`
		Rounds []struct {
			Keys []qaSpeedKey `json:"keys"`
		} `json:"rounds"`
	} `json:"response"`
	Layers *qaSpeedLayers `json:"layers"`
}

// key returns the numbers of key in the first round.
func (s qaSpeedStep) key(t *testing.T, key string) qaSpeedKey {
	t.Helper()
	if s.Response == nil || len(s.Response.Rounds) == 0 {
		t.Fatalf("no response numbers in the step: %+v", s)
	}
	for _, k := range s.Response.Rounds[0].Keys {
		if k.Key == key {
			return k
		}
	}
	t.Fatalf("no %s in round 1: %+v", key, s.Response.Rounds[0])
	return qaSpeedKey{}
}

type qaSpeedRun struct {
	port  string // the browser, for evalInPage
	res   tbResult
	out   string
	all   string        // everything printed and written
	steps []qaSpeedStep // the measure steps only
}

// openSpeedPage starts the browser on the page of c.
func openSpeedPage(t *testing.T, c speedCase) string {
	t.Helper()
	dir := filepath.Join(repoRoot(t), "tests", "e2e", "testdata", c.page)
	if c.page == speedDemo {
		dir = filepath.Join(repoRoot(t), "examples", c.page)
	}
	page := url.URL{Scheme: "file", Path: filepath.Join(dir, "index.html"), RawQuery: c.query}
	return startPageChrome(t, page, `document.body && document.body.getAttribute("data-ready")`, "1")
}

// runSpeedCase runs the named case on its page with every report format.
func runSpeedCase(t *testing.T, name string) qaSpeedRun {
	t.Helper()
	c, ok := speedCases[name]
	if !ok {
		t.Fatalf("no case %q", name)
	}
	port := openSpeedPage(t, c)
	return runSpeedCaseOn(t, name, port, port)
}

// runSpeedCaseOn runs the named case through the DevTools port devtools of the browser on port.
func runSpeedCaseOn(t *testing.T, name, port, devtools string) qaSpeedRun {
	t.Helper()
	c := speedCases[name]
	rig := newTBRig(t)
	dir := projectFor(t, "http://127.0.0.1:"+devtools, c.page, "")
	file := writeSpeedCase(t, dir, name, c)
	r := qaSpeedRun{port: port, out: t.TempDir()}
	r.res = rig.run(dir, "run", file, "--target", "tv", "--report", "json,junit,html,md", "--output", r.out)
	r.all = r.res.stdout + r.res.stderr + allRunText(t, r.out)
	raw, _ := readRun(t, r.out)
	r.steps = measureSteps(t, raw)
	for _, s := range r.steps { // the numbers, for whoever reads the run
		if b, err := json.Marshal(s); err == nil {
			t.Logf("%s: %s", name, b)
		}
	}
	rig.noToolCalls()
	return r
}

func measureSteps(t *testing.T, raw string) []qaSpeedStep {
	t.Helper()
	var rec struct {
		Tests []struct {
			Attempts []struct {
				Steps []qaSpeedStep `json:"steps"`
			} `json:"attempts"`
		} `json:"tests"`
	}
	if err := json.Unmarshal([]byte(raw), &rec); err != nil {
		t.Fatalf("run.json: %v", err)
	}
	var steps []qaSpeedStep
	for _, tt := range rec.Tests {
		for _, a := range tt.Attempts {
			for _, s := range a.Steps {
				if strings.HasPrefix(s.Op, "measure_") {
					steps = append(steps, s)
				}
			}
		}
	}
	return steps
}

// passed fails the test unless the run passed with n measure steps.
func (r qaSpeedRun) passed(t *testing.T, n int) {
	t.Helper()
	if r.res.code != 0 || len(r.steps) != n {
		t.Fatalf("exit %d with %d measure steps, want 0 with %d\n%s\n%s\n%+v", r.res.code, len(r.steps), n, r.res.stdout, r.res.stderr, r.steps)
	}
}

// hasTime says whether any of the five times is given.
func (k qaSpeedKey) hasTime() bool {
	return k.MedianMs != nil || k.FastestMs != nil || k.SlowestMs != nil || k.P10Ms != nil || k.P90Ms != nil
}

// noNumber fails the test unless the only measure step failed with code and no key of any round was given a time. With
// ASSERTION_FAILED the message must name dead, the key that did nothing.
func (r qaSpeedRun) noNumber(t *testing.T, code, dead string) {
	t.Helper()
	if r.res.code == 0 || len(r.steps) != 1 {
		t.Fatalf("exit %d with %d measure steps, want a failure with 1\n%s\n%s\n%+v", r.res.code, len(r.steps), r.res.stdout, r.res.stderr, r.steps)
	}
	s := r.steps[0]
	if s.ErrorCode != code {
		t.Errorf("error code %q, want %s: %s", s.ErrorCode, code, s.Message)
	}
	if code == "ASSERTION_FAILED" {
		if !strings.Contains(s.Message, dead) || !strings.Contains(s.Message, "no response") {
			t.Errorf("the message does not say that %s had no response: %q", dead, s.Message)
		}
		if k := s.key(t, dead); k.NoResponse == 0 {
			t.Errorf("%s has no press without a response: %+v", dead, k)
		}
	}
	if s.Response == nil {
		return
	}
	for i, round := range s.Response.Rounds {
		for _, k := range round.Keys {
			if k.hasTime() {
				t.Errorf("round %d gives %s a time: %+v", i+1, k.Key, k)
			}
		}
	}
}

// AC 10 and 12, and every test file of this suite. Needs no browser.
func TestSpeedQAValidateAccepts(t *testing.T) {
	rig := newTBRig(t)
	for name, c := range speedCases {
		dir := projectFor(t, "http://127.0.0.1:9222", c.page, "")
		file := writeSpeedCase(t, dir, name, c)
		if v := rig.run(dir, "validate", file); v.code != 0 {
			t.Errorf("%s: validate exit %d\n%s\n%s", name, v.code, v.stdout, v.stderr)
		}
	}
	rig.noToolCalls()
}

// AC 10 and 12. validate prints no error code for any invalid file: exit 2 is INVALID_INPUT, and the feature's own parser
// tests check the code itself.
func TestSpeedQAAC10AC12ValidateRefuses(t *testing.T) {
	rig := newTBRig(t)
	for name, c := range map[string]struct {
		step string
		want []string
	}{
		"limit-49":         {"measure_response: {keys: [RIGHT], limitMs: 49}", []string{"limitMs", "17 ms"}},
		"limit-0":          {"measure_response: {keys: [RIGHT], limitMs: 0}", []string{"limitMs", "17 ms"}},
		"no-limit-alone":   {"measure_response: {keys: [RIGHT]}", []string{"no required assertion"}},
		"no-maximum-alone": {"measure_layers: {}", []string{"no required assertion"}},
	} {
		dir := projectFor(t, "http://127.0.0.1:9222", speedDemo, "")
		s := &tbSteps{}
		s.add(c.step)
		writeTBTest(t, dir, "t.fahis.yaml", name, s)
		v := rig.run(dir, "validate", "t.fahis.yaml", "--json")
		all := v.stdout + v.stderr
		if v.code != 2 {
			t.Errorf("%s: exit %d, want 2\n%s", name, v.code, all)
		}
		for _, want := range c.want {
			if !strings.Contains(all, want) {
				t.Errorf("%s: %q missing:\n%s", name, want, all)
			}
		}
	}
	rig.noToolCalls()
}

// AC 2: the page itself counts the presses, so a report of presses that were never sent fails here.
func TestSpeedQAAC2PressesReachThePage(t *testing.T) {
	r := runSpeedCase(t, "counts")
	r.passed(t, 1)
	if got, want := evalSpeedPage(t, r.port, "qa.keys"), strings.Repeat("RL", 6); got != want {
		t.Errorf("the page got %q, want %q (one warm-up and 5 presses of each key, in turn)", got, want)
	}
	for _, key := range []string{"RIGHT", "LEFT"} {
		k := r.steps[0].key(t, key)
		if k.Responses != 5 || k.NoResponse != 0 {
			t.Errorf("%s: %d responses and %d without, want 5 and 0", key, k.Responses, k.NoResponse)
		}
		if k.MedianMs == nil || k.FastestMs == nil || k.SlowestMs == nil || k.P10Ms == nil || k.P90Ms == nil {
			t.Errorf("%s: a number is missing: %+v", key, k)
			continue
		}
		if v := []float64{*k.FastestMs, *k.P10Ms, *k.MedianMs, *k.P90Ms, *k.SlowestMs}; v[0] < 0 || !slices.IsSorted(v) {
			t.Errorf("%s: fastest, 10%%, median, 90%%, slowest are not in order: %v", key, v)
		}
	}
}

// AC 5: pages on which nothing visible follows the key within 2 seconds.
func TestSpeedQAAC5NoResponseIsNeverANumber(t *testing.T) {
	for _, c := range []struct {
		name, dead string
		responses  bool // a late change may land after another press; it may be counted, never timed
		trap       string
	}{
		{"dead-limit", "RIGHT", false, "the median of no values is 0, which is under any limit"},
		{"unseen", "RIGHT", false, "the page's DOM changes, the screen does not"},
		{"unseen-in", "RIGHT", false, "an attribute of the named element changes, its look does not"},
		{"elsewhere-in", "RIGHT", false, "the key changes the page, but not the named element"},
		{"late", "RIGHT", false, "the change of one press comes 3 s later, during the next press"},
		{"very-late", "RIGHT", true, "the change comes 5.5 s later, after the 3 s without a change"},
		{"preview", "LEFT", true, "RIGHT changes the page again 1.2 s later, when the dead LEFT has been pressed"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Logf("trap: %s", c.trap)
			r := runSpeedCase(t, c.name)
			r.noNumber(t, "ASSERTION_FAILED", c.dead)
			if k := r.steps[0].key(t, c.dead); !c.responses && k.Responses != 0 {
				t.Errorf("%s changed nothing in time, but has %d responses", c.dead, k.Responses)
			}
			t.Logf("%s", r.steps[0].Message)
			for _, suffix := range []string{".html", ".md"} {
				files := findFiles(t, r.out, suffix)
				if len(files) == 0 {
					t.Errorf("no %s report", suffix)
				}
				for _, f := range files {
					if zeroMs.MatchString(readText(t, f)) {
						t.Errorf("%s shows 0.0 ms for a key that did nothing", filepath.Base(f))
					}
				}
			}
		})
	}
}

var zeroMs = regexp.MustCompile(`(^|[^0-9])0\.0[\s\x{a0}]*ms`)

func readText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// AC 5: two of ten presses do nothing; the median of the other eight looks healthy and is under the limit.
func TestSpeedQAAC5SomePressesDead(t *testing.T) {
	r := runSpeedCase(t, "some-dead")
	if r.res.code != 1 || len(r.steps) != 1 {
		t.Fatalf("exit %d, want 1\n%s\n%s", r.res.code, r.res.stdout, r.res.stderr)
	}
	s := r.steps[0]
	if k := s.key(t, "RIGHT"); k.Responses != 8 || k.NoResponse != 2 {
		t.Errorf("%d responses and %d without, want 8 and 2", k.Responses, k.NoResponse)
	} else if k.hasTime() {
		t.Errorf("a round with a press without a response gives a time: %+v", k)
	}
	if s.ErrorCode != "ASSERTION_FAILED" || !strings.Contains(s.Message, "RIGHT") || !strings.Contains(s.Message, "2 of 10") {
		t.Errorf("want ASSERTION_FAILED naming RIGHT and 2 of 10, got %s %q", s.ErrorCode, s.Message)
	}
}

// AC 5 and 6: a clock that ticks once a second is still for the 500 ms before a press, and ticks within the 2 s after it.
// One that ticks every 2.3 s is still for 2 s as well. A dead key must not be given the tick's time: the page is refused.
func TestSpeedQAAC6SlowClock(t *testing.T) {
	for _, name := range []string{"slow-clock", "slow-clock-in", "clock-2300"} {
		t.Run(name, func(t *testing.T) {
			runSpeedCase(t, name).noNumber(t, "PRECONDITION_FAILED", "")
		})
	}
}

// AC 4 and 7: with "in", every way of showing a change is seen, also when the app replaces the named element.
func TestSpeedQAAC7InSeesEveryChange(t *testing.T) {
	for _, name := range []string{"in-focus", "in-transform", "in-scroll", "in-shadow", "in-rerender"} {
		t.Run(name, func(t *testing.T) {
			r := runSpeedCase(t, name)
			r.passed(t, 1)
			if k := r.steps[0].key(t, "RIGHT"); k.Responses != 5 || k.NoResponse != 0 {
				t.Errorf("%d responses and %d without, want 5 and 0", k.Responses, k.NoResponse)
			}
		})
	}
}

// AC 8: the slowdown is on while the keys are pressed, not only while Fahis checks it. The page does a fixed amount of
// work per key, so its time must grow; a page that waits for a time (mode=delay, mode=work) cannot show this. 1.6 is
// under the weakest slowdown measured at 4x (2.0, on Chromium 63). An old engine slows script in uneven slices, so the
// work per key is long and the presses are many: with 40 ms and 5 presses the ratio came down to 1.6 by chance.
func TestSpeedQAAC8SlowdownReachesTheKeys(t *testing.T) {
	r := runSpeedCase(t, "slowdown")
	r.passed(t, 2)
	normal, slowed := r.steps[0].key(t, "RIGHT"), r.steps[1].key(t, "RIGHT")
	if normal.MedianMs == nil || slowed.MedianMs == nil {
		t.Fatalf("a median is missing: %+v %+v", normal, slowed)
	}
	if *slowed.MedianMs < 1.6*(*normal.MedianMs) {
		t.Errorf("median %.1f ms at 1x and %.1f ms at 4x: the keys were not slowed", *normal.MedianMs, *slowed.MedianMs)
	}
	if sd := r.steps[1].Response.CPUSlowdown; sd.Asked != 4 || sd.Measured < 1.25 {
		t.Errorf("cpuSlowdown asked %v, measured %v", sd.Asked, sd.Measured)
	}
}

// AC 8: Fahis itself takes the slowdown back after a timeout and after Ctrl+C. The browser also drops it when the
// connection closes, so the page's speed alone would not show a missing reset.
func TestSpeedQAAC8SlowdownTakenBack(t *testing.T) {
	for _, how := range []string{"timeout", "interrupt"} {
		t.Run(how, func(t *testing.T) {
			c := speedCases["stopped"]
			proxy := startCDPRecorder(t, openSpeedPage(t, c))
			rig := newTBRig(t)
			dir := projectFor(t, "http://127.0.0.1:"+proxy.port, c.page, "")
			args := []string{"run", writeSpeedCase(t, dir, "stopped", c), "--target", "tv", "--report", "json", "--output", t.TempDir()}
			if how == "timeout" {
				args = append(args, "--timeout", "15s")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, rig.bin, args...)
			cmd.Dir, cmd.Env = dir, rig.env
			var out bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &out
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			// slowedKey: a key was pressed after the page was slowed, so the run is stopped in the middle of a round.
			slowedKey := func() bool {
				slowed := false
				for _, c := range proxy.calls() {
					slowed = slowed || c.Method == "Emulation.setCPUThrottlingRate" && c.Params.Rate == 6
					if slowed && c.Method == "Input.dispatchKeyEvent" {
						return true
					}
				}
				return false
			}
			if how == "interrupt" {
				for deadline := time.Now().Add(60 * time.Second); !slowedKey() && time.Now().Before(deadline); {
					time.Sleep(100 * time.Millisecond)
				}
				_ = cmd.Process.Signal(syscall.SIGINT)
			}
			if err := cmd.Wait(); err == nil {
				t.Errorf("the stopped run exited 0\n%s", out.String())
			}
			if !slowedKey() {
				t.Fatalf("no key was pressed on a slowed page, so this proves nothing\n%s", out.String())
			}
			last := 0.0
			for _, c := range proxy.calls() {
				if c.Method == "Emulation.setCPUThrottlingRate" {
					last = c.Params.Rate
				}
			}
			if last != 1 {
				t.Errorf("the last slowdown Fahis set is %v, want 1\n%s", last, out.String())
			}
		})
	}
}

// AC 13: the numbers agree with each other, and the reason and the element are really there.
func TestSpeedQAAC13LayerNumbersAgree(t *testing.T) {
	r := runSpeedCase(t, "layers")
	r.passed(t, 1)
	l := r.steps[0].Layers
	if l == nil {
		t.Fatal("no layers in run.json")
	}
	if l.Drawing < 60 || l.All < l.Drawing {
		t.Errorf("%d layers, %d draw; want at least the 60 raised cards, and no more drawing than all", l.All, l.Drawing)
	}
	if len(l.Largest) != 10 {
		t.Fatalf("%d largest layers, want 10", len(l.Largest))
	}
	var sum int64
	cards := 0
	for i, x := range l.Largest {
		sum += x.EstimatedBytes
		if x.EstimatedBytes <= 0 || x.EstimatedBytes != int64(x.Width)*int64(x.Height)*4 {
			t.Errorf("layer %d: %d bytes for %dx%d", i, x.EstimatedBytes, x.Width, x.Height)
		}
		if i > 0 && x.EstimatedBytes > l.Largest[i-1].EstimatedBytes {
			t.Errorf("layer %d is larger than the one before it", i)
		}
		if strings.HasPrefix(x.ID, "card-") {
			cards++
			if x.Tag != "div" || !slices.Contains(x.Classes, "card") {
				t.Errorf("card layer without its tag and class: %+v", x)
			}
			// willChange on Chromium 63, WillChangeTransform on current Chrome.
			if !strings.Contains(strings.ToLower(strings.Join(x.Reasons, " ")), "willchange") {
				t.Errorf("%s: reasons %v do not name will-change", x.ID, x.Reasons)
			}
		}
	}
	if cards == 0 {
		t.Errorf("no raised card among the largest layers: %+v", l.Largest)
	}
	if l.EstimatedBytes < sum {
		t.Errorf("all layers: %d bytes, less than the 10 largest together (%d)", l.EstimatedBytes, sum)
	}
}

// AC 14: the page itself says that nothing touched it during ten readings.
func TestSpeedQAAC14ReadingLeavesThePageAlone(t *testing.T) {
	port := openSpeedPage(t, speedCases["layers-ten"])
	const state = `JSON.stringify(qa)`
	if got := evalSpeedPage(t, port, `qa.mark = "kept"`); got != "kept" {
		t.Fatalf("mark: %q", got)
	}
	before := evalSpeedPage(t, port, state)
	r := runSpeedCaseOn(t, "layers-ten", port, port)
	r.passed(t, 10)
	if after := evalSpeedPage(t, port, state); before == "" || after != before {
		t.Errorf("the page saw a key, a change, a scroll, a resize or a reload:\nbefore %s\nafter  %s", before, after)
	}
	for i, s := range r.steps {
		if s.Layers == nil || s.Layers.Drawing < 1 {
			t.Fatalf("reading %d has no layers: %+v", i+1, s)
		}
		if f := r.steps[0].Layers; s.Layers.All != f.All || s.Layers.Drawing != f.Drawing {
			t.Errorf("reading %d: %d layers, %d draw; the first: %d, %d", i+1, s.Layers.All, s.Layers.Drawing, f.All, f.Drawing)
		}
	}
}

// AC 16: no layer command between the first and the last command of a response measurement.
func TestSpeedQAAC16LayersNotReadWhileMeasuring(t *testing.T) {
	port := openSpeedPage(t, speedCases["both"])
	proxy := startCDPRecorder(t, port)
	r := runSpeedCaseOn(t, "both", port, proxy.port)
	r.passed(t, 3)
	calls := proxy.calls()
	first, last, layers := -1, -1, 0
	for i, c := range calls {
		switch {
		case strings.HasPrefix(c.Method, "Tracing.") || c.Method == "Emulation.setCPUThrottlingRate":
			if first < 0 {
				first = i
			}
			last = i
		case c.Method == "LayerTree.enable":
			layers++
		}
	}
	if first < 0 || layers < 2 {
		t.Fatalf("no response measurement, or %d layer readings instead of 2 or more: this proves nothing", layers)
	}
	for _, c := range calls[first : last+1] {
		if strings.HasPrefix(c.Method, "LayerTree.") || strings.HasPrefix(c.Method, "DOM.") || c.Method == "Page.captureScreenshot" {
			t.Errorf("%s was sent while response time was measured", c.Method)
		}
	}
}

// AC 20: a test with neither step sends only the commands Fahis already sent before the steps existed.
func TestSpeedQAAC20NoNewCommands(t *testing.T) {
	known := []string{"Input.dispatchKeyEvent", "Page.addScriptToEvaluateOnNewDocument", "Page.captureScreenshot", "Page.enable",
		"Page.handleJavaScriptDialog", "Page.reload", "Runtime.compileScript", "Runtime.disable", "Runtime.enable", "Runtime.evaluate"}
	port := openSpeedPage(t, speedCases["without-either"])
	proxy := startCDPRecorder(t, port)
	r := runSpeedCaseOn(t, "without-either", port, proxy.port)
	r.passed(t, 0)
	calls := proxy.calls()
	pressed := false
	for _, c := range calls {
		pressed = pressed || c.Method == "Input.dispatchKeyEvent"
		if !slices.Contains(known, c.Method) {
			t.Errorf("new command %s", c.Method)
		}
	}
	if !pressed {
		t.Fatalf("the recorder saw no key press in %d commands: this proves nothing", len(calls))
	}
	raw, _ := readRun(t, r.out)
	for _, field := range []string{`"response"`, `"layers"`} {
		if strings.Contains(raw, field) {
			t.Errorf("run.json holds %s", field)
		}
	}
}

type cdpCall struct {
	Method string `json:"method"`
	Params struct {
		Rate float64 `json:"rate"`
	} `json:"params"`
}

// cdpRecorder is a loopback relay in front of a browser's DevTools port that notes every command sent to it. It changes
// nothing: the browser names the relay's own address in its page list, because it repeats the request's Host.
type cdpRecorder struct {
	port string
	mu   sync.Mutex
	sent []cdpCall
}

func (r *cdpRecorder) calls() []cdpCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.sent)
}

func startCDPRecorder(t *testing.T, browserPort string) *cdpRecorder {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	_, port, err := net.SplitHostPort(l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	r := &cdpRecorder{port: port}
	go func() {
		for {
			in, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer in.Close()
				up, err := net.Dial("tcp", "127.0.0.1:"+browserPort)
				if err != nil {
					return
				}
				defer up.Close()
				go func() { _, _ = io.Copy(in, up); _ = in.Close() }()
				tee := io.TeeReader(in, up)
				r.read(bufio.NewReader(tee))
				_, _ = io.Copy(io.Discard, tee) // whatever read could not follow is still passed on
			}()
		}
	}()
	return r
}

// read follows the client's side of one connection: HTTP requests without a body, then WebSocket frames.
func (r *cdpRecorder) read(br *bufio.Reader) {
	for upgraded := false; !upgraded; {
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.ToLower(strings.TrimSpace(line))
			if line == "" {
				break
			}
			upgraded = upgraded || strings.HasPrefix(line, "upgrade:") && strings.Contains(line, "websocket")
		}
	}
	var message []byte
	for {
		var head [2]byte
		if _, err := io.ReadFull(br, head[:]); err != nil {
			return
		}
		size := uint64(head[1] & 0x7f)
		if size >= 126 {
			ext := make([]byte, 8)
			n := 2
			if size == 127 {
				n = 8
			}
			if _, err := io.ReadFull(br, ext[8-n:]); err != nil {
				return
			}
			size = binary.BigEndian.Uint64(ext)
		}
		var mask [4]byte
		if head[1]&0x80 != 0 {
			if _, err := io.ReadFull(br, mask[:]); err != nil {
				return
			}
		}
		if size > 64<<20 {
			return
		}
		payload := make([]byte, size)
		if _, err := io.ReadFull(br, payload); err != nil {
			return
		}
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
		if head[0]&0x08 != 0 { // ping, pong, close
			continue
		}
		message = append(message, payload...)
		if head[0]&0x80 == 0 {
			continue
		}
		var c cdpCall
		if json.Unmarshal(message, &c) == nil && c.Method != "" {
			r.mu.Lock()
			r.sent = append(r.sent, c)
			r.mu.Unlock()
		}
		message = nil
	}
}

// evalSpeedPage is evalInPage with a time limit: a page that stops answering fails the test, it does not hang it.
func evalSpeedPage(t *testing.T, port, expression string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	return evalInPage(ctx, port, expression)
}
