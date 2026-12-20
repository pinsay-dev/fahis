//go:build !windows

package qatizen

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeDevTools is qa's DevTools HTTP endpoint on loopback: /json/version answers Browser, /json/list (and /json)
// the pages. With Upstream set (a real Chrome's base URL), /json/version and /json/list are fetched from it and every
// page URL is passed through Rewrite, while webSocketDebuggerUrl stays Chrome's own: the page then looks as if it
// came from another origin, but Fahis still attaches to a real page (AC 6, URL prefix on a non-loopback origin).
type fakeDevTools struct {
	srv *httptest.Server

	mu       sync.Mutex
	Browser  string
	Pages    []map[string]any
	Upstream string
	Rewrite  func(pageURL string) string
	reqs     []string
}

func newFakeDevTools(t *testing.T) *fakeDevTools {
	t.Helper()
	f := &fakeDevTools{Browser: "Chrome/63.0.3239.0"}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

// Base is the endpoint as a target's devtools value: http://127.0.0.1:PORT.
func (f *fakeDevTools) Base() string { return f.srv.URL }

// Requests returns the paths requested so far.
func (f *fakeDevTools) Requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.reqs...)
}

func (f *fakeDevTools) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.reqs = append(f.reqs, r.Method+" "+r.URL.Path)
	upstream, rewrite, browser := f.Upstream, f.Rewrite, f.Browser
	pages := append([]map[string]any(nil), f.Pages...)
	f.mu.Unlock()

	w.Header().Set("Content-Type", "application/json; charset=UTF-8")
	switch strings.TrimSuffix(r.URL.Path, "/") {
	case "/json/version":
		if upstream != "" {
			body, err := getBody(upstream + "/json/version")
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			_, _ = w.Write(body)
			return
		}
		// Chromium 63's reply shape: extra members Fahis must ignore.
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Browser": browser, "Protocol-Version": "1.2", "User-Agent": "Mozilla/5.0 (qa fake)",
			"V8-Version": "6.3.292.48", "WebKit-Version": "537.36 (@qa)",
		})
	case "/json/list", "/json":
		if upstream != "" {
			body, err := getBody(upstream + "/json/list")
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			var list []map[string]any
			if err := json.Unmarshal(body, &list); err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			for _, p := range list {
				if u, ok := p["url"].(string); ok && rewrite != nil {
					p["url"] = rewrite(u)
				}
			}
			_ = json.NewEncoder(w).Encode(list)
			return
		}
		_ = json.NewEncoder(w).Encode(pages)
	default:
		http.NotFound(w, r)
	}
}

func getBody(u string) ([]byte, error) {
	c := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil}}
	resp, err := c.Get(u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, 1<<20))
}

// fakePage is one /json/list entry.
func fakePage(id, typ, pageURL, ws string) map[string]any {
	return map[string]any{
		"id": id, "type": typ, "title": "qa " + id, "url": pageURL, "description": "",
		"devtoolsFrontendUrl":  "/devtools/inspector.html?ws=" + strings.TrimPrefix(ws, "ws://"),
		"webSocketDebuggerUrl": ws,
	}
}

// closedPort returns a loopback port nothing listens on (bound, then released).
func closedPort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(l.Addr().String())
	_ = l.Close()
	return port
}
