package action

import (
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

// path is a raw-tree position: pairs of (child index, drawing order) from the root down.
type path [][2]int

// coverEl builds an element at raw-tree position pp; kind is "tap", "long" or "" (neither). parent is only the
// kept-ancestor index (it plays no part in the cover check).
func coverEl(id string, b driver.Bounds, parent int, pp path, kind string) distiller.Element {
	el := makeButton(id, "", "h-"+id, b)
	el.ParentIndex = parent
	el.TreePath, el.DrawingPath = []int{}, []int{}
	for _, st := range pp {
		el.TreePath = append(el.TreePath, st[0])
		el.DrawingPath = append(el.DrawingPath, st[1])
	}
	switch kind {
	case "tap":
	case "long":
		el.Actions = []string{"long_press"}
	default:
		el.Actions = []string{}
	}
	return el
}

func captureCover(t *testing.T, plat driver.Platform, els ...distiller.Element) (*snapshot.Store, *snapshot.Snapshot) {
	t.Helper()
	obs := testObs("en-US", "ltr")
	obs.Platform = plat
	store := snapshot.NewStore("sess_1")
	snap, err := store.Capture(obs, els)
	if err != nil {
		t.Fatal(err)
	}
	return store, snap
}

var coverB = driver.Bounds{100, 200, 300, 280}

func TestCoveredBy(t *testing.T) {
	root := coverEl("root", driver.Bounds{0, 0, 1000, 2000}, -1, path{}, "")
	full := driver.Bounds{0, 0, 1000, 2000}
	pt := [2]int{200, 240}
	// el places a child of the root: raw child index ci, drawing order ord.
	el := func(id string, b driver.Bounds, ci, ord int, kind string) distiller.Element {
		return coverEl(id, b, 0, path{{ci, ord}}, kind)
	}
	cases := []struct {
		name string
		plat driver.Platform
		els  []distiller.Element
		idx  int
		want int
	}{
		{"later sibling, higher order", driver.Android, []distiller.Element{root, el("t", coverB, 0, 1, "tap"), el("c", coverB, 1, 2, "tap")}, 1, 2},
		{"android tv", driver.AndroidTV, []distiller.Element{root, el("t", coverB, 0, 1, "tap"), el("c", coverB, 1, 2, "tap")}, 1, 2},
		{"a: earlier full-screen overlay with higher order", driver.Android, []distiller.Element{root, el("overlay", full, 0, 5, "tap"), el("t", coverB, 1, 1, "tap")}, 2, 1},
		{"b: earlier elevated sibling covers, later lower does not", driver.Android, []distiller.Element{root, el("elevated", coverB, 0, 9, "tap"), el("t", coverB, 1, 2, "tap"), el("low", coverB, 2, 1, "tap")}, 2, 1},
		{"b: exposed target with the higher order is not refused", driver.Android, []distiller.Element{root, el("t", coverB, 0, 9, "tap"), el("later", coverB, 1, 2, "tap")}, 1, -1},
		{"b: topmost of two covers", driver.Android, []distiller.Element{root, el("t", coverB, 0, 1, "tap"), el("c1", coverB, 1, 3, "tap"), el("c2", coverB, 2, 7, "tap"), el("c3", coverB, 3, 4, "tap")}, 1, 3},
		{"topmost across depths", driver.Android, []distiller.Element{
			coverEl("t", coverB, -1, path{{0, 1}, {0, 1}}, "tap"), coverEl("inner", coverB, -1, path{{0, 1}, {1, 100}}, "tap"), coverEl("outer", coverB, -1, path{{1, 2}}, "tap")}, 0, 2},
		{"c: long-press-only cover", driver.Android, []distiller.Element{root, el("t", coverB, 0, 1, "tap"), el("c", coverB, 1, 2, "long")}, 1, 2},
		{"neither capability never covers", driver.Android, []distiller.Element{root, el("t", coverB, 0, 1, "tap"), el("c", coverB, 1, 2, "")}, 1, -1},
		{"d: cover order unknown", driver.Android, []distiller.Element{root, el("t", coverB, 0, 1, "tap"), el("c", coverB, 1, 0, "tap")}, 1, -1},
		{"d: target order unknown", driver.Android, []distiller.Element{root, el("t", coverB, 0, 0, "tap"), el("c", coverB, 1, 2, "tap")}, 1, -1},
		{"d: equal order", driver.Android, []distiller.Element{root, el("t", coverB, 0, 2, "tap"), el("c", coverB, 1, 2, "tap")}, 1, -1},
		{"d: nil paths", driver.Android, []distiller.Element{root, func() distiller.Element {
			e := el("t", coverB, 0, 1, "tap")
			e.TreePath, e.DrawingPath = nil, nil
			return e
		}(), el("c", coverB, 1, 2, "tap")}, 1, -1},
		{"e: clickable descendant of the target", driver.Android, []distiller.Element{root, el("t", coverB, 0, 1, "tap"), coverEl("child", coverB, 1, path{{0, 1}, {0, 9}}, "tap")}, 1, -1},
		{"e: clickable ancestor of the target", driver.Android, []distiller.Element{coverEl("anc", full, -1, path{{0, 1}}, "tap"), coverEl("t", coverB, 0, path{{0, 1}, {0, 1}}, "tap")}, 1, -1},
		{"nested: split below the common ancestor", driver.Android, []distiller.Element{
			root, coverEl("t", coverB, 0, path{{0, 1}, {0, 1}}, "tap"), coverEl("c", coverB, 0, path{{1, 2}, {0, 1}}, "tap")}, 1, 2},
		{"nested: lower branch is not above", driver.Android, []distiller.Element{
			root, coverEl("t", coverB, 0, path{{0, 2}, {0, 1}}, "tap"), coverEl("c", coverB, 0, path{{1, 1}, {0, 9}}, "tap")}, 1, -1},
		{"pruned: kept parents are -1 (container pruned)", driver.Android, []distiller.Element{
			coverEl("t", coverB, -1, path{{0, 1}, {0, 1}}, "tap"), coverEl("c", coverB, -1, path{{0, 1}, {1, 2}}, "tap")}, 0, 1},
		{"cover does not contain the point", driver.Android, []distiller.Element{root, el("t", coverB, 0, 1, "tap"), el("c", driver.Bounds{100, 200, 150, 280}, 1, 2, "tap")}, 1, -1},
		{"ios", driver.IOS, []distiller.Element{root, el("t", coverB, 0, 1, "tap"), el("c", coverB, 1, 2, "tap")}, 1, -1},
	}
	for _, c := range cases {
		_, snap := captureCover(t, c.plat, c.els...)
		if got := CoveredBy(snap, c.idx, pt); got != c.want {
			t.Errorf("%s: CoveredBy = %d, want %d", c.name, got, c.want)
		}
	}
	_, snap := captureCover(t, driver.Android, root, el("t", coverB, 0, 1, "tap"), el("c", coverB, 1, 2, "tap"))
	snap.Trusted = false
	if got := CoveredBy(snap, 1, pt); got != -1 {
		t.Errorf("untrusted: CoveredBy = %d, want -1", got)
	}
}

func TestResolveCoveredTapRefused(t *testing.T) {
	for _, kind := range []string{"tap", "long"} {
		for _, op := range []string{OpTap, OpLongPress} {
			root := coverEl("root", driver.Bounds{0, 0, 1000, 2000}, -1, path{}, "")
			store, snap := captureCover(t, driver.Android, root,
				coverEl("covered", coverB, 0, path{{0, 1}}, "tap"), coverEl("cover", coverB, 0, path{{1, 2}}, kind))
			a := Action{Op: op, Target: refTarget(snap.Elements[1].Ref)}
			_, err := Resolve(a, snap, store, snap, appPolicy)
			if errcode.CodeOf(err) != errcode.PreconditionFailed || !isNotStarted(err) ||
				!strings.Contains(err.Error(), `accessibilityId="cover"`) || !strings.Contains(err.Error(), "nothing was dispatched") {
				t.Fatalf("%s/%s: err = %v", kind, op, err)
			}
		}
	}
}

func isNotStarted(err error) bool {
	e, ok := errcode.As(err)
	return ok && e.Outcome == errcode.NotStarted
}
