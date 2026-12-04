package parity

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// raField reads a ResolvedAction field by its Go name through JSON (URL, Chars, Files, Permissions, ClearState
// are added by T304), so this file compiles before T304.
// dispatched returns the executed actions of kind k on the first device.
func dispatched(op *opener, k string) []driver.ResolvedAction {
	var out []driver.ResolvedAction
	for _, ra := range op.device(0).actions() {
		if string(ra.Kind) == k {
			out = append(out, ra)
		}
	}
	return out
}

const okAssert = "  - id: ok\n    assert:\n      predicate:\n        kind: visible\n        selector: {resourceId: field}\n"

func paritySceen() func(state) []el {
	return screen(el{id: "field", text: "مرحبا بالعالم", editable: true, bounds: [4]int{40, 200, 1040, 320}})
}

// TestQAParityActions — REQUEST item 2, the Maestro actions Fahis lacked (PLAN § B, T304 contract). Device-free:
// the YAML parses, validates, needs the right capability, obeys the app allowlist, and dispatches the right
// resolved action. The device behaviour is proved live in tests/e2e/qa_parity_test.go.
func TestQAParityActions(t *testing.T) {
	t.Run("parity item2 — open_link dispatches the whole URL to the app", func(t *testing.T) {
		op := newOpener(paritySceen())
		tr := runSteps(t, options(t, op), "", "  - id: link\n    open_link: {url: \"fahisdemo://parity?a=1&b=2&q=%D8%B3\"}\n"+okAssert)
		mustPass(t, tr)
		got := dispatched(op, "open_link")
		if len(got) != 1 || got[0].URL != "fahisdemo://parity?a=1&b=2&q=%D8%B3" || string(got[0].TargetApp) != appID {
			t.Fatalf("open_link dispatched %+v", got)
		}
	})

	t.Run("parity item2 — press_key enter/back/home/backspace/tab/search with repeat", func(t *testing.T) {
		op := newOpener(paritySceen())
		steps := ""
		for _, k := range []string{"enter", "back", "home", "backspace", "tab", "search"} {
			steps += "  - id: k-" + k + "\n    press_key: {key: " + k + "}\n"
		}
		steps += "  - id: k-rep\n    press_key: {key: backspace, repeat: 3}\n"
		mustPass(t, runSteps(t, options(t, op), "", steps+okAssert))
		got := dispatched(op, string(driver.KindPressKey))
		var keys []string
		for _, ra := range got {
			keys = append(keys, ra.Key)
		}
		want := "ENTER BACK HOME DEL TAB SEARCH DEL"
		if strings.Join(keys, " ") != want {
			t.Errorf("keys %v, want %s", keys, want)
		}
		if n := len(got); n == 7 && got[6].Repeat != 3 {
			t.Errorf("repeat = %d, want 3", got[6].Repeat)
		}
	})

	t.Run("parity item2 — erase_text all and by chars", func(t *testing.T) {
		op := newOpener(paritySceen())
		mustPass(t, runSteps(t, options(t, op), "",
			"  - id: e1\n    erase_text: {target: {selector: {resourceId: field}}, chars: 6}\n"+
				"  - id: e2\n    erase_text: {target: {selector: {resourceId: field}}}\n"+okAssert))
		got := dispatched(op, "erase_text")
		if len(got) != 2 || got[0].Chars != 6 || got[1].Chars != 0 {
			t.Fatalf("erase_text dispatched %+v", got)
		}
		if got[0].Locator.ResourceID != "field" {
			t.Errorf("erase_text resolved %q, want field", got[0].Locator.ResourceID)
		}
		// erase_text needs a fillable element
		op = newOpener(screen(el{id: "label", text: "نص", bounds: [4]int{40, 200, 1040, 320}}, el{id: "field", editable: true, bounds: [4]int{40, 400, 1040, 520}}))
		tr := runSteps(t, options(t, op), "", "  - id: e\n    erase_text: {target: {selector: {resourceId: label}}}\n"+okAssert)
		if tr.Result == "passed" {
			t.Errorf("erase_text on a non-editable element passed:\n%s", dump(tr))
		}
	})

	t.Run("parity item2 — clear_state, stopApp (terminate) and launch with clearState/permissions", func(t *testing.T) {
		op := newOpener(paritySceen())
		mustPass(t, runSteps(t, options(t, op), "",
			"  - id: cs\n    clear_state: {}\n"+
				"  - id: stop\n    terminate: {appId: \"$app\"}\n"+
				"  - id: start\n    launch: {appId: \"$app\", clearState: true, permissions: {photos: allow, location: deny, notifications: allow}}\n"+okAssert))
		if got := dispatched(op, "clear_state"); len(got) != 1 || string(got[0].TargetApp) != appID {
			t.Errorf("clear_state dispatched %+v", got)
		}
		if got := dispatched(op, string(driver.KindTerminate)); len(got) != 1 {
			t.Errorf("terminate dispatched %+v", got)
		}
		got := dispatched(op, string(driver.KindLaunch))
		if len(got) != 1 || !got[0].ClearState {
			t.Fatalf("launch dispatched %+v", got)
		}
		perms := got[0].Permissions
		if perms["photos"] != "allow" || perms["location"] != "deny" || perms["notifications"] != "allow" {
			t.Errorf("launch permissions %v", perms)
		}
	})

	t.Run("parity item2 — add_media resolves files inside the test folder", func(t *testing.T) {
		dir := t.TempDir()
		write(t, dir, "media/one.png", string(onePixelPNG))
		write(t, dir, "media/clip.MP4", "x")
		p := write(t, dir, "qa.fahis.yaml", head("")+"  - id: m\n    add_media: {files: [media/one.png, media/clip.MP4]}\n"+okAssert)
		op := newOpener(paritySceen())
		res := runFiles(t, options(t, op), p)
		mustPass(t, &res.Tests[0])
		got := dispatched(op, "add_media")
		if len(got) != 1 {
			t.Fatalf("add_media dispatched %+v", got)
		}
		// T325: Files are slash-separated names relative to MediaRoot, the test's folder (absolute).
		root, _ := filepath.EvalSymlinks(got[0].MediaRoot)
		want, _ := filepath.EvalSymlinks(dir)
		if root != want || len(got[0].Files) != 2 || got[0].Files[0] != "media/one.png" || got[0].Files[1] != "media/clip.MP4" {
			t.Errorf("media root %q files %v, want root %s and [media/one.png media/clip.MP4]", got[0].MediaRoot, got[0].Files, dir)
		}
	})

	t.Run("parity item2 — add_media refuses paths outside the folder, bad types and too many files", func(t *testing.T) {
		outer := t.TempDir()
		dir := filepath.Join(outer, "tests")
		write(t, outer, "secret.png", "x")
		write(t, dir, "a.txt", "x")
		write(t, dir, "ok.png", "x")
		cases := map[string]string{
			"parent":    "[../secret.png]",
			"absolute":  "[" + filepath.Join(outer, "secret.png") + "]",
			"extension": "[a.txt]",
			"missing":   "[nope.png]",
			"empty":     "[]",
			"too many":  "[ok.png, ok.png, ok.png, ok.png, ok.png, ok.png, ok.png, ok.png, ok.png, ok.png, ok.png]",
		}
		for name, files := range cases {
			p := write(t, dir, "qa.fahis.yaml", head("")+"  - id: m\n    add_media: {files: "+files+"}\n"+okAssert)
			op := newOpener(paritySceen())
			res, err := runFilesErr(t, options(t, op), p)
			if err != nil && unknownKey(err.Error()) {
				t.Errorf("%s: refused only as an unknown key: %v", name, err)
			}
			if err == nil && res.Tests[0].Result == "passed" {
				t.Errorf("%s: add_media %s was accepted", name, files)
			}
			if len(op.devices) > 0 && len(dispatched(op, "add_media")) > 0 {
				t.Errorf("%s: add_media dispatched", name)
			}
		}
	})

	t.Run("parity item2 — open_link refuses unsafe or malformed URLs", func(t *testing.T) {
		for _, u := range []string{"javascript:alert(1)", "file:///etc/hosts", "content://x/y", "intent://x#Intent;end", "data:text/plain,a", "no-scheme", "fahis demo://x", "fahisdemo://a\tb"} {
			mustBeInvalid(t, "", "  - id: l\n    open_link: {url: \""+strings.ReplaceAll(u, "\t", "\\t")+"\"}\n"+okAssert, "open_link")
		}
		mustBeInvalid(t, "", "  - id: l\n    open_link: {url: \"x://"+strings.Repeat("a", 2048)+"\"}\n"+okAssert, "open_link")
	})

	t.Run("parity item2 — bounds and field checks", func(t *testing.T) {
		bad := map[string]string{
			"unknown key":      "  - id: k\n    press_key: {key: volume_up}\n",
			"repeat 21":        "  - id: k\n    press_key: {key: enter, repeat: 21}\n",
			"repeat 0":         "  - id: k\n    press_key: {key: enter, repeat: 0}\n",
			"chars 0":          "  - id: e\n    erase_text: {target: {selector: {resourceId: field}}, chars: 0}\n",
			"chars 1001":       "  - id: e\n    erase_text: {target: {selector: {resourceId: field}}, chars: 1001}\n",
			"erase no target":  "  - id: e\n    erase_text: {chars: 3}\n",
			"permission name":  "  - id: l\n    launch: {appId: \"$app\", permissions: {bluetooth: allow}}\n",
			"permission value": "  - id: l\n    launch: {appId: \"$app\", permissions: {camera: maybe}}\n",
			"stray field":      "  - id: k\n    press_key: {key: enter, url: \"x://y\"}\n",
		}
		for name, s := range bad {
			if msg := refusal(t, "", s+okAssert); msg == "" || unknownKey(msg) {
				t.Errorf("%s: accepted, or refused only as an unknown key: %q", name, msg)
			}
		}
	})

	t.Run("parity item2 — new ops obey the app allowlist", func(t *testing.T) {
		for _, s := range []string{
			"  - id: x\n    open_link: {url: \"x://y\", appId: com.other.app}\n",
			"  - id: x\n    clear_state: {appId: com.other.app}\n",
			"  - id: x\n    launch: {appId: com.other.app, clearState: true}\n",
		} {
			op := newOpener(paritySceen())
			res, err := runFilesErr(t, options(t, op), write(t, t.TempDir(), "qa.fahis.yaml", head("")+s+okAssert))
			if err != nil && (unknownKey(err.Error()) || !strings.Contains(err.Error(), "allow")) {
				t.Errorf("refusal is not the app allowlist: %v", err)
			}
			if err == nil {
				tr := &res.Tests[0]
				if tr.Result == "passed" {
					t.Errorf("not-allowed app passed: %s", s)
				}
				if len(op.devices) > 0 && len(op.device(0).actions()) > 0 {
					t.Errorf("an action was dispatched for a not-allowed app: %s\n%s", s, dump(op.device(0).actions()))
				}
			}
		}
	})

	t.Run("parity item2 — a missing capability fails before dispatch", func(t *testing.T) {
		for k, s := range map[string]string{
			"deep_link":   "  - id: x\n    open_link: {url: \"x://y\"}\n",
			"key_press":   "  - id: x\n    press_key: {key: enter}\n",
			"media_push":  "  - id: x\n    add_media: {files: [one.png]}\n",
			"permissions": "  - id: x\n    launch: {appId: \"$app\", permissions: {camera: allow}}\n",
		} {
			dir := t.TempDir()
			write(t, dir, "one.png", string(onePixelPNG))
			op := &opener{newDev: func(int) *device {
				c := allCaps()
				c[driver.CapabilityName(k)] = driver.Unsupported("qa: not on this target")
				return &device{scene: paritySceen(), caps: c}
			}}
			res, err := runFilesErr(t, options(t, op), write(t, dir, "qa.fahis.yaml", head("")+s+okAssert))
			if err != nil {
				if !strings.Contains(err.Error(), string(errcode.UnsupportedCapability)) {
					t.Errorf("%s unsupported: refused for another reason: %v", k, err)
				}
				continue // refused before the run with UNSUPPORTED_CAPABILITY: acceptable
			}
			tr := &res.Tests[0]
			if tr.Result == "passed" || !strings.Contains(dump(tr), string(errcode.UnsupportedCapability)) {
				t.Errorf("%s unsupported: want UNSUPPORTED_CAPABILITY, got\n%s", k, dump(tr))
			}
			if len(op.devices) > 0 && len(op.device(0).actions()) > 0 {
				t.Errorf("%s unsupported: an action was dispatched", k)
			}
		}
	})
}
