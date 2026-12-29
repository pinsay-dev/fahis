// Package compiler records a redacted per-session journal and compiles it into a Fahis YAML test (SPEC §12.1, §12.2).
package compiler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/safefs"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/snapshot"
	"github.com/pinsay-dev/fahis/internal/strictjson"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

// FileName is the journal's file name inside a session directory.
const FileName = "journal.jsonl"

// Limits of a journal on disk.
const (
	MaxJournalBytes = 64 << 20
	maxLineBytes    = 4 << 20
)

// Entry kinds.
const (
	KindSessionStart = "session_start"
	KindAction       = "action"
	KindWait         = "wait"
	KindAssert       = "assert"
	KindObserve      = "observe"
	KindSessionEnd   = "session_end"
)

// Entry outcomes.
const (
	OutcomeConfirmed  = "confirmed"
	OutcomeFailed     = "failed"
	OutcomeUncertain  = "uncertain"
	OutcomeNotStarted = "not_started"
)

// Entry is one journal line. Action carries the request as sent with literal text for sensitive subjects
// removed (RedactAction); no field ever holds a secret value.
type Entry struct {
	Seq              int              `json:"seq"`
	At               time.Time        `json:"at"`
	Kind             string           `json:"kind"`
	Op               string           `json:"op,omitempty"`
	Action           *action.Action   `json:"action,omitempty"`
	Subject          *Evidence        `json:"subject,omitempty"`
	Check            *assertion.Check `json:"check,omitempty"`
	Outcome          string           `json:"outcome"`
	ErrorCode        string           `json:"errorCode,omitempty"`
	SnapshotID       string           `json:"snapshotId,omitempty"`
	DurationMs       int64            `json:"durationMs"`
	Platform         driver.Platform  `json:"platform,omitempty"`
	AppID            string           `json:"appId,omitempty"`
	Context          string           `json:"context,omitempty"`
	Capabilities     []string         `json:"capabilities,omitempty"`
	SecretRef        string           `json:"secretRef,omitempty"`
	UnresolvedSecret bool             `json:"unresolvedSecret,omitempty"`
	// RedactedSecret marks an entry in which SanitizeEntry replaced a secret value outside fill text (a
	// selector, a predicate, evidence, an app id): its export is always a draft that names the step.
	RedactedSecret bool `json:"redactedSecret,omitempty"`
}

// Evidence is the §12.4 fingerprint of the element an entry resolved to, plus what the compiler needs to pick
// a persistent selector. Name and Text are empty for sensitive elements.
type Evidence struct {
	testspec.Fingerprint
	Name      string `json:"name,omitempty"`
	Sensitive bool   `json:"sensitive,omitempty"`
	// UniqueBy names the selector shape that matched exactly this element in its snapshot when the entry was
	// recorded: "accessibilityId", "resourceId", "role+name", "role+text", or "" when none did. An input field
	// never gets "role+text" (its text changes with what is typed); it gets its place instead: "role" (the only
	// element of its role) or "role+within" (Within, the nearest ancestor with an id, finds only this element).
	UniqueBy string `json:"uniqueBy,omitempty"`
	// Within holds only the id of that ancestor, set only for "role+within".
	Within *selector.Atom `json:"within,omitempty"`
}

// Journal is an append-only journal file of one session.
type Journal struct {
	mu     sync.Mutex
	f      *os.File
	path   string
	seq    int
	closed bool
}

// Create makes root (0700) and relDir beneath it (0700), and a new journal.jsonl (0600, never replacing an existing
// file) in relDir. relDir is slash-separated and every step goes through a handle on root, so a symlinked or
// swapped directory below root cannot redirect the journal (refused as DRIVER_ERROR).
func Create(root, relDir string) (*Journal, error) {
	r, err := safefs.Open(root)
	if err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "journal directory could not be created", err)
	}
	defer r.Close()
	if err := r.MkdirAll(relDir, 0o700); err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "journal directory could not be created", err)
	}
	rel := path.Join(relDir, FileName)
	f, err := r.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL|os.O_APPEND, 0o600)
	if err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "journal could not be created", err)
	}
	return &Journal{f: f, path: r.Path(rel)}, nil
}

// Path is the journal file's path.
func (j *Journal) Path() string { return j.path }

// Append assigns the next Seq, writes e as one JSON line and syncs it to disk.
func (j *Journal) Append(e Entry) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed {
		return errcode.New(errcode.DriverError, "journal is closed")
	}
	e.Seq = j.seq + 1
	e.At = e.At.UTC()
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(e); err != nil {
		return errcode.Wrap(errcode.DriverError, "journal entry could not be encoded", err)
	}
	if _, err := j.f.Write(buf.Bytes()); err != nil {
		return errcode.Wrap(errcode.DriverError, "journal could not be written", err)
	}
	if err := j.f.Sync(); err != nil {
		return errcode.Wrap(errcode.DriverError, "journal could not be synced", err)
	}
	j.seq = e.Seq
	return nil
}

// Close closes the file; later appends fail.
func (j *Journal) Close() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed {
		return nil
	}
	j.closed = true
	return j.f.Close()
}

// Open reads and strictly decodes a journal file: at most 64 MiB, one entry per line.
func Open(path string) ([]Entry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, "journal could not be opened", err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return nil, errcode.New(errcode.InvalidInput, "journal is not a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxJournalBytes+1))
	if err != nil {
		return nil, errcode.Wrap(errcode.InvalidInput, "journal could not be read", err)
	}
	if len(data) > MaxJournalBytes {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("journal exceeds %d bytes", MaxJournalBytes))
	}
	return Decode(data)
}

// Decode strictly decodes journal bytes (see Open).
func Decode(data []byte) ([]Entry, error) {
	var out []Entry
	for n, line := range bytes.Split(data, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var e Entry
		if err := strictjson.Decode(line, &e, strictjson.Options{MaxBytes: maxLineBytes}); err != nil {
			return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("journal line %d: %s", n+1, errMsg(err)))
		}
		if err := checkEntry(&e); err != nil {
			return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("journal line %d: %s", n+1, err))
		}
		out = append(out, e)
	}
	return out, nil
}

func errMsg(err error) string {
	if e, ok := errcode.As(err); ok {
		return e.Message
	}
	return err.Error()
}

func checkEntry(e *Entry) error {
	switch e.Kind {
	case KindSessionStart, KindAction, KindWait, KindAssert, KindObserve, KindSessionEnd:
	default:
		return fmt.Errorf("unknown kind %q", e.Kind)
	}
	switch e.Outcome {
	case OutcomeConfirmed, OutcomeFailed, OutcomeUncertain, OutcomeNotStarted:
	default:
		return fmt.Errorf("unknown outcome %q", e.Outcome)
	}
	if e.Kind == KindAction && e.Action != nil && e.Action.Text != nil && e.UnresolvedSecret {
		return fmt.Errorf("an unresolved-secret entry must not carry text")
	}
	return nil
}

// RedactAction returns the action as it may be journaled. A fill whose subject is sensitive, or whose literal
// text equals a known secret value, loses its text and is marked unresolved; a fill with secretEnv keeps only
// the variable name. Selector text values are kept: they are selectors, not typed input.
func RedactAction(a action.Action, subjectSensitive bool, secretValues []string) (out action.Action, secretRef string, unresolved bool) {
	out = a
	if a.Op != action.OpFill {
		return out, "", false
	}
	if a.SecretEnv != "" {
		return out, a.SecretEnv, false
	}
	if a.Text == nil {
		return out, "", false
	}
	hit := subjectSensitive
	for _, v := range secretValues {
		if v != "" && strings.Contains(*a.Text, v) {
			hit = true
		}
	}
	if hit {
		out.Text = nil
		return out, "", true
	}
	return out, "", false
}

// SanitizeEntry returns a deep copy of ent in which every occurrence of every non-empty secret value is replaced
// by redact.Replacement in every free-form string the entry carries: the action (fill text, target ref and
// selector, predicate, app id, key, secretEnv), the subject evidence, the check, the app id and context. It
// matches exactly as redact.Text does for explicit secret values. It reports whether anything was replaced.
// A hit in fill text drops the text and marks the entry unresolved (as RedactAction does); any other hit marks
// it RedactedSecret, so an export of it is a draft instead of a test that silently uses "[REDACTED]".
func SanitizeEntry(ent Entry, secretValues []string) (Entry, bool) {
	p := redact.Policy{SecretValues: secretValues}
	hit := false
	scrub := func(s *string) {
		if *s == "" {
			return
		}
		if r := redact.Text(*s, p); r != *s {
			*s, hit = r, true
		}
	}
	textHit := false
	if ent.Action != nil {
		a := copyAction(*ent.Action)
		if a.Text != nil {
			t := *a.Text
			if r := redact.Text(t, p); r != t {
				textHit = true
				if a.Op == action.OpFill {
					a.Text = nil
				} else {
					a.Text = &r
					hit = true
				}
			}
		}
		if a.Target != nil {
			scrub(&a.Target.Ref)
			scrubSelector(a.Target.Selector, scrub)
		}
		if pr := a.Predicate; pr != nil {
			scrubSelector(&pr.Selector, scrub)
			scrubSelector(pr.Other, scrub)
			if pr.Expected != nil && pr.Expected.Str != nil {
				scrub(pr.Expected.Str)
			}
			scrub(&pr.Baseline)
			if pr.Contains != nil {
				scrub(pr.Contains)
			}
			if pr.Regex != nil {
				scrub(pr.Regex)
			}
			for i := range pr.Except {
				scrubMatch(&pr.Except[i], scrub)
			}
		}
		if a.Until != nil {
			scrubSelector(&a.Until.Selector, scrub)
		}
		scrub(&a.URL)
		for i := range a.Files {
			scrub(&a.Files[i])
		}
		scrub(&a.AppID)
		scrub(&a.Key)
		scrub(&a.SecretEnv)
		for _, k := range action.ArgKeys(a.Arguments) {
			v := a.Arguments[k]
			if v.String != nil {
				s := *v.String
				scrub(&s)
				v.String = &s
				a.Arguments[k] = v
			}
			if v.SecretEnv != "" {
				scrub(&v.SecretEnv)
				a.Arguments[k] = v
			}
		}
		ent.Action = &a
	}
	if ent.Subject != nil {
		ev := *ent.Subject
		ev.Ancestors = append([]string(nil), ev.Ancestors...)
		if ev.Within != nil {
			w := copyAtom(*ev.Within)
			scrubAtom(&w, scrub)
			ev.Within = &w
		}
		for _, f := range []*string{&ev.ResourceID, &ev.AccessibilityID, &ev.Role, &ev.Text, &ev.Build, &ev.Name} {
			scrub(f)
		}
		for i := range ev.Ancestors {
			scrub(&ev.Ancestors[i])
		}
		ent.Subject = &ev
	}
	if ent.Check != nil {
		c := *ent.Check
		if c.OtherCount != nil {
			n := *c.OtherCount
			c.OtherCount = &n
		}
		for _, f := range []*string{&c.SnapshotID, &c.Subject, &c.Other, &c.Reason, &c.Observed, &c.Detail} {
			scrub(f)
		}
		ent.Check = &c
	}
	ent.Capabilities = append([]string(nil), ent.Capabilities...)
	for _, f := range []*string{&ent.AppID, &ent.Context, &ent.SnapshotID, &ent.SecretRef} {
		scrub(f)
	}
	if hit {
		ent.RedactedSecret = true
	}
	if textHit && ent.Action.Text == nil {
		ent.SecretRef, ent.UnresolvedSecret = "", true
	}
	return ent, hit || textHit
}

// copyAction deep-copies every pointer member SanitizeEntry may rewrite.
func copyAction(a action.Action) action.Action {
	a.Files = append([]string(nil), a.Files...)
	if a.Arguments != nil {
		m := make(map[string]action.LaunchArg, len(a.Arguments))
		for k, v := range a.Arguments {
			if v.String != nil {
				s := *v.String
				v.String = &s
			}
			m[k] = v
		}
		a.Arguments = m
	}
	if a.Until != nil {
		u := *a.Until
		if s := copySelector(&u.Selector); s != nil {
			u.Selector = *s
		}
		a.Until = &u
	}
	if a.Text != nil {
		t := *a.Text
		a.Text = &t
	}
	if a.Target != nil {
		t := *a.Target
		t.Selector = copySelector(t.Selector)
		a.Target = &t
	}
	if a.Predicate != nil {
		p := *a.Predicate
		if s := copySelector(&p.Selector); s != nil {
			p.Selector = *s
		}
		p.Other = copySelector(p.Other)
		if p.Contains != nil {
			v := *p.Contains
			p.Contains = &v
		}
		if p.Regex != nil {
			v := *p.Regex
			p.Regex = &v
		}
		p.Except = append([]selector.TextMatch(nil), p.Except...)
		if p.Expected != nil {
			x := *p.Expected
			if x.Str != nil {
				v := *x.Str
				x.Str = &v
			}
			p.Expected = &x
		}
		a.Predicate = &p
	}
	return a
}

func copySelector(s *selector.Selector) *selector.Selector {
	if s == nil {
		return nil
	}
	c := *s
	c.Atom = copyAtom(c.Atom)
	if c.Within != nil {
		w := copyAtom(*c.Within)
		c.Within = &w
	}
	return &c
}

func copyAtom(a selector.Atom) selector.Atom {
	if a.Text != nil {
		t := *a.Text
		a.Text = &t
	}
	if a.Name != nil {
		n := *a.Name
		a.Name = &n
	}
	return a
}

func scrubSelector(s *selector.Selector, scrub func(*string)) {
	if s == nil {
		return
	}
	scrubAtom(&s.Atom, scrub)
	if s.Within != nil {
		scrubAtom(s.Within, scrub)
	}
}

func scrubAtom(a *selector.Atom, scrub func(*string)) {
	scrub(&a.ResourceID)
	scrub(&a.ResourceIDRegex)
	scrub(&a.AccessibilityID)
	scrub(&a.AccessibilityIDRegex)
	scrub(&a.Role)
	scrubMatch(a.Text, scrub)
	scrubMatch(a.Name, scrub)
}

func scrubMatch(m *selector.TextMatch, scrub func(*string)) {
	if m == nil {
		return
	}
	scrub(&m.Value)
	scrub(&m.Contains)
	scrub(&m.Regex)
}

// EvidenceOf records snap.Elements[idx] as selector evidence. profile is the matching profile the agent's own
// selector used (exact when empty); uniqueness is computed under it against the complete snapshot.
func EvidenceOf(snap *snapshot.Snapshot, idx int, profile arabic.Profile, build string) Evidence {
	el := snap.Elements[idx]
	if profile == "" {
		profile = arabic.Exact
	}
	fp := testspec.Fingerprint{
		Role:      string(el.Role),
		Match:     string(profile),
		Ancestors: ancestors(snap.Elements, idx),
		Order:     idx,
		Bounds:    normalizedBounds(el.Bounds, snap.Viewport),
		Build:     build,
		Redacted:  el.Sensitive,
	}
	ev := Evidence{Sensitive: el.Sensitive}
	if !el.IDRedacted {
		fp.ResourceID, fp.AccessibilityID = el.ResourceID, el.AccessibilityID
	}
	name, text := fullOr(el.FullName, el.Name), fullOr(el.FullText, el.Text)
	if !el.Sensitive {
		fp.Text = text
		ev.Name = name
	}
	ev.Fingerprint = fp
	ev.UniqueBy, ev.Within = uniqueBy(snap.Elements, idx, ev, profile, el.Sensitive, el.IDRedacted)
	return ev
}

func fullOr(full, short string) string {
	if full != "" {
		return full
	}
	return short
}

func uniqueBy(els []distiller.Element, idx int, ev Evidence, profile arabic.Profile, sensitive, idRedacted bool) (string, *selector.Atom) {
	only := func(s selector.Selector) bool {
		m := selector.Find(s, els)
		return len(m) == 1 && m[0] == idx
	}
	if !idRedacted && ev.AccessibilityID != "" && only(selector.Selector{Atom: selector.Atom{AccessibilityID: ev.AccessibilityID}}) {
		return "accessibilityId", nil
	}
	if !idRedacted && ev.ResourceID != "" && only(selector.Selector{Atom: selector.Atom{ResourceID: ev.ResourceID}}) {
		return "resourceId", nil
	}
	// An input field's text changes with what is typed, so it is never a selector, and its name only when the
	// name is not the text under another label.
	input := ev.Role == string(distiller.RoleInput)
	if !sensitive && !idRedacted && ev.Role != "" && ev.Name != "" && (!input || nameIsNotText(ev)) &&
		only(selector.Selector{Atom: selector.Atom{Role: ev.Role, Name: &selector.TextMatch{Value: ev.Name, Match: profile}}}) {
		return "role+name", nil
	}
	if input {
		if idRedacted {
			return "", nil
		}
		if only(selector.Selector{Atom: selector.Atom{Role: ev.Role}}) {
			return "role", nil
		}
		if w := nearestID(els, idx); w != nil && only(selector.Selector{Atom: selector.Atom{Role: ev.Role}, Within: w}) {
			return "role+within", w
		}
		return "", nil
	}
	if !sensitive && !idRedacted && ev.Role != "" && ev.Text != "" &&
		only(selector.Selector{Atom: selector.Atom{Role: ev.Role, Text: &selector.TextMatch{Value: ev.Text, Match: profile}}}) {
		return "role+text", nil
	}
	return "", nil
}

// nameIsNotText reports whether the field's name is a label of its own: not its text, and not holding it.
func nameIsNotText(ev Evidence) bool {
	return ev.Name != ev.Text && (ev.Text == "" || !strings.Contains(ev.Name, ev.Text))
}

// nearestID is the nearest ancestor's accessibility id, else its resource id (never a redacted one), as a
// selector atom holding only that id; nil when no ancestor has one.
func nearestID(els []distiller.Element, idx int) *selector.Atom {
	seen := map[int]bool{idx: true}
	for p := els[idx].ParentIndex; p >= 0 && p < len(els) && !seen[p]; p = els[p].ParentIndex {
		seen[p] = true
		a := els[p]
		if a.IDRedacted {
			continue
		}
		switch {
		case a.AccessibilityID != "":
			return &selector.Atom{AccessibilityID: a.AccessibilityID}
		case a.ResourceID != "":
			return &selector.Atom{ResourceID: a.ResourceID}
		}
	}
	return nil
}

// ancestors lists up to five ancestors' accessibility id, else resource id, else name, nearest first.
func ancestors(els []distiller.Element, idx int) []string {
	var out []string
	seen := map[int]bool{idx: true}
	for p := els[idx].ParentIndex; p >= 0 && p < len(els) && !seen[p] && len(out) < 5; p = els[p].ParentIndex {
		seen[p] = true
		a := els[p]
		label := a.AccessibilityID
		if a.IDRedacted {
			label = ""
		}
		if label == "" && !a.IDRedacted {
			label = a.ResourceID
		}
		if label == "" && !a.Sensitive {
			label = a.Name
		}
		if label != "" {
			out = append(out, label)
		}
	}
	return out
}

func normalizedBounds(b driver.Bounds, vp driver.Viewport) [4]float64 {
	var out [4]float64
	if vp.Width <= 0 || vp.Height <= 0 {
		return out
	}
	den := [4]float64{float64(vp.Width), float64(vp.Height), float64(vp.Width), float64(vp.Height)}
	for i := range out {
		v := float64(b[i]) / den[i]
		out[i] = min(1, max(0, float64(int(v*10000+0.5))/10000))
	}
	return out
}

// ProfileOf returns the matching profile of a's own target selector (first text or name match), "" when none.
func ProfileOf(a action.Action) arabic.Profile {
	if a.Target == nil || a.Target.Selector == nil {
		return ""
	}
	s := a.Target.Selector
	for _, tm := range []*selector.TextMatch{s.Text, s.Name} {
		if tm != nil && tm.Match != "" {
			return tm.Match
		}
	}
	return ""
}
