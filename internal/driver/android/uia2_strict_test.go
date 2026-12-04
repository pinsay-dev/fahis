package android

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// recordingTransport serves every request with fn and records what was sent, without sockets.
type recordingTransport struct {
	mu    sync.Mutex
	reqs  []*http.Request
	bodys []string
	fn    func(r *http.Request) (*http.Response, error)
}

func (rt *recordingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	var body string
	if r.Body != nil {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
	}
	rt.mu.Lock()
	rt.reqs = append(rt.reqs, r)
	rt.bodys = append(rt.bodys, body)
	rt.mu.Unlock()
	return rt.fn(r)
}

func (rt *recordingTransport) count() int {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return len(rt.reqs)
}

func reply(r *http.Request, status int, body string, hdr http.Header) *http.Response {
	if hdr == nil {
		hdr = http.Header{}
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: hdr, Request: r}
}

func fakeClient(rt http.RoundTripper) *UIA2 {
	return &UIA2{BaseURL: "http://127.0.0.1:4723/wd/hub", Transport: rt, SessionID: "sid"}
}

// Finding 4: a 307/308 (same- or cross-origin) is never followed: exactly one request, the body never reaches
// another host, and the call fails.
func TestUIA2RedirectsAreNeverFollowed(t *testing.T) {
	const canary = "SYNTHETIC-SECRET-CANARY-7f3a"
	for _, status := range []int{http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		for _, loc := range []string{"https://outside.invalid/collect", "http://127.0.0.1:4723/wd/hub/session/sid/element/el-2/value"} {
			t.Run(http.StatusText(status)+" to "+loc, func(t *testing.T) {
				rt := &recordingTransport{fn: func(r *http.Request) (*http.Response, error) {
					if r.URL.Host != "127.0.0.1:4723" {
						return reply(r, 200, `{"value":null}`, nil), nil
					}
					return reply(r, status, "", http.Header{"Location": {loc}}), nil
				}}
				err := fakeClient(rt).SetText(context.Background(), "el-1", canary, true)
				if err == nil {
					t.Fatal("SetText succeeded through a redirect")
				}
				if errcode.CodeOf(err) != errcode.DriverError {
					t.Fatalf("code = %v, want DRIVER_ERROR (err=%v)", errcode.CodeOf(err), err)
				}
				if e, _ := errcode.As(err); e.Outcome != errcode.Unknown {
					t.Fatalf("outcome = %v, want unknown for a mutation", e.Outcome)
				}
				if rt.count() != 1 {
					t.Fatalf("requests = %d, want exactly 1", rt.count())
				}
				for _, r := range rt.reqs {
					if r.URL.Host != "127.0.0.1:4723" {
						t.Fatalf("request sent to %s", r.URL)
					}
				}
			})
		}
	}
}

// Finding 4: the endpoint must be http://127.0.0.1:<port>; nothing is sent elsewhere.
func TestUIA2RejectsNonLoopbackEndpoint(t *testing.T) {
	for _, base := range []string{
		"http://example.com:4723/wd/hub", "http://localhost:4723/wd/hub", "https://127.0.0.1:4723/wd/hub",
		"http://127.0.0.1/wd/hub", "http://user@127.0.0.1:4723/wd/hub", "http://127.0.0.2:4723/wd/hub",
		"http://[::1]:4723/wd/hub", "http://127.0.0.1:4723/wd/hub?x=1",
	} {
		rt := &recordingTransport{fn: func(r *http.Request) (*http.Response, error) { return reply(r, 200, `{"value":null}`, nil), nil }}
		c := &UIA2{BaseURL: base, Transport: rt, SessionID: "sid"}
		err := c.Click(context.Background(), "el")
		if errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("%s: code = %v, want INVALID_INPUT (err=%v)", base, errcode.CodeOf(err), err)
		}
		if rt.count() != 0 {
			t.Errorf("%s: %d requests sent", base, rt.count())
		}
	}
}

// Finding 7: contradictory protocol members never turn an error into success, at envelope and error level.
func TestUIA2StrictEnvelope(t *testing.T) {
	bodies := map[string]string{
		"envelope case variant":     `{"value":{"error":"stale element reference","message":"failure"},"Value":null}`,
		"envelope duplicate":        `{"value":{"error":"stale element reference","message":"failure"},"value":null}`,
		"error-level duplicate":     `{"value":{"error":"stale element reference","message":"failure","error":""}}`,
		"error-level case variant":  `{"value":{"error":"stale element reference","message":"failure","ERROR":""}}`,
		"missing value envelope":    `{"sessionId":"sid"}`,
		"empty object":              `{}`,
		"unknown envelope member":   `{"value":null,"status":13}`,
		"trailing data":             `{"value":null} {"value":{"error":"x"}}`,
		"error-level unknown field": `{"value":{"error":"no such element","message":"m","extra":1}}`,
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			rt := &recordingTransport{fn: func(r *http.Request) (*http.Response, error) { return reply(r, 200, body, nil), nil }}
			if err := fakeClient(rt).Click(context.Background(), "el"); err == nil {
				t.Fatal("Click returned success")
			}
			rt2 := &recordingTransport{fn: func(r *http.Request) (*http.Response, error) { return reply(r, 200, body, nil), nil }}
			if _, err := fakeClient(rt2).Text(context.Background(), "el"); err == nil {
				t.Fatal("Text returned success")
			}
		})
	}
}

func TestUIA2StrictTypedValues(t *testing.T) {
	rt := &recordingTransport{fn: func(r *http.Request) (*http.Response, error) {
		return reply(r, 200, `{"value":{"x":1,"y":2,"width":3,"height":4,"X":99}}`, nil), nil
	}}
	if _, err := fakeClient(rt).Rect(context.Background(), "el"); err == nil {
		t.Fatal("Rect accepted a case-confusable member")
	}
	rt = &recordingTransport{fn: func(r *http.Request) (*http.Response, error) {
		return reply(r, 200, `{"value":{"x":1,"y":2,"width":3,"height":4}}`, nil), nil
	}}
	got, err := fakeClient(rt).Rect(context.Background(), "el")
	if err != nil || got != (Rect{1, 2, 3, 4}) {
		t.Fatalf("Rect = %+v, %v", got, err)
	}
}

type errBody struct{ err error }

func (b errBody) Read([]byte) (int, error) { return 0, b.err }
func (b errBody) Close() error             { return nil }

type endlessBody struct{}

func (endlessBody) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = ' '
	}
	return len(p), nil
}
func (endlessBody) Close() error { return nil }

// Finding 8: every failure after a mutation was sent is UNCERTAIN_OUTCOME / unknown.
func TestUIA2MutationFailuresAfterSendAreUncertain(t *testing.T) {
	cases := map[string]func(r *http.Request) (*http.Response, error){
		"EOF after request consumed": func(*http.Request) (*http.Response, error) { return nil, io.ErrUnexpectedEOF },
		"connection reset": func(*http.Request) (*http.Response, error) {
			return nil, &netOpError{syscall.ECONNRESET}
		},
		"body read error": func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: errBody{syscall.ECONNRESET}, Header: http.Header{}, Request: r}, nil
		},
		"oversized reply": func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: endlessBody{}, Header: http.Header{}, Request: r}, nil
		},
		"malformed JSON":   func(r *http.Request) (*http.Response, error) { return reply(r, 200, `{"value":`, nil), nil },
		"non-JSON 502":     func(r *http.Request) (*http.Response, error) { return reply(r, 502, `bad gateway`, nil), nil },
		"missing envelope": func(r *http.Request) (*http.Response, error) { return reply(r, 200, `{}`, nil), nil },
		"contradictory envelope": func(r *http.Request) (*http.Response, error) {
			return reply(r, 200, `{"value":null,"Value":null}`, nil), nil
		},
		"cancelled after sending": nil, // filled below
	}
	for name, fn := range cases {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			if fn == nil {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				fn = func(r *http.Request) (*http.Response, error) {
					cancel()
					return nil, r.Context().Err()
				}
			}
			rt := &recordingTransport{fn: fn}
			err := fakeClient(rt).Click(ctx, "el")
			e, ok := errcode.As(err)
			if !ok {
				t.Fatalf("err = %v, want an errcode error", err)
			}
			if e.Code != errcode.UncertainOutcome || e.Outcome != errcode.Unknown {
				t.Fatalf("got %s/%s, want UNCERTAIN_OUTCOME/unknown (err=%v)", e.Code, e.Outcome, err)
			}
		})
	}
}

type netOpError struct{ err error }

func (e *netOpError) Error() string   { return "read tcp: " + e.err.Error() }
func (e *netOpError) Unwrap() error   { return e.err }
func (e *netOpError) Timeout() bool   { return false }
func (e *netOpError) Temporary() bool { return false }

// Finding 8: a definitive W3C error from the server is not uncertain: the action did not run.
func TestUIA2MutationDefinitiveErrorKeepsCode(t *testing.T) {
	rt := &recordingTransport{fn: func(r *http.Request) (*http.Response, error) {
		return reply(r, 404, `{"value":{"error":"stale element reference","message":"gone","stacktrace":"..."}}`, nil), nil
	}}
	err := fakeClient(rt).Click(context.Background(), "el")
	if errcode.CodeOf(err) != errcode.StaleReference {
		t.Fatalf("code = %v, want STALE_REFERENCE (err=%v)", errcode.CodeOf(err), err)
	}
}

// Finding 8: not_started only when the request provably never left: a refused dial on the real transport.
func TestUIA2MutationDialFailureIsNotStarted(t *testing.T) {
	c := &UIA2{BaseURL: "http://127.0.0.1:1/wd/hub", SessionID: "sid"}
	err := c.Click(context.Background(), "el")
	e, ok := errcode.As(err)
	if !ok {
		t.Fatalf("err = %v", err)
	}
	if e.Code != errcode.DriverError || e.Outcome != errcode.NotStarted {
		t.Fatalf("got %s/%s, want DRIVER_ERROR/not_started (err=%v)", e.Code, e.Outcome, err)
	}
	if errors.Is(err, context.Canceled) {
		t.Fatal("unexpected cancellation")
	}
}
