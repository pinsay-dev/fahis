package redact

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"
)

func line(t *testing.T, values []string, in string) string {
	t.Helper()
	m, err := NewLineMasker(values)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := m.Line(in, 500)
	return out
}

func TestLineMasksKnownValuesInEveryForm(t *testing.T) {
	for _, v := range []string{"hunter2-Zx9", "p@ss word/é+1", "كلمة السر", `q"uo\te`, "😀key", "a?b=c", "line1\nline2"} {
		js, _ := json.Marshal(v)
		body := strings.Trim(string(js), `"`)
		twice, _ := json.Marshal(body)
		forms := []string{v, url.QueryEscape(v), url.PathEscape(v), strings.ReplaceAll(url.QueryEscape(v), "+", "%20"),
			strings.ToLower(url.QueryEscape(v)), body, strings.Trim(string(twice), `"`), asciiEscape(body)}
		for _, f := range forms {
			if f == strings.ToLower(url.QueryEscape(v)) && strings.ToLower(v) != v {
				continue // only the hex digits change case, not the letters
			}
			out := line(t, []string{v}, "x "+f+" y")
			if out != "x [REDACTED] y" {
				t.Errorf("%q written as %q gave %q", v, f, out)
			}
		}
	}
}

func TestLineMasksShapes(t *testing.T) {
	for in, want := range map[string]string{
		"GET https://user:pw@host.test/a/b?token=S1#S2 failed": "GET https://host.test/a/b failed",
		`url "https:\/\/user:pw@host.test\/a?x=S1"`:            `url "https://host.test/a"`,
		"load missing.png?token=S1":                            "load missing.png",
		"at file:///Users/someone/app/index.html?q=S1:3":       "at file://…/index.html",
		"load data:text/html;base64,UzE= failed":               "load data:… failed",
		`{"src":"data:image\/png,S1","data":"a;b"}`:            `{"src":"data:…","data":"a;b"}`,
		"Authorization: Bearer abc.def-S1":                     "Authorization: [REDACTED]",
		"sent Bearer abc.def-S1 ok":                            "sent Bearer [REDACTED] ok",
		"jwt eyJhbGciOi.eyJzdWIi.S1_x end":                     "jwt [REDACTED] end",
		`{"accessToken":"S1 with \"quote\" S2","n":1}`:         `{"accessToken":[REDACTED],"n":1}`,
		`{\"password\":\"S1\",\"n\":1}`:                        `{\"password\":[REDACTED],\"n\":1}`,
		`{\"password\":\"S1 \\\"in\\\" S2\",\"n\":1}`:          `{\"password\":[REDACTED],\"n\":1}`,
		"password=S1, user=2":                                  "password=[REDACTED], user=2",
		"mail someone@example.com or +966 50 123 4567":         "mail [REDACTED] or [REDACTED]",
		"plain text, 42 items; a=1;b=2":                        "plain text, 42 items; a=1;b=2",
	} {
		if got := line(t, nil, in); got != want {
			t.Errorf("%q\n got %q\nwant %q", in, got, want)
		}
	}
}

// A known value is masked before the name=value rule sees it: its placeholder is taken as a whole, and so is what the
// page wrote around it.
func TestLineNamedValueAlreadyMasked(t *testing.T) {
	for in, want := range map[string]string{
		"token=S1x9q":                 "token=[REDACTED]",
		"token=ab-S1x9q-cd end":       "token=[REDACTED] end",
		"[token=S1x9q]":               "[token=[REDACTED]]",
		"Authorization: Bearer S1x9q": "Authorization: [REDACTED]",
		`{"token":"S1x9q","n":1}`:     `{"token":[REDACTED],"n":1}`,
	} {
		if got := line(t, []string{"S1x9q"}, in); got != want {
			t.Errorf("%q\n got %q\nwant %q", in, got, want)
		}
	}
}

func TestLineShortValuesOnlyAlone(t *testing.T) {
	if got := line(t, []string{"7", "ab"}, "7 77 x7 (7) ab cab ab7 ab"); got != "[REDACTED] 77 x7 ([REDACTED]) [REDACTED] cab ab7 [REDACTED]" {
		t.Error(got)
	}
}

func TestLineMasksBeforeTheCut(t *testing.T) {
	secret := "SECRET-0123456789-SECRET"
	for pad := 470; pad <= 505; pad++ {
		out := line(t, []string{secret}, strings.Repeat("a", pad-1)+" "+secret+" tail")
		if strings.Contains(out, "SEC") {
			t.Fatalf("pad %d: %q", pad, out[pad-5:])
		}
		if n := len([]rune(out)); n > 500 {
			t.Fatalf("pad %d: %d characters", pad, n)
		}
	}
	// Two values that overlap leave no part of either.
	if out := line(t, []string{"abcde", "cdefg"}, "xabcdefgx"); out != "x[REDACTED]x" {
		t.Error(out)
	}
}

func TestLineWindow(t *testing.T) {
	secret := "SECRET-0123456789-SECRET"
	m, _ := NewLineMasker([]string{secret})
	for off := -30; off <= 3; off++ { // all but the end is masked away, so the window's end comes into view
		head := strings.Repeat(secret, 670)
		s := head + strings.Repeat("b", maskWindow-len(head)+off) + secret + strings.Repeat("c", 100)
		if out, cut := m.Line(s, 1<<20); !cut || strings.Contains(out, "SEC") {
			t.Fatalf("offset %d: cut %v, a part is left", off, cut)
		}
	}
}

func TestLineControlCharacters(t *testing.T) {
	if got := line(t, []string{"secret"}, "a\x1b[31mred\u202eabc\nb\tc se\u200bcret"); got != "a[31mredabc b c [REDACTED]" {
		t.Errorf("%q", got)
	}
	if got := line(t, nil, "بيت\u200cها"); got != "بيت\u200cها" {
		t.Errorf("a joiner in Persian and Arabic text is kept: %q", got)
	}
}

func TestLineIsBounded(t *testing.T) {
	var vals []string
	for i := 0; i < 500; i++ {
		vals = append(vals, strings.Repeat("v", 8)+string(rune('A'+i%26))+string(rune('a'+i/26)))
	}
	m, err := NewLineMasker(vals)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	for range 120 {
		m.Line(strings.Repeat("token=abc https://a.b/c?d=e 0123456789 x@y.zz ", 25000), 500)
	}
	if d := time.Since(start); d > 60*time.Second { // about 0.5 s; 20 times that with -race on a slow machine
		t.Errorf("120 long lines took %v", d)
	} else {
		t.Logf("120 lines of 1 MB: %v", d)
	}
	if _, err := NewLineMasker(make20001()); err == nil {
		t.Error("too many values must be refused")
	}
}

func make20001() []string {
	var out []string
	for i := 0; i < maxMaskPatterns+1; i++ {
		out = append(out, "value-"+strings.Repeat("x", i%7)+string(rune(0x4e00+i)))
	}
	return out
}
