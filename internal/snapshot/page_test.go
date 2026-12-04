package snapshot

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// listScreen is a container with n list items; each item's text has textLen bytes.
func listScreen(n, textLen int) []node {
	nodes := []node{{parent: -1, role: distiller.RoleList, class: "android.widget.ListView", rid: "app:id/list", bounds: driver.Bounds{0, 0, 1080, 2400}}}
	for i := range n {
		t := "item " + strconv.Itoa(i)
		if textLen > len(t) {
			t += strings.Repeat("x", textLen-len(t))
		}
		nodes = append(nodes, node{parent: 0, role: distiller.RoleListItem, class: "android.widget.TextView",
			text: t, bounds: driver.Bounds{0, i * 10, 1080, i*10 + 10}})
	}
	return nodes
}

func mustJSON(t testing.TB, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return b
}

func wantCode(t testing.TB, err error, code errcode.Code, what string) {
	t.Helper()
	var e *errcode.Error
	if err == nil || !errors.As(err, &e) || e.Code != code {
		t.Fatalf("%s: got %v, want %s", what, err, code)
	}
}

// allPages follows the cursor chain from the first page of id and checks every page's invariants.
func allPages(t testing.TB, s *Store, id string, maxElements int) []*Snapshot {
	t.Helper()
	var pages []*Snapshot
	cursor := ""
	for {
		p, err := s.Page(id, cursor, maxElements)
		if err != nil {
			t.Fatalf("Page(%q, %q): %v", id, cursor, err)
		}
		if b := mustJSON(t, p); len(b) > MaxPageBytes {
			t.Fatalf("page %d is %d bytes, over %d", len(pages)+1, len(b), MaxPageBytes)
		}
		lim := maxElements
		if lim == 0 {
			lim = MaxPageElements
		}
		if len(p.Elements) == 0 || len(p.Elements) > lim {
			t.Fatalf("page %d has %d elements (limit %d)", len(pages)+1, len(p.Elements), lim)
		}
		if p.Complete && p.NextCursor != nil {
			t.Fatalf("complete page with a nextCursor")
		}
		pages = append(pages, p)
		if p.NextCursor == nil {
			return pages
		}
		cursor = *p.NextCursor
		if len(pages) > 1000 {
			t.Fatal("cursor chain does not end")
		}
	}
}

func TestPageSmallSnapshotIsWholeAndComplete(t *testing.T) {
	s := NewStore("sess_01")
	snap := mustCapture(t, s, obs("app", "w"), screen(loginScreen()))
	for _, id := range []string{"", snap.SnapshotID} {
		p, err := s.Page(id, "", 0)
		if err != nil {
			t.Fatal(err)
		}
		if !p.Complete || p.NextCursor != nil {
			t.Fatalf("small snapshot page: complete=%v nextCursor=%v", p.Complete, p.NextCursor)
		}
		if got, want := mustJSON(t, p), mustJSON(t, snap); string(got) != string(want) {
			t.Fatalf("whole page differs from the capture:\n%s\n%s", got, want)
		}
	}
}

func TestPageElementLimitAndCursorChain(t *testing.T) {
	s := NewStore("sess_01")
	snap := mustCapture(t, s, obs("app", "w"), screen(listScreen(449, 4))) // 450 elements
	pages := allPages(t, s, snap.SnapshotID, 0)
	if len(pages) != 3 || len(pages[0].Elements) != 200 || len(pages[1].Elements) != 200 || len(pages[2].Elements) != 50 {
		t.Fatalf("pages: got %d", len(pages))
	}
	var got []distiller.Element
	for i, p := range pages {
		if p.Complete {
			t.Fatalf("page %d of a paged capture is complete", i+1)
		}
		if p.SnapshotID != snap.SnapshotID || p.Sequence != snap.Sequence {
			t.Fatalf("page %d names %s", i+1, p.SnapshotID)
		}
		got = append(got, p.Elements...)
	}
	if string(mustJSON(t, got)) != string(mustJSON(t, snap.Elements)) {
		t.Fatal("pages do not concatenate to the capture's elements (refs keep their capture indices)")
	}
	if pages[1].Elements[0].Ref != Ref(snap.SnapshotID, 201) {
		t.Fatalf("second page starts at %s", pages[1].Elements[0].Ref)
	}

	small := allPages(t, s, "", 7)
	if len(small) != 65 || len(small[64].Elements) != 2 {
		t.Fatalf("maxElements 7: %d pages", len(small))
	}
	// The page size may change along the chain.
	p1, _ := s.Page("", "", 7)
	p2, err := s.Page(snap.SnapshotID, *p1.NextCursor, 200)
	if err != nil || len(p2.Elements) != 200 || p2.Elements[0].Ref != Ref(snap.SnapshotID, 8) {
		t.Fatalf("resize along the chain: %v", err)
	}
}

func TestPageByteLimit(t *testing.T) {
	s := NewStore("sess_01")
	snap := mustCapture(t, s, obs("app", "w"), screen(listScreen(150, 1000)))
	if len(mustJSON(t, snap)) <= MaxPageBytes {
		t.Fatal("fixture must exceed one page")
	}
	pages := allPages(t, s, snap.SnapshotID, 0)
	if len(pages) < 3 {
		t.Fatalf("got %d pages", len(pages))
	}
	n := 0
	for i, p := range pages {
		n += len(p.Elements)
		if i < len(pages)-1 { // a page is as full as it can be: the next element would not fit
			fuller := *p
			fuller.Elements = append(append([]distiller.Element{}, p.Elements...), snap.Elements[n])
			if len(mustJSON(t, &fuller)) <= MaxPageBytes {
				t.Fatalf("page %d stopped early at %d elements", i+1, len(p.Elements))
			}
		}
	}
	if n != len(snap.Elements) {
		t.Fatalf("pages hold %d of %d elements", n, len(snap.Elements))
	}
}

func TestPageElementTooLargeIsResourceLimit(t *testing.T) {
	s := NewStore("sess_01")
	nodes := loginScreen()
	nodes[2].rid = "app:id/" + strings.Repeat("r", MaxPageBytes)
	mustCapture(t, s, obs("app", "w"), screen(nodes))
	first, err := s.Page("", "", 0) // elements 1 and 2 fit; element 3 cannot fit any page
	if err != nil || len(first.Elements) != 2 || first.NextCursor == nil {
		t.Fatalf("first page: %v", err)
	}
	_, err = s.Page("", *first.NextCursor, 0)
	wantCode(t, err, errcode.ResourceLimit, "oversized element")
	_, err = s.Diff("snap_0001")
	if err != nil {
		t.Fatalf("Diff resets with the first page: %v", err)
	}
	nodes[2].rid = ""
	nodes[0].rid = "app:id/" + strings.Repeat("r", MaxPageBytes)
	mustCapture(t, s, obs("app", "w"), screen(nodes))
	_, err = s.Page("", "", 0)
	wantCode(t, err, errcode.ResourceLimit, "oversized first element")
	_, err = s.Diff("snap_0001")
	wantCode(t, err, errcode.ResourceLimit, "Diff of an unpageable capture")
}

func TestPageInvalidInputs(t *testing.T) {
	s := NewStore("sess_01")
	_, err := s.Page("", "", 0)
	wantCode(t, err, errcode.PreconditionFailed, "empty store")

	snap := mustCapture(t, s, obs("app", "w"), screen(listScreen(300, 4)))
	for _, n := range []int{-1, 201} {
		_, err := s.Page("", "", n)
		wantCode(t, err, errcode.InvalidInput, "maxElements "+strconv.Itoa(n))
	}
	_, err = s.Page("snap_9999", "", 0)
	wantCode(t, err, errcode.StaleReference, "unknown snapshot")

	p, err := s.Page("", "", 0)
	if err != nil || p.NextCursor == nil {
		t.Fatalf("first page: %v", err)
	}
	c := *p.NextCursor
	if !strings.HasPrefix(c, "c1_") || len(c) != cursorLen {
		t.Fatalf("cursor %q", c)
	}
	forged := []string{
		"garbage", c[:len(c)-1], c + "A", "c1_" + strings.Repeat("A", len(c)-3),
		c[:10] + string(c[10]^1) + c[11:], c[:len(c)-2] + string(c[len(c)-2]^1) + c[len(c)-1:],
	}
	for _, f := range forged {
		_, err := s.Page("", f, 0)
		wantCode(t, err, errcode.InvalidInput, "forged cursor "+f)
	}
	// Same session id, another store (another process or a restarted session): the key differs.
	other := NewStore("sess_01")
	mustCapture(t, other, obs("app", "w"), screen(listScreen(300, 4)))
	_, err = other.Page("", c, 0)
	wantCode(t, err, errcode.InvalidInput, "cursor of another store")
	// Cursor and a different snapshot id.
	mustCapture(t, s, obs("app", "w"), screen(listScreen(300, 4)))
	_, err = s.Page("snap_0002", c, 0)
	wantCode(t, err, errcode.InvalidInput, "cursor with another snapshot id")
	if _, err := s.Page(snap.SnapshotID, c, 0); err != nil {
		t.Fatalf("cursor with its own snapshot id: %v", err)
	}
}

func TestPageReadsImmutableCaptureAndCursorExpiresWithIt(t *testing.T) {
	s := NewStore("sess_01")
	snap := mustCapture(t, s, obs("app", "w"), screen(listScreen(300, 4)))
	p1, _ := s.Page("", "", 0)
	want, err := s.Page("", *p1.NextCursor, 0)
	if err != nil {
		t.Fatal(err)
	}
	s.Invalidate("tap")
	mustCapture(t, s, obs("app", "w"), screen(listScreen(10, 4)))
	got, err := s.Page("", *p1.NextCursor, 0)
	if err != nil {
		t.Fatalf("cursor after invalidation and a newer capture: %v", err)
	}
	if string(mustJSON(t, got)) != string(mustJSON(t, want)) {
		t.Fatal("paging an older capture changed its content")
	}
	for range Retained {
		mustCapture(t, s, obs("app", "w"), screen(listScreen(10, 4)))
	}
	_, err = s.Page("", *p1.NextCursor, 0)
	wantCode(t, err, errcode.StaleReference, "cursor of an evicted snapshot")
	_, err = s.Page(snap.SnapshotID, "", 0)
	wantCode(t, err, errcode.StaleReference, "evicted snapshot")
}
