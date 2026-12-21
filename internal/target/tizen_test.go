package target

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver/webtv"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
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

// TestTizenLeaseNameIgnoresLoopbackAlias: every loopback spelling of one port reaches the same browser, so it gives
// the same lease (review: two sessions drove one page through 127.0.0.1 and localhost). Other ports and other pages
// do not share it.
func TestTizenLeaseNameIgnoresLoopbackAlias(t *testing.T) {
	p := webtv.Target{ID: "ABC123", WebSocketDebuggerURL: "ws://127.0.0.1:9222/devtools/page/ABC123"}
	want := tizenLeaseName("http://127.0.0.1:9222", p)
	for _, base := range []string{"http://localhost:9222", "http://LOCALHOST:9222", "HTTP://127.0.0.1:9222", "http://[::1]:9222"} {
		if got := tizenLeaseName(base, p); got != want {
			t.Errorf("%s: lease %s, want %s", base, got, want)
		}
	}
	if tizenLeaseName("http://127.0.0.1:9223", webtv.Target{ID: "ABC123", WebSocketDebuggerURL: "ws://127.0.0.1:9223/devtools/page/ABC123"}) == want {
		t.Error("another port shares the lease")
	}
	if tizenLeaseName("http://127.0.0.1:9222", webtv.Target{ID: "DEF456"}) == want {
		t.Error("another page shares the lease")
	}
	noID := webtv.Target{WebSocketDebuggerURL: "ws://127.0.0.1:9222/devtools/page/X"}
	if tizenLeaseName("http://127.0.0.1:9222", noID) != tizenLeaseName("http://localhost:9222", webtv.Target{WebSocketDebuggerURL: "ws://localhost:9222/devtools/page/X"}) {
		t.Error("a page without an id is keyed by its WebSocket host")
	}
}

// TestTizenOpenerBusyThroughLoopbackAlias: a page leased through 127.0.0.1 is SESSION_BUSY when opened through
// localhost on the same port.
func TestTizenOpenerBusyThroughLoopbackAlias(t *testing.T) {
	srv := fakeDevTools(t, func(b string) []map[string]string {
		return []map[string]string{page("1", "http://127.0.0.1:8080/FahisDemo0/index.html", "ws"+strings.TrimPrefix(b, "http")+"/devtools/page/1")}
	})
	home := t.TempDir()
	held, err := session.LeaseStore{Dir: session.LeaseDir(home)}.Acquire(tizenLeaseName(srv.URL, webtv.Target{ID: "1"}), "s0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Release() }()
	alias := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	c := tizenCfg(config.Target{Platform: "tizen", App: tizenApp, DevTools: alias})
	_, err = Tizen{}.Open(context.Background(), Options{Config: c, TargetName: "tv", SessionID: "s1", Home: home})
	wantErr(t, err, errcode.SessionBusy, "")
}

// TestTizenLeaseNameCanonicalPort: the lease follows the WebSocket the session drives, with the port as a number
// (CodeRabbit: 9222 and 09222 are one port; two discovery endpoints advertising one page share its lease).
func TestTizenLeaseNameCanonicalPort(t *testing.T) {
	p := webtv.Target{ID: "ABC123", WebSocketDebuggerURL: "ws://127.0.0.1:9222/devtools/page/ABC123"}
	want := tizenLeaseName("http://127.0.0.1:9222", p)
	if got := tizenLeaseName("http://localhost:09222", webtv.Target{ID: "ABC123", WebSocketDebuggerURL: "ws://localhost:09222/devtools/page/ABC123"}); got != want {
		t.Errorf("09222: lease %s, want %s", got, want)
	}
	if got := tizenLeaseName("http://127.0.0.1:9333", p); got != want {
		t.Errorf("another discovery port for the same page WebSocket: lease %s, want %s", got, want)
	}
	if tizenLeaseName("http://127.0.0.1:9222", webtv.Target{ID: "ABC123", WebSocketDebuggerURL: "ws://127.0.0.1:9223/devtools/page/ABC123"}) == want {
		t.Error("a page WebSocket on another port shares the lease")
	}
	if tizenLeaseName("http://127.0.0.1:09222", webtv.Target{ID: "ABC123"}) != tizenLeaseName("http://127.0.0.1:9222", webtv.Target{ID: "ABC123"}) {
		t.Error("without a WebSocket URL the endpoint port is not canonical")
	}
}

func TestReadInitScript(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, b []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if got, err := readInitScript("f", write("ok.js", []byte("window.tizen = {};"))); err != nil || got != "window.tizen = {};" {
		t.Fatalf("%q %v", got, err)
	}
	for path, sub := range map[string]string{
		filepath.Join(dir, "none.js"):    "does not exist",
		dir:                              "is not a file",
		write("empty.js", []byte(" \n")): "is empty",
		write("binary.js", []byte{0xff, 0xfe, 'x'}):                 "is not UTF-8",
		write("big.js", bytes.Repeat([]byte("x"), maxInitScript+1)): "larger than 1 MiB",
	} {
		_, err := readInitScript("targets.tv.initScript", path)
		wantErr(t, err, errcode.InvalidInput, sub)
		wantErr(t, err, errcode.InvalidInput, "targets.tv.initScript")
	}
	_, err := readInitScript("targets.tv.initScript", filepath.Join(dir, "none.js"))
	if !errors.Is(err, fs.ErrNotExist) || errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("missing file: %v (code %s)", err, errcode.CodeOf(err))
	}
}
