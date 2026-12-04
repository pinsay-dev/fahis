package snapshot

import (
	"errors"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// node is a test description of one element; screen renders nodes into distiller elements with Identity
// filled the way the distiller does.
type node struct {
	parent    int // -1 for none
	role      distiller.Role
	class     string
	rid, aid  string
	name      string
	text      string
	bounds    driver.Bounds
	disabled  bool
	hidden    bool
	sensitive bool
}

func screen(nodes []node) []distiller.Element {
	els := make([]distiller.Element, len(nodes))
	sib := make(map[int]int)
	for i, n := range nodes {
		var path []string
		if n.parent >= 0 {
			p := els[n.parent]
			id := p.AccessibilityID
			if id == "" {
				id = p.ResourceID
			}
			path = append(append(path, p.Identity.AncestorPath...), string(p.Role)+"|"+id)
		}
		e := distiller.Element{
			Role:            n.role,
			Name:            n.name,
			Text:            n.text,
			ResourceID:      n.rid,
			AccessibilityID: n.aid,
			Bounds:          n.bounds,
			Enabled:         !n.disabled,
			Visible:         !n.hidden,
			Sensitive:       n.sensitive,
			Actions:         []string{"tap"},
			ParentIndex:     n.parent,
			Handle:          "h" + string(rune('a'+i%26)),
			Identity: distiller.Identity{
				Class:           n.class,
				ResourceID:      n.rid,
				AccessibilityID: n.aid,
				Role:            n.role,
				AncestorPath:    path,
				SiblingIndex:    sib[n.parent],
				Name:            n.name,
				Text:            n.text,
				Bounds:          n.bounds,
			},
		}
		if n.sensitive { // as redact leaves it
			e.Name, e.Text = "", "[REDACTED]"
		}
		sib[n.parent]++
		els[i] = e
	}
	return els
}

func obs(app, window string) *driver.RawObservation {
	return &driver.RawObservation{
		Platform: driver.Android, AppID: app, Context: driver.ContextNative, Window: window,
		Viewport: driver.Viewport{Width: 1080, Height: 2400, Unit: "px", Insets: [4]int{0, 72, 0, 96}},
		Locale:   "ar-SA", LayoutDirection: "rtl",
		CapturedAt: time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC),
	}
}

// loginScreen is a small screen: a container with a title, a field, a password and two identical buttons.
func loginScreen() []node {
	return []node{
		{parent: -1, role: distiller.RoleContainer, class: "android.widget.FrameLayout", bounds: driver.Bounds{0, 0, 1080, 2400}},
		{parent: 0, role: distiller.RoleHeading, class: "android.widget.TextView", text: "تسجيل الدخول", bounds: driver.Bounds{80, 200, 1000, 300}},
		{parent: 0, role: distiller.RoleInput, class: "android.widget.EditText", rid: "app:id/user", text: "user@example.com", bounds: driver.Bounds{80, 400, 1000, 500}},
		{parent: 0, role: distiller.RoleInput, class: "android.widget.EditText", rid: "app:id/pass", text: "hunter2", sensitive: true, bounds: driver.Bounds{80, 600, 1000, 700}},
		{parent: 0, role: distiller.RoleButton, class: "android.widget.Button", text: "Retry", bounds: driver.Bounds{80, 800, 500, 900}},
		{parent: 0, role: distiller.RoleButton, class: "android.widget.Button", text: "Retry", bounds: driver.Bounds{580, 800, 1000, 900}},
		{parent: 0, role: distiller.RoleButton, class: "android.widget.Button", aid: "login", name: "دخول", bounds: driver.Bounds{80, 1400, 1000, 1520}},
	}
}

func mustCapture(t testing.TB, s *Store, o *driver.RawObservation, els []distiller.Element) *Snapshot {
	t.Helper()
	snap, err := s.Capture(o, els)
	if err != nil {
		t.Fatalf("Capture: %v", err)
	}
	return snap
}

func wantStale(t testing.TB, err error, what string) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: got nil error, want STALE_REFERENCE", what)
	}
	var e *errcode.Error
	if !errors.As(err, &e) || e.Code != errcode.StaleReference {
		t.Fatalf("%s: got %v, want STALE_REFERENCE", what, err)
	}
}

func keysOf(s *Snapshot) []string {
	k := make([]string, len(s.Elements))
	for i := range s.Elements {
		k[i] = s.Elements[i].Key
	}
	return k
}

// identityKeys returns the keys of s with every occurrenceOnly key (a duplicate-group member, new on every
// capture) replaced by "dup", for comparing keys across captures.
func identityKeys(s *Snapshot) []string {
	k := keysOf(s)
	for i := range k {
		if s.isOccurrenceOnly(i) {
			k[i] = "dup"
		}
	}
	return k
}

// wantNewKeys fails when any occurrenceOnly element of next reuses a key of prev.
func wantNewKeys(t testing.TB, prev, next *Snapshot) {
	t.Helper()
	old := map[string]bool{}
	for _, k := range keysOf(prev) {
		old[k] = true
	}
	for i := range next.Elements {
		if next.isOccurrenceOnly(i) && old[next.Elements[i].Key] {
			t.Fatalf("duplicate-group member %s kept key %s", next.Elements[i].Ref, next.Elements[i].Key)
		}
	}
}
