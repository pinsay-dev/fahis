package session

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"golang.org/x/text/unicode/norm"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/redact"
)

// TypedStore holds, in memory only, what the sessions of one run typed and in which fields, so that the picture of a
// failed step can hide it. The sessions share it: an app can still show in one test what an earlier one typed.
type TypedStore struct {
	mu     sync.Mutex
	values []string // distinct, in order; only ever longer
	bytes  int
	full   bool // a value was left out: no picture can be masked any more
	fields map[typedField]struct{}
	fronts map[string]*front // by device
}

// typedField finds a field again in a later tree, whatever text it then holds: an app can group the digits of a phone
// number, or cut the text. It is the class with the id, else with the label or hint, else with the place in the tree.
type typedField struct{ class, id, name, path string }

// front is what is known of the windows of one device whose tree is not the one Fahis reads. Android gives the tree of the
// window in front only (iOS, of the app or of the system's alert), and what is behind a dialog still shows.
type front struct {
	last     string            // the window last read
	restart  bool              // the app may have been started again since
	withText map[string]string // windows that showed text to hide when they were last read, with their screen
}

var errTypedPlaces = errcode.New(errcode.PolicyDenied, "masking could not be established")

// KeepTyped makes the session remember in store what it types from now on. device names the device in the store.
func (s *Session) KeepTyped(store *TypedStore, device string) {
	s.stateMu.Lock()
	s.typed, s.typedDevice = store, device
	s.stateMu.Unlock()
	s.appMayRestart(action.OpLaunch) // an attempt starts with a launch the session does not see
}

func (s *Session) typedStore() (*TypedStore, string) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return s.typed, s.typedDevice
}

// rememberTyped stores one text and the field it goes to.
func (s *Session) rememberTyped(v string, subject *Subject) {
	st, _ := s.typedStore()
	if st == nil {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if v != "" && !slices.Contains(st.values, v) {
		if len(st.values) >= maxSeenValues || st.bytes+len(v) > maxSeenBytes {
			st.full = true
		} else {
			st.values = append(st.values, v)
			st.bytes += len(v)
		}
	}
	if subject == nil {
		return
	}
	el := subject.Element()
	f := typedField{class: el.Identity.Class, id: el.ResourceID, name: el.Name}
	if el.FullName != "" {
		f.name = el.FullName
	}
	if el.IDRedacted {
		f.id = ""
	}
	if strings.Contains(f.name, redact.Replacement) || v != "" && strings.Contains(f.name, v) {
		f.name = "" // a label that repeats the text changes with it
	}
	switch {
	case f.id != "":
		f.name = ""
	case f.name == "":
		f.path = fmt.Sprint(el.TreePath)
	}
	if st.fields == nil {
		st.fields = map[typedField]struct{}{}
	}
	st.fields[f] = struct{}{}
}

// isField reports whether n, at path, is a field Fahis typed in.
func (st *TypedStore) isField(n *driver.RawNode, path []int) bool {
	if len(st.fields) == 0 {
		return false
	}
	id := n.ResourceID
	name := n.AccessibilityLabel
	if name == "" {
		name = n.Hint
	}
	for _, f := range []typedField{{class: n.Class, id: id}, {class: n.Class, name: name}, {class: n.Class, path: fmt.Sprint(path)}} {
		if f.id == "" && f.name == "" && f.path == "" {
			continue
		}
		if _, ok := st.fields[f]; ok {
			return true
		}
	}
	return false
}

// showsEmpty reports whether a field is empty for certain: a phone gives its hint as its text, a page gives no text. A
// native field with neither text nor hint can be one that does not tell its text.
func showsEmpty(n *driver.RawNode, page bool) bool {
	if page {
		return n.Text == "" && len(n.Children) == 0
	}
	return n.Hint != "" && n.Text == n.Hint
}

func webPage(p driver.Platform) bool { return p == driver.Tizen || p == driver.WebOS }

// shownPlaces returns where raw shows a text Fahis typed, a secret, or an element that is configured as sensitive. It
// reads the driver's own tree and not the snapshot: that one leaves out what the platform calls hidden, and iOS calls
// everything behind an alert or a sheet hidden although it shows.
func (s *Session) shownPlaces(st *TypedStore, raw *driver.RawObservation) ([]driver.Bounds, error) {
	if st.full {
		return nil, errTypedPlaces
	}
	policy := s.RedactPolicy()
	if len(st.values)+len(st.fields)+len(policy.SecretValues)+len(policy.SensitiveIDs)+len(policy.SensitiveLabels) == 0 {
		return nil, nil
	}
	if known := [2]int{len(st.values), len(policy.SecretValues)}; s.typedMasker == nil || s.typedKnown != known {
		m, err := redact.NewLineMasker(append(policy.SecretValues, st.values...))
		if err != nil {
			return nil, errTypedPlaces
		}
		s.typedMasker, s.typedKnown = m, known
	}
	m := s.typedMasker
	screen := driver.Bounds{0, 0, raw.Viewport.Width, raw.Viewport.Height}
	var out []driver.Bounds
	var walk func(n *driver.RawNode, path []int, depth int) bool
	walk = func(n *driver.RawNode, path []int, depth int) bool {
		if n == nil || depth > distiller.MaxDepth {
			return false
		}
		inside := false
		for i, c := range n.Children {
			inside = walk(c, append(path[:len(path):len(path)], i), depth+1) || inside
		}
		if webPage(raw.Platform) && n.Displayed != nil && !*n.Displayed {
			return inside // a page says exactly what shows
		}
		if n.Class == "XCUIElementTypeKey" {
			return false // a key's name is no typed text, and a black key would tell which one was typed
		}
		id := distiller.ElementID(n.ResourceID)
		label := norm.NFC.String(n.AccessibilityLabel)
		hide := m.Shows(n.Text) || !showsEmpty(n, webPage(raw.Platform)) && st.isField(n, path) ||
			id != "" && (slices.Contains(policy.SensitiveIDs, id) || slices.Contains(policy.SensitiveIDs, n.ResourceID)) ||
			label != "" && slices.ContainsFunc(policy.SensitiveLabels, func(l string) bool { return norm.NFC.String(l) == label }) ||
			// A label is often made of the texts inside: then those are hidden, not the whole container.
			!inside && (m.Shows(n.AccessibilityLabel) || m.Shows(n.Hint))
		if hide && n.Bounds.Intersects(screen) && !slices.Contains(out, n.Bounds) {
			out = append(out, n.Bounds)
		}
		return hide || inside
	}
	walk(raw.Root, []int{}, 1)
	slices.SortFunc(out, func(a, b driver.Bounds) int { return slices.Compare(a[:], b[:]) })
	return out, nil
}

// frontOf returns the window whose tree raw holds, the screen it belongs to, and its place. window is "" when the platform
// has no other windows to think of (a web page).
func frontOf(raw *driver.RawObservation) (window, screen string, at driver.Bounds) {
	if raw.Root == nil || webPage(raw.Platform) {
		return "", "", at
	}
	join := func(b driver.Bounds) {
		if b.Area() == 0 {
			return
		}
		if at.Area() == 0 {
			at = b
			return
		}
		at = driver.Bounds{min(at[0], b[0]), min(at[1], b[1]), max(at[2], b[2]), max(at[3], b[3])}
	}
	if raw.Platform == driver.Android || raw.Platform == driver.AndroidTV {
		join(raw.Root.Bounds)
		if raw.Root.Class == "hierarchy" { // UiAutomator2's own root, always the whole screen
			at = driver.Bounds{}
			for _, c := range raw.Root.Children {
				if c != nil {
					join(c.Bounds)
				}
			}
		}
		if window = raw.FrontWindow; window == "" {
			if window = raw.Window; !covers(at, raw.Viewport) {
				window += fmt.Sprint(at)
			}
		}
		return window, raw.AppID + " " + raw.Window, at
	}
	if raw.AppID == "com.apple.springboard" { // an alert of the system, or the home screen
		var walk func(n *driver.RawNode, depth int)
		walk = func(n *driver.RawNode, depth int) {
			if n == nil || depth > distiller.MaxDepth {
				return
			}
			if n.Class == "XCUIElementTypeAlert" {
				join(n.Bounds)
			}
			for _, c := range n.Children {
				walk(c, depth+1)
			}
		}
		walk(raw.Root, 1)
	}
	if at.Area() == 0 {
		at = driver.Bounds{0, 0, raw.Viewport.Width, raw.Viewport.Height}
	}
	return raw.AppID, raw.AppID, at
}

// contentOf narrows at, the place of Android's window in front, to the first box in it that holds more than one other.
func contentOf(raw *driver.RawObservation, at driver.Bounds) driver.Bounds {
	n := raw.Root
	if n.Class != "hierarchy" {
		return at
	}
	for depth := 1; len(n.Children) == 1 && n.Children[0] != nil && depth <= distiller.MaxDepth; depth++ {
		n = n.Children[0]
		b := n.Bounds
		if b.Area() == 0 {
			break
		}
		at = driver.Bounds{max(at[0], b[0]), max(at[1], b[1]), min(at[2], b[2]), min(at[3], b[3])}
	}
	return at
}

// covers reports whether a window at b leaves nothing but the system's bars of the screen free.
func covers(b driver.Bounds, v driver.Viewport) bool {
	return b.Width()*100 >= v.Width*95 && b.Height()*100 >= v.Height*85
}

// asksPermission reports whether app is Android's own permission dialog, which lies over the app that asks.
func asksPermission(app string) bool {
	return strings.Contains(app, "permissioncontroller") || strings.Contains(app, "packageinstaller")
}

// noteFront keeps track, with every observation, of windows that show something to hide and may come to lie behind another.
func (s *Session) noteFront(raw *driver.RawObservation) {
	st, device := s.typedStore()
	if st == nil {
		return
	}
	window, screen, at := frontOf(raw)
	if window == "" {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	f := st.front(device)
	if covers(at, raw.Viewport) {
		restarted := f.restart && window != f.last
		for w, of := range f.withText {
			// Another screen covers what was there before, and so does a new window after a start.
			if w != window && (restarted || of != screen && !asksPermission(raw.AppID)) {
				delete(f.withText, w)
			}
		}
	}
	places, err := s.shownPlaces(st, raw)
	if err != nil || len(places) > 0 {
		f.withText[window] = screen
	} else {
		delete(f.withText, window)
	}
	// Until a new window comes, the app may still be starting; one with text to hide is in use, so nothing restarted.
	f.restart = f.restart && window == f.last && len(places) == 0
	f.last = window
}

func (st *TypedStore) front(device string) *front {
	if st.fronts == nil {
		st.fronts = map[string]*front{}
	}
	f := st.fronts[device]
	if f == nil {
		f = &front{withText: map[string]string{}}
		st.fronts[device] = f
	}
	return f
}

// appMayRestart notes an action after which the app's windows can be new ones.
func (s *Session) appMayRestart(op string) {
	st, device := s.typedStore()
	if st == nil {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	switch op {
	case action.OpLaunch:
		st.front(device).restart = true
	case action.OpTerminate, action.OpClearState:
		clear(st.front(device).withText)
	}
}

// typedPlaces returns the places a picture taken with raw must hide, or an error when they cannot be known.
func (s *Session) typedPlaces(raw *driver.RawObservation) ([]driver.Bounds, error) {
	st, device := s.typedStore()
	if st == nil {
		return nil, nil
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	places, err := s.shownPlaces(st, raw)
	if err != nil {
		return nil, err
	}
	window, _, at := frontOf(raw)
	if window == "" {
		return places, nil
	}
	behind := false
	for w := range st.front(device).withText {
		behind = behind || w != window
	}
	if !behind {
		return places, nil
	}
	if covers(at, raw.Viewport) {
		return nil, errTypedPlaces // it can be seen through or not; the tree does not say
	}
	// Only what the window in front holds stays: what is behind it can have moved since it was read, and it also shows
	// through the window's own margin.
	const far = 1 << 20
	at = contentOf(raw, at)
	return append(places, driver.Bounds{0, 0, far, at[1]}, driver.Bounds{0, at[3], far, far},
		driver.Bounds{0, at[1], at[0], at[3]}, driver.Bounds{at[2], at[1], far, at[3]}), nil
}
