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
	paths  bool              // a field is known by its place only
	fronts map[string]*front // by device
}

// typedField finds a field again in a later tree, whatever text it then holds: an app can group the digits of a phone
// number, or cut the text. It is the class with the id, else with the label or hint, else with the place in the tree.
type typedField struct{ class, id, name, path string }

// front is what is known of the windows of one device whose tree is not the one Fahis reads. Android gives the tree of the
// window in front only (iOS, of the app or of the system's alert), and what is behind a dialog still shows.
type front struct {
	last     string            // the window last read
	screen   string            // and its screen
	launched string            // the app that was launched, when no window was read since
	known    map[string]bool   // the windows read so far
	withText map[string]string // windows that showed text to hide when they were last read, with their screen
	covered  map[string]string // the other screen that last covered each of them since: they can come back, unread
}

var errTypedPlaces = errcode.New(errcode.PolicyDenied, "masking could not be established")

// KeepTyped makes the session remember in store what it types from now on. device names the device in the store; launched
// is the app that was launched for this session, which did not see it ("" when none was).
func (s *Session) KeepTyped(store *TypedStore, device, launched string) {
	s.stateMu.Lock()
	s.typed, s.typedDevice = store, device
	s.stateMu.Unlock()
	s.AppLaunched(launched) // also when none was: an earlier session's launch says nothing about this one
}

func (s *Session) typedStore() (*TypedStore, string) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return s.typed, s.typedDevice
}

// rememberTyped stores one text and the field it goes to.
func (s *Session) rememberTyped(v string, subject *Subject) {
	st, device := s.typedStore()
	if st == nil {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	// The window shows the text from now on, although a dialog may be in front of it before it is read again.
	if f := st.front(device); f.last != "" {
		f.withText[f.last] = f.screen
	}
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
		st.paths = true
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
	place := ""
	if st.paths {
		place = fmt.Sprint(path)
	}
	for _, f := range []typedField{{class: n.Class, id: id}, {class: n.Class, name: name}, {class: n.Class, path: place},
		{id: id}, {name: name}, {path: place}} { // without the class: a secret in it was redacted when the field was read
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
// everything behind an alert or a sheet hidden although it shows. With one, it stops at the first place.
func (s *Session) shownPlaces(st *TypedStore, raw *driver.RawObservation, one bool) ([]driver.Bounds, error) {
	if st.full {
		return nil, errTypedPlaces
	}
	policy := s.RedactPolicy()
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
		if n == nil || depth > distiller.MaxDepth || one && len(out) > 0 {
			return false
		}
		inside := false
		for i, c := range n.Children {
			inside = walk(c, append(path, i), depth+1) || inside
		}
		if webPage(raw.Platform) && n.Displayed != nil && !*n.Displayed {
			return inside // a page says exactly what shows
		}
		if strings.TrimPrefix(n.Class, "XCUIElementType") == "Key" {
			return false // a key's name is no typed text, and a black key would tell which one was typed
		}
		id := distiller.ElementID(n.ResourceID)
		label := n.AccessibilityLabel
		if label == "" {
			label = n.Hint // as the element's name
		}
		label = norm.NFC.String(label)
		hide := m.Shows(n.Text) || !showsEmpty(n, webPage(raw.Platform)) && st.isField(n, path) ||
			n.Password && n.Text != "" ||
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
			if window = raw.AppID + " " + raw.Window; !covers(at, raw.Viewport) {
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
			if n.Class == "XCUIElementTypeAlert" || n.Class == "XCUIElementTypeSheet" {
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
	return "app " + raw.AppID, raw.AppID, at
}

// hides reports whether raw, the window at at, is a screen that leaves nothing of any other screen to see. The title of an
// Android window names its activity ("<package>/<activity>"), or it does not say what the window belongs to.
func hides(raw *driver.RawObservation, at driver.Bounds) bool {
	android := raw.Platform == driver.Android || raw.Platform == driver.AndroidTV
	_, activity, _ := strings.Cut(raw.Window, "/")
	return raw.AppID != "" && (!android || activity != "") && covers(at, raw.Viewport) && !liesOver(raw)
}

// unnamed reports whether raw is of an Android whose server does not tell the id of the window in front: another window of
// the same screen then looks like the same window.
func unnamed(raw *driver.RawObservation) bool {
	return raw.FrontWindow == "" && (raw.Platform == driver.Android || raw.Platform == driver.AndroidTV)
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

// liesOver reports whether raw is a part of the system that lies over the app and lets it show, although its window can
// be as large as the screen: a permission dialog, a fingerprint or face prompt, a picker, iOS's own sheets.
func liesOver(raw *driver.RawObservation) bool {
	app := raw.AppID
	switch {
	case app == "com.apple.springboard":
		return !hasClass(raw.Root, "XCUIElementTypeIcon", 1) // the home screen has icons and hides the app
	case app == "com.apple.CoreAuthUI", app == "com.android.systemui", app == "com.google.android.gms":
		return true
	}
	return strings.Contains(app, "permissioncontroller") || strings.Contains(app, "packageinstaller")
}

func hasClass(n *driver.RawNode, class string, depth int) bool {
	if n == nil || depth > distiller.MaxDepth {
		return false
	}
	return n.Class == class || slices.ContainsFunc(n.Children, func(c *driver.RawNode) bool { return hasClass(c, class, depth+1) })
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
	if hides(raw, at) {
		started := f.launched != "" && raw.AppID == f.launched && !f.known[window]
		for w, of := range f.withText {
			// The first window after a launch says that the app started again when it is a new one: its old windows are gone. An
			// old one means that the launch only brought the app back, with all its windows.
			switch {
			case w != window && started && ofApp(of, f.launched):
				f.gone(w)
			case w != window && of != screen:
				f.covered[w] = screen
			}
		}
	}
	delete(f.covered, window)
	places, err := s.shownPlaces(st, raw, true)
	if err != nil || len(places) > 0 {
		f.withText[window] = screen
	} else if !unnamed(raw) {
		delete(f.withText, window)
	}
	if !liesOver(raw) {
		f.launched = ""
	}
	f.last, f.screen, f.known[window] = window, screen, true
}

func (st *TypedStore) front(device string) *front {
	if st.fronts == nil {
		st.fronts = map[string]*front{}
	}
	f := st.fronts[device]
	if f == nil {
		f = &front{withText: map[string]string{}, known: map[string]bool{}, covered: map[string]string{}}
		st.fronts[device] = f
	}
	return f
}

// appMayRestart notes an action on app that was done and after which the app's windows can be new ones, or gone.
func (s *Session) appMayRestart(op, app string) {
	st, device := s.typedStore()
	if st == nil {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	switch op {
	case action.OpLaunch:
		st.front(device).launched = app
	case action.OpTerminate, action.OpClearState:
		f := st.front(device)
		for w, of := range f.withText {
			if ofApp(of, app) {
				f.gone(w)
			}
		}
	}
}

// ofApp reports whether screen is one of app's.
func ofApp(screen, app string) bool { return screen == app || strings.HasPrefix(screen, app+" ") }

// gone forgets window w, which is no more.
func (f *front) gone(w string) {
	delete(f.withText, w)
	delete(f.covered, w)
}

// AppCleared notes that app was ended and its data cleared outside this session: none of its windows is left.
func (s *Session) AppCleared(app string) { s.appMayRestart(action.OpClearState, app) }

// AppLaunched notes that app was launched outside this session.
func (s *Session) AppLaunched(app string) { s.appMayRestart(action.OpLaunch, app) }

// typedPlaces returns the places a picture taken with raw must hide, or an error when they cannot be known.
func (s *Session) typedPlaces(raw *driver.RawObservation) ([]driver.Bounds, error) {
	st, device := s.typedStore()
	if st == nil {
		return nil, nil
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	places, err := s.shownPlaces(st, raw, false)
	if err != nil {
		return nil, err
	}
	window, screen, at := frontOf(raw)
	if window == "" {
		return places, nil
	}
	f := st.front(device)
	behind := false
	for w := range f.withText {
		// One rule: a window that showed something to hide is out of sight only when the window in front belongs to the very
		// screen that covered it. In every other case (a prompt of the system, another screen) it may be back, unread.
		by, ok := f.covered[w]
		other := w != window || unnamed(raw) && len(places) == 0
		behind = behind || other && (!ok || by != screen || liesOver(raw))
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
