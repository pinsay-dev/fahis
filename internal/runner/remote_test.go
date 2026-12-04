package runner

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/target"
	"github.com/pinsay-dev/fahis/internal/worker"
	"github.com/pinsay-dev/fahis/internal/worker/workertest"
)

// remoteOptions serves a loopback worker whose sessions come from op and returns runner options with a worker
// target "dev" behind the routed opener.
func remoteOptions(t *testing.T, op *fakeOpener) Options {
	t.Helper()
	pki := workertest.NewPKI(t)
	home := t.TempDir()
	srv, err := worker.New(worker.Config{
		Policy: worker.Policy{
			SchemaVersion:    1,
			Clients:          []worker.PolicyClient{{CommonName: "ctl"}},
			Devices:          []worker.PolicyDevice{{ID: "fake", Platform: "android"}},
			AllowedApps:      []string{testApp},
			AllowedSecretEnv: []string{"FAHIS_TEST_PASSWORD"},
			Operations:       append([]string(nil), worker.CommandTools...),
			MaxSessions:      2,
			Screenshots:      "explicit",
		},
		Opener: op, Home: home,
	})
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
		select {
		case <-done:
		case <-time.After(15 * time.Second):
			t.Error("Serve did not return")
		}
	})
	cert, key := pki.Client(t, "ctl")
	o := testOptions(nil)
	o.Config.Targets = map[string]config.Target{"dev": {Platform: "android", Device: "fake", App: testApp, Worker: "lab"}}
	o.Config.Workers = map[string]config.Worker{"lab": {URL: "https://" + ln.Addr().String(), CAFile: pki.CAFile, CertFile: cert, KeyFile: key}}
	o.Home = home
	o.Opener = target.Routed{Local: &fakeOpener{err: context.Canceled}, Remote: worker.Opener{Timeout: 5 * time.Second}}
	return o
}

func TestWorkerTargetPasses(t *testing.T) {
	op := newOpener(staticScene(titleNode, goNode))
	o := remoteOptions(t, op)
	tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "", tapGo+assertTitle))
	if tr.Result != Passed || tr.ExitCode != 0 {
		t.Fatalf("result=%s exit=%d: %+v", tr.Result, tr.ExitCode, tr.Attempts)
	}
	if op.openCount() != 1 || op.driverAt(0).executeCount() != 1 {
		t.Fatalf("worker opens %d executes %d", op.openCount(), op.driverAt(0).executeCount())
	}
	if tr.Target != "dev" {
		t.Fatalf("target %q", tr.Target)
	}
	if n := op.driverAt(0).closed; n != 1 {
		t.Fatalf("worker session closed %d times", n)
	}
}

func TestWorkerTargetSecretNotSetOnController(t *testing.T) {
	// The variable exists only in the worker's environment; the controller must not require it. Both live in
	// this process, so the controller-side pre-check is what this exercises: with the variable unset the test
	// fails before open for a local target (TestMissingSecretEnvFailsBeforeOpen) and must run for a worker one.
	t.Setenv("FAHIS_TEST_PASSWORD", "")
	steps := `  - id: pw
    fill:
      target: {selector: {accessibilityId: pw}}
      secret: pw
` + assertTitle
	pwNode := node{id: "pw", class: "android.widget.EditText", bounds: driver.Bounds{80, 500, 1000, 600}}
	op := newOpener(staticScene(titleNode, pwNode))
	o := remoteOptions(t, op)
	tr := runOne(t, o, writeTest(t, t.TempDir(), "a.fahis.yaml", "secrets:\n  pw: FAHIS_TEST_PASSWORD\n", steps))
	if tr.Result != Passed {
		t.Fatalf("result=%s: %+v", tr.Result, lastAttempt(tr).Steps)
	}
	if op.openCount() != 1 {
		t.Fatalf("worker opens %d", op.openCount())
	}
}
