package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

const testToken = "0123456789abcdef0123456789abcdef0123456789abcdef"

func writeToken(t *testing.T, mode os.FileMode, tok string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(p, []byte(tok+"\n"), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
	return p
}

type httpEnv struct {
	url    string
	host   string
	srv    *Server
	op     *fakeOpener
	client *http.Client
}

func startHTTP(t *testing.T, origins ...string) *httpEnv {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	op := newFakeOpener(listScene(3, 0))
	srv, err := New(Config{
		Config: testConfig(dir, "off"), Opener: op, Home: dir,
		HTTP: HTTPConfig{Listen: ln.Addr().String(), TokenFile: writeToken(t, 0o600, testToken), AllowedOrigins: origins},
	})
	if err != nil {
		t.Fatal(err)
	}
	h, err := srv.HTTPHandler()
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: h}
	go func() { _ = hs.Serve(ln) }()
	t.Cleanup(func() { _ = hs.Close(); srv.Close() })
	return &httpEnv{url: "http://" + ln.Addr().String() + "/mcp", host: ln.Addr().String(), srv: srv, op: op, client: &http.Client{}}
}

func (e *httpEnv) do(t *testing.T, method, url, body string, hdr map[string]string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range hdr {
		if strings.EqualFold(k, "Host") {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

const initBody = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`

func TestHTTPAuthHostOrigin(t *testing.T) {
	e := startHTTP(t, "https://app.example.com")
	good := map[string]string{"Authorization": "Bearer " + testToken}
	with := func(extra map[string]string) map[string]string {
		m := map[string]string{}
		for k, v := range good {
			m[k] = v
		}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	cases := []struct {
		name   string
		method string
		url    string
		hdr    map[string]string
		want   int
	}{
		{"no token", "POST", e.url, nil, 401},
		{"wrong token", "POST", e.url, map[string]string{"Authorization": "Bearer " + strings.Repeat("x", 48)}, 401},
		{"wrong scheme", "POST", e.url, map[string]string{"Authorization": "Basic " + testToken}, 401},
		{"good token", "POST", e.url, good, 200},
		{"bad host", "POST", e.url, with(map[string]string{"Host": "evil.example.com:" + strings.Split(e.host, ":")[1]}), 403},
		{"bad host no token", "POST", e.url, map[string]string{"Host": "evil.example.com"}, 403},
		{"foreign origin", "POST", e.url, with(map[string]string{"Origin": "https://evil.example.com"}), 403},
		{"null origin", "POST", e.url, with(map[string]string{"Origin": "null"}), 403},
		{"loopback origin", "POST", e.url, with(map[string]string{"Origin": "http://localhost:3000"}), 200},
		{"allowed origin", "POST", e.url, with(map[string]string{"Origin": "https://app.example.com"}), 200},
		{"allowed origin is exact", "POST", e.url, with(map[string]string{"Origin": "https://app.example.com:8443"}), 403},
		{"wrong path", "POST", "http://" + e.host + "/sse", good, 404},
		{"legacy message path", "POST", "http://" + e.host + "/message", good, 404},
		{"root path", "POST", "http://" + e.host + "/", good, 404},
		{"no event stream", "GET", e.url, good, 405},
		{"get without token", "GET", e.url, nil, 401},
		{"delete without token", "DELETE", e.url, nil, 401},
	}
	for _, c := range cases {
		body := ""
		if c.method == "POST" {
			body = initBody
		}
		resp, b := e.do(t, c.method, c.url, body, c.hdr)
		if resp.StatusCode != c.want {
			t.Errorf("%s: status %d, want %d (%s)", c.name, resp.StatusCode, c.want, b)
		}
	}
}

func TestHTTPToolCallUsesBearerIdentity(t *testing.T) {
	e := startHTTP(t)
	hdr := map[string]string{"Authorization": "Bearer " + testToken}
	resp, b := e.do(t, "POST", e.url, initBody, hdr)
	if resp.StatusCode != 200 || !strings.Contains(b, `"protocolVersion":"2025-11-25"`) {
		t.Fatalf("initialize: %d %s", resp.StatusCode, b)
	}
	sid := resp.Header.Get("Mcp-Session-Id")
	if sid != "" {
		hdr["Mcp-Session-Id"] = sid
	}
	hdr["Mcp-Protocol-Version"] = "2025-11-25"
	e.do(t, "POST", e.url, `{"jsonrpc":"2.0","method":"notifications/initialized"}`, hdr)
	call := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"start_session","arguments":{"requestId":"r","target":"tv"}}}`
	resp, b = e.do(t, "POST", e.url, call, hdr)
	if resp.StatusCode != 200 {
		t.Fatalf("tools/call: %d %s", resp.StatusCode, b)
	}
	var out struct {
		Result struct {
			StructuredContent struct {
				OK   bool `json:"ok"`
				Data struct {
					SessionID string `json:"sessionId"`
				} `json:"data"`
			} `json:"structuredContent"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(b), &out); err != nil || !out.Result.StructuredContent.OK {
		t.Fatalf("start_session over HTTP: %v %s", err, b)
	}
	sum := sha256.Sum256([]byte(testToken))
	want := "bearer:" + hex.EncodeToString(sum[:])[:16]
	sessID := out.Result.StructuredContent.Data.SessionID
	e.srv.reg.mu.Lock()
	owner := e.srv.reg.active[sessID].owner
	e.srv.reg.mu.Unlock()
	if owner != want {
		t.Errorf("owner = %q, want %q", owner, want)
	}
}

func TestHTTPStartupRefusals(t *testing.T) {
	dir := t.TempDir()
	mk := func(h HTTPConfig) error {
		srv, err := New(Config{Config: testConfig(dir, "off"), Opener: newFakeOpener(listScene(1, 0)), Home: dir, HTTP: h})
		if err != nil {
			t.Fatal(err)
		}
		_, err = srv.HTTPHandler()
		return err
	}
	tok := writeToken(t, 0o600, testToken)
	if err := mk(HTTPConfig{Listen: "127.0.0.1:7331", TokenFile: tok}); err != nil {
		t.Fatalf("loopback without TLS refused: %v", err)
	}
	if err := mk(HTTPConfig{Listen: "[::1]:7331", TokenFile: tok}); err != nil {
		t.Fatalf("IPv6 loopback refused: %v", err)
	}
	refused := map[string]HTTPConfig{
		"non-loopback without TLS": {Listen: "0.0.0.0:7331", TokenFile: tok},
		"named host without TLS":   {Listen: "example.com:7331", TokenFile: tok},
		"all interfaces":           {Listen: ":7331", TokenFile: tok},
		"cert without key":         {Listen: "127.0.0.1:7331", TokenFile: tok, TLSCert: "c.pem"},
		"no token file":            {Listen: "127.0.0.1:7331"},
		"missing token file":       {Listen: "127.0.0.1:7331", TokenFile: filepath.Join(dir, "nope")},
		"short token":              {Listen: "127.0.0.1:7331", TokenFile: writeToken(t, 0o600, "short")},
		"bad listen":               {Listen: "7331", TokenFile: tok},
	}
	if runtime.GOOS != "windows" {
		refused["token mode 0644"] = HTTPConfig{Listen: "127.0.0.1:7331", TokenFile: writeToken(t, 0o644, testToken)}
		refused["token mode 0640"] = HTTPConfig{Listen: "127.0.0.1:7331", TokenFile: writeToken(t, 0o640, testToken)}
	}
	for name, h := range refused {
		err := mk(h)
		if e, ok := errcode.As(err); !ok || e.Code != errcode.InvalidInput {
			t.Errorf("%s: err = %v, want INVALID_INPUT", name, err)
		}
	}
	// Non-loopback with TLS paths is accepted (the files are read by the listener, not here).
	if err := mk(HTTPConfig{Listen: "0.0.0.0:7331", TokenFile: tok, TLSCert: "c.pem", TLSKey: "k.pem"}); err != nil {
		t.Errorf("non-loopback with TLS refused: %v", err)
	}
	// 0400 is stricter than 0600 and accepted.
	if runtime.GOOS != "windows" {
		if err := mk(HTTPConfig{Listen: "127.0.0.1:7331", TokenFile: writeToken(t, 0o400, testToken)}); err != nil {
			t.Errorf("token mode 0400 refused: %v", err)
		}
	}
}
