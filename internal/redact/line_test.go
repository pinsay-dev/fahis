package redact

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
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
	for range 40 {
		m.Line(strings.Repeat("token=abc https://a.b/c?d=e 0123456789 x@y.zz ", 25000), 500)
	}
	if d := time.Since(start); d > 60*time.Second { // about 0.3 s; 20 times that with -race
		t.Errorf("40 long lines took %v", d)
	} else {
		t.Logf("40 lines of 1 MB: %v", d)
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

// A known value is found however an address or a page writes it, and what stands around it stays.
func TestLineKnownValueReadInOtherWays(t *testing.T) {
	for _, c := range []struct{ name, value, in, want string }{
		{"encoded twice", "a b/secret", "x a%2520b%252Fsecret y", "x [REDACTED] y"},
		{"partly encoded", "p@ss word!", "GET /m/p@ss%20word!/q.png", "GET /m/[REDACTED]/q.png"},
		{"a value that holds an encoding", "a%41b", "x a%41b y", "x [REDACTED] y"},
		{"other white space", "first second", "x first\n\t  second y", "x [REDACTED] y"},
		{"no-break space", "first second", "x first\u00a0second y", "x [REDACTED] y"},
		{"white space in JSON", "first second", `{"v":"first\n  second"}`, `{"v":"[REDACTED]"}`},
		{"a dropped line break", "first\nsecond", "x firstsecond y", "x [REDACTED] y"},
		{"+ for a space, ! encoded", "first second!", "x first+second%21 y", "x [REDACTED] y"},
		{"another value stays", "first second", "x first third y%20z", "x first third y%20z"},
		{"a value without white space is not looked for across it", "cat", "magic at 5", "magic at 5"},
		{"two characters, alone", "é1", "pin=%C3%A91 end", "pin=[REDACTED] end"},
	} {
		if out := line(t, []string{c.value}, c.in); out != c.want {
			t.Errorf("%s: %q, want %q", c.name, out, c.want)
		}
	}
}

func TestLineHeadersAndAddressesEndWhereTheyShould(t *testing.T) {
	for in, want := range map[string]string{
		`{"cookie":true,"next":"stays"}`:                       `{"cookie":[REDACTED],"next":"stays"}`,
		`{"Authorization":"Token abc","next":"stays"}`:         `{"Authorization":[REDACTED],"next":"stays"}`,
		"Authorization: Token abc def":                         "Authorization: [REDACTED]",
		`{"u":"https://h.test/a?b=1","next":"stays"}`:          `{"u":"https://h.test/a","next":"stays"}`,
		`{"u":"data:text/plain,a b","next":"stays"}`:           `{"u":"data:…","next":"stays"}`,
		`load data:text/plain,f('x','y') failed`:               "load data:… failed",
		`"https://h.test/a","https://user:pw@g.test/b?c=1" ok`: `"https://h.test/a","https://g.test/b" ok`,
	} {
		if out := line(t, nil, in); out != want {
			t.Errorf("%q: %q, want %q", in, out, want)
		}
	}
}

// Made-up values full of special characters disappear in every way a page or a browser writes them.
func TestLineRandomValuesInEveryForm(t *testing.T) {
	alphabet := []rune("abcXYZ019 !@#$&*()_+-=[]{};:'\"\\/<>,.?%éسر~\n")
	rng := rand.New(rand.NewPCG(1, 2))
	for range 3000 {
		around := make([]rune, 8+rng.IntN(8))
		for i := range around {
			around[i] = alphabet[rng.IntN(len(alphabet))]
		}
		core := fmt.Sprintf("K%dK", 100000+rng.IntN(900000))
		v := string(around[:4]) + core + string(around[4:])
		js, q := jsonEscape(v), url.QueryEscape(v)
		for _, form := range []string{v, q, url.QueryEscape(q), url.PathEscape(v), (&url.URL{Path: v}).EscapedPath(), js, jsonEscape(js), asciiEscape(js), url.QueryEscape(js)} {
			if out := line(t, []string{v}, "pre "+form+" post"); strings.Contains(out, core) {
				t.Fatalf("%q in %q is left: %q", v, form, out)
			}
		}
	}
}

func TestLinePhones(t *testing.T) {
	m, err := NewLineMasker(nil)
	if err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{
		"call (050) 123 4567 now":          "call [REDACTED] now",
		"call (050)123-4567":               "call [REDACTED]",
		"call +966 (50) 123 4567":          "call [REDACTED]",
		"call +(966) 50 123 4567":          "call [REDACTED]",
		"(050) 123 4567":                   "[REDACTED]",
		"call (٠٥٠) ١٢٣ ٤٥٦٧":              "call [REDACTED]",
		"call 050-123-4567":                "call [REDACTED]",
		"call +966 50 123 4567":            "call [REDACTED]",
		"load: 0.0439453125 ms":            "load: 0.0439453125 ms",
		"load: 12.0439453125ms":            "load: 12.0439453125ms",
		"load: 0.0439453125 ms 0501234567": "load: 0.0439453125 ms [REDACTED]",
		"0501234567.5 ms":                  "[REDACTED].5 ms",
		"1.0501234567":                     "1.[REDACTED]",
		"1.0501234567 msg":                 "1.[REDACTED] msg",
		"Array(5) 123 4567":                "Array(5) 123 4567",
		"(12) 123 45":                      "(12) 123 45",
	} {
		if got, _ := m.Line(in, 500); got != want {
			t.Errorf("Line(%q) = %q, want %q", in, got, want)
		}
	}
}

// Every JSON writer escapes other characters: Go and .NET write < as \u003c, PHP writes / as \/.
func TestLineKnownValueAsJSONWritersWriteIt(t *testing.T) {
	marshal := func(s string) string {
		b, _ := json.Marshal(s)
		return string(b)
	}
	allASCII := func(s string) string { // .NET's way, with upper-case digits
		var b strings.Builder
		for _, r := range s {
			if strings.ContainsRune("\"&'+<>`\\", r) || r > 0x7e {
				for _, u := range utf16.Encode([]rune{r}) {
					fmt.Fprintf(&b, `\u%04X`, u)
				}
			} else {
				b.WriteRune(r)
			}
		}
		return b.String()
	}
	for _, v := range []string{`p@ss<word>&x`, `tok'en+1`, `to"ken\12`, `ab/cd/efgh`, `C:\new\<dir>`, `كلمة<سر>`, `k😀<y>&z`, `a  b<c> d`} {
		for name, in := range map[string]string{
			"json.Marshal":       marshal(v),
			"json.Marshal twice": marshal(marshal(v)),
			"all signs":          allASCII(v),
			"all signs, twice":   marshal(allASCII(v)),
			"php":                strings.ReplaceAll(marshal(v), "/", `\/`),
			"php twice":          strings.ReplaceAll(marshal(strings.ReplaceAll(marshal(v), "/", `\/`)), "/", `\/`),
			"in an address":      url.QueryEscape(marshal(v)),
			"address in JSON":    marshal(url.QueryEscape(v)),
		} {
			got := line(t, []string{v}, "body "+in+" end")
			if rest := strings.Trim(strings.ReplaceAll(strings.TrimSuffix(strings.TrimPrefix(got, "body "), " end"), Replacement, ""), `\"%25C`); rest != "" {
				t.Errorf("%s of %q: %q", name, v, got)
			}
		}
	}
	if got := line(t, []string{"<"}, `a \u003c b \u003C c`); got != "a [REDACTED] b [REDACTED] c" {
		t.Errorf("a value of one character: %q", got)
	}
}

func TestLineAddressesWithQuotesAndSpaces(t *testing.T) {
	for in, want := range map[string]string{
		"GET https://bob:pa'ssW0rd!@h.test/a failed":                     "GET https://h.test/a failed",
		"GET https://bob:pa<ssW0rd9>@h.test/a failed":                    "GET https://h.test/a failed",
		"fetch https://api.test/search?q=John Smith&token=S1 failed":     "fetch https://api.test/search failed",
		"https://h.test/api/users?ids=1 2 3&key=S1":                      "https://h.test/api/users",
		"/find?q=John Smith&key=S1 failed":                               "/find failed",
		"https://a.test/x?b=1 then https://c.test/y?d=2&e=3 end":         "https://a.test/x then https://c.test/y end",
		`{"a":"https://a.test/x?b=1","c":"d"}`:                           `{"a":"https://a.test/x","c":"d"}`,
		"at f (file:/C:/Users/someone/a.js:1:2)":                         "at f (file://…/a.js:1:2)",
		`at f (file://C:\Users\someone\a.js:1:2)`:                        "at f (file://…/a.js:1:2)",
		"at f (file:///Users/someone/a.js?x=1:1:2)":                      "at f (file://…/a.js",
		"file:///Users/o'someone/a.js":                                   "file://…/a.js",
		"mail bob@münchen.de":                                            "mail [REDACTED]",
		"mail user@مثال.السعودية":                                        "mail [REDACTED]",
		"mail مستخدم@example.com":                                        "mail [REDACTED]",
		"call +1.555.123.4567":                                           "call [REDACTED]",
		"call 055.123.4567":                                              "call [REDACTED]",
		"from 192.168.100.200, Chrome/159.0.8154.113, took 0.12345678 s": "from 192.168.100.200, Chrome/159.0.8154.113, took 0.12345678 s",
	} {
		if got := line(t, nil, in); got != want {
			t.Errorf("Line(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}

// A page can log a line made to be slow to mask; 120 of them are masked in a report.
func TestLineHostileLinesAreFast(t *testing.T) {
	values := []string{"a", "b c", strings.Repeat("x<", 500), "tok'en+1"}
	for i := range 500 {
		values = append(values, fmt.Sprintf("value <%d>", i))
	}
	m, err := NewLineMasker(values)
	if err != nil {
		t.Fatal(err)
	}
	for _, unit := range []string{"a", "a ", `\u005c%255c`, "https://a@", "x?y=1 &z=", "file:/", "1.", "(1) "} {
		s := strings.Repeat(unit, 1<<20/len(unit))
		start := time.Now()
		for range 10 {
			m.Line(s, 500)
		}
		d := time.Since(start) / 10
		t.Logf("%q: %v a line", unit, d)
		if d > 3*time.Second { // about 5 ms; 0.15 s with -race
			t.Errorf("%q: %v a line", unit, d)
		}
	}
}

// Only the start of a very long line is looked at. When masking makes that part short, its end shows: it can be a part of
// something that no rule recognises any more.
func TestLineEndOfTheWindowHoldsNoPart(t *testing.T) {
	for _, private := range []string{"someone@example.com", "call 050 123 4567", "call (050) 123 4567", "https://bob:passw0rd@h.test/a", `"mail":"someone@example.com"`} {
		for at := maskWindow - maskMargin - 60; at <= maskWindow-maskMargin; at++ {
			start := "logo data:image/png;base64,"
			in := start + strings.Repeat("A", at-len(start)-1) + " " + private + " " + strings.Repeat("z", 400)
			got, cut := mustMasker(t).Line(in, 500)
			if !cut || !strings.HasPrefix(got, "logo data:…") {
				t.Fatalf("at %d: %q, cut %v", at, got, cut)
			}
			for _, part := range []string{"some", "050", "٠٥٠", "bob", "pass"} {
				if strings.Contains(got, part) {
					t.Fatalf("%q at %d: %q", private, at, got)
				}
			}
		}
	}
}

func mustMasker(t *testing.T) *LineMasker {
	t.Helper()
	m, err := NewLineMasker(nil)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestLinePhonesWithDots(t *testing.T) {
	for in, want := range map[string]string{
		"call 415.555.2671 now":           "call [REDACTED] now",
		"call 1.415.555.2671":             "call 1.[REDACTED]",
		"call ٤١٥.٥٥٥.٢٦٧١ now":           "call [REDACTED] now",
		"from 192.168.100.200":            "from 192.168.100.200",
		"Chrome/159.0.8154.113, 1.2.3456": "Chrome/159.0.8154.113, 1.2.3456",
		"load: 0.0439453125 ms":           "load: 0.0439453125 ms",
	} {
		if got := line(t, nil, in); got != want {
			t.Errorf("Line(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}

// A value of 1 or 2 characters is found in the same encodings as a longer one, and still only where it stands alone.
func TestLineShortValuesInEveryForm(t *testing.T) {
	for _, v := range []string{"سر", "é1", "7", "<b", "😀", `a"`, "a/", "\ba", "a\f"} {
		q := url.QueryEscape(v)
		js := asciiEscape(jsonEscape(v))
		for _, form := range []string{v, q, url.QueryEscape(q), url.QueryEscape(url.QueryEscape(q)), js, jsonEscape(js), upperHexEscapes(js), url.QueryEscape(js), url.QueryEscape(url.QueryEscape(js)), url.QueryEscape(jsonEscape(js))} {
			if got := line(t, []string{v}, "pin "+form+" end"); got != "pin [REDACTED] end" {
				t.Errorf("%q written as %q gave %q", v, form, got)
			}
		}
	}
	for _, c := range []struct{ values, in, want string }{
		{"سر", "x%D8%B3%D8%B1y", "x%D8%B3%D8%B1y"},
		{"سر", "x%25D8%25B3%25D8%25B1y", "x%25D8%25B3%25D8%25B1y"},
		{"سر", "a%20%D8%B3%D8%B1%20b", "a%20[REDACTED]%20b"},
		{"b,-b", "x-b", "x-[REDACTED]"},
	} {
		if got := line(t, strings.Split(c.values, ","), c.in); got != c.want {
			t.Errorf("%q in %q gave %q, want %q", c.values, c.in, got, c.want)
		}
	}
}

func TestLineManyShortValues(t *testing.T) {
	short := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = string([]rune{rune(0x4e00 + i/100), rune(0x5e00 + i%100)})
		}
		return out
	}
	if _, err := NewLineMasker(short(maxMaskPatterns + 1)); err == nil {
		t.Error("too many short values must be refused")
	}
	vals := short(5000)
	start := time.Now()
	m, err := NewLineMasker(vals)
	if err != nil {
		t.Fatal(err)
	}
	for range 20 {
		if out, _ := m.Line(strings.Repeat("x ", 8000)+vals[4999], 1<<20); !strings.HasSuffix(out, "x "+Replacement) {
			t.Fatalf("...%q", out[len(out)-20:])
		}
	}
	d := time.Since(start)
	t.Logf("5,000 short values, 20 lines: %v", d)
	if d > 60*time.Second { // about 0.1 s
		t.Errorf("took %v", d)
	}
}

// White space inside a value can be of any length: the start of a value whose rest is after the window is not shown.
func TestLineWindowInsideAValueWithSpaces(t *testing.T) {
	const value = "PRIVATEVALUE TAIL"
	m, err := NewLineMasker([]string{value, "7"})
	if err != nil {
		t.Fatal(err)
	}
	for _, space := range []string{" ", "\n", "\t ", "%20", "%2520", "%252520", "+", `\n`, `\\n`, `\u00a0`, "\u00a0", "\u200b", "%C2%A0"} {
		for _, n := range []int{maskWindow - 700, maskWindow - 40, maskWindow, 2 * maskWindow} {
			for shift := range 9 {
				in := "before " + strings.Repeat("-", shift) + "PRIVATEVALUE" + strings.Repeat(space, n/len(space)+1) + "TAIL after"
				if out, _ := m.Line(in, 500); strings.Contains(out, "PRIV") || !strings.HasPrefix(out, "before ") {
					t.Fatalf("%d bytes of %q: %q", n, space, out)
				}
			}
		}
	}
}

// The window can end anywhere in a value, in any encoding, also with a control character inside it.
func TestLineWindowInsideAnEncodedValue(t *testing.T) {
	const value = "SECRET سر\"😀 value"
	const cutAt = maskWindow - maskMargin
	m, err := NewLineMasker([]string{value})
	if err != nil {
		t.Fatal(err)
	}
	q, js := url.QueryEscape(value), jsonEscape(value)
	for _, form := range []string{value, q, url.QueryEscape(q), url.QueryEscape(url.QueryEscape(q)), js, jsonEscape(js), asciiEscape(js),
		jsonEscape(asciiEscape(js)), url.QueryEscape(asciiEscape(js)), "SEC\x1bRET سر\"😀 value",
		strings.ReplaceAll(q, "%", "%\x01"), strings.NewReplacer("%", "%\x01", "+", " ").Replace(q), strings.ReplaceAll(asciiEscape(js), `\u`, "\\u\x01"), strings.ReplaceAll(asciiEscape(js), `\u`, "\\\x01u"),
		strings.ReplaceAll(url.QueryEscape(q), "%25", "%2\x015"),
		"SEC\x1bRET" + q[len("SECRET"):], "SEC\x1bRET" + asciiEscape(js)[len("SECRET"):], "SEC\x1bRET" + url.QueryEscape(asciiEscape(js))[len("SECRET"):], strings.Join(strings.Split(value, ""), "\x01")} {
		for at := cutAt - len(form) - 2; at <= cutAt+1; at++ {
			head := strings.Repeat(value, (at-300)/len(value)) // masked away, so that the window's end shows
			in := head + strings.Repeat("-", at-len(head)) + form + strings.Repeat(" z", 300)
			if out, cut := m.Line(in, 1<<20); !cut || strings.Contains(out, "SEC") || strings.Contains(out, "S\x01") {
				t.Fatalf("%q at %d: a part is left, cut %v", form, at, cut)
			}
		}
	}
}

func TestLineAddressWithEscapedSlashes(t *testing.T) {
	for in, want := range map[string]string{
		`url https:\/\/customer-name:part!secret@host.test\/a?x=1 end`:       `url https://host.test/a end`,
		`url https:\\/\\/customer-name:part!secret@host.test/a?x=1 end`:      `url https://host.test/a end`,
		`url https:\\\/\\\/customer-name:part!secret@host.test\\\/a?x=1 end`: `url https://host.test/a end`,
		`url \\/\\/customer-name:part@host.test/a end`:                       `url //host.test/a end`,
	} {
		if got := line(t, nil, in); got != want {
			t.Errorf("Line(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}

// The first part of a line is found again in what is shown of it.
func TestKnownKeepsTheLines(t *testing.T) {
	m, err := NewLineMasker([]string{"first\n    second", "third value"})
	if err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{
		"a first\n    second b\n    at c": "a [REDACTED] b\n    at c",
		"a fir\x01st\n second\n\tb":       "a [REDACTED]\n\tb",
		"a b\n    at c":                   "a b\n    at c",
	} {
		if got, cut := m.Known(in); got != want || cut {
			t.Errorf("Known(%q) = %q, cut %v, want %q", in, got, cut, want)
		}
	}
	long := "x " + strings.Repeat("third value", 1450) + " " + strings.Repeat("y ", 9000)
	for at := range 400 {
		if got, cut := m.Known(long[:2] + strings.Repeat("-", at) + long[2:]); !cut || strings.Contains(got, "third") {
			t.Fatalf("at %d: %q", at, got[max(0, len(got)-60):])
		}
	}
}

func TestLineBackslashesAreFast(t *testing.T) {
	m, err := NewLineMasker([]string{"hello world"})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := m.Line(`a \\\x hello\\n world \\\\u00a0 b`, 500); got != `a \\\x [REDACTED] \\\\u00a0 b` {
		t.Errorf("%q", got)
	}
	start := time.Now()
	k, _ := withoutSpace(newView(strings.Repeat(`\`, 1<<20) + "x"))
	d := time.Since(start)
	t.Logf("1 MB of backslashes: %v", d)
	if len(k.text) != 1<<20+1 || d > 20*time.Second { // about 10 ms; minutes when each backslash looks at all that follow
		t.Errorf("%d characters are left after %v", len(k.text), d)
	}
}

// The end of the window can be a part of an email also when more than limit characters are left before it.
func TestLineCutPartAcrossTheLimit(t *testing.T) {
	m := mustMasker(t)
	const start = "logo data:image/png;base64,"
	for _, local := range []string{"private_local_part_" + strings.Repeat("x", 300), strings.Repeat("private_local_part_", 60)} {
		for _, before := range []int{100, 480, 495, 700} {
			rest := " " + strings.Repeat("- ", before/2) + local
			in := start + strings.Repeat("A", maskWindow-maskMargin-len(start)-len(rest)) + rest + "@example.com" + strings.Repeat(" z", 300)
			if got, cut := m.Line(in, 500); !cut || strings.Contains(got, "private") || !strings.HasPrefix(got, "logo data:… - ") {
				t.Errorf("%d characters before %d of an email: %q, cut %v", before, len(local), got, cut)
			}
		}
	}
	long := "Error: " + strings.Repeat("m", 2*maskWindow)
	if got, cut := m.Line(long, 500); got != long[:500] || !cut {
		t.Errorf("a long text without spaces: %q, cut %v", got, cut)
	}
}

// Whatever begins before the end of the window and could be private goes with the whole last word.
func TestLineCutInsideAnAddress(t *testing.T) {
	m := mustMasker(t)
	const start = "logo data:image/png;base64,"
	for _, private := range []string{
		"https://bob:pa<ssW0rd9>", "https://bob:pa'ssW0rd!", `https://bob:pa"ssW0rd`, "https://bob:pa,ssW0rd;x]", `https:\/\/bob:pa'ssW0rd`, "//bob:pa'ssW0rd",
		"file:///Users/bob'someone", "file:///Users/bob,someone;x",
		"prefix:https://bob:" + strings.Repeat("x", 3500), strings.Repeat("p", 450) + ":https://bob:" + strings.Repeat("x", 3500),
		strings.Repeat("ع", 450) + ":bob_" + strings.Repeat("x", 3500), strings.Repeat("😀", 450) + ":bob_" + strings.Repeat("x", 3500),
	} {
		for before := 0; before <= 600; before += 20 {
			rest := " " + strings.Repeat("- ", before/2) + private
			in := start + strings.Repeat("A", maskWindow-maskMargin-len(start)-len(rest)) + rest + "@h.test/a.js" + strings.Repeat(" z", 300)
			if got, cut := m.Line(in, 500); !cut || strings.Contains(got, "bob") || !strings.HasPrefix(got, "logo data:… ") {
				t.Fatalf("%d characters before %.40q: %q, cut %v", before, private, got, cut)
			}
		}
	}
}

// The secrets of HideSecrets are out before the cut: no part of one stands there, and its length does not move it.
func TestLineHidesSecretsBeforeTheCut(t *testing.T) {
	m, err := NewLineMasker([]string{"red fox", "ab"})
	if err != nil {
		t.Fatal(err)
	}
	m.HideSecrets([]string{"red fox", "ab", ""})
	q := strings.Repeat("q", 494)
	for in, want := range map[string]string{
		q + " red?a=1 fox":        q + " [REDA",
		"xab " + q:                "x[REDACTED] " + q[:488],
		"red?a=1 fox":             "[REDACTED]",
		"the mark [REDACTED] too": "the mark [REDACTED] too",
	} {
		if got, cut := m.Line(in, 500); got != want || cut != (len(want) == 500) {
			t.Errorf("%q\n got %q %v\nwant %q", in, got, cut, want)
		}
	}
	if got := m.Secrets("a.js:ab:1"); got != "a.js:[REDACTED]:1" {
		t.Errorf("Secrets = %q", got)
	}
	m.HideSecrets(nil)
	if got, _ := m.Line("xab", 500); got != "xab" {
		t.Errorf("without secrets: %q", got)
	}
}

func TestLineMaskerShows(t *testing.T) {
	m, err := NewLineMasker([]string{"zebra-7", "token-[REDACTED]-99", "e"})
	if err != nil {
		t.Fatal(err)
	}
	for s, want := range map[string]bool{
		"": false, "Hello": false, "Hello zebra-7!": true, "Echo: token-[REDACTED]-99": true, "[REDACTED]": false, "grade e": true,
		"\u200fHello\u200f": false, "two\nlines": false, "zebra%2D7": true, strings.Repeat("x", maskWindow+1): true,
	} {
		if got := m.Shows(s); got != want {
			t.Errorf("Shows(%.40q) = %v, want %v", s, got, want)
		}
	}
}
