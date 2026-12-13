package benchsite

import (
	"encoding/json"
	"html"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const tvRoundID = "2026-12-06-jellyfin-androidtv"

func tvRound(t *testing.T) (Round, *Metrics) {
	t.Helper()
	rounds, err := LoadRounds(filepath.Join(repoRoot(t), "docs", "benchmark", "rounds"))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rounds {
		if r.ID == tvRoundID {
			m, err := LoadMetrics(r)
			if err != nil {
				t.Fatal(err)
			}
			return r, m
		}
	}
	t.Fatalf("round %s not found", tvRoundID)
	return Round{}, nil
}

func tvInt(t *testing.T, m *Metrics, id string) int {
	t.Helper()
	v, err := m.Lookup(id)
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		t.Fatalf("%s = %q is not an integer", id, v)
	}
	return n
}

func tvFloat(t *testing.T, m *Metrics, id string) float64 {
	t.Helper()
	v, err := m.Lookup(id)
	if err != nil {
		t.Fatal(err)
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		t.Fatalf("%s = %q is not a number", id, v)
	}
	return f
}

func TestTVRoundLoads(t *testing.T) {
	r, m := tvRound(t)
	if r.Kind != "tv" {
		t.Fatalf("kind = %q, want tv", r.Kind)
	}
	for id, want := range map[string]string{
		"focus.checks": "20", "breaks.count": "7", "breaks.reps": "3", "methods": "10", "iterations": "10",
		"common.en.scenarios": "9", "common.en.left_out": "S07", "focus.S01.3.id": "S01.3",
	} {
		if got, err := m.Lookup(id); err != nil || got != want {
			t.Errorf("%s = %q (%v), want %q", id, got, err, want)
		}
	}
}

func TestTVPassCountsMatchRuns(t *testing.T) {
	r, m := tvRound(t)
	for _, loc := range []string{"en", "ar"} {
		rows, err := tvLoader{r: r, data: filepath.Join(r.Dir, "data")}.tsv("clean-" + loc + "/runs.tsv")
		if err != nil {
			t.Fatal(err)
		}
		toolCol, resultCol := slices.Index(rows[0], "tool"), slices.Index(rows[0], "result")
		if toolCol < 0 || resultCol < 0 {
			t.Fatalf("clean-%s/runs.tsv: no tool or result column", loc)
		}
		n, pass, fail := map[string]int{}, map[string]int{}, map[string]int{}
		vals := map[string][]float64{}
		for _, row := range rows[1:] {
			n[row[toolCol]]++
			if row[resultCol] == "FAIL" {
				fail[row[toolCol]]++
			}
			if row[resultCol] == "PASS" {
				pass[row[toolCol]]++
				for _, col := range []string{"total_s", "tool_s", "device_cpu_s"} {
					ci := slices.Index(rows[0], col)
					if ci < 0 {
						t.Fatalf("clean-%s/runs.tsv: no %s column", loc, col)
					}
					if f, err := strconv.ParseFloat(row[ci], 64); err == nil {
						vals[row[toolCol]+"|"+col] = append(vals[row[toolCol]+"|"+col], f)
					}
				}
			}
		}
		for _, tool := range r.Tools {
			if got := tvInt(t, m, "clean."+loc+"."+tool.ID+".n"); got != n[tool.ID] {
				t.Errorf("clean.%s.%s.n = %d, runs.tsv has %d rows", loc, tool.ID, got, n[tool.ID])
			}
			if got := tvInt(t, m, "clean."+loc+"."+tool.ID+".pass"); got != pass[tool.ID] {
				t.Errorf("clean.%s.%s.pass = %d, runs.tsv has %d PASS rows", loc, tool.ID, got, pass[tool.ID])
			}
			if got := tvInt(t, m, "clean."+loc+"."+tool.ID+".fail"); got != fail[tool.ID] {
				t.Errorf("clean.%s.%s.fail = %d, runs.tsv has %d FAIL rows", loc, tool.ID, got, fail[tool.ID])
			}
			for _, c := range []struct {
				metric, col string
				tol         float64
			}{{"total_med", "total_s", 0.051}, {"tool_med", "tool_s", 0.051}, {"dev_cpu_s_med", "device_cpu_s", 0.0051}} {
				id := "clean." + loc + "." + tool.ID + "." + c.metric
				v, err := m.Lookup(id)
				if err != nil {
					t.Fatal(err)
				}
				if v == "-" {
					continue
				}
				got, err := strconv.ParseFloat(v, 64)
				if err != nil {
					t.Fatalf("%s = %q is not a number", id, v)
				}
				if want := median(vals[tool.ID+"|"+c.col]); math.Abs(got-want) > c.tol {
					t.Errorf("%s = %v, PASS-only median of %s in clean-%s/runs.tsv is %v", id, got, c.col, loc, want)
				}
			}
		}
	}
}

var bracketRe = regexp.MustCompile(`\((\d+)\)`)

func TestTVFocusCountsMatchCells(t *testing.T) {
	r, m := tvRound(t)
	checks := focusCheckIDs(m, r.Tools)
	if len(checks) != tvInt(t, m, "focus.checks") {
		t.Fatalf("%d checks listed, focus.checks = %d", len(checks), tvInt(t, m, "focus.checks"))
	}
	for _, tool := range r.Tools {
		native, workaround, cannot, loc := 0, 0, 0, 0
		for _, c := range checks {
			v, err := m.Lookup("focus." + c + "." + tool.ID)
			if err != nil {
				t.Fatal(err)
			}
			switch {
			case strings.HasPrefix(v, "native"):
				native++
			case strings.HasPrefix(v, "workaround:"):
				workaround++
			case strings.HasPrefix(v, "cannot"):
				cannot++
			default:
				t.Errorf("focus.%s.%s = %q: not native, workaround: or cannot", c, tool.ID, v)
			}
			if b := bracketRe.FindStringSubmatch(v); b != nil {
				n, _ := strconv.Atoi(b[1])
				loc += n
			}
		}
		for col, want := range map[string]int{"native": native, "workaround": workaround, "cannot": cannot, "loc": loc} {
			if got := tvInt(t, m, "focus."+tool.ID+"."+col); got != want {
				t.Errorf("focus.%s.%s = %d, the cells give %d", tool.ID, col, got, want)
			}
		}
	}
}

func TestTVBreakCountsMatchMatrix(t *testing.T) {
	r, m := tvRound(t)
	brks := breakIDs(m, r.Tools)
	reps := tvInt(t, m, "breaks.reps")
	for _, tool := range r.Tools {
		count := map[string]int{}
		for _, b := range brks {
			v, err := m.Lookup("breaks." + b + "." + tool.ID)
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range strings.Split(v, ",") {
				count[strings.TrimSpace(w)]++
			}
		}
		for _, w := range []string{"caught", "fail-other", "n/a-resource-bound"} {
			if got := tvInt(t, m, "breaks."+tool.ID+"."+w); got != count[w] {
				t.Errorf("breaks.%s.%s = %d, the matrix has %d", tool.ID, w, got, count[w])
			}
		}
		if got := tvInt(t, m, "breaks."+tool.ID+".runs"); got != len(brks)*reps {
			t.Errorf("breaks.%s.runs = %d, want %d x %d", tool.ID, got, len(brks), reps)
		}
	}
}

func TestTVCopyClaims(t *testing.T) {
	_, m := tvRound(t)
	less := func(a, b string) {
		t.Helper()
		if x, y := tvFloat(t, m, a), tvFloat(t, m, b); !(x < y) {
			t.Errorf("%s = %v is not lower than %s = %v", a, x, b, y)
		}
	}
	for _, loc := range []string{"en", "ar"} {
		for _, other := range []string{"espresso", "appium", "maestro"} {
			less("clean."+loc+".fahis.pass", "clean."+loc+"."+other+".pass")
		}
		for _, pre := range []string{"common." + loc + ".", "clean." + loc + "."} {
			col := "total_med"
			if strings.HasPrefix(pre, "clean.") {
				col = "dev_cpu_s_med"
			}
			less(pre+"espresso."+col, pre+"fahis."+col)
			less(pre+"appium."+col, pre+"fahis."+col)
			less(pre+"fahis."+col, pre+"maestro."+col)
		}
	}
	for _, other := range []string{"espresso", "appium", "maestro"} {
		less("focus."+other+".loc", "focus.fahis.loc")
		less("authoring."+other+".lines", "authoring.fahis.lines")
	}
	less("authoring.fahis.wall", "authoring.appium.wall")
	less("authoring.espresso.wall", "authoring.fahis.wall")
	less("authoring.maestro.wall", "authoring.fahis.wall")
	for _, tool := range []string{"espresso", "fahis", "appium", "maestro"} {
		for _, c := range []string{"false-pass", "false-alarm"} {
			if v, _ := m.Lookup("breaks." + tool + "." + c); v != "0" {
				t.Errorf("breaks.%s.%s = %q, want 0", tool, c, v)
			}
		}
	}
	same := func(a, b string) {
		t.Helper()
		x, err := m.Lookup(a)
		if err != nil {
			t.Fatal(err)
		}
		y, err := m.Lookup(b)
		if err != nil {
			t.Fatal(err)
		}
		if x != y {
			t.Errorf("%s = %q but %s = %q", a, x, b, y)
		}
	}
	same("breaks.espresso.msg_crash", "breaks.reps")
	same("breaks.fahis.msg_crash", "breaks.reps")
	same("common.ar.scenarios", "common.en.scenarios")
	same("common.ar.left_out", "common.en.left_out")
	for _, tool := range []string{"espresso", "appium", "maestro"} {
		same("focusbreaks."+tool+".runs", "focusbreaks.fahis.runs")
	}
	for _, tool := range []string{"appium", "maestro"} {
		if v, _ := m.Lookup("breaks." + tool + ".msg_crash"); v != "0" {
			t.Errorf("breaks.%s.msg_crash = %q, want 0", tool, v)
		}
	}
}

func TestTVRoundSeparate(t *testing.T) {
	_, m := tvRound(t)
	pages := rendered(t)
	allowed := map[string]string{
		"docs/results/index.html": "en", "docs/v1/index.html": "en",
		"docs/ar/results/index.html": "ar", "docs/ar/v1/index.html": "ar",
	}
	open := `<article class="round" id="round-` + tvRoundID + `"`
	dataRe := regexp.MustCompile(`<data value="([^"]*)" data-metric="([^"]*)">`)
	tagRe := regexp.MustCompile(`<[^>]*>`)
	h3Re := regexp.MustCompile(`(?s)<h3>(.*?)</h3>`)
	for name, page := range pages {
		s := string(page)
		lang, ok := allowed[name]
		if !ok {
			if strings.Contains(s, `id="round-`+tvRoundID+`"`) {
				t.Errorf("%s: carries the TV round", name)
			}
			continue
		}
		i := strings.Index(s, open)
		if i < 0 {
			t.Errorf("%s: no TV round article", name)
			continue
		}
		art := s[i:]
		if j := strings.Index(art, "</article>"); j >= 0 {
			art = art[:j]
		}
		for _, d := range dataRe.FindAllStringSubmatch(art, -1) {
			want, err := m.Lookup(d[2])
			if err != nil {
				t.Errorf("%s: %v", name, err)
			} else if html.UnescapeString(d[1]) != want {
				t.Errorf("%s: %s = %q, the TV metrics give %q", name, d[2], d[1], want)
			}
		}
		lim := strings.Index(art, `class="round-limits"`)
		if lim < 0 {
			t.Errorf("%s: no class=\"round-limits\" in the TV article", name)
			continue
		}
		limEnd := lim + strings.Index(art[lim:], "</section>")
		if n := strings.Count(art[lim:limEnd], "<li>"); n != 10 {
			t.Errorf("%s: %d <li> in the limits, want 10", name, n)
		}
		if k := strings.Index(art, `role="tablist"`); k >= 0 && k < lim {
			t.Errorf("%s: limits come after the tablist", name)
		}
		// the limits section is the first <section of the article: no panel comes before it
		if k := strings.Index(art, "<section"); k < 0 || !strings.HasPrefix(art[k:], `<section class="round-limits"`) {
			t.Errorf("%s: a panel section comes before the limits", name)
		}
		h := h3Re.FindStringSubmatch(art)
		if h == nil {
			t.Errorf("%s: no <h3>", name)
			continue
		}
		title := strings.TrimSpace(html.UnescapeString(tagRe.ReplaceAllString(h[1], "")))
		prefix := "Android TV round:"
		if lang == "ar" {
			prefix = "جولة Android TV:"
		}
		if !strings.HasPrefix(title, prefix) {
			t.Errorf("%s: <h3> %q does not start with %q", name, title, prefix)
		}
	}
}

func TestLoadRoundRefusesUnknownKind(t *testing.T) {
	dir := fixtureCopy(t)
	editFile(t, filepath.Join(dir, "fixture-four", "round.json"), func(s string) string {
		return strings.Replace(s, `"status"`, `"kind": "phone", "status"`, 1)
	})
	_, err := LoadRounds(dir)
	wantErr(t, err, `kind "phone" is not`)
}

func TestTVRoundAfterPhoneRounds(t *testing.T) {
	rounds, err := LoadRounds(filepath.Join(repoRoot(t), "docs", "benchmark", "rounds"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"2026-12-04-antennapod", "2026-12-07-antennapod-appium", "2026-12-06-jellyfin-androidtv"}
	var got []string
	for _, r := range rounds {
		if r.Status == "measured" && slices.Contains(want, r.ID) {
			got = append(got, r.ID)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("measured order = %v, want %v", got, want)
	}
}

func tvArticle(s string) string {
	i := strings.Index(s, `<article class="round" id="round-`+tvRoundID+`"`)
	if i < 0 {
		return ""
	}
	art := s[i:]
	if j := strings.Index(art, "</article>"); j >= 0 {
		art = art[:j]
	}
	return art
}

func TestTVTimeHasNoPhoneNote(t *testing.T) {
	root := repoRoot(t)
	pages := rendered(t)
	locs := map[string]string{
		"docs/results/index.html": "en", "docs/v1/index.html": "en",
		"docs/ar/results/index.html": "ar", "docs/ar/v1/index.html": "ar",
	}
	for name, loc := range locs {
		b, err := os.ReadFile(filepath.Join(root, "docs", "benchmark", "copy."+loc+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var copyKeys map[string]string
		if err := json.Unmarshal(b, &copyKeys); err != nil {
			t.Fatal(err)
		}
		note := copyKeys["chart.note.tool_time"]
		if note == "" {
			t.Fatalf("copy.%s.json has no chart.note.tool_time", loc)
		}
		s := string(pages[name])
		tv := tvArticle(s)
		if tv == "" {
			t.Errorf("%s: no TV article", name)
			continue
		}
		if strings.Contains(html.UnescapeString(tv), note) {
			t.Errorf("%s: the TV article carries the phone-only note %q", name, note)
		}
		authoringIDs := map[string]bool{}
		for _, rr := range measuredRounds(t) {
			if rr.r.Kind == "authoring" {
				authoringIDs[rr.r.ID] = true
			}
		}
		phones := 0
		for _, part := range strings.Split(s, `<article class="round" id="round-`)[1:] {
			if strings.HasPrefix(part, tvRoundID) {
				continue
			}
			art := part
			if j := strings.Index(art, "</article>"); j >= 0 {
				art = art[:j]
			}
			if authoringIDs[strings.SplitN(part, `"`, 2)[0]] {
				continue // the authoring article is neither a phone nor a TV article
			}
			phones++
			if !strings.Contains(html.UnescapeString(art), note) {
				t.Errorf("%s: a phone article lost the note %q", name, note)
			}
		}
		if phones == 0 {
			t.Errorf("%s: no phone article found", name)
		}
	}
}

func TestTVLoaderRefusesMismatch(t *testing.T) {
	r, _ := tvRound(t)
	copyRound := func() Round {
		dst := filepath.Join(t.TempDir(), "round")
		if err := os.CopyFS(dst, os.DirFS(r.Dir)); err != nil {
			t.Fatal(err)
		}
		c := r
		c.Dir = dst
		return c
	}

	c := copyRound()
	editFile(t, filepath.Join(c.Dir, "data", "clean-ar", "runs.tsv"), func(s string) string {
		lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
		hdr := strings.Split(lines[0], "\t")
		ti := slices.Index(hdr, "test")
		row := strings.Split(lines[1], "\t")
		row[ti] = "S99"
		return s + strings.Join(row, "\t") + "\n"
	})
	_, err := LoadMetrics(c)
	wantErr(t, err, "clean-ar")

	c = copyRound()
	editFile(t, filepath.Join(c.Dir, "data", "report", "05-breaks.md"), func(s string) string {
		i := strings.Index(s, "## Focus breaks only")
		if i < 0 {
			t.Fatal("no focus table")
		}
		return s[:i] + strings.Replace(s[i:], "| Appium | 9 |", "| Appium | 8 |", 1)
	})
	_, err = LoadMetrics(c)
	wantErr(t, err, "focusbreaks.")
}
