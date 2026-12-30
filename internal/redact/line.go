package redact

import (
	"encoding/json"
	"fmt"
	"maps"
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
	long    patterns          // the values as they are and in their encoded forms
	noSpace patterns          // the values that hold white space, without it
	short   patterns          // values of 1 or 2 characters: masked only where they stand alone
	secrets *strings.Replacer // see HideSecrets; nil without any
}

// patterns are searched together. The zero value finds nothing.
type patterns struct {
	auto  *acAutomaton
	pats  []string // sorted
	depth []int32  // of the automaton's nodes: how many bytes of a pattern were read
}

func newPatterns(set map[string]struct{}) patterns {
	p := patterns{pats: slices.Sorted(maps.Keys(set))}
	if len(p.pats) > 0 {
		a := newACAutomaton(p.pats)
		p.auto, p.depth = a, make([]int32, len(a.fail))
		for u := range p.depth { // a node comes before its children
			for k := a.childStart[u]; k < a.childStart[u+1]; k++ {
				p.depth[a.targets[k]] = p.depth[u] + 1
			}
		}
	}
	return p
}

const (
	// maskWindow is how much of a line is looked at: far more than any report shows of it.
	maskWindow = 16 << 10
	// maskMargin is the end of the window that is read but never shown: more than one character takes in any encoding.
	maskMargin = 256
	// maxCutPart is the longest address, email or number that is looked for at the end of a cut line. With more than that
	// after what is shown, none of them reaches it.
	maxCutPart = 4 << 10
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
	// number), a phone number with its area code in brackets, one with dots (after + or 0, or as 415.555.2671), and any
	// other.
	linePhoneRe = regexp.MustCompile(`(\b[0-9]{1,7}\.[0-9]+ ?m?s\b)` +
		`|(?:\+?[0-9٠-٩۰-۹]{1,5}[ -]?|\+|\B)\([0-9٠-٩۰-۹]{1,5}\)[ -]?[0-9٠-٩۰-۹](?:[0-9٠-٩۰-۹ -]{3,}[0-9٠-٩۰-۹])` +
		`|(?:\+|\b0|٠|۰)[0-9٠-٩۰-۹]{1,4}(?:\.[0-9٠-٩۰-۹]{2,4}){2,4}` +
		`|\b[0-9]{3}\.[0-9]{3}\.[0-9]{4}\b|[٠-٩۰-۹]{3}\.[٠-٩۰-۹]{3}\.[٠-٩۰-۹]{4}` +
		`|` + phoneRe.String())
	// cutPartRe is the end of a line that was cut there: a number with its spaces, or the last word.
	cutPartRe = regexp.MustCompile(`(?:[ ()+0-9٠-٩۰-۹-]*[0-9٠-٩۰-۹(+][ ()0-9٠-٩۰-۹-]*|\S+)$`)
	// namedRe finds name=value, name: value and "name":"value"; a quoted value ends at its quote (an escaped quote does
	// not end it; the third form is JSON inside JSON), any other at a space, comma, semicolon or closing bracket.
	namedRe = regexp.MustCompile(`(?i)([A-Za-z0-9_.-]*(?:token|passw(?:or)?d|passphrase|pwd|secret|authorization|api[_-]?key|session[_-]?id|credential|cookie|otp|pin[_-]?code)[A-Za-z0-9_-]*\\*["']?\s*(?:=>|[:=])\s*)` +
		`(?:"(?:[^"\\]|\\.)*(?:"|$)|'(?:[^'\\]|\\.)*(?:'|$)|\\"(?:[^"\\]|\\\\\\"|\\[^"])*(?:\\?"|$)|(?:(?:bearer|basic)\s+)?(?:\[REDACTED\]|[^\s,;&)}\]])+)`)
)

// NewLineMasker builds a masker for values (duplicates and empty ones are ignored). Too many values are an error: the
// caller must then show no line at all.
func NewLineMasker(values []string) (*LineMasker, error) {
	m := &LineMasker{}
	long, noSpace, short := map[string]struct{}{}, map[string]struct{}{}, map[string]struct{}{}
	for _, v := range values {
		for _, w := range []string{v, strings.TrimSpace(v)} {
			switch n := utf8.RuneCountInString(w); {
			case n == 0:
			case n <= 2:
				short[w] = struct{}{}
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
		if len(long)+len(noSpace)+len(short) > maxMaskPatterns {
			return nil, fmt.Errorf("more than %d values to mask", maxMaskPatterns)
		}
	}
	m.long, m.noSpace, m.short = newPatterns(long), newPatterns(noSpace), newPatterns(short)
	return m, nil
}

// HideSecrets makes the masker also replace secrets wherever they stand in a masked line, as Text does it for the whole
// report: inside a word, or where a removed part brought two halves together. Line does it before the cut, so that neither
// the length of a secret nor a part of one shows there.
func (m *LineMasker) HideSecrets(secrets []string) {
	m.secrets = nil
	if s := nonEmptySortedSecrets(secrets); len(s) > 0 {
		m.secrets = strings.NewReplacer(append([]string{Replacement, Replacement}, secretPairs(s)...)...) // a mark stays whole
	}
}

// Secrets returns s with the values of HideSecrets replaced, and nothing else.
func (m *LineMasker) Secrets(s string) string {
	if m.secrets == nil {
		return s
	}
	return m.secrets.Replace(s)
}

// jsonForms are v and the ways JSON text writes it: escaped once and twice, with the characters outside ASCII as they are
// or as \uXXXX.
func jsonForms(v string) []string {
	esc := jsonEscape(v)
	ascii := asciiEscape(esc)
	return []string{v, esc, jsonEscape(esc), ascii, jsonEscape(ascii), upperHexEscapes(ascii), strings.ReplaceAll(esc, "/", `\/`)}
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

var unicodeRe = regexp.MustCompile(`\\u[0-9a-f]{4}`)

func upperHexEscapes(s string) string {
	return unicodeRe.ReplaceAllStringFunc(s, func(m string) string { return `\u` + strings.ToUpper(m[2:]) })
}

// Line returns s masked, on one line, without control or direction characters, and cut to limit characters. cut reports
// that text is missing at its end. The whole line is masked before it is cut.
func (m *LineMasker) Line(s string, limit int) (out string, cut bool) { return m.line(s, false, limit) }

// CutLine is Line for text that Known cut: what stands at its end can be a part of something.
func (m *LineMasker) CutLine(s string, limit int) (out string, cut bool) {
	return m.line(s, true, limit)
}

func (m *LineMasker) line(s string, cut bool, limit int) (string, bool) {
	s, cut = m.known(s, cut, plain)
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
	s = m.Secrets(maskPhones(s))
	shown := len(s) // the bytes of its first limit characters
	if r := []rune(s); len(r) > limit {
		shown = len(string(r[:limit]))
	}
	if cut && len(s)-shown <= maxCutPart { // the end of the window shows, perhaps with a part of an address or a number
		if p := cutPartRe.FindStringIndex(s); p != nil && s[p[0]:] != Replacement && s[p[0]:] != dataMark {
			s = s[:p[0]]
		}
	}
	if len(s) > shown {
		s, cut = s[:shown], true
	}
	return s, cut
}

// Known returns s without the known values, its lines as they are. It is for text that is taken apart before Line sees the
// parts, which a value can lie across. cut reports that s was very long and only its first part is returned; when that is
// shown, it is for CutLine.
func (m *LineMasker) Known(s string) (out string, cut bool) { return m.known(s, false, visible) }

// Shows reports whether s holds a known value, by the rules of Known. Text too long to look at whole counts as if it did.
func (m *LineMasker) Shows(s string) bool {
	if s == "" {
		return false
	}
	out, cut := m.Known(s)
	return cut || out != visible(strings.ToValidUTF8(s, "\uFFFD")) // what Known returns when it replaces nothing
}

// known replaces the known values in s and applies clean, which drops characters. cut says that s was cut at its end, and
// reports that it was, or now is because it is longer than the window: no part of a known value is at the end then.
func (m *LineMasker) known(s string, cut bool, clean func(string) string) (string, bool) {
	end := -1
	if len(s) > maskWindow {
		s, cut = m.values(s[:maskWindow], maskWindow-maskMargin), true
		s = splitEscapeRe.ReplaceAllString(s, "")
		for len(s) > 0 && !utf8.FullRuneInString(s[lastRune(s):]) {
			s = s[:lastRune(s)]
		}
	} else {
		s = m.values(s, -1)
	}
	s = clean(strings.ToValidUTF8(s, "\uFFFD"))
	if cut {
		s = splitEscapeRe.ReplaceAllString(s, "") // again: a dropped character hid the escape
		end = len(s)
	}
	return m.values(s, end), cut // again: a dropped character inside a value hid it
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
//
// end is -1 for a whole line. Otherwise s goes on, and only what is before end is returned, without the start of a value
// that is not complete there.
func (m *LineMasker) values(s string, end int) string {
	stop := len(s)
	if end >= 0 {
		stop = end
	}
	upTo := stop
	var spans [][2]int
	look := func(v view) {
		k := v
		if m.noSpace.auto != nil {
			k, _ = withoutSpace(v)
		}
		for _, x := range []struct {
			p     patterns
			v     view
			alone bool
		}{{m.long, v, false}, {m.noSpace, k, false}, {m.short, v, true}} {
			var open int
			spans, open = x.p.spans(x.v, x.alone, upTo, spans)
			if end >= 0 {
				stop = min(stop, open)
			}
		}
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
				u, ok := unescaped(v)
				for n := 0; ok && n < maxUnescapings; n++ {
					look(u)
					u, ok = unescaped(u)
				}
			}
		}
		escaped, changed = unescaped(escaped)
	}
	slices.SortFunc(spans, func(a, b [2]int) int { return a[0] - b[0] })
	var b strings.Builder
	from := 0 // everything before it is written or replaced
	for i := 0; i < len(spans) && spans[i][0] < stop; {
		start, last := spans[i][0], spans[i][1]
		for i++; i < len(spans) && spans[i][0] <= last; i++ {
			last = max(last, spans[i][1])
		}
		b.WriteString(s[from:start])
		b.WriteString(Replacement)
		from = last
	}
	if from < stop {
		b.WriteString(s[from:stop])
	}
	return b.String()
}

// spans adds the places of the patterns in v that begin before end, as places in the line v was made from; alone leaves out
// those with a letter or a digit beside them. open is where a pattern begins that is not complete at end, or end.
func (p patterns) spans(v view, alone bool, end int, out [][2]int) (_ [][2]int, open int) {
	if p.auto == nil {
		return out, end
	}
	u, last := int32(0), -1
	for i := 0; i < len(v.text) && v.start(i) < end; i++ {
		u, last = p.auto.step(u, v.text[i]), i
		x := u
		if p.auto.pat[x] < 0 {
			x = p.auto.dict[x]
		}
		for x >= 0 {
			from := i + 1 - len(p.pats[p.auto.pat[x]])
			if !alone || standsAlone(v.text, from, i+1) {
				out = append(out, [2]int{v.start(from), v.end(i)})
				break // the longest pattern that ends here; the shorter ones lie inside it
			}
			x = p.auto.dict[x]
		}
	}
	if d := int(p.depth[u]); d > 0 {
		return out, v.start(last + 1 - d)
	}
	return out, end
}

// standsAlone reports whether no letter or digit is beside s[from:to].
func standsAlone(s string, from, to int) bool {
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	before, _ := utf8.DecodeLastRuneInString(s[:from])
	after, _ := utf8.DecodeRuneInString(s[to:])
	return !word(before) && !word(after)
}

// splitEscapeRe is a run of escapes at the end of a line that was cut there: the last one can be a part.
var splitEscapeRe = regexp.MustCompile(`(?:(?:%[0-9A-Fa-f]*|\\+)+(?:u[0-9A-Fa-f]{0,4})?)+$`)

// lastRune is where the last character of s, or what there is of it, begins.
func lastRune(s string) int {
	i := len(s) - 1
	for i > 0 && i > len(s)-utf8.UTFMax && !utf8.RuneStart(s[i]) {
		i--
	}
	return i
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
	case 'b':
		return '\b', 2
	case 'f':
		return '\f', 2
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
		for run := true; run; run = v.text[i-1] == '\\' && i < len(v.text) && v.text[i] == '\\' { // backslashes together
			text = append(text, v.text[i])
			out.from, out.to = append(out.from, v.start(i)), append(out.to, v.end(i))
			i++
		}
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

// cleanFile keeps the kind of a file address and the file's name: the rest names the computer's user.
func cleanFile(a string) string {
	if i := strings.IndexAny(a, "?#"); i >= 0 {
		a = a[:i]
	}
	return a[:len("file:")] + "//…/" + a[strings.LastIndexAny(a, `/\`)+1:]
}

var escapedSlashRe = regexp.MustCompile(`\\+/`)

// cleanAddress keeps scheme, host and path of a web address. (A data address holds content; dataRe keeps only its kind.)
func cleanAddress(a string) string {
	if i := strings.IndexAny(a, "?#"); i >= 0 {
		a = a[:i]
	}
	a = escapedSlashRe.ReplaceAllString(a, "/") // an address inside JSON text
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

// dataMark stands for a data address.
const dataMark = "data:…"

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
		b.WriteString(s[:p[0]] + dataMark)
		s = rest[n:]
	}
}

// plain puts s on one line and drops the characters that could change how a report or a terminal shows it.
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		if lineBreak(r) {
			return ' '
		}
		return r
	}, visible(s))
}

func lineBreak(r rune) bool { return r >= '\t' && r <= '\r' || r == '\u2028' || r == '\u2029' }

// visible drops the characters that could change how a report or a terminal shows s, except those that break lines.
func visible(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case lineBreak(r):
			return r
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r) && r != '\u200c' && r != '\u200d', unicode.Is(unicode.Co, r):
			return -1
		}
		return r
	}, s)
}
