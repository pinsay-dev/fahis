package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/target"
	"github.com/pinsay-dev/fahis/internal/worker"
	"github.com/pinsay-dev/fahis/internal/worker/workertest"
)

func TestWorkerServeRequiresFlags(t *testing.T) {
	isolateEnv(t)
	for _, tc := range []struct {
		args    []string
		missing string
	}{
		{[]string{"worker", "serve"}, "--tls-cert"},
		{[]string{"worker", "serve", "--tls-cert", "c", "--tls-key", "k", "--client-ca", "ca"}, "--policy"},
	} {
		var stdout, stderr bytes.Buffer
		code := Execute(context.Background(), append(tc.args, "--lang", "en"), &stdout, &stderr)
		if code != errcode.ExitInvalidInput {
			t.Fatalf("%v: exit = %d, want %d; stderr=%s", tc.args, code, errcode.ExitInvalidInput, stderr.String())
		}
		if !strings.Contains(stderr.String(), tc.missing) {
			t.Fatalf("%v: stderr %q does not name %s", tc.args, stderr.String(), tc.missing)
		}
	}
}

type offsetClock struct{ d time.Duration }

func (c offsetClock) Now() time.Time { return time.Now().Add(c.d) }

type noOpener struct{}

func (noOpener) Open(context.Context, target.Options) (*target.Opened, error) {
	return nil, errcode.New(errcode.DriverError, "no devices in this test")
}

// liveWorkerConfig serves a worker on loopback (its clock offset by skew) and returns a config naming it "lab".
func liveWorkerConfig(t *testing.T, skew time.Duration) string {
	t.Helper()
	pki := workertest.NewPKI(t)
	pol := worker.Policy{
		SchemaVersion: 1,
		Clients:       []worker.PolicyClient{{CommonName: "ctl"}},
		Devices: []worker.PolicyDevice{
			{ID: "emulator-5580", Platform: "android"},
			{ID: "tv-1", Platform: "android-tv"},
		},
		AllowedApps: []string{"dev.pinsay.fahis.demo"},
		Operations:  append([]string(nil), worker.CommandTools...),
	}
	srv, err := worker.New(worker.Config{Policy: pol, Opener: noOpener{}, Home: t.TempDir(), Clock: offsetClock{skew}})
	if err != nil {
		t.Fatal(err)
	}
	tlsCfg, err := worker.ServerTLS(pki.ServerCert, pki.ServerKey, pki.CAFile)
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
		<-done
	})
	cert, key := pki.Client(t, "ctl")
	return writeConfig(t, fmt.Sprintf(`{"schemaVersion":1,"workers":{"lab":{"url":"https://%s","caFile":%q,"certFile":%q,"keyFile":%q}}}`,
		ln.Addr(), pki.CAFile, cert, key))
}

func runCLI(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := Execute(context.Background(), append(args, "--lang", "en"), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestWorkerCheckLive(t *testing.T) {
	isolateEnv(t)
	cfg := liveWorkerConfig(t, 0)

	code, out, errOut := runCLI("--config", cfg, "worker", "check", "lab")
	if code != errcode.ExitOK {
		t.Fatalf("exit = %d; stderr=%s", code, errOut)
	}
	if !strings.HasPrefix(out, "worker lab: ok (protocol 1, ") || !strings.Contains(out, " ms)\n") {
		t.Fatalf("ok line missing: %q", out)
	}
	if !strings.Contains(out, "emulator-5580\tandroid\tunknown\n") || !strings.Contains(out, "tv-1\tandroid-tv\tunknown\n") {
		t.Fatalf("device lines missing: %q", out)
	}

	code, out, errOut = runCLI("--config", cfg, "--json", "worker", "check", "lab")
	if code != errcode.ExitOK {
		t.Fatalf("json exit = %d; stderr=%s", code, errOut)
	}
	var rep struct {
		Worker  string `json:"worker"`
		OK      bool   `json:"ok"`
		Info    worker.Info
		SkewMs  *int64 `json:"skewMs"`
		Devices []worker.DeviceState
	}
	if err := json.Unmarshal([]byte(out), &rep); err != nil || rep.Worker != "lab" || !rep.OK || rep.SkewMs == nil || len(rep.Devices) != 2 || rep.Info.Protocol != 1 {
		t.Fatalf("json report: %v %+v\n%s", err, rep, out)
	}
}

func TestWorkerCheckUnknownWorker(t *testing.T) {
	isolateEnv(t)
	cfg := liveWorkerConfig(t, 0)
	code, _, errOut := runCLI("--config", cfg, "worker", "check", "nope")
	if code != errcode.ExitInvalidInput {
		t.Fatalf("exit = %d, want 2; stderr=%s", code, errOut)
	}
}

func TestWorkerCheckClockSkew(t *testing.T) {
	isolateEnv(t)
	cfg := liveWorkerConfig(t, time.Minute)
	code, _, errOut := runCLI("--config", cfg, "worker", "check", "lab")
	if code != errcode.ExitInfrastructure {
		t.Fatalf("exit = %d, want 4; stderr=%s", code, errOut)
	}
	if !strings.Contains(errOut, "clock differs by") {
		t.Fatalf("stderr %q does not name the clock difference", errOut)
	}
}

func TestDevicesWorker(t *testing.T) {
	isolateEnv(t)
	cfg := liveWorkerConfig(t, 0)

	code, out, errOut := runCLI("--config", cfg, "devices", "--worker", "lab")
	if code != errcode.ExitOK {
		t.Fatalf("exit = %d; stderr=%s", code, errOut)
	}
	if !strings.Contains(out, "emulator-5580\tandroid\tunknown\tphysical") || !strings.Contains(out, "tv-1\tandroid-tv\t") {
		t.Fatalf("devices: %q", out)
	}

	code, out, errOut = runCLI("--config", cfg, "--json", "devices", "--worker", "lab", "--platform", "android-tv")
	if code != errcode.ExitOK {
		t.Fatalf("json exit = %d; stderr=%s", code, errOut)
	}
	var rep struct {
		Devices []struct {
			ID      string `json:"id"`
			Worker  string `json:"worker"`
			Virtual bool   `json:"virtual"`
		} `json:"devices"`
	}
	if err := json.Unmarshal([]byte(out), &rep); err != nil || len(rep.Devices) != 1 || rep.Devices[0].ID != "tv-1" || rep.Devices[0].Worker != "lab" || rep.Devices[0].Virtual {
		t.Fatalf("json devices: %v %+v\n%s", err, rep, out)
	}

	code, _, _ = runCLI("--config", cfg, "devices", "--worker", "nope")
	if code != errcode.ExitInvalidInput {
		t.Fatalf("unknown worker exit = %d, want 2", code)
	}
	code, _, _ = runCLI("--config", cfg, "device", "start", "x", "--platform", "android", "--worker", "lab")
	if code != errcode.ExitPrerequisite {
		t.Fatalf("device start --worker exit = %d, want 3", code)
	}
}

func TestWorkerServeMaxSessionsInvalid(t *testing.T) {
	isolateEnv(t)
	var stdout, stderr bytes.Buffer
	code := Execute(context.Background(), []string{"worker", "serve", "--tls-cert", "c", "--tls-key", "k", "--client-ca", "ca",
		"--policy", "p", "--max-sessions", "0", "--lang", "en"}, &stdout, &stderr)
	if code != errcode.ExitInvalidInput || !strings.Contains(stderr.String(), "--max-sessions") {
		t.Fatalf("exit = %d, want %d; stderr=%s", code, errcode.ExitInvalidInput, stderr.String())
	}
}
