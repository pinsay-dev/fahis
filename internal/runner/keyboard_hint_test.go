package runner

import (
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const hideKeyboardStep = "  - id: hk\n    hide_keyboard: {}\n"

// keyboardOpener's hide_keyboard dispatches return warnings[i] for the i-th hide_keyboard (nil: no warning).
func keyboardOpener(warnings ...[]string) *fakeOpener {
	return &fakeOpener{newDrv: func(int) *fakeDriver {
		caps := defaultCaps()
		caps[driver.CapKeyPress] = driver.Supported()
		hides := 0
		return &fakeDriver{scene: staticScene(titleNode), caps: caps,
			executeHook: func(_ int, ra driver.ResolvedAction) (driver.ActionResult, error) {
				res := driver.ActionResult{Outcome: driver.OutcomeConfirmed, DispatchedAt: time.Now().UTC()}
				if ra.Kind == driver.KindHideKeyboard {
					if hides < len(warnings) {
						res.Warnings = warnings[hides]
					}
					hides++
				}
				return res, nil
			}}
	}}
}

// TestKeyboardHintOnElementNotFound: after a hide_keyboard that passed with "keyboard still shown", a target not
// found says the keyboard may cover it; without that warning, or after a later hide_keyboard without it, it does not
// (T23: on iOS an element under the keyboard is not in the accessibility tree).
func TestKeyboardHintOnElementNotFound(t *testing.T) {
	left := []string{driver.WarnKeyboardStillShown + "; no Done or Hide keyboard key (Return is never pressed)"}
	tests := []struct {
		name     string
		op       *fakeOpener
		steps    string
		wantHint bool
	}{
		{"keyboard left", keyboardOpener(left), hideKeyboardStep + tapGo + assertTitle, true},
		{"keyboard hidden", keyboardOpener(nil), hideKeyboardStep + tapGo + assertTitle, false},
		{"other warning", keyboardOpener([]string{"something else"}), hideKeyboardStep + tapGo + assertTitle, false},
		{"no hide_keyboard", keyboardOpener(), tapGo + assertTitle, false},
		{"hidden by a later hide_keyboard", keyboardOpener(left, nil),
			hideKeyboardStep + strings.Replace(hideKeyboardStep, "id: hk", "id: hk2", 1) + tapGo + assertTitle, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tr := runOne(t, testOptions(tc.op), writeTest(t, t.TempDir(), "a.fahis.yaml", "", tc.steps))
			a := lastAttempt(tr)
			s := stepByID(a, "go")
			if tr.Result != Failed || s == nil || s.ErrorCode != string(errcode.ElementNotFound) {
				t.Fatalf("result=%s step=%+v", tr.Result, s)
			}
			if got := strings.Contains(s.Message, KeyboardHint); got != tc.wantHint {
				t.Fatalf("message %q: hint %v, want %v", s.Message, got, tc.wantHint)
			}
			if !strings.HasPrefix(s.Message, "selector matched 0 elements") {
				t.Fatalf("message %q lost its cause", s.Message)
			}
		})
	}
}
