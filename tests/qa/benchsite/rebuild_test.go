package benchsite_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// The rebuild tests copy the site's inputs into a temporary module, change the data, and run the repo's own generator
// and checks there (built from this checkout), the way a contributor would after editing the data.

// sandbox is a temporary module holding go.mod, CHANGELOG.en.md, docs/ and internal/benchsite/testdata, with the generator and the
// benchsite test binary built from the real checkout.
type sandbox struct {
	dir, gen, check string
}

func newSandbox(t *testing.T) sandbox {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go toolchain: the rebuild tests build the generator")
	}
	root := repoRoot(t)
	bin := t.TempDir()
	// Windows runs a built binary only with its .exe name (exec.Command finds no extension-less file there).
	exe := ""
	if runtime.GOOS == "windows" {
		exe = ".exe"
	}
	sb := sandbox{dir: t.TempDir(), gen: filepath.Join(bin, "gen"+exe), check: filepath.Join(bin, "benchsite.test"+exe)}
	run(t, root, "go", "build", "-o", sb.gen, "./internal/benchsite/gen")
	run(t, root, "go", "test", "-c", "-o", sb.check, "./internal/benchsite")
	copyFile(t, filepath.Join(root, "go.mod"), filepath.Join(sb.dir, "go.mod"))
	// The generator reads the current release from CHANGELOG.en.md (2026-12-13-fahis-benchmark-growth-review, PLAN D2).
	copyFile(t, filepath.Join(root, "CHANGELOG.en.md"), filepath.Join(sb.dir, "CHANGELOG.en.md"))
	copyTree(t, filepath.Join(root, "docs"), filepath.Join(sb.dir, "docs"))
	copyTree(t, filepath.Join(root, "internal", "benchsite", "testdata"), filepath.Join(sb.dir, "internal", "benchsite", "testdata"))
	return sb
}

// regenerate runs the generator in the sandbox.
func (sb sandbox) regenerate(t *testing.T) {
	t.Helper()
	run(t, sb.dir, sb.gen)
}

// runChecks runs the repo's benchsite tests against the sandbox; it returns their output and whether they passed.
func (sb sandbox) runChecks(t *testing.T) (string, bool) {
	t.Helper()
	cmd := exec.Command(sb.check, "-test.count=1")
	cmd.Dir = filepath.Join(sb.dir, "internal", "benchsite")
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}

func (sb sandbox) read(t *testing.T, rel string) string {
	t.Helper()
	return readFile(t, sb.dir, rel)
}

func TestQABenchsiteRebuild(t *testing.T) {
	t.Run("benchsite AC3 — a changed data value changes the page, and the check fails until regenerated", func(t *testing.T) {
		sb := newSandbox(t)
		if out, ok := sb.runChecks(t); !ok {
			t.Fatalf("the repo's benchsite checks fail on an unchanged copy (harness or product problem):\n%s", tail(out))
		}
		rel := "docs/benchmark/rounds/" + headlineRound + "/data/report/03-clean-en.md"
		md := sb.read(t, rel)
		old, ok := cell(parseTables(md), "Overall per tool, raw", "tool", "fahis", "total_med")
		if !ok {
			t.Fatalf("%s: no fahis total_med cell", rel)
		}
		v, err := strconv.ParseFloat(old, 64)
		if err != nil {
			t.Fatalf("fahis total_med %q is not a number", old)
		}
		changed := strconv.FormatFloat(v+0.1, 'f', 1, 64)
		md = replaceCell(t, md, "Overall per tool, raw", "fahis", "total_med", changed)
		writeFile(t, filepath.Join(sb.dir, filepath.FromSlash(rel)), md)

		if out, ok := sb.runChecks(t); ok {
			t.Errorf("the repo's checks pass after the data changed and the pages were not regenerated:\n%s", tail(out))
		}
		sb.regenerate(t)
		for _, pg := range []string{v1EN, v1AR} {
			n := 0
			// The headline round's article only: other rounds (the 2026-12-06 TV round) have their own
			// clean.en.fahis.total_med from their own data.
			src := sb.read(t, pg)
			arts := elements(src, `<article\b[^>]*id="round-`+headlineRound+`"`)
			if len(arts) != 1 {
				t.Errorf("%s: %d articles for the headline round %s, want 1", pg, len(arts), headlineRound)
				continue
			}
			for _, m := range metrics(arts[0]) {
				if m.id == "clean.en.fahis.total_med" {
					n++
					if m.value != changed {
						t.Errorf("%s: after regenerating, clean.en.fahis.total_med shows %q, want the new data value %q", pg, m.value, changed)
					}
				}
			}
			if n == 0 {
				t.Errorf("%s: clean.en.fahis.total_med is not on the page", pg)
			}
		}
	})

	t.Run("benchsite AC19 — a second measured round's data joins the page without a redesign", func(t *testing.T) {
		sb := newSandbox(t)
		src := filepath.Join(sb.dir, "docs", "benchmark", "rounds", headlineRound)
		dst := filepath.Join(sb.dir, "docs", "benchmark", "rounds", "next-appium")
		if err := os.RemoveAll(dst); err != nil {
			t.Fatal(err)
		}
		copyTree(t, src, dst)
		// The new round: the 2026-12-04 data with an "appium" tool whose rows copy Maestro's, so tables and raw runs
		// stay consistent with each other.
		_ = filepath.WalkDir(filepath.Join(dst, "data"), func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, rerr := os.ReadFile(path)
			if rerr != nil {
				t.Fatal(rerr)
			}
			s := strings.ReplaceAll(string(b), "\r\n", "\n")
			switch {
			case strings.HasSuffix(path, ".md"):
				s = addToolToTables(s)
			case strings.HasSuffix(path, ".tsv"):
				s = addToolToTSV(s)
			case filepath.Base(path) == "score.txt":
				s = addToolToScore(s)
			}
			writeFile(t, path, s)
			return nil
		})
		var r map[string]any
		if err := json.Unmarshal([]byte(readFile(t, src, "round.json")), &r); err != nil {
			t.Fatal(err)
		}
		r["id"] = "next-appium"
		delete(r, "headline") // exactly one measured round is the headline
		tools, _ := r["tools"].([]any)
		r["tools"] = append(tools, map[string]any{"id": "appium", "name": "Appium 3 + UiAutomator2", "version": "3.0.0"})
		b, _ := json.MarshalIndent(r, "", "  ")
		writeFile(t, filepath.Join(dst, "round.json"), string(b)+"\n")

		sb.regenerate(t)
		for _, pg := range []string{v1EN, v1AR} {
			src := sb.read(t, pg)
			art := element(src, "round-next-appium")
			if art == "" {
				t.Errorf("%s: the second measured round has no results article", pg)
				continue
			}
			for _, panel := range []string{"reliability", "time", "breaks", "arabic"} {
				pn := element(art, "panel-next-appium-"+panel)
				if !strings.Contains(pn, `data-tool="appium"`) && !strings.Contains(pn, "Appium") {
					t.Errorf("%s: the %s panel of the second round does not show Appium", pg, panel)
				}
			}
			found := false
			for _, m := range metrics(art) {
				if m.id == "clean.en.appium.pass" {
					found = true
					want, _ := cell(parseTables(readFile(t, dst, "data/report/03-clean-en.md")), "Overall per tool, raw", "tool", "appium", "pass")
					if m.value != want {
						t.Errorf("%s: clean.en.appium.pass shows %q, the round's table says %q", pg, m.value, want)
					}
				}
			}
			if !found {
				t.Errorf("%s: the second round shows no clean.en.appium.pass", pg)
			}
			if element(src, "round-"+headlineRound) == "" {
				t.Errorf("%s: the 2026-12-04 round left the page", pg)
			}
		}
		if out, ok := sb.runChecks(t); !ok {
			t.Errorf("the repo's benchsite checks reject a second measured round's data:\n%s", tail(out))
		}
	})
}

// addToolToTables adds an "appium" copy of Maestro to every table of a report file: a row copying any row that has a
// cell equal to "maestro" (any case), and a column copying a column headed "Maestro".
func addToolToTables(md string) string {
	lines := strings.Split(md, "\n")
	var out []string
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if !(strings.HasPrefix(l, "|") && i+1 < len(lines) && strings.HasPrefix(lines[i+1], "|---")) {
			out = append(out, l)
			continue
		}
		header := splitRow(l)
		mc := -1
		for j, c := range header {
			if j > 0 && strings.EqualFold(c, "maestro") {
				mc = j
			}
		}
		withCol := func(cells []string, extra string) []string {
			if mc < 0 {
				return cells
			}
			return append(append([]string(nil), cells...), extra)
		}
		hdr := header
		if mc >= 0 {
			// A column headed with the tool's display name ("Maestro", the break matrix) gets the new tool's display
			// name, as the harness would write it; an id-headed column ("maestro") gets the id.
			name := "appium"
			if header[mc] == "Maestro" {
				name = "Appium 3 + UiAutomator2"
			}
			hdr = withCol(header, name)
		}
		out = append(out, joinRow(hdr))
		out = append(out, "|"+strings.Repeat("---|", len(hdr)))
		i += 2
		for ; i < len(lines) && strings.HasPrefix(lines[i], "|"); i++ {
			row := splitRow(lines[i])
			extra := ""
			if mc >= 0 && mc < len(row) {
				extra = row[mc]
			}
			row = withCol(row, extra)
			out = append(out, joinRow(row))
			dup, has := []string(nil), false
			for j, c := range row {
				switch c {
				case "maestro":
					dup, has = setCell(dup, row, j, "appium"), true
				case "Maestro":
					dup, has = setCell(dup, row, j, "Appium"), true
				}
			}
			if has {
				out = append(out, joinRow(dup))
			}
		}
		i--
	}
	return strings.Join(out, "\n")
}

func setCell(dup, row []string, j int, v string) []string {
	if dup == nil {
		dup = append([]string(nil), row...)
	}
	dup[j] = v
	return dup
}

func joinRow(cells []string) string {
	esc := make([]string, len(cells))
	for i, c := range cells {
		esc[i] = strings.ReplaceAll(c, "|", `\|`)
	}
	return "| " + strings.Join(esc, " | ") + " |"
}

// addToolToTSV copies every row whose tool column is Maestro as Appium.
func addToolToTSV(s string) string {
	lines := strings.Split(s, "\n")
	if len(lines) == 0 {
		return s
	}
	tc := -1
	for i, h := range strings.Split(lines[0], "\t") {
		if h == "tool" {
			tc = i
		}
	}
	if tc < 0 {
		return s
	}
	var out []string
	for i, l := range lines {
		out = append(out, l)
		f := strings.Split(l, "\t")
		if i == 0 || tc >= len(f) {
			continue
		}
		switch f[tc] {
		case "maestro":
			f[tc] = "appium"
		case "Maestro":
			f[tc] = "Appium"
		default:
			continue
		}
		out = append(out, strings.Join(f, "\t"))
	}
	return strings.Join(out, "\n")
}

func addToolToScore(s string) string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		out = append(out, l)
		if strings.HasPrefix(l, "maestro:") {
			out = append(out, "appium:"+strings.TrimPrefix(l, "maestro:"))
		}
	}
	return strings.Join(out, "\n")
}

// replaceCell rewrites one cell of the first table under headingPrefix.
func replaceCell(t *testing.T, md, headingPrefix, rowKey, col, v string) string {
	t.Helper()
	lines := strings.Split(md, "\n")
	heading := ""
	for i := 0; i+1 < len(lines); i++ {
		if strings.HasPrefix(lines[i], "#") {
			heading = strings.TrimSpace(strings.TrimLeft(lines[i], "#"))
			continue
		}
		if !strings.HasPrefix(heading, headingPrefix) || !strings.HasPrefix(lines[i], "|") || !strings.HasPrefix(lines[i+1], "|---") {
			continue
		}
		cols := splitRow(lines[i])
		ci := -1
		for j, c := range cols {
			if c == col {
				ci = j
			}
		}
		for k := i + 2; k < len(lines) && strings.HasPrefix(lines[k], "|"); k++ {
			row := splitRow(lines[k])
			if ci >= 0 && ci < len(row) && strings.EqualFold(row[0], rowKey) {
				row[ci] = v
				lines[k] = joinRow(row)
				return strings.Join(lines, "\n")
			}
		}
	}
	t.Fatalf("no cell %s/%s under %q", rowKey, col, headingPrefix)
	return ""
}

func run(t *testing.T, dir, name string, args ...string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, tail(string(out)))
	}
}

func tail(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > 40 {
		lines = lines[len(lines)-40:]
	}
	return strings.Join(lines, "\n")
}

func writeFile(t *testing.T, path, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	b, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, to, string(b))
}

func copyTree(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, path)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(to, rel), 0o755)
		}
		copyFile(t, path, filepath.Join(to, rel))
		return nil
	})
	if err != nil {
		t.Fatalf("copy %s: %v", from, err)
	}
}
