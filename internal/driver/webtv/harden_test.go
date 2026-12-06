package webtv

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// --- f1: secret-safe errors -------------------------------------------------------------------------------

const leakText = "s3cr3t<&>-كلمة-٤٢"

var leakParts = []string{"s3cr3t", "كلمة", "٤٢", "u003c", "u0026", "<&>"}

func assertNoLeak(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error")
	}
	for e := err; e != nil; e = errors.Unwrap(e) {
		for _, form := range []string{e.Error(), fmt.Sprintf("%#v %+v", e, e)} {
			for _, p := range leakParts {
				if strings.Contains(form, p) {
					t.Fatalf("error level %T leaks %q: %s", e, p, form)
				}
			}
		}
	}
}

func expressionOf(p json.RawMessage) string {
	var in struct{ Expression string }
	_ = json.Unmarshal(p, &in)
	return in.Expression
}

func fillDriver(t *testing.T, fillReply func(expr string, id int64) cdpReply) *Driver {
	t.Helper()
	base := probeTable(nil, "")
	f := newFakeCDP(t, func(m string, p json.RawMessage) cdpReply {
		if m == "Runtime.evaluate" {
			if expr := expressionOf(p); expr != "1+1" {
				return fillReply(expr, 0)
			}
		}
		return base(m, p)
	})
	d, err := New(context.Background(), dialFake(t, f), Options{Platform: driver.Tizen, AppID: "demo-web", Back: TizenBack})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func fillLeak(d *Driver) error {
	_, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindFill, Handle: "1", Text: leakText, Replace: true, InputMode: "set_text"})
	return err
}

func TestFillErrorsNeverEchoText(t *testing.T) {
	cases := map[string]func(expr string, id int64) cdpReply{
		"echoed in error message": func(expr string, _ int64) cdpReply { return cdpReply{code: -32602, msg: "bad " + expr} },
		"echoed in malformed result": func(expr string, _ int64) cdpReply {
			return cdpReply{result: map[string]any{"result": expr}}
		},
		"echoed as duplicate member": func(expr string, _ int64) cdpReply {
			q, _ := json.Marshal(expr)
			return cdpReply{raw: func(id int64) string {
				return fmt.Sprintf(`{"id":%d,"result":{%s:1,%s:2}}`, id, q, q)
			}}
		},
		"echoed as case twin": func(expr string, _ int64) cdpReply {
			q, _ := json.Marshal(expr)
			return cdpReply{raw: func(id int64) string {
				return fmt.Sprintf(`{"id":%d,"result":{"result":{"type":"string","value":%s},"Result":{}}}`, id, q)
			}}
		},
		"echoed in script result": func(expr string, _ int64) cdpReply {
			return cdpReply{result: map[string]any{"result": map[string]any{"type": "string", "value": `{"found":true,"editable":true,"match":true,` + strings.Trim(expr, "()") + `}`}}}
		},
	}
	for name, reply := range cases {
		t.Run(name, func(t *testing.T) {
			d := fillDriver(t, reply)
			assertNoLeak(t, fillLeak(d))
		})
	}
}

func TestCallSensitiveErrorShape(t *testing.T) {
	f := newFakeCDP(t, func(_ string, p json.RawMessage) cdpReply {
		return cdpReply{code: -32602, msg: "bad " + expressionOf(p)}
	})
	c := dialFake(t, f)
	err := c.CallSensitive(context.Background(), "Runtime.evaluate", map[string]any{"expression": leakText}, nil)
	if err == nil || !strings.HasSuffix(err.Error(), "cdp Runtime.evaluate: error -32602") {
		t.Fatalf("got %v", err)
	}
	var pe *Error
	if errors.As(err, &pe) {
		t.Fatalf("sensitive error wraps a protocol *Error with a message: %+v", pe)
	}
	assertNoLeak(t, err)
}

// --- f2: redirects ----------------------------------------------------------------------------------------

func TestDiscoveryDoesNotFollowRedirects(t *testing.T) {
	var hits atomic.Int32
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`[]`))
	}))
	defer second.Close()
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, second.URL+"/json/list", http.StatusFound)
	}))
	defer first.Close()
	_, err := PageWebSocketURL(context.Background(), first.URL, "")
	if errcode.CodeOf(err) != errcode.DriverError {
		t.Fatalf("got %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("redirect target received %d requests", hits.Load())
	}
}

// --- f3: strict protocol JSON -----------------------------------------------------------------------------

func TestStrictProtocolRepliesFailClosed(t *testing.T) {
	cases := map[string]func(id int64) string{
		"duplicate id":       func(id int64) string { return fmt.Sprintf(`{"id":%d,"id":%d,"result":{}}`, id, id) },
		"result twins":       func(id int64) string { return fmt.Sprintf(`{"id":%d,"Result":{"n":1},"result":{"n":2}}`, id) },
		"nested duplicate":   func(id int64) string { return fmt.Sprintf(`{"id":%d,"result":{"n":1,"n":2}}`, id) },
		"duplicate in event": func(int64) string { return `{"method":"X.y","params":{"a":1,"a":2}}` },
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFakeCDP(t, func(string, json.RawMessage) cdpReply { return cdpReply{raw: raw} })
			c := dialFake(t, f)
			var out struct {
				N int `json:"n"`
			}
			err := c.Call(context.Background(), "A.b", nil, &out)
			if errcode.CodeOf(err) != errcode.DriverError || out.N != 0 {
				t.Fatalf("got %v out=%+v", err, out)
			}
			if err := c.Call(context.Background(), "A.c", nil, nil); errcode.CodeOf(err) != errcode.DriverError {
				t.Fatalf("client still usable: %v", err)
			}
		})
	}
}

func TestStrictResultDuplicateAndUnknownAllowed(t *testing.T) {
	f := newFakeCDP(t, func(string, json.RawMessage) cdpReply {
		return cdpReply{result: map[string]any{"n": 7, "extra": map[string]any{"x": 1}}}
	})
	c := dialFake(t, f)
	var out struct {
		N int `json:"n"`
	}
	if err := c.Call(context.Background(), "A.b", nil, &out); err != nil || out.N != 7 {
		t.Fatalf("%v %+v", err, out)
	}
	raw := newFakeCDP(t, func(string, json.RawMessage) cdpReply {
		return cdpReply{raw: func(id int64) string { return fmt.Sprintf(`{"id":%d,"result":{"n":1,"N":2}}`, id) }}
	})
	if err := dialFake(t, raw).Call(context.Background(), "A.b", nil, &out); err == nil {
		t.Fatal("case-confusable result member accepted")
	}
}

func TestDiscoveryListStrict(t *testing.T) {
	base := listServer(t, `[{"id":"1","type":"page","url":"x","webSocketDebuggerUrl":"ws://127.0.0.1:1/a","webSocketDebuggerUrl":"ws://127.0.0.1:1/b"}]`)
	if _, err := PageWebSocketURL(context.Background(), base, ""); errcode.CodeOf(err) != errcode.DriverError {
		t.Fatalf("duplicate: %v", err)
	}
	base = listServer(t, `[{"id":"1","type":"page","url":"x","webSocketDebuggerUrl":"ws://127.0.0.1:1/a","description":"","devtoolsFrontendUrl":"/x"}]`)
	if got, err := PageWebSocketURL(context.Background(), base, ""); err != nil || got != "ws://127.0.0.1:1/a" {
		t.Fatalf("unknown members must pass: %q %v", got, err)
	}
}

func TestFillResultVariants(t *testing.T) {
	bad := []string{
		`{"found":true,"editable":true,"match":false,"match":true}`,
		`{"FOUND":true,"editable":true,"MATCH":true}`,
		`{"found":true,"editable":true,"match":true,"value":"x"}`,
		`{"found":true,"match":true}`,
		`{"found":true}`,
		`{"found":true,"editable":true}`,
		`{"found":true,"editable":false,"match":true}`,
		`{"found":false,"editable":true}`,
		`{"found":false,"match":false}`,
		`{}`,
		`not json`,
		`{"found":false,"editable":null}`,
		`{"found":true,"editable":false,"match":null}`,
		`{"found":null}`,
		`{"found":true,"editable":null}`,
		`{"found":true,"editable":true,"match":null}`,
		`{"found":"true"}`,
		`{"found":true,"Editable":true}`,
		`{"editable":false}`,
		`{"match":false}`,
	}
	for _, s := range bad {
		t.Run(s, func(t *testing.T) {
			d, _ := newTestDriver(t, nil, TizenBack, s)
			_, err := fill(d, "set_text", "1")
			e, ok := errcode.As(err)
			if !ok || e.Code != errcode.UncertainOutcome || e.Message != "fill result malformed" || e.Cause != nil || e.Outcome != errcode.Unknown {
				t.Fatalf("got %#v", err)
			}
		})
	}
}

// --- f4: handshake bound ----------------------------------------------------------------------------------

// rawServer accepts one connection, reads the request, writes whatever respond returns and keeps the
// connection open until the test ends.
func rawServer(t *testing.T, respond func(key string) []byte) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		br := bufio.NewReader(c)
		key := ""
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				return
			}
			if strings.HasPrefix(line, "Sec-WebSocket-Key:") {
				key = strings.TrimSpace(strings.TrimPrefix(line, "Sec-WebSocket-Key:"))
			}
			if line == "\r\n" {
				break
			}
		}
		_, _ = c.Write(respond(key))
		time.Sleep(3 * time.Second)
	}()
	return "ws://" + ln.Addr().String() + "/x"
}

func okHead(key string) string {
	return "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + acceptFor(key) + "\r\n"
}

func TestWSHandshakeBounds(t *testing.T) {
	cases := map[string]func(string) []byte{
		"9 KiB status line": func(string) []byte { return []byte("HTTP/1.1 101 " + strings.Repeat("a", 9<<10)) },
		"one 9 KiB header": func(k string) []byte {
			return []byte(okHead(k) + "X-Big: " + strings.Repeat("a", 9<<10) + "\r\n\r\n")
		},
		"200 headers of 100 bytes": func(k string) []byte {
			var b strings.Builder
			b.WriteString(okHead(k))
			for i := range 200 {
				fmt.Fprintf(&b, "X-H%03d: %s\r\n", i, strings.Repeat("a", 90))
			}
			b.WriteString("\r\n")
			return []byte(b.String())
		},
	}
	for name, respond := range cases {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			start := time.Now()
			_, err := dialWS(ctx, rawServer(t, respond), 0)
			if errcode.CodeOf(err) != errcode.ResourceLimit {
				t.Fatalf("got %v", err)
			}
			if time.Since(start) > time.Second {
				t.Fatalf("not rejected from the header bytes alone: %v", time.Since(start))
			}
		})
	}
}

func TestWSHandshakeKeepsBufferedFrame(t *testing.T) {
	url := rawServer(t, func(k string) []byte {
		return append([]byte(okHead(k)+"\r\n"), frame(1, true, []byte(`{"first":1}`))...)
	})
	w, err := dialWS(context.Background(), url, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer w.close()
	m, err := w.readMessage()
	if err != nil || string(m) != `{"first":1}` {
		t.Fatalf("got %q %v", m, err)
	}
}

// --- f5: write cancellation -------------------------------------------------------------------------------

func TestWriteCancelledBeforeAdmissionSendsNothing(t *testing.T) {
	f := newFakeCDP(t, func(string, json.RawMessage) cdpReply { return cdpReply{result: map[string]any{}} })
	c := dialFake(t, f)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.Call(ctx, "Input.dispatchKeyEvent", map[string]any{"type": "keyDown"}, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
	time.Sleep(100 * time.Millisecond)
	if n := len(f.methods()); n != 0 {
		t.Fatalf("server received %d requests", n)
	}
}

// silentPeer completes the handshake and never reads again.
func silentPeer(t *testing.T) *wsConn {
	t.Helper()
	stop := make(chan struct{})
	srv := newWSServer(t, false, func(c net.Conn, _ *bufio.Reader) {
		// Small buffers on both ends keep a loopback (Windows especially) from absorbing a 32 MiB write.
		if tc, ok := c.(*net.TCPConn); ok {
			_ = tc.SetReadBuffer(16 << 10)
		}
		// Never read again until the test ends (the hang guard only bounds a broken test).
		select {
		case <-stop:
		case <-time.After(time.Minute):
		}
	})
	t.Cleanup(func() { close(stop) })
	w, err := dialTest(t, srv, 0)
	if err != nil {
		t.Fatal(err)
	}
	if tc, ok := w.conn.(*net.TCPConn); ok {
		_ = tc.SetWriteBuffer(16 << 10)
	}
	t.Cleanup(func() { _ = w.close() })
	return w
}

// skipWindowsLoopbackWrite skips a blocked-peer test on Windows, where loopback accepts the whole 32 MiB write
// even with 16 KiB socket buffers, so the write never blocks.
func skipWindowsLoopbackWrite(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Windows loopback accepts the whole write; the blocked-peer deadline is checked on macOS and Linux")
	}
}

func TestWriteBlockedPeerHonorsDeadline(t *testing.T) {
	skipWindowsLoopbackWrite(t)
	w := silentPeer(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	type res struct {
		sent bool
		err  error
	}
	got := make(chan res, 1)
	go func() { s, err := w.writeText(ctx, make([]byte, 32<<20)); got <- res{s, err} }()
	var r res
	select {
	case r = <-got:
	case <-time.After(30 * time.Second):
		t.Fatal("write not bounded by its deadline (the peer never reads, so only the deadline can end it)")
	}
	if !errors.Is(r.err, context.DeadlineExceeded) && !isTimeout(r.err) {
		t.Fatalf("got %v", r.err)
	}
	if !r.sent {
		t.Fatal("expected a partial write to be reported")
	}
	if _, err := w.readMessage(); err == nil {
		t.Fatal("connection must be closed after a partial write")
	}
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

func TestWriteBlockedPeerCancelFunc(t *testing.T) {
	skipWindowsLoopbackWrite(t)
	w := silentPeer(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := w.writeText(ctx, make([]byte, 32<<20)); done <- err }()
	time.Sleep(150 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) && !isTimeout(err) {
			t.Fatalf("err = %v, want context.Canceled or a timeout", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("cancel did not interrupt the write")
	}
}

func TestWriterQueueHonorsContext(t *testing.T) {
	w := silentPeer(t)
	w.wsem <- struct{}{} // another writer holds the slot
	short, cancelShort := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancelShort()
	start := time.Now()
	sent, err := w.writeText(short, []byte("queued"))
	if !errors.Is(err, context.DeadlineExceeded) || sent {
		t.Fatalf("got sent=%v err=%v", sent, err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("queued writer ignored its context: %v", time.Since(start))
	}
	<-w.wsem
	if _, err := w.writeText(context.Background(), []byte("after")); err != nil {
		t.Fatalf("slot not released: %v", err)
	}
}

// --- f7: outcome certainty --------------------------------------------------------------------------------

func outcomeOf(t *testing.T, err error) (errcode.Code, errcode.Outcome) {
	t.Helper()
	e, ok := errcode.As(err)
	if !ok {
		t.Fatalf("not an errcode error: %v", err)
	}
	return e.Code, e.Outcome
}

// keyTable answers probes, then calls onKey(n, type) for each real key event (n counts from 1).
func keyDriver(t *testing.T, onKey func(n int, typ string) cdpReply) *Driver {
	t.Helper()
	base := probeTable(nil, "")
	var n atomic.Int32
	f := newFakeCDP(t, func(m string, p json.RawMessage) cdpReply {
		if m == "Input.dispatchKeyEvent" && !strings.Contains(string(p), "fahisProbe") {
			var in struct{ Type string }
			_ = json.Unmarshal(p, &in)
			return onKey(int(n.Add(1)), in.Type)
		}
		return base(m, p)
	})
	d, err := New(context.Background(), dialFake(t, f), Options{Platform: driver.Tizen, AppID: "demo-web", Back: TizenBack})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestFillReplyLostIsUncertain(t *testing.T) {
	d := fillDriver(t, func(string, int64) cdpReply { return cdpReply{drop: true} })
	code, out := outcomeOf(t, fillLeak(d))
	if code != errcode.UncertainOutcome || out != errcode.Unknown {
		t.Fatalf("got %s/%s", code, out)
	}
}

func TestFillProtocolRejectionIsKnown(t *testing.T) {
	d := fillDriver(t, func(string, int64) cdpReply { return cdpReply{code: -32000, msg: "no"} })
	code, out := outcomeOf(t, fillLeak(d))
	if code != errcode.DriverError || out != errcode.NotStarted {
		t.Fatalf("got %s/%s", code, out)
	}
}

func TestKeyUpFailsAfterKeyDownAck(t *testing.T) {
	for name, fail := range map[string]cdpReply{"dropped": {drop: true}, "error reply": {code: -32000, msg: "x"}} {
		t.Run(name, func(t *testing.T) {
			d := keyDriver(t, func(_ int, typ string) cdpReply {
				if typ == "keyUp" {
					return fail
				}
				return cdpReply{result: map[string]any{}}
			})
			code, out := outcomeOf(t, press(d, "UP", 0))
			if code != errcode.UncertainOutcome || out != errcode.Unknown {
				t.Fatalf("got %s/%s", code, out)
			}
		})
	}
}

func TestRepeatFailsOnSecondPress(t *testing.T) {
	d := keyDriver(t, func(n int, _ string) cdpReply {
		if n == 3 { // keyDown of the 2nd press
			return cdpReply{code: -32000, msg: "x"}
		}
		return cdpReply{result: map[string]any{}}
	})
	code, out := outcomeOf(t, press(d, "DOWN", 3))
	if code != errcode.UncertainOutcome || out != errcode.Unknown {
		t.Fatalf("got %s/%s", code, out)
	}
}

func TestFirstEventRejectedIsKnown(t *testing.T) {
	d := keyDriver(t, func(int, string) cdpReply { return cdpReply{code: -32000, msg: "x"} })
	code, out := outcomeOf(t, press(d, "UP", 0))
	if code != errcode.DriverError || out != errcode.NotStarted {
		t.Fatalf("got %s/%s", code, out)
	}
}

func TestPreDispatchFailureStaysNotStarted(t *testing.T) {
	d := keyDriver(t, func(int, string) cdpReply { return cdpReply{result: map[string]any{}} })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := d.Execute(ctx, driver.ResolvedAction{Kind: driver.KindPressKey, Key: "UP"})
	if code, out := outcomeOf(t, err); code != errcode.DriverError || out != errcode.NotStarted || !errors.Is(err, context.Canceled) {
		t.Fatalf("press: %s/%s %v", code, out, err)
	}
	_, err = d.Execute(ctx, driver.ResolvedAction{Kind: driver.KindFill, Handle: "1", Text: "x", InputMode: "set_text"})
	if code, out := outcomeOf(t, err); code != errcode.DriverError || out != errcode.NotStarted {
		t.Fatalf("fill: %s/%s", code, out)
	}
	_ = d.Close(context.Background())
	if code, out := outcomeOf(t, press(d, "UP", 0)); code != errcode.DriverError || out != errcode.NotStarted {
		t.Fatalf("closed: %s/%s", code, out)
	}
}

// --- f8: UTF-8 --------------------------------------------------------------------------------------------

func TestWSInvalidUTF8Rejected(t *testing.T) {
	srv := newWSServer(t, false, func(c net.Conn, _ *bufio.Reader) {
		_, _ = c.Write(frame(1, true, []byte("{\"a\":\"\xff\"}")))
		time.Sleep(200 * time.Millisecond)
	})
	w, err := dialTest(t, srv, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer w.close()
	if _, err := w.readMessage(); err == nil {
		t.Fatal("invalid UTF-8 accepted")
	}
}

func TestWSMultibyteSplitAcrossFragments(t *testing.T) {
	srv := newWSServer(t, false, func(c net.Conn, _ *bufio.Reader) {
		_, _ = c.Write(frame(1, false, []byte("a\xd9"))) // first byte of U+0645
		_, _ = c.Write(frame(0, true, []byte("\x85b")))  // second byte
	})
	w, err := dialTest(t, srv, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer w.close()
	m, err := w.readMessage()
	if err != nil || string(m) != "aمb" {
		t.Fatalf("got %q %v", m, err)
	}
}

// --- T63d: outcome certainty after a fill dispatch --------------------------------------------------------

func TestFillMalformedRepliesAreUnknown(t *testing.T) {
	cases := map[string]cdpReply{
		"wrong remote object type": {result: map[string]any{"result": map[string]any{"type": "number", "value": 1}}},
		"non-string value":         {result: map[string]any{"result": map[string]any{"type": "string", "value": 5}}},
		"result of wrong shape":    {result: map[string]any{"result": "x"}},
		"exceptionDetails after setter": {result: map[string]any{
			"exceptionDetails": map[string]any{"text": "Uncaught", "exception": map[string]any{"description": "Error: " + leakText}}}},
		"case twin member": {raw: func(id int64) string {
			return fmt.Sprintf(`{"id":%d,"result":{"result":{"type":"string","value":"x","Type":"y"}}}`, id)
		}},
	}
	for name, reply := range cases {
		t.Run(name, func(t *testing.T) {
			d := fillDriver(t, func(string, int64) cdpReply { return reply })
			err := fillLeak(d)
			assertNoLeak(t, err)
			if code, out := outcomeOf(t, err); code != errcode.UncertainOutcome || out != errcode.Unknown {
				t.Fatalf("got %s/%s: %v", code, out, err)
			}
		})
	}
}

func TestFillMissingFoundIsUnknownEndToEnd(t *testing.T) {
	for _, v := range []string{`{"editable":false}`, `{"match":false}`} {
		d := fillDriver(t, func(string, int64) cdpReply {
			return cdpReply{result: map[string]any{"result": map[string]any{"type": "string", "value": v}}}
		})
		err := fillLeak(d)
		e, ok := errcode.As(err)
		if code, out := outcomeOf(t, err); code != errcode.UncertainOutcome || out != errcode.Unknown || !ok || e.Message != "fill result malformed" {
			t.Fatalf("%s: got %s/%s: %v", v, code, out, err)
		}
	}
}

func TestFillValidNotFoundStaysNotStarted(t *testing.T) {
	d := fillDriver(t, func(string, int64) cdpReply {
		return cdpReply{result: map[string]any{"result": map[string]any{"type": "string", "value": `{"found":false}`}}}
	})
	code, out := outcomeOf(t, fillLeak(d))
	if code != errcode.StaleReference || out != errcode.NotStarted {
		t.Fatalf("got %s/%s", code, out)
	}
	d = fillDriver(t, func(string, int64) cdpReply {
		return cdpReply{result: map[string]any{"result": map[string]any{"type": "string", "value": `{"found":true,"editable":false}`}}}
	})
	code, out = outcomeOf(t, fillLeak(d))
	if code != errcode.PreconditionFailed || out != errcode.NotStarted {
		t.Fatalf("got %s/%s", code, out)
	}
}

func TestKeyMalformedReplyIsUnknown(t *testing.T) {
	d := keyDriver(t, func(int, string) cdpReply {
		return cdpReply{raw: func(id int64) string { return fmt.Sprintf(`{"id":%d,"result":{},"result":{}}`, id) }}
	})
	code, out := outcomeOf(t, press(d, "UP", 0))
	if code != errcode.UncertainOutcome || out != errcode.Unknown {
		t.Fatalf("got %s/%s", code, out)
	}
}

func TestKeyMalformedAcksAreUnknown(t *testing.T) {
	bad := map[string]string{
		"null": `"result":null`, "array": `"result":[]`, "string": `"result":"x"`, "number": `"result":1`, "missing": `"x":1`,
	}
	for name, member := range bad {
		for _, which := range []int{1, 2} {
			t.Run(fmt.Sprintf("%s/event%d", name, which), func(t *testing.T) {
				d := keyDriver(t, func(n int, _ string) cdpReply {
					if n == which {
						return cdpReply{raw: func(id int64) string { return fmt.Sprintf(`{"id":%d,%s}`, id, member) }}
					}
					return cdpReply{result: map[string]any{}}
				})
				code, out := outcomeOf(t, press(d, "UP", 0))
				if code != errcode.UncertainOutcome || out != errcode.Unknown {
					t.Fatalf("got %s/%s", code, out)
				}
			})
		}
	}
}

// --- T63d: strict result failures close the client --------------------------------------------------------

func TestStrictResultFailureClosesClient(t *testing.T) {
	f := newFakeCDP(t, func(m string, _ json.RawMessage) cdpReply {
		if m == "A.hang" {
			return cdpReply{hang: true}
		}
		return cdpReply{raw: func(id int64) string { return fmt.Sprintf(`{"id":%d,"result":{"n":1,"N":2}}`, id) }}
	})
	c := dialFake(t, f)
	pending := make(chan error, 1)
	go func() { pending <- c.Call(context.Background(), "A.hang", nil, nil) }()
	time.Sleep(200 * time.Millisecond) // let the hanging call reach the endpoint
	var out struct {
		N int `json:"n"`
	}
	if err := c.Call(context.Background(), "A.bad", nil, &out); errcode.CodeOf(err) != errcode.DriverError {
		t.Fatalf("typed call: %v", err)
	}
	select {
	case err := <-pending:
		if errcode.CodeOf(err) != errcode.DriverError {
			t.Fatalf("pending call: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("pending call not failed")
	}
	for _, call := range []func() error{
		func() error { return c.Call(context.Background(), "A.c", nil, nil) },
		func() error { return c.CallSensitive(context.Background(), "A.c", nil, nil) },
	} {
		if err := call(); errcode.CodeOf(err) != errcode.DriverError {
			t.Fatalf("later call accepted: %v", err)
		}
	}
}
