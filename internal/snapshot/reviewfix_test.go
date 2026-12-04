package snapshot

import (
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
)

// Regression tests for REVIEW-p1-snapshot-gpt.md (T16 review fixes).

// withHandles gives each element the native handle of the node it was rendered from, so a test can tell
// which native node a reference was dispatched to.
func withHandles(els []distiller.Element, handles []string) []distiller.Element {
	for i := range els {
		els[i].Handle = handles[i]
	}
	return els
}

// Finding 1: removing one of several indistinguishable siblings must never redirect a reference to a
// survivor. Every old ref either goes stale or resolves to the very node it named.
func TestDuplicateRemovalNeverRedirects(t *testing.T) {
	button := func(b driver.Bounds) node {
		return node{parent: 0, role: distiller.RoleButton, class: "Button", rid: "app:id/buy", text: "Buy", bounds: b}
	}
	list := node{parent: -1, role: distiller.RoleList, class: "List", bounds: driver.Bounds{0, 0, 1080, 2400}}
	same := func(int) driver.Bounds { return driver.Bounds{0, 0, 100, 100} }
	rows := func(i int) driver.Bounds { return driver.Bounds{0, 100 * i, 100, 100*i + 100} }
	for _, tc := range []struct {
		name   string
		bounds func(slot int) driver.Bounds
		reflow bool // survivors move up into the removed slots
	}{
		{"identical bounds", same, false},
		{"distinct bounds, survivors stay", rows, false},
		{"distinct bounds, survivors reflow", rows, true},
	} {
		for k := 2; k <= 4; k++ {
			for removed := 0; removed < k; removed++ {
				t.Run(tc.name+"/"+strconv.Itoa(k)+"-"+strconv.Itoa(removed), func(t *testing.T) {
					nodes, handles := []node{list}, []string{"list"}
					for i := 0; i < k; i++ {
						nodes, handles = append(nodes, button(tc.bounds(i))), append(handles, "node-"+strconv.Itoa(i))
					}
					s := NewStore("sess_01")
					old := mustCapture(t, s, obs("app", "Main"), withHandles(screen(nodes), handles))
					nodes2, handles2 := []node{list}, []string{"list"}
					slot := 0
					for i := 0; i < k; i++ {
						if i == removed {
							continue
						}
						b := tc.bounds(i)
						if tc.reflow {
							b = tc.bounds(slot)
						}
						nodes2, handles2 = append(nodes2, button(b)), append(handles2, "node-"+strconv.Itoa(i))
						slot++
					}
					fresh := mustCapture(t, s, obs("app", "Main"), withHandles(screen(nodes2), handles2))
					for i := 1; i < len(old.Elements); i++ {
						o := old.Elements[i]
						_, el, err := s.ResolveFresh(o.Ref, fresh)
						if err == nil && el.Handle != o.Handle {
							t.Fatalf("%s (%s) dispatched to %s", o.Ref, o.Handle, el.Handle)
						}
						if i-1 == removed {
							wantStale(t, err, "removed duplicate "+o.Ref)
						}
					}
				})
			}
		}
	}
}

// Finding 1, Preflight side: a ref whose evidence was ambiguous in its own snapshot is refused even when the
// fresh capture holds a single match.
func TestPreflightRejectsAmbiguousOriginal(t *testing.T) {
	nodes := []node{
		{parent: -1, role: distiller.RoleList, class: "List", bounds: driver.Bounds{0, 0, 1080, 2400}},
		{parent: 0, role: distiller.RoleButton, class: "Button", rid: "app:id/buy", text: "Buy", bounds: driver.Bounds{0, 0, 100, 100}},
		{parent: 0, role: distiller.RoleButton, class: "Button", rid: "app:id/buy", text: "Buy", bounds: driver.Bounds{0, 0, 100, 100}},
	}
	s := NewStore("sess_01")
	old := mustCapture(t, s, obs("app", "Main"), screen(nodes))
	fresh := mustCapture(t, s, obs("app", "Main"), screen(nodes[:2]))
	fresh.Elements[1].Key = old.Elements[1].Key // even a fresh element carrying the key is refused
	_, err := Preflight(old.Elements[1], old, fresh)
	wantStale(t, err, "ambiguous original")
	if !strings.Contains(err.Error(), "identical evidence in snapshot") {
		t.Fatalf("error %q does not name the original ambiguity", err)
	}
}

// Finding 2: a target that moved between distinguishable parents is stale, even when its own evidence and its
// lossy role/ID ancestry are unchanged.
func TestPreflightRejectsChangedParent(t *testing.T) {
	cards := func(under int) []node {
		return []node{
			{parent: -1, role: distiller.RoleContainer, class: "Root", bounds: driver.Bounds{0, 0, 100, 100}},
			{parent: 0, role: distiller.RoleContainer, class: "Card", name: "Account A", bounds: driver.Bounds{0, 0, 100, 100}},
			{parent: 0, role: distiller.RoleContainer, class: "Card", name: "Account B", bounds: driver.Bounds{0, 0, 100, 100}},
			{parent: under, role: distiller.RoleButton, class: "Button", rid: "app:id/delete", text: "Delete", bounds: driver.Bounds{0, 0, 100, 100}},
		}
	}
	s := NewStore("sess_01")
	old := mustCapture(t, s, obs("app", "Main"), screen(cards(1)))
	fresh := mustCapture(t, s, obs("app", "Main"), screen(cards(2)))
	if old.Elements[3].Key != fresh.Elements[3].Key || old.Elements[1].Key != fresh.Elements[1].Key ||
		old.Elements[2].Key != fresh.Elements[2].Key {
		t.Fatal("setup: the button and both cards should keep their keys")
	}
	if !slicesEqual(old.Elements[3].Identity.AncestorPath, fresh.Elements[3].Identity.AncestorPath) {
		t.Fatal("setup: the ancestry path should not tell the cards apart")
	}
	_, _, err := s.ResolveFresh(old.Elements[3].Ref, fresh)
	wantStale(t, err, "moved to another parent")
	if !strings.Contains(err.Error(), "parent changed") {
		t.Fatalf("error %q does not name the parent", err)
	}
	// Unchanged parent: still accepted.
	same := mustCapture(t, s, obs("app", "Main"), screen(cards(2)))
	if _, _, err := s.ResolveFresh(fresh.Elements[3].Ref, same); err != nil {
		t.Fatalf("unchanged parent: %v", err)
	}
}

// Finding 2, deeper: the grandparent changed while the parent kept its key.
func TestPreflightRejectsChangedAncestor(t *testing.T) {
	tree := func(under int) []node {
		return []node{
			{parent: -1, role: distiller.RoleContainer, class: "Root", bounds: driver.Bounds{0, 0, 100, 100}},
			{parent: 0, role: distiller.RoleContainer, class: "Card", name: "Account A", bounds: driver.Bounds{0, 0, 100, 100}},
			{parent: 0, role: distiller.RoleContainer, class: "Card", name: "Account B", bounds: driver.Bounds{0, 0, 100, 100}},
			{parent: under, role: distiller.RoleContainer, class: "Row", rid: "app:id/row", bounds: driver.Bounds{0, 0, 100, 100}},
			{parent: 3, role: distiller.RoleButton, class: "Button", rid: "app:id/delete", text: "Delete", bounds: driver.Bounds{0, 0, 100, 100}},
		}
	}
	s := NewStore("sess_01")
	old := mustCapture(t, s, obs("app", "Main"), screen(tree(1)))
	fresh := mustCapture(t, s, obs("app", "Main"), screen(tree(2)))
	if old.Elements[3].Key != fresh.Elements[3].Key || old.Elements[4].ParentKey != fresh.Elements[4].ParentKey {
		t.Fatal("setup: the row should keep its key")
	}
	_, err := Preflight(old.Elements[4], old, fresh)
	wantStale(t, err, "grandparent changed")
	if !strings.Contains(err.Error(), "parent changed") {
		t.Fatalf("error %q does not name the ancestor", err)
	}
}

func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Finding 3: capturing a deep chain allocates linearly in its depth, not quadratically.
func TestDeepTreeCaptureLinear(t *testing.T) {
	chain := func(n int) []distiller.Element {
		els := make([]distiller.Element, n)
		for i := range els {
			els[i] = distiller.Element{Role: distiller.RoleContainer, Name: "node", ParentIndex: i - 1,
				Bounds: driver.Bounds{0, 0, 10, 10}, Enabled: true, Visible: true}
		}
		return els
	}
	bytesFor := func(n int) uint64 {
		s := NewStore("sess_01")
		mustCapture(t, s, obs("app", "Main"), chain(n))
		els := chain(n)
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		mustCapture(t, s, obs("app", "Main"), els) // with lineage: both captures' signatures
		runtime.ReadMemStats(&after)
		return after.TotalAlloc - before.TotalAlloc
	}
	small, large := bytesFor(500), bytesFor(2000)
	perNode := large / 2000
	t.Logf("500 nodes: %d bytes, 2000 nodes: %d bytes (%d per node)", small, large, perNode)
	if large > 6*small {
		t.Fatalf("4x the depth allocated %.1fx the bytes: want linear growth", float64(large)/float64(small))
	}
	if perNode > 8<<10 {
		t.Fatalf("%d bytes per node at depth 2000: want a small constant", perNode)
	}
}
