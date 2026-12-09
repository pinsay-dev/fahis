package apple

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func joined(c call) string { return strings.Join(c.Args, " ") }

func TestSimulatorCapabilities(t *testing.T) {
	apps, _ := newApps("x.y")
	d, _, _ := newTestDriver(t, driver.IOS, apps)
	caps, _ := d.Capabilities(t.Context())
	for _, n := range []driver.CapabilityName{driver.CapDeepLink, driver.CapKeyPress, driver.CapMediaPush, driver.CapPermissions} {
		if caps.Get(n).Status != driver.StatusSupported {
			t.Errorf("simulator %s = %s", n, caps.Get(n).Status)
		}
	}
	if caps.Get(driver.CapAppReset).Status != driver.StatusUnsupported {
		t.Error("app_reset must stay unsupported")
	}
}

func TestOpenLinkArgv(t *testing.T) {
	apps, r := newApps("x.y")
	d, f, _ := newTestDriver(t, driver.IOS, apps)
	url := "https://example.com/a b?x=1&y='2'"
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindOpenLink, URL: url}); err != nil {
		t.Fatal(err)
	}
	c := r.got()
	if len(c) != 1 || c[0].Name != "xcrun" || len(c[0].Args) != 4 || c[0].Args[0] != "simctl" || c[0].Args[1] != "openurl" ||
		c[0].Args[2] != testUDID || c[0].Args[3] != url {
		t.Fatalf("calls = %+v", c)
	}
	if len(f.requests()) != 4 { // session, settings, screenshot, window size from New
		t.Fatalf("open_link reached WDA: %+v", f.requests())
	}
	for _, u := range []string{"", "-x", "a\x00b"} {
		if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindOpenLink, URL: u}); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("url %q: %v", u, err)
		}
	}
}

func TestPressKeyIOSViaWDA(t *testing.T) {
	d, f, _ := newTestDriver(t, driver.IOS, nil)
	pfx := "/session/" + fakeSession
	for key, want := range map[string]string{"ENTER": `{"value":["\n"]}`, "DEL": `{"value":["\b"]}`, "TAB": `{"value":["\t"]}`} {
		if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindPressKey, Key: key}); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		if r := f.last(); r.Method != "POST" || r.Path != pfx+"/wda/keys" || r.Body != want {
			t.Errorf("%s request = %+v", key, r)
		}
	}
	before := countPaths(f, "/wda/homescreen")
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindPressKey, Key: "HOME", Repeat: 3}); err != nil {
		t.Fatal(err)
	}
	if got := countPaths(f, "/wda/homescreen") - before; got != 3 {
		t.Fatalf("homescreen requests = %d", got)
	}
	n := len(f.requests())
	for _, key := range []string{"BACK", "SEARCH"} {
		_, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindPressKey, Key: key})
		if errcode.CodeOf(err) != errcode.UnsupportedCapability || !strings.Contains(err.Error(), "press_key "+strings.ToLower(key)+" has no iOS equivalent") {
			t.Errorf("%s: %v", key, err)
		}
	}
	if len(f.requests()) != n {
		t.Fatal("unsupported key reached WDA")
	}
}

func eraseHandle(s *script) string {
	s.found["accessibility id|field"] = []string{"e3"}
	s.rects["e3"] = Rect{X: 10, Y: 100, Width: 100, Height: 40}
	return handleFor("XCUIElementTypeTextField", "field", "", driver.Bounds{20, 200, 220, 280})
}

func TestEraseTextClearsWholeField(t *testing.T) {
	d, f, s := newTestDriver(t, driver.IOS, nil)
	h := eraseHandle(s)
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindEraseText, Handle: h}); err != nil {
		t.Fatal(err)
	}
	if r := f.last(); r.Method != "POST" || r.Path != "/session/"+fakeSession+"/element/e3/clear" {
		t.Fatalf("last = %+v", r)
	}
	if countPaths(f, "/wda/keys") != 0 {
		t.Fatal("keys sent for a full clear")
	}
}

func TestEraseTextCharsTapsThenOneKeysRequest(t *testing.T) {
	d, f, s := newTestDriver(t, driver.IOS, nil)
	h := eraseHandle(s)
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindEraseText, Handle: h, Chars: 3}); err != nil {
		t.Fatal(err)
	}
	reqs := f.requests()
	last, prev := reqs[len(reqs)-2], reqs[len(reqs)-3] // the value read-back follows the keys
	if !strings.HasSuffix(prev.Path, "/element/e3/click") || !strings.HasSuffix(last.Path, "/wda/keys") ||
		last.Body != `{"value":["\b","\b","\b"]}` || countPaths(f, "/wda/keys") != 1 {
		t.Fatalf("prev = %+v last = %+v", prev, last)
	}
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindEraseText, Handle: h, Chars: 1001}); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("chars 1001: %v", err)
	}
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindEraseText}); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("no handle: %v", err)
	}
}

func TestEraseTextUnchangedFails(t *testing.T) {
	d, _, s := newTestDriver(t, driver.IOS, nil)
	h := eraseHandle(s)
	s.value = "abcdef"
	_, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindEraseText, Handle: h, Chars: 3})
	if errcode.CodeOf(err) != errcode.DriverError || !strings.Contains(err.Error(), "did not change") {
		t.Fatalf("err = %v", err)
	}
}

func TestLaunchPermissionsSortedGrantRevoke(t *testing.T) {
	apps, r := newApps("x.y")
	d, _, _ := newTestDriver(t, driver.IOS, apps)
	_, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindLaunch, Permissions: map[string]string{
		"photos": "allow", "camera": "deny", "location": "allow", "microphone": "allow", "contacts": "deny", "calendar": "allow"}})
	if err != nil {
		t.Fatal(err)
	}
	b := "dev.pinsay.fahis.demo"
	want := []string{
		"simctl privacy " + testUDID + " grant calendar " + b,
		"simctl privacy " + testUDID + " revoke camera " + b,
		"simctl privacy " + testUDID + " revoke contacts " + b,
		"simctl privacy " + testUDID + " grant location " + b,
		"simctl privacy " + testUDID + " grant microphone " + b,
		"simctl privacy " + testUDID + " grant photos " + b,
		"simctl launch " + testUDID + " " + b,
	}
	c := r.got()
	if len(c) != len(want) {
		t.Fatalf("calls = %+v", c)
	}
	for i, w := range want {
		if c[i].Name != "xcrun" || joined(c[i]) != w {
			t.Errorf("call %d = %q, want %q", i, joined(c[i]), w)
		}
	}
}

func TestLaunchPermissionsUnsetResets(t *testing.T) {
	apps, r := newApps("x.y")
	d, _, _ := newTestDriver(t, driver.IOS, apps)
	_, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindLaunch, Permissions: map[string]string{
		"camera": "unset", "photos": "allow", "location": "deny"}})
	if err != nil {
		t.Fatal(err)
	}
	b := "dev.pinsay.fahis.demo"
	want := []string{
		"simctl privacy " + testUDID + " reset camera " + b,
		"simctl privacy " + testUDID + " revoke location " + b,
		"simctl privacy " + testUDID + " grant photos " + b,
		"simctl launch " + testUDID + " " + b,
	}
	c := r.got()
	if len(c) != len(want) {
		t.Fatalf("calls = %+v", c)
	}
	for i, w := range want {
		if joined(c[i]) != w {
			t.Errorf("call %d = %q, want %q", i, joined(c[i]), w)
		}
	}
}

func TestPrivacyRefusesOtherActions(t *testing.T) {
	apps, r := newApps("x.y")
	err := apps.Sim.Privacy(t.Context(), testUDID, "delete", "camera", "dev.pinsay.fahis.demo")
	if errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("delete: %v", err)
	}
	if c := r.got(); len(c) != 0 {
		t.Fatalf("simctl ran: %+v", c)
	}
}

func TestLaunchUnsupportedOptionsRunNothing(t *testing.T) {
	apps, r := newApps("x.y")
	d, _, _ := newTestDriver(t, driver.IOS, apps)
	for name, a := range map[string]driver.ResolvedAction{
		"notifications": {Kind: driver.KindLaunch, Permissions: map[string]string{"camera": "allow", "notifications": "allow"}},
		"clearState":    {Kind: driver.KindLaunch, ClearState: true},
	} {
		_, err := d.Execute(t.Context(), a)
		if errcode.CodeOf(err) != errcode.UnsupportedCapability {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindLaunch, ClearState: true}); err == nil ||
		!strings.Contains(err.Error(), "clear_state is not supported on Apple") {
		t.Errorf("clearState message: %v", err)
	}
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindLaunch, Permissions: map[string]string{"camera": "maybe"}}); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Errorf("bad value: %v", err)
	}
	if c := r.got(); len(c) != 0 {
		t.Fatalf("simctl ran: %+v", c)
	}
}

func TestClearStateUnsupported(t *testing.T) {
	apps, r := newApps("x.y")
	d, _, _ := newTestDriver(t, driver.IOS, apps)
	_, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindClearState, TargetApp: "x.y"})
	if errcode.CodeOf(err) != errcode.UnsupportedCapability || !strings.Contains(err.Error(), "clear_state is not supported on Apple") {
		t.Fatalf("err = %v", err)
	}
	if len(r.got()) != 0 {
		t.Fatal("simctl ran")
	}
}

func TestAddMediaOneCall(t *testing.T) {
	apps, r := newApps("x.y")
	d, _, _ := newTestDriver(t, driver.IOS, apps)
	root := t.TempDir()
	files := []string{"a b.png", "c.mov"}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(root, f), []byte("bytes-"+f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindAddMedia, MediaRoot: root, Files: files}); err != nil {
		t.Fatal(err)
	}
	c := r.got()
	if len(c) != 1 || len(c[0].Args) != 5 || strings.Join(c[0].Args[:3], "\x00") != strings.Join([]string{"simctl", "addmedia", testUDID}, "\x00") {
		t.Fatalf("calls = %+v", c)
	}
	for i, f := range files {
		got := c[0].Args[3+i]
		if strings.HasPrefix(got, root) || filepath.Base(got) != f {
			t.Errorf("simctl got %q, want a staged copy of %q", got, f)
		}
	}
	for _, bad := range [][]string{nil, {"missing.png"}} {
		if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindAddMedia, MediaRoot: root, Files: bad}); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("files %v: %v", bad, err)
		}
	}
}

func TestPhysicalDeviceRefusesSimctlOps(t *testing.T) {
	d, f, _ := newTestDriver(t, driver.IOS, nil)
	n := len(f.requests())
	for _, a := range []driver.ResolvedAction{
		{Kind: driver.KindOpenLink, URL: "https://example.com"},
		{Kind: driver.KindAddMedia, MediaRoot: "/tmp", Files: []string{"a.png"}},
		{Kind: driver.KindClearState},
		{Kind: driver.KindLaunch, ClearState: true},
		{Kind: driver.KindLaunch, Permissions: map[string]string{"camera": "allow"}},
	} {
		if _, err := d.Execute(t.Context(), a); errcode.CodeOf(err) != errcode.UnsupportedCapability {
			t.Errorf("%s: %v", a.Kind, err)
		}
	}
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindOpenLink, URL: "https://x.y"}); err == nil || !strings.Contains(err.Error(), "needs a simulator") {
		t.Errorf("message: %v", err)
	}
	if len(f.requests()) != n {
		t.Fatal("request sent")
	}
}
