// Command report turns the JSONL files a fahis-bench run recorded into Markdown tables on stdout.
//
//	go run ./tests/bench/report <out dir>
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pinsay-dev/fahis/tests/bench/benchdata"
)

const tokenReductionTarget = 70.0

// replayMinRuns is the fewest replay runs that earn a verdict.
const replayMinRuns = 100

type replays struct {
	Passed          int `json:"passed"`
	Total           int `json:"total"`
	Ambiguous       int `json:"ambiguous"`
	Stale           int `json:"stale"`
	Resolutions     int `json:"resolutions"`
	UnicodeExact    int `json:"unicodeExact"`
	UnicodeAttempts int `json:"unicodeAttempts"`
}

type appData struct {
	screens []benchdata.Screen
	actions []benchdata.Action
	process *benchdata.Process
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: report <out dir>")
		os.Exit(2)
	}
	if err := generate(os.Args[1], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "report:", err)
		os.Exit(1)
	}
}

func readRecords(path string) ([]benchdata.Record, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var recs []benchdata.Record
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var r benchdata.Record
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		recs = append(recs, r)
	}
	return recs, sc.Err()
}

func generate(dir string, w io.Writer) error {
	files, err := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if err != nil {
		return err
	}
	sort.Strings(files)
	env := benchdata.Env{Apps: map[string]string{}}
	apps := map[string]*appData{}
	get := func(name string) *appData {
		if apps[name] == nil {
			apps[name] = &appData{}
		}
		return apps[name]
	}
	tokens := map[string]int{}
	for _, file := range files {
		recs, err := readRecords(file)
		if err != nil {
			return err
		}
		isTokens := filepath.Base(file) == "tokens.jsonl"
		for _, r := range recs {
			switch r.Kind {
			case "env":
				if r.Env == nil {
					continue
				}
				mergeEnv(&env, r.Env, isTokens)
			case "screen":
				if r.Screen != nil {
					a := get(r.Screen.App)
					a.screens = append(a.screens, *r.Screen)
				}
			case "action":
				if r.Action != nil {
					a := get(r.Action.App)
					a.actions = append(a.actions, *r.Action)
				}
			case "process":
				if r.Process != nil {
					get(r.Process.App).process = r.Process
				}
			case "tokens":
				if r.Tokens != nil {
					tokens[r.Tokens.File] = r.Tokens.Tokens
				}
			}
		}
	}
	names := make([]string, 0, len(apps))
	for n := range apps {
		names = append(names, n)
	}
	sort.Strings(names)

	fmt.Fprintln(w, "# Fahis benchmark report")
	fmt.Fprintln(w)
	writeEnv(w, env)
	reps := map[string]*replays{}
	for _, name := range names {
		reps[name] = readReplays(filepath.Join(dir, "replays", name+".json"))
		writeApp(w, name, apps[name], tokens)
	}
	writeTargets(w, names, apps, tokens, reps)
	return nil
}

func mergeEnv(dst, src *benchdata.Env, tokensFile bool) {
	if tokensFile {
		dst.Tokenizer, dst.TokenizerVersion = src.Tokenizer, src.TokenizerVersion
		return
	}
	set := func(d *string, s string) {
		if *d == "" {
			*d = s
		}
	}
	set(&dst.Host, src.Host)
	set(&dst.GoVersion, src.GoVersion)
	set(&dst.FahisVersion, src.FahisVersion)
	set(&dst.Device, src.Device)
	set(&dst.AndroidRelease, src.AndroidRelease)
	set(&dst.UIA2Version, src.UIA2Version)
	for k, v := range src.Apps {
		dst.Apps[k] = v
	}
}

func readReplays(path string) *replays {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var r replays
	if json.Unmarshal(b, &r) != nil {
		return nil
	}
	return &r
}

func writeEnv(w io.Writer, e benchdata.Env) {
	line := func(k, v string) {
		if v == "" {
			v = "unknown"
		}
		fmt.Fprintf(w, "- %s: %s\n", k, v)
	}
	line("Host", e.Host)
	line("Go", e.GoVersion)
	line("Fahis", e.FahisVersion)
	line("Device", e.Device)
	line("Android", e.AndroidRelease)
	line("UIA2 server", e.UIA2Version)
	tok := e.Tokenizer
	if tok != "" {
		tok += " (tiktoken " + e.TokenizerVersion + ")"
	}
	line("Tokenizer", tok)
	keys := make([]string, 0, len(e.Apps))
	for k := range e.Apps {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		line("App "+k, e.Apps[k])
	}
}

// percentile is the nearest-rank percentile of vals (0 for no values).
func percentile(vals []float64, p float64) float64 {
	if len(vals) == 0 {
		return 0
	}
	v := append([]float64(nil), vals...)
	sort.Float64s(v)
	rank := int(math.Ceil(p / 100 * float64(len(v))))
	if rank < 1 {
		rank = 1
	}
	return v[rank-1]
}

func f1(v float64) string { return fmt.Sprintf("%.1f", v) }

func reduction(raw, dist float64) string {
	if raw <= 0 {
		return "n/a"
	}
	return f1((1-dist/raw)*100) + " %"
}

func reductionValue(raw, dist []float64) (float64, bool) {
	r := percentile(raw, 50)
	if len(raw) == 0 || len(dist) == 0 || r <= 0 {
		return 0, false
	}
	return (1 - percentile(dist, 50)/r) * 100, true
}

// tokenSeries returns the paired raw and distilled token counts of an app's screens, matched by file. A screen
// counts only when both members exist; missing is the number of screens lacking either one.
func tokenSeries(app string, a *appData, tokens map[string]int) (raw, dist []float64, missing int) {
	for i, s := range a.screens {
		r, rok := 0, false
		if s.RawFile != "" {
			r, rok = tokens["raw/"+app+"/"+s.RawFile]
		}
		d, dok := tokens[fmt.Sprintf("distilled/%s/%d.json", app, i+1)]
		if !rok || !dok {
			missing++
			continue
		}
		raw = append(raw, float64(r))
		dist = append(dist, float64(d))
	}
	return raw, dist, missing
}

func writeApp(w io.Writer, name string, a *appData, tokens map[string]int) {
	var rawB, distB, getMs []float64
	for _, s := range a.screens {
		if s.RawFile != "" {
			rawB = append(rawB, float64(s.RawBytes))
		}
		distB = append(distB, float64(s.DistilledBytes))
		getMs = append(getMs, s.GetScreenMs)
	}
	fmt.Fprintf(w, "\n## %s\n\n", name)
	fmt.Fprintln(w, "| Size | Raw median | Raw p95 | Distilled median | Distilled p95 | Median reduction |")
	fmt.Fprintln(w, "|---|---|---|---|---|---|")
	fmt.Fprintf(w, "| bytes | %s | %s | %s | %s | %s |\n", f1(percentile(rawB, 50)), f1(percentile(rawB, 95)),
		f1(percentile(distB, 50)), f1(percentile(distB, 95)), reduction(percentile(rawB, 50), percentile(distB, 50)))
	rawT, distT, _ := tokenSeries(name, a, tokens)
	if len(rawT) == 0 && len(distT) == 0 {
		fmt.Fprintln(w, "| tokens | not measured | not measured | not measured | not measured | not measured |")
	} else {
		red := "n/a"
		if v, ok := reductionValue(rawT, distT); ok {
			red = f1(v) + " %"
		}
		fmt.Fprintf(w, "| tokens | %s | %s | %s | %s | %s |\n", f1(percentile(rawT, 50)), f1(percentile(rawT, 95)),
			f1(percentile(distT, 50)), f1(percentile(distT, 95)), red)
	}

	var actMs []float64
	ok := 0
	for _, x := range a.actions {
		actMs = append(actMs, x.Ms)
		if x.OK {
			ok++
		}
	}
	fmt.Fprintf(w, "\n| Measure | Median | p95 | Detail |\n|---|---|---|---|\n")
	fmt.Fprintf(w, "| get_screen latency (ms) | %s | %s | n=%d |\n", f1(percentile(getMs, 50)), f1(percentile(getMs, 95)), len(getMs))
	fmt.Fprintf(w, "| action latency (ms) | %s | %s | success %d/%d |\n", f1(percentile(actMs, 50)), f1(percentile(actMs, 95)), ok, len(a.actions))
	if p := a.process; p != nil {
		fmt.Fprintf(w, "| core RSS (MiB) | %s | max %s | |\n", f1(p.RSSMedianMiB), f1(p.RSSMaxMiB))
		install := "UIA2 already installed"
		if p.FirstInstall {
			install = "first install"
		}
		fmt.Fprintf(w, "| cold start (ms) | %s | | %s |\n", f1(p.ColdStartMs), install)
	} else {
		fmt.Fprintln(w, "| core RSS (MiB) | not measured | | |")
		fmt.Fprintln(w, "| cold start (ms) | not measured | | |")
	}
}

func verdict(met bool) string {
	if met {
		return "met"
	}
	return "not met"
}

func ratio(n, d int) string {
	if d == 0 {
		return "not measured"
	}
	return fmt.Sprintf("%d/%d (%s %%)", n, d, f1(float64(n)/float64(d)*100))
}

func writeTargets(w io.Writer, names []string, apps map[string]*appData, tokens map[string]int, reps map[string]*replays) {
	fmt.Fprintf(w, "\n## Targets\n\n")
	fmt.Fprintf(w, "| App | Median token reduction (target >= %.0f %%) | Replays (target >= 99/100) | Ambiguity | Stale refs | Unicode exact |\n", tokenReductionTarget)
	fmt.Fprintln(w, "|---|---|---|---|---|---|")
	for _, name := range names {
		rawT, distT, missing := tokenSeries(name, apps[name], tokens)
		tok := "not measured"
		if missing > 0 {
			tok = fmt.Sprintf("incomplete: %d of %d screens lack a raw/distilled pair (no verdict)", missing, len(apps[name].screens))
		} else if v, ok := reductionValue(rawT, distT); ok {
			tok = fmt.Sprintf("%s %% (%s)", f1(v), verdict(v >= tokenReductionTarget))
		}
		rep, amb, stale, uni := "not measured", "not measured", "not measured", "not measured"
		if r := reps[name]; r != nil {
			switch {
			case r.Passed < 0 || r.Passed > r.Total:
				rep = fmt.Sprintf("invalid counters %d/%d", r.Passed, r.Total)
			case r.Total < replayMinRuns:
				rep = fmt.Sprintf("%d/%d (incomplete: fewer than %d runs, no verdict)", r.Passed, r.Total, replayMinRuns)
			default:
				rep = fmt.Sprintf("%d/%d (%s)", r.Passed, r.Total, verdict(r.Passed*100 >= 99*r.Total))
			}
			amb = ratio(r.Ambiguous, r.Resolutions)
			stale = ratio(r.Stale, r.Resolutions)
			uni = ratio(r.UnicodeExact, r.UnicodeAttempts)
		}
		fmt.Fprintf(w, "| %s | %s | %s | %s | %s | %s |\n", name, tok, rep, amb, stale, uni)
	}
}
