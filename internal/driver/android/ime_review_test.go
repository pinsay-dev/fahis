package android

// Regression tests for the T15 security review (REVIEW-p1-ime-gpt.md findings 1-3), ported from the reviewer's
// probes. They use only API that existed at 94401ef, so they can be run against it to show they fail there.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// ---- finding 1: provisioning diagnostics never carry the token ----

// imeEchoADB is an adb whose content write echoes the token it read from stdin: raw or base64, on stdout, or in
// its error (as stderr would be).
type imeEchoADB struct {
	*imeFakeDevice
	mode string // "stdout-raw", "stdout-base64", "error-stderr", "error-exit"
	exit error  // a real *exec.ExitError, for error-exit
}

func (a *imeEchoADB) ShellStdin(_ context.Context, _ string, r io.Reader, _ ...string) ([]byte, error) {
	data, _ := io.ReadAll(r)
	echo := "java.lang.SecurityException: " + string(data) + " b64=" + base64.StdEncoding.EncodeToString(data) +
		" hex=" + hex.EncodeToString(data)
	switch a.mode {
	case "stdout-raw":
		return append([]byte("Error while accessing provider: "), data...), nil
	case "stdout-base64":
		return []byte(echo), nil
	case "error-stderr":
		return nil, errors.New("adb: stderr: " + echo)
	default: // error-exit: a real exit status wrapped with token-bearing stderr
		return []byte(echo), fmt.Errorf("adb shell: %s: %w", echo, a.exit)
	}
}

// imeExitErr returns a real *exec.ExitError with the given code.
func imeExitErr(t *testing.T, code int) error {
	t.Helper()
	err := exec.Command("sh", "-c", fmt.Sprintf("exit %d", code)).Run()
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		t.Fatalf("no exit error from sh: %v", err)
	}
	return ee
}

func imeTokenForms(tok []byte) []string {
	return []string{
		string(tok), base64.StdEncoding.EncodeToString(tok), base64.RawStdEncoding.EncodeToString(tok),
		base64.URLEncoding.EncodeToString(tok), base64.RawURLEncoding.EncodeToString(tok),
		hex.EncodeToString(tok), strings.ToUpper(hex.EncodeToString(tok)),
	}
}

func TestIMEProvisioningErrorsCarryNoToken(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh for a real exit status")
	}
	exit3 := imeExitErr(t, 3)
	var logs bytes.Buffer
	prevOut, prevFlags := log.Writer(), log.Flags()
	log.SetOutput(&logs)
	defer func() { log.SetOutput(prevOut); log.SetFlags(prevFlags) }()

	wantMsg := map[string]string{
		"stdout-raw":    "DRIVER_ERROR: IME token provisioning failed (exit 0)",
		"stdout-base64": "DRIVER_ERROR: IME token provisioning failed (exit 0)",
		"error-stderr":  "DRIVER_ERROR: IME token provisioning failed (exit unknown)",
		"error-exit":    "DRIVER_ERROR: IME token provisioning failed (exit 3)",
	}
	for mode, want := range wantMsg {
		t.Run(mode, func(t *testing.T) {
			a := &imeEchoADB{imeFakeDevice: newIMEFakeDevice(), mode: mode, exit: exit3}
			m := NewIME(a, "device", 0, t.TempDir())
			token := bytes.Repeat([]byte{42}, imeTokenBytes)
			// Directly, and through Connect with its own random token.
			errs := []error{m.provision(context.Background(), token)}
			var seen [][]byte
			m.random = imeRecordingReader{r: bytes.NewReader(bytes.Repeat([]byte{77}, imeTokenBytes)), seen: &seen}
			errs = append(errs, m.Connect(context.Background()))
			tokens := append([][]byte{token}, seen...)
			for i, err := range errs {
				if err == nil {
					t.Fatalf("error %d: provisioning refusal not reported", i)
				}
				e, ok := errcode.As(err)
				if !ok || e.Code != errcode.DriverError || e.Outcome != errcode.NotStarted {
					t.Fatalf("error %d: code = %v", i, err)
				}
				if errors.Unwrap(e) != nil {
					t.Errorf("error %d keeps a printable cause", i)
				}
				if i == 0 && err.Error() != want {
					t.Errorf("message differs from %q (not printed: it may carry token bytes)", want)
				}
				texts := []string{err.Error(), fmt.Sprintf("%+v", err), fmt.Sprintf("%#v", err), fmt.Sprintf("%v", e.Cause)}
				for _, tok := range tokens {
					for _, f := range imeTokenForms(tok) {
						for _, s := range texts {
							if strings.Contains(s, f) {
								t.Fatalf("error %d (%s) carries a token form", i, mode) // the text itself is not printed
							}
						}
					}
				}
			}
			for _, tok := range tokens {
				for _, f := range imeTokenForms(tok) {
					if strings.Contains(logs.String(), f) {
						t.Fatal("a log line carries a token form")
					}
				}
			}
		})
	}
}

type imeRecordingReader struct {
	r    io.Reader
	seen *[][]byte
}

func (r imeRecordingReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	*r.seen = append(*r.seen, bytes.Clone(p[:n]))
	return n, err
}

// ---- finding 2: two users of one device keep separate recovery records ----

// imeUserRouter routes every call qualified with --user 10 to a second fake device state.
type imeUserRouter struct {
	*imeFakeDevice
	secondary *imeFakeDevice
}

func imeIsUser10(args []string) bool {
	for i, s := range args {
		if s == "--user" && i+1 < len(args) && args[i+1] == "10" {
			return true
		}
	}
	return false
}

func (a *imeUserRouter) Shell(ctx context.Context, serial string, args ...string) ([]byte, error) {
	if imeIsUser10(args) {
		return a.secondary.Shell(ctx, serial, args...)
	}
	return a.imeFakeDevice.Shell(ctx, serial, args...)
}

func TestIMERecoveryRecordsArePerUser(t *testing.T) {
	a := &imeUserRouter{newIMEFakeDevice(), newIMEFakeDevice()}
	gboard := "com.google.android.inputmethod.latin/com.android.inputmethod.latin.LatinIME"
	other := "com.example.kbd/.Kbd"
	a.secondary.enabled, a.secondary.def = []string{other}, other
	ctx, dir := context.Background(), t.TempDir()
	zero := NewIME(a, "same-device", 0, dir)
	ten := NewIME(a, "same-device", 10, dir)
	if err := zero.Activate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := ten.Activate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := ten.Restore(ctx); err != nil {
		t.Fatal(err)
	}
	if a.secondary.def != other || containsIME(a.secondary.enabled, IMEService) {
		t.Fatalf("Restore(user 10) left user 10 at default %q, enabled %v", a.secondary.def, a.secondary.enabled)
	}
	if !sameIME(a.def, IMEService) {
		t.Fatal("Restore(user 10) changed user 0's IME")
	}
	if err := zero.Restore(ctx); err != nil {
		t.Fatal(err)
	}
	if a.def != gboard || containsIME(a.enabled, IMEService) {
		t.Fatalf("Restore(user 0): default %q, enabled %v", a.def, a.enabled)
	}
}

// ---- finding 3: forward ownership survives cancellation and failed removal ----

// imeCleanupADB fails the next `failures` removals and honours a cancelled context, like a real adb call would.
type imeCleanupADB struct {
	*imeFakeDevice
	failures  int
	deadlines []time.Duration // time left on each removal's context (-1: none)
}

func (a *imeCleanupADB) RemoveForward(ctx context.Context, s, l string) error {
	left := time.Duration(-1)
	if d, ok := ctx.Deadline(); ok {
		left = time.Until(d)
	}
	a.deadlines = append(a.deadlines, left)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if a.failures > 0 {
		a.failures--
		return errors.New("temporary cleanup failure")
	}
	return a.imeFakeDevice.RemoveForward(ctx, s, l)
}

func TestIMECancelledConnectRemovesForward(t *testing.T) {
	a := &imeCleanupADB{imeFakeDevice: newIMEFakeDevice()}
	m := NewIME(a, "device", 0, t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.freePort = func() (int, error) { return 12345, nil }
	m.dial = func(context.Context, string) (net.Conn, error) { cancel(); return nil, ctx.Err() }
	tok := bytes.Repeat([]byte{42}, imeTokenBytes)
	if err := m.connectWith(ctx, tok, tok); err == nil {
		t.Fatal("expected the cancelled dial to fail")
	}
	if len(a.forwards) != 0 {
		t.Fatalf("cancelled connect left the owned forward %v", a.forwards)
	}
	if len(a.deadlines) == 0 || a.deadlines[0] <= 0 || a.deadlines[0] > 10*time.Second {
		t.Fatalf("cleanup context: time left %v, want a bound of its own up to 10 s", a.deadlines)
	}
	if err := m.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestIMECloseRetryKeepsOwnership(t *testing.T) {
	a := &imeCleanupADB{imeFakeDevice: newIMEFakeDevice(), failures: 1}
	m := NewIME(a, "device", 0, t.TempDir())
	m.local = "tcp:12345"
	a.forwards[m.local] = "localabstract:fahis_ime_v1_0"
	if err := m.Close(context.Background()); err == nil {
		t.Fatal("first Close hid the failed removal")
	}
	if m.local != "tcp:12345" || len(a.forwards) != 1 {
		t.Fatalf("ownership dropped before removal succeeded: local %q, forwards %v", m.local, a.forwards)
	}
	if err := m.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if m.local != "" || len(a.forwards) != 0 {
		t.Fatalf("after the retried Close: local %q, forwards %v", m.local, a.forwards)
	}
}

func TestIMEReconnectWaitsForOutstandingCleanup(t *testing.T) {
	a := &imeCleanupADB{imeFakeDevice: newIMEFakeDevice(), failures: 1}
	srv := &imeFakeServer{dev: a.imeFakeDevice, peerUID: 2000}
	m := NewIME(a, "device", 0, t.TempDir())
	port := 40000
	m.freePort = func() (int, error) { port++; return port, nil }
	m.dial = func(context.Context, string) (net.Conn, error) {
		c, s := net.Pipe()
		go srv.serve(s)
		return c, nil
	}
	t.Cleanup(func() { _ = m.Close(context.Background()) })
	m.local = "tcp:12345"
	a.forwards[m.local] = "localabstract:fahis_ime_v1_0"
	if err := m.Connect(context.Background()); err == nil {
		t.Fatal("Connect started while the old forward's removal was failing")
	}
	if len(a.forwards) != 1 || m.local != "tcp:12345" || srv.connCount() != 0 {
		t.Fatalf("Connect replaced an owned forward: local %q, forwards %v, conns %d", m.local, a.forwards, srv.connCount())
	}
	if err := m.Connect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.forwards["tcp:12345"]; ok || len(a.forwards) != 1 {
		t.Fatalf("forwards after reconnect = %v, want only the new one", a.forwards)
	}
}
