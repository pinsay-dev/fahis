package mcp

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/target"
)

// stalledPost sends an authenticated POST announcing Content-Length: 100 and only "{", then waits for the answer.
// It returns the response and how long the server took to answer and close the connection.
func stalledPost(t *testing.T, host string, extra string) (*http.Response, string, time.Duration) {
	t.Helper()
	conn, err := net.Dial("tcp", host)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	start := time.Now()
	req := "POST /mcp HTTP/1.1\r\nHost: " + host + "\r\nAuthorization: Bearer " + testToken +
		"\r\nContent-Type: application/json\r\nAccept: application/json, text/event-stream\r\n" + extra +
		"Content-Length: 100\r\n\r\n{"
	if _, err := io.WriteString(conn, req); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatalf("no answer to a stalled body: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	// The server must close the connection: the next read is EOF, not a timeout.
	if _, err := br.ReadByte(); err != io.EOF {
		t.Fatalf("connection not closed after the 408: %v", err)
	}
	return resp, string(body), time.Since(start)
}

func TestHTTPStalledBodyTimesOut(t *testing.T) {
	old := bodyReadBudget
	bodyReadBudget = 200 * time.Millisecond
	t.Cleanup(func() { bodyReadBudget = old })
	e := startHTTP(t)

	resp, body, took := stalledPost(t, e.host, "")
	if resp.StatusCode != http.StatusRequestTimeout || !strings.Contains(body, `"error"`) || !strings.Contains(body, "-32600") {
		t.Fatalf("stalled body: %d %s", resp.StatusCode, body)
	}
	if took > bodyReadBudget+time.Second {
		t.Fatalf("stalled body answered after %v, budget %v", took, bodyReadBudget)
	}

	// The deadline is cleared once the body is read: the same server still serves whole requests, and a body
	// that arrives in parts within the budget is read in full.
	hdr := map[string]string{"Authorization": "Bearer " + testToken}
	if resp, b := e.do(t, "POST", e.url, initBody, hdr); resp.StatusCode != 200 {
		t.Fatalf("initialize after a stalled body: %d %s", resp.StatusCode, b)
	}
	pr, pw := io.Pipe()
	go func() {
		_, _ = io.WriteString(pw, initBody[:10])
		time.Sleep(50 * time.Millisecond)
		_, _ = io.WriteString(pw, initBody[10:])
		_ = pw.Close()
	}()
	req, _ := http.NewRequest("POST", e.url, pr)
	req.ContentLength = int64(len(initBody))
	req.Header.Set("Authorization", "Bearer "+testToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	r2, err := e.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r2.Body)
	r2.Body.Close()
	if r2.StatusCode != 200 || !strings.Contains(string(b), `"result"`) {
		t.Fatalf("body in parts: %d %s", r2.StatusCode, b)
	}
}

// stalledRaw sends method with the given headers, Content-Length: 100 and only "{" on conn, and returns the answer
// and how long it took. It fails unless the server closes the connection after the answer.
func stalledRaw(t *testing.T, conn net.Conn, method, host, hdr string) (*http.Response, string, time.Duration) {
	t.Helper()
	start := time.Now()
	req := method + " /mcp HTTP/1.1\r\nHost: " + host + "\r\n" + hdr +
		"Content-Type: application/json\r\nAccept: application/json, text/event-stream\r\nContent-Length: 100\r\n\r\n{"
	if _, err := io.WriteString(conn, req); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, &http.Request{Method: method})
	if err != nil {
		t.Fatalf("%s: no answer to a stalled body: %v", method, err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if _, err := br.ReadByte(); err != io.EOF {
		t.Fatalf("%s: connection not closed after the answer: %v", method, err)
	}
	return resp, string(body), time.Since(start)
}

const bearerHdr = "Authorization: Bearer " + testToken + "\r\n"

// TestHTTPBodyOnBodylessMethodRefused: GET, DELETE and HEAD take no body. net/http drains an unread body before it
// completes a response, so one that announces a body and stalls used to get no answer at all (review item 5); now
// it is answered 400 within the budget and the connection is closed (T70n).
func TestHTTPBodyOnBodylessMethodRefused(t *testing.T) {
	old := bodyReadBudget
	bodyReadBudget = 200 * time.Millisecond
	t.Cleanup(func() { bodyReadBudget = old })
	e := startHTTP(t)
	for _, method := range []string{"GET", "DELETE", "HEAD"} {
		for _, hdr := range []string{bearerHdr, ""} {
			conn, err := net.Dial("tcp", e.host)
			if err != nil {
				t.Fatal(err)
			}
			resp, body, took := stalledRaw(t, conn, method, e.host, hdr)
			conn.Close()
			if resp.StatusCode != http.StatusBadRequest || (method != "HEAD" && !strings.Contains(body, "-32600")) {
				t.Errorf("%s (auth %v): %d %s", method, hdr != "", resp.StatusCode, body)
			}
			if took > bodyReadBudget+time.Second {
				t.Errorf("%s (auth %v): answered after %v, budget %v", method, hdr != "", took, bodyReadBudget)
			}
		}
	}

	// Bodyless requests behave as before.
	hdr := map[string]string{"Authorization": "Bearer " + testToken}
	if resp, b := e.do(t, "GET", e.url, "", hdr); resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("bodyless GET: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.do(t, "DELETE", e.url, "", hdr); resp.StatusCode == http.StatusBadRequest && strings.Contains(b, "takes no body") {
		t.Fatalf("bodyless DELETE refused as carrying a body: %d %s", resp.StatusCode, b)
	}
	if resp, b := e.do(t, "POST", e.url, initBody, hdr); resp.StatusCode != 200 {
		t.Fatalf("initialize: %d %s", resp.StatusCode, b)
	}
}

// TestHTTPStalledBodyOnEarlyRefusal: a POST refused before its body is read (no token, wrong host, wrong path)
// still answers within the budget, because the read deadline is set before any check (T70n).
func TestHTTPStalledBodyOnEarlyRefusal(t *testing.T) {
	old := bodyReadBudget
	bodyReadBudget = 200 * time.Millisecond
	t.Cleanup(func() { bodyReadBudget = old })
	e := startHTTP(t)
	cases := []struct {
		name, host, hdr string
		want            int
	}{
		{"no token", e.host, "", 401},
		{"wrong token", e.host, "Authorization: Bearer " + strings.Repeat("x", 48) + "\r\n", 401},
		{"bad host", "evil.example.com", bearerHdr, 403},
	}
	for _, c := range cases {
		conn, err := net.Dial("tcp", e.host)
		if err != nil {
			t.Fatal(err)
		}
		resp, body, took := stalledRaw(t, conn, "POST", c.host, c.hdr)
		conn.Close()
		if resp.StatusCode != c.want {
			t.Errorf("%s: %d %s", c.name, resp.StatusCode, body)
		}
		if took > bodyReadBudget+time.Second {
			t.Errorf("%s: answered after %v, budget %v", c.name, took, bodyReadBudget)
		}
	}
}

// pipeListener serves connections handed to it over net.Pipe (the reviewer's probe, ported).
type pipeListener struct {
	conn chan net.Conn
	done chan struct{}
	once sync.Once
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conn:
		return c, nil
	case <-l.done:
		return nil, net.ErrClosed
	}
}
func (l *pipeListener) Close() error { l.once.Do(func() { close(l.done) }); return nil }
func (l *pipeListener) Addr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 7331}
}

// TestHTTPStalledBodyOverPipe is the reviewer's net.Pipe probe (REVIEW-p6-fix-gpt.md item 5): an http.Server serves
// the MCP handler and a client announces Content-Length: 100, sends "{" and stalls. POST gets 408; GET, DELETE and
// HEAD get 400; each within the budget, with the connection closed.
func TestHTTPStalledBodyOverPipe(t *testing.T) {
	old := bodyReadBudget
	bodyReadBudget = 75 * time.Millisecond
	t.Cleanup(func() { bodyReadBudget = old })
	dir := t.TempDir()
	s, err := New(Config{Config: testConfig(dir, "off"), Opener: newFakeOpener(listScene(3, 0)), Home: dir,
		HTTP: HTTPConfig{Listen: "127.0.0.1:7331", TokenFile: writeToken(t, 0o600, testToken)}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	h, err := s.HTTPHandler()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"POST": 408, "GET": 400, "DELETE": 400, "HEAD": 400}
	for _, method := range []string{"POST", "GET", "DELETE", "HEAD"} {
		t.Run(method, func(t *testing.T) {
			client, server := net.Pipe()
			defer client.Close()
			ln := &pipeListener{conn: make(chan net.Conn, 1), done: make(chan struct{})}
			ln.conn <- server
			hs := &http.Server{Handler: h}
			go func() { _ = hs.Serve(ln) }()
			defer hs.Close()
			resp, body, took := stalledRaw(t, client, method, "127.0.0.1:7331", bearerHdr)
			if resp.StatusCode != want[method] {
				t.Fatalf("%s: %d %s", method, resp.StatusCode, body)
			}
			if took > bodyReadBudget+time.Second {
				t.Fatalf("%s: answered after %v, budget %v", method, took, bodyReadBudget)
			}
		})
	}
}

// slowOpener opens after a pause, or fails when its context ends first.
type slowOpener struct {
	*fakeOpener
	pause time.Duration
}

func (o slowOpener) Open(ctx context.Context, opt target.Options) (*target.Opened, error) {
	select {
	case <-time.After(o.pause):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return o.fakeOpener.Open(ctx, opt)
}

// TestHTTPLongCallOutlivesBodyBudget: once a POST body is read the deadline is cleared, so a tool call that runs
// longer than the budget is answered normally; T70n's deadline for every request does not cut it.
func TestHTTPLongCallOutlivesBodyBudget(t *testing.T) {
	old := bodyReadBudget
	bodyReadBudget = 100 * time.Millisecond
	t.Cleanup(func() { bodyReadBudget = old })
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	srv, err := New(Config{Config: testConfig(dir, "off"), Home: dir,
		Opener: slowOpener{fakeOpener: newFakeOpener(listScene(3, 0)), pause: 4 * bodyReadBudget},
		HTTP:   HTTPConfig{Listen: ln.Addr().String(), TokenFile: writeToken(t, 0o600, testToken)}})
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
	e := &httpEnv{url: "http://" + ln.Addr().String() + "/mcp", host: ln.Addr().String(), srv: srv, client: &http.Client{}}

	hdr := map[string]string{"Authorization": "Bearer " + testToken}
	resp, b := e.do(t, "POST", e.url, initBody, hdr)
	if resp.StatusCode != 200 {
		t.Fatalf("initialize: %d %s", resp.StatusCode, b)
	}
	if sid := resp.Header.Get("Mcp-Session-Id"); sid != "" {
		hdr["Mcp-Session-Id"] = sid
	}
	hdr["Mcp-Protocol-Version"] = "2025-11-25"
	e.do(t, "POST", e.url, `{"jsonrpc":"2.0","method":"notifications/initialized"}`, hdr)
	start := time.Now()
	call := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"start_session","arguments":{"requestId":"r","target":"tv"}}}`
	resp, b = e.do(t, "POST", e.url, call, hdr)
	if resp.StatusCode != 200 || !strings.Contains(b, `"ok":true`) {
		t.Fatalf("long start_session: %d %s", resp.StatusCode, b)
	}
	if took := time.Since(start); took <= bodyReadBudget {
		t.Fatalf("call took %v: not longer than the budget, the test proves nothing", took)
	}
}
