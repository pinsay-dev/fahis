package snapshot

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// Diffs (SPEC §8.4, §10.3 get_screen_diff).
//
// Correspondence is the key lineage Capture already assigned (keys.go): two elements correspond exactly when
// they carry the same key. Keys follow the SPEC priority (platform ID, accessibility ID, structure,
// conservative evidence), and an ambiguous element gets a new key, so ambiguity is a removal plus an addition.
//
// A non-reset diff from base to the current capture partitions base's keys into removed, updated and
// unchanged (unchangedRefs); everything else in order is added. "Changed" compares the element's JSON without
// its ref. unchangedRefs gives the fresh ref of every unchanged element, so no reconstructed element keeps an
// old ref.
//
// The diff is a reset (the current capture's first page) when the base is missing or evicted, the base
// needs paging (an agent may hold only part of it), the current capture needs paging, any capture from base
// to current changed session, platform, app, context or window, a key is empty or repeated, or the diff is
// over MaxPageBytes or not smaller than the full current snapshot.

// UpdatedElement replaces the whole prior element with key Key.
type UpdatedElement struct {
	Key     string            `json:"key"`
	Element distiller.Element `json:"element"`
}

// Diff is a get_screen_diff result (SPEC §10.1 Diff). When Reset is true only Snapshot is set; otherwise
// every other field is.
type Diff struct {
	Reset    bool
	Snapshot *Snapshot

	BaseSnapshotID string
	SnapshotID     string
	Metadata       Metadata
	Added          []distiller.Element
	Updated        []UpdatedElement
	Removed        []string
	UnchangedRefs  map[string]string
	Order          []string
	Complete       bool
}

type resetJSON struct {
	Reset    bool      `json:"reset"`
	Snapshot *Snapshot `json:"snapshot"`
}

type diffJSON struct {
	BaseSnapshotID string              `json:"baseSnapshotId"`
	SnapshotID     string              `json:"snapshotId"`
	Reset          bool                `json:"reset"`
	Metadata       Metadata            `json:"metadata"`
	Added          []distiller.Element `json:"added"`
	Updated        []UpdatedElement    `json:"updated"`
	Removed        []string            `json:"removed"`
	UnchangedRefs  map[string]string   `json:"unchangedRefs"`
	Order          []string            `json:"order"`
	Complete       bool                `json:"complete"`
}

// MarshalJSON writes exactly one of the two SPEC §10.1 Diff shapes. Nil lists and maps are written empty.
func (d Diff) MarshalJSON() ([]byte, error) {
	if d.Reset {
		if d.Snapshot == nil {
			return nil, fmt.Errorf("snapshot: reset diff without a snapshot")
		}
		return json.Marshal(resetJSON{Reset: true, Snapshot: d.Snapshot})
	}
	j := diffJSON{
		BaseSnapshotID: d.BaseSnapshotID, SnapshotID: d.SnapshotID, Metadata: d.Metadata,
		Added: d.Added, Updated: d.Updated, Removed: d.Removed, UnchangedRefs: d.UnchangedRefs, Order: d.Order,
		Complete: d.Complete,
	}
	if j.Metadata.Warnings == nil {
		j.Metadata.Warnings = []string{}
	}
	if j.Added == nil {
		j.Added = []distiller.Element{}
	}
	if j.Updated == nil {
		j.Updated = []UpdatedElement{}
	}
	if j.Removed == nil {
		j.Removed = []string{}
	}
	if j.UnchangedRefs == nil {
		j.UnchangedRefs = map[string]string{}
	}
	if j.Order == nil {
		j.Order = []string{}
	}
	return json.Marshal(j)
}

// UnmarshalJSON reads either Diff shape, rejecting unknown members.
func (d *Diff) UnmarshalJSON(data []byte) error {
	var probe struct {
		Reset *bool `json:"reset"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return err
	}
	if probe.Reset == nil {
		return fmt.Errorf("snapshot: diff without reset")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if *probe.Reset {
		var r resetJSON
		if err := dec.Decode(&r); err != nil {
			return err
		}
		if r.Snapshot == nil {
			return fmt.Errorf("snapshot: reset diff without a snapshot")
		}
		*d = Diff{Reset: true, Snapshot: r.Snapshot}
		return nil
	}
	var j diffJSON
	if err := dec.Decode(&j); err != nil {
		return err
	}
	*d = Diff{
		BaseSnapshotID: j.BaseSnapshotID, SnapshotID: j.SnapshotID, Metadata: j.Metadata,
		Added: j.Added, Updated: j.Updated, Removed: j.Removed, UnchangedRefs: j.UnchangedRefs, Order: j.Order,
		Complete: j.Complete,
	}
	return nil
}

// Diff returns the diff from the retained capture baseSnapshotID to the current capture, or a reset carrying
// the current capture's first page. It fails only when there is no capture (PRECONDITION_FAILED) or the
// current capture cannot be paged (RESOURCE_LIMIT).
func (s *Store) Diff(baseSnapshotID string) (*Diff, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n := len(s.captures)
	if n == 0 {
		return nil, errcode.New(errcode.PreconditionFailed, "no capture yet")
	}
	cur := s.captures[n-1].snap
	reset := func() (*Diff, error) {
		page, err := s.pageLocked(cur, 0, MaxPageElements)
		if err != nil {
			return nil, err
		}
		return &Diff{Reset: true, Snapshot: page}, nil
	}

	b := -1
	for i, c := range s.captures {
		if c.snap.SnapshotID == baseSnapshotID {
			b = i
		}
	}
	if b < 0 { // missing, evicted or never existed
		return reset()
	}
	base := s.captures[b].snap
	if requiresPaging(cur) || requiresPaging(base) {
		return reset()
	}
	for i := b + 1; i < n; i++ {
		if !s.captures[i-1].snap.SameScreenContext(s.captures[i].snap) {
			return reset()
		}
	}
	d, ok := diffSnapshots(base, cur)
	if !ok {
		return reset()
	}
	db, err := json.Marshal(d)
	if err != nil {
		return reset()
	}
	full, _ := wholeSnapshot(cur, MaxPageElements) // fits: requiresPaging(cur) is false
	fb, err := json.Marshal(full)
	if err != nil || len(db) > MaxPageBytes || len(db) >= len(fb) {
		return reset()
	}
	return d, nil
}

// diffSnapshots computes the non-reset diff from base to cur with no size or context gate. ok is false when
// a key is empty or repeated in either snapshot.
func diffSnapshots(base, cur *Snapshot) (*Diff, bool) {
	baseAt, ok := keyIndex(base.Elements)
	if !ok {
		return nil, false
	}
	if _, ok := keyIndex(cur.Elements); !ok {
		return nil, false
	}
	d := &Diff{
		BaseSnapshotID: base.SnapshotID,
		SnapshotID:     cur.SnapshotID,
		Metadata:       cloneMetadata(cur.Metadata),
		Added:          []distiller.Element{},
		Updated:        []UpdatedElement{},
		Removed:        []string{},
		UnchangedRefs:  map[string]string{},
		Order:          make([]string, 0, len(cur.Elements)),
		Complete:       true,
	}
	kept := make(map[string]bool, len(cur.Elements))
	for i := range cur.Elements {
		e := &cur.Elements[i]
		d.Order = append(d.Order, e.Key)
		j, found := baseAt[e.Key]
		if !found {
			d.Added = append(d.Added, cloneElement(*e))
			continue
		}
		kept[e.Key] = true
		if sameContent(&base.Elements[j], e) {
			d.UnchangedRefs[e.Key] = e.Ref
		} else {
			d.Updated = append(d.Updated, UpdatedElement{Key: e.Key, Element: cloneElement(*e)})
		}
	}
	for i := range base.Elements {
		if k := base.Elements[i].Key; !kept[k] {
			d.Removed = append(d.Removed, k)
		}
	}
	return d, true
}

// keyIndex maps each key to its element index; ok is false when a key is empty or repeated.
func keyIndex(els []distiller.Element) (map[string]int, bool) {
	at := make(map[string]int, len(els))
	for i := range els {
		k := els[i].Key
		if k == "" {
			return nil, false
		}
		if _, dup := at[k]; dup {
			return nil, false
		}
		at[k] = i
	}
	return at, true
}

// sameContent compares the serialized elements without their refs.
func sameContent(a, b *distiller.Element) bool {
	x, y := *a, *b
	x.Ref, y.Ref = "", ""
	xb, err1 := json.Marshal(x)
	yb, err2 := json.Marshal(y)
	return err1 == nil && err2 == nil && bytes.Equal(xb, yb)
}

func cloneMetadata(m Metadata) Metadata {
	m.Warnings = append([]string{}, m.Warnings...)
	return m
}

// Reconstruct applies d to base (SPEC §8.4 reconstruction) and returns the new snapshot. A reset diff
// returns a copy of its snapshot. A non-reset diff needs base to be the complete snapshot d names, and must
// be a valid partition of base's keys; anything else is INVALID_INPUT.
func Reconstruct(base *Snapshot, d *Diff) (*Snapshot, error) {
	bad := func(format string, a ...any) (*Snapshot, error) {
		return nil, errcode.New(errcode.InvalidInput, "diff: "+fmt.Sprintf(format, a...))
	}
	if d == nil {
		return bad("nil diff")
	}
	if d.Reset {
		if d.Snapshot == nil {
			return bad("reset without a snapshot")
		}
		return cloneSnapshot(d.Snapshot), nil
	}
	if d.BaseSnapshotID == "" || d.SnapshotID == "" {
		return bad("diff has an empty snapshot id")
	}
	if base == nil || base.SnapshotID != d.BaseSnapshotID {
		return bad("base is not snapshot %s", quoteID(d.BaseSnapshotID))
	}
	if !base.Complete || base.NextCursor != nil {
		return bad("base %s is a partial page", base.SnapshotID)
	}
	if !d.Complete {
		return bad("non-reset diff must be complete")
	}
	baseAt, ok := keyIndex(base.Elements)
	if !ok {
		return bad("base has an empty or repeated key")
	}

	// 1-4: classify every base key as removed, updated or unchanged, exactly once.
	state := make(map[string]string, len(base.Elements)) // key -> "removed", "updated", "unchanged"
	mark := func(k, as string) error {
		if _, inBase := baseAt[k]; !inBase {
			return fmt.Errorf("%s key %s is not in the base", as, quoteID(k))
		}
		if prev, seen := state[k]; seen {
			return fmt.Errorf("key %s is both %s and %s", quoteID(k), prev, as)
		}
		state[k] = as
		return nil
	}
	for _, k := range d.Removed {
		if err := mark(k, "removed"); err != nil {
			return bad("%v", err)
		}
	}
	updated := make(map[string]*distiller.Element, len(d.Updated))
	for i := range d.Updated {
		u := &d.Updated[i]
		if u.Element.Key != u.Key {
			return bad("updated key %s holds an element with key %s", quoteID(u.Key), quoteID(u.Element.Key))
		}
		if err := mark(u.Key, "updated"); err != nil {
			return bad("%v", err)
		}
		updated[u.Key] = &u.Element
	}
	for k := range d.UnchangedRefs {
		if err := mark(k, "unchanged"); err != nil {
			return bad("%v", err)
		}
	}
	if len(state) != len(base.Elements) {
		return bad("%d of %d base keys are neither removed, updated nor unchanged",
			len(base.Elements)-len(state), len(base.Elements))
	}
	added := make(map[string]*distiller.Element, len(d.Added))
	for i := range d.Added {
		e := &d.Added[i]
		if e.Key == "" {
			return bad("added element without a key")
		}
		if _, inBase := baseAt[e.Key]; inBase {
			return bad("added key %s is in the base", quoteID(e.Key))
		}
		if _, dup := added[e.Key]; dup {
			return bad("added key %s repeats", quoteID(e.Key))
		}
		added[e.Key] = e
	}

	// 5: order holds every current key exactly once.
	if len(d.Order) != len(base.Elements)-len(d.Removed)+len(d.Added) {
		return bad("order has %d keys, want %d", len(d.Order), len(base.Elements)-len(d.Removed)+len(d.Added))
	}
	out := &Snapshot{
		Metadata:   cloneMetadata(d.Metadata), // 6
		SnapshotID: d.SnapshotID,              // 7
		Complete:   true,
		NextCursor: nil,
		Elements:   make([]distiller.Element, 0, len(d.Order)),
	}
	placed := make(map[string]bool, len(d.Order))
	refs := make(map[string]bool, len(d.Order))
	for _, k := range d.Order {
		if placed[k] {
			return bad("order repeats key %s", quoteID(k))
		}
		placed[k] = true
		var e distiller.Element
		switch {
		case added[k] != nil:
			e = cloneElement(*added[k])
		case state[k] == "updated":
			e = cloneElement(*updated[k])
		case state[k] == "unchanged":
			e = cloneElement(base.Elements[baseAt[k]])
			e.Ref = d.UnchangedRefs[k]
		default:
			return bad("order key %s is removed or unknown", quoteID(k))
		}
		if e.Ref == "" || refs[e.Ref] {
			return bad("element %s has an empty or repeated ref", quoteID(k))
		}
		if id, _, _, ok := parseRef(e.Ref); !ok || id != d.SnapshotID {
			return bad("element %s has ref %s outside snapshot %s", quoteID(k), quoteID(e.Ref), quoteID(d.SnapshotID))
		}
		refs[e.Ref] = true
		out.Elements = append(out.Elements, e)
	}
	return out, nil
}

// SameContent reports whether a and b show the same screen: both complete, the same session, platform, app, context and
// window, and the same elements in the same order, compared without their refs and keys but with what their JSON
// leaves out (the untruncated name and text of a long element, the parent index).
func SameContent(a, b *Snapshot) bool {
	if a == nil || b == nil || !a.Complete || !b.Complete || !a.SameScreenContext(b) || len(a.Elements) != len(b.Elements) {
		return false
	}
	for i := range a.Elements {
		x, y := a.Elements[i], b.Elements[i]
		if x.FullName != y.FullName || x.FullText != y.FullText || x.ParentIndex != y.ParentIndex {
			return false
		}
		x.Key, y.Key, x.ParentKey, y.ParentKey = "", "", "", ""
		if !sameContent(&x, &y) {
			return false
		}
	}
	return true
}
