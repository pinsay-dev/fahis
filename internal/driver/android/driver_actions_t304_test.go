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
	const url = "exp+labsni://expo-development-client/?url=http%3A%2F%2F10.0.2.2%3A8082&disableOnboarding=1"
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
	for _, key := range []string{"ENTER", "DEL", "TAB", "SEARCH", "BACK", "HOME"} {
		if _, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindPressKey, Key: key, Repeat: 1}); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
	}
	if want := []int{66, 67, 61, 84, 4, 3}; !reflect.DeepEqual(codes, want) {
		t.Fatalf("codes = %v, want %v", codes, want)
	}
}

func newEraseServer(t *testing.T, log *[]string) *UIA2 {
	var mu sync.Mutex
	uia2, _ := newDriverTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case strings.HasSuffix(r.URL.Path, "/attribute/class"):
			writeUIA2JSON(w, "android.widget.EditText")
		case strings.HasSuffix(r.URL.Path, "/element/el-1/clear"):
			*log = append(*log, "clear")
			writeUIA2JSON(w, nil)
		case strings.HasSuffix(r.URL.Path, "/actions"):
			*log = append(*log, "tap")
			writeUIA2JSON(w, nil)
		case strings.HasSuffix(r.URL.Path, "/appium/device/press_keycode"):
			var body struct {
				Keycode int `json:"keycode"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			*log = append(*log, "key"+itoa(body.Keycode))
			writeUIA2JSON(w, nil)
		default:
			http.NotFound(w, r)
		}
	})
	return uia2
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestExecEraseText(t *testing.T) {
	t.Run("without chars clears the element", func(t *testing.T) {
		var log []string
		d := New(Config{ADB: NewADB("adb", &driverFakeRunner{}), Serial: "s", UIA2: newEraseServer(t, &log)})
		if _, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindEraseText, Handle: "el-1"}); err != nil {
			t.Fatal(err)
		}
		if want := []string{"clear"}; !reflect.DeepEqual(log, want) {
			t.Fatalf("log = %v, want %v", log, want)
		}
	})
	t.Run("with chars taps, moves to the end, deletes", func(t *testing.T) {
		var log []string
		d := New(Config{ADB: NewADB("adb", &driverFakeRunner{}), Serial: "s", UIA2: newEraseServer(t, &log)})
		if _, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindEraseText, Handle: "el-1", Chars: 3, Point: [2]int{10, 20}}); err != nil {
			t.Fatal(err)
		}
		if want := []string{"tap", "key123", "key67", "key67", "key67"}; !reflect.DeepEqual(log, want) {
			t.Fatalf("log = %v, want %v", log, want)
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
