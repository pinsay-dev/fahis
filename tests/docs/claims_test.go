package docs_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The level word that starts a qualified row in each language. Unqualified rows start with other words
// ("unqualified", Arabic "غير مُختبَر"), so a prefix test does not confuse them.
const (
	enQualified = "qualified"
	arQualified = "مُختبَر"
)

// Column positions of a support-matrix row: platform, surface, level, evidence, notes.
const (
	colLevel    = 2
	colEvidence = 3
	colCount    = 5
)

var linkPattern = regexp.MustCompile(`\]\(([^)\s]+)\)`)

type matrixRow struct {
	cells []string
	links []string
}

// readMatrix returns the data rows of the first table in docs/<lang>/support-matrix.md.
func readMatrix(t *testing.T, lang string) []matrixRow {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", lang, "support-matrix.md"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []matrixRow
	headerSeen := false
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "|") {
			if headerSeen {
				break
			}
			continue
		}
		if !headerSeen {
			headerSeen = true // the header row
			continue
		}
		if strings.HasPrefix(strings.ReplaceAll(line, " ", ""), "|---") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		if len(cells) != colCount {
			t.Fatalf("docs/%s/support-matrix.md: row has %d cells, want %d: %s", lang, len(cells), colCount, line)
		}
		var links []string
		for _, m := range linkPattern.FindAllStringSubmatch(line, -1) {
			links = append(links, m[1])
		}
		rows = append(rows, matrixRow{cells: cells, links: links})
	}
	if len(rows) == 0 {
		t.Fatalf("docs/%s/support-matrix.md: no table rows", lang)
	}
	return rows
}

// TestSupportMatrixClaimsHaveEvidence checks that every qualified row links an existing file in qualification/, that
// every link in the matrix resolves, and that the English and Arabic tables agree row for row.
func TestSupportMatrixClaimsHaveEvidence(t *testing.T) {
	en := readMatrix(t, "en")
	ar := readMatrix(t, "ar")
	if len(en) != len(ar) {
		t.Fatalf("support matrix rows: en %d, ar %d", len(en), len(ar))
	}
	qualDir, err := filepath.Abs(filepath.Join("..", "..", "qualification"))
	if err != nil {
		t.Fatal(err)
	}
	for i, e := range en {
		a := ar[i]
		name := e.cells[0] + " / " + e.cells[1]
		if !slices.Equal(e.links, a.links) {
			t.Errorf("row %d (%s): links differ: en %v, ar %v", i+1, name, e.links, a.links)
		}
		enQ := strings.HasPrefix(e.cells[colLevel], enQualified)
		arQ := strings.HasPrefix(a.cells[colLevel], arQualified)
		if enQ != arQ {
			t.Errorf("row %d (%s): qualified in en=%v but in ar=%v (%q / %q)", i+1, name, enQ, arQ, e.cells[colLevel], a.cells[colLevel])
		}
		for lang, row := range map[string]matrixRow{"en": e, "ar": a} {
			for _, link := range row.links {
				if strings.Contains(link, "://") {
					continue
				}
				target := filepath.Join("..", "..", "docs", lang, filepath.FromSlash(strings.SplitN(link, "#", 2)[0]))
				if st, err := os.Stat(target); err != nil || st.IsDir() {
					t.Errorf("row %d (%s, %s): link %q does not resolve to a file", i+1, name, lang, link)
				}
			}
		}
		if !enQ {
			continue
		}
		evidence := linkPattern.FindAllStringSubmatch(e.cells[colEvidence], -1)
		if len(evidence) == 0 {
			t.Errorf("row %d (%s) is %q but its evidence cell has no link", i+1, name, e.cells[colLevel])
			continue
		}
		for _, m := range evidence {
			abs, err := filepath.Abs(filepath.Join("..", "..", "docs", "en", filepath.FromSlash(strings.SplitN(m[1], "#", 2)[0])))
			if err != nil || !strings.HasPrefix(abs, qualDir+string(filepath.Separator)) {
				t.Errorf("row %d (%s): evidence link %q is not a file under qualification/", i+1, name, m[1])
			}
		}
	}
}
