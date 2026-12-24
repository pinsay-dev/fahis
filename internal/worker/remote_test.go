package worker

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/target"
	"github.com/pinsay-dev/fahis/internal/worker/workertest"
)

// bigDrv is the fake driver with a 1200-element screen: the name field, the Next button and 1198 labels.
type bigDrv struct{ *fakeDrv }

func (b bigDrv) Observe(ctx context.Context, o driver.ObserveOptions) (driver.RawObservation, error) {
	obs, err := b.fakeDrv.Observe(ctx, o)
	if err != nil {
		return obs, err
	}
	for i := 0; i < 1198; i++ {
		y := 1000 + i
		obs.Root.Children = append(obs.Root.Children, &driver.RawNode{Class: "android.widget.TextView", Package: demoApp,
			ResourceID: "app:id/row", Text: "row " + itoa(i), Bounds: driver.Bounds{0, y, 1080, y + 1}, Enabled: true, Displayed: bptr(true)})
	}
	return obs, nil
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for ; i > 0; i /= 10 {
		b = append([]byte{byte('0' + i%10)}, b...)
	}
	return string(b)
}

type bigOpener struct {
	err     error // when set, Open fails with it
	mu      sync.Mutex
	drivers []*fakeDrv
}

func (o *bigOpener) Open(_ context.Context, opt target.Options) (*target.Opened, error) {
	if o.err != nil {
		return nil, o.err
	}
	d := &fakeDrv{started: make(chan struct{})}
	o.mu.Lock()
	o.drivers = append(o.drivers, d)
	o.mu.Unlock()
	caps, _ := d.Capabilities(context.Background())
	return &target.Opened{
		Session:      session.New(opt.SessionID, bigDrv{d}, target.RedactPolicy(opt.Config.Privacy), 0),
		Capabilities: caps, Platform: driver.Android, AppID: demoApp,
	}, nil
}

func (o *bigOpener) last() *fakeDrv {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.drivers[len(o.drivers)-1]
}

type remoteEnv struct {
	srv    *Server
	op     *bigOpener
	clock  *fakeClock
	cfg    config.Config
	opener Opener
	pol    Policy
}

func startRemote(t *testing.T, mod func(*Policy)) *remoteEnv {
	t.Helper()
	pki := workertest.NewPKI(t)
	pol := testPolicy()
	if mod != nil {
		mod(&pol)
	}
	clock, op := newFakeClock(), &bigOpener{}
	srv, err := New(Config{Policy: pol, Opener: op, Home: t.TempDir(), Clock: clock})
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
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(15 * time.Second):
			t.Error("Serve did not return")
		}
	})
	cert, key := pki.Client(t, "ctl-a")
	cfg := config.Config{
		Targets:          map[string]config.Target{"dev": {Platform: "android", Device: "emulator-5580", App: demoApp, Worker: "lab"}},
		Workers:          map[string]config.Worker{"lab": {URL: "https://" + ln.Addr().String(), CAFile: pki.CAFile, CertFile: cert, KeyFile: key}},
		AllowedApps:      []string{demoApp},
		AllowedSecretEnv: []string{"FAHIS_TEST_PW"},
	}
	return &remoteEnv{srv: srv, op: op, clock: clock, cfg: cfg, pol: pol,
		// Timeout is a hang guard: the lease and heartbeat logic run on the fake clock.
		opener: Opener{Timeout: time.Minute, Clock: clock, heartbeat: 10 * time.Millisecond}}
}

func (e *remoteEnv) open(t *testing.T, mod func(*config.Config)) *target.Opened {
	t.Helper()
	cfg := e.cfg
	if mod != nil {
		mod(&cfg)
	}
	op, err := e.opener.Open(context.Background(), target.Options{Config: cfg, TargetName: "dev", SessionID: "sess_x/1"})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = op.Stepper.Close(context.Background()) })
	return op
}

func (e *remoteEnv) policy() action.Policy {
	return action.Policy{AllowedApps: e.cfg.AllowedApps, AllowedSecretEnv: e.cfg.AllowedSecretEnv}
}

func tapNext() action.Action {
	return action.Action{Op: "tap", Target: &action.Target{Selector: &selector.Selector{ResourceID: "app:id/next"}}}
}

func fillName(secret string) action.Action {
	return action.Action{Op: "fill", Target: &action.Target{Selector: &selector.Selector{ResourceID: "app:id/name"}}, SecretEnv: secret}
}

func TestRemoteOpenedShape(t *testing.T) {
	e := startRemote(t, nil)
	op := e.open(t, nil)
	if op.Session != nil || op.Stepper == nil || op.ClearData != nil || op.Launch != nil {
		t.Fatalf("opened: %+v", op)
	}
	if op.Serial != "lab/emulator-5580" || op.AppID != demoApp || op.Platform != driver.Android {
		t.Fatalf("opened: %+v", op)
	}
	for _, n := range []driver.CapabilityName{driver.CapScreenshot, driver.CapVideo} {
		if c := op.Capabilities.Get(n); c.Status != driver.StatusUnsupported || c.Reason == "" {
			t.Fatalf("%s: %+v", n, c)
		}
	}
	if op.Capabilities.Get(driver.CapTap).Status != driver.StatusSupported {
		t.Fatalf("tap: %+v", op.Capabilities.Get(driver.CapTap))
	}
}

func TestRemoteObservePagesAll(t *testing.T) {
	e := startRemote(t, nil)
	snap, err := e.open(t, nil).Stepper.Observe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Elements) < 1200 || !snap.Complete || snap.NextCursor != nil || snap.SnapshotID == "" {
		t.Fatalf("elements %d complete %v next %v id %q", len(snap.Elements), snap.Complete, snap.NextCursor, snap.SnapshotID)
	}
}

func TestRemoteDoTap(t *testing.T) {
	e := startRemote(t, nil)
	res, snap, err := e.open(t, nil).Stepper.Do(context.Background(), tapNext(), e.policy())
	if err != nil || res.Outcome != driver.OutcomeConfirmed || snap == nil {
		t.Fatalf("res %+v snap %v err %v", res, snap, err)
	}
	if n := e.op.last().executeCount(); n != 1 {
		t.Fatalf("driver executed %d actions", n)
	}
}

func TestRemoteSecretEnvResolvedOnWorker(t *testing.T) {
	e := startRemote(t, nil)
	t.Setenv("FAHIS_TEST_PW", "s3cret")
	op := e.open(t, nil)
	// Remote.Do never reads the variable; the worker resolves it from its own environment.
	if _, _, err := op.Stepper.Do(context.Background(), fillName("FAHIS_TEST_PW"), e.policy()); err != nil {
		t.Fatal(err)
	}
	d := e.op.last()
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.executed) != 1 || d.executed[0].Text != "s3cret" || !d.executed[0].Secret {
		t.Fatalf("driver saw %+v", d.executed)
	}
}

func TestRemoteSecretEnvControllerDenied(t *testing.T) {
	e := startRemote(t, nil)
	t.Setenv("FAHIS_TEST_PW", "s3cret")
	op := e.open(t, nil)
	_, _, err := op.Stepper.Do(context.Background(), fillName("FAHIS_TEST_PW"), action.Policy{AllowedSecretEnv: []string{"OTHER"}})
	wantCode(t, "controller denial", err, errcode.PolicyDenied)
	if n := e.op.last().executeCount(); n != 0 {
		t.Fatalf("driver executed %d actions", n)
	}
}

func TestRemoteLaunchArgumentSecretEnvControllerDenied(t *testing.T) {
	e := startRemote(t, nil)
	op := e.open(t, nil)
	launch := action.Action{Op: action.OpLaunch, AppID: "dev.pinsay.fahis.demo", Arguments: map[string]action.LaunchArg{"tok": action.SecretArg("FAHIS_TEST_PW")}}
	_, _, err := op.Stepper.Do(context.Background(), launch, action.Policy{AllowedSecretEnv: []string{"OTHER"}})
	wantCode(t, "controller denial", err, errcode.PolicyDenied)
	if n := e.op.last().executeCount(); n != 0 {
		t.Fatalf("driver executed %d actions", n)
	}
}

func TestRemoteSecretEnvWorkerDenied(t *testing.T) {
	e := startRemote(t, func(p *Policy) { p.AllowedSecretEnv = []string{"OTHER_ONLY"} })
	t.Setenv("FAHIS_TEST_PW", "s3cret")
	op := e.open(t, nil)
	_, _, err := op.Stepper.Do(context.Background(), fillName("FAHIS_TEST_PW"), e.policy())
	wantCode(t, "worker denial", err, errcode.PolicyDenied)
	if n := e.op.last().executeCount(); n != 0 {
		t.Fatalf("driver executed %d actions", n)
	}
}

func TestRemoteControllerAppPolicy(t *testing.T) {
	e := startRemote(t, nil)
	_, err := e.opener.Open(context.Background(), target.Options{TargetName: "dev", SessionID: "s", Config: func() config.Config {
		c := e.cfg
		c.AllowedApps = []string{"another.app"}
		return c
	}()})
	wantCode(t, "app policy", err, errcode.PolicyDenied)
	if len(e.op.drivers) != 0 {
		t.Fatal("a session was opened")
	}
}

func TestRemoteHeartbeatKeepsLeaseAlive(t *testing.T) {
	e := startRemote(t, nil)
	op := e.open(t, nil)
	for i := 0; i < 9; i++ { // three lease periods
		e.clock.Advance(20 * time.Second)
		time.Sleep(60 * time.Millisecond) // several heartbeats
		e.srv.Sweep()
	}
	if _, err := op.Stepper.Observe(context.Background()); err != nil {
		t.Fatalf("lease did not survive: %v", err)
	}
}

func TestRemoteLeaseExpiry(t *testing.T) {
	e := startRemote(t, nil)
	op := e.open(t, nil)
	rs := op.Stepper.(*remoteSession)
	rs.stopOnce.Do(func() { rs.stopBeat(); <-rs.done }) // no heartbeats: the lease runs out
	e.clock.Advance(LeaseTTL + time.Second)
	e.srv.Sweep()
	_, err := op.Stepper.Observe(context.Background())
	wantCode(t, "expired lease", err, errcode.WorkerError)
	if !rs.lost.Load() {
		t.Fatal("lost not set")
	}
	_, _, err = op.Stepper.Do(context.Background(), tapNext(), e.policy())
	wantCode(t, "do after loss", err, errcode.WorkerError)
}

func TestRemoteHeartbeatNoticesLoss(t *testing.T) {
	e := startRemote(t, nil)
	op := e.open(t, nil)
	rs := op.Stepper.(*remoteSession)
	e.clock.Advance(LeaseTTL + time.Second)
	e.srv.Sweep()
	deadline := time.Now().Add(5 * time.Second)
	for !rs.lost.Load() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !rs.lost.Load() {
		t.Fatal("heartbeat did not notice the lost lease")
	}
	_, err := op.Stepper.Observe(context.Background())
	wantCode(t, "lost", err, errcode.WorkerError)
}

func TestRemoteCloseIdempotent(t *testing.T) {
	e := startRemote(t, nil)
	op := e.open(t, nil)
	if err := op.Stepper.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := op.Stepper.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if e.srv.leases.count() != 0 {
		t.Fatal("session still leased")
	}
}

// fakeWorker is a TLS worker whose answers the test scripts: HTTP/1.1 only, the client certificate required.
type fakeWorker struct {
	pki      *workertest.PKI
	ln       net.Listener
	commands atomic.Int64
	beats    atomic.Int64
}

func startFakeWorker(t *testing.T, h func(w http.ResponseWriter, r *http.Request, fw *fakeWorker)) *fakeWorker {
	t.Helper()
	pki := workertest.NewPKI(t)
	cfg, err := ServerTLS(pki.ServerCert, pki.ServerKey, pki.CAFile)
	if err != nil {
		t.Fatal(err)
	}
	cfg.NextProtos = []string{"http/1.1"}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", cfg)
	if err != nil {
		t.Fatal(err)
	}
	fw := &fakeWorker{pki: pki, ln: ln}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h(w, r, fw) })}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return fw
}

func (fw *fakeWorker) workerConfig(t *testing.T) config.Worker {
	t.Helper()
	cert, key := fw.pki.Client(t, "ctl-a")
	return config.Worker{URL: "https://" + fw.ln.Addr().String(), CAFile: fw.pki.CAFile, CertFile: cert, KeyFile: key}
}

func (fw *fakeWorker) client(t *testing.T) *Client {
	t.Helper()
	c, err := NewClient("lab", fw.workerConfig(t), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (fw *fakeWorker) config(t *testing.T, allowed ...string) config.Config {
	return config.Config{
		Targets:     map[string]config.Target{"dev": {Platform: "android", Device: "emulator-5580", App: demoApp, Worker: "lab"}},
		Workers:     map[string]config.Worker{"lab": fw.workerConfig(t)},
		AllowedApps: allowed,
	}
}

func (fw *fakeWorker) open(t *testing.T, o Opener, allowed ...string) (*target.Opened, error) {
	t.Helper()
	if o.Timeout == 0 {
		// Timeout is a hang guard: the lease and heartbeat logic run on the fake clock.
		o.Timeout = time.Minute
	}
	return o.Open(context.Background(), target.Options{Config: fw.config(t, allowed...), TargetName: "dev", SessionID: "s1"})
}

func writeJSON(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, body)
}

var fakeOpenReply = `{"ok":true,"data":{"sessionId":"sess1","capabilities":{` +
	`"` + string(driver.CapAppReset) + `":{"status":"supported"},"` + string(driver.CapAppInstall) + `":{"status":"supported"},` +
	`"` + string(driver.CapScreenshot) + `":{"status":"supported"},"` + string(driver.CapVideo) + `":{"status":"supported"}}}}`

// baseHandler serves session create and close; other routes go to rest.
func baseHandler(rest func(w http.ResponseWriter, r *http.Request, fw *fakeWorker)) func(http.ResponseWriter, *http.Request, *fakeWorker) {
	return func(w http.ResponseWriter, r *http.Request, fw *fakeWorker) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/sessions":
			writeJSON(w, fakeOpenReply)
		case r.Method == http.MethodDelete:
			writeJSON(w, `{"ok":true,"data":{}}`)
		default:
			rest(w, r, fw)
		}
	}
}

func TestRemoteLaunchTerminateControllerAppPolicy(t *testing.T) {
	fw := startFakeWorker(t, baseHandler(func(w http.ResponseWriter, r *http.Request, fw *fakeWorker) {
		if strings.HasSuffix(r.URL.Path, "/commands") {
			fw.commands.Add(1)
		}
		writeJSON(w, `{"ok":true,"data":{}}`)
	}))
	op, err := fw.open(t, Opener{heartbeat: time.Hour})
	if err == nil {
		_ = op.Stepper.Close(context.Background())
		t.Fatal("empty controller allowedApps must deny Open")
	}
	wantCode(t, "empty allowedApps", err, errcode.PolicyDenied)

	op, err = fw.open(t, Opener{heartbeat: time.Hour}, demoApp)
	if err != nil {
		t.Fatal(err)
	}
	defer op.Stepper.Close(context.Background())
	pol := action.Policy{AllowedApps: []string{demoApp}}
	for _, o := range []string{action.OpLaunch, action.OpTerminate} {
		_, _, err := op.Stepper.Do(context.Background(), action.Action{Op: o, AppID: "worker.only.app"}, pol)
		wantCode(t, o, err, errcode.PolicyDenied)
	}
	if n := fw.commands.Load(); n != 0 {
		t.Fatalf("%d commands reached the worker", n)
	}
}

func TestRemoteCapabilitiesAppSetupUnsupported(t *testing.T) {
	fw := startFakeWorker(t, baseHandler(func(w http.ResponseWriter, r *http.Request, fw *fakeWorker) {}))
	op, err := fw.open(t, Opener{heartbeat: time.Hour}, demoApp)
	if err != nil {
		t.Fatal(err)
	}
	defer op.Stepper.Close(context.Background())
	for _, n := range []driver.CapabilityName{driver.CapAppReset, driver.CapAppInstall, driver.CapScreenshot, driver.CapVideo} {
		if op.Capabilities[n].Status != driver.StatusUnsupported {
			t.Errorf("%s is supported on a worker target", n)
		}
	}
}

func TestClientDoesNotFollowRedirects(t *testing.T) {
	var hits atomic.Int64
	fw := startFakeWorker(t, func(w http.ResponseWriter, r *http.Request, fw *fakeWorker) {
		hits.Add(1)
		http.Redirect(w, r, "/v1/elsewhere", http.StatusFound)
	})
	_, err := fw.client(t).Info(context.Background())
	wantCode(t, "302", err, errcode.WorkerError)
	if hits.Load() != 1 {
		t.Fatalf("%d requests, want 1", hits.Load())
	}
}

func TestNewClientRejectsBadURLs(t *testing.T) {
	fw := startFakeWorker(t, func(http.ResponseWriter, *http.Request, *fakeWorker) {})
	good := fw.workerConfig(t)
	for _, u := range []string{good.URL + "?a=1", good.URL + "#f", good.URL + "/api", "https://user:pw@" + fw.ln.Addr().String(), "http://" + fw.ln.Addr().String()} {
		w := good
		w.URL = u
		_, err := NewClient("lab", w, time.Second)
		wantCode(t, u, err, errcode.InvalidInput)
	}
	w := good
	w.URL += "/"
	if _, err := NewClient("lab", w, time.Second); err != nil {
		t.Fatalf("trailing slash: %v", err)
	}
}

func TestRemoteCloseBoundedWhileHeartbeatHangs(t *testing.T) {
	started := make(chan struct{}, 1)
	fw := startFakeWorker(t, baseHandler(func(w http.ResponseWriter, r *http.Request, fw *fakeWorker) {
		if strings.HasSuffix(r.URL.Path, "/heartbeat") {
			fw.beats.Add(1)
			select {
			case started <- struct{}{}:
			default:
			}
			<-r.Context().Done()
			return
		}
		writeJSON(w, `{"ok":true,"data":{}}`)
	}))
	op, err := fw.open(t, Opener{Timeout: time.Minute, heartbeat: 10 * time.Millisecond}, demoApp)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("no heartbeat started")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	begin := time.Now()
	if err := op.Stepper.Close(ctx); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if d := time.Since(begin); d > 3*time.Second {
		t.Fatalf("Close took %s", d)
	}
}

// observeWorker answers get_screen with the given pages: page i carries nextCursor next(i) and snapshotId id(i).
func observeWorker(t *testing.T, page func(n int, cursor string) string) *fakeWorker {
	var n atomic.Int64
	return startFakeWorker(t, baseHandler(func(w http.ResponseWriter, r *http.Request, fw *fakeWorker) {
		if !strings.HasSuffix(r.URL.Path, "/commands") {
			writeJSON(w, `{"ok":true,"data":{}}`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		cursor := ""
		if i := strings.Index(string(body), `"cursor":"`); i >= 0 {
			cursor = strings.SplitN(string(body)[i+len(`"cursor":"`):], `"`, 2)[0]
		}
		writeJSON(w, `{"ok":true,"data":`+page(int(n.Add(1)), cursor)+`}`)
	}))
}

func screenPage(id, next string) string {
	nc := "null"
	if next != "" {
		nc = `"` + next + `"`
	}
	return fmt.Sprintf(`{"snapshotId":%q,"complete":false,"nextCursor":%s,"elements":[]}`, id, nc)
}

func TestRemoteObserveRejectsInconsistentPaging(t *testing.T) {
	cases := map[string]func(n int, cursor string) string{
		"looping cursor": func(n int, c string) string { return screenPage("snap1", "c1") },
		"empty cursor": func(n int, c string) string {
			return `{"snapshotId":"snap1","complete":false,"nextCursor":"","elements":[]}`
		},
		"snapshot changed": func(n int, c string) string {
			if n == 1 {
				return screenPage("snap1", "c1")
			}
			return screenPage("snap2", "")
		},
		"endless pages": func(n int, c string) string { return screenPage("snap1", fmt.Sprintf("c%d", n)) },
	}
	for name, page := range cases {
		t.Run(name, func(t *testing.T) {
			fw := observeWorker(t, page)
			op, err := fw.open(t, Opener{heartbeat: time.Hour}, demoApp)
			if err != nil {
				t.Fatal(err)
			}
			defer op.Stepper.Close(context.Background())
			_, err = op.Stepper.Observe(context.Background())
			e := wantCode(t, name, err, errcode.WorkerError)
			if !strings.Contains(e.Message, "inconsistent screen") {
				t.Fatalf("message %q", e.Message)
			}
		})
	}
}

// dropAfterRequest accepts TLS connections, reads one whole request and closes the connection unanswered.
func dropAfterRequest(t *testing.T) *fakeWorker {
	t.Helper()
	pki := workertest.NewPKI(t)
	cfg, err := ServerTLS(pki.ServerCert, pki.ServerKey, pki.CAFile)
	if err != nil {
		t.Fatal(err)
	}
	cfg.NextProtos = []string{"http/1.1"}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				req, err := http.ReadRequest(bufio.NewReader(c))
				if err == nil {
					_, _ = io.Copy(io.Discard, req.Body)
				}
			}()
		}
	}()
	return &fakeWorker{pki: pki, ln: ln}
}

func TestClientTransportDropAfterWriteIsUnknown(t *testing.T) {
	fw := dropAfterRequest(t)
	c := fw.client(t)
	deadline := time.Now().Add(time.Minute).UTC().Format(time.RFC3339Nano)
	_, err := c.CreateSession(context.Background(), CreateRequest{RequestID: "x", Deadline: deadline})
	e := wantCode(t, "CreateSession", err, errcode.WorkerError)
	if e.Outcome != errcode.Unknown {
		t.Fatalf("CreateSession outcome = %s, want unknown", e.Outcome)
	}
	_, err = c.Command(context.Background(), "sess1", CommandRequest{RequestID: "y", Deadline: deadline, Command: Command{Tool: "get_screen"}})
	e = wantCode(t, "Command", err, errcode.WorkerError)
	if e.Outcome != errcode.Unknown {
		t.Fatalf("Command outcome = %s, want unknown", e.Outcome)
	}
}
