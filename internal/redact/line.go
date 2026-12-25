package redact

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// LineMasker masks text the app under test wrote (a console line) before Fahis stores any of it. It removes what Fahis
// knows (values), also URL-encoded or JSON-escaped, and what has the shape of a secret. It cannot recognise every name,
// token or encoded value.
type LineMasker struct {
	long    patterns // the values as they are and in their encoded forms
	noSpace patterns // the values that hold white space, without it
	short   []string // values of 1 or 2 characters, also encoded: masked only where they stand alone
}

// patterns are searched together. The zero value finds nothing.
type patterns struct {
	auto *acAutomaton
	pats []string // sorted
}

func newPatterns(set map[string]struct{}) patterns {
	p := patterns{pats: slices.Sorted(maps.Keys(set))}
	if len(p.pats) > 0 {
		p.auto = newACAutomaton(p.pats)
	}
	return p
}

func (p patterns) longest() int {
	n := 0
	for _, s := range p.pats {
		n = max(n, len(s))
	}
	return n
}

const (
	// maskWindow is how much of a line is looked at: far more than any report shows of it.
	maskWindow = 16 << 10
	// maxMaskPatterns bounds the automaton. NewLineMasker refuses more: a value left out would be shown.
	maxMaskPatterns = 20000
	// maxDecodings is how often a line is URL-decoded to look for a value in it, maxUnescapings how often JSON's escapes
	// are read.
	maxDecodings   = 3
	maxUnescapings = 2
)

// inQuery is the rest of an address after its ? or #. A quote ends it, unless a letter, a digit or one of &=% follows the
// quote: then it is part of the address (?name=O'Brien&code=1).
const inQuery = `(?:[^\s"'<>` + "`" + `]|["'` + "`" + `][A-Za-z0-9&=%])*`

// moreQuery is what follows a space the page did not encode, up to the last &name=value: it is still the query
// (?q=two words&code=1).
const moreQuery = `(?:[^"'<>?#` + "`" + `]*?&[A-Za-z0-9_.~%\[\]-]+=` + inQuery + `)*`

var (
	// webAddressRe: a user name and password may hold quotes.
	webAddressRe = regexp.MustCompile(`(?i)(?:\b[a-z][a-z0-9+.-]*:)?(?:\\*/){2}(?:[^\s/?#]*@)?(?:[^\s"'<>?#` + "`" + `]*[?#]` + inQuery + moreQuery + `|[^\s"'<>` + "`" + `]+)`)
	fileRe       = regexp.MustCompile(`(?i)\bfile:[/\\]` + inQuery)
	dataRe       = regexp.MustCompile(`(?i)\bdata:(?:[a-z0-9.+-]+\\*/[a-z0-9.+-]+)?[;,]`)
	queryRe      = regexp.MustCompile(`[?#][A-Za-z0-9_.~%\[\]$&;+-]*=` + inQuery + moreQuery)
	// headerRe finds an Authorization or Cookie header without quotes around its value. What follows can be a scheme and
	// a token, or many parts, so the rest of the line goes.
	headerRe = regexp.MustCompile(`(?i)\b((?:(?:proxy[_-]?)?authorization\\*["']?|(?:set[_-]?)?cookie)\s*(?:=>|[:=])\s*)[^\s"'\\].*$`)
	bearerRe = regexp.MustCompile(`(?i)\b(bearer|basic)[\s:]+[A-Za-z0-9._~+/=-]+`)
	jwtRe    = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{5,}(?:\.[A-Za-z0-9_-]*)*`)
	// lineEmailRe is emailRe for every script.
	lineEmailRe = regexp.MustCompile(`[\p{L}\p{M}\p{N}._%+-]+@[\p{L}\p{M}\p{N}.-]+\.[\p{L}\p{M}]{2,}`)
	// linePhoneRe finds a duration as console.timeEnd writes it (first, so that its digits are not taken for a phone
	// number), a phone number with its area code in brackets, one with dots, and any other.
	linePhoneRe = regexp.MustCompile(`(\b[0-9]{1,7}\.[0-9]+ ?m?s\b)` +
		`|(?:\+?[0-9٠-٩۰-۹]{1,5}[ -]?|\+|\B)\([0-9٠-٩۰-۹]{1,5}\)[ -]?[0-9٠-٩۰-۹](?:[0-9٠-٩۰-۹ -]{3,}[0-9٠-٩۰-۹])` +
		`|(?:\+|\b0|٠|۰)[0-9٠-٩۰-۹]{1,4}(?:\.[0-9٠-٩۰-۹]{2,4}){2,4}` +
		`|` + phoneRe.String())
	// cutPartRe is the end of a line that was cut there, back to a character that ends an address, an email or a number.
	cutPartRe = regexp.MustCompile(`(?:[ ()+0-9٠-٩۰-۹-]*[0-9٠-٩۰-۹(+][ ()0-9٠-٩۰-۹-]*|[^\s"'<>,;…\]]+)$`)
	// namedRe finds name=value, name: value and "name":"value"; a quoted value ends at its quote (an escaped quote does
	// not end it; the third form is JSON inside JSON), any other at a space, comma, semicolon or closing bracket.
	namedRe = regexp.MustCompile(`(?i)([A-Za-z0-9_.-]*(?:token|passw(?:or)?d|passphrase|pwd|secret|authorization|api[_-]?key|session[_-]?id|credential|cookie|otp|pin[_-]?code)[A-Za-z0-9_-]*\\*["']?\s*(?:=>|[:=])\s*)` +
		`(?:"(?:[^"\\]|\\.)*(?:"|$)|'(?:[^'\\]|\\.)*(?:'|$)|\\"(?:[^"\\]|\\\\\\"|\\[^"])*(?:\\?"|$)|(?:(?:bearer|basic)\s+)?(?:\[REDACTED\]|[^\s,;&)}\]])+)`)
)

// NewLineMasker builds a masker for values (duplicates and empty ones are ignored). Too many values are an error: the
// caller must then show no line at all.
func NewLineMasker(values []string) (*LineMasker, error) {
	m := &LineMasker{}
	long, noSpace := map[string]struct{}{}, map[string]struct{}{}
	for _, v := range values {
		for _, w := range []string{v, strings.TrimSpace(v)} {
			switch n := utf8.RuneCountInString(w); {
			case n == 0:
			case n <= 2:
				for _, f := range slices.Concat(jsonForms(w), urlForms(w), escapedForms(w)) {
					if !slices.Contains(m.short, f) {
						m.short = append(m.short, f)
					}
				}
			default:
				for _, f := range jsonForms(w) {
					long[f] = struct{}{}
					d := decoded(f)
					if utf8.RuneCountInString(d) > 2 {
						long[d] = struct{}{}
					}
					if k, changed := withoutSpace(newView(d)); changed && utf8.RuneCountInString(k.text) > 2 {
						noSpace[k.text] = struct{}{}
					}
				}
			}
		}
		if len(long)+len(noSpace) > maxMaskPatterns {
			return nil, fmt.Errorf("more than %d values to mask", maxMaskPatterns)
		}
	}
	m.long, m.noSpace = newPatterns(long), newPatterns(noSpace)
	return m, nil
}

// jsonForms are v and the ways JSON text writes it: escaped once and twice, with the characters outside ASCII as they are
// or as \uXXXX.
func jsonForms(v string) []string {
	esc := jsonEscape(v)
	ascii := asciiEscape(esc)
	return []string{v, esc, jsonEscape(esc), ascii, jsonEscape(ascii), upperHexEscapes(ascii), strings.ReplaceAll(esc, "/", `\/`)}
}

// escapedForms are v with its ASCII signs as \uXXXX, as some JSON writers do for < > & ' " and +. Only a value too short to
// be looked for in an unescaped line needs them.
func escapedForms(v string) []string {
	var b strings.Builder
	for _, r := range v {
		if r > ' ' && r < 0x7f && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			fmt.Fprintf(&b, `\u%04x`, r)
		} else {
			b.WriteRune(r)
		}
	}
	return []string{b.String(), upperHexEscapes(b.String())}
}

// urlForms are the ways an address writes v, with both cases of the hex digits. Only a value too short to be looked for
// in a decoded line needs them.
func urlForms(v string) []string {
	q := url.QueryEscape(v)
	return []string{q, lowerHex(q), url.PathEscape(v), lowerHex(url.PathEscape(v))}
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
		n := max(m.long.longest(), 3*m.noSpace.longest())
		if strings.Contains(s, "%") {
			n *= 7 // a byte URL-encoded maxDecodings times
		}
		if strings.Contains(s, `\`) {
			n *= 7 // a byte as \\u00XX
		}
		s = s[:max(0, len(s)-n)]
	} else {
		s = m.values(s)
	}
	s = strings.ToValidUTF8(s, "\uFFFD")
	s = m.values(plain(s)) // again: a control character inside a value hid it from the first pass
	if len(s) > maskWindow {
		s, cut = strings.ToValidUTF8(s[:maskWindow], ""), true
	}
	s = maskData(s)
	s = fileRe.ReplaceAllStringFunc(s, cleanFile)
	s = webAddressRe.ReplaceAllStringFunc(s, cleanAddress)
	s = queryRe.ReplaceAllString(s, "")
	s = headerRe.ReplaceAllString(s, "${1}"+Replacement)
	s = namedRe.ReplaceAllString(s, "${1}"+Replacement)
	s = bearerRe.ReplaceAllString(s, "${1} "+Replacement)
	s = jwtRe.ReplaceAllString(s, Replacement)
	s = lineEmailRe.ReplaceAllString(s, Replacement)
	s = maskPhones(s)
	if r := []rune(s); len(r) > limit {
		s, cut = string(r[:limit]), true
	} else if cut { // the end of the window shows, perhaps with a part of an address or a number
		s = cutPartRe.ReplaceAllString(s, "")
	}
	return s, cut
}

// maskPhones replaces phone numbers of 8 digits or more; a duration stays.
func maskPhones(s string) string {
	var b strings.Builder
	from := 0
	for _, p := range linePhoneRe.FindAllStringSubmatchIndex(s, -1) {
		if p[2] >= 0 || countDigits(s[p[0]:p[1]]) < 8 {
			continue
		}
		b.WriteString(s[from:p[0]] + Replacement)
		from = p[1]
	}
	return b.String() + s[from:]
}

// values replaces every stretch covered by values, overlapping ones as one. It looks at the line as it is, URL-decoded
// (the browser, encodeURI and encodeURIComponent each leave other characters as they are), with JSON's escapes read (each
// JSON writer escapes other characters), and without white space (an element's text is read with its spaces collapsed; the
// page may log it as it stands in the page).
func (m *LineMasker) values(s string) string {
	if m.long.auto != nil {
		var spans [][2]int
		look := func(v view) {
			spans = m.long.spans(v, spans)
			spans = m.noSpaceSpans(v, spans)
		}
		escaped, changed := newView(s), true
		for i := 0; changed && i <= maxUnescapings; i++ {
			look(escaped)
			v := escaped
			for range maxDecodings {
				d, more := urlDecoded(v)
				if !more {
					break
				}
				v = d
				look(v)
				if i == 0 { // JSON text inside an address
					if u, ok := unescaped(v); ok {
						look(u)
					}
				}
			}
			escaped, changed = unescaped(escaped)
		}
		slices.SortFunc(spans, func(a, b [2]int) int { return a[0] - b[0] })
		var b strings.Builder
		from, start, end := 0, -1, -1 // the stretch being collected
		flush := func() {
			if start >= 0 {
				b.WriteString(s[from:start])
				b.WriteString(Replacement)
				from = end
			}
		}
		for _, x := range spans {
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

func (m *LineMasker) noSpaceSpans(v view, out [][2]int) [][2]int {
	if m.noSpace.auto == nil {
		return out
	}
	k, _ := withoutSpace(v)
	return m.noSpace.spans(k, out)
}

// spans adds the places of the patterns in v, as places in the line v was made from.
func (p patterns) spans(v view, out [][2]int) [][2]int {
	u := int32(0)
	for i := 0; i < len(v.text); i++ {
		u = p.auto.step(u, v.text[i])
		x := u
		if p.auto.pat[x] < 0 {
			x = p.auto.dict[x]
		}
		if x >= 0 { // the longest pattern that ends here; the shorter ones lie inside it
			out = append(out, [2]int{v.start(i + 1 - len(p.pats[p.auto.pat[x]])), v.end(i)})
		}
	}
	return out
}

// view is a line read in another way: byte i of text stands for the bytes from[i] to to[i] of the line. Without from and to
// it is the line itself.
type view struct {
	text     string
	from, to []int
}

func newView(s string) view { return view{text: s} }

func (v view) start(i int) int {
	if v.from == nil {
		return i
	}
	return v.from[i]
}

func (v view) end(i int) int {
	if v.to == nil {
		return i + 1
	}
	return v.to[i]
}

// urlDecoded replaces every %XX of v once.
func urlDecoded(v view) (view, bool) {
	if !hexPairRe.MatchString(v.text) {
		return v, false
	}
	var out view
	text := make([]byte, 0, len(v.text))
	for i := 0; i < len(v.text); i++ {
		c, last := v.text[i], i
		if c == '%' && i+2 < len(v.text) {
			if n, err := strconv.ParseUint(v.text[i+1:i+3], 16, 8); err == nil {
				c, last = byte(n), i+2
			}
		}
		text = append(text, c)
		out.from, out.to = append(out.from, v.start(i)), append(out.to, v.end(last))
		i = last
	}
	out.text = string(text)
	return out, true
}

// unescaped replaces every escape of a JSON string in v once.
func unescaped(v view) (view, bool) {
	if strings.IndexByte(v.text, '\\') < 0 {
		return v, false
	}
	var out view
	text := make([]byte, 0, len(v.text))
	changed := false
	for i := 0; i < len(v.text); {
		r, n := unescapeAt(v.text[i:])
		if n == 0 {
			text = append(text, v.text[i])
			out.from, out.to = append(out.from, v.start(i)), append(out.to, v.end(i))
			i++
			continue
		}
		changed = true
		from, to := v.start(i), v.end(i+n-1)
		for range utf8.RuneLen(r) {
			out.from, out.to = append(out.from, from), append(out.to, to)
		}
		text = utf8.AppendRune(text, r)
		i += n
	}
	out.text = string(text)
	return out, changed
}

// unescapeAt reads the escape s starts with; n is its length, 0 for none.
func unescapeAt(s string) (r rune, n int) {
	if len(s) < 2 || s[0] != '\\' {
		return 0, 0
	}
	switch s[1] {
	case '"', '\\', '/', '\'':
		return rune(s[1]), 2
	case 'n':
		return '\n', 2
	case 'r':
		return '\r', 2
	case 't':
		return '\t', 2
	case 'u':
		r, ok := hex4(s[2:])
		if !ok {
			return 0, 0
		}
		if !utf16.IsSurrogate(r) {
			return r, 6
		}
		if len(s) >= 8 && s[6] == '\\' && s[7] == 'u' {
			if low, ok := hex4(s[8:]); ok {
				if r := utf16.DecodeRune(r, low); r != unicode.ReplacementChar {
					return r, 12
				}
			}
		}
	}
	return 0, 0
}

func hex4(s string) (rune, bool) {
	if len(s) < 4 {
		return 0, false
	}
	n, err := strconv.ParseUint(s[:4], 16, 16)
	return rune(n), err == nil
}

// decoded is s URL-decoded as often as a line is.
func decoded(s string) string {
	v := newView(s)
	for range maxDecodings {
		d, changed := urlDecoded(v)
		if !changed {
			break
		}
		v = d
	}
	return v.text
}

// withoutSpace leaves out white space and characters without a width (spaceAt).
func withoutSpace(v view) (view, bool) {
	var out view
	text := make([]byte, 0, len(v.text))
	for i := 0; i < len(v.text); {
		if n := spaceAt(v.text[i:]); n > 0 {
			i += n
			continue
		}
		text = append(text, v.text[i])
		out.from, out.to = append(out.from, v.start(i)), append(out.to, v.end(i))
		i++
	}
	if len(text) == len(v.text) {
		return v, false
	}
	out.text = string(text)
	return out, true
}

// spaceAt is the length of the white space s starts with, 0 for none: also + (a space in an address), \n, \r, \t and
// \u00a0 as JSON writes them, and characters without a width.
func spaceAt(s string) int {
	switch c := s[0]; {
	case c == ' ' || c == '+' || c >= '\t' && c <= '\r':
		return 1
	case c == '\\':
		rest := strings.TrimLeft(s, `\`)
		n := len(s) - len(rest)
		if rest != "" && strings.IndexByte("nrt", rest[0]) >= 0 {
			return n + 1
		}
		if len(rest) >= 5 && strings.EqualFold(rest[:5], "u00a0") {
			return n + 5
		}
	case c >= utf8.RuneSelf:
		if r, n := utf8.DecodeRuneInString(s); unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) {
			return n
		}
	}
	return 0
}

var hexPairRe = regexp.MustCompile(`%[0-9A-Fa-f]{2}`)

func replaceAlone(s, v string) string {
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	var b strings.Builder
	written := utf8.RuneError // the last character in b
	for {
		i := strings.Index(s, v)
		if i < 0 {
			return b.String() + s
		}
		before, _ := utf8.DecodeLastRuneInString(s[:i])
		if i == 0 && b.Len() > 0 {
			before = written
		}
		after, _ := utf8.DecodeRuneInString(s[i+len(v):])
		b.WriteString(s[:i])
		if (i == 0 && b.Len() == 0 || !word(before)) && (i+len(v) == len(s) || !word(after)) {
			b.WriteString(Replacement)
			written = ']'
		} else {
			b.WriteString(v)
			written, _ = utf8.DecodeLastRuneInString(v)
		}
		s = s[i+len(v):]
	}
}

// cleanFile keeps the kind of a file address and the file's name: the rest names the computer's user.
func cleanFile(a string) string {
	if i := strings.IndexAny(a, "?#"); i >= 0 {
		a = a[:i]
	}
	return a[:len("file:")] + "//…/" + a[strings.LastIndexAny(a, `/\`)+1:]
}

// cleanAddress keeps scheme, host and path of a web address. (A data address holds content; dataRe keeps only its kind.)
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
		return a // cleanFile was here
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

// maskData keeps only the kind of a data address: the rest is content. Directly after a quote the address ends at that
// quote, anywhere else at white space.
func maskData(s string) string {
	var b strings.Builder
	for {
		p := dataRe.FindStringIndex(s)
		if p == nil {
			return b.String() + s
		}
		rest := s[p[1]:]
		n := strings.IndexFunc(rest, unicode.IsSpace)
		if p[0] > 0 && strings.IndexByte("\"'`", s[p[0]-1]) >= 0 {
			n = strings.IndexByte(rest, s[p[0]-1])
		}
		if n < 0 {
			n = len(rest)
		}
		b.WriteString(s[:p[0]] + "data:…")
		s = rest[n:]
	}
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
