package benchsite

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/testspec"
)

// listItems counts the <li> elements between a list's opening tag and its closing tag.
func listItems(t *testing.T, name, s, open, closeTag string) int {
	t.Helper()
	i := strings.Index(s, open)
	if i < 0 {
		t.Errorf("%s: no %s", name, open)
		return -1
	}
	j := strings.Index(s[i:], closeTag)
	if j < 0 {
		t.Errorf("%s: %s is not closed", name, open)
		return -1
	}
	return strings.Count(s[i:i+j], "<li>") + strings.Count(s[i:i+j], "<li ")
}

func TestV2Home(t *testing.T) {
	pages := rendered(t)
	for _, c := range []struct{ file, lang, dir, css, sw string }{
		{"docs/index.html", "en", "ltr", `href="site/v2.css"`, `href="ar/"`},
		{"docs/ar/index.html", "ar", "rtl", `href="../site/v2.css"`, `href="../"`},
	} {
		b, ok := pages[c.file]
		if !ok {
			t.Fatalf("%s not rendered", c.file)
		}
		s := string(b)
		if !strings.HasPrefix(s, "<!doctype html>") {
			t.Errorf("%s: no doctype first", c.file)
		}
		if !strings.Contains(s, `<html lang="`+c.lang+`" dir="`+c.dir+`">`) {
			t.Errorf("%s: wrong html lang/dir", c.file)
		}
		if n := strings.Count(s, "<h1"); n != 1 {
			t.Errorf("%s: %d <h1>, want 1", c.file, n)
		}
		if strings.Contains(s, "<script") || strings.Contains(s, "<style") {
			t.Errorf("%s: has <script or <style", c.file)
		}
		if len(b) > 40000 {
			t.Errorf("%s: %d bytes, over 40000", c.file, len(b))
		}
		pos := strings.Index(s, `<section class="hero"`)
		if pos < 0 {
			t.Errorf("%s: no hero section", c.file)
		}
		for _, id := range []string{"numbers", "why", "how", "not-ahead", "compare"} {
			i := strings.Index(s, `<section id="`+id+`"`)
			if i < 0 {
				i = strings.Index(s, `<section id="`+id+`" `)
			}
			if i < 0 || i < pos {
				t.Errorf("%s: section %s missing or out of order", c.file, id)
				continue
			}
			pos = i
		}
		if i := strings.Index(s, `<section class="cta"`); i < pos {
			t.Errorf("%s: cta section missing or not last", c.file)
		}
		if n := strings.Count(s, `<li class="bar`); n != 4 {
			t.Errorf("%s: %d bars, want 4", c.file, n)
		}
		if n := strings.Count(s, `<li class="stat">`); n != 3 {
			t.Errorf("%s: %d stats, want 3", c.file, n)
		}
		if n := listItems(t, c.file, s, `<ul class="features">`, "</ul>"); n != 4 {
			t.Errorf("%s: %d features, want 4", c.file, n)
		}
		if n := listItems(t, c.file, s, `<ol class="steps">`, "</ol>"); n != 4 {
			t.Errorf("%s: %d steps, want 4", c.file, n)
		}
		if n := listItems(t, c.file, s, `<ul class="limits">`, "</ul>"); n != 4 {
			t.Errorf("%s: %d limits, want 4", c.file, n)
		}
		body := s[strings.Index(s, "<tbody>"):]
		body = body[:strings.Index(body, "</tbody>")]
		if n := strings.Count(body, "<tr>"); n != 4 {
			t.Errorf("%s: %d matrix rows, want 4", c.file, n)
		}
		if n := strings.Count(body, "<td"); n != 20 {
			t.Errorf("%s: %d matrix cells, want 20 (5 per row)", c.file, n)
		}
		for _, want := range []string{
			`<link rel="stylesheet" ` + c.css + `>`, `href="v1/"`, `href="results/"`, `href="compare/"`,
			`<pre class="sample" dir="ltr"`, c.sw,
		} {
			if !strings.Contains(s, want) {
				t.Errorf("%s: missing %s", c.file, want)
			}
		}
	}
}

func TestV2SampleParses(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot(t), "docs", "benchmark", "sample.fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testspec.Parse(data, "sample.fahis.yaml"); err != nil {
		t.Fatalf("sample.fahis.yaml does not parse: %v", err)
	}
}

func TestV2CSS(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(repoRoot(t), "docs", "site", "v2.css"))
	if err != nil {
		t.Fatal(err)
	}
	if len(b) > 16000 {
		t.Errorf("v2.css is %d bytes, over 16000", len(b))
	}
	s := string(b)
	for _, bad := range []string{"@import", "animation", "transition", "url(http"} {
		if strings.Contains(s, bad) {
			t.Errorf("v2.css contains %s", bad)
		}
	}
	if !strings.Contains(s, "html[lang=en] .lang-switch{font-family:") {
		t.Error("v2.css: English pages must not trigger the Arabic font for the language switch")
	}
}
