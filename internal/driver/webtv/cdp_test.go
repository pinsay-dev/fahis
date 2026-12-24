package webtv

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// cdpReply is what the fake returns for a method.
type cdpReply struct {
	result any
	code   int // nonzero = protocol error
	msg    string
	hang   bool // never reply
	drop   bool // close the connection without a reply
	// raw, when set, sends this exact message text instead of a formatted reply.
	raw func(id int64) string
	// event, when set, is sent just before the reply, as the browser sends an event a command causes.
	event string
	// events are sent, in order, after event and before the reply.
	events []string
	// late is sent lateAfter after the reply, on its own.
	late      string
	lateAfter time.Duration
}

type fakeCDP struct {
	srv   *httptest.Server
	mu    sync.Mutex
	calls []fakeCall
	table func(method string, params json.RawMessage) cdpReply
	drop  chan struct{} // closed = drop connection on next request
}

type fakeCall struct {
	Method string
	Params json.RawMessage
}

func newFakeCDP(t *testing.T, table func(method string, params json.RawMessage) cdpReply) *fakeCDP {
	t.Helper()
	f := &fakeCDP{table: table, drop: make(chan struct{})}
	f.srv = newWSServer(t, false, func(c net.Conn, br *bufio.Reader) {
		var wmu sync.Mutex
		for {
			_, p, err := readClient(br)
			if err != nil {
				return
			}
			var req struct {
				ID     int64           `json:"id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			if json.Unmarshal(p, &req) != nil {
				return
			}
			f.mu.Lock()
			f.calls = append(f.calls, fakeCall{req.Method, req.Params})
			f.mu.Unlock()
			select {
			case <-f.drop:
				return
			default:
			}
			r := f.table(req.Method, req.Params)
			if r.hang {
				continue
			}
			if r.drop {
				return
			}
			go func() {
				wmu.Lock()
				defer wmu.Unlock()
				_, _ = c.Write(frame(1, true, []byte(`{"method":"Some.event","params":{}}`)))
				_, _ = c.Write(frame(1, true, []byte(`{"id":99999,"result":{}}`))) // unknown id
				if r.event != "" {
					_, _ = c.Write(frame(1, true, []byte(r.event)))
				}
				for _, e := range r.events {
					_, _ = c.Write(frame(1, true, []byte(e)))
				}
				var out []byte
				if r.raw != nil {
					out = []byte(r.raw(req.ID))
				} else if r.code != 0 {
					out, _ = json.Marshal(map[string]any{"id": req.ID, "error": map[string]any{"code": r.code, "message": r.msg}})
				} else {
					res, _ := json.Marshal(r.result)
					out, _ = json.Marshal(map[string]any{"id": req.ID, "result": json.RawMessage(res)})
				}
				_, _ = c.Write(frame(1, true, out))
				if r.late != "" {
					go func() {
						time.Sleep(r.lateAfter)
						wmu.Lock()
						defer wmu.Unlock()
						_, _ = c.Write(frame(1, true, []byte(r.late)))
					}()
				}
			}()
		}
	})
	return f
}

func (f *fakeCDP) url() string { return wsURLOf(f.srv) }

func (f *fakeCDP) methods() []fakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeCall(nil), f.calls...)
}

func dialFake(t *testing.T, f *fakeCDP) *Client {
	t.Helper()
	c, err := Dial(context.Background(), f.url())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestCDPConcurrentCalls(t *testing.T) {
	f := newFakeCDP(t, func(m string, p json.RawMessage) cdpReply {
		var in struct {
			N int `json:"n"`
		}
		_ = json.Unmarshal(p, &in)
		return cdpReply{result: map[string]int{"n": in.N}}
	})
	c := dialFake(t, f)
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var out struct {
				N int `json:"n"`
			}
			if err := c.Call(context.Background(), "Echo.n", map[string]int{"N": i}, &out); err != nil || out.N != i {
				t.Errorf("i=%d out=%d err=%v", i, out.N, err)
			}
		}()
	}
	wg.Wait()
}

func TestCDPMethodNotFound(t *testing.T) {
	f := newFakeCDP(t, func(string, json.RawMessage) cdpReply { return cdpReply{code: -32601, msg: "nope"} })
	c := dialFake(t, f)
	err := c.Call(context.Background(), "X.y", nil, nil)
	if !IsMethodNotFound(err) {
		t.Fatalf("got %v", err)
	}
	if err.Error() != "cdp X.y: -32601 nope" {
		t.Fatalf("message %q", err.Error())
	}
}

func TestCDPContextCancel(t *testing.T) {
	f := newFakeCDP(t, func(string, json.RawMessage) cdpReply { return cdpReply{hang: true} })
	c := dialFake(t, f)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := c.Call(ctx, "Slow.call", nil, nil); err != context.DeadlineExceeded {
		t.Fatalf("got %v", err)
	}
	c.mu.Lock()
	n := len(c.pending)
	c.mu.Unlock()
	if n != 0 {
		t.Fatalf("pending %d", n)
	}
}

func TestCDPServerDropFailsPending(t *testing.T) {
	f := newFakeCDP(t, func(string, json.RawMessage) cdpReply { return cdpReply{hang: true} })
	c := dialFake(t, f)
	close(f.drop)
	err := c.Call(context.Background(), "Any.call", nil, nil)
	if errcode.CodeOf(err) != errcode.DriverError {
		t.Fatalf("got %v", err)
	}
	if err := c.Call(context.Background(), "Again.call", nil, nil); errcode.CodeOf(err) != errcode.DriverError {
		t.Fatalf("after drop: %v", err)
	}
}

func TestCDPCloseIdempotent(t *testing.T) {
	f := newFakeCDP(t, func(string, json.RawMessage) cdpReply { return cdpReply{hang: true} })
	c := dialFake(t, f)
	errc := make(chan error, 1)
	go func() { errc <- c.Call(context.Background(), "Hang.call", nil, nil) }()
	time.Sleep(100 * time.Millisecond)
	_ = c.Close()
	_ = c.Close()
	if err := <-errc; errcode.CodeOf(err) != errcode.DriverError {
		t.Fatalf("got %v", err)
	}
}

func TestCDPErrorsDoNotLeakParams(t *testing.T) {
	const secret = "s3cr3t-pin-1234"
	f := newFakeCDP(t, func(string, json.RawMessage) cdpReply { return cdpReply{code: -32000, msg: "evaluation failed"} })
	c := dialFake(t, f)
	err := c.Call(context.Background(), "Runtime.evaluate", map[string]any{"expression": "set('" + secret + "')"}, nil)
	if err == nil || strings.Contains(err.Error(), secret) || strings.Contains(fmt.Sprintf("%+v %#v", err, err), secret) {
		t.Fatalf("err %v", err)
	}
}

func listServer(t *testing.T, body string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/json/list" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestPageWebSocketURL(t *testing.T) {
	base := listServer(t, `[
	 {"id":"1","type":"service_worker","url":"file:///sw","webSocketDebuggerUrl":"ws://127.0.0.1:1/a"},
	 {"id":"2","type":"page","url":"http://other/","webSocketDebuggerUrl":"ws://127.0.0.1:1/b"},
	 {"id":"3","type":"page","url":"file:///demo/index.html","webSocketDebuggerUrl":"ws://127.0.0.1:1/c"}]`)
	got, err := PageWebSocketURL(context.Background(), base, "file://")
	if err != nil || got != "ws://127.0.0.1:1/c" {
		t.Fatalf("got %q %v", got, err)
	}
	got, err = PageWebSocketURL(context.Background(), base, "")
	if err != nil || got != "ws://127.0.0.1:1/b" {
		t.Fatalf("any: %q %v", got, err)
	}
	if _, err := PageWebSocketURL(context.Background(), base, "https://none"); errcode.CodeOf(err) != errcode.DriverError {
		t.Fatalf("none: %v", err)
	}
}

func TestPageWebSocketURLPolicy(t *testing.T) {
	base := listServer(t, `[{"id":"1","type":"page","url":"x","webSocketDebuggerUrl":"ws://192.0.2.9:9222/p"}]`)
	if _, err := PageWebSocketURL(context.Background(), base, ""); errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("ws host: %v", err)
	}
	if _, err := PageWebSocketURL(context.Background(), "http://192.0.2.9:9222", ""); errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("base host: %v", err)
	}
}

func TestPageWebSocketURLCap(t *testing.T) {
	big := `[{"id":"1","type":"page","url":"x","title":"` + strings.Repeat("a", 1<<20) + `","webSocketDebuggerUrl":"ws://127.0.0.1:1/p"}]`
	base := listServer(t, big)
	if _, err := PageWebSocketURL(context.Background(), base, ""); errcode.CodeOf(err) != errcode.ResourceLimit {
		t.Fatalf("got %v", err)
	}
}

func TestListen(t *testing.T) {
	f := newFakeCDP(t, func(m string, p json.RawMessage) cdpReply {
		if m != "X.y" { // the listener's own call below must not start another one
			return cdpReply{result: map[string]any{}}
		}
		return cdpReply{result: map[string]any{}, event: `{"method":"Test.ev","params":{"n":1}}`}
	})
	c := dialFake(t, f)
	var mu sync.Mutex
	var got []string
	record := func(tag string) func(json.RawMessage) {
		return func(p json.RawMessage) {
			mu.Lock()
			defer mu.Unlock()
			got = append(got, tag+string(p))
		}
	}
	snapshot := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), got...)
	}
	stopSome := c.listen("Some.event", record("some"))
	stopEv := c.listen("Test.ev", record("ev"))
	c.listen("Other.ev", record("other"))
	if err := c.Call(context.Background(), "X.y", nil, nil); err != nil {
		t.Fatal(err)
	}
	if want := []string{`some{}`, `ev{"n":1}`}; strings.Join(snapshot(), "|") != strings.Join(want, "|") {
		t.Fatalf("got %v, want %v", snapshot(), want)
	}
	stopSome()
	stopEv()
	if err := c.Call(context.Background(), "X.y", nil, nil); err != nil {
		t.Fatal(err)
	}
	if n := len(snapshot()); n != 2 {
		t.Fatalf("events after stop: %v", snapshot())
	}

	// a listener that makes a Call from its own goroutine does not deadlock the reader
	called := make(chan error, 1)
	c.listen("Test.ev", func(json.RawMessage) {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			called <- c.Call(ctx, "X.z", nil, nil)
		}()
	})
	if err := c.Call(context.Background(), "X.y", nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := <-called; err != nil {
		t.Fatal(err)
	}
}
