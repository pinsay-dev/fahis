package action

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/snapshot"
)

func TestNormalizeNewOps(t *testing.T) {
	many := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = "a.png"
		}
		return out
	}
	const app = "com.example.app"
	tests := []struct {
		name string
		in   Action
		bad  bool
	}{
		{"open_link ok", Action{Op: OpOpenLink, URL: "exp+example://expo-development-client/?url=http%3A%2F%2F10.0.2.2%3A8082&x=1", AppID: app}, false},
		{"open_link https", Action{Op: OpOpenLink, URL: "https://example.com/a?b=c", AppID: app}, false},
		{"open_link no url", Action{Op: OpOpenLink, AppID: app}, true},
		{"open_link no appId", Action{Op: OpOpenLink, URL: "https://example.com"}, true},
		{"open_link no scheme", Action{Op: OpOpenLink, URL: "example.com/path", AppID: app}, true},
		{"open_link space", Action{Op: OpOpenLink, URL: "https://example.com/a b", AppID: app}, true},
		{"open_link tab", Action{Op: OpOpenLink, URL: "https://example.com/a\tb", AppID: app}, true},
		{"open_link newline", Action{Op: OpOpenLink, URL: "https://example.com/\n", AppID: app}, true},
		{"open_link NUL", Action{Op: OpOpenLink, URL: "https://example.com/\x00", AppID: app}, true},
		{"open_link file", Action{Op: OpOpenLink, URL: "file:///sdcard/x", AppID: app}, true},
		{"open_link content", Action{Op: OpOpenLink, URL: "content://x/y", AppID: app}, true},
		{"open_link javascript", Action{Op: OpOpenLink, URL: "javascript:alert(1)", AppID: app}, true},
		{"open_link intent", Action{Op: OpOpenLink, URL: "intent://x#Intent;end", AppID: app}, true},
		{"open_link data", Action{Op: OpOpenLink, URL: "data:text/plain,hi", AppID: app}, true},
		{"open_link upper scheme", Action{Op: OpOpenLink, URL: "FILE:///x", AppID: app}, true},
		{"open_link too long", Action{Op: OpOpenLink, URL: "https://e.com/" + strings.Repeat("a", MaxURLBytes), AppID: app}, true},
		{"open_link rejects key", Action{Op: OpOpenLink, URL: "https://e.com", AppID: app, Key: "enter"}, true},

		{"press_key enter", Action{Op: OpPressKey, Key: "enter"}, false},
		{"press_key backspace repeat", Action{Op: OpPressKey, Key: "backspace", Repeat: intPtr(20)}, false},
		{"press_key f1", Action{Op: OpPressKey, Key: "f1"}, true},
		{"press_key uppercase", Action{Op: OpPressKey, Key: "ENTER"}, true},
		{"press_key empty", Action{Op: OpPressKey}, true},
		{"press_key repeat 0", Action{Op: OpPressKey, Key: "tab", Repeat: intPtr(0)}, true},
		{"press_key repeat 21", Action{Op: OpPressKey, Key: "tab", Repeat: intPtr(21)}, true},
		{"press_dpad rejects enter", Action{Op: OpPressDPad, Key: "enter"}, true},

		{"erase_text ok", Action{Op: OpEraseText, Target: selTarget("input")}, false},
		{"erase_text chars 1", Action{Op: OpEraseText, Target: selTarget("input"), Chars: intPtr(1)}, false},
		{"erase_text chars 1000", Action{Op: OpEraseText, Target: refTarget("s:1"), Chars: intPtr(1000)}, false},
		{"erase_text chars 0", Action{Op: OpEraseText, Target: selTarget("input"), Chars: intPtr(0)}, true},
		{"erase_text chars 1001", Action{Op: OpEraseText, Target: selTarget("input"), Chars: intPtr(1001)}, true},
		{"erase_text no target", Action{Op: OpEraseText}, true},
		{"erase_text rejects text", Action{Op: OpEraseText, Target: selTarget("input"), Text: strPtr("x")}, true},

		{"clear_state ok", Action{Op: OpClearState, AppID: app}, false},
		{"clear_state no appId", Action{Op: OpClearState}, true},
		{"clear_state rejects url", Action{Op: OpClearState, AppID: app, URL: "https://e.com"}, true},

		{"launch clearState", Action{Op: OpLaunch, AppID: app, ClearState: boolPtr(true)}, false},
		{"launch permissions", Action{Op: OpLaunch, AppID: app, Permissions: map[string]string{"location": "allow", "notifications": "deny"}}, false},
		{"launch all 7 permissions", Action{Op: OpLaunch, AppID: app, Permissions: map[string]string{"location": "allow", "camera": "allow", "microphone": "deny",
			"photos": "allow", "notifications": "deny", "contacts": "allow", "calendar": "deny"}}, false},
		{"launch permission bluetooth", Action{Op: OpLaunch, AppID: app, Permissions: map[string]string{"bluetooth": "allow"}}, true},
		{"launch permission unset", Action{Op: OpLaunch, AppID: app, Permissions: map[string]string{"camera": "unset"}}, false},
		{"launch permission reset", Action{Op: OpLaunch, AppID: app, Permissions: map[string]string{"camera": "reset"}}, true},
		{"launch permission maybe", Action{Op: OpLaunch, AppID: app, Permissions: map[string]string{"location": "maybe"}}, true},
		{"launch empty permissions", Action{Op: OpLaunch, AppID: app, Permissions: map[string]string{}}, true},
		{"terminate rejects clearState", Action{Op: OpTerminate, AppID: app, ClearState: boolPtr(true)}, true},

		{"add_media ok", Action{Op: OpAddMedia, Files: []string{"a.png", "dir/b.MP4"}}, false},
		{"add_media 10 files", Action{Op: OpAddMedia, Files: many(10)}, false},
		{"add_media 11 files", Action{Op: OpAddMedia, Files: many(11)}, true},
		{"add_media none", Action{Op: OpAddMedia}, true},
		{"add_media empty string", Action{Op: OpAddMedia, Files: []string{" "}}, true},
		{"add_media rejects appId", Action{Op: OpAddMedia, Files: []string{"a.png"}, AppID: app}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a := tc.in
			err := a.Normalize()
			if tc.bad {
				if errcode.CodeOf(err) != errcode.InvalidInput {
					t.Fatalf("got %v, want INVALID_INPUT", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestNormalizeNewOpsDefaults(t *testing.T) {
	a := Action{Op: OpPressKey, Key: "enter"}
	if err := a.Normalize(); err != nil || a.Repeat == nil || *a.Repeat != 1 {
		t.Fatalf("repeat default: %v %v", err, a.Repeat)
	}
}

// Members written in JSON are remembered even when empty, so an unused member is refused.
func TestDecodeNewOpMembers(t *testing.T) {
	for in, bad := range map[string]bool{
		`{"op":"open_link","url":"https://e.com","appId":"a"}`:              false,
		`{"op":"launch","appId":"a","clearState":false}`:                    false,
		`{"op":"launch","appId":"a","permissions":{"camera":"allow"}}`:      false,
		`{"op":"launch","appId":"a","permissions":{"camera":"unset"}}`:      false,
		`{"op":"tap","target":{"ref":"s:1"},"clearState":false}`:            true,
		`{"op":"tap","target":{"ref":"s:1"},"files":[]}`:                    true,
		`{"op":"tap","target":{"ref":"s:1"},"permissions":{}}`:              true,
		`{"op":"add_media","files":[]}`:                                     true,
		`{"op":"open_link","url":"","appId":"a"}`:                           true,
		`{"op":"erase_text","target":{"ref":"s:1"},"chars":null}`:           true,
		`{"op":"press_key","key":"enter","unknown":1}`:                      true,
		`{"op":"press_key","key":"enter","url":"https://e.com"}`:            true,
		`{"op":"clear_state","appId":"a","permissions":{"camera":"allow"}}`: true,
	} {
		var a Action
		err := json.Unmarshal([]byte(in), &a)
		if err == nil {
			err = a.Normalize()
		}
		if bad != (err != nil) {
			t.Errorf("%s: err = %v, want error %v", in, err, bad)
		}
	}
}

func resolveFixture(t *testing.T) (*snapshot.Store, *snapshot.Snapshot, string) {
	t.Helper()
	store := snapshot.NewStore("sess_t304")
	input := distiller.Element{
		Role: distiller.RoleInput, ResourceID: "com.example:id/name", AccessibilityID: "name",
		Bounds: driver.Bounds{10, 10, 210, 70}, Enabled: true, Visible: true, Actions: []string{"fill"}, ParentIndex: -1, Handle: "h-in",
		Identity: distiller.Identity{Class: "android.widget.EditText", ResourceID: "com.example:id/name", Role: distiller.RoleInput},
	}
	btn := makeButton("com.example:id/go", "Go", "h-go", driver.Bounds{10, 100, 210, 160})
	fresh, err := store.Capture(testObs("en-US", "ltr"), []distiller.Element{input, btn})
	if err != nil {
		t.Fatal(err)
	}
	return store, fresh, fresh.Elements[0].Ref
}

func TestResolveNewOps(t *testing.T) {
	store, fresh, inputRef := resolveFixture(t)
	btnRef := fresh.Elements[1].Ref
	res := func(a Action, p Policy) (driver.ResolvedAction, error) { return Resolve(a, fresh, store, fresh, p) }

	t.Run("open_link", func(t *testing.T) {
		ra, err := res(Action{Op: OpOpenLink, URL: "https://e.com/x", AppID: "com.example.app"}, appPolicy)
		if err != nil || ra.Kind != driver.KindOpenLink || ra.URL != "https://e.com/x" || ra.TargetApp != "com.example.app" {
			t.Fatalf("%+v %v", ra, err)
		}
	})
	t.Run("press_key", func(t *testing.T) {
		for key, want := range map[string]string{"enter": "ENTER", "back": "BACK", "home": "HOME", "backspace": "DEL", "tab": "TAB", "search": "SEARCH"} {
			ra, err := res(Action{Op: OpPressKey, Key: key, Repeat: intPtr(2)}, appPolicy)
			if err != nil || ra.Kind != driver.KindPressKey || ra.Key != want || ra.Repeat != 2 {
				t.Fatalf("%s: %+v %v", key, ra, err)
			}
		}
	})
	t.Run("erase_text", func(t *testing.T) {
		ra, err := res(Action{Op: OpEraseText, Target: refTarget(inputRef), Chars: intPtr(4)}, appPolicy)
		if err != nil || ra.Kind != driver.KindEraseText || ra.Chars != 4 || ra.Handle != "h-in" {
			t.Fatalf("%+v %v", ra, err)
		}
		ra, err = res(Action{Op: OpEraseText, Target: refTarget(inputRef)}, appPolicy)
		if err != nil || ra.Chars != 0 {
			t.Fatalf("%+v %v", ra, err)
		}
		if _, err := res(Action{Op: OpEraseText, Target: refTarget(btnRef)}, appPolicy); errcode.CodeOf(err) != errcode.PreconditionFailed {
			t.Fatalf("button: %v, want PRECONDITION_FAILED", err)
		}
	})
	t.Run("clear_state", func(t *testing.T) {
		ra, err := res(Action{Op: OpClearState, AppID: "com.example.app"}, appPolicy)
		if err != nil || ra.Kind != driver.KindClearState || ra.TargetApp != "com.example.app" {
			t.Fatalf("%+v %v", ra, err)
		}
	})
	t.Run("launch extended", func(t *testing.T) {
		ra, err := res(Action{Op: OpLaunch, AppID: "com.example.app", ClearState: boolPtr(true), Permissions: map[string]string{"camera": "deny"}}, appPolicy)
		if err != nil || !ra.ClearState || ra.Permissions["camera"] != "deny" {
			t.Fatalf("%+v %v", ra, err)
		}
	})
	t.Run("add_media", func(t *testing.T) {
		root := t.TempDir()
		ra, err := res(Action{Op: OpAddMedia, MediaRoot: root, Files: []string{"a.png"}}, appPolicy)
		if err != nil || ra.Kind != driver.KindAddMedia || ra.MediaRoot != root || len(ra.Files) != 1 || ra.Files[0] != "a.png" {
			t.Fatalf("%+v %v", ra, err)
		}
		if _, err := res(Action{Op: OpAddMedia, Files: []string{"a.png"}}, appPolicy); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Fatalf("no folder: %v", err)
		}
		if _, err := res(Action{Op: OpAddMedia, MediaRoot: root, Files: []string{filepath.Join(root, "a.png")}}, appPolicy); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Fatalf("absolute name: %v", err)
		}
	})
	t.Run("policy", func(t *testing.T) {
		for _, a := range []Action{
			{Op: OpOpenLink, URL: "https://e.com", AppID: "com.evil.app"},
			{Op: OpClearState, AppID: "com.evil.app"},
			{Op: OpLaunch, AppID: "com.evil.app", ClearState: boolPtr(true)},
		} {
			if _, err := res(a, appPolicy); errcode.CodeOf(err) != errcode.PolicyDenied {
				t.Errorf("%s: %v, want POLICY_DENIED", a.Op, err)
			}
		}
		// Input ops act on the foreground app, which must be allowed.
		for _, a := range []Action{
			{Op: OpPressKey, Key: "enter"},
			{Op: OpEraseText, Target: refTarget(inputRef)},
		} {
			if _, err := res(a, Policy{AllowedApps: []string{"com.other"}}); errcode.CodeOf(err) != errcode.PolicyDenied {
				t.Errorf("%s: %v, want POLICY_DENIED", a.Op, err)
			}
		}
	})
}

func TestConfineMedia(t *testing.T) {
	dir := t.TempDir()
	write := func(rel string, n int) {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.png", 10)
	write("media/b.MP4", 10)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "x.jpg"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	if err := os.Mkdir(filepath.Join(dir, "d.png"), 0o755); err != nil {
		t.Fatal(err)
	}

	root, got, err := ConfineMedia(dir, []string{"a.png", "media/b.MP4"})
	if err != nil || root != dir || len(got) != 2 || got[0] != "a.png" || got[1] != "media/b.MP4" {
		t.Fatalf("%v %v %v", root, got, err)
	}
	for _, bad := range []string{"../x.jpg", filepath.Join(outside, "x.jpg"), "link/x.jpg", "missing.png", "a.exe", "d.png", "media/../../x.jpg"} {
		if _, _, err := ConfineMedia(dir, []string{bad}); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("%q: %v, want INVALID_INPUT", bad, err)
		}
	}
	if _, _, err := ConfineMedia("", []string{"a.png"}); errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "add_media needs a test file path") {
		t.Errorf("empty dir: %v", err)
	}
}

func TestConfineMediaSizeLimit(t *testing.T) {
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "big.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(MaxMediaBytes + 1); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if _, _, err := ConfineMedia(dir, []string{"big.mp4"}); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("got %v, want INVALID_INPUT", err)
	}
}

func TestNormalizeSwipeUntil(t *testing.T) {
	sel := selector.Selector{Atom: selector.Atom{AccessibilityID: "goal"}}
	until := func() *SwipeUntil { return &SwipeUntil{Selector: sel} }
	n := func(v int) *int { return &v }
	f := func(v bool) *bool { return &v }
	tests := []struct {
		name string
		in   Action
		bad  bool
	}{
		{"until", Action{Op: OpSwipe, Direction: "up", Until: until()}, false},
		{"until fully false, maxSwipes 50", Action{Op: OpSwipe, Direction: "up", Until: &SwipeUntil{Selector: sel, Fully: f(false)}, MaxSwipes: n(50)}, false},
		{"maxSwipes 1", Action{Op: OpSwipe, Direction: "up", Until: until(), MaxSwipes: n(1)}, false},
		{"maxSwipes without until", Action{Op: OpSwipe, Direction: "up", MaxSwipes: n(3)}, true},
		{"maxSwipes 51", Action{Op: OpSwipe, Direction: "up", Until: until(), MaxSwipes: n(51)}, true},
		{"maxSwipes 0", Action{Op: OpSwipe, Direction: "up", Until: until(), MaxSwipes: n(0)}, true},
		{"invalid selector", Action{Op: OpSwipe, Direction: "up", Until: &SwipeUntil{}}, true},
		{"until on tap", Action{Op: OpTap, Target: &Target{Selector: &sel}, Until: until()}, true},
		{"maxSwipes on tap", Action{Op: OpTap, Target: &Target{Selector: &sel}, MaxSwipes: n(3)}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a := tc.in
			err := a.Normalize()
			if tc.bad {
				if errcode.CodeOf(err) != errcode.InvalidInput {
					t.Fatalf("err = %v, want INVALID_INPUT", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if a.Until.Fully == nil {
				t.Fatal("Fully not defaulted")
			}
			if tc.in.Until.Fully == nil && (!*a.Until.Fully || tc.in.Until.Fully != nil) {
				t.Fatalf("Fully = %v (caller's %v), want default true and the caller's until untouched", *a.Until.Fully, tc.in.Until.Fully)
			}
			if tc.in.MaxSwipes == nil && *a.MaxSwipes != DefaultMaxSwipes {
				t.Fatalf("MaxSwipes = %d, want %d", *a.MaxSwipes, DefaultMaxSwipes)
			}
		})
	}
}

func TestSwipeUntilFromJSON(t *testing.T) {
	var a Action
	if err := json.Unmarshal([]byte(`{"op":"swipe","direction":"up","until":{"selector":{"accessibilityId":"g"}},"maxSwipes":4}`), &a); err != nil {
		t.Fatal(err)
	}
	if err := a.Normalize(); err != nil || *a.MaxSwipes != 4 || !*a.Until.Fully {
		t.Fatalf("err %v, action %+v", err, a)
	}
	var b Action
	if err := json.Unmarshal([]byte(`{"op":"swipe","direction":"up","until":{"selector":{"accessibilityId":"g"},"bogus":1}}`), &b); err == nil {
		t.Fatal("unknown member of until accepted")
	}
}
