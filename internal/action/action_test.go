package action

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/selector"
)

func strPtr(s string) *string     { return &s }
func intPtr(i int) *int           { return &i }
func floatPtr(f float64) *float64 { return &f }
func boolPtr(b bool) *bool        { return &b }

func refTarget(ref string) *Target {
	return &Target{Ref: ref}
}

func selTarget(role string) *Target {
	return &Target{Selector: &selector.Selector{Atom: selector.Atom{Role: role}}}
}

func TestNormalizeTable(t *testing.T) {
	tests := []struct {
		name     string
		in       Action
		wantCode errcode.Code
		check    func(t *testing.T, a Action)
	}{
		// tap
		{
			name: "tap with ref",
			in:   Action{Op: OpTap, Target: refTarget("snap_0001:1")},
		},
		{
			name: "tap with selector",
			in:   Action{Op: OpTap, Target: selTarget("button")},
		},
		{
			name:     "tap missing target",
			in:       Action{Op: OpTap},
			wantCode: errcode.InvalidInput,
		},
		{
			name:     "tap target with both ref and selector",
			in:       Action{Op: OpTap, Target: &Target{Ref: "snap_0001:1", Selector: &selector.Selector{Atom: selector.Atom{Role: "button"}}}},
			wantCode: errcode.InvalidInput,
		},
		{
			name:     "tap target with neither ref nor selector",
			in:       Action{Op: OpTap, Target: &Target{}},
			wantCode: errcode.InvalidInput,
		},
		{
			name:     "tap rejects irrelevant durationMs",
			in:       Action{Op: OpTap, Target: refTarget("snap_0001:1"), DurationMs: intPtr(500)},
			wantCode: errcode.InvalidInput,
		},
		{
			name:     "tap rejects irrelevant text",
			in:       Action{Op: OpTap, Target: refTarget("snap_0001:1"), Text: strPtr("hi")},
			wantCode: errcode.InvalidInput,
		},
		{
			name:     "tap rejects irrelevant timeoutMs",
			in:       Action{Op: OpTap, Target: refTarget("snap_0001:1"), TimeoutMs: intPtr(1000)},
			wantCode: errcode.InvalidInput,
		},

		// long_press
		{
			name: "long_press default durationMs",
			in:   Action{Op: OpLongPress, Target: refTarget("snap_0001:1")},
			check: func(t *testing.T, a Action) {
				if a.DurationMs == nil || *a.DurationMs != 600 {
					t.Fatalf("got durationMs %v, want 600", a.DurationMs)
				}
			},
		},
		{
			name: "long_press min durationMs 100",
			in:   Action{Op: OpLongPress, Target: refTarget("snap_0001:1"), DurationMs: intPtr(100)},
		},
		{
			name: "long_press max durationMs 5000",
			in:   Action{Op: OpLongPress, Target: refTarget("snap_0001:1"), DurationMs: intPtr(5000)},
		},
		{
			name:     "long_press below min durationMs 99",
			in:       Action{Op: OpLongPress, Target: refTarget("snap_0001:1"), DurationMs: intPtr(99)},
			wantCode: errcode.InvalidInput,
		},
		{
			name:     "long_press above max durationMs 5001",
			in:       Action{Op: OpLongPress, Target: refTarget("snap_0001:1"), DurationMs: intPtr(5001)},
			wantCode: errcode.InvalidInput,
		},
		{
			name:     "long_press rejects irrelevant distance",
			in:       Action{Op: OpLongPress, Target: refTarget("snap_0001:1"), Distance: floatPtr(0.5)},
			wantCode: errcode.InvalidInput,
		},

		// fill
		{
			name: "fill text defaults",
			in:   Action{Op: OpFill, Target: refTarget("snap_0001:1"), Text: strPtr("hello")},
			check: func(t *testing.T, a Action) {
				if a.Replace == nil || !*a.Replace {
					t.Fatalf("got replace %v, want true", a.Replace)
				}
				if a.InputMode != InputModeAuto {
					t.Fatalf("got inputMode %q, want auto", a.InputMode)
				}
			},
		},
		{
			name: "fill empty text allowed",
			in:   Action{Op: OpFill, Target: refTarget("snap_0001:1"), Text: strPtr("")},
		},
		{
			name: "fill explicit replace false and inputMode set_text",
			in:   Action{Op: OpFill, Target: refTarget("snap_0001:1"), Text: strPtr("abc"), Replace: boolPtr(false), InputMode: InputModeSetText},
			check: func(t *testing.T, a Action) {
				if a.Replace == nil || *a.Replace {
					t.Fatalf("got replace %v, want false", a.Replace)
				}
				if a.InputMode != InputModeSetText {
					t.Fatalf("got inputMode %q, want set_text", a.InputMode)
				}
			},
		},
		{
			name: "fill secretEnv valid",
			in:   Action{Op: OpFill, Target: refTarget("snap_0001:1"), SecretEnv: "USER_PASSWORD"},
		},
		{
			name:     "fill neither text nor secretEnv",
			in:       Action{Op: OpFill, Target: refTarget("snap_0001:1")},
			wantCode: errcode.InvalidInput,
		},
		{
			name:     "fill both text and secretEnv",
			in:       Action{Op: OpFill, Target: refTarget("snap_0001:1"), Text: strPtr(""), SecretEnv: "USER_PASSWORD"},
			wantCode: errcode.InvalidInput,
		},
		{
			name:     "fill invalid secretEnv name",
			in:       Action{Op: OpFill, Target: refTarget("snap_0001:1"), SecretEnv: "1BAD-NAME"},
			wantCode: errcode.InvalidInput,
		},
		{
			name:     "fill text exceeds 64KiB",
			in:       Action{Op: OpFill, Target: refTarget("snap_0001:1"), Text: strPtr(strings.Repeat("a", MaxFillBytes+1))},
			wantCode: errcode.InvalidInput,
		},
		{
			name:     "fill invalid inputMode",
			in:       Action{Op: OpFill, Target: refTarget("snap_0001:1"), Text: strPtr("x"), InputMode: "clipboard"},
			wantCode: errcode.InvalidInput,
		},
		{
			name:     "fill rejects irrelevant direction",
			in:       Action{Op: OpFill, Target: refTarget("snap_0001:1"), Text: strPtr("x"), Direction: "left"},
			wantCode: errcode.InvalidInput,
		},

		// swipe
		{
			name: "swipe defaults without target",
			in:   Action{Op: OpSwipe, Direction: "left"},
			check: func(t *testing.T, a Action) {
				if a.Distance == nil || *a.Distance != 0.6 {
					t.Fatalf("got distance %v, want 0.6", a.Distance)
				}
				if a.DurationMs == nil || *a.DurationMs != 300 {
					t.Fatalf("got durationMs %v, want 300", a.DurationMs)
				}
			},
		},
		{
			name: "swipe edge min distance 0.1 and min durationMs 50",
			in:   Action{Op: OpSwipe, Direction: "up", Distance: floatPtr(0.1), DurationMs: intPtr(50), Target: refTarget("snap_0001:1")},
		},
		{
			name: "swipe edge max distance 0.9 and max durationMs 5000",
			in:   Action{Op: OpSwipe, Direction: "down", Distance: floatPtr(0.9), DurationMs: intPtr(5000)},
		},
		{
			name:     "swipe distance below min 0.09",
			in:       Action{Op: OpSwipe, Direction: "right", Distance: floatPtr(0.09)},
			wantCode: errcode.InvalidInput,
		},
		{
			name:     "swipe distance above max 0.91",
			in:       Action{Op: OpSwipe, Direction: "right", Distance: floatPtr(0.91)},
			wantCode: errcode.InvalidInput,
		},
		{
			name:     "swipe distance NaN",
			in:       Action{Op: OpSwipe, Direction: "right", Distance: floatPtr(math.NaN())},
			wantCode: errcode.InvalidInput,
		},
		{
			name:     "swipe durationMs below min 49",
			in:       Action{Op: OpSwipe, Direction: "left", DurationMs: intPtr(49)},
			wantCode: errcode.InvalidInput,
		},
		{
			name:     "swipe durationMs above max 5001",
			in:       Action{Op: OpSwipe, Direction: "left", DurationMs: intPtr(5001)},
			wantCode: errcode.InvalidInput,
		},
		{
			name:     "swipe rejects logical direction next",
			in:       Action{Op: OpSwipe, Direction: "next"},
			wantCode: errcode.InvalidInput,
		},
		{
			name:     "swipe rejects irrelevant forwardSwipe",
			in:       Action{Op: OpSwipe, Direction: "left", ForwardSwipe: "left"},
			wantCode: errcode.InvalidInput,
		},

		// navigate
		{
			name: "navigate next with container target",
			in:   Action{Op: OpNavigate, Target: refTarget("snap_0001:1"), Direction: "next"},
		},
		{
			name: "navigate back with forwardSwipe right",
			in:   Action{Op: OpNavigate, Target: refTarget("snap_0001:1"), Direction: "back", ForwardSwipe: "right"},
		},
		{
			name:     "navigate requires target",
			in:       Action{Op: OpNavigate, Direction: "next"},
			wantCode: errcode.InvalidInput,
		},
		{
			name:     "navigate rejects physical direction left",
			in:       Action{Op: OpNavigate, Target: refTarget("snap_0001:1"), Direction: "left"},
			wantCode: errcode.InvalidInput,
		},
		{
			name:     "navigate rejects invalid forwardSwipe",
			in:       Action{Op: OpNavigate, Target: refTarget("snap_0001:1"), Direction: "next", ForwardSwipe: "up"},
			wantCode: errcode.InvalidInput,
		},
		{
			name:     "navigate rejects distance",
			in:       Action{Op: OpNavigate, Target: refTarget("snap_0001:1"), Direction: "next", Distance: floatPtr(0.5)},
			wantCode: errcode.InvalidInput,
		},
		{
			name:     "navigate rejects durationMs",
			in:       Action{Op: OpNavigate, Target: refTarget("snap_0001:1"), Direction: "next", DurationMs: intPtr(300)},
			wantCode: errcode.InvalidInput,
		},

		// press_dpad
		{
			name: "press_dpad default repeat",
			in:   Action{Op: OpPressDPad, Key: "SELECT"},
			check: func(t *testing.T, a Action) {
				if a.Repeat == nil || *a.Repeat != 1 {
					t.Fatalf("got repeat %v, want 1", a.Repeat)
				}
			},
		},
		{
			name: "press_dpad edge repeat 1 and 20",
			in:   Action{Op: OpPressDPad, Key: "LEFT", Repeat: intPtr(20)},
		},
		{
			name:     "press_dpad repeat below min 0",
			in:       Action{Op: OpPressDPad, Key: "RIGHT", Repeat: intPtr(0)},
			wantCode: errcode.InvalidInput,
		},
		{
			name:     "press_dpad repeat above max 21",
			in:       Action{Op: OpPressDPad, Key: "UP", Repeat: intPtr(21)},
			wantCode: errcode.InvalidInput,
		},
		{
			name:     "press_dpad invalid key",
			in:       Action{Op: OpPressDPad, Key: "ENTER"},
			wantCode: errcode.InvalidInput,
		},
		{
			name:     "press_dpad rejects target",
			in:       Action{Op: OpPressDPad, Key: "BACK", Target: refTarget("snap_0001:1")},
			wantCode: errcode.InvalidInput,
		},

		// launch / terminate
		{
			name: "launch valid",
			in:   Action{Op: OpLaunch, AppID: "com.example.app"},
		},
		{
			name:     "launch missing appId",
			in:       Action{Op: OpLaunch},
			wantCode: errcode.InvalidInput,
		},
		{
			name:     "launch rejects target",
			in:       Action{Op: OpLaunch, AppID: "com.example.app", Target: refTarget("snap_0001:1")},
			wantCode: errcode.InvalidInput,
		},
		{
			name: "terminate valid",
			in:   Action{Op: OpTerminate, AppID: "com.example.app"},
		},
		{
			name:     "terminate rejects key",
			in:       Action{Op: OpTerminate, AppID: "com.example.app", Key: "HOME"},
			wantCode: errcode.InvalidInput,
		},

		// wait / assert (Phase 2)
		{
			name: "wait with a valid predicate and timing",
			in: Action{Op: OpWait, Predicate: &Predicate{Kind: "exists", Selector: selector.Selector{AccessibilityID: "login"}},
				TimeoutMs: intPtr(1000), PollMs: intPtr(50), StableForMs: intPtr(1000)},
		},
		{
			name:     "wait without predicate",
			in:       Action{Op: OpWait},
			wantCode: errcode.InvalidInput,
		},
		{
			name:     "wait with an invalid predicate (count without expected)",
			in:       Action{Op: OpWait, Predicate: &Predicate{Kind: "count", Selector: selector.Selector{AccessibilityID: "x"}}},
			wantCode: errcode.InvalidInput,
		},
		{
			name: "wait stableForMs over the default timeout",
			in: Action{Op: OpWait, Predicate: &Predicate{Kind: "exists", Selector: selector.Selector{AccessibilityID: "x"}},
				StableForMs: intPtr(20000)},
			wantCode: errcode.InvalidInput,
		},
		{
			name: "wait pollMs below 50",
			in: Action{Op: OpWait, Predicate: &Predicate{Kind: "exists", Selector: selector.Selector{AccessibilityID: "x"}},
				PollMs: intPtr(10)},
			wantCode: errcode.InvalidInput,
		},
		{
			name: "assert rejects timeoutMs",
			in: Action{Op: OpAssert, Predicate: &Predicate{Kind: "visible", Selector: selector.Selector{AccessibilityID: "x"}},
				TimeoutMs: intPtr(5)},
			wantCode: errcode.InvalidInput,
		},
		{
			name: "assert with a valid predicate",
			in:   Action{Op: OpAssert, Predicate: &Predicate{Kind: "visible", Selector: selector.Selector{AccessibilityID: "x"}}},
		},
		{
			name:     "assert rejects target",
			in:       Action{Op: OpAssert, Target: &Target{Ref: "snap_0001:1"}, Predicate: &Predicate{Kind: "visible", Selector: selector.Selector{AccessibilityID: "x"}}},
			wantCode: errcode.InvalidInput,
		},

		// unknown op
		{
			name:     "unknown op returns INVALID_INPUT",
			in:       Action{Op: "pinch"},
			wantCode: errcode.InvalidInput,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a := tc.in
			err := a.Normalize()
			if tc.wantCode == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if tc.check != nil {
					tc.check(t, a)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error %s, got nil", tc.wantCode)
			}
			if got := errcode.CodeOf(err); got != tc.wantCode {
				t.Fatalf("got error code %s (%v), want %s", got, err, tc.wantCode)
			}
		})
	}
}

func TestJSONPresenceAndNulls(t *testing.T) {
	const tgt = `{"selector":{"role":"button"}}`
	bad := []string{
		`{"action":"tap"}`, // unknown member
		`{"op":"tap","target":` + tgt + `,"secretEnv":""}`,
		`{"op":"tap","target":` + tgt + `,"direction":""}`,
		`{"op":"tap","target":` + tgt + `,"inputMode":""}`,
		`{"op":"tap","target":` + tgt + `,"forwardSwipe":""}`,
		`{"op":"fill","target":` + tgt + `,"text":"x","inputMode":""}`,
		`{"op":"navigate","direction":"next","target":` + tgt + `,"forwardSwipe":""}`,
		`{"op":"tap","target":` + tgt + `,"key":""}`,
		`{"op":"tap","target":` + tgt + `,"appId":""}`,
		`{"op":"tap","target":` + tgt + `,"repeat":0}`,
		`{"op":"tap","target":` + tgt + `,"text":null}`,
		`{"op":"tap","target":` + tgt + `,"timeoutMs":null}`,
		`{"op":"tap","target":null}`,
		`{"op":"tap","target":{"ref":""}}`,
		`{"op":"tap","target":{"ref":"","selector":{"role":"button"}}}`,
		`{"op":"tap","target":{"ref":null,"selector":{"role":"button"}}}`,
		`{"op":"fill","target":` + tgt + `,"text":"x","secretEnv":""}`,
	}
	for _, js := range bad {
		var a Action
		err := json.Unmarshal([]byte(js), &a)
		if err == nil {
			err = a.Normalize()
		}
		var ee *errcode.Error
		if !errors.As(err, &ee) || ee.Code != errcode.InvalidInput {
			t.Errorf("%s: want INVALID_INPUT, got %v", js, err)
		}
	}
	good := []string{
		`{"op":"tap","target":` + tgt + `}`,
		`{"op":"fill","target":` + tgt + `,"text":""}`,
		`{"op":"swipe","direction":"left"}`,
		`{"op":"press_dpad","key":"UP","repeat":2}`,
	}
	for _, js := range good {
		var a Action
		if err := json.Unmarshal([]byte(js), &a); err != nil {
			t.Fatalf("%s: %v", js, err)
		}
		if err := a.Normalize(); err != nil {
			t.Errorf("%s: %v", js, err)
		}
	}
}

func TestGoBuiltActionsKeepNonZeroRule(t *testing.T) {
	a := Action{Op: OpTap, Target: &Target{Ref: "e1"}, Direction: ""}
	if err := a.Normalize(); err != nil {
		t.Fatal(err)
	}
	a = Action{Op: OpTap, Target: &Target{Ref: "e1"}, Direction: "left"}
	if err := a.Normalize(); err == nil {
		t.Fatal("non-zero direction on tap must be rejected")
	}
}
