// Package redact removes sensitive values before output. Replacement is [REDACTED], without length or hash.
package redact

import (
	"bytes"
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// Replacement is the fixed redaction placeholder, without length or hash.
const Replacement = "[REDACTED]"

// Policy configures element, text and stream redaction.
type Policy struct {
	SensitiveIDs    []string // compared exactly with Element.ResourceID and Element.AccessibilityID
	SensitiveLabels []string // compared after NFC with Element.Name (and FullName)
	SecretValues    []string // explicit secret values; empty strings ignored
	DetectEmail     bool
	DetectPhone     bool
}

var (
	emailRe = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	phoneRe = regexp.MustCompile(`\+?[0-9٠-٩۰-۹](?:[0-9٠-٩۰-۹ -]{6,}[0-9٠-٩۰-۹])`)
	// dateRe is a date of this century as tags, folders and logs write it. Only this form is told from a phone number:
	// 20261220 and ٢٠٢٦-١٢-٢٠ stay masked (masking too much is better than a leak).
	dateRe = regexp.MustCompile(`^20[0-9]{2}-(?:0[1-9]|1[0-2])-(?:0[1-9]|[12][0-9]|3[01])$`)
)

// maxEdges bounds the value-to-receiver containment edges Elements indexes; above it Elements fails with
// errcode.ResourceLimit and rewrites nothing.
const maxEdges = 1_000_000

// Receiver groups: the fields of one element scanned for contained values.
const (
	grpResourceID      = iota // ResourceID and Identity.ResourceID
	grpAccessibilityID        // AccessibilityID and Identity.AccessibilityID
	grpClass                  // Identity.Class
	grpIdentityName           // Identity.Name
	grpIdentityText           // Identity.Text
	grpName                   // Name and FullName
	grpText                   // Text and FullText
	numGroups
)

// closureStats counts closure work (tests).
type closureStats struct {
	edges        int // value-to-receiver edges indexed
	edgesVisited int // edges followed during propagation
}

// Elements marks and redacts in place. Returns the number of redacted elements.
//
// Sensitivity is computed to a fixed point before any value is rewritten (SPEC §17.2). Sources: secure metadata
// (Element.Sensitive), configured SensitiveIDs and SensitiveLabels, retained ancestry, and exposure of a value
// collected from a sensitive element: an element whose Name/FullName, Text/FullText, identity Name/Text evidence or
// ResourceID/AccessibilityID contains such a value (exact substring, the rule explicit secrets use) becomes
// sensitive. Each newly sensitive element contributes its original text values and marks its descendants; each
// element enters the sensitive state once.
//
// Containment is indexed once: an Aho-Corasick automaton over every distinct original text value (and the explicit
// secrets) is run once over each element's Name, Text, IDs and identity evidence, giving value -> receiver edges;
// propagation follows each edge at most once. More than maxEdges edges fail with errcode.ResourceLimit before
// anything is rewritten (never a partial result).
//
// Rewrite: sensitive text becomes Replacement; Name/FullName containing a collected value or an explicit secret is
// replaced on every element (unrelated labels such as "Password" survive); IDs containing a collected value or an
// explicit secret are replaced, their identity evidence cleared and IDRedacted set; Identity.Class, Identity.Name
// and Identity.Text containing one are cleared. Finally every element's Identity.AncestorPath is rebuilt from its
// sanitized retained ancestors.
func Elements(els []distiller.Element, p Policy) (int, error) {
	return elements(els, p, nil)
}

// ElementsSeen is Elements and calls seen once for each value step 2 collected.
func ElementsSeen(els []distiller.Element, p Policy, seen func(string)) (int, error) {
	return elementsSeen(els, p, nil, seen)
}

func elements(els []distiller.Element, p Policy, st *closureStats) (int, error) {
	return elementsSeen(els, p, st, nil)
}

func elementsSeen(els []distiller.Element, p Policy, st *closureStats, seen func(string)) (int, error) {
	if len(els) == 0 {
		return 0, nil
	}
	n := len(els)

	idSet := make(map[string]struct{}, len(p.SensitiveIDs))
	for _, id := range p.SensitiveIDs {
		if id != "" {
			idSet[id] = struct{}{}
		}
	}

	labelSet := make(map[string]struct{}, len(p.SensitiveLabels))
	for _, lbl := range p.SensitiveLabels {
		if lbl != "" {
			labelSet[norm.NFC.String(lbl)] = struct{}{}
		}
	}

	secrets := nonEmptySortedSecrets(p.SecretValues)
	secretSet := make(map[string]struct{}, len(secrets))
	for _, s := range secrets {
		secretSet[s] = struct{}{}
	}

	// Retained children per element.
	children := make([][]int, n)
	for i := range els {
		if pi := els[i].ParentIndex; validParent(pi, i, n) {
			children[pi] = append(children[pi], i)
		}
	}

	// Containment index: patterns are every value that can be collected (original Text/FullText/Identity.Text)
	// plus the explicit secrets; edges pattern -> receiver (element*numGroups + group).
	pidOf := make(map[string]int32)
	var pats []string
	addPat := func(v string) {
		if v == "" || v == Replacement {
			return
		}
		if _, ok := pidOf[v]; !ok {
			pidOf[v] = 0
			pats = append(pats, v)
		}
	}
	for i := range els {
		el := &els[i]
		addPat(el.Text)
		addPat(el.FullText)
		addPat(el.Identity.Text)
	}
	for _, s := range secrets {
		addPat(s)
	}
	sort.Strings(pats)
	for k, v := range pats {
		pidOf[v] = int32(k)
	}
	edgeStart, edgeRecv, err := indexEdges(els, pats)
	if err != nil {
		return 0, err
	}
	if st != nil {
		st.edges = len(edgeRecv)
	}

	sensitive := make([]bool, n)
	var queue []int
	mark := func(i int) {
		if !sensitive[i] {
			sensitive[i] = true
			queue = append(queue, i)
		}
	}

	// 1. Direct sources: secure metadata, configured IDs, configured labels (NFC).
	for i := range els {
		el := &els[i]
		switch {
		case el.Sensitive:
			mark(i)
		case inSet(idSet, el.ResourceID), inSet(idSet, el.AccessibilityID):
			mark(i)
		case len(labelSet) > 0 && el.Name != "" && inSet(labelSet, norm.NFC.String(el.Name)):
			mark(i)
		case len(labelSet) > 0 && el.FullName != "" && inSet(labelSet, norm.NFC.String(el.FullName)):
			mark(i)
		case len(secrets) > 0 && (containsAny(el.Text, secrets) || containsAny(el.FullText, secrets) ||
			containsAny(el.Identity.Text, secrets) || containsAny(el.Name, secrets) || containsAny(el.FullName, secrets) ||
			containsAny(el.Identity.Name, secrets)):
			// An element showing an explicit secret value is sensitive: its bounds are masked in screenshots and
			// its descendants and exposures follow (SPEC §17.2, §17.3).
			mark(i)
		}
	}

	// 2. Closure (worklist): descendants, and containment of a collected value in another element's Name, Text,
	// identity Name/Text evidence or IDs over the indexed edges. Each element is processed once, each value collected
	// once, so each edge is followed at most once.
	values := make(map[string]struct{})
	collected := make([]bool, len(pats))
	for len(queue) > 0 {
		i := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		for _, c := range children[i] {
			mark(c)
		}
		el := &els[i]
		for _, v := range [...]string{el.Text, el.FullText, el.Identity.Text} {
			if v == "" || v == Replacement {
				continue
			}
			if _, ok := values[v]; ok {
				continue
			}
			values[v] = struct{}{}
			pid := pidOf[v]
			collected[pid] = true
			for _, r := range edgeRecv[edgeStart[pid]:edgeStart[pid+1]] {
				if st != nil {
					st.edgesVisited++
				}
				if int(r)%numGroups != grpClass {
					mark(int(r) / numGroups)
				}
			}
		}
	}
	if seen != nil {
		for v := range values {
			seen(v)
		}
	}

	// Receiver groups holding a collected value or an explicit secret.
	hit := make([]uint8, n)
	for pid := range pats {
		if !collected[pid] && !inSet(secretSet, pats[pid]) {
			continue
		}
		for _, r := range edgeRecv[edgeStart[pid]:edgeStart[pid+1]] {
			hit[int(r)/numGroups] |= 1 << (int(r) % numGroups)
		}
	}

	// 3. Rewrite.
	redacted := make([]bool, n)
	for i := range els {
		el := &els[i]
		if hit[i]&(1<<grpName|1<<grpIdentityName) != 0 {
			el.Name = Replacement
			el.FullName = ""
			el.Identity.Name = ""
			redacted[i] = true
		}
		if sensitive[i] {
			redacted[i] = true
			el.Sensitive = true
			if el.Text != "" || el.FullText != "" {
				el.Text = Replacement
				el.FullText = ""
			}
			el.HasBidiControls = false
			el.MixedScript = false
			el.Truncated = false
			el.Identity.Text = ""
			el.Identity.Name = ""
		}
		if hit[i]&(1<<grpResourceID) != 0 {
			el.ResourceID = Replacement
			el.IDRedacted = true
			el.Identity.ResourceID = ""
			redacted[i] = true
		}
		if hit[i]&(1<<grpAccessibilityID) != 0 {
			el.AccessibilityID = Replacement
			el.IDRedacted = true
			el.Identity.AccessibilityID = ""
			redacted[i] = true
		}
	}

	// 4. Explicit secret values inside Name and Text of every element.
	if len(secrets) > 0 {
		for i := range els {
			el := &els[i]
			if containsAny(el.Name, secrets) || containsAny(el.FullName, secrets) || containsAny(el.Identity.Name, secrets) {
				el.Name = Replacement
				el.FullName = ""
				el.Identity.Name = ""
				redacted[i] = true
			}
			if containsAny(el.Text, secrets) || containsAny(el.FullText, secrets) || containsAny(el.Identity.Text, secrets) {
				el.Text = Replacement
				el.FullText = ""
				el.Identity.Text = ""
				el.Truncated = false
				redacted[i] = true
			}
		}
	}

	// 5. Run the detectors over remaining Name/Text and their identity evidence when enabled.
	if p.DetectEmail || p.DetectPhone {
		dp := Policy{DetectEmail: p.DetectEmail, DetectPhone: p.DetectPhone}
		for i := range els {
			el := &els[i]
			if el.Name != "" && el.Name != Replacement {
				if scrubbed := Text(el.Name, dp); scrubbed != el.Name {
					el.Name = scrubbed
					el.FullName = ""
					el.Identity.Name = ""
					redacted[i] = true
				}
			}
			if el.Text != "" && el.Text != Replacement {
				if scrubbed := Text(el.Text, dp); scrubbed != el.Text {
					el.Text = scrubbed
					el.FullText = ""
					el.Identity.Text = ""
					redacted[i] = true
				}
			}
			if el.Identity.Name != "" && Text(el.Identity.Name, dp) != el.Identity.Name {
				el.Identity.Name = ""
				redacted[i] = true
			}
			if el.Identity.Text != "" && Text(el.Identity.Text, dp) != el.Identity.Text {
				el.Identity.Text = ""
				redacted[i] = true
			}
		}
	}

	// 6. Identity audit: Class, Name and Text evidence containing a collected value or an explicit secret is
	// cleared. (IDs were handled in step 3; Role is the distiller's closed vocabulary; AncestorPath is rebuilt
	// from sanitized fields in step 7.)
	for i := range els {
		el := &els[i]
		for _, f := range [...]struct {
			g   int
			val *string
		}{{grpClass, &el.Identity.Class}, {grpIdentityName, &el.Identity.Name}, {grpIdentityText, &el.Identity.Text}} {
			if hit[i]&(1<<f.g) != 0 && *f.val != "" {
				*f.val = ""
				redacted[i] = true
			}
		}
	}

	// 7. Ancestor paths from the sanitized retained ancestors.
	rebuildAncestorPaths(els)

	count := 0
	for _, r := range redacted {
		if r {
			count++
		}
	}
	return count, nil
}

// indexEdges runs the automaton over pats once over every element's receiver groups and returns the edges in
// compressed form: the receivers of pattern k are recv[start[k]:start[k+1]], each distinct per pattern. More than
// maxEdges edges is errcode.ResourceLimit.
func indexEdges(els []distiller.Element, pats []string) (start []int32, recv []int32, err error) {
	start = make([]int32, len(pats)+1)
	if len(pats) == 0 {
		return start, nil, nil
	}
	ac := newACAutomaton(pats)
	stamp := make([]int, len(pats))
	var pairPat, pairRecv, found []int32
	for i := range els {
		el := &els[i]
		groups := [numGroups][2]string{
			grpResourceID:      {el.ResourceID, el.Identity.ResourceID},
			grpAccessibilityID: {el.AccessibilityID, el.Identity.AccessibilityID},
			grpClass:           {el.Identity.Class},
			grpIdentityName:    {el.Identity.Name},
			grpIdentityText:    {el.Identity.Text},
			grpName:            {el.Name, el.FullName},
			grpText:            {el.Text, el.FullText},
		}
		for g, fields := range groups {
			r := i*numGroups + g
			found = found[:0]
			for _, f := range fields {
				found = ac.scan(f, stamp, r+1, found)
			}
			if len(pairPat)+len(found) > maxEdges {
				return nil, nil, errcode.New(errcode.ResourceLimit,
					fmt.Sprintf("redaction index exceeds %d value-to-field edges", maxEdges))
			}
			for _, pid := range found {
				pairPat = append(pairPat, pid)
				pairRecv = append(pairRecv, int32(r))
			}
		}
	}
	// Counting sort by pattern.
	for _, pid := range pairPat {
		start[pid+1]++
	}
	for k := 1; k < len(start); k++ {
		start[k] += start[k-1]
	}
	recv = make([]int32, len(pairPat))
	fill := append([]int32(nil), start[:len(pats)]...)
	for k, pid := range pairPat {
		recv[fill[pid]] = pairRecv[k]
		fill[pid]++
	}
	return start, recv, nil
}

// rebuildAncestorPaths sets every element's Identity.AncestorPath to Role + "|" + (AccessibilityID, else
// ResourceID) of each retained ancestor from the root, as the distiller builds it, using the current (sanitized)
// fields. Invalid or cyclic parent links end the path.
func rebuildAncestorPaths(els []distiller.Element) {
	n := len(els)
	done := make([]bool, n)
	paths := make([][]string, n)
	var chain []int
	for i := range els {
		if done[i] {
			continue
		}
		// Walk up to the first finished ancestor or the root; the step bound ends cycles.
		chain = chain[:0]
		cur := i
		for steps := 0; steps <= n; steps++ {
			chain = append(chain, cur)
			pi := els[cur].ParentIndex
			if !validParent(pi, cur, n) || done[pi] {
				break
			}
			cur = pi
		}
		for k := len(chain) - 1; k >= 0; k-- {
			j := chain[k]
			if done[j] {
				continue
			}
			var path []string
			if pi := els[j].ParentIndex; validParent(pi, j, n) && done[pi] {
				parentPath := paths[pi]
				path = make([]string, len(parentPath)+1)
				copy(path, parentPath)
				path[len(parentPath)] = pathSegment(&els[pi])
			}
			paths[j] = path
			done[j] = true
		}
	}
	for i := range els {
		els[i].Identity.AncestorPath = paths[i]
	}
}

func pathSegment(el *distiller.Element) string {
	id := el.AccessibilityID
	if id == "" {
		id = el.ResourceID
	}
	return string(el.Role) + "|" + id
}

func validParent(pi, i, n int) bool {
	return pi >= 0 && pi < n && pi != i
}

// SecretReplacer replaces the secret values as Text does, the longest first. Building it costs far more than using it: for
// many texts build it once.
func SecretReplacer(values []string) *strings.Replacer {
	return strings.NewReplacer(secretPairs(secretForms(values))...)
}

// secretForms is every secret value and, when it differs, the value as %q writes it inside its quotes (a quote, a
// backslash or a control character is escaped), the longest first.
func secretForms(values []string) []string {
	forms := slices.Clone(values)
	for _, v := range values {
		q := strconv.Quote(v)
		forms = append(forms, q[1:len(q)-1])
	}
	return nonEmptySortedSecrets(forms)
}

func secretPairs(secrets []string) []string {
	pairs := make([]string, 0, len(secrets)*2)
	for _, sec := range secrets {
		pairs = append(pairs, sec, Replacement)
	}
	return pairs
}

// Text scrubs secret values (longest first, exact substring) and, when enabled, emails/phones.
func Text(s string, p Policy) string {
	if s == "" {
		return s
	}
	if len(p.SecretValues) > 0 {
		s = SecretReplacer(p.SecretValues).Replace(s)
	}
	if p.DetectEmail {
		s = emailRe.ReplaceAllString(s, Replacement)
	}
	if p.DetectPhone {
		s = maskPhoneNumbers(s)
	}
	return s
}

// maskPhoneNumbers replaces every run of 8 digits or more, except a date that stands alone.
func maskPhoneNumbers(s string) string {
	var b strings.Builder
	from := 0
	for _, m := range phoneRe.FindAllStringIndex(s, -1) {
		run := s[m[0]:m[1]]
		if countDigits(run) < 8 || dateRe.MatchString(run) && !besideNumber(s[:m[0]], s[m[1]:]) {
			continue
		}
		b.WriteString(s[from:m[0]] + Replacement)
		from = m[1]
	}
	return b.String() + s[from:]
}

// besideNumber reports whether a digit or a + is next to the text between before and after, with only characters
// between them that phone numbers are written with: then that text can be a part of a number, as in (021) 2026-12-20.
// A new line ends the look: the stream writer sees one line at a time.
func besideNumber(before, after string) bool {
	gap := func(r rune) bool {
		return r != '\n' && unicode.IsSpace(r) || unicode.In(r, unicode.Cf, unicode.Pd) || strings.ContainsRune(`()[]./\_`, r)
	}
	prev, _ := utf8.DecodeLastRuneInString(strings.TrimRightFunc(before, gap))
	next, _ := utf8.DecodeRuneInString(strings.TrimLeftFunc(after, gap))
	return unicode.IsDigit(prev) || prev == '+' || unicode.IsDigit(next) || next == '+'
}

// NewWriter returns a writer that scrubs configured secret values across line and Write boundaries, then runs
// the email/phone detectors on each complete line before writing it to w. It holds back at most the longest
// secret's length minus one byte of unscrubbed input plus the current partial line; Close scrubs and flushes both.
func NewWriter(w io.Writer, p Policy) io.WriteCloser {
	secrets := secretForms(p.SecretValues)
	sw := &streamWriter{
		w:       w,
		secrets: make(map[byte][]string),
		detect:  Policy{DetectEmail: p.DetectEmail, DetectPhone: p.DetectPhone},
	}
	for _, s := range secrets { // longest first, as in Text
		sw.secrets[s[0]] = append(sw.secrets[s[0]], s)
		if len(s)-1 > sw.hold {
			sw.hold = len(s) - 1
		}
	}
	return sw
}

type streamWriter struct {
	mu      sync.Mutex
	w       io.Writer
	secrets map[byte][]string // by first byte, longest first
	hold    int               // longest secret length - 1
	detect  Policy            // detectors only
	raw     []byte            // input not yet secret-scrubbed
	line    []byte            // secret-scrubbed output awaiting its newline
}

func (sw *streamWriter) Write(b []byte) (int, error) {
	sw.mu.Lock()
	defer sw.mu.Unlock()

	sw.raw = append(sw.raw, b...)
	sw.scrub(false)
	if err := sw.flushLines(false); err != nil {
		return 0, err
	}
	return len(b), nil
}

func (sw *streamWriter) Close() error {
	sw.mu.Lock()
	defer sw.mu.Unlock()

	sw.scrub(true)
	return sw.flushLines(true)
}

// scrub moves raw input into line, replacing secrets. A secret starting before len(raw)-hold lies wholly inside raw,
// so only matches starting in that prefix are decided; the rest waits for more input unless final.
func (sw *streamWriter) scrub(final bool) {
	limit := len(sw.raw) - sw.hold
	if final {
		limit = len(sw.raw)
	}
	if limit <= 0 {
		return
	}
	if len(sw.secrets) == 0 {
		sw.line = append(sw.line, sw.raw...)
		sw.raw = sw.raw[:0]
		return
	}
	i, start := 0, 0
	for i < limit {
		if s := sw.matchAt(i); s != "" {
			sw.line = append(sw.line, sw.raw[start:i]...)
			sw.line = append(sw.line, Replacement...)
			i += len(s)
			start = i
			continue
		}
		i++
	}
	sw.line = append(sw.line, sw.raw[start:i]...)
	sw.raw = append(sw.raw[:0], sw.raw[i:]...)
}

func (sw *streamWriter) matchAt(i int) string {
	for _, s := range sw.secrets[sw.raw[i]] {
		if bytes.HasPrefix(sw.raw[i:], []byte(s)) {
			return s
		}
	}
	return ""
}

// flushLines writes every complete line of sw.line, consuming it by advancing an offset; the residual partial line
// is compacted once at the end (and written out when final). Without detectors the complete lines go out in one
// Write, since per-line processing would not change them.
func (sw *streamWriter) flushLines(final bool) (err error) {
	off := 0
	defer func() {
		if off > 0 {
			sw.line = append(sw.line[:0], sw.line[off:]...)
		}
	}()
	if !sw.detect.DetectEmail && !sw.detect.DetectPhone {
		end := len(sw.line)
		if !final {
			end = bytes.LastIndexByte(sw.line, '\n') + 1
		}
		if end > 0 {
			_, err = sw.w.Write(sw.line[:end])
			off = end
		}
		return err
	}
	for {
		idx := bytes.IndexByte(sw.line[off:], '\n')
		if idx < 0 {
			break
		}
		out := Text(string(sw.line[off:off+idx]), sw.detect) + "\n"
		off += idx + 1
		if _, err := io.WriteString(sw.w, out); err != nil {
			return err
		}
	}
	if final && off < len(sw.line) {
		out := Text(string(sw.line[off:]), sw.detect)
		off = len(sw.line)
		if _, err := io.WriteString(sw.w, out); err != nil {
			return err
		}
	}
	return nil
}

func nonEmptySortedSecrets(vals []string) []string {
	if len(vals) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(vals))
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i]) != len(out[j]) {
			return len(out[i]) > len(out[j])
		}
		return out[i] < out[j]
	})
	return out
}

func containsAny(s string, subs []string) bool {
	if s == "" {
		return false
	}
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func inSet(set map[string]struct{}, s string) bool {
	_, ok := set[s]
	return ok
}

func countDigits(s string) int {
	n := 0
	for _, r := range s {
		if (r >= '0' && r <= '9') || (r >= '٠' && r <= '٩') || (r >= '۰' && r <= '۹') {
			n++
		}
	}
	return n
}
