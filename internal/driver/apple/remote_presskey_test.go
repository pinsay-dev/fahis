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

type remoteKeyStub struct {
	activeStatus int
	activeBody   string
	typeStatus   int
	typeBody     string
	valueStatus  int
	valueBody    string
}

func remoteKeyDriver(t *testing.T, st *remoteKeyStub) (*Driver, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var reqs []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		reqs = append(reqs, r.Method+" "+r.URL.Path+" "+string(b))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/screenshot"):
			_, _ = io.WriteString(w, `{"value":"`+base64.StdEncoding.EncodeToString(pngOf(786, 1704))+`"}`)
		case strings.HasSuffix(r.URL.Path, "/window/rect"):
			_, _ = io.WriteString(w, `{"value":{"x":0,"y":0,"width":393,"height":852}}`)
		case strings.HasSuffix(r.URL.Path, "/element/active"):
			code := st.activeStatus
			if code == 0 {
				code = 200
			}
			w.WriteHeader(code)
			_, _ = io.WriteString(w, st.activeBody)
		case strings.HasSuffix(r.URL.Path, "/attribute/type"):
			code := st.typeStatus
			if code == 0 {
				code = 200
			}
			w.WriteHeader(code)
			_, _ = io.WriteString(w, st.typeBody)
		case strings.HasSuffix(r.URL.Path, "/value"):
			code := st.valueStatus
			if code == 0 {
				code = 200
			}
			w.WriteHeader(code)
			body := st.valueBody
			if body == "" {
				body = `{"value":null}`
			}
			_, _ = io.WriteString(w, body)
		case strings.HasSuffix(r.URL.Path, "/execute/sync") && strings.Contains(string(b), "activeAppInfo"):
			_, _ = io.WriteString(w, `{"value":{"bundleId":"com.apple.springboard","pid":1}}`)
		default:
			_, _ = io.WriteString(w, `{"value":null}`)
		}
	}))
	t.Cleanup(srv.Close)
	hc := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	c, err := NewRemoteClient(srv.URL+"/wd/hub/", RemoteHub{Authorization: hubAuth}, "abc", hc)
	if err != nil {
		t.Fatal(err)
	}
	d, err := New(t.Context(), c, Options{Platform: driver.IOS, BundleID: "com.x.app", Remote: true,
		Apps: &RemoteApps{C: c, AppURL: "tb://x"}})
	if err != nil {
		t.Fatal(err)
	}
	return d, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), reqs...)
	}
}

func TestRemotePressKeyBackspaceUsesActiveElementValue(t *testing.T) {
	for _, tc := range []struct {
		name      string
		class     string
		repeat    int
		wantValue string
	}{
		{"plain repeat 0 defaults to 1", "XCUIElementTypeTextField", 0, `{"text":"\b"}`},
		{"plain repeat 4", "XCUIElementTypeTextField", 4, `{"text":"\b\b\b\b"}`},
		{"secure field repeat 2", "XCUIElementTypeSecureTextField", 2, `{"text":"\b\b"}`},
		{"search field", "XCUIElementTypeSearchField", 1, `{"text":"\b"}`},
		{"text view", "XCUIElementTypeTextView", 3, `{"text":"\b\b\b"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, reqs := remoteKeyDriver(t, &remoteKeyStub{
				activeBody: `{"value":{"element-6066-11e4-a52e-4f735466cecf":"act1"}}`,
				typeBody:   `{"value":"` + tc.class + `"}`,
			})
			if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindPressKey, Key: "DEL", Repeat: tc.repeat}); err != nil {
				t.Fatalf("Execute: %v", err)
			}
			var valueReqs []string
			for _, r := range reqs() {
				if strings.Contains(r, "mobile: keys") || strings.Contains(r, "/wda/keys") {
					t.Errorf("keys endpoint called: %s", r)
				}
				if strings.Contains(r, "/attribute/value") {
					t.Errorf("must not read element value attribute (especially for secure fields): %s", r)
				}
				if strings.Contains(r, "/element/act1/value") {
					valueReqs = append(valueReqs, r)
				}
			}
			if len(valueReqs) != 1 || !strings.HasSuffix(valueReqs[0], " "+tc.wantValue) {
				t.Fatalf("value requests = %v, want 1 request with body %s", valueReqs, tc.wantValue)
			}
		})
	}
}

func TestRemotePressKeyBackspaceRefusesNoOrNonEditableFocus(t *testing.T) {
	for _, tc := range []struct {
		name string
		st   remoteKeyStub
	}{
		{
			name: "no active element",
			st: remoteKeyStub{
				activeStatus: 404,
				activeBody:   `{"value":{"error":"no such element","message":"unable to find an element"}}`,
			},
		},
		{
			name: "button focused",
			st: remoteKeyStub{
				activeBody: `{"value":{"element-6066-11e4-a52e-4f735466cecf":"btn1"}}`,
				typeBody:   `{"value":"XCUIElementTypeButton"}`,
			},
		},
		{
			name: "application focused",
			st: remoteKeyStub{
				activeBody: `{"value":{"element-6066-11e4-a52e-4f735466cecf":"app1"}}`,
				typeBody:   `{"value":"XCUIElementTypeApplication"}`,
			},
		},
		{
			name: "null type",
			st: remoteKeyStub{
				activeBody: `{"value":{"element-6066-11e4-a52e-4f735466cecf":"unk1"}}`,
				typeBody:   `{"value":null}`,
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, reqs := remoteKeyDriver(t, &tc.st)
			_, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindPressKey, Key: "DEL", Repeat: 2})
			if errcode.CodeOf(err) != errcode.PreconditionFailed {
				t.Fatalf("err = %v, want PRECONDITION_FAILED", err)
			}
			if e, ok := errcode.As(err); !ok || e.Outcome != errcode.NotStarted {
				t.Fatalf("outcome = %v, want not_started", e)
			}
			for _, r := range reqs() {
				if strings.Contains(r, "/value") || strings.Contains(r, "mobile: keys") {
					t.Errorf("mutating request sent without editable focus: %s", r)
				}
			}
		})
	}
}

func TestRemotePressKeyBackspacePropagatesActiveAndSetValueErrors(t *testing.T) {
	t.Run("app crashed on active element", func(t *testing.T) {
		d, _ := remoteKeyDriver(t, &remoteKeyStub{
			activeStatus: 400,
			activeBody:   `{"value":{"error":"invalid element state","message":"The application under test with bundle id 'com.x.app' is not running, possibly crashed"}}`,
		})
		_, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindPressKey, Key: "DEL"})
		if !AppNotRunning(err) {
			t.Fatalf("err = %v, want AppNotRunning", err)
		}
	})
	t.Run("set value failure is uncertain", func(t *testing.T) {
		d, _ := remoteKeyDriver(t, &remoteKeyStub{
			activeBody:  `{"value":{"element-6066-11e4-a52e-4f735466cecf":"act1"}}`,
			typeBody:    `{"value":"XCUIElementTypeTextField"}`,
			valueStatus: 500,
			valueBody:   `{"value":{"error":"unknown error","message":"boom"}}`,
		})
		_, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindPressKey, Key: "DEL"})
		if err == nil {
			t.Fatal("want error")
		}
		if e, ok := errcode.As(err); !ok || e.Outcome != errcode.Unknown {
			t.Fatalf("outcome = %v, want unknown", e)
		}
	})
}

func TestRemotePressKeyEnterTabHomeKeepMobileKeys(t *testing.T) {
	for _, tc := range []struct {
		key      string
		repeat   int
		wantSub  string
		wantHits int
	}{
		{"ENTER", 1, `"script":"mobile: keys"`, 1},
		{"TAB", 2, `"keys":["\t"]`, 2},
		{"HOME", 1, `"script":"mobile: pressButton"`, 1},
	} {
		t.Run(tc.key, func(t *testing.T) {
			d, reqs := remoteKeyDriver(t, &remoteKeyStub{
				activeStatus: 404,
				activeBody:   `{"value":{"error":"no such element","message":"none"}}`,
			})
			if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindPressKey, Key: tc.key, Repeat: tc.repeat}); err != nil {
				t.Fatalf("Execute(%s): %v", tc.key, err)
			}
			hits := 0
			for _, r := range reqs() {
				if strings.Contains(r, "/element/active") || strings.Contains(r, "/value") {
					t.Errorf("%s must not touch active element or /value: %s", tc.key, r)
				}
				if strings.Contains(r, tc.wantSub) {
					hits++
				}
			}
			if hits != tc.wantHits {
				t.Fatalf("hits for %s = %d, want %d; reqs=%v", tc.wantSub, hits, tc.wantHits, reqs())
			}
		})
	}
}

func TestSimulatorPressKeyBackspaceUnchanged(t *testing.T) {
	d, f, _ := newTestDriver(t, driver.IOS, nil)
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindPressKey, Key: "DEL", Repeat: 3}); err != nil {
		t.Fatal(err)
	}
	if countPaths(f, "/wda/keys") != 3 {
		t.Fatalf("simulator /wda/keys count = %d, want 3", countPaths(f, "/wda/keys"))
	}
	if countPaths(f, "/element/active") != 0 {
		t.Fatalf("simulator must not call /element/active")
	}
}
