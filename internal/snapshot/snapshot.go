// Package snapshot owns schema-1 snapshots: snapshot ids, references, keys and their lineage, reference
// invalidation, and the fresh preflight every reference action runs before dispatch (SPEC §8.1, §8.3, §8.4).
//
// Reference rules (SPEC §8.3):
//   - A ref is "snap_NNNN:i" with i the 1-based display index; it belongs to one Store (one session) and one
//     snapshot.
//   - Store.Resolve accepts only refs of the current, never-invalidated snapshot.
//   - Store.Invalidate (every accepted mutation, even with an uncertain outcome) makes every existing ref stale.
//   - Store.Capture makes every existing ref stale when the platform, app, window or context changed.
//   - Preflight re-checks app/context/window, identity, enabled/visible state and exact bounds on a fresh
//     capture; any drift or ambiguity is STALE_REFERENCE. Nothing is ever matched fuzzily.
package snapshot

import (
	"crypto/rand"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// SchemaVersion is the snapshot schema version.
const SchemaVersion = 1

// Retained is how many captures a Store keeps (SPEC §8.4). Older captures are evicted; their refs are stale.
const Retained = 32

// LayoutUnknown is the snapshot layoutDirection when the platform did not report one.
const LayoutUnknown = "unknown"

// Metadata is the non-element snapshot metadata (SPEC §10.1 SnapshotMetadata).
type Metadata struct {
	SchemaVersion   int             `json:"schemaVersion"`
	SessionID       string          `json:"sessionId"`
	Sequence        int             `json:"sequence"`
	CapturedAt      time.Time       `json:"capturedAt"` // UTC, monotonic (non-decreasing) per Store
	Platform        driver.Platform `json:"platform"`
	AppID           string          `json:"appId"`
	Context         string          `json:"context"`
	Viewport        driver.Viewport `json:"viewport"`
	Locale          string          `json:"locale"`
	LayoutDirection string          `json:"layoutDirection"` // "ltr", "rtl" or "unknown"
	Warnings        []string        `json:"warnings"`        // never nil
	// AppCrash is set when the driver saw the app under test's process end or be replaced (RawObservation.AppCrash);
	// omitted when empty. Not part of the digest or the snapshot id.
	AppCrash string `json:"appCrash,omitempty"`
	// AppProcessChanged mirrors RawObservation.AppProcessChanged; omitted when false. Not part of the digest or the snapshot id.
	AppProcessChanged bool `json:"appProcessChanged,omitempty"`
	// AppCrashUnread mirrors RawObservation.AppCrashUnread. Not in the output, the digest or the snapshot id.
	AppCrashUnread bool `json:"-"`
}

// AppCrashMessage starts an error about AppCrash: "the app under test crashed (<AppCrash>)", or, when AppProcessChanged,
// "the app under test's process changed (<AppCrash>)". "" when AppCrash is empty.
func (m Metadata) AppCrashMessage() string {
	switch {
	case m.AppCrash == "":
		return ""
	case m.AppProcessChanged:
		return "the app under test's process changed (" + m.AppCrash + ")"
	default:
		return "the app under test crashed (" + m.AppCrash + ")"
	}
}

// Snapshot is one immutable capture (SPEC §8.1). Values returned by a Store are private copies.
type Snapshot struct {
	Metadata
	SnapshotID string              `json:"snapshotId"`
	Complete   bool                `json:"complete"`
	NextCursor *string             `json:"nextCursor"`
	Elements   []distiller.Element `json:"elements"` // never nil

	// Trusted is set only by Capture: the elements came from a local distiller pass and carry parents, packages
	// and scroll-indicator marks. Snapshots read from JSON (worker observations) leave it false.
	Trusted bool `json:"-"`

	window string // platform window/activity identity from RawObservation.Window; never serialized
	// occurrenceOnly[i] marks Elements[i]'s key as minted for a duplicate-group member: only its occurrence
	// among indistinguishable siblings could identify it, so it never carries over (keys.go). Never serialized.
	occurrenceOnly []bool
}

// isOccurrenceOnly reports whether element i's key is occurrenceOnly. Snapshots not made by Capture have no
// marks.
func (s *Snapshot) isOccurrenceOnly(i int) bool {
	return i >= 0 && i < len(s.occurrenceOnly) && s.occurrenceOnly[i]
}

// Window returns the platform window identity the snapshot was captured in. It is never serialized.
func (s *Snapshot) Window() string { return s.window }

// SameScreenContext reports whether s and o were captured in the same session, platform, app, context and
// window. A false result means references of one never carry over to the other.
func (s *Snapshot) SameScreenContext(o *Snapshot) bool {
	return s != nil && o != nil && s.SessionID == o.SessionID && s.Platform == o.Platform &&
		s.AppID == o.AppID && s.Context == o.Context && s.window == o.window
}

type capture struct {
	snap  *Snapshot
	stale string // "" while its refs are valid; the invalidation reason otherwise
}

// Store holds one session's captures. It retains the latest Retained captures and is safe for concurrent use.
type Store struct {
	mu        sync.RWMutex
	sessionID string
	seq       int
	last      time.Time
	evicted   int        // highest evicted sequence
	captures  []*capture // oldest first
	now       func() time.Time
	cursorKey [32]byte // per-store random HMAC key for paging cursors (page.go)
}

// NewStore returns an empty store for one session.
func NewStore(sessionID string) *Store {
	s := &Store{sessionID: sessionID, now: time.Now}
	_, _ = rand.Read(s.cursorKey[:]) // crypto/rand.Read never returns an error (Go 1.24+)
	return s
}

// SnapshotID formats a snapshot id.
func SnapshotID(seq int) string { return fmt.Sprintf("snap_%04d", seq) }

// Ref formats a reference: snapshot id and 1-based display index.
func Ref(snapshotID string, index int) string { return snapshotID + ":" + strconv.Itoa(index) }

// Capture stores a new capture of obs with the distilled (and redacted) elements els. It assigns the next
// sequence, the snapshot id, refs, keys (with lineage from the previous capture when the screen context is
// unchanged) and parentKey from ParentIndex. A change of platform, app, context or window invalidates every
// existing ref. els is not modified.
func (s *Store) Capture(obs *driver.RawObservation, els []distiller.Element) (*Snapshot, error) {
	if err := validate(obs, els); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	seq := s.seq + 1
	at := obs.CapturedAt
	if at.IsZero() {
		at = s.now()
	}
	at = at.UTC().Round(0)
	if at.Before(s.last) {
		at = s.last
	}
	layout := obs.LayoutDirection
	if layout == "" {
		layout = LayoutUnknown
	}
	snap := &Snapshot{
		Metadata: Metadata{
			SchemaVersion:     SchemaVersion,
			SessionID:         s.sessionID,
			Sequence:          seq,
			CapturedAt:        at,
			Platform:          obs.Platform,
			AppID:             obs.AppID,
			Context:           obs.Context,
			Viewport:          obs.Viewport,
			Locale:            obs.Locale,
			LayoutDirection:   layout,
			Warnings:          append([]string{}, obs.Warnings...),
			AppCrash:          obs.AppCrash,
			AppProcessChanged: obs.AppProcessChanged,
			AppCrashUnread:    obs.AppCrashUnread,
		},
		SnapshotID: SnapshotID(seq),
		Complete:   true,
		Elements:   make([]distiller.Element, len(els)),
		window:     obs.Window,
		Trusted:    true,
	}
	jsonSafeMetadata(&snap.Metadata)
	for i := range els {
		e := cloneElement(els[i])
		jsonSafeElement(&e)
		e.Ref = Ref(snap.SnapshotID, i+1)
		e.Key = ""
		e.ParentKey = ""
		snap.Elements[i] = e
	}

	var prev *Snapshot
	if n := len(s.captures); n > 0 {
		latest := s.captures[n-1].snap
		if latest.SameScreenContext(snap) {
			prev = latest
		} else {
			s.invalidateLocked("app, window or context changed")
		}
	}
	used := make(map[string]bool)
	for _, c := range s.captures {
		for i := range c.snap.Elements {
			used[c.snap.Elements[i].Key] = true
		}
	}
	keys, occurrenceOnly := assignKeys(prev, snap.Elements, used, s.sessionID, seq)
	snap.occurrenceOnly = occurrenceOnly
	for i := range snap.Elements {
		snap.Elements[i].Key = keys[i]
	}
	for i := range snap.Elements {
		if p := snap.Elements[i].ParentIndex; p >= 0 {
			snap.Elements[i].ParentKey = snap.Elements[p].Key
		}
	}

	s.seq = seq
	s.last = at
	s.captures = append(s.captures, &capture{snap: snap})
	if len(s.captures) > Retained {
		drop := len(s.captures) - Retained
		s.evicted = s.captures[drop-1].snap.Sequence
		s.captures = append([]*capture(nil), s.captures[drop:]...)
	}
	return cloneSnapshot(snap), nil
}

// Current returns a copy of the latest capture, whether or not its refs were invalidated.
func (s *Store) Current() (*Snapshot, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.captures) == 0 {
		return nil, false
	}
	return cloneSnapshot(s.captures[len(s.captures)-1].snap), true
}

// CurrentValid returns a copy of the latest capture and whether its refs are still valid (no mutation or
// context change has invalidated it).
func (s *Store) CurrentValid() (*Snapshot, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.captures) == 0 {
		return nil, false
	}
	c := s.captures[len(s.captures)-1]
	return cloneSnapshot(c.snap), c.stale == ""
}

// Get returns a copy of a retained capture, whether or not its refs were invalidated.
func (s *Store) Get(snapshotID string) (*Snapshot, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if c := s.findLocked(snapshotID); c != nil {
		return cloneSnapshot(c.snap), true
	}
	return nil, false
}

// Invalidate makes every existing ref stale. Call it for every accepted mutation, even when its outcome is
// uncertain, and before any later capture.
func (s *Store) Invalidate(reason string) {
	if reason == "" {
		reason = "accepted mutation"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.invalidateLocked(reason)
}

func (s *Store) invalidateLocked(reason string) {
	for _, c := range s.captures {
		if c.stale == "" {
			c.stale = reason
		}
	}
}

// Resolve returns the snapshot and element a ref names. It fails with STALE_REFERENCE when the ref is
// malformed or unknown, or its snapshot is evicted, invalidated or not the current capture.
func (s *Store) Resolve(ref string) (*Snapshot, distiller.Element, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, idx, err := s.lookupLocked(ref)
	if err != nil {
		return nil, distiller.Element{}, err
	}
	if c != s.captures[len(s.captures)-1] {
		return nil, distiller.Element{}, stale(ref, "snapshot "+c.snap.SnapshotID+" is not current")
	}
	return cloneSnapshot(c.snap), cloneElement(c.snap.Elements[idx]), nil
}

// ResolveFresh is the reference path of an action: the caller captured fresh (the current capture) right
// before dispatch. The ref may name any retained capture whose refs were never invalidated: every mutation and
// every app, window or context change invalidates all earlier captures, so a valid ref means no mutation and the
// same screen context since it was taken (SPEC §10.4: initial-snapshot refs stay usable up to the first mutation,
// also after preconditions or a leading wait/assert). It must then pass Preflight against fresh. It returns the ref's snapshot and the fresh element to dispatch to.
func (s *Store) ResolveFresh(ref string, fresh *Snapshot) (*Snapshot, distiller.Element, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, idx, err := s.lookupLocked(ref)
	if err != nil {
		return nil, distiller.Element{}, err
	}
	n := len(s.captures)
	latest := s.captures[n-1]
	if fresh == nil || fresh.SnapshotID != latest.snap.SnapshotID || fresh.SessionID != s.sessionID {
		return nil, distiller.Element{}, stale(ref, "fresh snapshot is not the current capture")
	}
	if latest.stale != "" {
		return nil, distiller.Element{}, stale(ref, "fresh snapshot "+latest.snap.SnapshotID+" was invalidated: "+latest.stale)
	}
	el, err := Preflight(c.snap.Elements[idx], c.snap, latest.snap)
	if err != nil {
		return nil, distiller.Element{}, err
	}
	return cloneSnapshot(c.snap), el, nil
}

// lookupLocked finds a valid (retained, never invalidated) capture and the element index for ref.
func (s *Store) lookupLocked(ref string) (*capture, int, error) {
	id, seq, idx, ok := parseRef(ref)
	if !ok {
		return nil, 0, stale(ref, "malformed reference")
	}
	c := s.findLocked(id)
	switch {
	case c == nil && seq <= s.evicted:
		return nil, 0, stale(ref, "snapshot "+id+" was evicted")
	case c == nil:
		return nil, 0, stale(ref, "unknown snapshot "+id)
	case c.stale != "":
		return nil, 0, stale(ref, "snapshot "+id+" was invalidated: "+c.stale)
	case idx < 1 || idx > len(c.snap.Elements):
		return nil, 0, stale(ref, "no element "+strconv.Itoa(idx)+" in snapshot "+id)
	}
	return c, idx - 1, nil
}

func (s *Store) findLocked(id string) *capture {
	for _, c := range s.captures {
		if c.snap.SnapshotID == id {
			return c
		}
	}
	return nil
}

// parseRef accepts only the canonical form Ref(SnapshotID(seq), index) with seq >= 1 and index >= 1.
func parseRef(ref string) (id string, seq, idx int, ok bool) {
	if len(ref) > 64 {
		return "", 0, 0, false
	}
	id, num, found := strings.Cut(ref, ":")
	if !found || !strings.HasPrefix(id, "snap_") {
		return "", 0, 0, false
	}
	seq, err1 := strconv.Atoi(id[len("snap_"):])
	idx, err2 := strconv.Atoi(num)
	if err1 != nil || err2 != nil || seq < 1 || idx < 1 || Ref(SnapshotID(seq), idx) != ref {
		return "", 0, 0, false
	}
	return id, seq, idx, true
}

func stale(ref, why string) error {
	if len(ref) > 64 {
		ref = ref[:64] + "..."
	}
	return errcode.New(errcode.StaleReference, fmt.Sprintf("reference %q: %s", ref, why))
}

func validate(obs *driver.RawObservation, els []distiller.Element) error {
	bad := func(msg string) error { return errcode.New(errcode.DriverError, "invalid observation: "+msg) }
	if obs == nil {
		return bad("nil observation")
	}
	if !obs.Platform.Valid() {
		return bad("unknown platform")
	}
	if obs.Context != driver.ContextNative && obs.Context != driver.ContextWeb {
		return bad("unknown context")
	}
	for i := range els {
		if !els[i].Role.Valid() {
			return bad(fmt.Sprintf("element %d has an unknown role", i+1))
		}
		if p := els[i].ParentIndex; p < -1 || p >= i {
			return bad(fmt.Sprintf("element %d has parent index %d; parents must precede their children", i+1, p))
		}
	}
	return nil
}

func cloneSnapshot(s *Snapshot) *Snapshot {
	c := *s
	c.Warnings = append([]string{}, s.Warnings...)
	c.occurrenceOnly = append([]bool(nil), s.occurrenceOnly...)
	if s.NextCursor != nil {
		v := *s.NextCursor
		c.NextCursor = &v
	}
	c.Elements = make([]distiller.Element, len(s.Elements))
	for i := range s.Elements {
		c.Elements[i] = cloneElement(s.Elements[i])
	}
	return &c
}

func cloneElement(e distiller.Element) distiller.Element {
	e.Focusable = cloneBool(e.Focusable)
	e.Focused = cloneBool(e.Focused)
	e.Checked = cloneBool(e.Checked)
	e.Selected = cloneBool(e.Selected)
	e.Actions = append([]string{}, e.Actions...)
	e.Identity.AncestorPath = append([]string(nil), e.Identity.AncestorPath...)
	return e
}

func cloneBool(b *bool) *bool {
	if b == nil {
		return nil
	}
	v := *b
	return &v
}
