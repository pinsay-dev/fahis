package snapshot

import (
	"encoding/json"
	"reflect"
	"slices"
	"sort"
	"testing"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// agentCopy is what an agent holds of a snapshot: its JSON, decoded.
func agentCopy(t testing.TB, s *Snapshot) *Snapshot {
	t.Helper()
	var out Snapshot
	if err := json.Unmarshal(mustJSON(t, s), &out); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	return &out
}

// wire sends d through JSON, as get_screen_diff does.
func wire(t testing.TB, d *Diff) *Diff {
	t.Helper()
	var out Diff
	if err := json.Unmarshal(mustJSON(t, d), &out); err != nil {
		t.Fatalf("decode diff: %v", err)
	}
	return &out
}

// wantExact reconstructs next from base and d through JSON and compares the JSON byte for byte.
func wantExact(t testing.TB, base, next *Snapshot, d *Diff) {
	t.Helper()
	got, err := Reconstruct(agentCopy(t, base), wire(t, d))
	if err != nil {
		t.Fatalf("Reconstruct: %v", err)
	}
	if g, w := mustJSON(t, got), mustJSON(t, next); string(g) != string(w) {
		t.Fatalf("reconstruction differs:\ngot  %s\nwant %s", g, w)
	}
}

func mustDiff(t testing.TB, s *Store, base string) *Diff {
	t.Helper()
	d, err := s.Diff(base)
	if err != nil {
		t.Fatalf("Diff(%s): %v", base, err)
	}
	return d
}

func wantReset(t testing.TB, s *Store, d *Diff, what string) {
	t.Helper()
	if !d.Reset {
		t.Fatalf("%s: got a non-reset diff, want reset", what)
	}
	first, err := s.Page("", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if string(mustJSON(t, d.Snapshot)) != string(mustJSON(t, first)) {
		t.Fatalf("%s: reset snapshot is not the current first page", what)
	}
	var shape map[string]json.RawMessage
	if err := json.Unmarshal(mustJSON(t, d), &shape); err != nil || len(shape) != 2 || shape["reset"] == nil || shape["snapshot"] == nil {
		t.Fatalf("%s: reset JSON has members %v", what, slices.Sorted(mapsKeys(shape)))
	}
}

func mapsKeys[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// bigScreen is loginScreen with a long list under it, so a small change gives a diff far smaller than the
// full snapshot.
func bigScreen() []node {
	nodes := loginScreen()
	for i := range 40 {
		nodes = append(nodes, node{parent: 0, role: distiller.RoleListItem, class: "android.widget.TextView",
			text: "row " + string(rune('A'+i%26)) + string(rune('a'+i/26)), bounds: driver.Bounds{0, 1600 + i*20, 1080, 1620 + i*20}})
	}
	return nodes
}

func TestDiffUnchangedScreen(t *testing.T) {
	s := NewStore("sess_01")
	base := mustCapture(t, s, obs("app", "w"), screen(bigScreen()))
	next := mustCapture(t, s, obs("app", "w"), screen(bigScreen()))
	d := mustDiff(t, s, base.SnapshotID)
	if d.Reset {
		t.Fatal("unchanged screen gave a reset")
	}
	// The duplicate Retry buttons are occurrence-only: removed and added again, never unchanged.
	if len(d.Updated) != 0 || len(d.Removed) != 2 || len(d.Added) != 2 {
		t.Fatalf("added %d updated %d removed %d", len(d.Added), len(d.Updated), len(d.Removed))
	}
	if len(d.UnchangedRefs) != len(next.Elements)-2 {
		t.Fatalf("unchangedRefs has %d entries", len(d.UnchangedRefs))
	}
	for _, e := range next.Elements {
		if r, ok := d.UnchangedRefs[e.Key]; ok && r != e.Ref {
			t.Fatalf("unchanged %s maps to %s", e.Ref, r)
		}
	}
	if !reflect.DeepEqual(d.Order, keysOf(next)) {
		t.Fatal("order is not every current key in snapshot order")
	}
	wantExact(t, base, next, d)
}

func TestDiffUpdatesInsertionsAndRemovals(t *testing.T) {
	s := NewStore("sess_01")
	base := mustCapture(t, s, obs("app", "w"), screen(bigScreen()))
	nodes := bigScreen()
	nodes[2].text = "other@example.com"                                                                                // updated (platform ID)
	nodes[6].disabled = true                                                                                           // updated (accessibility ID)
	nodes = append(nodes[:10], nodes[11:]...)                                                                          // removed row
	nodes = append(nodes, node{parent: 0, role: distiller.RoleText, text: "error", bounds: driver.Bounds{1, 2, 3, 4}}) // added
	next := mustCapture(t, s, obs("app", "w"), screen(nodes))
	d := mustDiff(t, s, base.SnapshotID)
	if d.Reset {
		t.Fatal("small change gave a reset")
	}
	var upd []string
	for _, u := range d.Updated {
		upd = append(upd, u.Key)
	}
	if !slices.Contains(upd, base.Elements[2].Key) || !slices.Contains(upd, base.Elements[6].Key) {
		t.Fatalf("updated %v misses the changed field or button", upd)
	}
	if !slices.Contains(d.Removed, base.Elements[10].Key) {
		t.Fatalf("removed %v misses the deleted row", d.Removed)
	}
	if d.Metadata.Sequence != next.Sequence || d.SnapshotID != next.SnapshotID || d.BaseSnapshotID != base.SnapshotID {
		t.Fatal("diff ids or metadata")
	}
	wantExact(t, base, next, d)
	// A diff from an older retained base also reconstructs exactly.
	next2 := mustCapture(t, s, obs("app", "w"), screen(bigScreen()))
	wantExact(t, base, next2, mustDiff(t, s, base.SnapshotID))
	wantExact(t, next, next2, mustDiff(t, s, next.SnapshotID))
}

func TestDiffMetadataReplacement(t *testing.T) {
	s := NewStore("sess_01")
	base := mustCapture(t, s, obs("app", "w"), screen(bigScreen()))
	o := obs("app", "w")
	o.Warnings = []string{"offscreen elements pruned"}
	o.Locale = "en-US"
	o.Viewport.Rotation = 90
	next := mustCapture(t, s, o, screen(bigScreen()))
	d := mustDiff(t, s, base.SnapshotID)
	if d.Reset || d.Metadata.Locale != "en-US" || len(d.Metadata.Warnings) != 1 {
		t.Fatalf("metadata not replaced: %+v", d.Metadata)
	}
	wantExact(t, base, next, d)
}

func TestDiffJSONShape(t *testing.T) {
	s := NewStore("sess_01")
	base := mustCapture(t, s, obs("app", "w"), screen(bigScreen()))
	mustCapture(t, s, obs("app", "w"), screen(bigScreen()))
	var shape map[string]json.RawMessage
	if err := json.Unmarshal(mustJSON(t, mustDiff(t, s, base.SnapshotID)), &shape); err != nil {
		t.Fatal(err)
	}
	want := []string{"added", "baseSnapshotId", "complete", "metadata", "order", "removed", "reset", "snapshotId", "unchangedRefs", "updated"}
	if got := slices.Sorted(mapsKeys(shape)); !reflect.DeepEqual(got, want) {
		t.Fatalf("members %v", got)
	}
	if string(shape["updated"]) != "[]" || string(shape["reset"]) != "false" || string(shape["complete"]) != "true" {
		t.Fatalf("updated %s reset %s complete %s", shape["updated"], shape["reset"], shape["complete"])
	}
	empty, _ := json.Marshal(Diff{})
	var m map[string]json.RawMessage
	_ = json.Unmarshal(empty, &m)
	for _, k := range []string{"added", "updated", "removed", "order"} {
		if string(m[k]) != "[]" {
			t.Fatalf("zero diff %s = %s", k, m[k])
		}
	}
	if string(m["unchangedRefs"]) != "{}" {
		t.Fatalf("zero diff unchangedRefs = %s", m["unchangedRefs"])
	}
	var d Diff
	if err := json.Unmarshal([]byte(`{"reset":true,"snapshot":{},"extra":1}`), &d); err == nil {
		t.Fatal("unknown member accepted")
	}
	if err := json.Unmarshal([]byte(`{"snapshot":{}}`), &d); err == nil {
		t.Fatal("diff without reset accepted")
	}
}

func TestDiffResets(t *testing.T) {
	t.Run("unknown base", func(t *testing.T) {
		s := NewStore("sess_01")
		mustCapture(t, s, obs("app", "w"), screen(bigScreen()))
		for _, id := range []string{"snap_0099", "", "garbage"} {
			wantReset(t, s, mustDiff(t, s, id), "base "+id)
		}
	})
	t.Run("evicted base", func(t *testing.T) {
		s := NewStore("sess_01")
		base := mustCapture(t, s, obs("app", "w"), screen(bigScreen()))
		for range Retained - 1 {
			mustCapture(t, s, obs("app", "w"), screen(bigScreen()))
		}
		if d := mustDiff(t, s, base.SnapshotID); d.Reset {
			t.Fatal("still-retained base gave a reset")
		}
		mustCapture(t, s, obs("app", "w"), screen(bigScreen()))
		wantReset(t, s, mustDiff(t, s, base.SnapshotID), "evicted base")
	})
	t.Run("partial base", func(t *testing.T) {
		s := NewStore("sess_01")
		base := mustCapture(t, s, obs("app", "w"), screen(listScreen(250, 4)))
		mustCapture(t, s, obs("app", "w"), screen(listScreen(150, 4)))
		wantReset(t, s, mustDiff(t, s, base.SnapshotID), "base needing pages")
		s2 := NewStore("sess_01")
		base = mustCapture(t, s2, obs("app", "w"), screen(listScreen(150, 1000))) // over 64 KiB
		mustCapture(t, s2, obs("app", "w"), screen(listScreen(10, 4)))
		wantReset(t, s2, mustDiff(t, s2, base.SnapshotID), "base over the byte limit")
	})
	t.Run("current needs paging", func(t *testing.T) {
		s := NewStore("sess_01")
		base := mustCapture(t, s, obs("app", "w"), screen(listScreen(150, 4)))
		mustCapture(t, s, obs("app", "w"), screen(listScreen(250, 4)))
		d := mustDiff(t, s, base.SnapshotID)
		wantReset(t, s, d, "current needing pages")
		if d.Snapshot.Complete || d.Snapshot.NextCursor == nil {
			t.Fatal("reset page of a paged capture must be partial with a cursor")
		}
	})
	t.Run("context changed", func(t *testing.T) {
		s := NewStore("sess_01")
		base := mustCapture(t, s, obs("app", "w"), screen(bigScreen()))
		mustCapture(t, s, obs("app", "other"), screen(bigScreen()))
		wantReset(t, s, mustDiff(t, s, base.SnapshotID), "window changed")
		mustCapture(t, s, obs("app", "w"), screen(bigScreen()))
		wantReset(t, s, mustDiff(t, s, base.SnapshotID), "window changed and back")
		o := obs("app", "w")
		o.Context = driver.ContextWeb
		mustCapture(t, s, o, screen(bigScreen()))
		wantReset(t, s, mustDiff(t, s, "snap_0003"), "context changed")
	})
	t.Run("not smaller", func(t *testing.T) {
		s := NewStore("sess_01")
		base := mustCapture(t, s, obs("app", "w"), screen(loginScreen()))
		nodes := loginScreen()
		for i := range nodes {
			nodes[i].text += "!"
			nodes[i].bounds[3]++
		}
		mustCapture(t, s, obs("app", "w"), screen(nodes))
		wantReset(t, s, mustDiff(t, s, base.SnapshotID), "everything changed")
	})
	t.Run("empty store", func(t *testing.T) {
		_, err := NewStore("sess_01").Diff("snap_0001")
		wantCode(t, err, errcode.PreconditionFailed, "empty store")
	})
}

func TestReconstructRejectsInconsistentDiffs(t *testing.T) {
	s := NewStore("sess_01")
	base := mustCapture(t, s, obs("app", "w"), screen(bigScreen()))
	nodes := bigScreen()
	nodes[2].text = "changed"
	nodes = append(nodes[:12], nodes[13:]...)
	nodes = append(nodes, node{parent: 0, role: distiller.RoleText, text: "new", bounds: driver.Bounds{1, 2, 3, 4}})
	mustCapture(t, s, obs("app", "w"), screen(nodes))
	good := mustDiff(t, s, base.SnapshotID)
	if good.Reset || len(good.Added) == 0 || len(good.Removed) == 0 || len(good.Updated) == 0 {
		t.Fatalf("fixture diff: reset=%v", good.Reset)
	}
	someUnchanged := ""
	for k := range good.UnchangedRefs {
		someUnchanged = k
		break
	}
	cases := map[string]func(d *Diff, b *Snapshot){
		"wrong base":            func(d *Diff, b *Snapshot) { d.BaseSnapshotID = "snap_0002" },
		"partial base":          func(d *Diff, b *Snapshot) { b.Complete = false },
		"base with cursor":      func(d *Diff, b *Snapshot) { c := "x"; b.NextCursor = &c },
		"incomplete":            func(d *Diff, b *Snapshot) { d.Complete = false },
		"removed unknown":       func(d *Diff, b *Snapshot) { d.Removed = append(d.Removed, "k_nothere") },
		"removed twice":         func(d *Diff, b *Snapshot) { d.Removed = append(d.Removed, d.Removed[0]) },
		"removed and unchanged": func(d *Diff, b *Snapshot) { d.Removed = append(d.Removed, someUnchanged) },
		"missing unchanged":     func(d *Diff, b *Snapshot) { delete(d.UnchangedRefs, someUnchanged) },
		"updated key mismatch":  func(d *Diff, b *Snapshot) { d.Updated[0].Element.Key = "k_other" },
		"added in base":         func(d *Diff, b *Snapshot) { d.Added[0].Key = someUnchanged },
		"order short":           func(d *Diff, b *Snapshot) { d.Order = d.Order[1:] },
		"order repeat":          func(d *Diff, b *Snapshot) { d.Order[1] = d.Order[0] },
		"order removed key": func(d *Diff, b *Snapshot) {
			d.Order[slices.Index(d.Order, someUnchanged)] = d.Removed[0]
		},
		"repeated ref": func(d *Diff, b *Snapshot) {
			keys := slices.Sorted(mapsKeys(d.UnchangedRefs))
			d.UnchangedRefs[keys[0]] = d.UnchangedRefs[keys[1]]
		},
		"reset without snapshot": func(d *Diff, b *Snapshot) { *d = Diff{Reset: true} },
		"empty base id":          func(d *Diff, b *Snapshot) { d.BaseSnapshotID = ""; b.SnapshotID = "" },
		"empty snapshot id":      func(d *Diff, b *Snapshot) { d.SnapshotID = "" },
		"old ref kept": func(d *Diff, b *Snapshot) {
			d.UnchangedRefs[someUnchanged] = b.Elements[0].Ref
		},
	}
	names := slices.Sorted(mapsKeys(cases))
	sort.Strings(names)
	for _, name := range names {
		d, b := wire(t, good), agentCopy(t, base)
		cases[name](d, b)
		_, err := Reconstruct(b, d)
		wantCode(t, err, errcode.InvalidInput, name)
	}
	if _, err := Reconstruct(nil, wire(t, good)); err == nil {
		t.Fatal("nil base accepted")
	}
	if _, err := Reconstruct(agentCopy(t, base), nil); err == nil {
		t.Fatal("nil diff accepted")
	}
}

// FuzzReconstruct: for any pair of related screens, Reconstruct(base, Diff(base, next)) equals next byte for
// byte as JSON, through the wire; resets happen exactly when they must, and carry the current first page.
func FuzzReconstruct(f *testing.F) {
	f.Add([]byte{3, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20})
	f.Add([]byte{0, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9})
	f.Add([]byte{1, 200, 17, 3, 0, 0, 0, 1, 2, 250, 251, 252, 253, 7, 7, 7, 7, 1, 2, 3})
	f.Add([]byte{2, 40, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3, 4, 4, 4, 4, 5, 5, 5, 5, 6, 6, 6, 6})
	f.Add([]byte{4, 30, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6})
	f.Add([]byte{5, 30, 0, 255, 0, 255, 0, 255, 0, 255, 0, 255, 0, 255})
	f.Add([]byte{7, 30, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5})
	f.Fuzz(func(t *testing.T, data []byte) {
		r := &byteReader{data: data}
		mode := r.next()
		baseNodes := fuzzNodes(r, int(r.next()%48))
		if mode%8 == 1 { // a base that needs paging
			baseNodes = append(baseNodes, listScreen(MaxPageElements, 4)...)
			fixParents(baseNodes, len(baseNodes)-MaxPageElements-1)
		}
		nextNodes := fuzzMutate(r, baseNodes)

		s := NewStore("sess_fz")
		base := mustCapture(t, s, obs("app", "w"), screen(baseNodes))
		extra := 0
		switch mode % 8 {
		case 2:
			extra = int(r.next() % 3) // captures in between
		case 3:
			extra = Retained // base evicted
		}
		for range extra {
			mustCapture(t, s, obs("app", "w"), screen(fuzzMutate(r, baseNodes)))
		}
		window := "w"
		if mode%8 == 4 {
			window = "w2"
		}
		next := mustCapture(t, s, obs("app", window), screen(nextNodes))

		d := mustDiff(t, s, base.SnapshotID)
		mustReset := mode%8 == 1 || mode%8 == 3 || mode%8 == 4 || requiresPaging(next)
		if mustReset {
			wantReset(t, s, d, "fuzz mode "+string(rune('0'+mode%8)))
		}
		if d.Reset {
			first, _ := s.Page("", "", 0)
			got, err := Reconstruct(agentCopy(t, base), wire(t, d))
			if err != nil || string(mustJSON(t, got)) != string(mustJSON(t, first)) {
				t.Fatalf("reset reconstruction: %v", err)
			}
		} else {
			wantExact(t, base, next, d)
			wantPartition(t, base, next, d)
		}

		// The exactness property without the size and context gates.
		if mode%8 != 1 && mode%8 != 3 && !requiresPaging(next) {
			raw, ok := diffSnapshots(base, next)
			if !ok {
				t.Fatal("Capture produced an empty or repeated key")
			}
			wantExact(t, base, next, raw)
			wantPartition(t, base, next, raw)
		}
	})
}

// wantPartition checks removed, updated and unchanged partition base's keys and order is next's keys.
func wantPartition(t testing.TB, base, next *Snapshot, d *Diff) {
	t.Helper()
	seen := map[string]int{}
	for _, k := range d.Removed {
		seen[k]++
	}
	for _, u := range d.Updated {
		seen[u.Key]++
	}
	for k := range d.UnchangedRefs {
		seen[k]++
	}
	if len(seen) != len(base.Elements) {
		t.Fatalf("partition covers %d of %d base keys", len(seen), len(base.Elements))
	}
	for _, e := range base.Elements {
		if seen[e.Key] != 1 {
			t.Fatalf("base key %s classified %d times", e.Key, seen[e.Key])
		}
	}
	if !reflect.DeepEqual(d.Order, keysOf(next)) {
		t.Fatal("order is not next's keys")
	}
	for k, ref := range d.UnchangedRefs {
		i := slices.Index(d.Order, k)
		if next.Elements[i].Ref != ref {
			t.Fatalf("unchanged %s maps to %s, current ref %s", k, ref, next.Elements[i].Ref)
		}
	}
}

type byteReader struct {
	data []byte
	i    int
}

func (r *byteReader) next() byte {
	if r.i >= len(r.data) {
		return 0
	}
	b := r.data[r.i]
	r.i++
	return b
}

var diffFuzzRoles = []distiller.Role{distiller.RoleButton, distiller.RoleInput, distiller.RoleText, distiller.RoleContainer, distiller.RoleListItem}
var diffFuzzWords = []string{"", "OK", "Retry", "تسجيل", "a\u202eb", "<x&y>", "row", "\xff"}

func fuzzNode(r *byteReader, i int) node {
	b := r.next()
	n := node{
		parent: -1,
		role:   diffFuzzRoles[int(b)%len(diffFuzzRoles)],
		class:  []string{"A", "B"}[int(b>>3)%2],
		text:   diffFuzzWords[int(r.next())%len(diffFuzzWords)],
	}
	if i > 0 {
		if p := int(r.next()); p%4 != 0 {
			n.parent = p % i
		}
	}
	if b&0x20 != 0 {
		n.rid = "id/" + string(rune('a'+r.next()%4))
	}
	if b&0x40 != 0 {
		n.aid = "acc" + string(rune('a'+r.next()%4))
	}
	n.sensitive = b&0x80 != 0 && n.role == distiller.RoleInput
	y := int(r.next())
	n.bounds = driver.Bounds{0, y, 100, y + int(r.next()%50)}
	n.disabled = r.next()%5 == 0
	return n
}

func fuzzNodes(r *byteReader, n int) []node {
	nodes := make([]node, n)
	for i := range nodes {
		nodes[i] = fuzzNode(r, i)
	}
	return nodes
}

// fuzzMutate keeps, changes, drops or inserts nodes; children of a dropped node move to its nearest kept
// ancestor.
func fuzzMutate(r *byteReader, base []node) []node {
	var out []node
	at := make([]int, len(base)) // base index -> out index of it or of its nearest kept ancestor, -1 for none
	for i, n := range base {
		if n.parent >= 0 {
			n.parent = at[n.parent]
		}
		switch r.next() % 10 {
		case 0: // drop
			at[i] = n.parent
			continue
		case 1:
			n.text = diffFuzzWords[int(r.next())%len(diffFuzzWords)]
		case 2:
			n.bounds[3] += int(r.next() % 3)
		case 3:
			n.disabled = !n.disabled
		case 4: // insert a new node before this one
			out = append(out, fuzzNode(r, len(out)))
		}
		at[i] = len(out)
		out = append(out, n)
	}
	return out
}

// fixParents makes nodes[from:] children of the node at index root (the appended list's own root stays a
// root, its items point at it).
func fixParents(nodes []node, root int) {
	for i := root + 1; i < len(nodes); i++ {
		if nodes[i].parent >= 0 {
			nodes[i].parent += root
		}
	}
}

// TestDiffInvalidUTF8RoundTrips: a capture stores invalid UTF-8 as encoding/json writes it, so an agent's
// decoded copy re-encodes to the same bytes and reconstruction stays exact.
func TestDiffInvalidUTF8RoundTrips(t *testing.T) {
	s := NewStore("sess_01")
	nodes := bigScreen()
	nodes[1].text = "bad\xff\xfe byte"
	nodes[2].rid = "app:id/\xc3"
	o := obs("app\xff", "w")
	o.Warnings = []string{"w\xff"}
	base := mustCapture(t, s, o, screen(nodes))
	if string(mustJSON(t, agentCopy(t, base))) != string(mustJSON(t, base)) {
		t.Fatal("snapshot JSON is not a decode/encode fixed point")
	}
	nodes[5].text = "changed"
	next := mustCapture(t, s, o, screen(nodes))
	d := mustDiff(t, s, base.SnapshotID)
	if d.Reset {
		t.Fatal("unexpected reset")
	}
	wantExact(t, base, next, d)
}
