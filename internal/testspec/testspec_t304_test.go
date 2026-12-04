package testspec

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const t304Head = `schemaVersion: 1
name: T
status: validated
platforms: [android]
app:
  android: com.example.app
steps:
  - id: a
    assert:
      predicate:
        kind: exists
        selector:
          accessibilityId: x
`

func t304Test(t *testing.T, steps string) (string, *Test, error) {
	t.Helper()
	dir := t.TempDir()
	for _, f := range []string{"a.png", "media/b.mp4"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "t.fahis.yaml")
	if err := os.WriteFile(path, []byte(t304Head+steps), 0o644); err != nil {
		t.Fatal(err)
	}
	test, err := ParseFile(path, "")
	return dir, test, err
}

func TestNewOpsParseAndExpand(t *testing.T) {
	dir, test, err := t304Test(t, `  - id: link
    open_link:
      url: "exp+labsni://expo-development-client/?url=http%3A%2F%2F10.0.2.2%3A8082&disableOnboarding=1"
  - id: key
    press_key: {key: backspace, repeat: 3}
  - id: erase
    erase_text:
      target: {selector: {accessibilityId: name}}
      chars: 5
  - id: erase_all
    erase_text:
      target: {selector: {accessibilityId: name}}
  - id: clear
    clear_state: {}
  - id: media
    add_media:
      files: [a.png, media/b.mp4]
  - id: relaunch
    launch:
      appId: $app
      clearState: true
      permissions: {location: allow, notifications: deny}
`)
	if err != nil {
		t.Fatal(err)
	}
	if abs, _ := filepath.Abs(dir); test.Dir != abs {
		t.Fatalf("Dir = %q, want %q", test.Dir, abs)
	}
	steps, _, err := test.Expand(driver.Android)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]action.Action{}
	for _, s := range steps {
		by[s.ID] = s.Action
	}
	if a := by["link"]; a.Op != action.OpOpenLink || a.AppID != "com.example.app" || !strings.HasPrefix(a.URL, "exp+labsni://") {
		t.Errorf("open_link = %+v", a)
	}
	if a := by["clear"]; a.Op != action.OpClearState || a.AppID != "com.example.app" {
		t.Errorf("clear_state = %+v", a)
	}
	if a := by["key"]; a.Key != "backspace" || *a.Repeat != 3 {
		t.Errorf("press_key = %+v", a)
	}
	if a := by["erase"]; a.Op != action.OpEraseText || *a.Chars != 5 {
		t.Errorf("erase_text = %+v", a)
	}
	if a := by["erase_all"]; a.Chars != nil {
		t.Errorf("erase_text without chars = %+v", a)
	}
	abs, _ := filepath.Abs(dir)
	if a := by["media"]; len(a.Files) != 2 || a.Files[0] != filepath.Join(abs, "a.png") || a.Files[1] != filepath.Join(abs, "media", "b.mp4") {
		t.Errorf("add_media = %+v", a)
	}
	if a := by["relaunch"]; !*a.ClearState || a.Permissions["location"] != "allow" || a.Permissions["notifications"] != "deny" {
		t.Errorf("launch = %+v", a)
	}
}

func TestAddMediaConfinement(t *testing.T) {
	for _, bad := range []string{"../x.jpg", "/etc/hosts.png", "missing.png", "a.exe", "media"} {
		_, _, err := t304Test(t, "  - id: media\n    add_media:\n      files: ["+bad+"]\n")
		if errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("%q: err = %v, want INVALID_INPUT", bad, err)
		}
	}
	dir := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "x.jpg"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	path := filepath.Join(dir, "t.fahis.yaml")
	if err := os.WriteFile(path, []byte(t304Head+"  - id: media\n    add_media:\n      files: [link/x.jpg]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseFile(path, ""); errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "media") {
		t.Fatalf("symlink out: %v", err)
	}
}

func TestAddMediaWithoutFilePath(t *testing.T) {
	test, err := Parse([]byte(t304Head+"  - id: media\n    add_media:\n      files: [a.png]\n"), "bytes")
	if err != nil {
		t.Fatalf("Parse of bytes must still work: %v", err)
	}
	_, _, err = test.Expand(driver.Android)
	if errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "add_media needs a test file path") || !strings.Contains(err.Error(), "media") {
		t.Fatalf("Expand: %v", err)
	}
}

func TestNewOpsRejectedShapes(t *testing.T) {
	for name, steps := range map[string]string{
		"open_link bad scheme":        "  - id: s\n    open_link: {url: 'file:///x'}\n",
		"open_link space":             "  - id: s\n    open_link: {url: 'https://e.com/a b'}\n",
		"open_link no url":            "  - id: s\n    open_link: {appId: $app}\n",
		"press_key f1":                "  - id: s\n    press_key: {key: f1}\n",
		"erase chars 0":               "  - id: s\n    erase_text: {target: {selector: {accessibilityId: n}}, chars: 0}\n",
		"erase chars 1001":            "  - id: s\n    erase_text: {target: {selector: {accessibilityId: n}}, chars: 1001}\n",
		"permission bluetooth":        "  - id: s\n    launch: {appId: $app, permissions: {bluetooth: allow}}\n",
		"permission maybe":            "  - id: s\n    launch: {appId: $app, permissions: {location: maybe}}\n",
		"11 files":                    "  - id: s\n    add_media: {files: [a.png,a.png,a.png,a.png,a.png,a.png,a.png,a.png,a.png,a.png,a.png]}\n",
		"clear_state other app field": "  - id: s\n    clear_state: {url: 'https://e.com'}\n",
	} {
		if _, _, err := t304Test(t, steps); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("%s: err = %v, want INVALID_INPUT", name, err)
		}
	}
	// A finally step stays terminate / press_dpad only.
	if _, _, err := t304Test(t, "finally:\n  - id: f\n    clear_state: {}\n"); err == nil {
		t.Error("clear_state in finally accepted")
	}
}

func TestSchemaAcceptsNewOps(t *testing.T) {
	schema := compileSchema(t)
	valid := t304Head + `  - id: l
    open_link: {url: "https://e.com", appId: x}
  - id: k
    press_key: {key: enter}
  - id: e
    erase_text: {target: {selector: {accessibilityId: n}}, chars: 2}
  - id: c
    clear_state: {}
  - id: m
    add_media: {files: [a.png]}
  - id: r
    launch: {appId: x, clearState: true, permissions: {camera: allow}}
`
	check := func(doc string) error {
		js, _, err := yamlToJSON([]byte(doc), "doc")
		if err != nil {
			t.Fatal(err)
		}
		v, err := jsonschema.UnmarshalJSON(bytes.NewReader(js))
		if err != nil {
			t.Fatal(err)
		}
		return schema.Validate(v)
	}
	if err := check(valid); err != nil {
		t.Fatalf("schema rejects valid new ops: %v", err)
	}
	for _, bad := range []string{
		"  - id: k\n    press_key: {key: f1}\n",
		"  - id: l\n    open_link: {appId: x}\n",
		"  - id: m\n    add_media: {files: []}\n",
		"  - id: r\n    launch: {appId: x, permissions: {bluetooth: allow}}\n",
		"  - id: e\n    erase_text: {target: {selector: {accessibilityId: n}}, chars: 0}\n",
	} {
		if check(t304Head+bad) == nil {
			t.Errorf("schema accepts %q", bad)
		}
	}
}
