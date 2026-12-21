package apple

import (
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const hubAuth = "Basic c2VjcmV0LXVzZXI6c2VjcmV0LWtleQ=="

type hubReq struct{ Method, Path, Query, Body, Auth string }

type fakeHub struct {
	srv    *httptest.Server
	mu     sync.Mutex
	reqs   []hubReq
	status int
	reply  string
}

func newFakeHub(t *testing.T) (*fakeHub, *Client) {
	t.Helper()
	h := &fakeHub{status: 200, reply: `{"value":null}`}
	h.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		h.mu.Lock()
		h.reqs = append(h.reqs, hubReq{r.Method, r.URL.Path, r.URL.RawQuery, string(b), r.Header.Get("Authorization")})
		st, rp := h.status, h.reply
		h.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(st)
		_, _ = io.WriteString(w, rp)
	}))
	t.Cleanup(h.srv.Close)
	hc := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	c, err := NewRemoteClient(h.srv.URL+"/wd/hub/", RemoteHub{Authorization: hubAuth}, "abc", hc)
	if err != nil {
		t.Fatal(err)
	}
	return h, c
}

func (h *fakeHub) set(status int, reply string) {
	h.mu.Lock()
	h.status, h.reply = status, reply
	h.mu.Unlock()
}

func (h *fakeHub) last(t *testing.T) hubReq {
	t.Helper()
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.reqs) == 0 {
		t.Fatal("no request")
	}
	return h.reqs[len(h.reqs)-1]
}

func TestRemoteRoutes(t *testing.T) {
	h, c := newFakeHub(t)
	ctx := t.Context()
	const exec = "/wd/hub/session/abc/execute/sync"
	check := func(name string, r hubReq, method, path, query, body string) {
		t.Helper()
		if r.Auth != hubAuth {
			t.Errorf("%s: Authorization %q", name, r.Auth)
		}
		if r.Method != method || r.Path != path || r.Query != query || r.Body != body {
			t.Errorf("%s: got %s %s ?%s %s", name, r.Method, r.Path, r.Query, r.Body)
		}
	}

	h.set(200, `{"status":0,"sessionId":"x","state":"success","hCode":1,"class":"c","value":"<AppiumAUT/>"}`)
	src, err := c.Source(ctx)
	if err != nil || string(src) != "<AppiumAUT/>" {
		t.Fatalf("Source: %q %v", src, err)
	}
	check("Source", h.last(t), "GET", "/wd/hub/session/abc/source", "", "")
	if _, err := c.FrontSource(ctx); err != nil {
		t.Fatal(err)
	}
	check("FrontSource", h.last(t), "GET", "/wd/hub/session/abc/source", "", "")

	h.set(200, `{"value":{"bundleId":"com.x.app","pid":3}}`)
	id, err := c.ActiveBundleID(ctx)
	if err != nil || id != "com.x.app" {
		t.Fatalf("ActiveBundleID: %q %v", id, err)
	}
	check("ActiveBundleID", h.last(t), "POST", exec, "", `{"args":[{}],"script":"mobile: activeAppInfo"}`)
	if id, pid, err := c.ActiveApp(ctx); err != nil || id != "com.x.app" || pid != 3 {
		t.Fatalf("ActiveApp: %q %d %v", id, pid, err)
	}
	check("ActiveApp", h.last(t), "POST", exec, "", `{"args":[{}],"script":"mobile: activeAppInfo"}`)

	h.set(200, `{"value":1}`)
	if state, err := c.AppState(ctx, "com.x.app"); err != nil || state != AppStateNotRunning {
		t.Fatalf("AppState: %d %v", state, err)
	}
	check("AppState", h.last(t), "POST", exec, "", `{"args":[{"bundleId":"com.x.app"}],"script":"mobile: queryAppState"}`)

	h.set(200, `{"value":null}`)
	if err := c.PressButton(ctx, driver.IOS, "volumeUp"); err != nil {
		t.Fatal(err)
	}
	check("PressButton", h.last(t), "POST", exec, "", `{"args":[{"name":"volumeUp"}],"script":"mobile: pressButton"}`)
	wantCode(t, c.PressButton(ctx, driver.IOS, "bogus"), errcode.InvalidInput)
	if err := c.Homescreen(ctx); err != nil {
		t.Fatal(err)
	}
	check("Homescreen", h.last(t), "POST", exec, "", `{"args":[{"name":"home"}],"script":"mobile: pressButton"}`)
	if err := c.Keys(ctx, []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	check("Keys", h.last(t), "POST", exec, "", `{"args":[{"keys":["a","b"]}],"script":"mobile: keys"}`)

	h.set(200, `{"value":{"x":0,"y":0,"width":393,"height":852}}`)
	w, ht, err := c.WindowSize(ctx)
	if err != nil || w != 393 || ht != 852 {
		t.Fatalf("WindowSize: %v %v %v", w, ht, err)
	}
	check("WindowSize", h.last(t), "GET", "/wd/hub/session/abc/window/rect", "", "")

	h.set(200, `{"value":"`+base64.StdEncoding.EncodeToString([]byte("PNG"))+`"}`)
	png, err := c.Screenshot(ctx)
	if err != nil || string(png) != "PNG" {
		t.Fatalf("Screenshot: %q %v", png, err)
	}
	check("Screenshot", h.last(t), "GET", "/wd/hub/session/abc/screenshot", "", "")
}

func TestRemoteErrors(t *testing.T) {
	h, c := newFakeHub(t)
	ctx := t.Context()
	h.set(404, `{"message":"Session abc ended (idleTimeout 120 s)"}`)
	_, err := c.Source(ctx)
	wantCode(t, err, errcode.SessionNotFound)
	if !errors.Is(err, driver.ErrDeviceGone) {
		t.Error("404 does not wrap ErrDeviceGone")
	}
	if !strings.Contains(err.Error(), "testingbot hub HTTP 404: Session abc ended (idleTimeout 120 s)") {
		t.Errorf("message: %v", err)
	}
	var errs []error
	errs = append(errs, err)
	h.set(401, `{"message":"bad credentials"}`)
	_, err = c.Source(ctx)
	wantCode(t, err, errcode.PrerequisiteMissing)
	errs = append(errs, err)
	h.set(401, ``)
	_, err = c.Source(ctx)
	wantCode(t, err, errcode.PrerequisiteMissing)
	errs = append(errs, err)
	// TestingBot's real 401 carries a W3C error value (PLAN spike #1); it is still a credentials problem.
	h.set(401, `{"message":"Please include your client_key and client_secret","value":{"error":"session not created","message":"auth"}}`)
	_, err = c.Source(ctx)
	wantCode(t, err, errcode.PrerequisiteMissing)
	errs = append(errs, err)
	h.set(502, `<html>Bad Gateway</html>`)
	_, err = c.Source(ctx)
	wantCode(t, err, errcode.DriverError)
	if !strings.Contains(err.Error(), "testingbot hub HTTP 502") || strings.Contains(err.Error(), "Bad Gateway") {
		t.Errorf("502: %v", err)
	}
	errs = append(errs, err, c.Homescreen(ctx))
	h.set(404, `{"value":{"error":"invalid session id","message":"x"}}`)
	_, err = c.Source(ctx)
	wantCode(t, err, errcode.SessionNotFound)
	errs = append(errs, err)
	for _, e := range errs {
		if e != nil && strings.Contains(e.Error(), hubAuth) {
			t.Errorf("error contains the Authorization value: %v", e)
		}
	}
}

func TestNewRemoteClientRefusals(t *testing.T) {
	ok := RemoteHub{Authorization: hubAuth}
	for _, u := range []string{"http://example.com/wd/hub", "https://u:p@h/wd/hub", "https://h/wd/hub?x=1", "ftp://h", "https:///x"} {
		_, err := NewRemoteClient(u, ok, "abc", nil)
		wantCode(t, err, errcode.PolicyDenied)
	}
	if _, err := NewRemoteClient("http://127.0.0.1:4444/wd/hub", ok, "abc", nil); err != nil {
		t.Errorf("loopback http: %v", err)
	}
	_, err := NewRemoteClient("https://h/wd/hub", RemoteHub{}, "abc", nil)
	wantCode(t, err, errcode.InvalidInput)
	for _, id := range []string{"", "a/b", "a?b", "a#b", "a\nb"} {
		_, err := NewRemoteClient("https://h/wd/hub", ok, id, nil)
		wantCode(t, err, errcode.InvalidInput)
	}
}

func TestRemoteRefusesSessionManagement(t *testing.T) {
	_, c := newFakeHub(t)
	ctx := t.Context()
	_, err := c.CreateSession(ctx, "com.x")
	wantCode(t, err, errcode.UnsupportedCapability)
	_, err = c.CreateAttachedSession(ctx)
	wantCode(t, err, errcode.UnsupportedCapability)
	wantCode(t, c.DeleteSession(ctx), errcode.UnsupportedCapability)
	_, err = c.Status(ctx)
	wantCode(t, err, errcode.UnsupportedCapability)
}

// A hub's Appium server knows WebDriverAgent's own locator names only under their Appium names; it refuses
// "predicate string" as an invalid selector, so every action on an element without an identifier failed.
func TestRemoteLocatorNames(t *testing.T) {
	names := map[string]string{
		"predicate string": "-ios predicate string",
		"class chain":      "-ios class chain",
		"accessibility id": "accessibility id",
		"class name":       "class name",
	}
	using := func(body string) string {
		t.Helper()
		var b struct{ Using, Value string }
		if err := json.Unmarshal([]byte(body), &b); err != nil || b.Value != "v" {
			t.Fatalf("body %s: %v", body, err)
		}
		return b.Using
	}
	h, remote := newFakeHub(t)
	h.set(200, `{"value":[]}`)
	f := newFakeWDA(t)
	local := f.session()
	for name, onHub := range names {
		if _, err := remote.FindElements(t.Context(), name, "v"); err != nil {
			t.Fatal(err)
		}
		if got := using(h.last(t).Body); got != onHub {
			t.Errorf("hub: %q was sent as %q, want %q", name, got, onHub)
		}
		if _, err := local.FindElements(t.Context(), name, "v"); err != nil {
			t.Fatal(err)
		}
		if got := using(f.last().Body); got != name {
			t.Errorf("local WebDriverAgent: %q was sent as %q", name, got)
		}
	}
}
