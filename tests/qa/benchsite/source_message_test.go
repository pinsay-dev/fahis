package benchsite_test

// qa's check for 2026-12-13-fahis-source-message (fahis PR #8): the site says Fahis tests the built app with or
// without its source code (home hero, the "Why Fahis" card, "How Fahis works" step 1, the archived v1 page), in
// English and Arabic, and no page says again that Fahis works only without the source.

import (
	"regexp"
	"strings"
	"testing"
)

const (
	homeEN = "docs/index.html"
	homeAR = "docs/ar/index.html"
)

var reLede = regexp.MustCompile(`(?s)<p class="lede">(.*?)</p>`)

// lede returns the visible text of the home hero lede.
func lede(t *testing.T, name, src string) string {
	t.Helper()
	m := reLede.FindStringSubmatch(src)
	if m == nil {
		t.Fatalf("%s: no <p class=\"lede\">", name)
	}
	return text(m[1])
}

func mustContain(t *testing.T, where, got string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Errorf("%s: want %q in %q", where, w, got)
		}
	}
}

// oldClaims are the pre-PR #8 phrases that read as "Fahis never uses the source". The bare filter label
// "دون شيفرة مصدرية" (cov.need.no_source, a tool attribute: Fahis does not need source) stays on purpose, so only
// the full old sentences are listed.
var oldClaims = []string{
	"No source code, no test build",
	"no source code, no test build",
	"Black-box, no source code",
	"UI tests without the source code",
	"دون شيفرة مصدرية ودون نسخة بناء",
	"من الخارج، دون شيفرة مصدرية",
	"دون شيفرة التطبيق المصدرية",
	"اختبارات الواجهة دون الشيفرة المصدرية",
}

// reOnlyWithout matches "without the app's source code" not preceded by "or " (the new copy says "with or without").
var reOnlyWithout = regexp.MustCompile(`(^|[^r] )without the app's source code`)

func TestQASourceMessage(t *testing.T) {
	root := repoRoot(t)
	en := readFile(t, root, homeEN)
	ar := readFile(t, root, homeAR)

	t.Run("fahis-source-message AC1 — home hero says with or without source, no test build", func(t *testing.T) {
		mustContain(t, homeEN+" lede", lede(t, homeEN, en),
			"with or without the app's source code", "no test build", "writes tests faster")
		mustContain(t, homeAR+" lede", lede(t, homeAR, ar),
			"مع شيفرة التطبيق المصدرية أو من دونها", "دون نسخة بناء للاختبار", "يكتب الاختبارات أسرع")
	})

	t.Run("fahis-source-message AC2 — Why card: with or without source code", func(t *testing.T) {
		mustContain(t, homeEN, text(en), "With or without source code",
			"Black-box needs only the built app", "given read access to the source writes tests faster")
		mustContain(t, homeAR, text(ar), "مع الشيفرة المصدرية أو من دونها",
			"يكفي التطبيق المبني للاختبار من الخارج", "صلاحية قراءة الشيفرة يكتب الاختبارات أسرع")
	})

	t.Run("fahis-source-message AC3 — How step 1: source code is optional", func(t *testing.T) {
		mustContain(t, homeEN+" #how", text(element(en, "how")), "Connect to the built app",
			"no test build, and the source code is optional")
		mustContain(t, homeAR+" #how", text(element(ar, "how")),
			"دون نسخة بناء للاختبار، والشيفرة المصدرية اختيارية")
	})

	t.Run("fahis-source-message AC4 — v1 page title and headline say with or without", func(t *testing.T) {
		for _, p := range pages(t, root) {
			want := []string{"with or without the source code", "with or without the app's source code",
				"with or without its source code"}
			if p.lang == "ar" {
				want = []string{"اختبارات الواجهة مع الشيفرة المصدرية أو من دونها",
					"مع شيفرة التطبيق المصدرية أو من دونها", "مع شيفرته المصدرية أو من دونها"}
			}
			mustContain(t, p.name, html2text(p.src), want...)
		}
	})

	t.Run("fahis-source-message AC5 — no page says Fahis works only without the source", func(t *testing.T) {
		all := append([]page{{homeEN, "en", en}, {homeAR, "ar", ar}}, pages(t, root)...)
		for _, p := range all {
			body := html2text(p.src)
			for _, c := range oldClaims {
				if strings.Contains(body, c) {
					t.Errorf("%s: old claim %q is back", p.name, c)
				}
			}
			if m := reOnlyWithout.FindString(body); m != "" {
				t.Errorf("%s: %q (want \"with or without\")", p.name, m)
			}
		}
	})

	t.Run("fahis-source-message AC6 — home links the AI-authoring round that measured source access", func(t *testing.T) {
		for _, p := range []page{{homeEN, "en", en}, {homeAR, "ar", ar}} {
			if !strings.Contains(p.src, `href="results/#round-2026-12-13-antennapod-ai-authoring"`) {
				t.Errorf("%s: no link to results/#round-2026-12-13-antennapod-ai-authoring", p.name)
			}
		}
	})
}

// html2text is the decoded page text plus the <title> and meta content (text() drops tags, so attributes such as
// <meta name="description" content="…"> are added back).
func html2text(src string) string {
	var b strings.Builder
	b.WriteString(text(src))
	for _, m := range regexp.MustCompile(`<(?:meta|title)\b([^>]*)>`).FindAllStringSubmatch(src, -1) {
		if c, ok := attrs(m[1])["content"]; ok {
			b.WriteString(" " + c)
		}
	}
	return b.String()
}
