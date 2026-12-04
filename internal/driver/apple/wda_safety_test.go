package apple

import (
	"bufio"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func rawResponse(f *fakeWDA, status int, body string) {
	f.override = func(w http.ResponseWriter, r *http.Request) bool {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
		return true
	}
}

func TestSetValueErrorNeverEchoesServerText(t *testing.T) {
	f := newFakeWDA(t)
	c := f.session()
	for _, secret := range []string{"review-only-secret-7f81", "سر-٧f81"} {
		for name, body := range map[string]string{
			"plain":   `{"value":{"error":"invalid element state","message":"Could not type ` + secret + `"}}`,
			"as name": `{"value":{"error":"` + secret + `","message":"` + secret + `"}}`,
			"escaped": `{"value":{"error":"x س ` + secret + `","message":"س ` + secret + `"}}`,
		} {
			rawResponse(f, 500, body)
			err := c.SetValue(t.Context(), "e1", secret)
			if err == nil {
				t.Fatalf("%s: no error", name)
			}
			for _, bad := range []string{secret, "س", "سر", "7f81", "invalid element state", "Could not"} {
				if strings.Contains(err.Error(), bad) {
					t.Errorf("%s: error contains %q: %v", name, bad, err)
				}
			}
			wantCode(t, err, errcode.DriverError)
		}
	}
	// an unknown error name is not echoed, in every method
	rawResponse(f, 500, `{"value":{"error":"weird-name-q9","message":"m"}}`)
	err := c.Click(t.Context(), "e1")
	wantCode(t, err, errcode.DriverError)
	if strings.Contains(err.Error(), "weird-name-q9") {
		t.Fatalf("unknown name echoed: %v", err)
	}
	_, err = c.Source(t.Context())
	if err == nil || strings.Contains(err.Error(), "weird-name-q9") {
		t.Fatalf("GET: %v", err)
	}
}

func TestEnvelopeValidation(t *testing.T) {
	f := newFakeWDA(t)
	c := f.session()
	for name, body := range map[string]string{
		"duplicate value":       `{"value":{"error":"stale element reference","message":"stale"},"value":null}`,
		"Value case twin":       `{"value":{"error":"stale element reference","message":"stale"},"Value":null}`,
		"nested duplicate":      `{"value":{"error":"stale element reference","error":"","message":"x"}}`,
		"nested case twin":      `{"value":{"error":"stale element reference","Error":""}}`,
		"missing value":         `{}`,
		"missing value, extras": `{"sessionId":"s"}`,
		"null envelope":         `null`,
		"array envelope":        `[]`,
		"error is a number":     `{"value":{"error":17,"message":"x"}}`,
		"error is null":         `{"value":{"error":null}}`,
		"error is empty":        `{"value":{"error":""}}`,
		"not json":              `<html>`,
	} {
		rawResponse(f, 200, body)
		err := c.Click(t.Context(), "e1")
		wantCode(t, err, errcode.DriverError)
		if e, _ := errcode.As(err); e == nil || e.Outcome != errcode.Unknown {
			t.Errorf("%s: outcome = %+v", name, e)
		}
	}
	// valid acknowledgement with WDA extras
	rawResponse(f, 200, `{"value":null,"sessionId":"x","extra":{"a":1}}`)
	if err := c.Click(t.Context(), "e1"); err != nil {
		t.Fatal(err)
	}
	// a legacy top-level session id is accepted only by CreateSession
	rawResponse(f, 200, `{"sessionId":"legacy-1"}`)
	if err := c.Click(t.Context(), "e1"); err == nil {
		t.Fatal("legacy session shape accepted by Click")
	}
	if id, err := c.CreateSession(t.Context(), "com.example.demo"); err != nil || id != "legacy-1" {
		t.Fatalf("%q %v", id, err)
	}
	// typed values reject duplicates too
	rawResponse(f, 200, `{"value":{"width":1,"width":2,"height":3}}`)
	if _, _, err := c.WindowSize(t.Context()); errcode.CodeOf(err) != errcode.DriverError {
		t.Fatalf("%v", err)
	}
	rawResponse(f, 200, `{"value":{"ready":true,"Ready":false}}`)
	if _, err := c.Status(t.Context()); errcode.CodeOf(err) != errcode.DriverError {
		t.Fatalf("%v", err)
	}
}

func TestOutcomeCertaintyAfterDispatch(t *testing.T) {
	big := `{"value":"` + strings.Repeat("a", 1<<20) + `"}` // over 1 MiB + 1
	for name, tc := range map[string]struct {
		status int
		body   string
		code   errcode.Code
	}{
		"oversized": {200, big, errcode.UncertainOutcome},
		"empty obj": {200, `{}`, errcode.DriverError},
		"http 500":  {500, `<html>boom</html>`, errcode.DriverError},
		"timeout":   {408, `{"value":{"error":"timeout","message":"m"}}`, errcode.ActionTimeout},
		"unknown":   {500, `{"value":{"error":"invalid element state"}}`, errcode.DriverError},
	} {
		f := newFakeWDA(t)
		c := f.session()
		clicks := 0
		f.override = func(w http.ResponseWriter, r *http.Request) bool {
			if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/click") {
				clicks++ // the mutation happens before the reply is written
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
			return true
		}
		err := c.Click(t.Context(), "e1")
		wantCode(t, err, tc.code)
		e, ok := errcode.As(err)
		if !ok || e.Outcome != errcode.Unknown {
			t.Errorf("%s: outcome = %+v", name, e)
		}
		if errcode.Retryable(errcode.CodeOf(err)) {
			t.Errorf("%s: %s is retryable", name, errcode.CodeOf(err))
		}
		if clicks != 1 {
			t.Errorf("%s: %d dispatches", name, clicks)
		}
	}
	// a rejected command keeps the default outcome; GET keeps it too
	f := newFakeWDA(t)
	c := f.session()
	f.failWith(404, "no such element", "")
	if e, _ := errcode.As(c.Click(t.Context(), "e1")); e == nil || e.Outcome != errcode.NotStarted {
		t.Fatalf("rejected click outcome = %+v", e)
	}
	f.clearFail()
	rawResponse(f, 500, `<html/>`)
	if _, err := c.Source(t.Context()); err == nil {
		t.Fatal("expected error")
	} else if e, _ := errcode.As(err); e.Outcome != errcode.NotStarted {
		t.Fatalf("GET outcome = %+v", e)
	}
}

func TestEscapedPaths(t *testing.T) {
	f := newFakeWDA(t)
	c := f.session()
	for id, want := range map[string]string{
		"a/b":  "a%2Fb",
		"a%b":  "a%25b",
		"a b":  "a%20b",
		"عنصر": "%D8%B9%D9%86%D8%B5%D8%B1",
	} {
		_ = c.Click(t.Context(), id) // the fake answers 404; only the wire path matters
		if got := f.last().Escaped; got != "/session/sess-1/element/"+want+"/click" {
			t.Errorf("click %q: %s", id, got)
		}
		_, _, _ = c.Attribute(t.Context(), "e1", id)
		if got := f.last().Escaped; got != "/session/sess-1/element/e1/attribute/"+want {
			t.Errorf("attribute %q: %s", id, got)
		}
	}
}

func TestElementIDPresenceAndType(t *testing.T) {
	f := newFakeWDA(t)
	c := f.session()
	const w3c = "element-6066-11e4-a52e-4f735466cecf"
	for name, body := range map[string]string{
		"legacy wrong type, w3c ok": `[{"ELEMENT":17,"` + w3c + `":"e1"}]`,
		"w3c wrong type, legacy ok": `[{"` + w3c + `":17,"ELEMENT":"e1"}]`,
		"legacy null, w3c ok":       `[{"ELEMENT":null,"` + w3c + `":"e1"}]`,
		"w3c null, legacy ok":       `[{"` + w3c + `":null,"ELEMENT":"e1"}]`,
		"legacy empty, w3c ok":      `[{"ELEMENT":"","` + w3c + `":"e1"}]`,
		"w3c empty, legacy ok":      `[{"` + w3c + `":"","ELEMENT":"e1"}]`,
		"duplicate legacy":          `[{"ELEMENT":"e1","ELEMENT":"e1"}]`,
		"duplicate w3c":             `[{"` + w3c + `":"e1","` + w3c + `":"e1"}]`,
		"object id":                 `[{"ELEMENT":{"a":1}}]`,
	} {
		rawResponse(f, 200, `{"value":`+body+`}`)
		if ids, err := c.FindElements(t.Context(), "class name", "x"); errcode.CodeOf(err) != errcode.DriverError {
			t.Errorf("%s: %v %v", name, ids, err)
		}
	}
}

type memoryTransport func(*http.Request) (*http.Response, error)

func (rt memoryTransport) RoundTrip(r *http.Request) (*http.Response, error) { return rt(r) }

func TestReviewFixCaseConfusableError(t *testing.T) {
	f := newFakeWDA(t)
	c := f.session()
	for _, body := range []string{
		`{"value":{"Error":"stale element reference","message":"stale"}}`,
		`{"value":{"ERROR":"timeout","message":"late"}}`,
	} {
		rawResponse(f, 200, body)
		err := c.Click(t.Context(), "e1")
		if err == nil {
			t.Fatalf("case-confusable error accepted as success: %s", body)
		}
		e, _ := errcode.As(err)
		if e.Code != errcode.DriverError || e.Outcome != errcode.Unknown {
			t.Errorf("want DRIVER_ERROR/unknown, got %+v", e)
		}
	}
}

func TestReviewFixElementCaseTwins(t *testing.T) {
	f := newFakeWDA(t)
	c := f.session()
	for _, obj := range []string{
		`{"ELEMENT":"e1","element":"e2"}`,
		`{"ELEMENT":"e1","Element-6066-11e4-a52e-4f735466cecf":"e2"}`,
		`{"element-6066-11e4-a52e-4f735466cecf":"e1","ELEMENT-6066-11E4-A52E-4F735466CECF":"e2"}`,
	} {
		rawResponse(f, 200, `{"value":[`+obj+`]}`)
		if ids, err := c.FindElements(t.Context(), "class name", "x"); err == nil {
			t.Errorf("case-confusable reference accepted: %v from %s", ids, obj)
		}
		rawResponse(f, 200, `{"value":`+obj+`}`)
		if id, err := c.ActiveElement(t.Context()); err == nil {
			t.Errorf("case-confusable active reference accepted: %q from %s", id, obj)
		}
	}
}

func TestReviewFixHTTPParserSecret(t *testing.T) {
	const secret = "review-only-secret-7f81"
	for name, wire := range map[string]string{
		"status":  "HTTP/1.1 " + secret + " Oops\r\n\r\n",
		"trailer": "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n0\r\n" + secret + "\r\n\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			count := 0
			hc := &http.Client{Transport: memoryTransport(func(r *http.Request) (*http.Response, error) {
				count++
				return http.ReadResponse(bufio.NewReader(strings.NewReader(wire)), r)
			})}
			c, err := NewClient("http://127.0.0.1:8100", hc)
			if err != nil {
				t.Fatal(err)
			}
			c.sessionID = "session-secret-id"
			err = c.SetValue(t.Context(), "e1", secret)
			if err == nil {
				t.Fatal("expected malformed HTTP to fail")
			}
			for level, cur := 0, err; cur != nil; level, cur = level+1, errors.Unwrap(cur) {
				if strings.Contains(cur.Error(), secret) {
					t.Errorf("secret at unwrap level %d: %v", level, cur)
				}
			}
			e, _ := errcode.As(err)
			if e.Outcome != errcode.Unknown || errcode.Retryable(e.Code) || count != 1 || e.Cause != nil {
				t.Errorf("certainty/count/cause: %+v %d", e, count)
			}
		})
	}
}

func TestReviewFixTemplateParams(t *testing.T) {
	f := newFakeWDA(t)
	c := f.session()
	rawResponse(f, 200, `{"value":"ok"}`)
	want := "/session/sess-1/element/" + url.PathEscape("{name}") + "/attribute/" + url.PathEscape("a/b")
	for i := 0; i < 100; i++ {
		if _, _, err := c.Attribute(t.Context(), "{name}", "a/b"); err != nil {
			t.Fatal(err)
		}
		if got := f.last().Escaped; got != want {
			t.Fatalf("got %q want %q", got, want)
		}
	}
}
