package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/target"
	"github.com/pinsay-dev/fahis/internal/worker/workertest"
)

const demoApp = "dev.pinsay.fahis.demo"

// ---- fakes ----

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newFakeClock() *fakeClock { return &fakeClock{t: time.Now()} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type fakeDrv struct {
	mu         sync.Mutex
	executed   []driver.ResolvedAction
	closed     int
	block      bool
	started    chan struct{}
	echoErr    bool          // Execute fails with a message that echoes the typed text
	slowClose  bool          // Close waits for its context
	delay      time.Duration // Execute waits this long first (or until its context ends)
	execErrs   []error
	obsDeadine time.Time
	obsErr     error // Observe fails with it
}

func (f *fakeDrv) Capabilities(context.Context) (driver.Capabilities, error) {
	return driver.Capabilities{
		driver.CapTree: driver.Supported(), driver.CapDPad: driver.Supported(), driver.CapTap: driver.Supported(),
		driver.CapFill: driver.Supported(), driver.CapFocus: driver.Supported(), driver.CapScreenshot: driver.Supported(),
		driver.CapVideo: driver.Unsupported("not supported by the fake"),
	}, nil
}

func bptr(b bool) *bool { return &b }

func (f *fakeDrv) Observe(ctx context.Context, _ driver.ObserveOptions) (driver.RawObservation, error) {
	f.mu.Lock()
	oerr := f.obsErr
	f.mu.Unlock()
	if oerr != nil {
		return driver.RawObservation{}, oerr
	}
	f.mu.Lock()
	f.obsDeadine, _ = ctx.Deadline()
	// The app echoes the last text typed into it (a field and a label), as a real form or "show password" toggle can.
	echo := ""
	if n := len(f.executed); n > 0 {
		echo = f.executed[n-1].Text
	}
	f.mu.Unlock()
	node := func(class, id, text string, b driver.Bounds, editable bool) *driver.RawNode {
		return &driver.RawNode{Class: class, Package: demoApp, ResourceID: id, Text: text, Bounds: b, Enabled: true,
			Displayed: bptr(true), Clickable: true, Focusable: true, Editable: editable}
	}
	root := &driver.RawNode{Class: "android.widget.FrameLayout", Package: demoApp, Enabled: true, Displayed: bptr(true),
		Bounds: driver.Bounds{0, 0, 1080, 2400}, Children: []*driver.RawNode{
			node("android.widget.EditText", "app:id/name", echo, driver.Bounds{80, 400, 1000, 500}, true),
			node("android.widget.TextView", "app:id/echo", "typed: "+echo, driver.Bounds{80, 600, 1000, 700}, false),
			node("android.widget.Button", "app:id/next", "Next", driver.Bounds{80, 800, 1000, 900}, false),
		}}
	return driver.RawObservation{
		Platform: driver.Android, AppID: demoApp, Context: driver.ContextNative, Window: "MainActivity",
		Viewport: driver.Viewport{Width: 1080, Height: 2400, Unit: "px"}, Locale: "en-US", LayoutDirection: "ltr",
		Root: root, CapturedAt: time.Now().UTC(),
	}, nil
}

func (f *fakeDrv) Execute(ctx context.Context, ra driver.ResolvedAction) (driver.ActionResult, error) {
	f.mu.Lock()
	f.executed = append(f.executed, ra)
	block, started, echoErr, delay := f.block, f.started, f.echoErr, f.delay
	f.mu.Unlock()
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return driver.ActionResult{}, ctx.Err()
		}
	}
	if echoErr {
		return driver.ActionResult{}, errcode.New(errcode.DriverError, "backend echoed "+ra.Text)
	}
	if block {
		close(started)
		<-ctx.Done()
		f.mu.Lock()
		f.execErrs = append(f.execErrs, ctx.Err())
		f.mu.Unlock()
		return driver.ActionResult{}, ctx.Err()
	}
	return driver.ActionResult{Outcome: driver.OutcomeConfirmed, DispatchedAt: time.Now().UTC(), Duration: time.Millisecond}, nil
}

func (f *fakeDrv) Screenshot(context.Context) (driver.Image, error) {
	return driver.Image{PNG: pngBytes(), Width: 4, Height: 4}, nil
}

func (f *fakeDrv) Close(ctx context.Context) error {
	if f.slowClose {
		<-ctx.Done()
	}
	f.mu.Lock()
	f.closed++
	f.mu.Unlock()
	return nil
}

func (f *fakeDrv) closedCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closed
}

func (f *fakeDrv) executeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.executed)
}

type fakeOpener struct {
	mu      sync.Mutex
	drivers []*fakeDrv
	opts    []target.Options
	block   bool
	idle    time.Duration // the session idle timeout; 0 is the default
}

func (o *fakeOpener) Open(_ context.Context, opt target.Options) (*target.Opened, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.opts = append(o.opts, opt)
	d := &fakeDrv{block: o.block, started: make(chan struct{})}
	o.drivers = append(o.drivers, d)
	caps, _ := d.Capabilities(context.Background())
	return &target.Opened{
		Session:      session.New(opt.SessionID, d, target.RedactPolicy(opt.Config.Privacy), o.idle),
		Capabilities: caps, Platform: driver.Android, AppID: demoApp,
	}, nil
}

func (o *fakeOpener) opens() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.opts)
}

func (o *fakeOpener) last() *fakeDrv {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.drivers[len(o.drivers)-1]
}

// ---- harness ----

type testEnv struct {
	t     *testing.T
	pki   *workertest.PKI
	srv   *Server
	ts    *httptest.Server
	op    *fakeOpener
	clock *fakeClock
	home  string
	n     int
}

func testPolicy() Policy {
	return Policy{
		SchemaVersion:    1,
		Clients:          []PolicyClient{{CommonName: "ctl-a"}, {CommonName: "ctl-b"}},
		Devices:          []PolicyDevice{{ID: "emulator-5580", Platform: "android"}, {ID: "tv-1", Platform: "android-tv"}},
		AllowedApps:      []string{demoApp, "other.app"},
		AllowedSecretEnv: []string{"FAHIS_TEST_PW"},
		Operations:       append([]string(nil), CommandTools...),
		MaxSessions:      2,
		Screenshots:      "explicit",
	}
}

func newEnv(t *testing.T, mod func(*Policy, *Config)) *testEnv {
	t.Helper()
	e := &testEnv{t: t, pki: workertest.NewPKI(t), op: &fakeOpener{}, clock: newFakeClock(), home: t.TempDir()}
	pol := testPolicy()
	cfg := Config{Opener: e.op, Home: e.home, Clock: e.clock}
	if mod != nil {
		mod(&pol, &cfg)
	}
	cfg.Policy = pol
	srv, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	e.srv = srv
	t.Cleanup(func() { srv.Close(context.Background()) }) // after t.TempDir: runs before its RemoveAll (journals closed on Windows)
	tlsCfg, err := ServerTLS(e.pki.ServerCert, e.pki.ServerKey, e.pki.CAFile)
	if err != nil {
		t.Fatal(err)
	}
	e.ts = httptest.NewUnstartedServer(srv.Handler())
	e.ts.TLS = tlsCfg
	e.ts.Config.ErrorLog = log.New(io.Discard, "", 0)
	e.ts.StartTLS()
	t.Cleanup(e.ts.Close)
	return e
}

func (e *testEnv) client(cn string) *http.Client {
	e.t.Helper()
	cert, key := e.pki.Client(e.t, cn)
	cfg, err := ClientTLS(e.pki.CAFile, cert, key)
	if err != nil {
		e.t.Fatal(err)
	}
	return &http.Client{Transport: &http.Transport{TLSClientConfig: cfg}, Timeout: 20 * time.Second}
}

func (e *testEnv) do(c *http.Client, method, path string, body any) (int, Envelope) {
	e.t.Helper()
	status, raw := e.doRaw(c, method, path, body)
	var env Envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		e.t.Fatalf("%s %s: not an envelope: %s", method, path, raw)
	}
	return status, env
}

func (e *testEnv) doRaw(c *http.Client, method, path string, body any) (int, []byte) {
	e.t.Helper()
	var rdr io.Reader
	switch b := body.(type) {
	case nil:
	case []byte:
		rdr = bytes.NewReader(b)
	default:
		raw, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, e.ts.URL+path, rdr)
	if err != nil {
		e.t.Fatal(err)
	}
	resp, err := c.Do(req)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

func (e *testEnv) deadline(d time.Duration) string {
	return e.clock.Now().Add(d).UTC().Format(time.RFC3339Nano)
}

func (e *testEnv) nextID(prefix string) string {
	e.n++
	return prefix + string(rune('a'+e.n))
}

func (e *testEnv) createReq() CreateRequest {
	return CreateRequest{RequestID: e.nextID("create-"), Target: TargetRef{Platform: "android", Device: "emulator-5580", App: demoApp},
		Deadline: e.deadline(time.Minute), Launch: bptr(false)}
}

// create starts a session as c and returns its id.
func (e *testEnv) create(c *http.Client) string {
	e.t.Helper()
	status, env := e.do(c, "POST", "/v1/sessions", e.createReq())
	if status != 200 || !env.OK {
		e.t.Fatalf("create: %d %+v", status, env.Error)
	}
	var d struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(env.Data, &d); err != nil || d.SessionID == "" {
		e.t.Fatalf("create data: %s", env.Data)
	}
	return d.SessionID
}

func (e *testEnv) command(c *http.Client, id, tool string, args map[string]any) (int, Envelope) {
	e.t.Helper()
	raw, _ := json.Marshal(args)
	return e.do(c, "POST", "/v1/sessions/"+id+"/commands", CommandRequest{
		RequestID: e.nextID("cmd-"), Deadline: e.deadline(time.Minute), Command: Command{Tool: tool, Args: raw},
	})
}

func wantDenied(t *testing.T, what string, status int, env Envelope, wantStatus int, wantCode string) {
	t.Helper()
	if status != wantStatus || env.OK || env.Error == nil || env.Error.Code != wantCode {
		t.Fatalf("%s: status %d env %+v error %+v, want %d %s", what, status, env, env.Error, wantStatus, wantCode)
	}
}

func fillSecret(name string) map[string]any {
	return map[string]any{"op": "fill", "target": map[string]any{"selector": map[string]any{"resourceId": "app:id/name"}}, "secretEnv": name}
}

// ---- tests ----

func TestRejectUnlistedClient(t *testing.T) {
	e := newEnv(t, nil)
	c := e.client("intruder") // valid CA, CN not in the policy
	status, env := e.do(c, "GET", "/v1/info", nil)
	wantDenied(t, "info", status, env, 403, "POLICY_DENIED")
	status, env = e.do(c, "POST", "/v1/sessions", e.createReq())
	wantDenied(t, "create", status, env, 403, "POLICY_DENIED")
	if n := e.op.opens(); n != 0 {
		t.Fatalf("opener called %d times", n)
	}
}

func TestRejectWrongDevice(t *testing.T) {
	e := newEnv(t, nil)
	req := e.createReq()
	req.Target.Device = "emulator-9999"
	status, env := e.do(e.client("ctl-a"), "POST", "/v1/sessions", req)
	wantDenied(t, "wrong device", status, env, 403, "POLICY_DENIED")
	if e.op.opens() != 0 {
		t.Fatal("opener called")
	}
}

func TestRejectWrongApp(t *testing.T) {
	e := newEnv(t, nil)
	req := e.createReq()
	req.Target.App = "evil.app"
	status, env := e.do(e.client("ctl-a"), "POST", "/v1/sessions", req)
	wantDenied(t, "wrong app", status, env, 403, "POLICY_DENIED")
	if e.op.opens() != 0 {
		t.Fatal("opener called")
	}
}

func TestRejectPlatformMismatch(t *testing.T) {
	e := newEnv(t, nil)
	req := e.createReq()
	req.Target.Platform = "android-tv" // emulator-5580 is listed as android
	status, env := e.do(e.client("ctl-a"), "POST", "/v1/sessions", req)
	wantDenied(t, "platform mismatch", status, env, 403, "POLICY_DENIED")
	if e.op.opens() != 0 {
		t.Fatal("opener called")
	}
}

func TestRejectSecretEnv(t *testing.T) {
	t.Setenv("FAHIS_TEST_PW", "s3cret-value") // the worker's environment, read when a session opens
	var logBuf syncBuffer
	e := newEnv(t, func(_ *Policy, c *Config) { c.Logger = &logBuf })
	c := e.client("ctl-a")
	id := e.create(c)
	d := e.op.last()

	status, env := e.command(c, id, "execute_batch", map[string]any{"actions": []any{fillSecret("FAHIS_NOT_ALLOWED")}})
	wantDenied(t, "secretEnv", status, env, 403, "POLICY_DENIED")
	if d.executeCount() != 0 {
		t.Fatal("driver Execute ran for a disallowed secretEnv")
	}

	status, env = e.command(c, id, "execute_batch", map[string]any{"actions": []any{fillSecret("FAHIS_TEST_PW")}})
	if status != 200 || !env.OK {
		t.Fatalf("allowed secretEnv: %d %+v", status, env.Error)
	}
	if d.executeCount() != 1 || d.executed[0].Text != "s3cret-value" || !d.executed[0].Secret {
		t.Fatalf("the secret was not resolved from the worker environment: %+v", d.executed)
	}
	// The app now shows the secret in the field and in a label: every result that leaves the worker has it redacted.
	if bytes.Contains(mustJSON(env), []byte("s3cret-value")) || !bytes.Contains(mustJSON(env), []byte("[REDACTED]")) {
		t.Fatalf("execute_batch result not redacted: %s", mustJSON(env))
	}
	for _, tool := range []string{"get_screen", "get_focused_element"} {
		status, env = e.command(c, id, tool, map[string]any{})
		if bytes.Contains(mustJSON(env), []byte("s3cret-value")) {
			t.Fatalf("%s leaked the secret value (status %d): %s", tool, status, mustJSON(env))
		}
	}
	status, env = e.command(c, id, "get_screen", map[string]any{})
	if status != 200 || !env.OK || !bytes.Contains(mustJSON(env), []byte("[REDACTED]")) {
		t.Fatalf("get_screen after a secret fill: %d %s", status, mustJSON(env))
	}
	e.srv.log.Printf("diagnostic line mentioning s3cret-value\n")
	if bytes.Contains([]byte(logBuf.String()), []byte("s3cret-value")) {
		t.Fatalf("worker log holds the secret value: %q", logBuf.String())
	}
}

// syncBuffer is a goroutine-safe log sink.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func TestRejectOperation(t *testing.T) {
	e := newEnv(t, func(p *Policy, _ *Config) { p.Operations = []string{"get_screen"} })
	c := e.client("ctl-a")
	id := e.create(c)

	status, env := e.command(c, id, "press_dpad", map[string]any{"key": "down"})
	wantDenied(t, "operation not in policy", status, env, 403, "POLICY_DENIED")
	for _, tool := range []string{"save_test", "start_session", "end_session", "nope"} {
		status, env = e.command(c, id, tool, map[string]any{})
		wantDenied(t, tool+" as command", status, env, 400, "INVALID_INPUT")
	}
	status, env = e.command(c, id, "get_screen", map[string]any{"sessionId": id})
	wantDenied(t, "sessionId in args", status, env, 400, "INVALID_INPUT")
	status, env = e.command(c, id, "get_screen", map[string]any{"requestId": "x"})
	wantDenied(t, "requestId in args", status, env, 400, "INVALID_INPUT")
	status, env = e.command(c, id, "get_screen", map[string]any{})
	if status != 200 || !env.OK {
		t.Fatalf("allowed get_screen: %d %+v", status, env.Error)
	}
}

func TestRejectOtherClientsSession(t *testing.T) {
	e := newEnv(t, nil)
	a, b := e.client("ctl-a"), e.client("ctl-b")
	id := e.create(a)
	status, env := e.command(a, id, "capture_screenshot", map[string]any{})
	if status != 200 || !env.OK {
		t.Fatalf("screenshot: %d %+v", status, env.Error)
	}
	var art struct {
		ArtifactID string `json:"artifactId"`
	}
	_ = json.Unmarshal(env.Data, &art)

	status, env = e.command(b, id, "get_screen", map[string]any{})
	wantDenied(t, "B command", status, env, 404, "SESSION_NOT_FOUND")
	status, env = e.do(b, "POST", "/v1/sessions/"+id+"/heartbeat", nil)
	wantDenied(t, "B heartbeat", status, env, 404, "SESSION_NOT_FOUND")
	status, env = e.do(b, "DELETE", "/v1/sessions/"+id, nil)
	wantDenied(t, "B delete", status, env, 404, "SESSION_NOT_FOUND")
	status, env = e.do(b, "GET", "/v1/sessions/"+id+"/artifacts/"+art.ArtifactID, nil)
	wantDenied(t, "B artifact", status, env, 404, "SESSION_NOT_FOUND")

	// The owner is untouched by B's attempts.
	status, raw := e.doRaw(a, "GET", "/v1/sessions/"+id+"/artifacts/"+art.ArtifactID, nil)
	if status != 200 || !bytes.HasPrefix(raw, []byte("\x89PNG")) {
		t.Fatalf("owner artifact: %d", status)
	}
	if e.op.last().closedCount() != 0 {
		t.Fatal("B closed A's session")
	}
}

func TestDeadline(t *testing.T) {
	e := newEnv(t, func(p *Policy, _ *Config) { p.MaxDeadlineMs = 2000 })
	c := e.client("ctl-a")
	id := e.create(c)

	raw, _ := json.Marshal(map[string]any{})
	status, env := e.do(c, "POST", "/v1/sessions/"+id+"/commands", CommandRequest{
		RequestID: "late", Deadline: e.deadline(-10 * time.Second), Command: Command{Tool: "get_screen", Args: raw},
	})
	wantDenied(t, "past deadline", status, env, 408, "ACTION_TIMEOUT")
	if env.Error.Outcome != "not_started" {
		t.Fatalf("outcome %q", env.Error.Outcome)
	}

	before := time.Now()
	status, env = e.do(c, "POST", "/v1/sessions/"+id+"/commands", CommandRequest{
		RequestID: "far", Deadline: e.deadline(time.Hour), Command: Command{Tool: "get_screen", Args: raw},
	})
	if status != 200 || !env.OK {
		t.Fatalf("far deadline: %d %+v", status, env.Error)
	}
	d := e.op.last()
	d.mu.Lock()
	dl := d.obsDeadine
	d.mu.Unlock()
	if dl.IsZero() || dl.After(before.Add(2*time.Second+500*time.Millisecond)) {
		t.Fatalf("command context deadline %v not clamped to 2 s from %v", dl, before)
	}

	status, env = e.do(c, "POST", "/v1/sessions", CreateRequest{RequestID: "bad", Deadline: "tomorrow",
		Target: TargetRef{Platform: "android", Device: "emulator-5580", App: demoApp}})
	wantDenied(t, "bad deadline", status, env, 400, "INVALID_INPUT")
}

func TestCapacity(t *testing.T) {
	e := newEnv(t, func(p *Policy, _ *Config) { p.MaxSessions = 1 })
	c := e.client("ctl-a")
	e.create(c)
	status, env := e.do(c, "POST", "/v1/sessions", e.createReq())
	wantDenied(t, "second create", status, env, 429, "RESOURCE_LIMIT")
	if e.op.opens() != 1 {
		t.Fatalf("opens = %d", e.op.opens())
	}
}

func TestEffectiveMaxSessions(t *testing.T) {
	e := newEnv(t, func(p *Policy, c *Config) { p.MaxSessions = 4; c.MaxSessions = 1 })
	if e.srv.maxSessions != 1 {
		t.Fatalf("effective = %d, want 1", e.srv.maxSessions)
	}
}

func TestDedupCreate(t *testing.T) {
	e := newEnv(t, nil)
	c := e.client("ctl-a")
	req := e.createReq()
	s1, e1 := e.do(c, "POST", "/v1/sessions", req)
	s2, e2 := e.do(c, "POST", "/v1/sessions", req)
	if s1 != 200 || s2 != 200 || !e1.OK || !e2.OK {
		t.Fatalf("%d %d %+v %+v", s1, s2, e1.Error, e2.Error)
	}
	var d1, d2 struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.Unmarshal(e1.Data, &d1)
	_ = json.Unmarshal(e2.Data, &d2)
	if d1.SessionID == "" || d1.SessionID != d2.SessionID {
		t.Fatalf("session ids differ: %q %q", d1.SessionID, d2.SessionID)
	}
	if e.op.opens() != 1 {
		t.Fatalf("opener called %d times", e.op.opens())
	}
	req.Headed = true
	status, env := e.do(c, "POST", "/v1/sessions", req)
	wantDenied(t, "different payload", status, env, 409, "REQUEST_ID_CONFLICT")
}

func TestDeleteIdempotent(t *testing.T) {
	e := newEnv(t, nil)
	c := e.client("ctl-a")
	id := e.create(c)
	for i := 0; i < 2; i++ {
		status, env := e.do(c, "DELETE", "/v1/sessions/"+id, nil)
		if status != 200 || !env.OK {
			t.Fatalf("delete %d: %d %+v", i, status, env.Error)
		}
	}
	if e.op.last().closedCount() != 1 {
		t.Fatalf("driver closed %d times", e.op.last().closedCount())
	}
	status, env := e.command(c, id, "get_screen", map[string]any{})
	wantDenied(t, "command after delete", status, env, 404, "SESSION_NOT_FOUND")
	status, env = e.do(c, "DELETE", "/v1/sessions/sess_unknown", nil)
	wantDenied(t, "unknown delete", status, env, 404, "SESSION_NOT_FOUND")
}

func TestRoutesAndBodies(t *testing.T) {
	e := newEnv(t, nil)
	c := e.client("ctl-a")
	status, env := e.do(c, "GET", "/v2/nothing", nil)
	wantDenied(t, "unknown route", status, env, 404, "INVALID_INPUT")
	status, env = e.do(c, "PATCH", "/v1/info", nil)
	wantDenied(t, "wrong method", status, env, 404, "INVALID_INPUT")
	status, env = e.do(c, "POST", "/v1/sessions", []byte(`{"requestId":"x","bogus":1}`))
	wantDenied(t, "unknown member", status, env, 400, "INVALID_INPUT")
	status, env = e.do(c, "POST", "/v1/sessions", bytes.Repeat([]byte(" "), MaxJSONBody+10))
	wantDenied(t, "oversized body", status, env, 413, "INVALID_INPUT")

	// devices: no inventory -> unknown
	status, env = e.do(c, "GET", "/v1/devices", nil)
	var dv Devices
	_ = json.Unmarshal(env.Data, &dv)
	if status != 200 || len(dv.Devices) != 2 || dv.Devices[0].State != "unknown" {
		t.Fatalf("devices: %d %+v", status, dv)
	}
}

func TestDevicesInventory(t *testing.T) {
	e := newEnv(t, func(_ *Policy, c *Config) {
		c.Inventory = func(context.Context) ([]driver.Device, error) {
			return []driver.Device{{ID: "emulator-5580", State: "device"}, {ID: "tv-1", State: "offline"}, {ID: "extra", State: "device"}}, nil
		}
	})
	_, env := e.do(e.client("ctl-a"), "GET", "/v1/devices", nil)
	var dv Devices
	_ = json.Unmarshal(env.Data, &dv)
	if len(dv.Devices) != 2 || dv.Devices[0].State != "available" || dv.Devices[1].State != "unavailable" {
		t.Fatalf("%+v", dv)
	}
}

func TestLoopbackServe(t *testing.T) {
	pki := workertest.NewPKI(t)
	op := &fakeOpener{}
	srv, err := New(Config{Policy: testPolicy(), Opener: op, Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	tlsCfg, err := ServerTLS(pki.ServerCert, pki.ServerKey, pki.CAFile)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx, ln, tlsCfg) }()
	base := "https://" + ln.Addr().String()

	mk := func(cn string, rogue bool) *http.Client {
		var cert, key string
		if rogue {
			cert, key = pki.RogueClient(t, cn)
		} else {
			cert, key = pki.Client(t, cn)
		}
		cfg, err := ClientTLS(pki.CAFile, cert, key)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Client{Transport: &http.Transport{TLSClientConfig: cfg}, Timeout: 20 * time.Second}
	}
	call := func(c *http.Client, method, path string, body any) (int, Envelope) {
		var rdr io.Reader
		if body != nil {
			rdr = bytes.NewReader(mustJSON(body))
		}
		req, _ := http.NewRequest(method, base+path, rdr)
		resp, err := c.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		var env Envelope
		if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, env
	}
	good := mk("ctl-a", false)
	dl := time.Now().Add(time.Minute).UTC().Format(time.RFC3339Nano)

	if st, env := call(good, "GET", "/v1/info", nil); st != 200 || !env.OK {
		t.Fatalf("info: %d %+v", st, env.Error)
	}
	st, env := call(good, "POST", "/v1/sessions", CreateRequest{RequestID: "loop-1", Deadline: dl, Launch: bptr(false),
		Target: TargetRef{Platform: "android", Device: "emulator-5580", App: demoApp}})
	if st != 200 || !env.OK {
		t.Fatalf("create: %d %+v", st, env.Error)
	}
	var d struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.Unmarshal(env.Data, &d)
	if st, env := call(good, "POST", "/v1/sessions/"+d.SessionID+"/commands", CommandRequest{RequestID: "loop-2", Deadline: dl,
		Command: Command{Tool: "get_screen", Args: json.RawMessage(`{}`)}}); st != 200 || !env.OK {
		t.Fatalf("get_screen: %d %+v", st, env.Error)
	}
	if st, env := call(good, "POST", "/v1/sessions/"+d.SessionID+"/heartbeat", nil); st != 200 || !env.OK {
		t.Fatalf("heartbeat: %d %+v", st, env.Error)
	}
	if st, env := call(good, "DELETE", "/v1/sessions/"+d.SessionID, nil); st != 200 || !env.OK {
		t.Fatalf("delete: %d %+v", st, env.Error)
	}

	rogue := mk("ctl-a", true)
	if resp, err := rogue.Get(base + "/v1/info"); err == nil {
		resp.Body.Close()
		t.Fatal("a client with a certificate from a foreign CA must fail the handshake")
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Serve did not return after its context ended")
	}
}

func TestServeCloseEndsSessions(t *testing.T) {
	e := newEnv(t, nil)
	e.create(e.client("ctl-a"))
	e.srv.Close(context.Background())
	if e.op.last().closedCount() != 1 {
		t.Fatal("Close did not end the live session")
	}
}

func pngBytes() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func jsonUnmarshal(data []byte, v any) error { return json.Unmarshal(data, v) }

func chunkedBody(b []byte) io.Reader { return struct{ io.Reader }{bytes.NewReader(b)} }

func runtimeIsUnix() bool { return os.PathSeparator == '/' }

func sessionIDOf(t *testing.T, env Envelope) string {
	t.Helper()
	var d struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(env.Data, &d); err != nil || d.SessionID == "" {
		t.Fatalf("session id: %s", env.Data)
	}
	return d.SessionID
}

func TestDedupAtCapacity(t *testing.T) {
	e := newEnv(t, func(p *Policy, _ *Config) { p.MaxSessions = 1 })
	c := e.client("ctl-a")
	req := e.createReq()
	s1, e1 := e.do(c, "POST", "/v1/sessions", req)
	s2, e2 := e.do(c, "POST", "/v1/sessions", req)
	if s1 != 200 || s2 != 200 || !e1.OK || !e2.OK {
		t.Fatalf("%d %d %+v %+v", s1, s2, e1.Error, e2.Error)
	}
	id := sessionIDOf(t, e1)
	if sessionIDOf(t, e2) != id || e.op.opens() != 1 {
		t.Fatalf("retry changed the session or opened again (opens %d)", e.op.opens())
	}
	req.Headed = true
	status, env := e.do(c, "POST", "/v1/sessions", req)
	wantDenied(t, "conflicting payload at capacity", status, env, 409, "REQUEST_ID_CONFLICT")
	status, env = e.do(c, "POST", "/v1/sessions", e.createReq())
	wantDenied(t, "new request at capacity", status, env, 429, "RESOURCE_LIMIT")

	// After DELETE the replay answers from the cache and adds no lease; the slot is free for a new request.
	if status, env := e.do(c, "DELETE", "/v1/sessions/"+id, nil); status != 200 || !env.OK {
		t.Fatalf("delete: %d %+v", status, env.Error)
	}
	req.Headed = false
	status, env = e.do(c, "POST", "/v1/sessions", req)
	if status != 200 || !env.OK || sessionIDOf(t, env) != id {
		t.Fatalf("replay after delete: %d %+v", status, env)
	}
	if n := e.srv.leases.count(); n != 0 {
		t.Fatalf("replay after delete created %d leases", n)
	}
	if e.op.opens() != 1 {
		t.Fatalf("opens = %d", e.op.opens())
	}
	if id2 := e.create(c); id2 == id || e.srv.leases.count() != 1 {
		t.Fatalf("a new create after the delete failed (id %q, leases %d)", id2, e.srv.leases.count())
	}
}

func TestDeleteCancelsInFlight(t *testing.T) {
	e := newEnv(t, nil)
	e.op.block = true
	c := e.client("ctl-a")
	id := e.create(c)
	d := e.op.last()

	res := make(chan int, 1)
	go func() {
		st, _ := e.command(c, id, "execute_batch", map[string]any{"actions": []any{
			map[string]any{"op": "tap", "target": map[string]any{"selector": map[string]any{"resourceId": "app:id/next"}}},
		}})
		res <- st
	}()
	select {
	case <-d.started:
	case <-time.After(10 * time.Second):
		t.Fatal("Execute never started")
	}
	status, env := e.do(c, "DELETE", "/v1/sessions/"+id, nil)
	if status != 200 || !env.OK {
		t.Fatalf("delete: %d %+v", status, env.Error)
	}
	select {
	case <-res:
	case <-time.After(10 * time.Second):
		t.Fatal("DELETE did not cancel the in-flight command")
	}
	d.mu.Lock()
	errs := append([]error(nil), d.execErrs...)
	d.mu.Unlock()
	if len(errs) != 1 || errs[0] == nil {
		t.Fatalf("Execute did not see a cancelled context: %v", errs)
	}
	if d.closedCount() != 1 || e.srv.leases.count() != 0 {
		t.Fatalf("closed %d, leases %d", d.closedCount(), e.srv.leases.count())
	}
}

func TestHeartbeatAfterIdleExpiry(t *testing.T) {
	e := newEnv(t, nil)
	e.op.idle = 50 * time.Millisecond
	c := e.client("ctl-a")
	id := e.create(c)
	time.Sleep(300 * time.Millisecond) // the MCP session idles out; the lease is still fresh
	status, env := e.do(c, "POST", "/v1/sessions/"+id+"/heartbeat", nil)
	wantDenied(t, "heartbeat after idle expiry", status, env, 404, "SESSION_NOT_FOUND")
	if e.srv.leases.count() != 0 {
		t.Fatal("the stale lease was not removed")
	}
}

func TestHeartbeatKeepsSessionAlive(t *testing.T) {
	e := newEnv(t, nil)
	e.op.idle = 3 * time.Second // six heartbeats 600 ms apart outlast it, and a stall of 2 s on a slow machine does not end the session
	c := e.client("ctl-a")
	id := e.create(c)
	for i := 0; i < 6; i++ {
		time.Sleep(600 * time.Millisecond)
		if status, env := e.do(c, "POST", "/v1/sessions/"+id+"/heartbeat", nil); status != 200 || !env.OK {
			t.Fatalf("heartbeat %d: %d %+v", i, status, env.Error)
		}
	}
	if status, env := e.command(c, id, "get_screen", map[string]any{}); status != 200 || !env.OK {
		t.Fatalf("get_screen after heartbeats: %d %+v", status, env.Error)
	}
}

func TestDedupCommand(t *testing.T) {
	e := newEnv(t, nil)
	c := e.client("ctl-a")
	id := e.create(c)
	actions := []any{map[string]any{"op": "tap", "target": map[string]any{"selector": map[string]any{"resourceId": "app:id/next"}}}}
	send := func(args map[string]any) (int, []byte) {
		raw, _ := json.Marshal(args)
		return e.doRaw(c, "POST", "/v1/sessions/"+id+"/commands", CommandRequest{
			RequestID: "same-cmd", Deadline: e.deadline(time.Minute), Command: Command{Tool: "execute_batch", Args: raw},
		})
	}
	s1, b1 := send(map[string]any{"actions": actions})
	s2, b2 := send(map[string]any{"actions": actions})
	if s1 != 200 || s2 != 200 || !bytes.Equal(b1, b2) {
		t.Fatalf("replay differs: %d %s / %d %s", s1, b1, s2, b2)
	}
	if n := e.op.last().executeCount(); n != 1 {
		t.Fatalf("driver Execute ran %d times", n)
	}
	raw, _ := json.Marshal(map[string]any{"actions": append(actions, actions[0])})
	status, env := e.do(c, "POST", "/v1/sessions/"+id+"/commands", CommandRequest{
		RequestID: "same-cmd", Deadline: e.deadline(time.Minute), Command: Command{Tool: "execute_batch", Args: raw},
	})
	wantDenied(t, "different payload", status, env, 409, "REQUEST_ID_CONFLICT")
}

func TestSecretNotInFailureEnvelope(t *testing.T) {
	t.Setenv("FAHIS_TEST_PW", "s3cret-value")
	e := newEnv(t, nil)
	c := e.client("ctl-a")
	id := e.create(c)
	d := e.op.last()
	d.mu.Lock()
	d.echoErr = true
	d.mu.Unlock()
	_, env := e.command(c, id, "execute_batch", map[string]any{"actions": []any{fillSecret("FAHIS_TEST_PW")}})
	if env.OK || env.Error == nil {
		t.Fatalf("expected a failure envelope: %s", mustJSON(env))
	}
	if bytes.Contains(mustJSON(env), []byte("s3cret-value")) || !bytes.Contains([]byte(env.Error.Message), []byte("[REDACTED]")) {
		t.Fatalf("failure envelope leaks the secret: %s", mustJSON(env))
	}
}

func TestSecretFieldMarkedSensitive(t *testing.T) {
	t.Setenv("FAHIS_TEST_PW", "s3cret-value")
	e := newEnv(t, func(p *Policy, _ *Config) { p.Screenshots = "masked" })
	c := e.client("ctl-a")
	id := e.create(c)
	if status, env := e.command(c, id, "execute_batch", map[string]any{"actions": []any{fillSecret("FAHIS_TEST_PW")}}); status != 200 || !env.OK {
		t.Fatalf("fill: %d %s", status, mustJSON(env))
	}
	_, env := e.command(c, id, "get_screen", map[string]any{})
	var page struct {
		Elements []struct {
			ResourceID string `json:"resourceId"`
			Text       string `json:"text"`
			Sensitive  bool   `json:"sensitive"`
		} `json:"elements"`
	}
	if err := json.Unmarshal(env.Data, &page); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, el := range page.Elements {
		if el.ResourceID == "app:id/name" || el.ResourceID == "app:id/echo" {
			seen++
			if !el.Sensitive || el.Text != "[REDACTED]" {
				t.Fatalf("%s: sensitive=%v text=%q (masked screenshots need the flag)", el.ResourceID, el.Sensitive, el.Text)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("expected the field and the echo label, saw %d: %s", seen, env.Data)
	}
}

func TestCloseHonoursCallerDeadline(t *testing.T) {
	e := newEnv(t, nil)
	c := e.client("ctl-a")
	e.create(c)
	d := e.op.last()
	d.mu.Lock()
	d.slowClose = true
	d.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	e.srv.Close(ctx)
	if el := time.Since(start); el > 5*time.Second {
		t.Fatalf("Close took %s with a 300ms budget", el)
	}
}

// Secret values that collide with protocol strings never rewrite codes, outcomes or identifiers.
func TestScrubKeepsProtocolValues(t *testing.T) {
	for _, secret := range []string{"ERROR", "failed", "sess_", "snap_", "k_", "android"} {
		t.Run(secret, func(t *testing.T) {
			t.Setenv("FAHIS_TEST_PW", secret)
			e := newEnv(t, nil)
			c := e.client("ctl-a")
			id := e.create(c)
			if status, env := e.command(c, id, "get_screen", map[string]any{}); status != 200 || !env.OK {
				t.Fatalf("get_screen on the returned session id %q: %d %s", id, status, mustJSON(env))
			}
			d := e.op.last()
			d.mu.Lock()
			d.echoErr = true
			d.mu.Unlock()
			_, env := e.command(c, id, "execute_batch", map[string]any{"actions": []any{fillSecret("FAHIS_TEST_PW")}})
			if env.OK || env.Error == nil {
				t.Fatalf("expected a failure: %s", mustJSON(env))
			}
			if env.Error.Code != "DRIVER_ERROR" || (env.Error.Outcome != "failed" && env.Error.Outcome != "unknown" && env.Error.Outcome != "not_started") {
				t.Fatalf("protocol values rewritten: code %q outcome %q", env.Error.Code, env.Error.Outcome)
			}
			if bytes.Contains([]byte(env.Error.Message), []byte("backend echoed "+secret)) {
				t.Fatalf("message not scrubbed: %q", env.Error.Message)
			}
			if status, env := e.do(c, http.MethodDelete, "/v1/sessions/"+id, nil); status != 200 || !env.OK {
				t.Fatalf("delete: %d %s", status, mustJSON(env))
			}
		})
	}
}

// A secret value inside a texts array (the texts of the focused element) is redacted like any other element text.
func TestScrubCoversTexts(t *testing.T) {
	s := &Server{secrets: []string{"hunter2-secret"}}
	out := s.scrub([]byte(`{"ok":true,"data":{"texts":["Welcome","code hunter2-secret"],"key":"hunter2-secret"}}`))
	if bytes.Contains(out, []byte("code hunter2-secret")) {
		t.Fatalf("secret left in texts: %s", out)
	}
	var v struct {
		Data struct {
			Texts []string `json:"texts"`
			Key   string   `json:"key"`
		} `json:"data"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Data.Texts) != 2 || strings.Contains(v.Data.Texts[1], "hunter2-secret") || v.Data.Texts[0] != "Welcome" {
		t.Fatalf("texts not scrubbed: %s", out)
	}
	if v.Data.Key != "hunter2-secret" {
		t.Fatalf("protocol value rewritten: %s", out)
	}
}
