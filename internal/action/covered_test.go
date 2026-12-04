package action

import (
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

func coverEl(id string, b driver.Bounds, parent int, clickable bool) distiller.Element {
	el := makeButton(id, "", "h-"+id, b)
	el.ParentIndex = parent
	if !clickable {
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
	root := coverEl("root", driver.Bounds{0, 0, 1000, 2000}, -1, false)
	target := coverEl("covered", coverB, 0, true)
	pt := [2]int{200, 240}
	cases := []struct {
		name string
		plat driver.Platform
		els  []distiller.Element
		want int
	}{
		{"later clickable sibling, same bounds", driver.Android, []distiller.Element{root, target, coverEl("cover", coverB, 0, true)}, 2},
		{"topmost of two covers", driver.AndroidTV, []distiller.Element{root, target, coverEl("c1", coverB, 0, true), coverEl("c2", coverB, 0, true)}, 3},
		{"cover not clickable", driver.Android, []distiller.Element{root, target, coverEl("cover", coverB, 0, false)}, -1},
		{"clickable descendant of the target", driver.Android, []distiller.Element{root, target, coverEl("child", coverB, 1, true)}, -1},
		{"cover earlier in order", driver.Android, []distiller.Element{root, coverEl("cover", coverB, 0, true), target}, -1},
		{"cover does not contain the point", driver.Android, []distiller.Element{root, target, coverEl("cover", driver.Bounds{100, 200, 150, 280}, 0, true)}, -1},
		{"ios", driver.IOS, []distiller.Element{root, target, coverEl("cover", coverB, 0, true)}, -1},
	}
	for _, c := range cases {
		_, snap := captureCover(t, c.plat, c.els...)
		idx := 1
		if c.name == "cover earlier in order" {
			idx = 2
		}
		if got := CoveredBy(snap, idx, pt); got != c.want {
			t.Errorf("%s: CoveredBy = %d, want %d", c.name, got, c.want)
		}
	}
	_, snap := captureCover(t, driver.Android, root, target, coverEl("cover", coverB, 0, true))
	snap.Trusted = false
	if got := CoveredBy(snap, 1, pt); got != -1 {
		t.Errorf("untrusted: CoveredBy = %d, want -1", got)
	}
}

func TestResolveCoveredTapRefused(t *testing.T) {
	for _, op := range []string{OpTap, OpLongPress} {
		root := coverEl("root", driver.Bounds{0, 0, 1000, 2000}, -1, false)
		store, snap := captureCover(t, driver.Android, root, coverEl("covered", coverB, 0, true), coverEl("cover", coverB, 0, true))
		a := Action{Op: op, Target: refTarget(snap.Elements[1].Ref)}
		_, err := Resolve(a, snap, store, snap, appPolicy)
		if errcode.CodeOf(err) != errcode.PreconditionFailed || !isNotStarted(err) ||
			!strings.Contains(err.Error(), `accessibilityId="cover"`) || !strings.Contains(err.Error(), "nothing was dispatched") {
			t.Fatalf("%s: err = %v", op, err)
		}
	}
}

func isNotStarted(err error) bool {
	e, ok := errcode.As(err)
	return ok && e.Outcome == errcode.NotStarted
}
