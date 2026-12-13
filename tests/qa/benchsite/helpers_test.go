// Package benchsite_test holds qa's acceptance tests for the benchmark site. The 2026-12-05, coverage-unknowns and
// site-readable tests check the v1 page, kept as a backup at docs/v1/index.html and docs/ar/v1/index.html since
// 2026-12-09-fahis-site-v2; site_v2_test.go checks the v2 pages (docs/index.html, docs/ar/index.html, results, compare).
// They read the committed pages and data as files, so they need no browser, no device and no network, and they
// import nothing from internal/benchsite: they check the pages against the SPEC, not against the generator's own code.
// Browser behaviour (JavaScript on/off, widths, keyboard, colour schemes) is in ./browser (Playwright).
package benchsite_test

import (
	"bufio"
	"encoding/json"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// headlineRound is the round the page's headline cards, limits and conditions quote (SPEC AC12: the 2026-12-04
// benchmark). Metrics outside an <article class="round"> belong to it.
const headlineRound = "2026-12-04-antennapod"

// pagesURL is the published site (SPEC AC1).
const pagesURL = "https://pinsay-dev.github.io/fahis/"

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found above the test's working directory")
		}
		dir = parent
	}
}

func readFile(t *testing.T, root, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n")
}

// page is one generated page.
type page struct {
	name string // "docs/v1/index.html" or "docs/ar/v1/index.html"
	lang string
	src  string
}

// The v1 page (the benchmark page before 2026-12-09-fahis-site-v2), kept as a backup.
const (
	v1EN = "docs/v1/index.html"
	v1AR = "docs/ar/v1/index.html"
)

// pages returns the two v1 pages.
func pages(t *testing.T, root string) []page {
	t.Helper()
	return []page{
		{v1EN, "en", readFile(t, root, v1EN)},
		{v1AR, "ar", readFile(t, root, v1AR)},
	}
}

var (
	reScript   = regexp.MustCompile(`(?is)<script\b[^>]*>.*?</script>`)
	reStyle    = regexp.MustCompile(`(?is)<style\b[^>]*>.*?</style>`)
	reTag      = regexp.MustCompile(`<[^>]*>`)
	reSpace    = regexp.MustCompile(`\s+`)
	reAttr     = regexp.MustCompile(`([a-zA-Z_:][-a-zA-Z0-9_:.]*)="([^"]*)"`)
	reData     = regexp.MustCompile(`<data\b([^>]*)>([^<]*)</data>`)
	reOpenTag  = regexp.MustCompile(`<([a-zA-Z][a-zA-Z0-9]*)\b([^>]*)>`)
	reDigitNum = regexp.MustCompile(`[0-9]+(?:\.[0-9]+)?(?:/[0-9]+)?`)
)

// text is the visible text of a fragment: scripts and styles removed, tags replaced by spaces, entities decoded,
// whitespace collapsed.
func text(fragment string) string {
	s := reScript.ReplaceAllString(fragment, " ")
	s = reStyle.ReplaceAllString(s, " ")
	s = reTag.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	return strings.TrimSpace(reSpace.ReplaceAllString(s, " "))
}

func attrs(tagAttrs string) map[string]string {
	m := map[string]string{}
	for _, a := range reAttr.FindAllStringSubmatch(tagAttrs, -1) {
		m[a[1]] = html.UnescapeString(a[2])
	}
	return m
}

// element returns the whole element (open tag to its matching close tag) that carries id="<id>", or "".
func element(src, id string) string {
	i := strings.Index(src, ` id="`+id+`"`)
	if i < 0 {
		return ""
	}
	start := strings.LastIndex(src[:i], "<")
	if start < 0 {
		return ""
	}
	return balanced(src, start)
}

// balanced returns the element whose open tag starts at src[start].
func balanced(src string, start int) string {
	m := reOpenTag.FindStringSubmatchIndex(src[start:])
	if m == nil || m[0] != 0 {
		return ""
	}
	tag := strings.ToLower(src[start+m[2] : start+m[3]])
	switch tag {
	case "img", "br", "hr", "meta", "link", "input", "source":
		return src[start : start+m[1]]
	}
	re := regexp.MustCompile(`(?i)<(/?)` + tag + `\b[^>]*>`)
	depth := 0
	for _, loc := range re.FindAllStringSubmatchIndex(src[start:], -1) {
		if loc[3] > loc[2] { // closing
			depth--
			if depth == 0 {
				return src[start : start+loc[1]]
			}
		} else {
			depth++
		}
	}
	return src[start:]
}

// elements returns every element whose open tag matches tagRe (e.g. `<tr\b[^>]*data-entry=`).
func elements(src, openTagPattern string) []string {
	re := regexp.MustCompile(openTagPattern)
	var out []string
	for _, loc := range re.FindAllStringIndex(src, -1) {
		out = append(out, balanced(src, loc[0]))
	}
	return out
}

func openTagAttrs(el string) map[string]string {
	m := reOpenTag.FindStringSubmatch(el)
	if m == nil {
		return map[string]string{}
	}
	return attrs(m[2])
}

// metric is one <data value="V" data-metric="ID">T</data> element.
type metric struct {
	id, value, text string
}

func metrics(fragment string) []metric {
	var out []metric
	for _, m := range reData.FindAllStringSubmatch(fragment, -1) {
		a := attrs(m[1])
		if id, ok := a["data-metric"]; ok {
			out = append(out, metric{id: id, value: a["value"], text: html.UnescapeString(m[2])})
		}
	}
	return out
}

// mdTable is one Markdown table of a report file.
type mdTable struct {
	heading string // nearest preceding "## " or "### " heading text, "" if none
	cols    []string
	rows    [][]string
}

func splitRow(line string) []string {
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(line, "|")
	line = strings.TrimSuffix(line, "|")
	line = strings.ReplaceAll(line, `\|`, "\x00")
	parts := strings.Split(line, "|")
	for i, p := range parts {
		parts[i] = strings.ReplaceAll(strings.TrimSpace(p), "\x00", "|")
	}
	return parts
}

// reMdRule is a Markdown table's rule line, "|---|" or "| --- |" (alignment colons allowed).
var reMdRule = regexp.MustCompile(`^\|\s*:?-{3,}`)

func parseTables(md string) []mdTable {
	var out []mdTable
	lines := strings.Split(md, "\n")
	heading := ""
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if strings.HasPrefix(l, "#") {
			heading = strings.TrimSpace(strings.TrimLeft(l, "#"))
			continue
		}
		if strings.HasPrefix(l, "|") && i+1 < len(lines) && reMdRule.MatchString(lines[i+1]) {
			tb := mdTable{heading: heading, cols: splitRow(l)}
			i += 2
			for ; i < len(lines) && strings.HasPrefix(lines[i], "|"); i++ {
				tb.rows = append(tb.rows, splitRow(lines[i]))
			}
			out = append(out, tb)
			i--
		}
	}
	return out
}

// cell finds the first table whose heading starts with headingPrefix and whose first column is firstCol, and returns
// the cell at row rowKey (first cell, case-insensitive) and column col.
func cell(ts []mdTable, headingPrefix, firstCol, rowKey, col string) (string, bool) {
	for _, tb := range ts {
		if !strings.HasPrefix(tb.heading, headingPrefix) || len(tb.cols) == 0 || tb.cols[0] != firstCol {
			continue
		}
		ci := -1
		for i, c := range tb.cols {
			if c == col {
				ci = i
			}
		}
		if ci < 0 {
			return "", false
		}
		for _, r := range tb.rows {
			if len(r) == len(tb.cols) && strings.EqualFold(r[0], rowKey) {
				return r[ci], true
			}
		}
		return "", false
	}
	return "", false
}

// tsv reads a tab-separated file with a header row.
func tsv(t *testing.T, path string) []map[string]string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	var header []string
	var out []map[string]string
	for sc.Scan() {
		fields := strings.Split(strings.TrimRight(sc.Text(), "\r"), "\t")
		if header == nil {
			header = fields
			continue
		}
		row := map[string]string{}
		for i, h := range header {
			if i < len(fields) {
				row[h] = fields[i]
			}
		}
		out = append(out, row)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// round is the part of round.json the tests read.
type round struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Kind     string `json:"kind"`     // "" = a phone round; "tv" = the TV round's layout (kind: tv); "authoring" = an AI-authoring round (2026-12-08-fahis-site-readable Part B)
	Headline bool   `json:"headline"` // the round the headline quotes
	Home     bool   `json:"home"`     // the round the v2 pages' numbers quote (2026-12-13-fahis-benchmark-growth-review)
	Date     string `json:"date"`
	App      struct {
		Name, Version, Commit, URL string
	} `json:"app"`
	Device struct {
		Kind, API, ABI, Image string
	} `json:"device"`
	Tools []struct {
		ID, Name, Version string
	} `json:"tools"`
	Report string `json:"report"`
}

func rounds(t *testing.T, root string) map[string]round {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(root, "docs", "benchmark", "rounds", "*", "round.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no docs/benchmark/rounds/*/round.json (%v)", err)
	}
	out := map[string]round{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var r round
		if err := json.Unmarshal(b, &r); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		out[filepath.Base(filepath.Dir(f))] = r
	}
	return out
}

// coverage is the part of coverage.json the tests read.
type coverage struct {
	Attributes []struct {
		ID   string `json:"id"`
		Kind string `json:"kind"`
	} `json:"attributes"`
	Entries []struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Measured bool   `json:"measured"`
		Planned  bool   `json:"planned"`
		Cells    map[string]struct {
			Value  string     `json:"value"`
			TextEN string     `json:"text_en"`
			TextAR string     `json:"text_ar"`
			Source string     `json:"source"`
			Matrix [][]string `json:"matrix"`
			Level  string     `json:"level"`
		} `json:"cells"`
	} `json:"entries"`
}

func loadCoverage(t *testing.T, root string) coverage {
	t.Helper()
	var c coverage
	if err := json.Unmarshal([]byte(readFile(t, root, "docs/benchmark/coverage.json")), &c); err != nil {
		t.Fatalf("coverage.json: %v", err)
	}
	return c
}

// githubSlugs returns the GitHub anchor of every heading of a Markdown file.
func githubSlugs(md string) map[string]bool {
	out := map[string]bool{}
	seen := map[string]int{}
	inFence := false
	for _, l := range strings.Split(md, "\n") {
		if strings.HasPrefix(l, "```") {
			inFence = !inFence
			continue
		}
		if inFence || !strings.HasPrefix(l, "#") {
			continue
		}
		h := strings.TrimSpace(strings.TrimLeft(l, "#"))
		var b strings.Builder
		for _, r := range strings.ToLower(h) {
			switch {
			case r == ' ':
				b.WriteRune('-')
			case r == '-' || r == '_':
				b.WriteRune(r)
			case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r > 127 && !strings.ContainsRune("‐–—·•’‘“”«»،؛؟", r):
				b.WriteRune(r)
			}
		}
		s := b.String()
		if n := seen[s]; n > 0 {
			out[s+"-"+itoa(n)] = true
		} else {
			out[s] = true
		}
		seen[s]++
	}
	return out
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var d []byte
	for n > 0 {
		d = append([]byte{byte('0' + n%10)}, d...)
		n /= 10
	}
	return string(d)
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// generatedPages lists every docs/**/index.html (the pages the generator writes: v1, v2 home, results, compare),
// relative to the repo root with forward slashes, sorted.
func generatedPages(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(filepath.Join(root, "docs"), func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && d.Name() == "index.html" {
			rel, _ := filepath.Rel(root, path)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

// The site's Arabic font since round 2 of 2026-12-13-fahis-thmanyah-fonts: Thmanyah Sans, loaded only
// from PinSay's own server (fontBase, CORS limited to pinsay-dev.github.io), never a file in this repository, with the
// system Arabic fonts as fallback. fontBase is the one external origin the site may load anything from.
const fontBase = "https://pinsay.dev/fonts/thmanyah/"

// fontFiles maps each Thmanyah file the site may load to its font-weight.
var fontFiles = map[string]string{
	"thmanyahsans-Regular.woff2": "400",
	"thmanyahsans-Medium.woff2":  "500",
	"thmanyahsans-Bold.woff2":    "700",
}

// arabicStack is the :lang(ar) font-family: Thmanyah Sans first, then the system Arabic fonts.
const arabicStack = `"thmanyah sans","SF Arabic","Geeza Pro","Noto Sans Arabic","Segoe UI",Tahoma,system-ui,sans-serif`

var reFontFile = regexp.MustCompile(`(?i)\.(woff2?|otf|ttf|eot)$`)

// allowedFontURL reports whether u is one of the three Thmanyah files under fontBase.
func allowedFontURL(u string) bool {
	f, ok := strings.CutPrefix(u, fontBase)
	_, known := fontFiles[f]
	return ok && known
}

// checkThmanyahFont checks a stylesheet of the site: exactly three @font-face rules for "thmanyah sans" (400 Regular,
// 500 Medium, 700 Bold), each with font-display:swap, a unicode-range (so a page with no Arabic text fetches nothing)
// and a single url() to its file under fontBase; no other url( and no other external URL; :lang(ar) uses arabicStack
// (whitespace around commas ignored).
func checkThmanyahFont(t *testing.T, root, rel string) {
	t.Helper()
	css := readFile(t, root, rel)
	faces := regexp.MustCompile(`(?is)@font-face\s*\{[^}]*\}`).FindAllString(css, -1)
	if len(faces) != 3 {
		t.Errorf("%s: %d @font-face rules, want 3 (Thmanyah Sans 400/500/700)", rel, len(faces))
	}
	seen := map[string]bool{}
	for _, ff := range faces {
		low := strings.ToLower(ff)
		if !regexp.MustCompile(`font-family:\s*["']?thmanyah sans["']?\s*;`).MatchString(low) {
			t.Errorf("%s: @font-face not for \"thmanyah sans\": %s", rel, ff)
		}
		if !regexp.MustCompile(`font-display:\s*swap`).MatchString(low) {
			t.Errorf("%s: @font-face without font-display:swap: %s", rel, ff)
		}
		if !strings.Contains(low, "unicode-range") {
			t.Errorf("%s: @font-face without unicode-range: %s", rel, ff)
		}
		urls := regexp.MustCompile(`(?i)url\(\s*["']?([^"')]*)["']?\s*\)`).FindAllStringSubmatch(ff, -1)
		if len(urls) != 1 || !allowedFontURL(urls[0][1]) {
			t.Errorf("%s: @font-face src %v, want one of the three Thmanyah files under %s", rel, urls, fontBase)
			continue
		}
		file := strings.TrimPrefix(urls[0][1], fontBase)
		w := regexp.MustCompile(`font-weight:\s*(\d+)`).FindStringSubmatch(low)
		if w == nil || w[1] != fontFiles[file] {
			t.Errorf("%s: %s has font-weight %v, want %s", rel, file, w, fontFiles[file])
		}
		seen[file] = true
	}
	if len(seen) != len(fontFiles) {
		t.Errorf("%s: loads %d of the 3 Thmanyah files", rel, len(seen))
	}
	// Outside the @font-face rules: no url( at all, and no external URL anywhere.
	rest := regexp.MustCompile(`(?is)@font-face\s*\{[^}]*\}`).ReplaceAllString(css, "")
	if regexp.MustCompile(`(?i)url\(`).MatchString(rest) {
		t.Errorf("%s has a url( outside the Thmanyah @font-face rules", rel)
	}
	for _, bad := range []string{"@import", "http:", "https:", "//"} {
		if strings.Contains(rest, bad) {
			t.Errorf("%s contains %q outside the Thmanyah @font-face rules (no other external URL)", rel, bad)
		}
	}
	norm := regexp.MustCompile(`\s*,\s*`).ReplaceAllString(css, ",")
	m := regexp.MustCompile(`:lang\(ar\)\s*\{[^}]*font-family:\s*([^;}]*)`).FindStringSubmatch(norm)
	if m == nil {
		t.Errorf("%s: no :lang(ar) rule with a font-family", rel)
	} else if strings.TrimSpace(m[1]) != arabicStack {
		t.Errorf("%s: :lang(ar) font-family %s, want %s", rel, strings.TrimSpace(m[1]), arabicStack)
	}
}

// fontFilesUnderDocs lists every font file (.woff2 .woff .otf .ttf .eot) under docs/, relative to the repo root.
func fontFilesUnderDocs(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(filepath.Join(root, "docs"), func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && reFontFile.MatchString(d.Name()) {
			rel, _ := filepath.Rel(root, path)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// trackedFontFiles lists every font file git tracks anywhere in the repository (the Thmanyah files are never
// committed; they are served from fontBase). Skips when git or the repository is not available.
func trackedFontFiles(t *testing.T, root string) []string {
	t.Helper()
	out, err := exec.Command("git", "-C", root, "ls-files", "-z").Output()
	if err != nil {
		t.Skipf("git ls-files: %v", err)
	}
	var ff []string
	// -z: names are NUL-separated and never quoted, so non-ASCII names (e.g. Arabic) match the extension check.
	for _, name := range strings.Split(string(out), "\x00") {
		if name != "" && reFontFile.MatchString(name) {
			ff = append(ff, name)
		}
	}
	return ff
}
