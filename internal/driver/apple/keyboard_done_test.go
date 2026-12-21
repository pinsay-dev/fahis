package apple

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// keyboardTree reads a tree captured from a probe app on a real iPhone (iOS 17.5, 18.7, 26.5, 27.2) or a simulator.
func keyboardTree(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "keyboard", name+".xml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// doneKeyFixture serves the captured tree; WDA's dismiss fails as it does for a key outside the keyboard. Each
// lookup finds element "key" with the given frame; a click on it hides the keyboard when clickHides.
func doneKeyFixture(t *testing.T, tree string, frame Rect, clickHides bool) (*Driver, *fakeWDA) {
	t.Helper()
	old := keyboardHideWait
	keyboardHideWait = 20 * time.Millisecond
	t.Cleanup(func() { keyboardHideWait = old })
	d, f, s := newTestDriver(t, driver.IOS, nil)
	f.sourceXML = tree
	s.rects["key"] = frame
	s.types = map[string]string{"key": "XCUIElementTypeButton"}
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		switch {
		case strings.HasSuffix(r.URL.Path, "/wda/keyboard/dismiss"):
			writeJSON(w, 400, map[string]any{"value": map[string]any{"error": "invalid element state", "message": "Did not know how to dismiss the keyboard"}})
			return true
		case strings.HasSuffix(r.URL.Path, "/elements"):
			writeJSON(w, 200, map[string]any{"value": []any{map[string]string{"ELEMENT": "key"}}})
			return true
		case strings.HasSuffix(r.URL.Path, "/element/key/click") && clickHides:
			f.mu.Lock()
			f.sourceXML = hkNoKeyboard
			f.mu.Unlock()
		}
		return s.handler(w, r)
	}
	return d, f
}

func TestHideKeyboardTapsTheDoneKeyOfTheBarAboveTheKeyboard(t *testing.T) {
	for _, c := range []struct {
		tree  string
		frame Rect
	}{
		{"ios27_bar", Rect{X: 308, Y: 508, Width: 64, Height: 36}},
		{"ios27_bar_ar", Rect{X: 333, Y: 508, Width: 39, Height: 36}},
		{"ios27_bar_icon", Rect{X: 335, Y: 508, Width: 36, Height: 36}},
		{"ios26_accessory", Rect{X: 334, Y: 501, Width: 38, Height: 38}},
		{"ios18_bar", Rect{X: 337, Y: 559, Width: 57, Height: 29}},
		{"ios17_accessory", Rect{X: 301, Y: 407, Width: 74, Height: 44}},
	} {
		t.Run(c.tree, func(t *testing.T) {
			d, f := doneKeyFixture(t, keyboardTree(t, c.tree), c.frame, true)
			res, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindHideKeyboard})
			if err != nil || res.Outcome != driver.OutcomeConfirmed || len(res.Warnings) != 0 {
				t.Fatalf("res=%+v err=%v", res, err)
			}
			if n := countPaths(f, "/element/key/click"); n != 1 {
				t.Fatalf("clicks on the key = %d, want 1", n)
			}
			if n := len(dismissRequests(f)); n != 0 {
				t.Fatalf("WDA dismiss calls = %d, want 0: it is slow and cannot see the bar", n)
			}
			if d.keyboardLeft.Load() {
				t.Fatal("the tap-under-keyboard guard is armed although the keyboard is gone")
			}
		})
	}
}

// A page's own Done button can submit a form: it is never tapped, not even one that sits right on the keyboard.
func TestHideKeyboardNeverTapsAPageButton(t *testing.T) {
	for _, tree := range []string{"ios26_page_done", "ios18_page_done", "ios26_bottom_bar_done", "ios26_no_done"} {
		t.Run(tree, func(t *testing.T) {
			d, f := doneKeyFixture(t, keyboardTree(t, tree), Rect{X: 176, Y: 515, Width: 41, Height: 21}, true)
			res, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindHideKeyboard})
			if err != nil || !reflect.DeepEqual(res.Warnings, []string{keyboardStaysWarning}) {
				t.Fatalf("res=%+v err=%v", res, err)
			}
			if n := countPaths(f, "/click") + countPaths(f, "/actions"); n != 0 {
				t.Fatalf("touches = %d, want 0", n)
			}
			if !d.keyboardLeft.Load() {
				t.Fatal("the tap-under-keyboard guard is not armed")
			}
		})
	}
}

func TestHideKeyboardDoneKeyThatHidesNothingWarns(t *testing.T) {
	d, f := doneKeyFixture(t, keyboardTree(t, "ios27_bar"), Rect{X: 308, Y: 508, Width: 64, Height: 36}, false)
	res, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindHideKeyboard})
	if err != nil || !reflect.DeepEqual(res.Warnings, []string{keyboardKeyFailedWarning}) {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if n := countPaths(f, "/element/key/click"); n != 1 {
		t.Fatalf("clicks on the key = %d, want 1", n)
	}
	if n := len(dismissRequests(f)); n != 0 {
		t.Fatalf("WDA dismiss calls = %d, want 0: one key is tapped, never a second", n)
	}
	if !d.keyboardLeft.Load() {
		t.Fatal("the tap-under-keyboard guard is not armed")
	}
}

func TestKeyboardBarKeyChoice(t *testing.T) {
	bar := func(buttons string) string {
		return `<XCUIElementTypeApplication visible="true" x="0" y="0" width="393" height="852">
<XCUIElementTypeWindow visible="true" x="0" y="0" width="393" height="852"/>
<XCUIElementTypeWindow visible="false" x="0" y="0" width="393" height="852"><XCUIElementTypeOther x="0" y="0" width="393" height="852"><XCUIElementTypeOther x="0" y="500" width="393" height="352">
<XCUIElementTypeOther visible="true" x="0" y="500" width="393" height="44">` + buttons + `</XCUIElementTypeOther>
<XCUIElementTypeOther visible="false" x="0" y="544" width="393" height="308"/>
</XCUIElementTypeOther></XCUIElementTypeOther></XCUIElementTypeWindow>
<XCUIElementTypeWindow visible="true" x="0" y="0" width="393" height="852"><XCUIElementTypeKeyboard visible="true" x="0" y="560" width="393" height="230"/></XCUIElementTypeWindow>
</XCUIElementTypeApplication>`
	}
	button := func(label, attrs string) string {
		return `<XCUIElementTypeButton name="` + label + `" label="` + label + `" ` + attrs + ` y="505" width="60" height="30"/>`
	}
	const ok = `enabled="true" visible="true"`
	for _, c := range []struct{ name, buttons, want string }{
		{"Done beside other keys", button("Previous", ok+` x="0"`) + button("Next", ok+` x="70"`) + button("Done", ok+` x="300"`), "Done"},
		{"Hide keyboard wins over Done", button("Done", ok+` x="0"`) + button("Hide Keyboard", ok+` x="300"`), "Hide Keyboard"},
		{"two Done keys are ambiguous", button("Done", ok+` x="0"`) + button("Done", ok+` x="300"`), ""},
		{"another label", button("Submit", ok+` x="300"`), ""},
		{"a label that only contains Done", button("Done and pay", ok+` x="300"`), ""},
		{"a disabled key", button("Done", `enabled="false" visible="true" x="300"`), ""},
		{"a hidden key", button("Done", `enabled="true" visible="false" x="300"`), ""},
		{"two Hide keys beside a Done", button("Hide keyboard", ok+` x="0"`) + button("Hide Keyboard", ok+` x="100"`) + button("Done", ok+` x="300"`), ""},
		{"the Arabic Hide key", button("إخفاء لوحة المفاتيح", ok+` x="300"`), "إخفاء لوحة المفاتيح"},
	} {
		t.Run(c.name, func(t *testing.T) {
			root, _, err := ParseSource([]byte(bar(c.buttons)), SourceOptions{Scale: 2, Platform: driver.IOS})
			if err != nil {
				t.Fatal(err)
			}
			got := ""
			if n := keyboardBarKey(root, shownKeyboards(root)); n != nil {
				got = n.AccessibilityLabel
			}
			if got != c.want {
				t.Fatalf("key = %q, want %q", got, c.want)
			}
		})
	}
}

// A second window of the app (an overlay, a dialog) can hold a page with its own Done button over an empty layer.
func TestKeyboardBarKeyIgnoresPagesInASecondWindow(t *testing.T) {
	tree := func(host string) string {
		return `<XCUIElementTypeApplication visible="true" x="0" y="0" width="393" height="852">
<XCUIElementTypeWindow visible="true" x="0" y="0" width="393" height="852"/>
<XCUIElementTypeWindow visible="true" x="0" y="0" width="393" height="852"><XCUIElementTypeOther visible="true" x="0" y="0" width="393" height="852"><XCUIElementTypeOther visible="true" x="0" y="0" width="393" height="852">` + host + `</XCUIElementTypeOther></XCUIElementTypeOther></XCUIElementTypeWindow>
<XCUIElementTypeWindow visible="true" x="0" y="0" width="393" height="852"><XCUIElementTypeKeyboard visible="true" x="0" y="567" width="393" height="227"/></XCUIElementTypeWindow>
</XCUIElementTypeApplication>`
	}
	const done = `<XCUIElementTypeButton name="Done" label="Done" enabled="true" visible="true" x="320" y="62" width="60" height="38"/>`
	for _, c := range []struct{ name, host string }{
		{"a navigation bar over an empty page", `<XCUIElementTypeNavigationBar visible="true" x="0" y="59" width="393" height="44">` + done + `</XCUIElementTypeNavigationBar><XCUIElementTypeOther visible="false" x="0" y="103" width="393" height="749"/>`},
		{"a page over a keyboard spacer", `<XCUIElementTypeOther visible="true" x="0" y="0" width="393" height="550">` + done + `</XCUIElementTypeOther><XCUIElementTypeOther visible="false" x="0" y="550" width="393" height="302"/>`},
		{"a navigation bar far above a keyboard spacer", `<XCUIElementTypeNavigationBar visible="true" x="0" y="59" width="393" height="44">` + done + `</XCUIElementTypeNavigationBar><XCUIElementTypeOther visible="false" x="0" y="550" width="393" height="302"/>`},
		{"a bar over a shown layer", `<XCUIElementTypeOther visible="true" x="0" y="506" width="393" height="44"><XCUIElementTypeButton name="Done" label="Done" enabled="true" visible="true" x="320" y="510" width="60" height="36"/></XCUIElementTypeOther><XCUIElementTypeOther visible="true" x="0" y="550" width="393" height="302"/>`},
	} {
		t.Run(c.name, func(t *testing.T) {
			root, _, err := ParseSource([]byte(tree(c.host)), SourceOptions{Scale: 2, Platform: driver.IOS})
			if err != nil {
				t.Fatal(err)
			}
			if n := keyboardBarKey(root, shownKeyboards(root)); n != nil {
				t.Fatalf("a page button would be tapped: %+v", n.Bounds)
			}
		})
	}
}

// The key moved or went away between the read and the tap: nothing is tapped and WDA's dismiss is tried as before.
func TestHideKeyboardDoneKeyNotFoundAgain(t *testing.T) {
	d, f := doneKeyFixture(t, keyboardTree(t, "ios27_bar"), Rect{X: 10, Y: 10, Width: 64, Height: 36}, true)
	keyboardHideWait = time.Hour // a wait for the keyboard to go would never end
	res, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindHideKeyboard})
	if err != nil || !reflect.DeepEqual(res.Warnings, []string{keyboardStaysWarning}) {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if clicks, dismisses := countPaths(f, "/click"), len(dismissRequests(f)); clicks != 0 || dismisses != 1 {
		t.Fatalf("clicks = %d, WDA dismiss calls = %d, want 0 and 1", clicks, dismisses)
	}
}

func TestHideKeyboardTimeoutWhileTheKeyboardStays(t *testing.T) {
	d, f := doneKeyFixture(t, keyboardTree(t, "ios27_bar"), Rect{X: 308, Y: 508, Width: 64, Height: 36}, false)
	keyboardHideWait = time.Hour
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	old := waitKeyboardHide
	waitKeyboardHide = func(context.Context, time.Duration) bool { cancel(); return false } // the step's time ends while waiting
	t.Cleanup(func() { waitKeyboardHide = old })
	_, err := d.Execute(ctx, driver.ResolvedAction{Kind: driver.KindHideKeyboard})
	e, ok := errcode.As(err)
	if !ok || e.Code != errcode.ActionTimeout || e.Outcome != errcode.Unknown {
		t.Fatalf("err = %v, want ACTION_TIMEOUT with outcome unknown", err)
	}
	if n := countPaths(f, "/element/key/click"); n != 1 {
		t.Fatalf("clicks on the key = %d, want 1", n)
	}
}

// A request WDA itself reports as timed out may still take effect: with the keyboard still shown the step is not
// confirmed; a keyboard that is gone is what the step asked for.
func TestHideKeyboardKeepsTheTimeoutOfTheKeysTap(t *testing.T) {
	for _, c := range []struct {
		name, route string
		gone        bool
		wantCode    errcode.Code
	}{
		{"tap timed out, keyboard still shown", "/element/key/click", false, errcode.ActionTimeout},
		{"tap timed out, keyboard gone", "/element/key/click", true, ""},
		{"lookup timed out", "/elements", false, errcode.ActionTimeout},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, f := doneKeyFixture(t, keyboardTree(t, "ios27_bar"), Rect{X: 308, Y: 508, Width: 64, Height: 36}, false)
			inner := f.override
			f.override = func(w http.ResponseWriter, r *http.Request) bool {
				if !strings.HasSuffix(r.URL.Path, c.route) {
					return inner(w, r)
				}
				if c.gone {
					f.mu.Lock()
					f.sourceXML = hkNoKeyboard
					f.mu.Unlock()
				}
				writeJSON(w, 408, map[string]any{"value": map[string]any{"error": "timeout", "message": "timed out"}})
				return true
			}
			res, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindHideKeyboard})
			if errcode.CodeOf(err) != c.wantCode {
				t.Fatalf("res=%+v err=%v, want code %q", res, err, c.wantCode)
			}
			if n := len(dismissRequests(f)); n != 0 {
				t.Fatalf("WDA dismiss calls = %d, want 0", n)
			}
		})
	}
}
