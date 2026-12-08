package apple

import (
	"crypto/tls"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const execPath = "/wd/hub/session/abc/execute/sync"

func (h *fakeHub) bodies() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]string, len(h.reqs))
	for i, r := range h.reqs {
		out[i] = r.Body
	}
	return out
}

func wantBodies(t *testing.T, h *fakeHub, want ...string) {
	t.Helper()
	got := h.bodies()
	if len(got) != len(want) {
		t.Fatalf("requests = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("request %d = %s, want %s", i, got[i], want[i])
		}
	}
}

func TestRemoteAppsLaunchOrderAndLocale(t *testing.T) {
	h, c := newFakeHub(t)
	r := &RemoteApps{C: c, Locale: "ar-SA"}
	if err := r.LaunchWithArguments(t.Context(), "com.x.app", []string{"-k", "v"}); err != nil {
		t.Fatal(err)
	}
	wantBodies(t, h,
		`{"args":[{"bundleId":"com.x.app"}],"script":"mobile: terminateApp"}`,
		`{"args":[{"arguments":["-AppleLanguages","(ar-SA)","-AppleLocale","ar_SA","-k","v"],"bundleId":"com.x.app"}],"script":"mobile: launchApp"}`)
	if r := h.last(t); r.Path != execPath || r.Auth != hubAuth {
		t.Errorf("last request %+v", r)
	}
}

func TestRemoteAppsLaunchNoLocale(t *testing.T) {
	h, c := newFakeHub(t)
	if err := (&RemoteApps{C: c}).Launch(t.Context(), "com.x.app"); err != nil {
		t.Fatal(err)
	}
	wantBodies(t, h,
		`{"args":[{"bundleId":"com.x.app"}],"script":"mobile: terminateApp"}`,
		`{"args":[{"arguments":[],"bundleId":"com.x.app"}],"script":"mobile: launchApp"}`)
}

func TestRemoteAppsLaunchTerminateErrors(t *testing.T) {
	h, c := newFakeHub(t)
	r := &RemoteApps{C: c}
	h.set(500, `{"message":"The app is not running"}`)
	// not running is ignored, then launch fails with the same reply: the launch call must still have been sent.
	_ = r.Launch(t.Context(), "com.x.app")
	if n := len(h.bodies()); n != 2 {
		t.Fatalf("not-running terminate should go on to launch; %d requests", n)
	}
	h2, c2 := newFakeHub(t)
	h2.set(500, `{"value":{"error":"unknown error","message":"boom"}}`)
	if err := (&RemoteApps{C: c2}).Launch(t.Context(), "com.x.app"); err == nil {
		t.Fatal("a terminate failure other than not-running must be returned")
	}
	if n := len(h2.bodies()); n != 1 {
		t.Fatalf("launch must not follow a failed terminate; %d requests", n)
	}
	if err := r.Launch(t.Context(), "bad id"); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("bad bundle id: %v", err)
	}
}

func TestRemoteAppsTerminateAndOpenURL(t *testing.T) {
	h, c := newFakeHub(t)
	r := &RemoteApps{C: c}
	if err := r.Terminate(t.Context(), "com.x.app"); err != nil {
		t.Fatal(err)
	}
	if err := r.OpenURL(t.Context(), "com.x.app", "myapp://x"); err != nil {
		t.Fatal(err)
	}
	wantBodies(t, h,
		`{"args":[{"bundleId":"com.x.app"}],"script":"mobile: terminateApp"}`,
		`{"args":[{"bundleId":"com.x.app","url":"myapp://x"}],"script":"mobile: deepLink"}`)
}

func TestRemoteAppsReset(t *testing.T) {
	const appURL = "tb://secret-app-id"
	h, c := newFakeHub(t)
	r := &RemoteApps{C: c, AppURL: appURL}
	h.set(200, `{"value":1}`)
	if err := r.Reset(t.Context(), "com.x.app"); err != nil {
		t.Fatal(err)
	}
	wantBodies(t, h,
		`{"args":[{"bundleId":"com.x.app"}],"script":"mobile: removeApp"}`,
		`{"args":[{"app":"`+appURL+`"}],"script":"mobile: installApp"}`,
		`{"args":[{"bundleId":"com.x.app"}],"script":"mobile: queryAppState"}`)

	h.set(200, `{"value":0}`)
	err := r.Reset(t.Context(), "com.x.app")
	if errcode.CodeOf(err) != errcode.DriverError || !strings.Contains(err.Error(), "app reset did not leave the app installed") {
		t.Fatalf("state 0: %v", err)
	}
	if strings.Contains(err.Error(), appURL) {
		t.Errorf("error holds the app URL: %v", err)
	}
	h.set(500, `{"value":{"error":"unknown error","message":"install failed for `+appURL+`"}}`)
	if err := r.Reset(t.Context(), "com.x.app"); err == nil || strings.Contains(err.Error(), appURL) {
		t.Errorf("hub failure error: %v", err)
	}
	if err := (&RemoteApps{C: c}).Reset(t.Context(), "com.x.app"); errcode.CodeOf(err) != errcode.UnsupportedCapability {
		t.Fatalf("empty AppURL: %v", err)
	}
}

// remoteDriver is a remote driver (a 786x1704 screenshot over a 393x852 window) on its own fake hub; the returned
// function lists the execute scripts' bodies sent since the previous call.
func remoteDriver(t *testing.T, p driver.Platform) (*Driver, func() []string, error) {
	t.Helper()
	var mu sync.Mutex
	var bodies []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/screenshot"):
			_, _ = io.WriteString(w, `{"value":"`+base64.StdEncoding.EncodeToString(pngOf(786, 1704))+`"}`)
		case strings.HasSuffix(r.URL.Path, "/window/rect"):
			_, _ = io.WriteString(w, `{"value":{"x":0,"y":0,"width":393,"height":852}}`)
		case strings.Contains(string(b), "queryAppState"):
			_, _ = io.WriteString(w, `{"value":1}`)
		default:
			if strings.HasSuffix(r.URL.Path, "/execute/sync") {
				mu.Lock()
				bodies = append(bodies, string(b))
				mu.Unlock()
			}
			_, _ = io.WriteString(w, `{"value":null}`)
		}
	}))
	t.Cleanup(srv.Close)
	hc := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	c, err := NewRemoteClient(srv.URL+"/wd/hub/", RemoteHub{Authorization: hubAuth}, "abc", hc)
	if err != nil {
		t.Fatal(err)
	}
	opts := Options{Platform: p, BundleID: "com.x.app", Remote: true,
		Apps: &RemoteApps{C: c, AppURL: "tb://x", Locale: "ar-SA"}}
	d, err := New(t.Context(), c, opts)
	take := func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := bodies
		bodies = nil
		return out
	}
	take() // New's own snapshot-depth setting
	return d, take, err
}

func TestRemoteCapabilityTable(t *testing.T) {
	want := capabilitiesFor(driver.IOS, true, false)
	want[driver.CapDeepLink] = driver.Supported()
	want[driver.CapAppReset] = driver.Supported()
	want[driver.CapKeyPress] = driver.Limited("home does not leave the app on TestingBot real iPhones")
	want[driver.CapUnicodeInput] = driver.Limited("set_value with read-back verification; qualified only after the T19 live pass")
	want[driver.CapAppInstall] = driver.Unsupported("TestingBot installs the app at session start; no installs during a session")
	want[driver.CapMediaPush] = driver.Unsupported("pushing files is not available on TestingBot real iPhones")
	want[driver.CapPermissions] = driver.Unsupported("permission changes need a simulator; TestingBot grants nothing at runtime on real iPhones")
	want[driver.CapVideo] = driver.Unsupported("local screen recording is not available on TestingBot; testingbot.cloudVideo records in TestingBot's cloud")
	got := capabilitiesFor(driver.IOS, true, true)
	if len(got) != len(want) {
		t.Fatalf("len %d, want %d", len(got), len(want))
	}
	for n, w := range want {
		if got[n] != w {
			t.Errorf("%s = %+v, want %+v", n, got[n], w)
		}
	}
	if err := got.Validate(); err != nil {
		t.Fatal(err)
	}
	// the simulator table is unchanged
	sim := capabilitiesFor(driver.IOS, true, false)
	if sim[driver.CapAppReset].Status != driver.StatusUnsupported || sim[driver.CapDeepLink].Status != driver.StatusSupported ||
		sim[driver.CapVideo].Status != driver.StatusSupported || sim[driver.CapKeyPress].Status != driver.StatusSupported {
		t.Errorf("simulator table changed: %+v", sim)
	}
}

func TestRemoteTVOSRefused(t *testing.T) {
	_, _, err := remoteDriver(t, driver.TVOS)
	if errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "TestingBot supports iOS only") {
		t.Fatalf("err = %v", err)
	}
}

func TestRemoteDriverOpenLinkRefusalsAndReset(t *testing.T) {
	d, take, err := remoteDriver(t, driver.IOS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindOpenLink, URL: "myapp://x"}); err != nil {
		t.Fatal(err)
	}
	if got := take(); len(got) != 1 || got[0] != `{"args":[{"bundleId":"com.x.app","url":"myapp://x"}],"script":"mobile: deepLink"}` {
		t.Fatalf("open_link sent %v", got)
	}
	for name, a := range map[string]driver.ResolvedAction{
		"add_media":   {Kind: driver.KindAddMedia, Files: []string{"a.png"}},
		"permissions": {Kind: driver.KindLaunch, Permissions: map[string]string{"camera": "allow"}},
	} {
		if _, err := d.Execute(t.Context(), a); errcode.CodeOf(err) != errcode.UnsupportedCapability {
			t.Errorf("%s: %v", name, err)
		}
		if got := take(); len(got) != 0 {
			t.Errorf("%s sent %v", name, got)
		}
	}
	// the second guard: even past the table, a non-simulator app manager refuses
	if err := d.addMedia(t.Context(), driver.ResolvedAction{Files: []string{"a.png"}}); errcode.CodeOf(err) != errcode.UnsupportedCapability {
		t.Errorf("addMedia guard: %v", err)
	}
	if err := d.applyPermissions(t.Context(), "com.x.app", map[string]string{"camera": "allow"}); errcode.CodeOf(err) != errcode.UnsupportedCapability {
		t.Errorf("applyPermissions guard: %v", err)
	}
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindClearState}); err != nil {
		t.Fatal(err)
	}
	if got := take(); len(got) != 2 || !strings.Contains(got[0], "mobile: removeApp") || !strings.Contains(got[1], "mobile: installApp") {
		t.Errorf("clear_state sent %v", got)
	}
}
