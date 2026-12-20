package target

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver/webtv"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const tizenApp = "FahisDemo0.demoweb"

// fakeDevTools serves /json/version and /json/list; list builds the page list from the server's own address.
func fakeDevTools(t *testing.T, list func(base string) []map[string]string) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/json/version":
			_ = json.NewEncoder(w).Encode(map[string]string{"Browser": "Chrome/63.0.3239.0", "Protocol-Version": "1.2", "User-Agent": "x"})
		case "/json/list":
			_ = json.NewEncoder(w).Encode(list(srv.URL))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func page(id, url, ws string) map[string]string {
	return map[string]string{"id": id, "type": "page", "title": "t", "url": url, "webSocketDebuggerUrl": ws}
}

func tizenCfg(tg config.Target) config.Config {
	return cfg(map[string]config.Target{"tv": tg}, tizenApp)
}

func openTizen(t *testing.T, c config.Config, launch, readOnly bool) (*Opened, error) {
	t.Helper()
	return Tizen{}.Open(context.Background(), Options{Config: c, TargetName: "tv", SessionID: "s1", Home: t.TempDir(), Launch: launch, ReadOnly: readOnly})
}

func wantErr(t *testing.T, err error, code errcode.Code, sub string) {
	t.Helper()
	got, msg := codeOf(t, err)
	if got != code || !strings.Contains(msg, sub) {
		t.Fatalf("got %s %q, want %s containing %q", got, msg, code, sub)
	}
}

func TestTizenOpenerRefusesSDBTargets(t *testing.T) {
	_, err := openTizen(t, tizenCfg(config.Target{Platform: "tizen", App: tizenApp, Device: "192.168.1.50:26101"}), false, false)
	wantErr(t, err, errcode.UnsupportedCapability, "set targets.tv.devtools")
}

func TestTizenOpenerPolicy(t *testing.T) {
	_, err := Tizen{}.Open(context.Background(), Options{Config: cfg(map[string]config.Target{"tv": {Platform: "tizen", App: tizenApp, DevTools: "http://127.0.0.1:1"}}, "other.app"), TargetName: "tv", SessionID: "s", Home: t.TempDir()})
	wantErr(t, err, errcode.PolicyDenied, "is not in allowedApps")

	// A config that skipped validation (MCP reload is validated, but the opener checks again) still never dials out.
	_, err = openTizen(t, tizenCfg(config.Target{Platform: "tizen", App: tizenApp, DevTools: "http://192.168.1.10:9222"}), false, false)
	wantErr(t, err, errcode.PolicyDenied, "must be loopback")

	_, err = openTizen(t, tizenCfg(config.Target{Platform: "tizen", App: tizenApp, DevTools: "http://127.0.0.1:1"}), true, true)
	wantErr(t, err, errcode.InvalidInput, "read-only sessions require launch:false")

	_, err = openTizen(t, cfg(map[string]config.Target{"tv": {Platform: "android", App: tizenApp, Device: "x"}}, tizenApp), false, false)
	wantErr(t, err, errcode.InvalidInput, "is not a tizen target")
}

func TestTizenOpenerEndpointDown(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	_, err = openTizen(t, tizenCfg(config.Target{Platform: "tizen", App: tizenApp, DevTools: "http://127.0.0.1:" + strconv.Itoa(port)}), false, false)
	wantErr(t, err, errcode.PrerequisiteMissing, "--remote-debugging-port="+strconv.Itoa(port))
}

func TestTizenOpenerPageSelectionErrors(t *testing.T) {
	ws := func(base string) string { return "ws" + strings.TrimPrefix(base, "http") + "/devtools/page/" }
	cases := []struct {
		name string
		list func(base string) []map[string]string
		page string
		code errcode.Code
		sub  string
	}{
		{"none, secrets stripped", func(b string) []map[string]string {
			return []map[string]string{page("1", "http://127.0.0.1:8080/other/index.html?token=secret#x", ws(b)+"1")}
		}, "", errcode.PrerequisiteMissing, "no open page matches the path segment /FahisDemo0/ (1 open pages: http://127.0.0.1:8080/other/index.html); set targets.tv.page"},
		{"two", func(b string) []map[string]string {
			return []map[string]string{page("1", "http://127.0.0.1:8080/FahisDemo0/index.html", ws(b)+"1"), page("2", "http://127.0.0.1:8080/FahisDemo0/index.html#2", ws(b)+"2")}
		}, "", errcode.AmbiguousSelector, "2 open pages match the path segment /FahisDemo0/"},
		{"non-loopback ws", func(b string) []map[string]string {
			return []map[string]string{page("1", "http://127.0.0.1:8080/FahisDemo0/index.html", "ws://192.168.1.10:9222/devtools/page/1")}
		}, "", errcode.PolicyDenied, "loopback ws URL"},
		{"wss ws", func(b string) []map[string]string {
			return []map[string]string{page("1", "http://127.0.0.1:8080/FahisDemo0/index.html", "wss://127.0.0.1:9222/devtools/page/1")}
		}, "", errcode.PolicyDenied, "loopback ws URL"},
		{"page segment", func(b string) []map[string]string {
			return []map[string]string{page("1", "file:///srv/FahisDemo0/index.html", ws(b)+"1")}
		}, "demo-web", errcode.PrerequisiteMissing, "path segment /demo-web/"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := fakeDevTools(t, c.list)
			_, err := openTizen(t, tizenCfg(config.Target{Platform: "tizen", App: tizenApp, DevTools: srv.URL, Page: c.page}), false, false)
			wantErr(t, err, c.code, c.sub)
			if strings.Contains(err.Error(), "secret") {
				t.Fatalf("error leaks the query: %v", err)
			}
		})
	}
}

// TestTizenOpenerReleasesLeaseOnDialFailure: a selected page whose WebSocket does not answer fails the open, and a
// second open of the same page is not SESSION_BUSY (the lease was released).
func TestTizenOpenerReleasesLeaseOnDialFailure(t *testing.T) {
	srv := fakeDevTools(t, func(b string) []map[string]string {
		return []map[string]string{page("1", "http://127.0.0.1:8080/FahisDemo0/index.html", "ws"+strings.TrimPrefix(b, "http")+"/not-a-websocket")}
	})
	c := tizenCfg(config.Target{Platform: "tizen", App: tizenApp, DevTools: srv.URL})
	home := t.TempDir()
	for i := range 2 {
		_, err := Tizen{}.Open(context.Background(), Options{Config: c, TargetName: "tv", SessionID: "s" + strconv.Itoa(i), Home: home})
		if err == nil {
			t.Fatal("open succeeded without a CDP WebSocket")
		}
		if code := errcode.CodeOf(err); code == errcode.SessionBusy {
			t.Fatalf("open %d: lease kept after a failed open: %v", i, err)
		}
	}
}

func TestTizenPageMatcher(t *testing.T) {
	cases := []struct {
		app, page string
		want      webtv.PageMatcher
		bad       bool
	}{
		{tizenApp, "", webtv.PageMatcher{Segment: "FahisDemo0"}, false},
		{"demo-web", "", webtv.PageMatcher{Segment: "demo-web"}, false},
		{tizenApp, "demo-web", webtv.PageMatcher{Segment: "demo-web"}, false},
		{tizenApp, "https://staging.example.com/tv/", webtv.PageMatcher{Prefix: "https://staging.example.com/tv/"}, false},
		{"a/b", "", webtv.PageMatcher{}, true},
		{"..", "", webtv.PageMatcher{}, true},
	}
	for _, c := range cases {
		got, err := TizenPageMatcher("tv", config.Target{App: c.app, Page: c.page})
		if c.bad {
			if errcode.CodeOf(err) != errcode.InvalidInput {
				t.Errorf("%q: err %v", c.app, err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%q %q: got %+v %v", c.app, c.page, got, err)
		}
	}
}
