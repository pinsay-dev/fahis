package android

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const t304App = "dev.pinsay.fahis.demo.nativeapp"

// shellArgs returns the arguments after "-s SERIAL" of every recorded adb call.
func shellArgs(calls [][]string) [][]string {
	var out [][]string
	for _, c := range calls {
		out = append(out, c[2:])
	}
	return out
}

func newT304Driver(handler func(args []string) ([]byte, []byte, error)) (*Driver, *driverFakeRunner) {
	r := &driverFakeRunner{handler: func(_ context.Context, args []string) ([]byte, []byte, error) {
		if handler == nil {
			return nil, nil, nil
		}
		return handler(args)
	}}
	return New(Config{ADB: NewADB("adb", r), Serial: "emulator-5580", AppID: t304App}), r
}

func TestExecOpenLink(t *testing.T) {
	const url = "exp+example://expo-development-client/?url=http%3A%2F%2F10.0.2.2%3A8082&disableOnboarding=1"
	d, r := newT304Driver(nil)
	if _, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindOpenLink, TargetApp: t304App, URL: url}); err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"shell", "am start -W -a android.intent.action.VIEW -d '" + url + "' " + t304App}}
	if got := shellArgs(r.allCalls()); !reflect.DeepEqual(got, want) {
		t.Fatalf("calls = %q, want %q", got, want)
	}
}

func TestExecOpenLinkEscapesQuote(t *testing.T) {
	d, r := newT304Driver(nil)
	if _, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindOpenLink, TargetApp: t304App, URL: "app://x?q=it's"}); err != nil {
		t.Fatal(err)
	}
	want := `am start -W -a android.intent.action.VIEW -d 'app://x?q=it'\''s' ` + t304App
	if got := shellArgs(r.allCalls()); len(got) != 1 || got[0][1] != want {
		t.Fatalf("calls = %q, want %q", got, want)
	}
}

func TestExecOpenLinkErrorOutput(t *testing.T) {
	const url = "app://secret-token"
	for _, out := range []string{
		"Starting: Intent { act=android.intent.action.VIEW dat=app://secret-token }\nError: Activity not started, unable to resolve Intent",
		"Warning: Activity not started, its current task has been brought to the front",
	} {
		d, _ := newT304Driver(func([]string) ([]byte, []byte, error) { return []byte(out), nil, nil })
		res, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindOpenLink, TargetApp: t304App, URL: url})
		if errcode.CodeOf(err) != errcode.DriverError {
			t.Fatalf("%q: err = %v, want DRIVER_ERROR", out, err)
		}
		if strings.Contains(err.Error(), url) {
			t.Errorf("error repeats the URL: %v", err)
		}
		if res.Outcome != driver.OutcomeFailed {
			t.Errorf("outcome = %q, want failed", res.Outcome)
		}
	}
	d, _ := newT304Driver(func([]string) ([]byte, []byte, error) {
		return []byte("Error: Activity not started, unable to resolve Intent { dat=" + url + " }"), nil, nil
	})
	_, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindOpenLink, TargetApp: t304App, URL: url})
	if err == nil || !strings.Contains(err.Error(), "Activity not started") || strings.Contains(err.Error(), url) {
		t.Fatalf("err = %v", err)
	}
}

func TestExecPressKeyCodes(t *testing.T) {
	var mu sync.Mutex
	var codes []int
	uia2, _ := newDriverTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/wd/hub/session/sess-1/appium/device/press_keycode" {
			var body struct {
				Keycode int `json:"keycode"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			codes = append(codes, body.Keycode)
			mu.Unlock()
			writeUIA2JSON(w, nil)
			return
		}
		http.NotFound(w, r)
	})
	d := New(Config{ADB: NewADB("adb", &driverFakeRunner{}), Serial: "emulator-5580", UIA2: uia2})
	for _, key := range []string{"ENTER", "DEL", "TAB", "SEARCH", "BACK", "HOME", "RED", "GREEN", "YELLOW", "BLUE"} {
		if _, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindPressKey, Key: key, Repeat: 1}); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
	}
	if want := []int{66, 67, 61, 84, 4, 3, 183, 184, 185, 186}; !reflect.DeepEqual(codes, want) {
		t.Fatalf("codes = %v, want %v", codes, want)
	}
}

func TestExecPressKeyMediaRefused(t *testing.T) {
	var mu sync.Mutex
	var codes []int
	uia2, _ := newDriverTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/wd/hub/session/sess-1/appium/device/press_keycode" {
			mu.Lock()
			codes = append(codes, 1)
			mu.Unlock()
			writeUIA2JSON(w, nil)
			return
		}
		http.NotFound(w, r)
	})
	d := New(Config{ADB: NewADB("adb", &driverFakeRunner{}), Serial: "emulator-5580", UIA2: uia2})
	_, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindPressKey, Key: "MEDIA_PLAY", Repeat: 1})
	if errcode.CodeOf(err) != errcode.UnsupportedCapability {
		t.Fatalf("got %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(codes) != 0 {
		t.Fatalf("key codes sent: %v", codes)
	}
}

// eraseField is a fake UIA2 text field for erase_text: DEL removes the last rune only when the cursor was moved to
// the end by Ctrl+MOVE_END (a plain MOVE_END leaves it at the logical start, as in right-to-left text).
type eraseField struct {
	mu        sync.Mutex
	log       []string
	text      string
	focused   bool
	password  bool
	deletes   bool   // DEL really edits the text
	metaOnEnd bool   // the cursor is at the end
	hint      string // shown as the text (and showing-hint true) while the value is empty
	noShowing bool   // showing-hint is unavailable (the server refuses to read it)
	readTimes []time.Time
	keyTimes  []time.Time
}

func (f *eraseField) server(t *testing.T) *UIA2 {
	uia2, _ := newDriverTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case strings.HasSuffix(r.URL.Path, "/attribute/class"):
			writeUIA2JSON(w, "android.widget.EditText")
		case strings.HasSuffix(r.URL.Path, "/attribute/focused"):
			writeUIA2JSON(w, map[bool]string{true: "true", false: "false"}[f.focused])
		case strings.HasSuffix(r.URL.Path, "/attribute/password"):
			f.log = append(f.log, "password?")
			writeUIA2JSON(w, map[bool]string{true: "true", false: "false"}[f.password])
		case strings.HasSuffix(r.URL.Path, "/attribute/showing-hint"):
			if f.noShowing {
				http.Error(w, "unavailable", http.StatusInternalServerError)
				return
			}
			writeUIA2JSON(w, map[bool]string{true: "true", false: "false"}[f.text == "" && f.hint != ""])
		case strings.HasSuffix(r.URL.Path, "/attribute/hint"):
			writeUIA2JSON(w, f.hint)
		case strings.HasSuffix(r.URL.Path, "/element/el-1/text"):
			f.log = append(f.log, "read")
			f.readTimes = append(f.readTimes, time.Now())
			if f.text == "" {
				writeUIA2JSON(w, f.hint)
			} else {
				writeUIA2JSON(w, f.text)
			}
		case strings.HasSuffix(r.URL.Path, "/element/el-1/click"):
			f.log = append(f.log, "click")
			f.focused = true
			writeUIA2JSON(w, nil)
		case strings.HasSuffix(r.URL.Path, "/element/el-1/clear"):
			f.log = append(f.log, "clear")
			writeUIA2JSON(w, nil)
		case strings.HasSuffix(r.URL.Path, "/appium/device/press_keycode"):
			var body struct {
				Keycode   int `json:"keycode"`
				MetaState int `json:"metastate"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			entry := "key" + itoa(body.Keycode)
			if body.MetaState != 0 {
				entry += "+meta" + itoa(body.MetaState)
			}
			f.log = append(f.log, entry)
			f.keyTimes = append(f.keyTimes, time.Now())
			if body.Keycode == 123 && body.MetaState == metaCtrlOn {
				f.metaOnEnd = true
			}
			if body.Keycode == 67 && f.deletes && f.metaOnEnd && f.text != "" {
				rs := []rune(f.text)
				f.text = string(rs[:len(rs)-1])
			}
			writeUIA2JSON(w, nil)
		default:
			http.NotFound(w, r)
		}
	})
	return uia2
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestExecEraseText(t *testing.T) {
	erase := func(f *eraseField, chars int, secret bool) (driver.ActionResult, error) {
		d := New(Config{ADB: NewADB("adb", &driverFakeRunner{}), Serial: "s", UIA2: f.server(t)})
		return d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindEraseText, Handle: "el-1", Chars: chars, Secret: secret})
	}
	t.Run("without chars clears the element", func(t *testing.T) {
		f := &eraseField{text: "abc", focused: true}
		if _, err := erase(f, 0, false); err != nil {
			t.Fatal(err)
		}
		if want := []string{"clear"}; !reflect.DeepEqual(f.log, want) {
			t.Fatalf("log = %v, want %v", f.log, want)
		}
	})
	t.Run("with chars moves to the logical end with Ctrl and deletes", func(t *testing.T) {
		f := &eraseField{text: "مرحبا بالعالم", focused: true, deletes: true}
		res, err := erase(f, 3, false)
		if err != nil || res.Outcome != driver.OutcomeConfirmed {
			t.Fatalf("res = %+v err = %v", res, err)
		}
		want := []string{"password?", "read", "key123+meta4096", "key67", "key67", "key67", "read"}
		if !reflect.DeepEqual(f.log, want) {
			t.Fatalf("log = %v, want %v", f.log, want)
		}
		if f.text != "مرحبا بالع" {
			t.Fatalf("text = %q", f.text)
		}
		if len(f.readTimes) == 0 || len(f.keyTimes) == 0 {
			t.Fatalf("readTimes = %v, keyTimes = %v", f.readTimes, f.keyTimes)
		}
		if res.DispatchedAt.Before(f.readTimes[0]) {
			t.Fatalf("DispatchedAt = %v, before the first read at %v", res.DispatchedAt, f.readTimes[0])
		}
		if res.DispatchedAt.After(f.keyTimes[0]) {
			t.Fatalf("DispatchedAt = %v, after the first key at %v", res.DispatchedAt, f.keyTimes[0])
		}
	})
	t.Run("an unfocused field is clicked first, a focused one is not", func(t *testing.T) {
		f := &eraseField{text: "abc", deletes: true}
		if _, err := erase(f, 1, false); err != nil {
			t.Fatal(err)
		}
		if f.log[0] != "click" {
			t.Fatalf("log = %v, want a click first", f.log)
		}
		g := &eraseField{text: "abc", focused: true, deletes: true}
		if _, err := erase(g, 1, false); err != nil {
			t.Fatal(err)
		}
		for _, e := range g.log {
			if e == "click" {
				t.Fatalf("a focused field was clicked: %v", g.log)
			}
		}
	})
	t.Run("a delete that changed nothing is never confirmed", func(t *testing.T) {
		old := fillReadBackWait
		fillReadBackWait = 50 * time.Millisecond
		defer func() { fillReadBackWait = old }()
		f := &eraseField{text: "abc", focused: true} // DEL does nothing
		res, err := erase(f, 2, false)
		if err == nil || res.Outcome == driver.OutcomeConfirmed {
			t.Fatalf("res = %+v err = %v, want a non-confirmed outcome and an error", res, err)
		}
		if res.Outcome != driver.OutcomeFailed || errcode.CodeOf(err) != errcode.InputVerificationUnavailable {
			t.Fatalf("outcome = %q code = %v", res.Outcome, errcode.CodeOf(err))
		}
	})
	t.Run("a hint shown after the delete counts as empty", func(t *testing.T) {
		for _, noShowing := range []bool{false, true} {
			for name, chars := range map[string]int{"chars == length": 1, "chars > length": 3} {
				f := &eraseField{text: "x", hint: "Your name", focused: true, deletes: true, noShowing: noShowing}
				res, err := erase(f, chars, false)
				if err != nil || res.Outcome != driver.OutcomeConfirmed {
					t.Fatalf("%s noShowing=%v: res = %+v err = %v", name, noShowing, res, err)
				}
			}
		}
	})
	t.Run("no effect with a hint set is still failed", func(t *testing.T) {
		old := fillReadBackWait
		fillReadBackWait = 50 * time.Millisecond
		defer func() { fillReadBackWait = old }()
		for _, noShowing := range []bool{false, true} {
			f := &eraseField{text: "x", hint: "Your name", focused: true, noShowing: noShowing}
			res, err := erase(f, 1, false)
			if err == nil || res.Outcome != driver.OutcomeFailed || errcode.CodeOf(err) != errcode.InputVerificationUnavailable {
				t.Fatalf("noShowing=%v: res = %+v err = %v", noShowing, res, err)
			}
		}
	})
	t.Run("a protected field with a hint is never read", func(t *testing.T) {
		f := &eraseField{text: "x", hint: "Your name", focused: true, password: true, deletes: true}
		if res, err := erase(f, 1, false); err != nil || res.Outcome != driver.OutcomeConfirmed {
			t.Fatalf("res = %+v err = %v", res, err)
		}
		for _, e := range f.log {
			if e == "read" {
				t.Fatalf("protected field was read: %v", f.log)
			}
		}
	})
	t.Run("an empty field has nothing to delete and stays confirmed", func(t *testing.T) {
		f := &eraseField{focused: true, deletes: true}
		if res, err := erase(f, 2, false); err != nil || res.Outcome != driver.OutcomeConfirmed {
			t.Fatalf("res = %+v err = %v", res, err)
		}
	})
	t.Run("a protected field is never read", func(t *testing.T) {
		for name, f := range map[string]*eraseField{
			"password attribute": {text: "secret", focused: true, password: true},
			"secret action":      {text: "secret", focused: true},
		} {
			res, err := erase(f, 2, name == "secret action")
			if err != nil || res.Outcome != driver.OutcomeConfirmed {
				t.Fatalf("%s: res = %+v err = %v", name, res, err)
			}
			for _, e := range f.log {
				if e == "read" {
					t.Fatalf("%s: protected field was read: %v", name, f.log)
				}
			}
		}
	})
}

func TestExecClearState(t *testing.T) {
	d, r := newT304Driver(func([]string) ([]byte, []byte, error) { return []byte("Success\n"), nil, nil })
	if _, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindClearState, TargetApp: t304App}); err != nil {
		t.Fatal(err)
	}
	if want := [][]string{{"shell", "pm clear " + t304App}}; !reflect.DeepEqual(shellArgs(r.allCalls()), want) {
		t.Fatalf("calls = %q", shellArgs(r.allCalls()))
	}
	d, _ = newT304Driver(func([]string) ([]byte, []byte, error) { return []byte("Failed\n"), nil, nil })
	if _, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindClearState, TargetApp: t304App}); errcode.CodeOf(err) != errcode.DriverError {
		t.Fatalf("err = %v, want DRIVER_ERROR", err)
	}
}

func launchHandler(sdk string, fail map[string]string) func([]string) ([]byte, []byte, error) {
	return func(args []string) ([]byte, []byte, error) {
		joined := strings.Join(args, " ")
		switch {
		case strings.Contains(joined, "getprop ro.build.version.sdk"):
			return []byte(sdk + "\n"), nil, nil
		case strings.Contains(joined, "pm clear"):
			return []byte("Success\n"), nil, nil
		}
		for perm, msg := range fail {
			if strings.HasSuffix(joined, perm) {
				return nil, []byte(msg), errors.New("exit status 255")
			}
		}
		return nil, nil, nil
	}
}

func pmCalls(calls [][]string) []string {
	var out []string
	for _, c := range shellArgs(calls) {
		if len(c) == 2 && c[0] == "shell" && (strings.HasPrefix(c[1], "pm ") || strings.HasPrefix(c[1], "monkey")) {
			out = append(out, c[1])
		}
	}
	return out
}

func TestExecLaunchPermissions(t *testing.T) {
	perms := map[string]string{"notifications": "deny", "location": "allow"}
	t.Run("api 34", func(t *testing.T) {
		d, r := newT304Driver(launchHandler("34", nil))
		if _, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindLaunch, TargetApp: t304App, Permissions: perms}); err != nil {
			t.Fatal(err)
		}
		want := []string{
			"pm grant " + t304App + " android.permission.ACCESS_FINE_LOCATION",
			"pm grant " + t304App + " android.permission.ACCESS_COARSE_LOCATION",
			"pm revoke " + t304App + " android.permission.POST_NOTIFICATIONS",
			"monkey -p " + t304App + " -c android.intent.category.LAUNCHER 1",
		}
		if got := pmCalls(r.allCalls()); !reflect.DeepEqual(got, want) {
			t.Fatalf("calls = %q, want %q", got, want)
		}
	})
	t.Run("unset clears flags", func(t *testing.T) {
		d, r := newT304Driver(launchHandler("34", nil))
		if _, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindLaunch, TargetApp: t304App,
			Permissions: map[string]string{"camera": "unset"}}); err != nil {
			t.Fatal(err)
		}
		want := []string{
			"pm revoke " + t304App + " android.permission.CAMERA",
			"pm clear-permission-flags " + t304App + " android.permission.CAMERA user-set user-fixed",
			"monkey -p " + t304App + " -c android.intent.category.LAUNCHER 1",
		}
		if got := pmCalls(r.allCalls()); !reflect.DeepEqual(got, want) {
			t.Fatalf("calls = %q, want %q", got, want)
		}
	})
	t.Run("api 30 skips notifications", func(t *testing.T) {
		d, r := newT304Driver(launchHandler("30", nil))
		if _, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindLaunch, TargetApp: t304App, Permissions: perms}); err != nil {
			t.Fatal(err)
		}
		for _, c := range pmCalls(r.allCalls()) {
			if strings.Contains(c, "POST_NOTIFICATIONS") {
				t.Fatalf("api 30 ran %q", c)
			}
		}
	})
	t.Run("photos by api level", func(t *testing.T) {
		for sdk, want := range map[string][]string{
			"34": {"android.permission.READ_MEDIA_IMAGES", "android.permission.READ_MEDIA_VIDEO"},
			"30": {"android.permission.READ_EXTERNAL_STORAGE"},
		} {
			d, r := newT304Driver(launchHandler(sdk, nil))
			if _, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindLaunch, TargetApp: t304App, Permissions: map[string]string{"photos": "allow"}}); err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, c := range pmCalls(r.allCalls()) {
				if strings.HasPrefix(c, "pm grant") {
					got = append(got, strings.TrimPrefix(c, "pm grant "+t304App+" "))
				}
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("sdk %s: %v, want %v", sdk, got, want)
			}
		}
	})
	t.Run("not requested becomes a warning", func(t *testing.T) {
		d, _ := newT304Driver(launchHandler("34", map[string]string{
			"POST_NOTIFICATIONS": "Exception occurred while executing 'revoke':\njava.lang.SecurityException: Package x has not requested permission android.permission.POST_NOTIFICATIONS",
		}))
		res, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindLaunch, TargetApp: t304App, Permissions: perms})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "notifications") || res.Outcome != driver.OutcomeConfirmed {
			t.Fatalf("res = %+v", res)
		}
	})
	t.Run("other pm failure is an error", func(t *testing.T) {
		d, _ := newT304Driver(launchHandler("34", map[string]string{"CAMERA": "boom"}))
		_, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindLaunch, TargetApp: t304App, Permissions: map[string]string{"camera": "allow"}})
		if err == nil {
			t.Fatal("want an error")
		}
	})
	t.Run("clearState first", func(t *testing.T) {
		d, r := newT304Driver(launchHandler("34", nil))
		if _, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindLaunch, TargetApp: t304App, ClearState: true}); err != nil {
			t.Fatal(err)
		}
		want := []string{"pm clear " + t304App, "monkey -p " + t304App + " -c android.intent.category.LAUNCHER 1"}
		if got := pmCalls(r.allCalls()); !reflect.DeepEqual(got, want) {
			t.Fatalf("calls = %q, want %q", got, want)
		}
	})
	t.Run("sdk is read once per driver", func(t *testing.T) {
		d, r := newT304Driver(launchHandler("34", nil))
		for range 2 {
			if _, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindLaunch, TargetApp: t304App, Permissions: map[string]string{"camera": "allow"}}); err != nil {
				t.Fatal(err)
			}
		}
		n := 0
		for _, c := range shellArgs(r.allCalls()) {
			if strings.Contains(strings.Join(c, " "), "ro.build.version.sdk") {
				n++
			}
		}
		if n != 1 {
			t.Fatalf("getprop sdk ran %d times, want 1", n)
		}
	})
}

func TestExecAddMedia(t *testing.T) {
	d, r := newT304Driver(nil)
	root := t.TempDir()
	files := []string{"a.png", "it's.mp4"}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(root, f), []byte("bytes-"+f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindAddMedia, MediaRoot: root, Files: files}); err != nil {
		t.Fatal(err)
	}
	got := shellArgs(r.allCalls())
	// adb gets a staged copy, never the original; the staged folder is gone once the action returns.
	for _, c := range got {
		if len(c) == 3 && c[0] == "push" {
			if strings.HasPrefix(c[1], root) {
				t.Errorf("push source %q is inside the original folder", c[1])
			}
			if _, err := os.Stat(c[1]); err == nil {
				t.Errorf("staged file %q was not cleaned up", c[1])
			}
			c[1] = "/work/" + filepath.Base(c[1])
		}
	}
	want := [][]string{
		{"shell", "mkdir -p /sdcard/Pictures/Fahis"},
		{"push", "/work/a.png", "/sdcard/Pictures/Fahis/a.png"},
		{"shell", "am broadcast -a android.intent.action.MEDIA_SCANNER_SCAN_FILE -d 'file:///sdcard/Pictures/Fahis/a.png'"},
		{"push", "/work/it's.mp4", "/sdcard/Pictures/Fahis/it's.mp4"},
		{"shell", `am broadcast -a android.intent.action.MEDIA_SCANNER_SCAN_FILE -d 'file:///sdcard/Pictures/Fahis/it'\''s.mp4'`},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("calls =\n%q\nwant\n%q", got, want)
	}
}

func TestAndroidCapabilitiesT304(t *testing.T) {
	for _, p := range []driver.Platform{driver.Android, driver.AndroidTV} {
		caps, _ := New(Config{Platform: p}).Capabilities(context.Background())
		for _, n := range []driver.CapabilityName{driver.CapDeepLink, driver.CapKeyPress, driver.CapMediaPush, driver.CapPermissions} {
			if caps.Get(n).Status != driver.StatusSupported {
				t.Errorf("%s %s = %+v", p, n, caps.Get(n))
			}
		}
	}
}
