package benchsite_test

// qa's acceptance tests for SPEC 2026-12-08-fahis-site-readable Part B (SPEC "Phase 2", AC19–AC28): the AI-authoring
// round (four tools plus, since SPEC Amendment 1 of 2026-12-09, the fifth arm "Fahis + source" (fahis-src), all
// written by one agent and one model) and its place on the site. Like the other files here they read
// the committed round folder and pages as files: no device, no browser, no network. What only a browser decides (the
// metric switch, the sample viewer's tabs, JavaScript off, widths, themes, right-to-left) is in
// ./browser/ai-authoring.spec.mjs.
//
// The round is the newest docs/benchmark/rounds/*/round.json with "kind": "authoring" and "status": "measured".
// QA_AI_ROUND=<dir> checks another round folder instead (for example the harness output before it is published):
// then only the round's own files are checked (AC19–AC25), not the pages.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"html"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// aiModel is the one model of every arm (PLAN § Part B B1).
const aiModel = "claude-sonnet-5-5"

// aiTools is the order of arms.tsv (T11 step 7; report_ai.py's TOOLS since T19) and of the round's tools
// (round.json lists fahis-src right after fahis, T14 Amendment 1).
var aiTools = []string{"fahis", "fahis-src", "maestro", "appium", "espresso"}

// aiSrcArm is the fifth arm (SPEC Amendment 1, PLAN B7): the Fahis arm plus the app's source, read-only. Its label comes
// from copy (round.json name ""), it repeats no version, its MCP is Fahis's, and it never gets the bar-fahis highlight.
const (
	aiSrcArm      = "fahis-src"
	aiSrcLabelKey = "ai.tool.fahis-src.name"
)

// aiRivals are the other tools Fahis is compared with in the verdict boxes (AC27): not fahis-src, which is Fahis itself.
var aiRivals = []string{"maestro", "appium", "espresso"}

// aiSourceTools are the arms that could read the app's source; source_reads.tsv covers exactly these (PLAN B7, T19).
var aiSourceTools = []string{"fahis-src", "espresso"}

// aiArmsHeader is arms.tsv's header, in order (PLAN § Part B B2, T11 step 7).
var aiArmsHeader = strings.Fields(`tool agent agent_version model mcp started_at ended_at wall_min end_reason agent_runs
turns tool_calls mcp_calls input_tokens output_tokens cache_read_tokens cache_write_tokens tokens_uncached tokens_cache
tokens_total attempts infra_attempts failed_attempts fix_iterations first_pass en_pass ar_pass scenarios workarounds
files helper_files lines code_lines other_models`)

// aiCaps are the caps every arm shares (PLAN § Part B B1): 120 minutes of wall time and 400 agent turns.
const (
	aiWallCapMin = 120.0
	aiTurnCap    = 400
)

// aiCharts are the authoring panel's charts in order, with the better direction and the switch label (T15 step 3).
var aiCharts = []struct{ col, better, label, of string }{
	{"tokens_total", "lower", "ai.m.tokens_total", ""},
	{"tokens_uncached", "lower", "ai.m.tokens_uncached", ""},
	{"tokens_cache", "lower", "ai.m.tokens_cache", ""},
	{"wall_min", "lower", "ai.m.wall", ""},
	{"attempts", "lower", "ai.m.attempts", ""},
	{"fix_iterations", "lower", "ai.m.fix", ""},
	{"first_pass", "higher", "ai.m.first_pass", "scenarios"},
	{"en_pass", "higher", "ai.m.en_pass", "scenarios"},
	{"ar_pass", "higher", "ai.m.ar_pass", "scenarios"},
	{"code_lines", "lower", "ai.m.code_lines", ""},
}

// aiDims are the dimensions the verdict boxes are decided on (T14 step 2, SPEC AC27).
var aiDims = []string{"tokens_total", "tokens_uncached", "wall_min", "attempts", "fix_iterations", "first_pass", "en_pass", "ar_pass", "code_lines"}

// aiTableCols are the static table's metric columns after tool and MCP (T15 step 3: 14 columns in all).
var aiTableCols = []string{"wall_min", "tokens_uncached", "tokens_cache", "turns", "attempts", "fix_iterations", "first_pass", "en_pass", "ar_pass", "workarounds", "files", "code_lines"}

// aiTestFile says which files of a tool's suite are test files (T11 step 5); the rest are helper files.
var aiTestFile = map[string]*regexp.Regexp{
	"fahis":     regexp.MustCompile(`\.fahis\.yaml$`),
	"fahis-src": regexp.MustCompile(`\.fahis\.yaml$`),
	"maestro":   regexp.MustCompile(`\.ya?ml$`),
	"appium":    regexp.MustCompile(`(^|/)test_[^/]*\.py$`),
	"espresso":  regexp.MustCompile(`Test\.(java|kt)$`),
}

var aiWorkaroundKinds = map[string]bool{"arabic-pattern": true, "fixed-wait": true, "helper-restart": true, "unfinished": true, "other": true}

type aiRoundJSON struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Kind   string `json:"kind"`
	Date   string `json:"date"`
	Sample string `json:"sample"`
	Report string `json:"report"`
	App    struct {
		Name, Version, Commit, URL string
	} `json:"app"`
	Tools []struct {
		ID, Name, Version string
	} `json:"tools"`
	Agent *struct {
		Name    string `json:"name"`
		Version string `json:"version"`
		Model   string `json:"model"`
	} `json:"agent"`
}

// aiRound is the round under test.
type aiRound struct {
	dir    string // absolute
	id     string
	inDocs bool // published under docs/benchmark/rounds (the pages are checked too)
	meta   aiRoundJSON
	arms   map[string]map[string]string // tool → arms.tsv row
}

func aiFindRound(t *testing.T, root string) aiRound {
	t.Helper()
	var r aiRound
	if d := os.Getenv("QA_AI_ROUND"); d != "" {
		if !filepath.IsAbs(d) {
			d = filepath.Join(root, d)
		}
		r.dir = d
		rounds, _ := filepath.Abs(filepath.Join(root, "docs", "benchmark", "rounds"))
		r.inDocs = filepath.Dir(d) == rounds
	} else {
		files, _ := filepath.Glob(filepath.Join(root, "docs", "benchmark", "rounds", "*", "round.json"))
		sort.Strings(files)
		for _, f := range files {
			var m aiRoundJSON
			b, err := os.ReadFile(f)
			if err != nil || json.Unmarshal(b, &m) != nil {
				continue
			}
			if m.Kind == "authoring" && m.Status == "measured" {
				r.dir, r.inDocs = filepath.Dir(f), true // the last one in name order is the newest
			}
		}
		if r.dir == "" {
			t.Fatal(`no measured round with "kind": "authoring" in docs/benchmark/rounds yet (Part B T14 publishes it); QA_AI_ROUND=<dir> checks a round folder elsewhere`)
		}
	}
	if err := json.Unmarshal([]byte(readFile(t, r.dir, "round.json")), &r.meta); err != nil {
		t.Fatalf("%s/round.json: %v", r.dir, err)
	}
	r.id = filepath.Base(r.dir)
	r.arms = map[string]map[string]string{}
	for _, row := range tsv(t, filepath.Join(r.dir, "data", "ai", "arms.tsv")) {
		r.arms[row["tool"]] = row
	}
	return r
}

func (r aiRound) read(t *testing.T, rel string) string { t.Helper(); return readFile(t, r.dir, rel) }

func (r aiRound) exists(rel string) bool {
	_, err := os.Stat(filepath.Join(r.dir, filepath.FromSlash(rel)))
	return err == nil
}

// aiFiles lists the files under a directory of the round, as slash paths relative to that directory, sorted.
func (r aiRound) files(t *testing.T, rel string) []string {
	t.Helper()
	base := filepath.Join(r.dir, filepath.FromSlash(rel))
	var out []string
	_ = filepath.WalkDir(base, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			x, _ := filepath.Rel(base, p)
			out = append(out, filepath.ToSlash(x))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

func aiNum(s string) (float64, bool) {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
}

func aiInt(s string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	return n, err == nil && n >= 0
}

func aiTime(s string) (time.Time, bool) {
	for _, l := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02T15:04:05Z0700"} {
		if tm, err := time.Parse(l, strings.TrimSpace(s)); err == nil {
			return tm, true
		}
	}
	return time.Time{}, false
}

// aiLines counts lines the way Python's splitlines does on \n files.
func aiLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

// aiCodeLines counts non-blank lines that are not comments (T11 step 5).
func aiCodeLines(name, s string) int {
	ext := strings.ToLower(filepath.Ext(name))
	n, block := 0, false
	for _, l := range aiLines(s) {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		switch ext {
		case ".yaml", ".yml", ".py", ".sh", ".toml", ".cfg", ".ini", ".txt":
			if strings.HasPrefix(l, "#") {
				continue
			}
		case ".java", ".kt", ".kts", ".gradle":
			if block {
				if strings.Contains(l, "*/") {
					block = false
				}
				continue
			}
			if strings.HasPrefix(l, "//") || strings.HasPrefix(l, "*") {
				continue
			}
			if strings.HasPrefix(l, "/*") {
				block = !strings.Contains(l, "*/")
				continue
			}
		}
		n++
	}
	return n
}

// aiBetter reports whether a beats b in a dimension.
func aiBetter(col string, a, b float64) bool {
	for _, c := range aiCharts {
		if c.col == col && c.better == "higher" {
			return a > b
		}
	}
	return a < b
}

// aiNoCommas drops thousands separators between digits so a report's "1,234,567" reads as 1234567.
var reAIThousands = regexp.MustCompile(`(\d)[,\x{202F}\x{2009}\x{00A0}](\d{3})`)

func aiNoCommas(s string) string {
	for {
		n := reAIThousands.ReplaceAllString(s, "$1$2")
		if n == s {
			return s
		}
		s = n
	}
}

func aiHasNumber(s, v string) bool {
	return regexp.MustCompile(`(?:^|[^0-9.])` + regexp.QuoteMeta(v) + `(?:$|[^0-9.]|\.(?:$|[^0-9]))`).MatchString(s)
}

func aiSHA(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// withoutHomeFlag drops the one line 2026-12-13-fahis-benchmark-growth-review adds on purpose to an earlier round's
// round.json (PLAN D1: `"home": true,` on 2026-12-07-antennapod-appium); every other byte must still be as it was.
func withoutHomeFlag(rel string, b []byte) []byte {
	if !strings.HasSuffix(rel, "/round.json") {
		return b
	}
	return regexp.MustCompile(`(?m)^[ \t]*"home": true,\r?\n`).ReplaceAll(b, nil)
}

func TestQAAIAuthoring(t *testing.T) {
	root := repoRoot(t)
	r := aiFindRound(t, root)
	t.Logf("AI-authoring round: %s (pages checked: %v)", r.dir, r.inDocs)

	t.Run("ai-authoring AC19 — one agent and one model wrote all five arms, recorded in profile.json and REPORT.md; interruptions logged", func(t *testing.T) {
		m := r.meta
		if m.Kind != "authoring" || m.Status != "measured" {
			t.Errorf("round.json kind=%q status=%q, want authoring / measured", m.Kind, m.Status)
		}
		var ids []string
		for _, tl := range m.Tools {
			ids = append(ids, tl.ID)
		}
		if strings.Join(sortedCopy(ids), " ") != strings.Join(sortedCopy(aiTools), " ") {
			t.Errorf("round.json tools %v, want the five measured arms %v", ids, aiTools)
		}
		// The fifth arm (SPEC Amendment 1, PLAN B7): right after fahis, label from copy, no version of its own.
		for i, tl := range m.Tools {
			if tl.ID != aiSrcArm {
				continue
			}
			if i == 0 || m.Tools[i-1].ID != "fahis" {
				t.Errorf("round.json tools %v: fahis-src must come right after fahis (T14 Amendment 1)", ids)
			}
			if tl.Name != "" || tl.Version != "" {
				t.Errorf(`round.json fahis-src name=%q version=%q, want "" and "" (its label is copy %s; its version is Fahis's, PLAN B7)`, tl.Name, tl.Version, aiSrcLabelKey)
			}
		}
		if m.Agent == nil || m.Agent.Name == "" || m.Agent.Version == "" || m.Agent.Model == "" {
			t.Fatalf("round.json agent = %+v, want name, version and model", m.Agent)
		}
		if m.Agent.Model != aiModel {
			t.Errorf("round.json agent.model %q, PLAN § Part B B1 pins %q", m.Agent.Model, aiModel)
		}
		lines := aiLines(r.read(t, "data/ai/arms.tsv"))
		if len(lines) == 0 || strings.Join(strings.Split(lines[0], "\t"), " ") != strings.Join(aiArmsHeader, " ") {
			t.Errorf("arms.tsv header\n got %q\nwant %q", lines[0], strings.Join(aiArmsHeader, "\t"))
		}
		var order []string
		for _, l := range lines[1:] {
			order = append(order, strings.SplitN(l, "\t", 2)[0])
		}
		if strings.Join(order, " ") != strings.Join(aiTools, " ") {
			t.Errorf("arms.tsv rows %v, want one per tool in the order %v", order, aiTools)
		}
		for _, tool := range aiTools {
			a := r.arms[tool]
			if a == nil {
				continue
			}
			// arms.tsv keeps the CLI's own version line verbatim ("2.1.337 (Claude Code)"); round.json the bare version.
			verOK := a["agent_version"] == m.Agent.Version || a["agent_version"] == m.Agent.Version+" ("+m.Agent.Name+")"
			if a["agent"] != m.Agent.Name || !verOK || a["model"] != m.Agent.Model {
				t.Errorf("arms.tsv %s: agent %q %q model %q, round.json says %q %q %q", tool, a["agent"], a["agent_version"], a["model"], m.Agent.Name, m.Agent.Version, m.Agent.Model)
			}
			if a["other_models"] != "-" {
				t.Errorf("arms.tsv %s: other_models %q: another model did part of this arm (SPEC AC19: no arm may mix models)", tool, a["other_models"])
			}
			// The raw usage the agent reported: only the pinned model spent tokens.
			var res struct {
				ModelUsage map[string]map[string]any `json:"modelUsage"`
			}
			if err := json.Unmarshal([]byte(r.read(t, "data/ai/usage/"+tool+".result.json")), &res); err != nil {
				t.Errorf("usage/%s.result.json: %v", tool, err)
				continue
			}
			if len(res.ModelUsage) == 0 {
				t.Errorf("usage/%s.result.json has no modelUsage", tool)
			}
			for model, u := range res.ModelUsage {
				spent := 0.0
				for k, v := range u {
					if f, ok := v.(float64); ok && strings.Contains(strings.ToLower(k), "tokens") {
						spent += f
					}
				}
				if spent > 0 && !strings.HasPrefix(model, m.Agent.Model) {
					t.Errorf("usage/%s.result.json: model %s spent %.0f tokens; only %s may", tool, model, spent, m.Agent.Model)
				}
			}
		}
		for _, f := range []string{"data/profile.json", m.Report} {
			s := r.read(t, f)
			for _, v := range []string{m.Agent.Name, m.Agent.Version, m.Agent.Model} {
				if !strings.Contains(s, v) {
					t.Errorf("%s does not record %q verbatim (SPEC AC19)", f, v)
				}
			}
		}
		var p any
		if err := json.Unmarshal([]byte(r.read(t, "data/profile.json")), &p); err != nil {
			t.Errorf("data/profile.json: %v", err)
		}
		// Interruptions: a table (possibly without rows), each row a discarded arm that was re-run on the same model.
		il := aiLines(r.read(t, "data/ai/interruptions.tsv"))
		if len(il) == 0 || il[0] != "tool\tstarted_at\tended_at\tcause\taction" {
			t.Errorf("interruptions.tsv header %q, want tool, started_at, ended_at, cause, action", strings.Join(il[:min(1, len(il))], ""))
		}
		per := map[string]int{}
		for _, row := range tsv(t, filepath.Join(r.dir, "data", "ai", "interruptions.tsv")) {
			if r.arms[row["tool"]] == nil || row["cause"] == "" || row["action"] == "" {
				t.Errorf("interruptions.tsv row %v: want a measured tool, a cause and the action taken", row)
			}
			per[row["tool"]]++
		}
		for _, tool := range aiTools {
			if a := r.arms[tool]; a != nil {
				if n, ok := aiInt(a["agent_runs"]); !ok || n != 1+per[tool] {
					t.Errorf("arms.tsv %s agent_runs=%q, want 1 + its %d interruption rows", tool, a["agent_runs"], per[tool])
				}
			}
		}
		if !regexp.MustCompile(`(?im)^#+ .*interruption`).MatchString(r.read(t, m.Report)) {
			t.Errorf("%s has no interruptions section (SPEC AC19: discarded arms are logged)", m.Report)
		}
	})

	t.Run("ai-authoring AC20 — one scenario spec for every tool, written from scratch, each tool's own MCP or none, setup differences stated", func(t *testing.T) {
		sc := r.read(t, "data/SCENARIOS.md")
		ids := regexp.MustCompile(`(?m)^\|\s*(S\d\d)\s*\|`).FindAllStringSubmatch(sc, -1)
		if len(ids) < 6 || len(ids) > 10 {
			t.Errorf("data/SCENARIOS.md has %d scenarios, SPEC AC20 asks 6–10", len(ids))
		}
		if !strings.Contains(sc, "English") || !strings.Contains(sc, "Arabic") || !hasArabic(sc) {
			t.Error("data/SCENARIOS.md does not cover English and Arabic with Arabic text")
		}
		for _, a := range r.arms {
			if n, ok := aiInt(a["scenarios"]); !ok || n != len(ids) {
				t.Errorf("arms.tsv %s scenarios=%q, SCENARIOS.md has %d", a["tool"], a["scenarios"], len(ids))
			}
		}
		if r.meta.App.Commit != "08d5fba" || r.meta.App.Version != "3.13.0-beta1" {
			t.Errorf("round.json app %+v, SPEC AC20: AntennaPod 3.13.0-beta1 at 08d5fba", r.meta.App)
		}
		// Each black-box tool used its official MCP server; Espresso had none (PLAN § Part B B1).
		profile := r.read(t, "data/profile.json")
		report := r.read(t, r.meta.Report)
		for _, tool := range aiTools {
			a := r.arms[tool]
			if a == nil {
				continue
			}
			if tool == "espresso" {
				if a["mcp"] != "none" {
					t.Errorf("arms.tsv espresso mcp=%q, want none (no official Espresso MCP)", a["mcp"])
				}
				if n, _ := aiInt(a["mcp_calls"]); n != 0 {
					t.Errorf("arms.tsv espresso made %d MCP calls without an MCP server", n)
				}
				continue
			}
			if a["mcp"] == "" || a["mcp"] == "none" {
				t.Errorf("arms.tsv %s mcp=%q, want its official MCP server (PLAN § Part B B1)", tool, a["mcp"])
				continue
			}
			if tool == aiSrcArm && a["mcp"] != r.arms["fahis"]["mcp"] {
				t.Errorf("arms.tsv fahis-src mcp=%q, want the Fahis arm's %q (PLAN B7: same MCP server, only the source differs)", a["mcp"], r.arms["fahis"]["mcp"])
			}
			// QA-TODO(hand-off): profile.json's key names are T14's; pin the per-tool MCP field once it exists.
			if !strings.Contains(profile, a["mcp"]) {
				t.Errorf("data/profile.json does not record %s's MCP server %q", tool, a["mcp"])
			}
			if !strings.Contains(report, a["mcp"]) {
				t.Errorf("%s does not name %s's MCP server %q", r.meta.Report, tool, a["mcp"])
			}
		}
		low := strings.ToLower(report)
		for _, w := range []string{"source", "black-box", "mcp", "espresso"} {
			if !strings.Contains(strings.ReplaceAll(low, "black box", "black-box"), w) {
				t.Errorf("%s does not state the setup difference (%q): Espresso gets the source, the others test the APK black-box, MCP or none", r.meta.Report, w)
			}
		}
		// The fifth arm is stated as such: Fahis plus the app's source, read-only, replay still black-box (T14 Amendment 1).
		if !strings.Contains(report, aiSrcArm) || !strings.Contains(strings.ReplaceAll(low, "read only", "read-only"), "read-only") {
			t.Errorf("%s does not state the fifth arm %s (Fahis plus read-only app source, SPEC Amendment 1)", r.meta.Report, aiSrcArm)
		}
		// Which source files the agent read (SPEC Amendment 1): source_reads.tsv (T19 step 6) and its summary line in
		// 07-ai-authoring.md, for exactly the arms that had the source.
		sl := aiLines(r.read(t, "data/ai/source_reads.tsv"))
		if len(sl) == 0 || sl[0] != "tool\tfile\treads" {
			t.Errorf("source_reads.tsv header %q, want tool, file, reads (PLAN B7)", strings.Join(sl[:min(1, len(sl))], ""))
		}
		files, reads, pairs := map[string]int{}, map[string]int{}, map[string]bool{}
		for _, row := range tsv(t, filepath.Join(r.dir, "data", "ai", "source_reads.tsv")) {
			tool, f := row["tool"], row["file"]
			if !contains(aiSourceTools, tool) {
				t.Errorf("source_reads.tsv row %v: only %v had the source", row, aiSourceTools)
			}
			if f == "" || strings.HasPrefix(f, "/") || f != filepath.ToSlash(filepath.Clean(f)) || strings.HasPrefix(f, "..") {
				t.Errorf("source_reads.tsv row %v: file must be a clean path relative to the source root", row)
			}
			n, ok := aiInt(row["reads"])
			if !ok || n < 1 {
				t.Errorf("source_reads.tsv row %v: reads must be a whole number ≥ 1", row)
			}
			if pairs[tool+"\x00"+f] {
				t.Errorf("source_reads.tsv lists %s %s twice", tool, f)
			}
			pairs[tool+"\x00"+f] = true
			files[tool]++
			reads[tool] += n
		}
		md := r.read(t, "data/ai/07-ai-authoring.md")
		for _, tool := range aiSourceTools {
			if r.arms[tool] == nil {
				continue
			}
			m := regexp.MustCompile(`(?m)^- ` + regexp.QuoteMeta(tool) + `: (\d+) source files read \((\d+) reads\), (\d+) searches in the source\.$`).FindStringSubmatch(md)
			if m == nil {
				t.Errorf("07-ai-authoring.md has no line \"- %s: <n> source files read (<n> reads), <n> searches in the source.\" (T19 step 6e)", tool)
				continue
			}
			if m[1] != strconv.Itoa(files[tool]) || m[2] != strconv.Itoa(reads[tool]) {
				t.Errorf("07-ai-authoring.md: %s read %s files (%s reads); source_reads.tsv gives %d (%d)", tool, m[1], m[2], files[tool], reads[tool])
			}
			t.Logf("%s: %d source files read (%d reads), %s searches", tool, files[tool], reads[tool], m[3])
		}
		if r.arms[aiSrcArm] != nil && !aiHasNumber(aiNoCommas(report), strconv.Itoa(files[aiSrcArm])) {
			t.Errorf("%s does not give the number of source files fahis-src read (%d, SPEC Amendment 1)", r.meta.Report, files[aiSrcArm])
		}
		// From scratch: no authored file equals a file of an earlier round (its ported tests) or of another tool.
		seen := map[string]string{}
		// sameTool: fahis and fahis-src write the same file kind in separate, clean sessions; a file they both wrote
		// alike is not copied (neither arm sees the other), so only earlier rounds and other tools count for them.
		sameTool := func(a, b string) bool {
			x, y := strings.TrimPrefix(a, "tests/"), strings.TrimPrefix(b, "tests/")
			return (strings.HasPrefix(x, "fahis/") && strings.HasPrefix(y, "fahis-src/")) || (strings.HasPrefix(x, "fahis-src/") && strings.HasPrefix(y, "fahis/"))
		}
		rounds, _ := filepath.Glob(filepath.Join(root, "docs", "benchmark", "rounds", "*"))
		for _, d := range rounds {
			if filepath.Base(d) == r.id {
				continue
			}
			_ = filepath.WalkDir(d, func(p string, e os.DirEntry, err error) error {
				if err == nil && !e.IsDir() {
					if b, err := os.ReadFile(p); err == nil && len(bytes.TrimSpace(b)) > 40 {
						rel, _ := filepath.Rel(root, p)
						seen[aiSHA(b)] = rel
					}
				}
				return nil
			})
		}
		for _, tool := range aiTools {
			fs := r.files(t, "data/ai/tests/"+tool)
			if len(fs) == 0 {
				t.Errorf("data/ai/tests/%s is empty: the full authored suite must be committed", tool)
			}
			for _, f := range fs {
				b := []byte(r.read(t, "data/ai/tests/"+tool+"/"+f))
				if len(bytes.TrimSpace(b)) <= 40 {
					continue
				}
				h := aiSHA(b)
				if from, ok := seen[h]; ok && !sameTool(from, "tests/"+tool+"/"+f) {
					t.Errorf("tests/%s/%s is identical to %s: not written from scratch", tool, f, from)
				} else if ok {
					t.Logf("tests/%s/%s equals %s (same tool, separate sessions: allowed)", tool, f, from)
				}
				seen[h] = "tests/" + tool + "/" + f
			}
		}
		// Espresso did not copy AntennaPod's own UI tests (checked when the source is at hand).
		if src := os.Getenv("QA_ANTENNAPOD_SRC"); src != "" {
			own := map[string]string{}
			_ = filepath.WalkDir(src, func(p string, e os.DirEntry, err error) error {
				if err == nil && !e.IsDir() && strings.Contains(filepath.ToSlash(p), "/androidTest/") {
					if b, err := os.ReadFile(p); err == nil {
						own[aiSHA(b)] = p
					}
				}
				return nil
			})
			for _, f := range r.files(t, "data/ai/tests/espresso") {
				if from, ok := own[aiSHA([]byte(r.read(t, "data/ai/tests/espresso/"+f)))]; ok {
					t.Errorf("tests/espresso/%s is AntennaPod's own %s", f, from)
				}
			}
		} else {
			t.Log("QA_ANTENNAPOD_SRC not set: the Espresso suite was not compared with AntennaPod's own androidTest files")
		}
	})

	t.Run("ai-authoring AC21 — the same gate for every tool: 3 passes in a row per scenario in English and in Arabic", func(t *testing.T) {
		gl := aiLines(r.read(t, "data/ai/gate.tsv"))
		if len(gl) == 0 {
			t.Fatal("data/ai/gate.tsv is empty")
		}
		if cols := strings.Split(gl[0], "\t"); strings.Join(sortedCopy(cols), " ") != "attempts locale passes_in_row scenario tool verdict" {
			t.Errorf("gate.tsv columns %v, want tool scenario locale attempts passes_in_row verdict (T09 step 6)", cols)
		}
		scen := regexp.MustCompile(`(?m)^\|\s*(S\d\d)\s*\|`).FindAllStringSubmatch(r.read(t, "data/SCENARIOS.md"), -1)
		type key struct{ tool, s, loc string }
		got := map[key]bool{}
		pass := map[string]map[string]int{}
		for _, g := range tsv(t, filepath.Join(r.dir, "data", "ai", "gate.tsv")) {
			k := key{g["tool"], g["scenario"], g["locale"]}
			if got[k] {
				t.Errorf("gate.tsv: %v twice", k)
			}
			got[k] = true
			att, ok1 := aiInt(g["attempts"])
			row, ok2 := aiInt(g["passes_in_row"])
			if !ok1 || !ok2 || row > att || att > 6 {
				t.Errorf("gate.tsv %v: attempts %q passes_in_row %q (at most 6 attempts, T09 step 6)", k, g["attempts"], g["passes_in_row"])
			}
			switch g["verdict"] {
			case "PASS":
				if row < 3 {
					t.Errorf("gate.tsv %v: PASS with %d passes in a row, the bar is 3", k, row)
				}
				if pass[k.tool] == nil {
					pass[k.tool] = map[string]int{}
				}
				pass[k.tool][k.loc]++
			case "FAIL", "INFRA":
				if row >= 3 {
					t.Errorf("gate.tsv %v: %s with %d passes in a row", k, g["verdict"], row)
				}
			default:
				t.Errorf("gate.tsv %v: verdict %q", k, g["verdict"])
			}
		}
		for _, tool := range aiTools {
			for _, s := range scen {
				for _, loc := range []string{"en", "ar"} {
					if !got[key{tool, s[1], loc}] {
						t.Errorf("gate.tsv has no row for %s %s %s: every scenario is gated in both languages", tool, s[1], loc)
					}
				}
			}
			if a := r.arms[tool]; a != nil {
				for _, loc := range []string{"en", "ar"} {
					if n, ok := aiInt(a[loc+"_pass"]); !ok || n != pass[tool][loc] {
						t.Errorf("arms.tsv %s %s_pass=%q, gate.tsv has %d PASS", tool, loc, a[loc+"_pass"], pass[tool][loc])
					}
				}
			}
		}
		// The gate's own attempts, when attempts.tsv carries them, give the same counts.
		type run struct{ res []string }
		runs := map[key]*run{}
		for _, a := range tsv(t, filepath.Join(r.dir, "data", "ai", "attempts.tsv")) {
			if a["phase"] != "gate" || a["result"] == "INFRA" {
				continue
			}
			k := key{a["tool"], a["scenario"], a["locale"]}
			if runs[k] == nil {
				runs[k] = &run{}
			}
			runs[k].res = append(runs[k].res, a["result"])
		}
		for _, g := range tsv(t, filepath.Join(r.dir, "data", "ai", "gate.tsv")) {
			rn := runs[key{g["tool"], g["scenario"], g["locale"]}]
			if rn == nil {
				continue
			}
			inRow := 0
			for i := len(rn.res) - 1; i >= 0 && rn.res[i] == "PASS"; i-- {
				inRow++
			}
			if strconv.Itoa(len(rn.res)) != g["attempts"] || strconv.Itoa(inRow) != g["passes_in_row"] {
				t.Errorf("gate.tsv %s %s %s: attempts %s, %s in a row; attempts.tsv gate rows give %d, %d", g["tool"], g["scenario"], g["locale"], g["attempts"], g["passes_in_row"], len(rn.res), inRow)
			}
		}
	})

	t.Run("ai-authoring AC22 — tokens come from the agent's own usage: uncached, cache read and write apart, total defined; runs, turns, tool calls", func(t *testing.T) {
		report := aiNoCommas(r.read(t, r.meta.Report))
		for _, tool := range aiTools {
			a := r.arms[tool]
			if a == nil {
				t.Errorf("arms.tsv has no %s row", tool)
				continue
			}
			n := map[string]int{}
			for _, c := range []string{"agent_runs", "turns", "tool_calls", "mcp_calls", "input_tokens", "output_tokens", "cache_read_tokens", "cache_write_tokens", "tokens_uncached", "tokens_cache", "tokens_total"} {
				v, ok := aiInt(a[c])
				if !ok {
					t.Errorf("arms.tsv %s %s=%q is not a whole number", tool, c, a[c])
				}
				n[c] = v
			}
			if n["tokens_uncached"] != n["input_tokens"]+n["output_tokens"] || n["tokens_cache"] != n["cache_read_tokens"]+n["cache_write_tokens"] || n["tokens_total"] != n["tokens_uncached"]+n["tokens_cache"] {
				t.Errorf("arms.tsv %s: uncached %d ≠ in %d + out %d, or cache %d ≠ read %d + write %d, or total %d ≠ their sum", tool, n["tokens_uncached"], n["input_tokens"], n["output_tokens"], n["tokens_cache"], n["cache_read_tokens"], n["cache_write_tokens"], n["tokens_total"])
			}
			if n["mcp_calls"] > n["tool_calls"] || n["turns"] == 0 || n["tokens_uncached"] == 0 {
				t.Errorf("arms.tsv %s: turns %d, tool calls %d, MCP calls %d, uncached tokens %d", tool, n["turns"], n["tool_calls"], n["mcp_calls"], n["tokens_uncached"])
			}
			var res struct {
				Usage struct {
					In     int `json:"input_tokens"`
					Out    int `json:"output_tokens"`
					CRead  int `json:"cache_read_input_tokens"`
					CWrite int `json:"cache_creation_input_tokens"`
				} `json:"usage"`
				Turns int    `json:"num_turns"`
				Type  string `json:"type"`
			}
			if err := json.Unmarshal([]byte(r.read(t, "data/ai/usage/"+tool+".result.json")), &res); err != nil {
				t.Errorf("usage/%s.result.json: %v", tool, err)
				continue
			}
			if res.Type != "result" {
				t.Errorf("usage/%s.result.json is a %q event, want the agent's result event", tool, res.Type)
			}
			if res.Usage.In != n["input_tokens"] || res.Usage.Out != n["output_tokens"] || res.Usage.CRead != n["cache_read_tokens"] || res.Usage.CWrite != n["cache_write_tokens"] || res.Turns != n["turns"] {
				t.Errorf("arms.tsv %s in/out/cache read/cache write/turns = %d/%d/%d/%d/%d, the agent's result event says %d/%d/%d/%d/%d", tool, n["input_tokens"], n["output_tokens"], n["cache_read_tokens"], n["cache_write_tokens"], n["turns"], res.Usage.In, res.Usage.Out, res.Usage.CRead, res.Usage.CWrite, res.Turns)
			}
			for _, c := range []string{"tokens_uncached", "tokens_cache", "tokens_total"} {
				if !aiHasNumber(report, a[c]) {
					t.Errorf("%s does not show %s %s = %s (SPEC AC22: uncached and cache apart, plus the total)", r.meta.Report, tool, c, a[c])
				}
			}
		}
		if !strings.Contains(strings.ToLower(report), "cache") {
			t.Errorf("%s does not define the cache tokens", r.meta.Report)
		}
		// The generated table repeats arms.tsv exactly.
		var found bool
		for _, tb := range parseTables(r.read(t, "data/ai/07-ai-authoring.md")) {
			if strings.Join(tb.cols, " ") != strings.Join(aiArmsHeader, " ") {
				continue
			}
			found = true
			for _, row := range tb.rows {
				a := r.arms[row[0]]
				for i, c := range aiArmsHeader {
					if a == nil || i >= len(row) || strings.Trim(row[i], "` ") != a[c] {
						t.Errorf("07-ai-authoring.md %s %s = %q, arms.tsv %q", row[0], c, row[min(i, len(row)-1)], a[c])
						break
					}
				}
			}
		}
		if !found {
			t.Error("data/ai/07-ai-authoring.md has no table with arms.tsv's columns")
		}
	})

	t.Run("ai-authoring AC23 — wall time, test runs, failed runs and fix iterations match the harness logs; caps equal", func(t *testing.T) {
		attempts := tsv(t, filepath.Join(r.dir, "data", "ai", "attempts.tsv"))
		for _, tool := range aiTools {
			a := r.arms[tool]
			if a == nil {
				continue
			}
			st, ok1 := aiTime(a["started_at"])
			en, ok2 := aiTime(a["ended_at"])
			wall, ok3 := aiNum(a["wall_min"])
			if !ok1 || !ok2 || !ok3 || !en.After(st) {
				t.Errorf("arms.tsv %s: started %q ended %q wall %q", tool, a["started_at"], a["ended_at"], a["wall_min"])
				continue
			}
			if d := en.Sub(st).Minutes(); math.Abs(d-wall) > 0.1 {
				t.Errorf("arms.tsv %s wall_min %.1f, started→ended is %.2f min", tool, wall, d)
			}
			switch a["end_reason"] {
			case "done", "cap_turns":
			case "cap_time":
				if wall < aiWallCapMin-0.5 {
					t.Errorf("arms.tsv %s ended on the time cap after %.1f min (cap %.0f)", tool, wall, aiWallCapMin)
				}
			default:
				t.Errorf("arms.tsv %s end_reason %q, want done, cap_time or cap_turns", tool, a["end_reason"])
			}
			if wall > aiWallCapMin+5 {
				t.Errorf("arms.tsv %s ran %.1f min, past the shared %.0f-minute cap", tool, wall, aiWallCapMin)
			}
			if n, _ := aiInt(a["turns"]); n > aiTurnCap {
				t.Errorf("arms.tsv %s took %d turns, past the shared cap of %d", tool, n, aiTurnCap)
			}
			// Recount the authoring attempts (T11 step 3).
			type sl struct{ s, loc string }
			var rows []map[string]string
			for _, x := range attempts {
				if x["tool"] != tool || x["phase"] != "author" {
					continue
				}
				if tm, ok := aiTime(x["started_at"]); !ok || tm.Before(st) || tm.After(en) {
					continue
				}
				rows = append(rows, x)
			}
			sort.SliceStable(rows, func(i, j int) bool { return rows[i]["started_at"] < rows[j]["started_at"] })
			cnt := map[string]int{}
			fix := 0
			last := map[sl]map[string]string{}
			first := map[string]string{}
			for _, x := range rows {
				cnt[x["result"]]++
				k := sl{x["scenario"], x["locale"]}
				if x["result"] != "INFRA" {
					if p := last[k]; p != nil && p["result"] == "FAIL" && p["tests_sha256"] != x["tests_sha256"] {
						fix++
					}
					last[k] = x
					if x["locale"] == "en" {
						if _, ok := first[x["scenario"]]; !ok {
							first[x["scenario"]] = x["result"]
						}
					}
				}
			}
			fp := 0
			for _, res := range first {
				if res == "PASS" {
					fp++
				}
			}
			// QA-TODO(hand-off): "followed by a row with a different tests_sha256" is read as the next non-INFRA attempt of
			// the same scenario and language; if report_ai.py reads it otherwise, settle it with the lead (test or code).
			want := map[string]int{"attempts": cnt["PASS"] + cnt["FAIL"], "infra_attempts": cnt["INFRA"], "failed_attempts": cnt["FAIL"], "fix_iterations": fix, "first_pass": fp}
			for _, c := range []string{"attempts", "infra_attempts", "failed_attempts", "fix_iterations", "first_pass"} {
				if v, ok := aiInt(a[c]); !ok || v != want[c] {
					t.Errorf("arms.tsv %s %s=%q, attempts.tsv (phase author, inside the arm's time) gives %d", tool, c, a[c], want[c])
				}
			}
			if len(rows) == 0 {
				t.Errorf("attempts.tsv has no authoring attempt of %s: tests run only through try.sh", tool)
			}
		}
	})

	t.Run("ai-authoring AC24 — ease and clarity: first-pass, gate passes, itemized workarounds, suite size, one unedited sample per tool", func(t *testing.T) {
		report := r.read(t, r.meta.Report)
		wl := aiLines(r.read(t, "data/ai/workarounds.tsv"))
		if len(wl) == 0 || wl[0] != "tool\tscenario\tkind\twhere\tnote" {
			t.Errorf("workarounds.tsv header %q, want tool, scenario, kind, where, note (T11 step 6)", strings.Join(wl[:min(1, len(wl))], ""))
		}
		per := map[string]int{}
		reWhere := regexp.MustCompile(`^(.+):(\d+)$`)
		for _, w := range tsv(t, filepath.Join(r.dir, "data", "ai", "workarounds.tsv")) {
			per[w["tool"]]++
			if r.arms[w["tool"]] == nil || !aiWorkaroundKinds[w["kind"]] || !regexp.MustCompile(`^S\d\d$`).MatchString(w["scenario"]) {
				t.Errorf("workarounds.tsv row %v: want a measured tool, a scenario S01–S08 and a kind of %v", w, sortedKeys(aiWorkaroundKinds))
			}
			if m := reWhere.FindStringSubmatch(w["where"]); m != nil {
				f := strings.TrimPrefix(m[1], "tests/")
				rel := "data/ai/tests/" + w["tool"] + "/" + f
				if !r.exists(rel) {
					t.Errorf("workarounds.tsv %s %s: %s is not in the committed suite", w["tool"], w["scenario"], w["where"])
				} else if ln, _ := strconv.Atoi(m[2]); ln < 1 || ln > len(aiLines(r.read(t, rel))) {
					t.Errorf("workarounds.tsv %s %s: line %d is outside %s", w["tool"], w["scenario"], ln, rel)
				}
			} else if w["kind"] != "unfinished" {
				t.Errorf("workarounds.tsv %s %s: where=%q, want file:line", w["tool"], w["scenario"], w["where"])
			}
			if w["where"] != "" && !strings.Contains(report, w["where"]) {
				t.Errorf("%s does not itemize the workaround %s %s at %s (SPEC AC24)", r.meta.Report, w["tool"], w["scenario"], w["where"])
			}
		}
		for _, tool := range aiTools {
			a := r.arms[tool]
			if a == nil {
				continue
			}
			if v, ok := aiInt(a["workarounds"]); !ok || v != per[tool] {
				t.Errorf("arms.tsv %s workarounds=%q, workarounds.tsv has %d rows", tool, a["workarounds"], per[tool])
			}
			sc, _ := aiInt(a["scenarios"])
			for _, c := range []string{"first_pass", "en_pass", "ar_pass"} {
				if v, ok := aiInt(a[c]); !ok || v > sc {
					t.Errorf("arms.tsv %s %s=%q of %d scenarios", tool, c, a[c], sc)
				}
			}
			// Suite size, recounted from the committed suite (T11 step 5).
			files, helpers, lines, code := 0, 0, 0, 0
			for _, f := range r.files(t, "data/ai/tests/"+tool) {
				s := r.read(t, "data/ai/tests/"+tool+"/"+f)
				if aiTestFile[tool].MatchString(f) {
					files++
				} else {
					helpers++
				}
				lines += len(aiLines(s))
				code += aiCodeLines(f, s)
			}
			for c, v := range map[string]int{"files": files, "helper_files": helpers, "lines": lines, "code_lines": code} {
				if got, ok := aiInt(a[c]); !ok || got != v {
					t.Errorf("arms.tsv %s %s=%q, the committed suite data/ai/tests/%s gives %d", tool, c, a[c], tool, v)
				}
			}
			if files == 0 {
				t.Errorf("data/ai/tests/%s has no test file", tool)
			}
			// The sample: the same scenario for every tool, byte for byte as in the suite.
			sm := r.files(t, "data/ai/sample/"+tool)
			named := false
			for _, f := range sm {
				b := r.read(t, "data/ai/sample/"+tool+"/"+f)
				if strings.Contains(strings.ToLower(f), strings.ToLower(r.meta.Sample)) {
					named = true
				}
				same := false
				for _, g := range r.files(t, "data/ai/tests/"+tool) {
					if filepath.Base(g) == filepath.Base(f) && r.read(t, "data/ai/tests/"+tool+"/"+g) == b {
						same = true
					}
				}
				if !same {
					t.Errorf("sample/%s/%s is not a file of the committed suite, unedited (SPEC AC24)", tool, f)
				}
			}
			if !named {
				t.Errorf("sample/%s has no file of scenario %s (files %v)", tool, r.meta.Sample, sm)
			}
		}
		if !regexp.MustCompile(`^S\d\d$`).MatchString(r.meta.Sample) || !strings.Contains(r.read(t, "data/SCENARIOS.md"), "| "+r.meta.Sample+" |") {
			t.Errorf("round.json sample %q is not a scenario of data/SCENARIOS.md", r.meta.Sample)
		}
	})

	t.Run("ai-authoring AC25 — Fahis emulators only, never Pixel_8; no excluded tool or maker named", func(t *testing.T) {
		profile := r.read(t, "data/profile.json")
		if !regexp.MustCompile(`emulator-558[024]|"fahis-[a-z0-9-]+"`).MatchString(profile) {
			t.Error("data/profile.json names no Fahis emulator (emulator-5580/5582/5584 or a fahis-* AVD)")
		}
		rePixel := regexp.MustCompile(`(?i)pixel[_ ]?8|emulator-5554`)
		reNever := regexp.MustCompile(`(?i)\b(never|not|no)\b`)
		_ = filepath.WalkDir(r.dir, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil || bytes.IndexByte(b, 0) >= 0 {
				return nil
			}
			rel, _ := filepath.Rel(r.dir, p)
			for i, l := range strings.Split(string(b), "\n") {
				if rePixel.MatchString(l) && !reNever.MatchString(l) {
					t.Errorf("%s:%d uses Pixel_8 / emulator-5554: %.120s", rel, i+1, l)
				}
			}
			if hits := excludedNames(verbatimAgentCode(filepath.ToSlash(rel), string(b))); len(hits) > 0 {
				t.Errorf("%s names an excluded tool or maker (near: %v)", rel, hits)
			}
			return nil
		})
	})

	if !r.inDocs {
		t.Log("QA_AI_ROUND is outside docs/benchmark/rounds: the page checks (AC26, AC27) are skipped")
		return
	}
	ps := pages(t, root)
	copies := map[string]map[string]string{"en": srCopy(t, root, "en"), "ar": srCopy(t, root, "ar")}

	// The pages AC26 and AC27 read: the v2 results pages (the round's full view, PLAN B6) and the v1 backup pages.
	var resPages []page
	for _, l := range []string{"en", "ar"} {
		f := v2Files["results"][l]
		resPages = append(resPages, page{f, l, readFile(t, root, f)})
	}

	t.Run("ai-authoring AC26 — the round shows all five arms: ten charts, the full table, the side-by-side sample, agent, model, versions, MCP and links (v2 results; v1 backup through its panel and switch)", func(t *testing.T) {
		// The page shows the tools in round.json's order (T16 step 4: r.Tools order).
		var pageOrder []string
		for _, tl := range r.meta.Tools {
			pageOrder = append(pageOrder, tl.ID)
		}
		// The fifth arm's label is copy (EN "Fahis + source code", AR "Fahis + الشيفرة المصدرية", PLAN B7).
		srcLabel := map[string]string{"en": "Fahis + source code", "ar": "Fahis + الشيفرة المصدرية"}
		for l, want := range srcLabel {
			if got := srPlain(copies[l][aiSrcLabelKey]); got != want {
				t.Errorf("copy.%s.json %s=%q, want %q (SPEC Amendment 1: labelled plainly)", l, aiSrcLabelKey, got, want)
			}
		}
		// srcBar checks the fahis-src bar of a chart: labelled from copy, never the brand bar.
		srcBar := func(name, lang, ch, barTag, labelClass string) {
			for _, b := range srByClass(ch, barTag, "bar") {
				if !strings.Contains(b, `data-metric="ai.`+aiSrcArm+`.`) && openTagAttrs(b)["data-tool"] != aiSrcArm {
					continue
				}
				if srHasClass(b, "bar-fahis") {
					t.Errorf("%s: the fahis-src bar has the bar-fahis highlight (PLAN B7: only black-box Fahis is the brand bar)", name)
				}
				if lb := srByClass(b, "span", labelClass); len(lb) != 1 || text(lb[0]) != srcLabel[lang] {
					t.Errorf("%s: the fahis-src bar is labelled %q, want %q", name, text(strings.Join(lb, "")), srcLabel[lang])
				}
			}
		}
		chartIn := func(name string, ch string, c struct{ col, better, label, of string }) {
			tools := map[string]bool{}
			for _, m := range metrics(ch) {
				parts := strings.SplitN(m.id, ".", 3)
				if len(parts) != 3 || parts[0] != "ai" || (parts[2] != c.col && parts[2] != c.of) {
					t.Errorf("%s: chart %s shows %s", name, c.col, m.id)
					continue
				}
				if parts[2] == c.col {
					tools[parts[1]] = true
					if a := r.arms[parts[1]]; a != nil && a[c.col] != m.value {
						t.Errorf("%s: chart %s: %s=%s, arms.tsv says %q", name, c.col, m.id, m.value, a[c.col])
					}
				}
			}
			if a, b := sortedKeys(tools), sortedCopy(aiTools); strings.Join(a, " ") != strings.Join(b, " ") {
				t.Errorf("%s: chart %s has bars for %v, want all five arms", name, c.col, a)
			}
		}
		tableIn := func(name, lang, pn string) {
			tbls := elements(pn, `<table\b`)
			if len(tbls) != 1 {
				t.Errorf("%s: the authoring panel has %d tables, want 1", name, len(tbls))
				return
			}
			tb := tbls[0]
			head := elements(tb, `<thead\b`)
			reTh := regexp.MustCompile(`<th[\s>]`)
			if len(head) == 0 || len(reTh.FindAllString(head[0], -1)) != 2+len(aiTableCols) {
				t.Errorf("%s: the authoring table head has %d columns, want %d", name, len(reTh.FindAllString(strings.Join(head, ""), -1)), 2+len(aiTableCols))
			}
			var rowTools []string
			for _, tr := range elements(tb, `<tr\b[^>]*data-tool=`) {
				tool := openTagAttrs(tr)["data-tool"]
				rowTools = append(rowTools, tool)
				a := r.arms[tool]
				if a == nil {
					continue
				}
				if !strings.Contains(text(tr), a["mcp"]) && !(a["mcp"] == "none" && strings.TrimSpace(text(tr)) != "") {
					t.Errorf("%s: table row %s does not show its MCP %q", name, tool, a["mcp"])
				}
				if tool == aiSrcArm {
					if th := elements(tr, `<th\b`); len(th) == 0 || text(th[0]) != srcLabel[lang] {
						t.Errorf("%s: the fahis-src table row is labelled %q, want %q", name, text(strings.Join(th[:min(1, len(th))], "")), srcLabel[lang])
					}
				}
				ids := map[string]bool{}
				for _, m := range metrics(tr) {
					ids[strings.TrimPrefix(m.id, "ai."+tool+".")] = true
				}
				for _, c := range aiTableCols {
					if !ids[c] {
						t.Errorf("%s: table row %s has no ai.%s.%s", name, tool, tool, c)
					}
				}
			}
			if strings.Join(rowTools, " ") != strings.Join(pageOrder, " ") {
				t.Errorf("%s: table rows %v, want round.json's order %v", name, rowTools, pageOrder)
			}
		}

		// v2 results page (EN, AR): the full, static view.
		for _, p := range resPages {
			cp := copies[p.lang]
			if strings.Contains(withoutLD(p.src), "<script") || regexp.MustCompile(`<[a-z][^>]*\shidden[\s>=]`).MatchString(p.src) {
				t.Errorf("%s: the v2 results page has a script or a hidden element (PLAN B6: static, no JS)", p.name)
			}
			art := element(p.src, "round-"+r.id)
			if art == "" {
				t.Errorf("%s: no article#round-%s", p.name, r.id)
				continue
			}
			// Setup line: agent name, version and model as ai.agent.* data.
			setup := srByClass(art, "p", "ai-setup")
			if len(setup) != 1 {
				t.Errorf("%s: %d p.ai-setup, want 1", p.name, len(setup))
			} else {
				got := map[string]string{}
				for _, m := range metrics(setup[0]) {
					got[m.id] = m.value
				}
				for id, want := range map[string]string{"ai.agent.name": r.meta.Agent.Name, "ai.agent.version": r.meta.Agent.Version, "ai.agent.model": r.meta.Agent.Model} {
					if got[id] != want {
						t.Errorf("%s: p.ai-setup %s=%q, round.json says %q", p.name, id, got[id], want)
					}
				}
			}
			// Tool versions as ai.tool.<id>.version; no round.* id inside an authoring round.
			vers := map[string]string{}
			for _, m := range metrics(art) {
				if strings.HasPrefix(m.id, "ai.tool.") && strings.HasSuffix(m.id, ".version") {
					vers[strings.TrimSuffix(strings.TrimPrefix(m.id, "ai.tool."), ".version")] = m.value
				}
				if strings.HasPrefix(m.id, "round.") {
					t.Errorf("%s: the authoring round shows %s (its metrics are ai.* only)", p.name, m.id)
				}
			}
			for _, tl := range r.meta.Tools {
				if tl.Version != "" && vers[tl.ID] != tl.Version {
					t.Errorf("%s: ai.tool.%s.version=%q, round.json says %q", p.name, tl.ID, vers[tl.ID], tl.Version)
				}
			}
			if v, ok := vers[aiSrcArm]; ok {
				t.Errorf("%s: the versions line shows ai.tool.fahis-src.version=%q; fahis-src repeats no version (PLAN B7)", p.name, v)
			}
			if !strings.Contains(art, "/docs/benchmark/rounds/"+r.id+"/"+r.meta.Report) {
				t.Errorf("%s: the round does not link its %s", p.name, r.meta.Report)
			}
			panels := srByClass(art, "section", "panel")
			if len(panels) != 1 || openTagAttrs(panels[0])["id"] != "r-"+r.id+"-authoring" {
				t.Errorf("%s: %d result panels, want exactly one, id r-%s-authoring", p.name, len(panels), r.id)
				continue
			}
			pn := panels[0]
			if strings.Contains(pn, "metric-switch") || strings.Contains(pn, `role="tab"`) {
				t.Errorf("%s: the v2 authoring panel has a metric switch or tabs (PLAN B6: static charts)", p.name)
			}
			if cap := srByClass(pn, "p", "caption"); len(cap) == 0 || text(cap[0]) != srPlain(cp["ai.caption"]) {
				t.Errorf("%s: the authoring panel caption is not ai.caption", p.name)
			}
			// Ten static charts in order, captions ai.m.*, five bars each, values = arms.tsv.
			charts := srByClass(pn, "figure", "chart")
			if len(charts) != len(aiCharts) {
				t.Errorf("%s: %d authoring charts, want %d", p.name, len(charts), len(aiCharts))
			}
			for i, c := range aiCharts {
				if i >= len(charts) {
					break
				}
				fc := srByClass(charts[i], "figcaption", "chart-title")
				if len(fc) != 1 || text(fc[0]) != srPlain(cp[c.label]) {
					t.Errorf("%s: chart %d caption %q, want %s %q", p.name, i+1, text(strings.Join(fc, "")), c.label, srPlain(cp[c.label]))
				}
				if n := len(srByClass(charts[i], "li", "bar")); n != len(aiTools) {
					t.Errorf("%s: chart %s has %d bars, want %d", p.name, c.col, n, len(aiTools))
				}
				chartIn(p.name, charts[i], c)
				srcBar(p.name+" chart "+c.col, p.lang, charts[i], "li", "bar-name")
			}
			if len(charts) > 0 && !strings.Contains(text(charts[0]), srPlain(cp["chart.note.ai_tokens"])) {
				t.Errorf("%s: the all-tokens chart lacks its note chart.note.ai_tokens", p.name)
			}
			// The 14-column table inside details.tables.
			dt := srByClass(pn, "details", "tables")
			if len(dt) != 1 {
				t.Errorf("%s: %d details.tables in the authoring panel, want 1", p.name, len(dt))
			} else {
				tableIn(p.name, p.lang, dt[0])
			}
			// The static sample viewer: five open details in round.json's order, the code exactly as committed, a link each.
			smp := srByClass(art, "section", "ai-sample")
			if len(smp) != 1 {
				t.Errorf("%s: %d section.ai-sample, want 1", p.name, len(smp))
				continue
			}
			s := smp[0]
			if !strings.Contains(text(s), r.meta.Sample) {
				t.Errorf("%s: the sample heading does not name scenario %s", p.name, r.meta.Sample)
			}
			dets := srByClass(s, "details", "sample-tool")
			var detTools []string
			for _, d := range dets {
				a := openTagAttrs(d)
				detTools = append(detTools, a["data-tool"])
				if _, open := a["open"]; !open && !regexp.MustCompile(`^<details\b[^>]*\sopen[\s>]`).MatchString(d) {
					t.Errorf("%s: details.sample-tool %s is not open (PLAN B6: all shown)", p.name, a["data-tool"])
				}
				if a["data-tool"] == aiSrcArm {
					if sm := elements(d, `<summary\b`); len(sm) == 0 || text(sm[0]) != srcLabel[p.lang] {
						t.Errorf("%s: the fahis-src sample is titled %q, want %q", p.name, text(strings.Join(sm[:min(1, len(sm))], "")), srcLabel[p.lang])
					}
				}
			}
			if strings.Join(detTools, " ") != strings.Join(pageOrder, " ") {
				t.Errorf("%s: sample tools %v, want round.json's order %v", p.name, detTools, pageOrder)
			}
			for i, tool := range pageOrder {
				if i >= len(dets) {
					break
				}
				d := dets[i]
				pres := srByClass(d, "pre", "sample")
				names := srByClass(d, "code", "sample-file")
				fs := r.files(t, "data/ai/sample/"+tool)
				if len(pres) != len(fs) || len(names) != len(fs) {
					t.Errorf("%s: sample %s shows %d code blocks and %d file names for %d files", p.name, tool, len(pres), len(names), len(fs))
				}
				for j, pre := range pres {
					if openTagAttrs(pre)["dir"] != "ltr" {
						t.Errorf("%s: sample %s pre %d is not dir=ltr", p.name, tool, j+1)
					}
					if j >= len(fs) {
						continue
					}
					if j < len(names) && text(names[j]) != fs[j] {
						t.Errorf("%s: sample %s file name %q, want %q", p.name, tool, text(names[j]), fs[j])
					}
					code := elements(pre, `<code\b`)
					if len(code) != 1 {
						t.Errorf("%s: sample %s pre %d holds %d code elements, want 1", p.name, tool, j+1, len(code))
						continue
					}
					inner := code[0][strings.Index(code[0], ">")+1 : strings.LastIndex(code[0], "</code>")]
					// Since 2026-12-13-fahis-benchmark-growth-review T08 each Arabic run is wrapped in <span lang="ar">
					// (WCAG 3.1.2); the text without those tags must still be the unedited file.
					inner = strings.ReplaceAll(strings.ReplaceAll(inner, `<span lang="ar">`, ""), "</span>", "")
					if got, want := strings.TrimRight(html.UnescapeString(inner), "\n"), strings.TrimRight(r.read(t, "data/ai/sample/"+tool+"/"+fs[j]), "\n"); got != want {
						t.Errorf("%s: sample %s %s differs from the committed file (SPEC AC24: unedited)", p.name, tool, fs[j])
					}
				}
				if !strings.Contains(d, "/docs/benchmark/rounds/"+r.id+"/data/ai/tests/"+tool) {
					t.Errorf("%s: sample %s does not link the full suite data/ai/tests/%s", p.name, tool, tool)
				}
			}
		}

		// v1 backup (/v1/, EN, AR): the round through the existing panel and metric switch, no sample viewer.
		for _, p := range ps {
			cp := copies[p.lang]
			art := element(p.src, "round-"+r.id)
			if art == "" {
				t.Errorf("%s: no article#round-%s", p.name, r.id)
				continue
			}
			if strings.Contains(art, "ai-sample") || strings.Contains(art, "sample-tool") {
				t.Errorf("%s: the v1 backup has a sample viewer (PLAN B6: v1 gets no new markup)", p.name)
			}
			panels := elements(art, `<section\b[^>]*role="tabpanel"`)
			if len(panels) != 1 || openTagAttrs(panels[0])["data-panel"] != "authoring" {
				t.Errorf("%s: %d result panels, want exactly one, data-panel=authoring (T15)", p.name, len(panels))
				continue
			}
			pn := panels[0]
			charts := srByClass(pn, "div", "chart")
			var series []string
			for _, ch := range charts {
				series = append(series, openTagAttrs(ch)["data-series"])
			}
			var want []string
			for _, c := range aiCharts {
				want = append(want, c.col)
			}
			// QA-TODO(hand-off): data-series is assumed to be the arms.tsv column (T15 names the charts by column).
			if strings.Join(series, " ") != strings.Join(want, " ") {
				t.Errorf("%s: authoring charts %v, want %v (T15 step 3)", p.name, series, want)
			}
			sw := srByClass(pn, "div", "metric-switch")
			var labels []string
			if len(sw) == 1 {
				for _, b := range elements(sw[0], `<button\b`) {
					labels = append(labels, text(b))
				}
			}
			if len(labels) != len(aiCharts) {
				t.Errorf("%s: the authoring metric switch has %d buttons, want %d", p.name, len(labels), len(aiCharts))
			}
			for i, c := range aiCharts {
				if i < len(labels) && labels[i] != srPlain(cp[c.label]) {
					t.Errorf("%s: switch button %d %q, want copy %s %q", p.name, i+1, labels[i], c.label, srPlain(cp[c.label]))
				}
				if i >= len(charts) {
					continue
				}
				if b := openTagAttrs(charts[i])["data-better"]; b != c.better {
					t.Errorf("%s: chart %s data-better=%q, want %s", p.name, c.col, b, c.better)
				}
				chartIn(p.name, charts[i], c)
				srcBar(p.name+" chart "+c.col, p.lang, charts[i], "button", "bar-label")
			}
			tableIn(p.name, p.lang, pn)
		}
	})

	t.Run("ai-authoring AC27 — not-ahead and ahead follow the five-arm data; the method describes the protocol; earlier rounds unaltered", func(t *testing.T) {
		val := func(tool, col string) float64 { v, _ := aiNum(r.arms[tool][col]); return v }
		// Fahis against the other tools (fahis-src is Fahis itself, so it is no rival); fahis-src gets the same reading
		// for its own claims, and its gain over black-box Fahis is logged for the by-hand check (SPEC Amendment 1:
		// "if source access does not help, the page says so").
		trails, leads, srcLeads := map[string]bool{}, map[string]bool{}, map[string]bool{}
		var srcHelps, srcHurts []string
		for _, col := range aiDims {
			lead, srcLead := true, r.arms[aiSrcArm] != nil
			for _, tool := range aiRivals {
				if aiBetter(col, val(tool, col), val("fahis", col)) {
					trails[col] = true
				}
				if !aiBetter(col, val("fahis", col), val(tool, col)) {
					lead = false
				}
				if !aiBetter(col, val(aiSrcArm, col), val(tool, col)) {
					srcLead = false
				}
			}
			leads[col], srcLeads[col] = lead, srcLead
			if r.arms[aiSrcArm] != nil {
				if aiBetter(col, val(aiSrcArm, col), val("fahis", col)) {
					srcHelps = append(srcHelps, col)
				} else if aiBetter(col, val("fahis", col), val(aiSrcArm, col)) {
					srcHurts = append(srcHurts, col)
				}
			}
		}
		t.Logf("from arms.tsv: Fahis trails on %v; leads on %v (by hand: each trailing dimension is named in #limits)", trueKeys(trails), trueKeys(leads))
		t.Logf("from arms.tsv: fahis-src beats black-box Fahis on %v, loses on %v (by hand: the page and REPORT.md say whether the source helped)", srcHelps, srcHurts)
		reAI := regexp.MustCompile(`^ai\.([a-z0-9-]+)\.([a-z_]+)$`)
		for _, p := range ps {
			// Every ai.* number on the page is the data's.
			for _, m := range metrics(p.src) {
				aiValue(t, &r, p.name, reAI, m)
			}
			lim, str := element(p.src, "limits"), element(p.src, "strengths")
			limAI := 0
			for _, m := range metrics(lim) {
				if s := reAI.FindStringSubmatch(m.id); s != nil {
					limAI++
					if leads[s[2]] {
						t.Errorf("%s: #limits cites %s, a dimension where Fahis leads every tool", p.name, m.id)
					}
				}
				if m.id == "authoring.fahis.wall" || m.id == "authoring.maestro.wall" {
					t.Errorf("%s: #limits still quotes the earlier round's authoring time %s; SPEC AC27 updates it from the new round's data", p.name, m.id)
				}
			}
			if len(trails) > 0 && limAI == 0 {
				t.Errorf("%s: Fahis trails on %v but #limits cites no ai.* number", p.name, sortedKeys(trails))
			}
			for _, m := range metrics(str) {
				if s := reAI.FindStringSubmatch(m.id); s != nil && s[1] == "fahis" && !leads[s[2]] && contains(aiDims, s[2]) {
					t.Errorf("%s: #strengths cites %s, but Fahis does not lead every tool on %s", p.name, m.id, s[2])
				}
				if s := reAI.FindStringSubmatch(m.id); s != nil && s[1] == aiSrcArm && !srcLeads[s[2]] && contains(aiDims, s[2]) {
					t.Errorf("%s: #strengths cites %s, but Fahis + source does not lead every other tool on %s", p.name, m.id, s[2])
				}
			}
			// #method documents the protocol.
			mai := element(p.src, "m-ai")
			if mai == "" || !strings.Contains(element(p.src, "method"), `id="m-ai"`) {
				t.Errorf("%s: no #m-ai in #method", p.name)
				continue
			}
			mt := text(mai)
			if p.lang == "en" {
				low := strings.ToLower(mt)
				for _, w := range []string{"same", "model", "cache", "first", "fix", "workaround", "lines", "mcp", "source", "in a row", "fifth"} {
					if !strings.Contains(low, w) {
						t.Errorf("English #m-ai does not say %q (SPEC AC27: protocol, pinned agent and model, token accounting, ease and clarity definitions; Amendment 1: the fifth run)", w)
					}
				}
			} else if !hasArabic(mt) || !strings.Contains(mt, "MCP") || len([]rune(mt)) < len([]rune(text(element(ps[0].src, "m-ai"))))/2 {
				t.Errorf("Arabic #m-ai is missing, not Arabic, or much shorter than the English: %.200s", mt)
			}
		}
		// #m-ai on v1 and on the v2 results page: once, inside #method, linking this round's report and data/ai
		// (PLAN B6); the v2 results page shows the same ai.* numbers as the data and the same #m-ai text as v1.
		for i, p := range append(append([]page{}, ps...), resPages...) {
			if i >= len(ps) {
				for _, m := range metrics(p.src) {
					aiValue(t, &r, p.name, reAI, m)
				}
			}
			if n := strings.Count(p.src, `id="m-ai"`); n != 1 {
				t.Errorf("%s: %d #m-ai, want 1", p.name, n)
				continue
			}
			mai := element(p.src, "m-ai")
			if !strings.Contains(element(p.src, "method"), `id="m-ai"`) {
				t.Errorf("%s: #m-ai is not inside #method", p.name)
			}
			for _, want := range []string{"/docs/benchmark/rounds/" + r.id + "/" + r.meta.Report, "/docs/benchmark/rounds/" + r.id + "/data/ai"} {
				if !strings.Contains(mai, want) {
					t.Errorf("%s: #m-ai does not link %s", p.name, want)
				}
			}
			if i >= len(ps) {
				for _, q := range ps {
					if q.lang == p.lang && text(element(q.src, "m-ai")) != text(mai) {
						t.Errorf("%s: #m-ai text differs from %s's", p.name, q.name)
					}
				}
			}
		}
		// Earlier rounds: every file as it was on Fahis main 3066c0d.
		manifest := readFile(t, root, "tests/qa/benchsite/testdata/past-rounds.sha256")
		listed := map[string]bool{}
		dirs := map[string]bool{}
		for _, l := range strings.Split(manifest, "\n") {
			f := strings.Fields(l)
			if len(f) != 2 || strings.HasPrefix(l, "#") {
				continue
			}
			listed[f[1]] = true
			dirs[strings.Join(strings.Split(f[1], "/")[:4], "/")] = true
			b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f[1])))
			if err != nil {
				t.Errorf("%s is gone (SPEC AC27: earlier rounds unaltered)", f[1])
			} else if aiSHA(withoutHomeFlag(f[1], b)) != f[0] {
				t.Errorf("%s changed (SPEC AC27: earlier rounds unaltered)", f[1])
			}
		}
		for d := range dirs {
			_ = filepath.WalkDir(filepath.Join(root, filepath.FromSlash(d)), func(p string, e os.DirEntry, err error) error {
				if err == nil && !e.IsDir() {
					rel, _ := filepath.Rel(root, p)
					if !listed[filepath.ToSlash(rel)] {
						t.Errorf("%s is new in an earlier round (SPEC AC27: earlier rounds unaltered)", filepath.ToSlash(rel))
					}
				}
				return nil
			})
		}
		if len(dirs) != 2 {
			t.Errorf("the manifest covers %v, want the two earlier rounds", sortedKeys(dirs))
		}
	})
}

func sortedCopy(xs []string) []string {
	out := append([]string(nil), xs...)
	sort.Strings(out)
	return out
}

// TestQAAIAuthoringMethodGate: #m-ai renders only when a measured authoring round exists (PLAN B6). While there is
// none (before T14 publishes it), no generated page has #m-ai; once there is one, ai-authoring AC27 requires it.
func TestQAAIAuthoringMethodGate(t *testing.T) {
	root := repoRoot(t)
	files, _ := filepath.Glob(filepath.Join(root, "docs", "benchmark", "rounds", "*", "round.json"))
	for _, f := range files {
		var m aiRoundJSON
		if b, err := os.ReadFile(f); err == nil && json.Unmarshal(b, &m) == nil && m.Kind == "authoring" && m.Status == "measured" {
			t.Skipf("a measured authoring round exists (%s): ai-authoring AC27 checks #m-ai", filepath.Base(filepath.Dir(f)))
		}
	}
	for _, rel := range generatedPages(t, root) {
		if strings.Contains(readFile(t, root, rel), `id="m-ai"`) {
			t.Errorf("%s has #m-ai, but no measured authoring round exists (PLAN B6)", rel)
		}
	}
}

// aiValue checks one ai.* data element: ai.<arm>.<column> equals arms.tsv; the setup values ai.app.name/version and
// ai.agent.name/version/model equal round.json (they are no arm's column).
func aiValue(t *testing.T, r *aiRound, page string, reAI *regexp.Regexp, m metric) {
	t.Helper()
	s := reAI.FindStringSubmatch(m.id)
	if s == nil {
		return
	}
	if a := r.arms[s[1]]; a != nil {
		if a[s[2]] != m.value {
			t.Errorf("%s: %s=%s, arms.tsv says %q", page, m.id, m.value, a[s[2]])
		}
		return
	}
	want, known := map[string]string{"ai.app.name": r.meta.App.Name, "ai.app.version": r.meta.App.Version}[m.id]
	if r.meta.Agent != nil {
		if w, ok := map[string]string{"ai.agent.name": r.meta.Agent.Name, "ai.agent.version": r.meta.Agent.Version, "ai.agent.model": r.meta.Agent.Model}[m.id]; ok {
			want, known = w, true
		}
	}
	if !known {
		t.Errorf("%s: %s=%s is neither an arm's arms.tsv column nor a setup value of round.json", page, m.id, m.value)
	} else if m.value != want {
		t.Errorf("%s: %s=%s, round.json says %q", page, m.id, m.value, want)
	}
}

// trueKeys lists the keys set to true, sorted.
func trueKeys(m map[string]bool) []string {
	var out []string
	for k, v := range m {
		if v {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// verbatimAgentCode drops, from the agent's unedited output (the authored suites data/ai/tests/, the samples
// data/ai/sample/ and the raw usage data/ai/usage/, which SPEC AC24 keeps unedited), the one Appium API identifier
// AppiumBy.ANDROID_UIAUTOMATOR, which an Appium suite cannot avoid. Any other spelling, and every other file
// (REPORT.md, the pages, the copy), is still checked in full.
func verbatimAgentCode(rel, s string) string {
	if !regexp.MustCompile(`(^|/)data/ai/(tests|sample|usage)/`).MatchString(rel) {
		return s
	}
	return regexp.MustCompile(`(?i)\bandroid_uiautomator\b`).ReplaceAllString(s, "")
}
