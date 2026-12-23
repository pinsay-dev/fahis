package android

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const remoteAuth = "Basic c2VjcmV0LWtleTpzZWNyZXQtdmFsdWU="

func remoteClient(srv *httptest.Server, remote bool) *UIA2 {
	c := &UIA2{BaseURL: srv.URL + "/wd/hub", SessionID: "sess-1"}
	if remote {
		c.Remote = &RemoteHub{Authorization: remoteAuth}
	}
	return c
}

func TestUIA2Remote_AuthorizationHeader(t *testing.T) {
	for _, remote := range []bool{true, false} {
		var mu sync.Mutex
		var got []string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			got = append(got, r.Header.Get("Authorization"))
			mu.Unlock()
			_, _ = io.WriteString(w, `{"value":null}`)
		}))
		c := remoteClient(srv, remote)
		ctx := context.Background()
		if err := c.Status(ctx); err != nil {
			t.Fatal(err)
		}
		if err := c.Status(ctx); err != nil {
			t.Fatal(err)
		}
		srv.Close()
		if len(got) != 2 {
			t.Fatalf("remote=%v: %d requests", remote, len(got))
		}
		for _, h := range got {
			if remote && h != remoteAuth {
				t.Errorf("remote: Authorization = %q", h)
			}
			if !remote && h != "" {
				t.Errorf("local: Authorization = %q, want none", h)
			}
		}
	}
}

func TestUIA2Remote_CheckBaseURL(t *testing.T) {
	remote := func(u string) error { return (&UIA2{BaseURL: u, Remote: &RemoteHub{}}).checkBaseURL() }
	if err := remote("https://hub.example.com/wd/hub"); err != nil {
		t.Errorf("https hub refused: %v", err)
	}
	for _, u := range []string{"http://127.0.0.1:4444/wd/hub", "http://localhost:4444", "http://[::1]:4444"} {
		if err := remote(u); err != nil {
			t.Errorf("%s refused: %v", u, err)
		}
	}
	for _, u := range []string{"http://hub.example.com", "https://k:s@hub.example.com", "https://hub.example.com/?a=b", "https://hub.example.com/#f", "https:hub.example.com", "ftp://hub.example.com", "https:///x"} {
		err := remote(u)
		if err == nil {
			t.Errorf("%s accepted", u)
			continue
		}
		if !strings.Contains(err.Error(), "remote hub URL must be https:// (http only for loopback) without credentials") {
			t.Errorf("%s: %v", u, err)
		}
	}
	if err := (&UIA2{BaseURL: "https://hub.example.com/wd/hub"}).checkBaseURL(); err == nil {
		t.Error("local mode accepted https")
	}
	if err := (&UIA2{BaseURL: "http://127.0.0.1:4723/wd/hub"}).checkBaseURL(); err != nil {
		t.Errorf("local mode refused loopback: %v", err)
	}
}

func TestUIA2Remote_UnknownMembers(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"value":null,"state":"success","hCode":1,"status":0}`)
	}))
	defer srv.Close()
	if err := remoteClient(srv, true).Status(context.Background()); err != nil {
		t.Errorf("remote refused extra members: %v", err)
	}
	if err := remoteClient(srv, false).Status(context.Background()); err == nil {
		t.Error("local accepted extra members")
	}
}

func TestUIA2Remote_HubErrors(t *testing.T) {
	long := strings.Repeat("x", 300)
	cases := []struct {
		name    string
		status  int
		body    string
		code    errcode.Code
		gone    bool
		contain string
		exclude string
	}{
		{"401", 401, `{"message":"Please include your client_key","value":{"error":"session not created","message":"nope"}}`, errcode.PrerequisiteMissing, false, "TestingBot rejected the credentials (HTTP 401)", ""},
		{"404", 404, "{\"message\":\"Session abc ended 15 s ago: no new command…\\nmore\"}", errcode.SessionNotFound, true, "testingbot hub HTTP 404: Session abc ended 15 s ago: no new command…", "more"},
		{"403 plain", 403, `{"message":"forbidden"}`, errcode.PrerequisiteMissing, false, "testingbot hub HTTP 403: forbidden", ""},
		{"403 w3c", 403, `{"status":13,"value":{"error":"invalid argument","message":"Command \"am\" is not allowed"}}`, errcode.InvalidInput, false, `Command "am" is not allowed`, "testingbot hub"},
		{"500 non-json", 500, `<html>`, errcode.DriverError, false, "testingbot hub HTTP 500: non-JSON response", ""},
		{"502 long", 502, `{"message":"` + long + `"}`, errcode.DriverError, false, "testingbot hub HTTP 502: " + strings.Repeat("x", 200), strings.Repeat("x", 201)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			err := remoteClient(srv, true).Status(context.Background())
			if err == nil {
				t.Fatal("no error")
			}
			var e *errcode.Error
			if !errors.As(err, &e) || e.Code != tc.code {
				t.Fatalf("err = %v, want code %v", err, tc.code)
			}
			if errors.Is(err, driver.ErrDeviceGone) != tc.gone {
				t.Errorf("ErrDeviceGone = %v, want %v", !tc.gone, tc.gone)
			}
			if !strings.Contains(err.Error(), tc.contain) {
				t.Errorf("err %q lacks %q", err, tc.contain)
			}
			if tc.exclude != "" && strings.Contains(err.Error(), tc.exclude) {
				t.Errorf("err %q contains %q", err, tc.exclude)
			}
			for _, secret := range []string{remoteAuth, "c2VjcmV0", "Basic"} {
				if strings.Contains(err.Error(), secret) {
					t.Errorf("err leaks %q: %v", secret, err)
				}
			}
		})
	}
}

func TestUIA2Remote_401MutatingNotStarted(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		_, _ = io.WriteString(w, `{}`)
	}))
	defer srv.Close()
	err := remoteClient(srv, true).Execute(context.Background(), "mobile: x", nil, nil, true)
	var e *errcode.Error
	if !errors.As(err, &e) || e.Code != errcode.PrerequisiteMissing || e.Outcome != errcode.NotStarted {
		t.Fatalf("err = %#v", err)
	}
}

func TestUIA2Remote_ExecuteAndDevice(t *testing.T) {
	var mu sync.Mutex
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, r.Method+" "+r.URL.Path+" "+string(b))
		mu.Unlock()
		switch r.URL.Path {
		case "/wd/hub/session/sess-1/execute/sync":
			_, _ = io.WriteString(w, `{"value":{"androidId":"abc","extra":1},"state":"success"}`)
		case "/wd/hub/session/sess-1/appium/device/current_package":
			_, _ = io.WriteString(w, `{"value":"com.example.app"}`)
		case "/wd/hub/session/sess-1/appium/device/current_activity":
			_, _ = io.WriteString(w, `{"value":".Main"}`)
		case "/wd/hub/session":
			_, _ = io.WriteString(w, `{"value":{"sessionId":"s9","capabilities":{"deviceName":"RF1"}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := remoteClient(srv, true)
	ctx := context.Background()

	var info struct {
		AndroidID string `json:"androidId"`
	}
	if err := c.Execute(ctx, "mobile: deviceInfo", nil, &info, false); err != nil {
		t.Fatal(err)
	}
	if info.AndroidID != "abc" {
		t.Errorf("info = %+v", info)
	}
	if err := c.Execute(ctx, "mobile: shell", map[string]any{"command": "ls"}, nil, true); err != nil {
		t.Fatal(err)
	}
	if want := `POST /wd/hub/session/sess-1/execute/sync {"args":[{}],"script":"mobile: deviceInfo"}`; bodies[0] != want {
		t.Errorf("body 0 = %s, want %s", bodies[0], want)
	}
	if want := `POST /wd/hub/session/sess-1/execute/sync {"args":[{"command":"ls"}],"script":"mobile: shell"}`; bodies[1] != want {
		t.Errorf("body 1 = %s, want %s", bodies[1], want)
	}
	if p, err := c.CurrentPackage(ctx); err != nil || p != "com.example.app" {
		t.Errorf("CurrentPackage = %q, %v", p, err)
	}
	if a, err := c.CurrentActivity(ctx); err != nil || a != ".Main" {
		t.Errorf("CurrentActivity = %q, %v", a, err)
	}
	if c.SessionCapabilities != nil {
		t.Error("SessionCapabilities set before CreateSession")
	}
	if err := c.CreateSession(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if string(c.SessionCapabilities) != `{"deviceName":"RF1"}` || c.SessionID != "s9" {
		t.Errorf("caps = %s sid = %s", c.SessionCapabilities, c.SessionID)
	}
}

func TestDriver_CapOverridesAndFocusHook(t *testing.T) {
	xmlData := readSyntheticFixture(t, "login_ar.xml")
	runner := &driverFakeRunner{
		handler: func(_ context.Context, args []string) ([]byte, []byte, error) {
			joined := strings.Join(args, " ")
			switch {
			case strings.Contains(joined, "dumpsys"):
				return nil, nil, errors.New("dumpsys must not run when Focus is set")
			case strings.Contains(joined, "getprop persist.sys.locale"):
				return []byte("\n"), nil, nil
			case strings.Contains(joined, "getprop ro.product.locale"):
				return []byte("ar-SA\n"), nil, nil
			}
			return nil, nil, errors.New("unexpected adb command: " + joined)
		},
	}
	uia2, _ := newDriverTestUIA2Server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/wd/hub/session/sess-1/source" {
			writeUIA2JSON(w, string(xmlData))
			return
		}
		http.NotFound(w, r)
	})
	d := New(Config{
		ADB:          NewADB("adb", runner),
		Serial:       "emulator-5580",
		UIA2:         uia2,
		CapOverrides: driver.Capabilities{driver.CapVideo: driver.Unsupported("x")},
		Focus: func(context.Context) (string, string, error) {
			return "com.remote.app", "com.remote.app/.Main", nil
		},
	})
	caps, _ := d.Capabilities(context.Background())
	if got := caps.Get(driver.CapVideo); got.Status != driver.StatusUnsupported {
		t.Errorf("video = %+v, want unsupported", got)
	}
	if got := caps.Get(driver.CapTap); got.Status != driver.StatusSupported {
		t.Errorf("tap = %+v, want supported", got)
	}
	obs, err := d.Observe(context.Background(), driver.ObserveOptions{})
	if err != nil {
		t.Fatalf("Observe: %v", err)
	}
	if obs.AppID != "com.remote.app" {
		t.Errorf("AppID = %q, want com.remote.app", obs.AppID)
	}
}

func TestUIA2Remote_FindElementsBody(t *testing.T) {
	for _, remote := range []bool{true, false} {
		var body string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			body = string(b)
			_, _ = io.WriteString(w, `{"value":[]}`)
		}))
		if _, err := remoteClient(srv, remote).FindElements(context.Background(), "xpath", "//a"); err != nil {
			t.Fatal(err)
		}
		srv.Close()
		if remote {
			if body != `{"using":"xpath","value":"//a"}` {
				t.Errorf("remote body = %s", body)
			}
		} else if body != `{"context":"","selector":"//a","strategy":"xpath"}` {
			t.Errorf("local body = %s", body)
		}
	}
}

// A hub speaks Appium's value command, which drops "replace" and appends to the field's text; only mobile: replaceElementValue replaces it.
func TestUIA2Remote_SetTextReplaces(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		body    string // the answer to replaceElementValue
		calls   []string
		code    errcode.Code // "" = no error
		outcome errcode.Outcome
	}{
		{"replaced", 200, `{"value":null}`, []string{"execute"}, "", ""},
		{"unknown method: the old way", 404, `{"value":{"error":"unknown method","message":"Unknown mobile command"}}`, []string{"execute", "value"}, "", ""},
		{"unknown command: the old way", 404, `{"value":{"error":"unknown command","message":"Unknown mobile command"}}`, []string{"execute", "value"}, "", ""},
		{"refused by the server: no second write", 400, `{"value":{"error":"invalid element state","message":"Cannot set the element to 'x'"}}`, []string{"execute"}, errcode.DriverError, errcode.Failed},
		{"no usable answer: no second write", 502, `<html>`, []string{"execute"}, errcode.UncertainOutcome, errcode.Unknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				switch r.URL.Path {
				case "/wd/hub/session/sess-1/execute/sync":
					calls = append(calls, "execute")
					if want := `{"args":[{"elementId":"el-1","text":"abX"}],"script":"mobile: replaceElementValue"}`; string(b) != want {
						t.Errorf("body = %s, want %s", b, want)
					}
					w.WriteHeader(tc.status)
					_, _ = io.WriteString(w, tc.body)
				case "/wd/hub/session/sess-1/element/el-1/value":
					calls = append(calls, "value")
					_, _ = io.WriteString(w, `{"value":null}`)
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			err := remoteClient(srv, true).SetText(context.Background(), "el-1", "abX", true)
			if tc.code == "" {
				if err != nil {
					t.Errorf("err = %v", err)
				}
			} else {
				var e *errcode.Error
				if !errors.As(err, &e) || e.Code != tc.code || e.Outcome != tc.outcome {
					t.Errorf("err = %#v, want %s, %s", err, tc.code, tc.outcome)
				}
			}
			if !slices.Equal(calls, tc.calls) {
				t.Errorf("calls = %v, want %v", calls, tc.calls)
			}
		})
	}
}

// A local UIA2 server knows "replace": one value request, as before.
func TestUIA2_SetTextLocalUsesValue(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got += r.URL.Path + " " + string(b)
		_, _ = io.WriteString(w, `{"value":null}`)
	}))
	defer srv.Close()
	if err := remoteClient(srv, false).SetText(context.Background(), "el-1", "abX", true); err != nil {
		t.Fatal(err)
	}
	if want := `/wd/hub/session/sess-1/element/el-1/value {"replace":true,"text":"abX"}`; got != want {
		t.Errorf("request = %s, want %s", got, want)
	}
}
