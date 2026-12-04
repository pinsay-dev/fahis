package snapshot

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// Paging (SPEC §8.2, §10.3 get_screen).
//
//   - A page is a Snapshot of one retained, immutable capture: its metadata and a contiguous run of its
//     elements, with their capture refs (display indices count over the whole capture).
//   - A page holds at most maxElements (<= MaxPageElements) elements and serializes to at most MaxPageBytes.
//   - A capture that fits one page is returned whole: complete:true, nextCursor:null. Every page of a capture
//     that does not fit is partial: complete:false, also the last one (whose nextCursor is null). An agent can
//     never infer absence from a page.
//   - A cursor is opaque: "c1_" + base64url(version, sequence, offset, HMAC-SHA256 over the session id, the
//     snapshot id and those fields with the Store's random key). It is bound to the session (the Store) and the
//     snapshot and expires when the capture is evicted.

// MaxPageElements is the most elements one page holds (SPEC §8.2).
const MaxPageElements = 200

// MaxPageBytes is the most bytes one page serializes to as JSON (SPEC §8.2).
const MaxPageBytes = 64 << 10

const (
	cursorPrefix  = "c1_"
	cursorVersion = 1
	cursorPayload = 1 + 8 + 8 // version, sequence, offset
)

// cursorLen is the fixed length of every cursor.
var cursorLen = len(cursorPrefix) + base64.RawURLEncoding.EncodedLen(cursorPayload+sha256.Size)

// Page returns one page of a retained capture.
//
// With cursor "", it is the first page of snapshotID ("" for the current capture). With a cursor, it is the
// page the cursor points to; snapshotID must then be "" or the cursor's snapshot. maxElements 0 means
// MaxPageElements.
//
// Errors: maxElements outside 0..MaxPageElements, a malformed or forged cursor, a cursor of another Store,
// or a snapshotID that is not the cursor's: INVALID_INPUT. An evicted or unknown snapshot (an expired
// cursor): STALE_REFERENCE. No capture yet: PRECONDITION_FAILED. An element that cannot fit a page:
// RESOURCE_LIMIT.
func (s *Store) Page(snapshotID, cursor string, maxElements int) (*Snapshot, error) {
	if maxElements == 0 {
		maxElements = MaxPageElements
	}
	if maxElements < 1 || maxElements > MaxPageElements {
		return nil, errcode.New(errcode.InvalidInput,
			fmt.Sprintf("maxElements %d is outside 1..%d", maxElements, MaxPageElements))
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	offset := 0
	var c *capture
	if cursor != "" {
		seq, off, ok := s.openCursor(cursor)
		if !ok {
			return nil, errcode.New(errcode.InvalidInput, "invalid cursor")
		}
		id := SnapshotID(seq)
		if snapshotID != "" && snapshotID != id {
			return nil, errcode.New(errcode.InvalidInput, "cursor belongs to another snapshot than "+quoteID(snapshotID))
		}
		if c = s.findLocked(id); c == nil {
			return nil, errcode.New(errcode.StaleReference, "cursor expired: snapshot "+id+" is no longer retained")
		}
		if off < 1 || off >= len(c.snap.Elements) {
			return nil, errcode.New(errcode.InvalidInput, "invalid cursor")
		}
		offset = off
	} else {
		var err error
		if c, err = s.captureLocked(snapshotID); err != nil {
			return nil, err
		}
	}
	return s.pageLocked(c.snap, offset, maxElements)
}

// captureLocked returns the capture snapshotID names ("" for the current one).
func (s *Store) captureLocked(snapshotID string) (*capture, error) {
	if snapshotID == "" {
		if len(s.captures) == 0 {
			return nil, errcode.New(errcode.PreconditionFailed, "no capture yet")
		}
		return s.captures[len(s.captures)-1], nil
	}
	if c := s.findLocked(snapshotID); c != nil {
		return c, nil
	}
	return nil, errcode.New(errcode.StaleReference, "snapshot "+quoteID(snapshotID)+" is not retained")
}

func quoteID(id string) string {
	if len(id) > 64 {
		id = id[:64] + "..."
	}
	return strconv.Quote(id)
}

// pageLocked builds the page of snap that starts at offset.
func (s *Store) pageLocked(snap *Snapshot, offset, maxElements int) (*Snapshot, error) {
	if offset == 0 {
		if full, ok := wholeSnapshot(snap, maxElements); ok {
			return full, nil
		}
	}
	page := cloneSnapshot(snap)
	page.Elements = []distiller.Element{}
	page.Complete = false
	placeholder := strings.Repeat("A", cursorLen) // the budget always reserves a cursor
	page.NextCursor = &placeholder
	head, err := json.Marshal(page)
	if err != nil {
		return nil, errcode.Wrap(errcode.ResourceLimit, "page metadata does not serialize", err)
	}
	size := len(head)
	n := 0
	for offset+n < len(snap.Elements) && n < maxElements {
		b, err := json.Marshal(snap.Elements[offset+n])
		if err != nil {
			return nil, errcode.Wrap(errcode.ResourceLimit, "element does not serialize", err)
		}
		add := len(b)
		if n > 0 {
			add++ // the comma
		}
		if size+add > MaxPageBytes {
			break
		}
		size += add
		n++
	}
	if n == 0 {
		return nil, errcode.New(errcode.ResourceLimit, fmt.Sprintf(
			"element %d of %s does not fit a %d-byte page", offset+1, snap.SnapshotID, MaxPageBytes))
	}
	end := offset + n
	page.Elements = make([]distiller.Element, n)
	for i := range page.Elements {
		page.Elements[i] = cloneElement(snap.Elements[offset+i])
	}
	page.NextCursor = nil
	if end < len(snap.Elements) {
		c := s.sealCursor(snap, end)
		page.NextCursor = &c
	}
	return page, nil
}

// wholeSnapshot returns snap as one complete page when it fits maxElements and MaxPageBytes.
func wholeSnapshot(snap *Snapshot, maxElements int) (*Snapshot, bool) {
	if len(snap.Elements) > maxElements {
		return nil, false
	}
	full := cloneSnapshot(snap)
	full.Complete = true
	full.NextCursor = nil
	b, err := json.Marshal(full)
	if err != nil || len(b) > MaxPageBytes {
		return nil, false
	}
	return full, true
}

// requiresPaging reports whether snap does not fit one default page.
func requiresPaging(snap *Snapshot) bool {
	_, ok := wholeSnapshot(snap, MaxPageElements)
	return !ok
}

func (s *Store) cursorMAC(snapshotID string, payload []byte) []byte {
	m := hmac.New(sha256.New, s.cursorKey[:])
	m.Write([]byte(enc("fahis-cursor", s.sessionID, snapshotID, string(payload))))
	return m.Sum(nil)
}

func (s *Store) sealCursor(snap *Snapshot, offset int) string {
	buf := make([]byte, cursorPayload, cursorPayload+sha256.Size)
	buf[0] = cursorVersion
	binary.BigEndian.PutUint64(buf[1:9], uint64(snap.Sequence))
	binary.BigEndian.PutUint64(buf[9:17], uint64(offset))
	buf = append(buf, s.cursorMAC(snap.SnapshotID, buf)...)
	return cursorPrefix + base64.RawURLEncoding.EncodeToString(buf)
}

// openCursor verifies a cursor of this Store and returns its sequence and offset.
func (s *Store) openCursor(cursor string) (seq, offset int, ok bool) {
	if len(cursor) != cursorLen || cursor[:len(cursorPrefix)] != cursorPrefix {
		return 0, 0, false
	}
	buf, err := base64.RawURLEncoding.Strict().DecodeString(cursor[len(cursorPrefix):])
	if err != nil || len(buf) != cursorPayload+sha256.Size || buf[0] != cursorVersion {
		return 0, 0, false
	}
	payload, mac := buf[:cursorPayload], buf[cursorPayload:]
	q := binary.BigEndian.Uint64(payload[1:9])
	o := binary.BigEndian.Uint64(payload[9:17])
	if q < 1 || q > 1<<40 || o > 1<<40 {
		return 0, 0, false
	}
	if !hmac.Equal(mac, s.cursorMAC(SnapshotID(int(q)), payload)) {
		return 0, 0, false
	}
	return int(q), int(o), true
}

// jsonSafe returns s with every invalid UTF-8 byte replaced by U+FFFD, as encoding/json writes it. Captures
// store serialized strings this way, so a snapshot's JSON decodes and re-encodes to the same bytes (an agent
// reconstructing from its decoded copy gets byte-identical JSON; T30).
func jsonSafe(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	for _, r := range s { // ranging yields utf8.RuneError for each invalid byte
		b.WriteRune(r)
	}
	return b.String()
}

// jsonSafeElement applies jsonSafe to every serialized string of e.
func jsonSafeElement(e *distiller.Element) {
	e.Name, e.Text = jsonSafe(e.Name), jsonSafe(e.Text)
	e.ResourceID, e.AccessibilityID = jsonSafe(e.ResourceID), jsonSafe(e.AccessibilityID)
	e.LayoutDirection, e.DirectionSource = jsonSafe(e.LayoutDirection), jsonSafe(e.DirectionSource)
	for i := range e.Actions {
		e.Actions[i] = jsonSafe(e.Actions[i])
	}
}

// jsonSafeMetadata applies jsonSafe to every serialized string of m.
func jsonSafeMetadata(m *Metadata) {
	m.AppID, m.Locale, m.LayoutDirection = jsonSafe(m.AppID), jsonSafe(m.Locale), jsonSafe(m.LayoutDirection)
	m.AppCrash = jsonSafe(m.AppCrash)
	m.Viewport.Unit = jsonSafe(m.Viewport.Unit)
	for i := range m.Warnings {
		m.Warnings[i] = jsonSafe(m.Warnings[i])
	}
}
