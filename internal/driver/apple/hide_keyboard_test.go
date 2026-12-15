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
		if err != nil || res.Outcome != driver.OutcomeConfirmed {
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
	t.Run("keyboard stays is DRIVER_ERROR", func(t *testing.T) {
		d, f := hideKeyboardFixture(t, driver.IOS, hkKeyboard, false)
		_, err := d.Execute(t.Context(), act)
		if errcode.CodeOf(err) != errcode.DriverError || !strings.Contains(err.Error(), "keyboard still shown; no Done or Hide keyboard key") {
			t.Fatalf("err = %v", err)
		}
		if n := len(dismissRequests(f)); n != 1 {
			t.Fatalf("dismiss calls = %d, want 1", n)
		}
	})
	t.Run("WDA dismiss error keeps the message and adds the cause", func(t *testing.T) {
		d, f := hideKeyboardFixture(t, driver.IOS, hkKeyboard, false)
		inner := f.override
		f.override = func(w http.ResponseWriter, r *http.Request) bool {
			if strings.HasSuffix(r.URL.Path, "/wda/keyboard/dismiss") {
				writeJSON(w, 500, map[string]any{"value": map[string]any{"error": "unknown error", "message": "no such key"}})
				return true
			}
			return inner(w, r)
		}
		_, err := d.Execute(t.Context(), act)
		if errcode.CodeOf(err) != errcode.DriverError || !strings.Contains(err.Error(), "no Done or Hide keyboard key: ") {
			t.Fatalf("err = %v", err)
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
	t.Run("dismiss 500 and the keyboard still on screen is DRIVER_ERROR", func(t *testing.T) {
		d, f := hideKeyboardFixture(t, driver.IOS, hkKeyboard, false)
		dismiss500(t, f, false)
		_, err := d.Execute(t.Context(), act)
		if errcode.CodeOf(err) != errcode.DriverError || !strings.Contains(err.Error(), keyboardStaysMsg+": ") {
			t.Fatalf("err = %v", err)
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
