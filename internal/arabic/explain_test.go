package arabic

import "testing"

func TestExplain(t *testing.T) {
	got := Explain(AR, "الخطوة 2 من 3", "الخطوة ١ من ٣")
	want := "match ar: expected \"الخطوة 2 من 3\" → \"الخطوه 2 من 3\"\n" +
		"match ar: observed \"الخطوة ١ من ٣\" → \"الخطوه 1 من 3\"\n" +
		"first difference at character 8: expected U+0032 DIGIT TWO, observed U+0031 DIGIT ONE"
	if got != want {
		t.Fatalf("Explain =\n%s\nwant\n%s", got, want)
	}
	if got := Explain(AR, "تسجيل", "تسجيل"); len(splitLines(got)) != 2 {
		t.Fatalf("equal strings must omit the difference line: %q", got)
	}
	if got := Explain(Exact, "a", "b"); got != "match exact: expected \"a\"\nmatch exact: observed \"b\"" {
		t.Fatalf("exact = %q", got)
	}
}

func TestExplainRegex(t *testing.T) {
	got := ExplainRegex(AR, ".*١ من ٣.*", "الخطوة 1 من 3")
	want := "match ar regex \".*١ من ٣.*\": observed \"الخطوة 1 من 3\" → \"الخطوه 1 من 3\""
	if got != want {
		t.Fatalf("ExplainRegex = %q, want %q", got, want)
	}
}

func TestExplainBounded(t *testing.T) {
	long := ""
	for range 500 {
		long += "ب"
	}
	if n := len(splitLines(Explain(AR, long+"1", long+"2"))); n > 6 {
		t.Fatalf("%d lines", n)
	}
}

func splitLines(s string) []string {
	var out []string
	cur := ""
	for _, r := range s {
		if r == '\n' {
			out = append(out, cur)
			cur = ""
			continue
		}
		cur += string(r)
	}
	return append(out, cur)
}
