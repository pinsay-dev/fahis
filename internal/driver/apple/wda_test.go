package apple

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func checkReq(t *testing.T, got recorded, method, path, query, body string) {
	t.Helper()
	if got.Method != method || got.Path != path || got.Query != query {
		t.Fatalf("request = %s %s?%s, want %s %s?%s", got.Method, got.Path, got.Query, method, path, query)
	}
	if body == "" {
		if got.Body != "" {
			t.Fatalf("body = %q, want none", got.Body)
		}
		return
	}
	var a, b any
	if json.Unmarshal([]byte(got.Body), &a) != nil || json.Unmarshal([]byte(body), &b) != nil {
		t.Fatalf("body %q or %q is not JSON", got.Body, body)
	}
	ga, _ := json.Marshal(a)
	gb, _ := json.Marshal(b)
	if string(ga) != string(gb) {
		t.Fatalf("body = %s, want %s", ga, gb)
	}
}

func TestNewClientPolicy(t *testing.T) {
	for _, ok := range []string{"http://127.0.0.1:8100", "http://[::1]:8100", "http://localhost:8100", "http://localhost:8100/"} {
		if _, err := NewClient(ok, nil); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"http://192.168.1.5:8100", "https://127.0.0.1:8100", "http://example.com:8100", "http://127.0.0.1",
		"http://127.0.0.1:8100/x", "http://user@127.0.0.1:8100", "http://127.0.0.1.evil.com:8100", "ftp://127.0.0.1:8100", "http://0.0.0.0:8100", "",
	} {
		_, err := NewClient(bad, nil)
		wantCode(t, err, errcode.PolicyDenied)
	}
	_, err := NewClient("http://%zz", nil)
	wantCode(t, err, errcode.InvalidInput)
}

func TestStatus(t *testing.T) {
	f := newFakeWDA(t)
	c, _ := NewClient(f.srv.URL, nil)
	s, err := c.Status(t.Context())
	if err != nil || !s.Ready || s.Message != "WDA is ready" || s.Version != "16.16.0" {
		t.Fatalf("%+v %v", s, err)
	}
	checkReq(t, f.last(), "GET", "/status", "", "")
}

func TestSessionLifecycle(t *testing.T) {
	f := newFakeWDA(t)
	c, _ := NewClient(f.srv.URL, nil)
	_, err := c.CreateSession(t.Context(), "")
	wantCode(t, err, errcode.InvalidInput)
	id, err := c.CreateSession(t.Context(), "com.example.demo")
	if err != nil || id != fakeSession || c.SessionID() != fakeSession {
		t.Fatalf("id %q err %v", id, err)
	}
	checkReq(t, f.last(), "POST", "/session", "", `{"capabilities":{"alwaysMatch":{"bundleId":"com.example.demo","shouldTerminateApp":false}}}`)
	if err := c.DeleteSession(t.Context()); err != nil || c.SessionID() != "" {
		t.Fatalf("delete: %v id %q", err, c.SessionID())
	}
	checkReq(t, f.last(), "DELETE", "/session/"+fakeSession, "", "")
	wantCode(t, c.DeleteSession(t.Context()), errcode.SessionNotFound)
}

func TestSource(t *testing.T) {
	f := newFakeWDA(t)
	f.sourceXML = "<XCUIElementTypeApplication name=\"تطبيق\"/>"
	c := f.session()
	b, err := c.Source(t.Context())
	if err != nil || string(b) != f.sourceXML {
		t.Fatalf("%q %v", b, err)
	}
	checkReq(t, f.last(), "GET", "/session/"+fakeSession+"/source", "format=xml", "")
}

func TestFindElements(t *testing.T) {
	f := newFakeWDA(t)
	c := f.session()
	ids, err := c.FindElements(t.Context(), "accessibility id", "login_button")
	if err != nil || len(ids) != 2 || ids[0] != "e1" || ids[1] != "e2" {
		t.Fatalf("%v %v", ids, err)
	}
	checkReq(t, f.last(), "POST", "/session/"+fakeSession+"/elements", "", `{"using":"accessibility id","value":"login_button"}`)
	for _, u := range []string{"accessibility id", "class name", "predicate string", "class chain"} {
		if _, err := c.FindElements(t.Context(), u, "x"); err != nil {
			t.Errorf("%s: %v", u, err)
		}
	}
	n := len(f.requests())
	for _, u := range []string{"xpath", "id", ""} {
		_, err := c.FindElements(t.Context(), u, "x")
		wantCode(t, err, errcode.InvalidInput)
	}
	if len(f.requests()) != n {
		t.Fatal("invalid locator sent a request")
	}
}

func TestElementIDFormats(t *testing.T) {
	f := newFakeWDA(t)
	c := f.session()
	const w3c = "element-6066-11e4-a52e-4f735466cecf"
	for name, tc := range map[string]struct {
		body string
		want string
		code errcode.Code
	}{
		"legacy":        {`[{"ELEMENT":"a"}]`, "a", ""},
		"w3c":           {`[{"` + w3c + `":"b"}]`, "b", ""},
		"both same":     {`[{"ELEMENT":"c","` + w3c + `":"c"}]`, "c", ""},
		"both differ":   {`[{"ELEMENT":"c","` + w3c + `":"d"}]`, "", errcode.DriverError},
		"empty":         {`[{"ELEMENT":""}]`, "", errcode.DriverError},
		"missing":       {`[{}]`, "", errcode.DriverError},
		"not an object": {`["a"]`, "", errcode.DriverError},
	} {
		f.override = func(w http.ResponseWriter, r *http.Request) bool {
			writeJSON(w, 200, json.RawMessage(`{"value":`+tc.body+`}`))
			return true
		}
		ids, err := c.FindElements(t.Context(), "class name", "x")
		if tc.code != "" {
			if errcode.CodeOf(err) != tc.code {
				t.Errorf("%s: %v", name, err)
			}
		} else if err != nil || len(ids) != 1 || ids[0] != tc.want {
			t.Errorf("%s: %v %v", name, ids, err)
		}
	}
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		writeJSON(w, 200, map[string]any{"value": map[string]string{w3c: "act"}})
		return true
	}
	if id, err := c.ActiveElement(t.Context()); err != nil || id != "act" {
		t.Fatalf("%q %v", id, err)
	}
}

func TestElementActions(t *testing.T) {
	f := newFakeWDA(t)
	c := f.session()
	base := "/session/" + fakeSession + "/element/e1"
	if err := c.Click(t.Context(), "e1"); err != nil {
		t.Fatal(err)
	}
	checkReq(t, f.last(), "POST", base+"/click", "", `{}`)
	if err := c.Clear(t.Context(), "e1"); err != nil {
		t.Fatal(err)
	}
	checkReq(t, f.last(), "POST", base+"/clear", "", `{}`)
	if err := c.SetValue(t.Context(), "e1", "مرحبا"); err != nil {
		t.Fatal(err)
	}
	checkReq(t, f.last(), "POST", base+"/value", "", `{"text":"مرحبا"}`)
	if err := c.SetValueAt(t.Context(), "e1", "Anna", 15); err != nil {
		t.Fatal(err)
	}
	checkReq(t, f.last(), "POST", base+"/value", "", `{"frequency":15,"text":"Anna"}`)
	for _, fn := range []func(string) error{
		func(id string) error { return c.Click(t.Context(), id) },
		func(id string) error { return c.Clear(t.Context(), id) },
		func(id string) error { return c.SetValue(t.Context(), id, "x") },
	} {
		wantCode(t, fn(""), errcode.InvalidInput)
	}
}

func TestRectAndAttribute(t *testing.T) {
	f := newFakeWDA(t)
	c := f.session()
	r, err := c.Rect(t.Context(), "e1")
	if err != nil || r != (Rect{10.5, 20, 100, 50}) {
		t.Fatalf("%+v %v", r, err)
	}
	checkReq(t, f.last(), "GET", "/session/"+fakeSession+"/element/e1/rect", "", "")
	v, ok, err := c.Attribute(t.Context(), "e1", "label")
	if err != nil || !ok || v != "Hello" {
		t.Fatalf("%q %v %v", v, ok, err)
	}
	checkReq(t, f.last(), "GET", "/session/"+fakeSession+"/element/e1/attribute/label", "", "")
	v, ok, err = c.Attribute(t.Context(), "e1", "value")
	if err != nil || ok || v != "" {
		t.Fatalf("null: %q %v %v", v, ok, err)
	}
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		writeJSON(w, 200, map[string]any{"value": true})
		return true
	}
	if v, ok, err := c.Attribute(t.Context(), "e1", "enabled"); err != nil || !ok || v != "true" {
		t.Fatalf("bool: %q %v %v", v, ok, err)
	}
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		writeJSON(w, 200, map[string]any{"value": map[string]int{"a": 1}})
		return true
	}
	_, _, err = c.Attribute(t.Context(), "e1", "x")
	wantCode(t, err, errcode.DriverError)
	_, _, err = c.Attribute(t.Context(), "e1", "")
	wantCode(t, err, errcode.InvalidInput)
}

func TestActiveElement(t *testing.T) {
	f := newFakeWDA(t)
	c := f.session()
	id, err := c.ActiveElement(t.Context())
	if err != nil || id != "e9" {
		t.Fatalf("%q %v", id, err)
	}
	checkReq(t, f.last(), "GET", "/session/"+fakeSession+"/element/active", "", "")
}

func TestPerformActions(t *testing.T) {
	f := newFakeWDA(t)
	c := f.session()
	wrap := func(steps string) string {
		return `{"actions":[{"type":"pointer","id":"finger1","parameters":{"pointerType":"touch"},"actions":[` + steps + `]}]}`
	}
	cases := map[string]struct {
		actions []PointerAction
		body    string
	}{
		"tap":        {Tap(10, 20), wrap(`{"type":"pointerMove","duration":0,"x":10,"y":20,"origin":"viewport"},{"type":"pointerDown","button":0},{"type":"pause","duration":50},{"type":"pointerUp","button":0}`)},
		"long press": {LongPress(1.5, 2, 900), wrap(`{"type":"pointerMove","duration":0,"x":1.5,"y":2,"origin":"viewport"},{"type":"pointerDown","button":0},{"type":"pause","duration":900},{"type":"pointerUp","button":0}`)},
		"swipe":      {Swipe(0, 0, 100, 200, 300), wrap(`{"type":"pointerMove","duration":0,"x":0,"y":0,"origin":"viewport"},{"type":"pointerDown","button":0},{"type":"pointerMove","duration":300,"x":100,"y":200,"origin":"viewport"},{"type":"pointerUp","button":0}`)},
	}
	for name, tc := range cases {
		if err := c.PerformActions(t.Context(), tc.actions); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		checkReq(t, f.last(), "POST", "/session/"+fakeSession+"/actions", "", tc.body)
	}
	n := len(f.requests())
	wantCode(t, c.PerformActions(t.Context(), nil), errcode.InvalidInput)
	wantCode(t, c.PerformActions(t.Context(), LongPress(1, 1, -1)), errcode.InvalidInput)
	wantCode(t, c.PerformActions(t.Context(), Tap(nan(), 1)), errcode.InvalidInput)
	wantCode(t, c.PerformActions(t.Context(), []PointerAction{{Type: "bogus"}}), errcode.InvalidInput)
	if len(f.requests()) != n {
		t.Fatal("invalid actions sent a request")
	}
}

func nan() float64 { var z float64; return z / z }

func TestPressButton(t *testing.T) {
	f := newFakeWDA(t)
	c := f.session()
	ok := map[driver.Platform][]string{
		driver.IOS:  {"home", "volumeUp", "volumeDown"},
		driver.TVOS: {"up", "down", "left", "right", "select", "menu", "home", "playpause"},
	}
	for p, names := range ok {
		for _, n := range names {
			if err := c.PressButton(t.Context(), p, n); err != nil {
				t.Errorf("%s %s: %v", p, n, err)
			}
			checkReq(t, f.last(), "POST", "/session/"+fakeSession+"/wda/pressButton", "", `{"name":"`+n+`"}`)
		}
	}
	n := len(f.requests())
	for _, bad := range []struct {
		p    driver.Platform
		name string
	}{
		{driver.IOS, "up"}, {driver.IOS, "select"}, {driver.TVOS, "volumeUp"}, {driver.TVOS, "Home"},
		{driver.IOS, ""}, {driver.Android, "home"}, {driver.Tizen, "home"}, {"", "home"},
	} {
		wantCode(t, c.PressButton(t.Context(), bad.p, bad.name), errcode.InvalidInput)
	}
	if len(f.requests()) != n {
		t.Fatal("invalid button sent a request")
	}
}

func TestScreenshotAndWindowSize(t *testing.T) {
	f := newFakeWDA(t)
	c, _ := NewClient(f.srv.URL, nil)
	png, err := c.Screenshot(t.Context()) // no session needed
	if err != nil || string(png) != string(f.png) {
		t.Fatalf("%q %v", png, err)
	}
	checkReq(t, f.last(), "GET", "/screenshot", "", "")
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		writeJSON(w, 200, map[string]any{"value": "!!not base64!!"})
		return true
	}
	_, err = c.Screenshot(t.Context())
	wantCode(t, err, errcode.DriverError)
	f.override = nil

	_, _, err = c.WindowSize(t.Context())
	wantCode(t, err, errcode.SessionNotFound)
	s := f.session()
	w, h, err := s.WindowSize(t.Context())
	if err != nil || w != 393 || h != 852 {
		t.Fatalf("%v %v %v", w, h, err)
	}
	checkReq(t, f.last(), "GET", "/session/"+fakeSession+"/window/size", "", "")
}

func TestSessionRequired(t *testing.T) {
	f := newFakeWDA(t)
	c, _ := NewClient(f.srv.URL, nil)
	ctx := t.Context()
	calls := map[string]func() error{
		"DeleteSession":  func() error { return c.DeleteSession(ctx) },
		"Source":         func() error { _, err := c.Source(ctx); return err },
		"FindElements":   func() error { _, err := c.FindElements(ctx, "class name", "x"); return err },
		"Click":          func() error { return c.Click(ctx, "e1") },
		"SetValue":       func() error { return c.SetValue(ctx, "e1", "x") },
		"Clear":          func() error { return c.Clear(ctx, "e1") },
		"Rect":           func() error { _, err := c.Rect(ctx, "e1"); return err },
		"Attribute":      func() error { _, _, err := c.Attribute(ctx, "e1", "label"); return err },
		"ActiveElement":  func() error { _, err := c.ActiveElement(ctx); return err },
		"PerformActions": func() error { return c.PerformActions(ctx, Tap(1, 1)) },
		"PressButton":    func() error { return c.PressButton(ctx, driver.IOS, "home") },
		"WindowSize":     func() error { _, _, err := c.WindowSize(ctx); return err },
	}
	for name, fn := range calls {
		if err := fn(); errcode.CodeOf(err) != errcode.SessionNotFound {
			t.Errorf("%s: %v", name, err)
		}
	}
	if len(f.requests()) != 0 {
		t.Fatalf("requests sent without a session: %v", f.requests())
	}
}

func TestErrorMapping(t *testing.T) {
	f := newFakeWDA(t)
	c := f.session()
	for _, tc := range []struct {
		status int
		name   string
		code   errcode.Code
	}{
		{404, "no such element", errcode.ElementNotFound},
		{404, "stale element reference", errcode.StaleReference},
		{404, "invalid session id", errcode.SessionNotFound},
		{404, "unknown command", errcode.UnsupportedCapability},
		{405, "unknown method", errcode.UnsupportedCapability},
		{500, "unsupported operation", errcode.UnsupportedCapability},
		{408, "timeout", errcode.ActionTimeout},
		{500, "unknown error", errcode.DriverError},
		{500, "invalid element state", errcode.DriverError},
		{200, "no such element", errcode.ElementNotFound}, // error value on a 200 response
	} {
		f.failWith(tc.status, tc.name, "boom")
		err := c.Click(t.Context(), "e1")
		wantCode(t, err, tc.code)
		if !strings.Contains(err.Error(), "POST /session/{id}/element/{eid}/click") {
			t.Errorf("%s: error lacks method and route: %v", tc.name, err)
		}
	}
	f.clearFail()

	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		w.WriteHeader(500)
		_, _ = w.Write([]byte("<html>oops</html>"))
		return true
	}
	wantCode(t, c.Click(t.Context(), "e1"), errcode.DriverError)
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		_, _ = w.Write([]byte("<html>ok</html>")) // 200 but not JSON
		return true
	}
	wantCode(t, c.Click(t.Context(), "e1"), errcode.DriverError)
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		writeJSON(w, 503, map[string]any{"value": nil}) // non-2xx, no W3C error
		return true
	}
	wantCode(t, c.Click(t.Context(), "e1"), errcode.DriverError)
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		http.Redirect(w, r, "http://203.0.113.1/", http.StatusFound)
		return true
	}
	wantCode(t, c.Click(t.Context(), "e1"), errcode.DriverError)
	f.override = nil

	// server text never enters the error
	f.failWith(500, "unknown error", strings.Repeat("é", 300))
	err := c.Click(t.Context(), "e1")
	if strings.Contains(err.Error(), "é") {
		t.Fatalf("server message leaked: %v", err)
	}
}

func TestBodyCaps(t *testing.T) {
	f := newFakeWDA(t)
	c := f.session()
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"value":"`))
		chunk := []byte(strings.Repeat("a", 1<<20))
		for range 65 {
			_, _ = w.Write(chunk)
		}
		_, _ = w.Write([]byte(`"}`))
		return true
	}
	_, err := c.Source(t.Context())
	wantCode(t, err, errcode.ResourceLimit)
	_, err = c.Screenshot(t.Context())
	wantCode(t, err, errcode.ResourceLimit)
	// small routes are capped at 1 MiB
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		_, _ = w.Write([]byte(`{"value":"` + strings.Repeat("a", 2<<20) + `"}`))
		return true
	}
	_, _, err = c.WindowSize(t.Context())
	wantCode(t, err, errcode.ResourceLimit)
	// a source under the cap but over 1 MiB is fine
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		_, _ = w.Write([]byte(`{"value":"` + strings.Repeat("a", 2<<20) + `"}`))
		return true
	}
	if b, err := c.Source(t.Context()); err != nil || len(b) != 2<<20 {
		t.Fatalf("%d %v", len(b), err)
	}
}

func TestSetValueErrorHidesSecret(t *testing.T) {
	f := newFakeWDA(t)
	c := f.session()
	const secret = "hunter2-s3cret"
	f.failWith(500, "invalid element state", "cannot type")
	err := c.SetValue(t.Context(), "e1", secret)
	wantCode(t, err, errcode.DriverError)
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("error leaks the text: %v", err)
	}
	f.clearFail()

	// a transport failure must not leak it either, and the outcome is unknown
	f.srv.Close()
	err = c.SetValue(t.Context(), "e1", secret)
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("transport error: %v", err)
	}
	if e, ok := errcode.As(err); !ok || e.Outcome != errcode.Unknown {
		t.Fatalf("outcome = %+v", e)
	}
}

func TestTimeout(t *testing.T) {
	f := newFakeWDA(t)
	c := f.session()
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		time.Sleep(300 * time.Millisecond)
		return false
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer cancel()
	wantCode(t, c.Click(ctx, "e1"), errcode.ActionTimeout)
}

func TestSetSnapshotMaxDepth(t *testing.T) {
	f := newFakeWDA(t)
	c := f.session()
	before := len(f.requests())
	if err := c.SetSnapshotMaxDepth(t.Context(), 62); err != nil {
		t.Fatal(err)
	}
	if got := len(f.requests()); got != before+1 {
		t.Fatalf("requests = %d, want %d", got, before+1)
	}
	checkReq(t, f.last(), "POST", "/session/"+fakeSession+"/appium/settings", "", `{"settings":{"snapshotMaxDepth":62}}`)
	wantCode(t, c.SetSnapshotMaxDepth(t.Context(), 0), errcode.InvalidInput)
	if got := len(f.requests()); got != before+1 {
		t.Fatalf("n=0 sent a request: %d requests", got)
	}
}
