package worker

import (
	"archive/zip"
	"bufio"
	"bytes"
	"crypto/tls"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"
)

func lowerBodyBudget(t *testing.T, d time.Duration) {
	t.Helper()
	old := bodyReadBudget
	bodyReadBudget = d
	t.Cleanup(func() { bodyReadBudget = old })
}

// stalled sends method path as ctl-a over mTLS with Content-Length: n and only the first byte of the body, keeps
// the connection open, and returns the answer and how long the worker took to answer and close the connection.
func (e *testEnv) stalled(method, path string, n int, first byte) (*http.Response, Envelope, time.Duration) {
	e.t.Helper()
	return e.stalledAs("ctl-a", method, path, n, first)
}

// stalledAs is stalled with the client certificate of cn.
func (e *testEnv) stalledAs(cn, method, path string, n int, first byte) (*http.Response, Envelope, time.Duration) {
	e.t.Helper()
	cert, key := e.pki.Client(e.t, cn)
	cfg, err := ClientTLS(e.pki.CAFile, cert, key)
	if err != nil {
		e.t.Fatal(err)
	}
	host := strings.TrimPrefix(e.ts.URL, "https://")
	conn, err := tls.Dial("tcp", host, cfg)
	if err != nil {
		e.t.Fatal(err)
	}
	defer conn.Close()
	start := time.Now()
	req := method + " " + path + " HTTP/1.1\r\nHost: " + host + "\r\nContent-Type: application/json\r\nContent-Length: " +
		strconv.Itoa(n) + "\r\n\r\n" + string(first)
	if _, err := io.WriteString(conn, req); err != nil {
		e.t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		e.t.Fatalf("%s %s: no answer to a stalled body: %v", method, path, err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if _, err := br.ReadByte(); err != io.EOF {
		e.t.Fatalf("%s %s: connection not closed after the answer: %v", method, path, err)
	}
	var env Envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		e.t.Fatalf("%s %s: not an envelope: %s", method, path, raw)
	}
	return resp, env, time.Since(start)
}

func wantBodyTimeout(t *testing.T, what string, resp *http.Response, env Envelope, took, budget time.Duration) {
	t.Helper()
	if resp.StatusCode != http.StatusRequestTimeout || env.OK || env.Error == nil || env.Error.Code != "ACTION_TIMEOUT" ||
		env.Error.Outcome != "not_started" {
		t.Fatalf("%s: %d %+v", what, resp.StatusCode, env.Error)
	}
	if took > budget+time.Second {
		t.Fatalf("%s: answered after %v, budget %v", what, took, budget)
	}
}

func TestStalledJSONBodyTimesOut(t *testing.T) {
	lowerBodyBudget(t, 200*time.Millisecond)
	e := newEnv(t, nil)
	c := e.client("ctl-a")

	resp, env, took := e.stalled("POST", "/v1/sessions", 100, '{')
	wantBodyTimeout(t, "session create", resp, env, took, bodyReadBudget)
	if n := e.op.opens(); n != 0 {
		t.Fatalf("a stalled create opened %d sessions", n)
	}

	id := e.create(c)
	resp, env, took = e.stalled("POST", "/v1/sessions/"+id+"/commands", 100, '{')
	wantBodyTimeout(t, "command", resp, env, took, bodyReadBudget)
	resp, env, took = e.stalled("POST", "/v1/sessions/"+id+"/heartbeat", 100, '{')
	wantBodyTimeout(t, "heartbeat", resp, env, took, bodyReadBudget)

	// After the stalls, whole requests on fresh connections still work, so the deadline did not leak.
	if st, env := e.command(c, id, "get_screen", map[string]any{}); st != 200 || !env.OK {
		t.Fatalf("get_screen after stalls: %d %+v", st, env.Error)
	}
}

func TestStalledUploadTimesOut(t *testing.T) {
	lowerBodyBudget(t, 200*time.Millisecond)
	e := newEnv(t, nil)
	good := testAPK(t, demoApp)
	n := len(good)
	resp, env, took := e.stalled("PUT", "/v1/artifacts/"+sumHex(good), n, good[0])
	wantBodyTimeout(t, "upload", resp, env, took, uploadReadBudget(int64(n)))
}

// TestStalledBodyOnEarlyRejection: a request that is refused before its body is read (an unlisted client, an
// unknown session or route, a bad upload path) still answers within the budget, because net/http drains the unread
// body before it completes the response and the read deadline is set before any check (T70n).
func TestStalledBodyOnEarlyRejection(t *testing.T) {
	lowerBodyBudget(t, 200*time.Millisecond)
	e := newEnv(t, nil)
	cases := []struct {
		cn, method, path string
		status           int
		code             string
	}{
		{"intruder", "POST", "/v1/sessions", 403, "POLICY_DENIED"},
		{"ctl-a", "POST", "/v1/sessions/bad.id/commands", 404, "SESSION_NOT_FOUND"},
		{"ctl-a", "POST", "/v1/nope", 404, "INVALID_INPUT"},
		{"ctl-a", "PUT", "/v1/artifacts/NOT-A-SHA", 400, "INVALID_INPUT"},
	}
	for _, c := range cases {
		resp, env, took := e.stalledAs(c.cn, c.method, c.path, 100, '{')
		if resp.StatusCode != c.status || env.OK || env.Error == nil || env.Error.Code != c.code {
			t.Errorf("%s %s as %s: %d %+v", c.method, c.path, c.cn, resp.StatusCode, env.Error)
		}
		if took > bodyReadBudget+time.Second {
			t.Errorf("%s %s as %s: answered after %v, budget %v", c.method, c.path, c.cn, took, bodyReadBudget)
		}
	}
	if n := e.op.opens(); n != 0 {
		t.Fatalf("opener called %d times", n)
	}
}

// TestBodyOnBodylessRouteRefused: GET and DELETE take no body; one that announces a body is answered 400 with
// the worker envelope and the connection is closed, within the budget, whatever the route (T70n).
func TestBodyOnBodylessRouteRefused(t *testing.T) {
	lowerBodyBudget(t, 200*time.Millisecond)
	e := newEnv(t, nil)
	c := e.client("ctl-a")
	id := e.create(c)
	for _, rq := range [][2]string{
		{"GET", "/v1/info"}, {"GET", "/v1/devices"}, {"DELETE", "/v1/sessions/" + id},
		{"GET", "/v1/sessions/" + id + "/artifacts/a1"}, {"HEAD", "/v1/info"},
	} {
		resp, env, took := e.stalledHead(rq[0], rq[1])
		if resp.StatusCode != http.StatusBadRequest || (rq[0] != "HEAD" && (env.OK || env.Error == nil || env.Error.Code != "INVALID_INPUT")) {
			t.Errorf("%s %s with a body: %d %+v", rq[0], rq[1], resp.StatusCode, env.Error)
		}
		if took > bodyReadBudget+time.Second {
			t.Errorf("%s %s with a body: answered after %v, budget %v", rq[0], rq[1], took, bodyReadBudget)
		}
	}
	// The session was not deleted by the refused DELETE, and bodyless requests still work.
	if st, env := e.command(c, id, "get_screen", map[string]any{}); st != 200 || !env.OK {
		t.Fatalf("get_screen after refused requests: %d %+v", st, env.Error)
	}
	if st, env := e.do(c, "GET", "/v1/info", nil); st != 200 || !env.OK {
		t.Fatalf("info: %d %+v", st, env.Error)
	}
	if st, env := e.do(c, "DELETE", "/v1/sessions/"+id, nil); st != 200 || !env.OK {
		t.Fatalf("delete: %d %+v", st, env.Error)
	}
}

// stalledHead is stalled for any method, including HEAD (whose answer has no body to decode).
func (e *testEnv) stalledHead(method, path string) (*http.Response, Envelope, time.Duration) {
	e.t.Helper()
	if method != "HEAD" {
		return e.stalled(method, path, 100, '{')
	}
	cert, key := e.pki.Client(e.t, "ctl-a")
	cfg, err := ClientTLS(e.pki.CAFile, cert, key)
	if err != nil {
		e.t.Fatal(err)
	}
	host := strings.TrimPrefix(e.ts.URL, "https://")
	conn, err := tls.Dial("tcp", host, cfg)
	if err != nil {
		e.t.Fatal(err)
	}
	defer conn.Close()
	start := time.Now()
	if _, err := io.WriteString(conn, "HEAD "+path+" HTTP/1.1\r\nHost: "+host+"\r\nContent-Length: 100\r\n\r\n{"); err != nil {
		e.t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, &http.Request{Method: "HEAD"})
	if err != nil {
		e.t.Fatalf("HEAD %s: no answer to a stalled body: %v", path, err)
	}
	resp.Body.Close()
	if _, err := br.ReadByte(); err != io.EOF {
		e.t.Fatalf("HEAD %s: connection not closed after the answer: %v", path, err)
	}
	return resp, Envelope{}, time.Since(start)
}

// TestLongCommandOutlivesBodyBudget: once the body is read the deadline is cleared, so a command that runs longer
// than the body budget is answered normally (T70n keeps T70i's clearing).
func TestLongCommandOutlivesBodyBudget(t *testing.T) {
	lowerBodyBudget(t, 100*time.Millisecond)
	e := newEnv(t, nil)
	c := e.client("ctl-a")
	id := e.create(c)
	d := e.op.last()
	d.mu.Lock()
	d.delay = 4 * bodyReadBudget // Execute waits this long unless the request context ends first
	d.mu.Unlock()
	start := time.Now()
	if st, env := e.command(c, id, "press_dpad", map[string]any{"key": "DOWN"}); st != 200 || !env.OK {
		t.Fatalf("long press_dpad: %d %+v", st, env.Error)
	}
	if took := time.Since(start); took <= bodyReadBudget {
		t.Fatalf("command took %v: not longer than the budget, the test proves nothing", took)
	}
}

// slowReader hands out its bytes with a pause before every part bytes.
type slowReader struct {
	data  []byte
	part  int
	left  int // bytes left in the current part
	pause time.Duration
}

func (r *slowReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	if r.left == 0 {
		time.Sleep(r.pause)
		r.left = r.part
	}
	n := copy(p[:min(len(p), r.left)], r.data)
	r.data, r.left = r.data[n:], r.left-n
	return n, nil
}

func TestUploadWithinScaledBudget(t *testing.T) {
	lowerBodyBudget(t, 200*time.Millisecond)
	e := newEnv(t, nil)
	c := e.client("ctl-a")

	// Full speed.
	good := testAPK(t, demoApp)
	if st, env := e.put(c, sumHex(good), good); st != 200 || !env.OK {
		t.Fatalf("full-speed upload: %d %+v", st, env.Error)
	}

	// A 2 MiB upload that takes longer than bodyReadBudget but stays above the 1 MiB/s minimum rate succeeds.
	big := paddedAPK(t, 2<<20)
	req, _ := http.NewRequest("PUT", e.ts.URL+"/v1/artifacts/"+sumHex(big), &slowReader{data: big, part: 256 << 10, pause: 60 * time.Millisecond})
	req.ContentLength = int64(len(big))
	start := time.Now()
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if took := time.Since(start); took <= bodyReadBudget {
		t.Fatalf("upload took %v: not slower than the base budget, the test proves nothing", took)
	}
	if resp.StatusCode != 200 {
		t.Fatalf("slow upload within the scaled budget: %d %s", resp.StatusCode, raw)
	}
}

// paddedAPK is testAPK with a stored (uncompressed) padding entry, so it is larger than size bytes.
func paddedAPK(t *testing.T, size int) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("AndroidManifest.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(testAXML(demoApp)); err != nil {
		t.Fatal(err)
	}
	pw, err := zw.CreateHeader(&zip.FileHeader{Name: "pad.bin", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pw.Write(bytes.Repeat([]byte{7}, size)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
