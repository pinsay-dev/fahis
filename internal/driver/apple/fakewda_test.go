package apple

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type recorded struct {
	Method string
	Path   string
	Query  string
	Body   string
	// Escaped is the path as sent on the wire.
	Escaped string
}

// fakeWDA implements the WDA routes the client uses, records requests and can answer with a W3C error.
type fakeWDA struct {
	t   *testing.T
	srv *httptest.Server

	mu       sync.Mutex
	reqs     []recorded
	errName  string // when set, every request answers with this W3C error
	errMsg   string
	errCode  int
	override func(w http.ResponseWriter, r *http.Request) bool

	sourceXML string
	// activeBundle answers GET /wda/activeAppInfo ("" = the route is unknown); frontXML answers the session-less
	// GET /source (a request with the session prefix always gets sourceXML or errName).
	activeBundle string
	frontXML     string
	png          []byte
	// activePid is the pid activeAppInfo reports (0 = 1); appState answers POST /wda/apps/state (0 = the route is
	// unknown). Set them with setFront.
	activePid int
	appState  int
	// activeEmpty makes activeAppInfo answer 200 with an empty bundleId and pid 0 (iOS between apps, some hubs).
	activeEmpty bool
}

// setFront sets what activeAppInfo and /wda/apps/state answer from now on.
func (f *fakeWDA) setFront(bundle string, pid, state int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.activeBundle, f.activePid, f.appState = bundle, pid, state
}

const fakeSession = "sess-1"

func newFakeWDA(t *testing.T) *fakeWDA {
	t.Helper()
	f := &fakeWDA{t: t, sourceXML: "<XCUIElementTypeApplication/>", png: []byte("\x89PNG fake")}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeWDA) failWith(code int, name, msg string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.errCode, f.errName, f.errMsg = code, name, msg
}

func (f *fakeWDA) clearFail() { f.failWith(0, "", "") }

func (f *fakeWDA) requests() []recorded {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]recorded(nil), f.reqs...)
}

func (f *fakeWDA) last() recorded {
	r := f.requests()
	if len(r) == 0 {
		f.t.Fatal("no request recorded")
	}
	return r[len(r)-1]
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (f *fakeWDA) serve(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(b)) // override handlers read the body again
	f.mu.Lock()
	f.reqs = append(f.reqs, recorded{r.Method, r.URL.Path, r.URL.RawQuery, string(b), r.URL.EscapedPath()})
	errName, errMsg, errCode, override := f.errName, f.errMsg, f.errCode, f.override
	activeBundle, activePid, appState, activeEmpty := f.activeBundle, f.activePid, f.appState, f.activeEmpty
	f.mu.Unlock()
	if activePid == 0 {
		activePid = 1
	}

	if override != nil && override(w, r) {
		return
	}
	if errName != "" {
		writeJSON(w, errCode, map[string]any{"value": map[string]any{"error": errName, "message": errMsg, "stacktrace": ""}})
		return
	}
	value := func(v any) { writeJSON(w, 200, map[string]any{"value": v, "sessionId": fakeSession}) }

	p := r.URL.Path
	key := r.Method + " " + p
	if strings.HasPrefix(p, "/session/"+fakeSession) {
		key = r.Method + " " + strings.TrimPrefix(p, "/session/"+fakeSession)
		if key == r.Method+" " {
			key = r.Method + " /session"
		}
	}
	switch {
	case p == "/source" && f.frontXML != "":
		value(f.frontXML)
	case key == "GET /wda/activeAppInfo" && activeEmpty:
		value(map[string]any{"pid": 0, "bundleId": "", "name": "", "processArguments": map[string]any{}})
	case key == "GET /wda/activeAppInfo" && activeBundle != "":
		value(map[string]any{"pid": activePid, "bundleId": activeBundle, "name": "x", "processArguments": map[string]any{}})
	case key == "POST /wda/apps/state" && appState != 0:
		value(appState)
	case key == "GET /status":
		value(map[string]any{"ready": true, "message": "WDA is ready", "build": map[string]any{"version": "16.16.0"}})
	case key == "POST /session":
		writeJSON(w, 200, map[string]any{"value": map[string]any{"sessionId": fakeSession, "capabilities": map[string]any{}}, "sessionId": fakeSession})
	case key == "POST /appium/settings":
		value(map[string]any{"snapshotMaxDepth": 62})
	case key == "DELETE /session":
		value(nil)
	case key == "GET /source":
		value(f.sourceXML)
	case key == "POST /elements":
		value([]any{map[string]string{"ELEMENT": "e1"}, map[string]string{"element-6066-11e4-a52e-4f735466cecf": "e2"}})
	case key == "POST /element/e1/click", key == "POST /element/e1/clear", key == "POST /element/e1/value", key == "POST /actions", key == "POST /wda/pressButton", key == "POST /wda/homescreen", key == "POST /wda/keys", key == "POST /wda/keyboard/dismiss":
		value(nil)
	case key == "GET /element/e1/rect":
		value(map[string]any{"x": 10.5, "y": 20, "width": 100, "height": 50})
	case key == "GET /element/e1/attribute/label":
		value("Hello")
	case key == "GET /element/e1/attribute/value":
		value(nil)
	case key == "GET /element/active":
		value(map[string]string{"ELEMENT": "e9"})
	case key == "GET /screenshot":
		value(base64.StdEncoding.EncodeToString(f.png))
	case key == "GET /window/size":
		value(map[string]any{"width": 393, "height": 852})
	default:
		writeJSON(w, 404, map[string]any{"value": map[string]any{"error": "unknown command", "message": "no route " + key}})
	}
}

// session returns a client with a live session on the fake.
func (f *fakeWDA) session() *Client {
	f.t.Helper()
	c, err := NewClient(f.srv.URL, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := c.CreateSession(f.t.Context(), "com.example.demo"); err != nil {
		f.t.Fatal(err)
	}
	return c
}
