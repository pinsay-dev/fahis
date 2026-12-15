package apple

import (
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const (
	hkNoKeyboard = `<XCUIElementTypeApplication visible="true" x="0" y="0" width="393" height="852">
  <XCUIElementTypeTextField visible="true" x="10" y="100" width="300" height="40"/>
</XCUIElementTypeApplication>`
	hkKeyboardHidden = `<XCUIElementTypeApplication visible="true" x="0" y="0" width="393" height="852">
  <XCUIElementTypeKeyboard visible="false" x="0" y="500" width="393" height="352"/>
</XCUIElementTypeApplication>`
	hkKeyboardZeroHeight = `<XCUIElementTypeApplication visible="true" x="0" y="0" width="393" height="852">
  <XCUIElementTypeKeyboard visible="true" x="0" y="852" width="393" height="0"/>
</XCUIElementTypeApplication>`
	hkKeyboardBelowScreen = `<XCUIElementTypeApplication visible="true" x="0" y="0" width="393" height="852">
  <XCUIElementTypeKeyboard visible="true" x="0" y="900" width="393" height="352"/>
</XCUIElementTypeApplication>`
	hkKeyboard = `<XCUIElementTypeApplication visible="true" x="0" y="0" width="393" height="852">
  <XCUIElementTypeTextField visible="true" x="10" y="100" width="300" height="40"/>
  <XCUIElementTypeKeyboard visible="true" x="0" y="500" width="393" height="352"/>
</XCUIElementTypeApplication>`
)

// hideKeyboardFixture serves hkKeyboard until the dismiss request arrives; then it serves hkNoKeyboard when
// dismissHides, else keeps the keyboard.
func hideKeyboardFixture(t *testing.T, p driver.Platform, startXML string, dismissHides bool) (*Driver, *fakeWDA) {
	t.Helper()
	d, f, s := newTestDriver(t, p, nil)
	f.sourceXML = startXML
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/wda/keyboard/dismiss") && dismissHides {
			f.mu.Lock()
			f.sourceXML = hkNoKeyboard
			f.mu.Unlock()
		}
		return s.handler(w, r)
	}
	return d, f
}

func dismissRequests(f *fakeWDA) []recorded {
	var out []recorded
	for _, r := range f.requests() {
		if strings.HasSuffix(r.Path, "/wda/keyboard/dismiss") {
			out = append(out, r)
		}
	}
	return out
}

func TestHideKeyboard(t *testing.T) {
	act := driver.ResolvedAction{Kind: driver.KindHideKeyboard}

	t.Run("no keyboard makes no dismiss call", func(t *testing.T) {
		d, f := hideKeyboardFixture(t, driver.IOS, hkNoKeyboard, true)
		res, err := d.Execute(t.Context(), act)
		if err != nil || res.Outcome != driver.OutcomeConfirmed {
			t.Fatalf("res=%+v err=%v", res, err)
		}
		if n := len(dismissRequests(f)); n != 0 {
			t.Fatalf("dismiss calls = %d, want 0", n)
		}
	})
	for _, c := range []struct{ name, xml string }{
		{"a keyboard that is not visible", hkKeyboardHidden},
		{"a visible keyboard with zero height", hkKeyboardZeroHeight},
		{"a keyboard frame below the screen", hkKeyboardBelowScreen},
	} {
		t.Run(c.name+" passes with no dismiss call", func(t *testing.T) {
			d, f := hideKeyboardFixture(t, driver.IOS, c.xml, true)
			res, err := d.Execute(t.Context(), act)
			if err != nil || res.Outcome != driver.OutcomeConfirmed {
				t.Fatalf("res=%+v err=%v", res, err)
			}
			if n := len(dismissRequests(f)); n != 0 {
				t.Fatalf("dismiss calls = %d, want 0", n)
			}
		})
	}
	t.Run("keyboard then none dismisses once with Done keys", func(t *testing.T) {
		d, f := hideKeyboardFixture(t, driver.IOS, hkKeyboard, true)
		res, err := d.Execute(t.Context(), act)
		if err != nil || res.Outcome != driver.OutcomeConfirmed || len(res.Warnings) != 0 {
			t.Fatalf("res=%+v err=%v", res, err)
		}
		reqs := dismissRequests(f)
		if len(reqs) != 1 || reqs[0].Method != "POST" {
			t.Fatalf("dismiss requests = %+v", reqs)
		}
		if reqs[0].Body != `{"keyNames":["Done","done","Hide keyboard"]}` {
			t.Fatalf("body = %s", reqs[0].Body)
		}
		if !reflect.DeepEqual(dismissKeyNames, []string{"Done", "done", "Hide keyboard"}) {
			t.Fatalf("keys = %v", dismissKeyNames)
		}
	})
	t.Run("keyboard stays passes with the warning", func(t *testing.T) {
		d, f := hideKeyboardFixture(t, driver.IOS, hkKeyboard, false)
		res, err := d.Execute(t.Context(), act)
		if err != nil || res.Outcome != driver.OutcomeConfirmed {
			t.Fatalf("res=%+v err=%v", res, err)
		}
		if !reflect.DeepEqual(res.Warnings, []string{keyboardStaysWarning}) || !strings.HasPrefix(res.Warnings[0], "keyboard still shown") {
			t.Fatalf("warnings = %q", res.Warnings)
		}
		if n := len(dismissRequests(f)); n != 1 {
			t.Fatalf("dismiss calls = %d, want 1", n)
		}
	})
	t.Run("WDA dismiss error and the keyboard stays passes with the warning", func(t *testing.T) {
		d, f := hideKeyboardFixture(t, driver.IOS, hkKeyboard, false)
		inner := f.override
		f.override = func(w http.ResponseWriter, r *http.Request) bool {
			if strings.HasSuffix(r.URL.Path, "/wda/keyboard/dismiss") {
				writeJSON(w, 500, map[string]any{"value": map[string]any{"error": "unknown error", "message": "no such key"}})
				return true
			}
			return inner(w, r)
		}
		res, err := d.Execute(t.Context(), act)
		if err != nil || len(res.Warnings) != 1 || res.Warnings[0] != keyboardStaysWarning {
			t.Fatalf("res=%+v err=%v", res, err)
		}
	})
	dismiss500 := func(t *testing.T, f *fakeWDA, goneAfter bool) {
		inner := f.override
		f.override = func(w http.ResponseWriter, r *http.Request) bool {
			if strings.HasSuffix(r.URL.Path, "/wda/keyboard/dismiss") {
				if goneAfter {
					f.mu.Lock()
					f.sourceXML = hkNoKeyboard
					f.mu.Unlock()
				}
				writeJSON(w, 500, map[string]any{"value": map[string]any{"error": "unknown error", "message": "server error"}})
				return true
			}
			return inner(w, r)
		}
	}
	t.Run("dismiss 500 and the keyboard is gone passes", func(t *testing.T) {
		d, f := hideKeyboardFixture(t, driver.IOS, hkKeyboard, false)
		dismiss500(t, f, true)
		res, err := d.Execute(t.Context(), act)
		if err != nil || res.Outcome != driver.OutcomeConfirmed {
			t.Fatalf("res=%+v err=%v", res, err)
		}
		if n := len(dismissRequests(f)); n != 1 {
			t.Fatalf("dismiss calls = %d, want 1", n)
		}
	})
	t.Run("dismiss 500 and the keyboard still on screen passes with the warning", func(t *testing.T) {
		d, f := hideKeyboardFixture(t, driver.IOS, hkKeyboard, false)
		dismiss500(t, f, false)
		res, err := d.Execute(t.Context(), act)
		if err != nil || len(res.Warnings) != 1 || res.Warnings[0] != keyboardStaysWarning {
			t.Fatalf("res=%+v err=%v", res, err)
		}
	})
	t.Run("tvOS is unsupported and reaches nothing", func(t *testing.T) {
		d, f := hideKeyboardFixture(t, driver.TVOS, hkKeyboard, true)
		n := len(f.requests())
		_, err := d.Execute(t.Context(), act)
		if errcode.CodeOf(err) != errcode.UnsupportedCapability || !strings.Contains(err.Error(), "hide_keyboard is not supported on tvOS") {
			t.Fatalf("err = %v", err)
		}
		if len(f.requests()) != n {
			t.Fatal("tvOS reached WDA")
		}
	})
}

// Keyboard frame of hkKeyboard in screenshot pixels (scale 2): x 0..786, y 1000..1704.
func TestTapUnderAKeyboardHideKeyboardLeft(t *testing.T) {
	hide := driver.ResolvedAction{Kind: driver.KindHideKeyboard}
	under := [2]int{400, 1200}
	above := [2]int{400, 300}
	leftKeyboard := func(t *testing.T) (*Driver, *fakeWDA) {
		t.Helper()
		d, f := hideKeyboardFixture(t, driver.IOS, hkKeyboard, false)
		if res, err := d.Execute(t.Context(), hide); err != nil || len(res.Warnings) != 1 {
			t.Fatalf("hide_keyboard res=%+v err=%v", res, err)
		}
		return d, f
	}
	for _, kind := range []driver.ActionKind{driver.KindTap, driver.KindLongPress} {
		t.Run(string(kind)+" at a point under the keyboard is PRECONDITION_FAILED and dispatches nothing", func(t *testing.T) {
			d, f := leftKeyboard(t)
			n := countPaths(f, "/actions")
			_, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: kind, Point: under})
			if errcode.CodeOf(err) != errcode.PreconditionFailed || !strings.Contains(err.Error(), "covered by the on-screen keyboard") {
				t.Fatalf("err = %v", err)
			}
			if e, ok := err.(*errcode.Error); !ok || e.Outcome != errcode.NotStarted {
				t.Fatalf("outcome of %v is not not_started", err)
			}
			if countPaths(f, "/actions") != n {
				t.Fatal("a touch was dispatched")
			}
		})
	}
	t.Run("a handle whose observed centre is under the keyboard is refused before the lookup", func(t *testing.T) {
		d, f := leftKeyboard(t)
		h := handleFor("XCUIElementTypeButton", "add", "", driver.Bounds{300, 1100, 500, 1300})
		_, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindTap, Handle: h})
		if errcode.CodeOf(err) != errcode.PreconditionFailed {
			t.Fatalf("err = %v", err)
		}
		if countPaths(f, "/elements") != 0 || countPaths(f, "/click") != 0 {
			t.Fatal("the element was looked up or clicked")
		}
	})
	t.Run("a keyboard-frame read that fails fails the touch undispatched and keeps the guard armed", func(t *testing.T) {
		d, f := leftKeyboard(t)
		f.sessionSourceError("unknown error")
		n := countPaths(f, "/actions")
		_, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindTap, Point: above})
		if err == nil {
			t.Fatal("the tap succeeded although the keyboard frame could not be read")
		}
		if countPaths(f, "/actions") != n {
			t.Fatal("a touch was dispatched")
		}
		f.mu.Lock()
		f.override = nil
		f.sourceXML = hkNoKeyboard
		f.mu.Unlock()
		if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindTap, Point: above}); err != nil {
			t.Fatal(err)
		}
		if countPaths(f, "/actions") != n+1 {
			t.Fatal("the following tap was not dispatched")
		}
		m := countPaths(f, "/source")
		if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindTap, Point: above}); err != nil {
			t.Fatal(err)
		}
		if countPaths(f, "/source") != m {
			t.Fatal("the guard stayed armed after a read showed no keyboard")
		}
	})
	t.Run("a point above the keyboard is tapped", func(t *testing.T) {
		d, f := leftKeyboard(t)
		if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindTap, Point: above}); err != nil {
			t.Fatal(err)
		}
		if countPaths(f, "/actions") != 1 {
			t.Fatal("tap not dispatched")
		}
	})
	t.Run("once the keyboard is gone the guard ends and reads no more source", func(t *testing.T) {
		d, f := leftKeyboard(t)
		f.mu.Lock()
		f.sourceXML = hkNoKeyboard
		f.mu.Unlock()
		if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindTap, Point: under}); err != nil {
			t.Fatal(err)
		}
		n := countPaths(f, "/source")
		if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindTap, Point: under}); err != nil {
			t.Fatal(err)
		}
		if countPaths(f, "/source") != n {
			t.Fatal("the guard read the source after the keyboard was gone")
		}
	})
	t.Run("without a hide_keyboard that left a keyboard a tap reads no source", func(t *testing.T) {
		d, f := hideKeyboardFixture(t, driver.IOS, hkKeyboard, false)
		if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindTap, Point: under}); err != nil {
			t.Fatal(err)
		}
		if countPaths(f, "/source") != 0 {
			t.Fatal("the guard read the source with no keyboard left by hide_keyboard")
		}
	})
	t.Run("a hide_keyboard that hides the keyboard does not arm the guard", func(t *testing.T) {
		d, f := hideKeyboardFixture(t, driver.IOS, hkKeyboard, true)
		if _, err := d.Execute(t.Context(), hide); err != nil {
			t.Fatal(err)
		}
		n := countPaths(f, "/source")
		if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindTap, Point: under}); err != nil {
			t.Fatal(err)
		}
		if countPaths(f, "/source") != n {
			t.Fatal("guard armed after the keyboard was hidden")
		}
	})
}
