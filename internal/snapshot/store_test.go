package snapshot

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

var keyRE = regexp.MustCompile(`^k_[0-9a-f]{8}$`)

func TestCaptureAssignsIDsRefsKeysAndParents(t *testing.T) {
	s := NewStore("sess_01")
	snap := mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
	if snap.SnapshotID != "snap_0001" || snap.Sequence != 1 || snap.SessionID != "sess_01" || snap.SchemaVersion != 1 {
		t.Fatalf("metadata = %+v %s", snap.Metadata, snap.SnapshotID)
	}
	if !snap.Complete || snap.NextCursor != nil {
		t.Fatalf("complete=%v nextCursor=%v", snap.Complete, snap.NextCursor)
	}
	seen := map[string]bool{}
	for i, e := range snap.Elements {
		if want := fmt.Sprintf("snap_0001:%d", i+1); e.Ref != want {
			t.Errorf("ref[%d] = %q, want %q", i, e.Ref, want)
		}
		if !keyRE.MatchString(e.Key) || seen[e.Key] {
			t.Errorf("key[%d] = %q (dup=%v)", i, e.Key, seen[e.Key])
		}
		seen[e.Key] = true
		switch {
		case e.ParentIndex < 0 && e.ParentKey != "":
			t.Errorf("root %d has parentKey %q", i, e.ParentKey)
		case e.ParentIndex >= 0 && e.ParentKey != snap.Elements[e.ParentIndex].Key:
			t.Errorf("parentKey[%d] = %q, want %q", i, e.ParentKey, snap.Elements[e.ParentIndex].Key)
		}
	}
	snap2 := mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
	if snap2.SnapshotID != "snap_0002" || snap2.Elements[0].Ref != "snap_0002:1" {
		t.Fatalf("second capture id %s ref %s", snap2.SnapshotID, snap2.Elements[0].Ref)
	}
}

func TestCaptureDoesNotModifyInputAndReturnsCopies(t *testing.T) {
	s := NewStore("sess_01")
	els := screen(loginScreen())
	snap := mustCapture(t, s, obs("app", "Main"), els)
	if els[0].Ref != "" || els[0].Key != "" {
		t.Fatalf("input modified: %q %q", els[0].Ref, els[0].Key)
	}
	snap.Elements[1].Bounds = driver.Bounds{1, 1, 2, 2}
	snap.Elements[1].Actions[0] = "fill"
	cur, _ := s.Current()
	if cur.Elements[1].Bounds == (driver.Bounds{1, 1, 2, 2}) || cur.Elements[1].Actions[0] != "tap" {
		t.Fatal("caller mutation reached the store")
	}
}

func TestSnapshotJSONShape(t *testing.T) {
	s := NewStore("sess_01")
	snap := mustCapture(t, s, obs("dev.pinsay.fahis.demo", "Main"), screen(loginScreen()[:1]))
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	var got []string
	for k := range m {
		got = append(got, k)
	}
	sort.Strings(got)
	want := []string{"appId", "capturedAt", "complete", "context", "elements", "layoutDirection", "locale",
		"nextCursor", "platform", "schemaVersion", "sequence", "sessionId", "snapshotId", "viewport", "warnings"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("keys = %v\nwant %v", got, want)
	}
	if string(m["nextCursor"]) != "null" || string(m["warnings"]) != "[]" || string(m["capturedAt"]) != `"2026-12-03T10:00:00Z"` {
		t.Fatalf("nextCursor=%s warnings=%s capturedAt=%s", m["nextCursor"], m["warnings"], m["capturedAt"])
	}
	if string(m["layoutDirection"]) != `"rtl"` || string(m["platform"]) != `"android"` {
		t.Fatalf("layoutDirection=%s platform=%s", m["layoutDirection"], m["platform"])
	}
	o := obs("app", "Main")
	o.LayoutDirection = ""
	snap = mustCapture(t, s, o, nil)
	raw, _ = json.Marshal(snap)
	_ = json.Unmarshal(raw, &m)
	if string(m["layoutDirection"]) != `"unknown"` || string(m["elements"]) != "[]" {
		t.Fatalf("layoutDirection=%s elements=%s", m["layoutDirection"], m["elements"])
	}
}

func TestSequenceAndCaptureTimeMonotonic(t *testing.T) {
	s := NewStore("sess_01")
	base := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	var prev *Snapshot
	for i, at := range []time.Time{base, base.Add(-time.Hour), base.Add(time.Second), {}, base} {
		o := obs("app", "Main")
		o.CapturedAt = at
		snap := mustCapture(t, s, o, nil)
		if snap.Sequence != i+1 {
			t.Fatalf("sequence %d, want %d", snap.Sequence, i+1)
		}
		if prev != nil && snap.CapturedAt.Before(prev.CapturedAt) {
			t.Fatalf("capture %d at %v before %v", i+1, snap.CapturedAt, prev.CapturedAt)
		}
		if snap.CapturedAt.Location() != time.UTC {
			t.Fatalf("capturedAt not UTC: %v", snap.CapturedAt)
		}
		prev = snap
	}
}

func TestCaptureRejectsInvalidObservations(t *testing.T) {
	s := NewStore("sess_01")
	bad := func(name string, o *driver.RawObservation, els []distiller.Element) {
		if _, err := s.Capture(o, els); errcode.CodeOf(err) != errcode.DriverError {
			t.Errorf("%s: err = %v, want DRIVER_ERROR", name, err)
		}
	}
	bad("nil", nil, nil)
	o := obs("app", "Main")
	o.Platform = "x"
	bad("platform", o, nil)
	o = obs("app", "Main")
	o.Context = "hybrid"
	bad("context", o, nil)
	els := screen(loginScreen())
	els[2].ParentIndex = 2
	bad("self parent", obs("app", "Main"), els)
	els = screen(loginScreen())
	els[0].ParentIndex = 0 // zero value: must be -1 for a root
	bad("root parent 0", obs("app", "Main"), els)
	els = screen(loginScreen())
	els[1].Role = "slider"
	bad("role", obs("app", "Main"), els)
	if _, ok := s.Current(); ok {
		t.Fatal("a rejected capture was stored")
	}
}

func TestRefsOfInvalidatedSnapshotFail(t *testing.T) {
	s := NewStore("sess_01")
	snap := mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
	if _, el, err := s.Resolve("snap_0001:7"); err != nil || el.Ref != "snap_0001:7" || el.Key != snap.Elements[6].Key {
		t.Fatalf("Resolve before invalidation: %v %+v", err, el)
	}
	s.Invalidate("tap snap_0001:7 (uncertain outcome)")
	for i := range snap.Elements {
		_, _, err := s.Resolve(snap.Elements[i].Ref)
		wantStale(t, err, "invalidated "+snap.Elements[i].Ref)
	}
	if _, ok := s.Get("snap_0001"); !ok {
		t.Fatal("invalidated snapshot must stay readable as an artifact")
	}
	// A new capture mints new refs; the old ones stay stale even though the screen did not change.
	snap2 := mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
	_, _, err := s.Resolve("snap_0001:7")
	wantStale(t, err, "old ref after recapture")
	if _, _, err := s.Resolve(snap2.Elements[6].Ref); err != nil {
		t.Fatalf("new ref: %v", err)
	}
}

func TestRefsOfNonCurrentSnapshotFail(t *testing.T) {
	s := NewStore("sess_01")
	mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
	mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
	_, _, err := s.Resolve("snap_0001:1")
	wantStale(t, err, "non-current")
	if _, _, err := s.Resolve("snap_0002:1"); err != nil {
		t.Fatalf("current: %v", err)
	}
}

func TestContextChangesInvalidate(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(o *driver.RawObservation)
	}{
		{"window", func(o *driver.RawObservation) { o.Window = "Settings" }},
		{"app", func(o *driver.RawObservation) { o.AppID = "other.app" }},
		{"context", func(o *driver.RawObservation) { o.Context = driver.ContextWeb }},
		{"platform", func(o *driver.RawObservation) { o.Platform = driver.AndroidTV }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := NewStore("sess_01")
			first := mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
			o := obs("app", "Main")
			tc.change(o)
			fresh := mustCapture(t, s, o, screen(loginScreen()))
			// Even the identical screen in another context gets new keys and no lineage.
			for i := range fresh.Elements {
				for j := range first.Elements {
					if fresh.Elements[i].Key == first.Elements[j].Key {
						t.Fatalf("key %s carried across a %s change", fresh.Elements[i].Key, tc.name)
					}
				}
			}
			_, _, err := s.ResolveFresh("snap_0001:7", fresh)
			wantStale(t, err, "ResolveFresh across "+tc.name)
			_, err = Preflight(first.Elements[6], first, fresh)
			wantStale(t, err, "Preflight across "+tc.name)
			// Coming back does not revive the old refs either.
			back := mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
			_, _, err = s.ResolveFresh("snap_0001:7", back)
			wantStale(t, err, "ResolveFresh after coming back")
			_, _, err = s.ResolveFresh("snap_0002:7", back)
			wantStale(t, err, "ResolveFresh of the other context's ref")
		})
	}
}

func TestMalformedAndUnknownRefs(t *testing.T) {
	s := NewStore("sess_01")
	_, _, err := s.Resolve("snap_0001:1")
	wantStale(t, err, "empty store")
	mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
	for _, ref := range []string{"", "snap_0001", "snap_0001:", "snap_0001:0", "snap_0001:8", "snap_0001:-1",
		"snap_1:1", "snap_00001:1", "snap_0001:01", "snap_0001:+1", "snap_0001:1:1", "snap_0002:1", "snap_0000:1",
		"SNAP_0001:1", "snap_0001: 1", "k_00000000", "snap_0001:99999999999999999999999"} {
		_, _, err := s.Resolve(ref)
		wantStale(t, err, fmt.Sprintf("ref %q", ref))
	}
}

func TestEvictionAfterRetainedCaptures(t *testing.T) {
	s := NewStore("sess_01")
	first := mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
	for i := 0; i < Retained; i++ {
		mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
	}
	if _, ok := s.Get("snap_0001"); ok {
		t.Fatal("snap_0001 still retained after 33 captures")
	}
	if _, ok := s.Get("snap_0002"); !ok {
		t.Fatal("snap_0002 should be retained (32 latest)")
	}
	_, _, err := s.Resolve(first.Elements[0].Ref)
	wantStale(t, err, "evicted")
	cur, _ := s.Current()
	_, _, err = s.ResolveFresh(first.Elements[0].Ref, cur)
	wantStale(t, err, "evicted via ResolveFresh")
	// Keys stay stable across the whole lineage even after eviction, except duplicate-group members, which
	// are new on every capture (review fixes 2).
	if !reflect.DeepEqual(identityKeys(first), identityKeys(cur)) {
		t.Fatalf("keys changed over an unchanged lineage: %v vs %v", identityKeys(first), identityKeys(cur))
	}
}

func TestResolveFreshFlow(t *testing.T) {
	s := NewStore("sess_01")
	agentView := mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
	// The action path: lock, capture fresh, then resolve the agent's ref against it.
	fresh := mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
	old, el, err := s.ResolveFresh(agentView.Elements[6].Ref, fresh)
	if err != nil {
		t.Fatalf("ResolveFresh: %v", err)
	}
	if old.SnapshotID != "snap_0001" || el.Ref != "snap_0002:7" || el.Bounds != (driver.Bounds{80, 1400, 1000, 1520}) {
		t.Fatalf("old=%s el=%+v", old.SnapshotID, el)
	}
	// A ref several captures back stays valid while nothing mutated and the context did not change (SPEC §10.4:
	// initial-snapshot refs after preconditions or a leading wait/assert); preflight still runs on fresh.
	fresh2 := mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
	if _, el, err := s.ResolveFresh(agentView.Elements[6].Ref, fresh2); err != nil || el.Ref != "snap_0003:7" {
		t.Fatalf("two captures back: el=%+v err=%v", el, err)
	}
	mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
	fresh2b := mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
	if _, _, err := s.ResolveFresh(agentView.Elements[6].Ref, fresh2b); err != nil {
		t.Fatalf("four captures back: %v", err)
	}
	fresh2 = fresh2b
	// An outdated "fresh" is refused.
	_, _, err = s.ResolveFresh(fresh2.Elements[6].Ref, fresh)
	wantStale(t, err, "fresh not current")
	_, _, err = s.ResolveFresh(fresh2.Elements[6].Ref, nil)
	wantStale(t, err, "nil fresh")
	// After dispatch, the mutation invalidates; the next fresh capture cannot revive the ref.
	s.Invalidate("")
	fresh3 := mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
	_, _, err = s.ResolveFresh(fresh2.Elements[6].Ref, fresh3)
	wantStale(t, err, "after mutation")
	// A fresh capture that itself was invalidated is refused.
	s.Invalidate("")
	_, _, err = s.ResolveFresh(fresh3.Elements[6].Ref, fresh3)
	wantStale(t, err, "invalidated fresh")
	// Drift found by preflight is reported through ResolveFresh.
	nodes := loginScreen()
	nodes[6].bounds = driver.Bounds{80, 1401, 1000, 1521}
	cur := mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
	moved := mustCapture(t, s, obs("app", "Main"), screen(nodes))
	_, _, err = s.ResolveFresh(cur.Elements[6].Ref, moved)
	wantStale(t, err, "moved")
}

func TestConcurrentReadsDuringCaptures(t *testing.T) {
	s := NewStore("sess_01")
	mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for r := 0; r < 4; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				if cur, ok := s.Current(); ok {
					_, _ = s.Get(cur.SnapshotID)
					_, _, _ = s.Resolve(cur.Elements[0].Ref)
					_, _, _ = s.ResolveFresh(cur.Elements[0].Ref, cur)
					_, _ = json.Marshal(cur)
				}
			}
		}()
	}
	for i := 0; i < 100; i++ {
		mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
		if i%10 == 0 {
			s.Invalidate("")
		}
	}
	close(stop)
	wg.Wait()
}

func TestCurrentValid(t *testing.T) {
	s := NewStore("sess_01")
	if _, ok := s.CurrentValid(); ok {
		t.Fatal("empty store reports a valid current snapshot")
	}
	snap := mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
	if cur, ok := s.CurrentValid(); !ok || cur.SnapshotID != snap.SnapshotID {
		t.Fatalf("CurrentValid = %v %v", cur, ok)
	}
	s.Invalidate("tap")
	if cur, ok := s.CurrentValid(); ok || cur == nil || cur.SnapshotID != snap.SnapshotID {
		t.Fatalf("after Invalidate: %v %v", cur, ok)
	}
	snap2 := mustCapture(t, s, obs("app", "Main"), screen(loginScreen()))
	if cur, ok := s.CurrentValid(); !ok || cur.SnapshotID != snap2.SnapshotID {
		t.Fatalf("after recapture: %v %v", cur, ok)
	}
}
