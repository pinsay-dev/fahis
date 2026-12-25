package redact

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// LineMasker masks text the app under test wrote (a console line) before Fahis stores any of it. It removes what Fahis
// knows (values), also URL-encoded or JSON-escaped, and what has the shape of a secret. It cannot recognise every name,
// token or encoded value.
type LineMasker struct {
	long  *acAutomaton // nil without values
	pats  []string     // sorted, the patterns of long
	short []string     // values of 1 or 2 characters: masked only where they stand alone
}

const (
	// maskWindow is how much of a line is looked at: far more than any report shows of it.
	maskWindow = 16 << 10
	// maxMaskPatterns bounds the automaton. NewLineMasker refuses more: a value left out would be shown.
	maxMaskPatterns = 20000
)

var (
	webAddressRe = regexp.MustCompile(`(?i)(?:\b[a-z][a-z0-9+.-]*:)?(?:\\*/){2}[^\s"'<>` + "`" + `]+`)
	dataRe       = regexp.MustCompile(`(?i)\bdata:(?:[a-z0-9.+-]+\\*/[a-z0-9.+-]+)?[;,][^\s"'<>` + "`" + `]*`)
	queryRe      = regexp.MustCompile(`[?#][A-Za-z0-9_.~%\[\]$&;+-]*=[^\s"'<>` + "`" + `]*`)
	bearerRe     = regexp.MustCompile(`(?i)\b(bearer|basic)[\s:]+[A-Za-z0-9._~+/=-]+`)
	jwtRe        = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{5,}(?:\.[A-Za-z0-9_-]*)*`)
	// namedRe finds name=value, name: value and "name":"value"; a quoted value ends at its quote (an escaped quote does
	// not end it; the third form is JSON inside JSON), any other at a space, comma, semicolon or closing bracket.
	namedRe = regexp.MustCompile(`(?i)([A-Za-z0-9_.-]*(?:token|passw(?:or)?d|passphrase|pwd|secret|authorization|api[_-]?key|session[_-]?id|credential|cookie|otp|pin[_-]?code)[A-Za-z0-9_-]*\\*["']?\s*(?:=>|[:=])\s*)` +
		`(?:"(?:[^"\\]|\\.)*(?:"|$)|'(?:[^'\\]|\\.)*(?:'|$)|\\"(?:[^"\\]|\\\\\\"|\\[^"])*(?:\\?"|$)|(?:(?:bearer|basic)\s+)?(?:\[REDACTED\]|[^\s,;&)}\]])+)`)
)

// NewLineMasker builds a masker for values (duplicates and empty ones are ignored). Too many values are an error: the
// caller must then show no line at all.
func NewLineMasker(values []string) (*LineMasker, error) {
	m := &LineMasker{}
	set := map[string]struct{}{}
	for _, v := range values {
		for _, w := range []string{v, strings.TrimSpace(v)} {
			switch n := utf8.RuneCountInString(w); {
			case n == 0:
			case n <= 2:
				if !slices.Contains(m.short, w) {
					m.short = append(m.short, w)
				}
			default:
				for _, f := range encodedForms(w) {
					set[f] = struct{}{}
				}
			}
		}
		if len(set) > maxMaskPatterns {
			return nil, fmt.Errorf("more than %d values to mask", maxMaskPatterns)
		}
	}
	for p := range set {
		m.pats = append(m.pats, p)
	}
	if len(m.pats) > 0 {
		slices.Sort(m.pats)
		m.long = newACAutomaton(m.pats)
	}
	return m, nil
}

// encodedForms are v and the ways a page commonly writes it: URL-encoded (both cases of the hex digits, a space as %20 or
// +) and JSON-escaped, once and twice, with the characters outside ASCII as they are or as \uXXXX.
func encodedForms(v string) []string {
	q := url.QueryEscape(v)
	js := strings.NewReplacer("+", "%20", "%21", "!", "%27", "'", "%28", "(", "%29", ")", "%2A", "*").Replace(q) // encodeURIComponent
	uri := (&url.URL{Path: v}).EscapedPath()
	esc := jsonEscape(v)
	ascii := asciiEscape(esc)
	out := []string{v, q, js, url.PathEscape(v), uri, esc, jsonEscape(esc), ascii, jsonEscape(ascii), strings.ReplaceAll(esc, "/", `\/`)}
	for _, s := range []string{q, js, uri} {
		out = append(out, lowerHex(s))
	}
	return append(out, upperHexEscapes(ascii))
}

func jsonEscape(s string) string {
	var b strings.Builder
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(s) // a string always encodes
	return strings.TrimSuffix(strings.TrimPrefix(strings.TrimSuffix(b.String(), "\n"), `"`), `"`)
}

func asciiEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r < 0x80:
			b.WriteRune(r)
		case r > 0xFFFF:
			r -= 0x10000
			fmt.Fprintf(&b, `\u%04x\u%04x`, 0xD800+(r>>10), 0xDC00+(r&0x3FF))
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
	}
	return b.String()
}

var (
	hexRe     = regexp.MustCompile(`%[0-9A-F]{2}`)
	unicodeRe = regexp.MustCompile(`\\u[0-9a-f]{4}`)
)

func lowerHex(s string) string { return hexRe.ReplaceAllStringFunc(s, strings.ToLower) }

func upperHexEscapes(s string) string {
	return unicodeRe.ReplaceAllStringFunc(s, func(m string) string { return `\u` + strings.ToUpper(m[2:]) })
}

// Line returns s masked, on one line, without control or direction characters, and cut to limit characters. cut reports
// that text is missing at its end. The whole line is masked before it is cut.
func (m *LineMasker) Line(s string, limit int) (out string, cut bool) {
	if len(s) > maskWindow {
		// A value that crosses the end of the window leaves a part shorter than the longest pattern: drop that much.
		s, cut = m.values(s[:maskWindow]), true
		longest := 0
		for _, p := range m.pats {
			longest = max(longest, len(p))
		}
		s = s[:max(0, len(s)-longest)]
	} else {
		s = m.values(s)
	}
	s = strings.ToValidUTF8(s, "\uFFFD")
	s = m.values(plain(s)) // again: a control character inside a value hid it from the first pass
	s = dataRe.ReplaceAllString(s, "data:…")
	s = webAddressRe.ReplaceAllStringFunc(s, cleanAddress)
	s = queryRe.ReplaceAllString(s, "")
	s = namedRe.ReplaceAllString(s, "${1}"+Replacement)
	s = bearerRe.ReplaceAllString(s, "${1} "+Replacement)
	s = jwtRe.ReplaceAllString(s, Replacement)
	s = Text(s, Policy{DetectEmail: true, DetectPhone: true})
	if r := []rune(s); len(r) > limit {
		s, cut = string(r[:limit]), true
	}
	return s, cut
}

// values replaces every stretch covered by values, overlapping ones as one.
func (m *LineMasker) values(s string) string {
	if m.long != nil {
		var b strings.Builder
		from, start, end := 0, -1, -1 // the stretch being collected
		flush := func() {
			if start >= 0 {
				b.WriteString(s[from:start])
				b.WriteString(Replacement)
				from = end
			}
		}
		for _, x := range m.spans(s) {
			if start >= 0 && x[0] <= end {
				end = max(end, x[1])
				continue
			}
			flush()
			start, end = x[0], x[1]
		}
		flush()
		b.WriteString(s[from:])
		s = b.String()
	}
	for _, v := range m.short {
		s = replaceAlone(s, v)
	}
	return s
}

// spans are the places of the patterns in s, by start.
func (m *LineMasker) spans(s string) [][2]int {
	var out [][2]int
	u := int32(0)
	for i := 0; i < len(s); i++ {
		u = m.long.step(u, s[i])
		x := u
		if m.long.pat[x] < 0 {
			x = m.long.dict[x]
		}
		if x >= 0 { // the longest pattern that ends here; the shorter ones lie inside it
			out = append(out, [2]int{i + 1 - len(m.pats[m.long.pat[x]]), i + 1})
		}
	}
	slices.SortFunc(out, func(a, b [2]int) int { return a[0] - b[0] })
	return out
}

func replaceAlone(s, v string) string {
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	var b strings.Builder
	for {
		i := strings.Index(s, v)
		if i < 0 {
			return b.String() + s
		}
		before, _ := utf8.DecodeLastRuneInString(s[:i])
		if i == 0 && b.Len() > 0 {
			before, _ = utf8.DecodeLastRuneInString(b.String())
		}
		after, _ := utf8.DecodeRuneInString(s[i+len(v):])
		b.WriteString(s[:i])
		if (i == 0 && b.Len() == 0 || !word(before)) && (i+len(v) == len(s) || !word(after)) {
			b.WriteString(Replacement)
		} else {
			b.WriteString(v)
		}
		s = s[i+len(v):]
	}
}

// cleanAddress keeps scheme, host and path of a web address; of a file address only the kind and the file's name: the rest
// names the computer's user. (A data address holds content; dataRe keeps only its kind.)
func cleanAddress(a string) string {
	if i := strings.IndexAny(a, "?#"); i >= 0 {
		a = a[:i]
	}
	a = strings.ReplaceAll(a, `\/`, "/") // an address inside JSON text
	scheme, rest, ok := strings.Cut(a, "//")
	if !ok {
		return a
	}
	if strings.EqualFold(scheme, "file:") {
		return scheme + "//…/" + rest[strings.LastIndex(rest, "/")+1:]
	}
	host, path := rest, ""
	if i := strings.IndexByte(rest, '/'); i >= 0 {
		host, path = rest[:i], rest[i:]
	}
	if i := strings.LastIndexByte(host, '@'); i >= 0 {
		host = host[i+1:]
	}
	return scheme + "//" + host + path
}

// plain puts s on one line and drops the characters that could change how a report or a terminal shows it.
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\r' || r == '\t' || r == '\u2028' || r == '\u2029' || r == '\v' || r == '\f':
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r) && r != '\u200c' && r != '\u200d', unicode.Is(unicode.Co, r):
			return -1
		}
		return r
	}, s)
}
