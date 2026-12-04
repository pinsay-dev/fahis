package worker

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/worker/workertest"
)

type liveWorker struct {
	pki  *workertest.PKI
	op   *fakeOpener
	url  string
	stop func()
	home string
}

// startLive serves a worker on 127.0.0.1:0 through Server.Serve.
func startLive(t *testing.T) *liveWorker {
	t.Helper()
	pki := workertest.NewPKI(t)
	op := &fakeOpener{}
	home := t.TempDir()
	srv, err := New(Config{Policy: testPolicy(), Opener: op, Home: home})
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
	w := &liveWorker{pki: pki, op: op, url: "https://" + ln.Addr().String(), home: home}
	var stopped bool
	w.stop = func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		select {
		case <-done:
		case <-time.After(15 * time.Second):
			t.Error("Serve did not return")
		}
	}
	t.Cleanup(w.stop)
	return w
}

func (w *liveWorker) client(t *testing.T, cn string) *Client {
	t.Helper()
	cert, key := w.pki.Client(t, cn)
	c, err := NewClient("lab", config.Worker{URL: w.url, CAFile: w.pki.CAFile, CertFile: cert, KeyFile: key}, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func wantCode(t *testing.T, what string, err error, code errcode.Code) *errcode.Error {
	t.Helper()
	e, ok := errcode.As(err)
	if !ok || e.Code != code {
		t.Fatalf("%s: error %v, want code %s", what, err, code)
	}
	return e
}

func TestClientRoundTrip(t *testing.T) {
	w := startLive(t)
	c := w.client(t, "ctl-a")
	ctx := context.Background()

	info, err := c.Info(ctx)
	if err != nil || info.Protocol != ProtocolVersion {
		t.Fatalf("Info: %+v %v", info, err)
	}
	devs, err := c.Devices(ctx)
	if err != nil || len(devs.Devices) != 2 || devs.Devices[0].ID != "emulator-5580" {
		t.Fatalf("Devices: %+v %v", devs, err)
	}

	dl := time.Now().Add(time.Minute).UTC().Format(time.RFC3339Nano)
	launch := false
	env, err := c.CreateSession(ctx, CreateRequest{RequestID: "rt-1", Deadline: dl, Launch: &launch,
		Target: TargetRef{Platform: "android", Device: "emulator-5580", App: demoApp}})
	if err != nil || !env.OK {
		t.Fatalf("CreateSession: %+v %v", env, err)
	}
	var d struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(env.Data, &d); err != nil || d.SessionID == "" {
		t.Fatalf("create data: %s", env.Data)
	}

	env, err = c.Command(ctx, d.SessionID, CommandRequest{RequestID: "rt-2", Deadline: dl,
		Command: Command{Tool: "get_screen", Args: json.RawMessage(`{}`)}})
	if err != nil || !env.OK {
		t.Fatalf("Command: %+v %v", env, err)
	}
	// A refused command is an envelope, not an error.
	env, err = c.Command(ctx, "no-such-session", CommandRequest{RequestID: "rt-3", Deadline: dl,
		Command: Command{Tool: "get_screen", Args: json.RawMessage(`{}`)}})
	if err != nil || env.OK || env.Error == nil || env.Error.Code != string(errcode.SessionNotFound) {
		t.Fatalf("Command unknown session: %+v %v", env, err)
	}

	hb, err := c.Heartbeat(ctx, d.SessionID)
	if err != nil || hb.ExpiresInMs <= 0 {
		t.Fatalf("Heartbeat: %+v %v", hb, err)
	}
	_, err = c.Heartbeat(ctx, "no-such-session")
	wantCode(t, "Heartbeat unknown session", err, errcode.SessionNotFound)

	env, err = c.CloseSession(ctx, d.SessionID)
	if err != nil || !env.OK {
		t.Fatalf("CloseSession: %+v %v", env, err)
	}
	if _, _, err := c.Artifact(ctx, d.SessionID, "none", 1024); err == nil {
		t.Fatal("Artifact of a closed session must fail")
	}
}

func TestClientUpload(t *testing.T) {
	w := startLive(t)
	c := w.client(t, "ctl-a")
	apk := filepath.Join(t.TempDir(), "app.apk")
	if err := os.WriteFile(apk, testAPK(t, demoApp), 0o600); err != nil {
		t.Fatal(err)
	}
	up, err := c.Upload(context.Background(), apk)
	if err != nil || up.AppID != demoApp || up.Size == 0 {
		t.Fatalf("Upload: %+v %v", up, err)
	}
	bad := filepath.Join(t.TempDir(), "bad.apk")
	if err := os.WriteFile(bad, []byte("not an apk"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = c.Upload(context.Background(), bad)
	wantCode(t, "Upload of a non-APK", err, errcode.InvalidInput)
}

func TestClientServerStopped(t *testing.T) {
	w := startLive(t)
	c := w.client(t, "ctl-a")
	w.stop()
	_, err := c.Info(context.Background())
	wantCode(t, "Info after stop", err, errcode.WorkerError)
	_, err = c.CreateSession(context.Background(), CreateRequest{RequestID: "x", Deadline: time.Now().Add(time.Minute).UTC().Format(time.RFC3339Nano)})
	e := wantCode(t, "CreateSession after stop", err, errcode.WorkerError)
	if e.Outcome != errcode.NotStarted {
		t.Fatalf("outcome = %s, want not_started (nothing was written)", e.Outcome)
	}
}

func TestClientRogueCertificate(t *testing.T) {
	w := startLive(t)
	cert, key := w.pki.RogueClient(t, "ctl-a")
	c, err := NewClient("lab", config.Worker{URL: w.url, CAFile: w.pki.CAFile, CertFile: cert, KeyFile: key}, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Info(context.Background())
	wantCode(t, "rogue client", err, errcode.WorkerError)
}

func TestClientUnlistedIdentity(t *testing.T) {
	w := startLive(t)
	c := w.client(t, "stranger")
	_, err := c.Info(context.Background())
	wantCode(t, "unlisted CN", err, errcode.PolicyDenied)
	_, err = c.Devices(context.Background())
	wantCode(t, "unlisted CN devices", err, errcode.PolicyDenied)
}

func TestNewClientNeedsCertificate(t *testing.T) {
	w := startLive(t)
	cert, key := w.pki.Client(t, "ctl-a")
	for _, cfg := range []config.Worker{
		{URL: w.url, CAFile: w.pki.CAFile, KeyFile: key},
		{URL: w.url, CAFile: w.pki.CAFile, CertFile: cert},
	} {
		_, err := NewClient("lab", cfg, time.Second)
		wantCode(t, "missing cert or key", err, errcode.InvalidInput)
	}
	_, err := NewClient("lab", config.Worker{URL: "http://127.0.0.1:1", CAFile: w.pki.CAFile, CertFile: cert, KeyFile: key}, time.Second)
	wantCode(t, "plain http url", err, errcode.InvalidInput)
}
