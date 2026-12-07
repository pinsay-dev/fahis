//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/distiller"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/android"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/snapshot"
	"github.com/pinsay-dev/fahis/internal/testsupport/avdguard"
)

const (
	nativeDemoPkg      = "dev.pinsay.fahis.demo.nativeapp"
	nativeDemoActivity = ".MainActivity"
	flutterDemoPkg     = "dev.pinsay.fahis.demo"
	flutterDemoAct     = ".MainActivity"

	arabicSample  = "مرحبا بالعالم ١٢٣ ـ أإآ \u200f"
	dummyPassword = "Dummy-Passw0rd"

	imeTokenURI = "content://dev.pinsay.fahis.ime.session/token"
	imeSocket   = "localabstract:fahis_ime_v1_0"
)

// countingDriver wraps a driver.Driver and counts Execute dispatches.
type countingDriver struct {
	inner driver.Driver
	execs atomic.Int64
}

func (c *countingDriver) Capabilities(ctx context.Context) (driver.Capabilities, error) {
	return c.inner.Capabilities(ctx)
}

func (c *countingDriver) Observe(ctx context.Context, opts driver.ObserveOptions) (driver.RawObservation, error) {
	return c.inner.Observe(ctx, opts)
}

func (c *countingDriver) Execute(ctx context.Context, a driver.ResolvedAction) (driver.ActionResult, error) {
	c.execs.Add(1)
	return c.inner.Execute(ctx, a)
}

func (c *countingDriver) Screenshot(ctx context.Context) (driver.Image, error) {
	return c.inner.Screenshot(ctx)
}

func (c *countingDriver) Close(ctx context.Context) error {
	return c.inner.Close(ctx)
}

type e2eHarness struct {
	serial      string
	adb         *android.ADB
	ime         *android.IME
	driver      *countingDriver
	sess        *session.Session
	policy      action.Policy // allows the demo package under test (foreground app policy, SPEC 9.2)
	fahisHome   string
	recoveryDir string
}

// acquireDeviceLease takes serial's device lease under home before any device setup, as a production session
// opener must (SPEC 4.1); it is released by t.Cleanup after every later cleanup (Session.Close, IME restore).
func acquireDeviceLease(t *testing.T, home, serial, sessionID string) *session.Lease {
	t.Helper()
	lease, err := session.LeaseStore{Dir: session.LeaseDir(home)}.Acquire(serial, sessionID)
	if err != nil {
		t.Fatalf("acquire device lease for %s: %v", serial, err)
	}
	t.Cleanup(func() {
		if err := lease.Release(); err != nil {
			t.Errorf("release device lease: %v", err)
		}
	})
	return lease
}

// requireSerial returns FAHIS_E2E_SERIAL after the shared AVD guard accepted it, using the same adb the test
// goes on to use.
func requireSerial(t *testing.T, adb *android.ADB) string {
	t.Helper()
	serial := strings.TrimSpace(os.Getenv("FAHIS_E2E_SERIAL"))
	if serial == "" {
		t.Skip("FAHIS_E2E_SERIAL not set")
	}
	avdguard.RequireSerial(t, adb.Path, serial)
	return serial
}

// imeAPK resolves the IME APK on the executing machine (FAHIS_E2E_ASSETS, else the source tree) and checks it
// exists. It runs before any adb command.
func imeAPK(t *testing.T) string {
	t.Helper()
	apk, err := IMEAPKPath(os.Getenv, func() (string, bool) {
		_, file, _, ok := runtime.Caller(0)
		return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..")), ok
	})
	if err != nil {
		t.Fatal(err)
	}
	return apk
}

// recoveryDir returns the IME recovery directory of a test: a fresh temporary one, or the one under fahisHome
// only when FAHIS_E2E_KEEP_HOME=1.
func recoveryDir(t *testing.T, fahisHome string) string {
	t.Helper()
	if os.Getenv("FAHIS_E2E_KEEP_HOME") == "1" {
		return filepath.Join(fahisHome, "ime-recovery")
	}
	return filepath.Join(t.TempDir(), "ime-recovery")
}

func setupADB(t *testing.T) (*android.ADB, string) {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir: %v", err)
	}
	adbPath, err := android.FindADB(os.Getenv, runtime.GOOS, home)
	if err != nil {
		t.Fatalf("FindADB: %v", err)
	}
	return android.NewADB(adbPath, nil), home
}

func uia2CacheDir(t *testing.T, home string) string {
	t.Helper()
	dir := filepath.Join(home, ".cache", "fahis-e2e")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", dir, err)
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return dir
	}
	return resolved
}

func openSession(t *testing.T, pkg, activity string, redactPolicy redact.Policy) *e2eHarness {
	t.Helper()
	imeAPK := imeAPK(t)
	adb, home := setupADB(t)
	serial := requireSerial(t, adb)

	fahisHome := os.Getenv("FAHIS_HOME")
	if strings.TrimSpace(fahisHome) == "" {
		fahisHome = t.TempDir()
		t.Setenv("FAHIS_HOME", fahisHome)
	}
	recoveryDir := recoveryDir(t, fahisHome)
	sessionID := "sess_e2e_" + t.Name()
	lease := acquireDeviceLease(t, fahisHome, serial, sessionID)

	lock, err := buildinfo.LoadLock(fahis.DriversLock)
	if err != nil {
		t.Fatalf("LoadLock: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	if err := android.RecoverIMEFor(ctx, adb, recoveryDir, serial); err != nil {
		t.Fatalf("RecoverIMEFor: %v", err)
	}

	ime := android.NewIME(adb, serial, 0, recoveryDir)
	if err := ime.Ensure(ctx, imeAPK); err != nil {
		t.Fatalf("IME.Ensure: %v", err)
	}
	if err := ime.Activate(ctx); err != nil {
		t.Fatalf("IME.Activate: %v", err)
	}
	if err := ime.Connect(ctx); err != nil {
		_ = ime.Restore(context.Background())
		t.Fatalf("IME.Connect: %v", err)
	}

	srv := &android.UIA2Server{
		ADB:      adb,
		Serial:   serial,
		Lock:     lock,
		CacheDir: uia2CacheDir(t, home),
	}
	notes, err := srv.EnsureInstalled(ctx)
	if err != nil {
		_ = ime.Restore(context.Background())
		t.Fatalf("UIA2Server.EnsureInstalled: %v", err)
	}
	for _, n := range notes {
		t.Logf("UIA2Server: %s", n)
	}
	uia2, stopUIA2, err := srv.Start(ctx)
	if err != nil {
		_ = ime.Restore(context.Background())
		t.Fatalf("UIA2Server.Start: %v", err)
	}

	rawDrv := android.New(android.Config{
		ADB:      adb,
		Serial:   serial,
		Platform: driver.Android,
		UIA2:     uia2,
		StopUIA2: stopUIA2,
		IME:      ime,
		AppID:    driver.AppID(pkg),
	})
	wrapped := &countingDriver{inner: rawDrv}
	sess, err := session.Open(sessionID, lease, wrapped, redactPolicy, 5*time.Minute)
	if err != nil {
		_ = wrapped.Close(context.Background())
		t.Fatalf("session.Open: %v", err)
	}

	t.Cleanup(func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer closeCancel()
		if err := sess.Close(closeCtx); err != nil {
			t.Errorf("session.Close: %v", err)
		}
	})

	if pkg != "" {
		if _, err := adb.Shell(ctx, serial, "am", "force-stop", pkg); err != nil {
			t.Fatalf("force-stop %s: %v", pkg, err)
		}
		if _, err := adb.Shell(ctx, serial, "am", "start", "-W", "-n", pkg+"/"+activity); err != nil {
			t.Fatalf("am start %s/%s: %v", pkg, activity, err)
		}
	}

	return &e2eHarness{
		serial:      serial,
		adb:         adb,
		ime:         ime,
		driver:      wrapped,
		sess:        sess,
		policy:      action.Policy{AllowedApps: []string{pkg}},
		fahisHome:   fahisHome,
		recoveryDir: recoveryDir,
	}
}

func waitForElement(t *testing.T, ctx context.Context, sess *session.Session, sel selector.Selector, timeout time.Duration) (*snapshot.Snapshot, distiller.Element) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var lastSnap *snapshot.Snapshot
	var lastErr error
	for {
		snap, err := sess.Observe(ctx)
		if err == nil {
			lastSnap = snap
			idx, rerr := selector.Resolve(sel, snap.Elements)
			if rerr == nil {
				return snap, snap.Elements[idx]
			}
			lastErr = rerr
		} else {
			lastErr = err
		}
		if time.Now().After(deadline) {
			t.Fatalf("element %+v not found within %s (last err: %v, elements: %d)", sel, timeout, lastErr, elementCount(lastSnap))
		}
		select {
		case <-ctx.Done():
			t.Fatalf("context done waiting for %+v: %v", sel, ctx.Err())
		case <-time.After(300 * time.Millisecond):
		}
	}
}

func elementCount(s *snapshot.Snapshot) int {
	if s == nil {
		return 0
	}
	return len(s.Elements)
}

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }

func displayText(el distiller.Element) string {
	if el.FullText != "" {
		return el.FullText
	}
	if el.Text != "" {
		return el.Text
	}
	if el.FullName != "" {
		return el.FullName
	}
	return el.Name
}

func TestPhase1ArabicRoundTripNative(t *testing.T) {
	h := openSession(t, nativeDemoPkg, nativeDemoActivity, redact.Policy{})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	userSel := selector.Selector{Atom: selector.Atom{ResourceID: nativeDemoPkg + ":id/user"}}
	echoSel := selector.Selector{Atom: selector.Atom{ResourceID: nativeDemoPkg + ":id/echo"}}

	waitForElement(t, ctx, h.sess, userSel, 15*time.Second)

	res, after, err := h.sess.Do(ctx, action.Action{
		Op:        action.OpFill,
		Target:    &action.Target{Selector: &userSel},
		Text:      strPtr(arabicSample),
		InputMode: action.InputModeAuto,
	}, h.policy)
	if err != nil {
		t.Fatalf("fill user failed: %v (result: %+v)", err, res)
	}
	if res.Verification != driver.VerificationVerified {
		t.Fatalf("fill verification = %q, want %q", res.Verification, driver.VerificationVerified)
	}

	idx, err := selector.Resolve(echoSel, after.Elements)
	if err != nil {
		_, el := waitForElement(t, ctx, h.sess, echoSel, 5*time.Second)
		got := displayText(el)
		if !arabic.Equal(arabic.Exact, got, arabicSample) {
			t.Fatalf("echo text = %q, want exact %q", got, arabicSample)
		}
		return
	}
	got := displayText(after.Elements[idx])
	if !arabic.Equal(arabic.Exact, got, arabicSample) {
		t.Fatalf("echo text = %q, want exact %q", got, arabicSample)
	}
}

func TestPhase1ArabicRoundTripFlutter(t *testing.T) {
	h := openSession(t, flutterDemoPkg, flutterDemoAct, redact.Policy{})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	navUnicode := selector.Selector{Atom: selector.Atom{
		Role: string(distiller.RoleButton),
		Name: &selector.TextMatch{Value: "النصوص والترميز"},
	}}
	waitForElement(t, ctx, h.sess, navUnicode, 20*time.Second)

	if _, _, err := h.sess.Do(ctx, action.Action{
		Op:     action.OpTap,
		Target: &action.Target{Selector: &navUnicode},
	}, h.policy); err != nil {
		t.Fatalf("tap nav-unicode: %v", err)
	}

	inputSel := selector.Selector{Atom: selector.Atom{
		ResourceID: "unicode-input",
		Role:       string(distiller.RoleInput),
	}}
	waitForElement(t, ctx, h.sess, inputSel, 15*time.Second)

	res, after, err := h.sess.Do(ctx, action.Action{
		Op:        action.OpFill,
		Target:    &action.Target{Selector: &inputSel},
		Text:      strPtr(arabicSample),
		InputMode: action.InputModeAuto,
	}, h.policy)
	if err != nil {
		t.Fatalf("fill unicode-input failed: %v (result: %+v)", err, res)
	}
	if res.Verification != driver.VerificationVerified {
		t.Fatalf("fill verification = %q, want %q", res.Verification, driver.VerificationVerified)
	}

	echoSel := selector.Selector{Atom: selector.Atom{ResourceID: "unicode-echo"}}
	var got string
	if idx, err := selector.Resolve(echoSel, after.Elements); err == nil {
		got = displayText(after.Elements[idx])
	} else {
		_, el := waitForElement(t, ctx, h.sess, echoSel, 10*time.Second)
		got = displayText(el)
	}
	if !arabic.Equal(arabic.Exact, got, arabicSample) {
		t.Fatalf("unicode-echo = %q, want exact %q", got, arabicSample)
	}
}

func TestPhase1ArabicRoundTripWebView(t *testing.T) {
	h := openSession(t, nativeDemoPkg, nativeDemoActivity, redact.Policy{})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	openWeb := selector.Selector{Atom: selector.Atom{ResourceID: nativeDemoPkg + ":id/open_web"}}
	waitForElement(t, ctx, h.sess, openWeb, 15*time.Second)

	if _, _, err := h.sess.Do(ctx, action.Action{
		Op:     action.OpTap,
		Target: &action.Target{Selector: &openWeb},
	}, h.policy); err != nil {
		t.Fatalf("tap open_web: %v", err)
	}

	webInput := selector.Selector{Atom: selector.Atom{ResourceID: "web_input"}}
	waitForElement(t, ctx, h.sess, webInput, 20*time.Second)

	res, after, err := h.sess.Do(ctx, action.Action{
		Op:        action.OpFill,
		Target:    &action.Target{Selector: &webInput},
		Text:      strPtr(arabicSample),
		InputMode: action.InputModeAuto,
	}, h.policy)
	if err != nil {
		t.Fatalf("fill web_input failed: %v (result: %+v)", err, res)
	}
	if res.Verification != driver.VerificationVerified {
		t.Fatalf("fill verification = %q, want %q", res.Verification, driver.VerificationVerified)
	}

	webEcho := selector.Selector{Atom: selector.Atom{ResourceID: "web_echo"}}
	var got string
	if idx, err := selector.Resolve(webEcho, after.Elements); err == nil {
		got = displayText(after.Elements[idx])
	} else {
		_, el := waitForElement(t, ctx, h.sess, webEcho, 5*time.Second)
		got = displayText(el)
	}
	if !arabic.Equal(arabic.Exact, got, arabicSample) {
		t.Fatalf("web_echo = %q, want exact %q", got, arabicSample)
	}
}

// imeRawAuthResponse mirrors the IME wire response frame for direct protocol tests.
type imeRawAuthResponse struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	CodePoints int    `json:"codePoints"`
}

func provisionIMEToken(t *testing.T, ctx context.Context, adb *android.ADB, serial string, token []byte) {
	t.Helper()
	out, err := adb.ShellStdin(ctx, serial, bytes.NewReader(token), "content", "write", "--uri", imeTokenURI)
	if err != nil {
		t.Fatalf("content write token: %v", err)
	}
	if len(bytes.TrimSpace(out)) != 0 {
		t.Fatalf("content write token returned unexpected output: %s", strings.TrimSpace(string(out)))
	}
}

func dialAndAuthIME(t *testing.T, ctx context.Context, adb *android.ADB, serial string, token []byte) (net.Conn, imeRawAuthResponse, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	local := "tcp:" + strconv.Itoa(port)
	if err := adb.Forward(ctx, serial, local, imeSocket); err != nil {
		t.Fatalf("adb.Forward: %v", err)
	}
	cleanup := func() {
		_ = adb.RemoveForward(context.Background(), serial, local)
	}

	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		cleanup()
		t.Fatalf("dial IME forward: %v", err)
	}
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))

	payload := []byte(fmt.Sprintf(`{"v":1,"token":%q}`, base64.StdEncoding.EncodeToString(token)))
	frame := make([]byte, 4+len(payload))
	binary.BigEndian.PutUint32(frame, uint32(len(payload)))
	copy(frame[4:], payload)
	if _, err := conn.Write(frame); err != nil {
		_ = conn.Close()
		cleanup()
		t.Fatalf("write IME auth frame: %v", err)
	}

	var hdr [4]byte
	if _, err := io.ReadFull(conn, hdr[:]); err != nil {
		_ = conn.Close()
		cleanup()
		t.Fatalf("read IME auth header: %v", err)
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n == 0 || n > 128<<10 {
		_ = conn.Close()
		cleanup()
		t.Fatalf("unexpected IME frame length: %d", n)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(conn, buf); err != nil {
		_ = conn.Close()
		cleanup()
		t.Fatalf("read IME auth body: %v", err)
	}
	var resp imeRawAuthResponse
	if err := json.Unmarshal(buf, &resp); err != nil {
		_ = conn.Close()
		cleanup()
		t.Fatalf("unmarshal IME auth response: %v (raw: %s)", err, string(buf))
	}
	return conn, resp, func() {
		_ = conn.Close()
		cleanup()
	}
}

func setupIMEOnly(t *testing.T) (context.Context, *android.ADB, string, *android.IME) {
	t.Helper()
	imeAPK := imeAPK(t)
	adb, _ := setupADB(t)
	serial := requireSerial(t, adb)
	leaseHome := os.Getenv("FAHIS_HOME")
	if strings.TrimSpace(leaseHome) == "" {
		leaseHome = t.TempDir()
	}
	recoveryDir := recoveryDir(t, leaseHome)
	acquireDeviceLease(t, leaseHome, serial, "sess_e2e_ime_"+t.Name())

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)

	if err := android.RecoverIMEFor(ctx, adb, recoveryDir, serial); err != nil {
		t.Fatalf("RecoverIMEFor: %v", err)
	}
	ime := android.NewIME(adb, serial, 0, recoveryDir)
	if err := ime.Ensure(ctx, imeAPK); err != nil {
		t.Fatalf("IME.Ensure: %v", err)
	}
	if err := ime.Activate(ctx); err != nil {
		t.Fatalf("IME.Activate: %v", err)
	}
	t.Cleanup(func() {
		if err := ime.Restore(context.Background()); err != nil {
			t.Errorf("IME.Restore: %v", err)
		}
	})
	return ctx, adb, serial, ime
}

func TestPhase1IMERejectsWrongToken(t *testing.T) {
	ctx, adb, serial, ime := setupIMEOnly(t)
	// Connect once so the IME service is bound and listening.
	if err := ime.Connect(ctx); err != nil {
		t.Fatalf("IME.Connect: %v", err)
	}

	right := make([]byte, 32)
	wrong := make([]byte, 32)
	if _, err := rand.Read(right); err != nil {
		t.Fatal(err)
	}
	if _, err := rand.Read(wrong); err != nil {
		t.Fatal(err)
	}

	provisionIMEToken(t, ctx, adb, serial, right)
	_, resp, cleanup := dialAndAuthIME(t, ctx, adb, serial, wrong)
	defer cleanup()

	if resp.Status != "error" || resp.ID != "" {
		t.Fatalf("wrong token auth response = %+v, want status=error id=\"\"", resp)
	}
}

func TestPhase1IMERejectsReplayedOldToken(t *testing.T) {
	ctx, adb, serial, ime := setupIMEOnly(t)
	if err := ime.Connect(ctx); err != nil {
		t.Fatalf("IME.Connect: %v", err)
	}

	// 1. Token rotation closes the existing authenticated channel on ime.
	tok1 := make([]byte, 32)
	if _, err := rand.Read(tok1); err != nil {
		t.Fatal(err)
	}
	provisionIMEToken(t, ctx, adb, serial, tok1)

	if _, err := ime.Commit(ctx, "rot-1", "SHOULD-NOT-APPEAR", true); err == nil {
		t.Fatal("Commit on old channel succeeded after token rotation; expected failure")
	}

	// 2. Authenticate once with tok1 -> ok; replaying tok1 must fail.
	_, resp1, cleanup1 := dialAndAuthIME(t, ctx, adb, serial, tok1)
	defer cleanup1()
	if resp1.Status != "ok" {
		t.Fatalf("first auth with tok1 = %+v, want status=ok", resp1)
	}

	_, replayResp, cleanup2 := dialAndAuthIME(t, ctx, adb, serial, tok1)
	defer cleanup2()
	if replayResp.Status != "error" {
		t.Fatalf("replayed tok1 auth = %+v, want status=error", replayResp)
	}

	// 3. Provision a fresh tok2 (rotation) and ensure old tok1 is still rejected.
	tok2 := make([]byte, 32)
	if _, err := rand.Read(tok2); err != nil {
		t.Fatal(err)
	}
	provisionIMEToken(t, ctx, adb, serial, tok2)

	_, oldAfterRot, cleanup3 := dialAndAuthIME(t, ctx, adb, serial, tok1)
	defer cleanup3()
	if oldAfterRot.Status != "error" {
		t.Fatalf("old token after rotation = %+v, want status=error", oldAfterRot)
	}
}

func TestPhase1UnsafeReplacementFails(t *testing.T) {
	h := openSession(t, nativeDemoPkg, ".UnsafeInputActivity", redact.Policy{})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	unsafeSel := selector.Selector{Atom: selector.Atom{ResourceID: nativeDemoPkg + ":id/unsafe_input"}}
	waitForElement(t, ctx, h.sess, unsafeSel, 15*time.Second)

	if _, _, err := h.sess.Do(ctx, action.Action{
		Op:     action.OpTap,
		Target: &action.Target{Selector: &unsafeSel},
	}, h.policy); err != nil {
		t.Fatalf("tap unsafe_input: %v", err)
	}

	_, _, err := h.sess.Do(ctx, action.Action{
		Op:        action.OpFill,
		Target:    &action.Target{Selector: &unsafeSel},
		Text:      strPtr("should-not-land"),
		Replace:   boolPtr(true),
		InputMode: action.InputModeIME,
	}, h.policy)
	if errcode.CodeOf(err) != errcode.InputVerificationUnavailable {
		t.Fatalf("unsafe replace err = %v (code %s), want %s", err, errcode.CodeOf(err), errcode.InputVerificationUnavailable)
	}

	const wantText = "keep-initial-value"
	deadline := time.Now().Add(3 * time.Second)
	var lastText string
	var lastErr error
	for {
		snap, obsErr := h.sess.Observe(ctx)
		if obsErr == nil {
			idx, rerr := selector.Resolve(unsafeSel, snap.Elements)
			if rerr == nil {
				lastText = displayText(snap.Elements[idx])
				if arabic.Equal(arabic.Exact, lastText, wantText) {
					return
				}
				lastErr = fmt.Errorf("got %q, want %q", lastText, wantText)
			} else {
				lastErr = rerr
			}
		} else {
			lastErr = obsErr
		}
		if time.Now().After(deadline) {
			t.Fatalf("unsafe_input text after failed replace = %q (last err: %v), want exact %q", lastText, lastErr, wantText)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("context done polling unsafe_input: %v", ctx.Err())
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func TestPhase1DriftIsStale(t *testing.T) {
	h := openSession(t, nativeDemoPkg, nativeDemoActivity, redact.Policy{})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	langToggle := selector.Selector{Atom: selector.Atom{ResourceID: nativeDemoPkg + ":id/lang_toggle"}}
	loginBtn := selector.Selector{Atom: selector.Atom{ResourceID: nativeDemoPkg + ":id/login"}}

	snap, _ := waitForElement(t, ctx, h.sess, langToggle, 15*time.Second)
	loginIdx, err := selector.Resolve(loginBtn, snap.Elements)
	if err != nil {
		t.Fatalf("resolve login button: %v", err)
	}
	staleRef := snap.Elements[loginIdx].Ref

	// Mutate via selector: tap lang_toggle.
	if _, _, err := h.sess.Do(ctx, action.Action{
		Op:     action.OpTap,
		Target: &action.Target{Selector: &langToggle},
	}, h.policy); err != nil {
		t.Fatalf("tap lang_toggle: %v", err)
	}

	execBefore := h.driver.execs.Load()
	_, _, err = h.sess.Do(ctx, action.Action{
		Op:     action.OpTap,
		Target: &action.Target{Ref: staleRef},
	}, h.policy)
	if errcode.CodeOf(err) != errcode.StaleReference {
		t.Fatalf("act on stale ref err = %v (code %s), want %s", err, errcode.CodeOf(err), errcode.StaleReference)
	}
	if execAfter := h.driver.execs.Load(); execAfter != execBefore {
		t.Fatalf("driver.Execute was called %d times for stale ref, want 0", execAfter-execBefore)
	}
}

func TestPhase1(t *testing.T) {
	t.Run("DriftWithoutMutation", func(t *testing.T) {
		h := openSession(t, nativeDemoPkg, nativeDemoActivity, redact.Policy{})
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()

		langToggle := selector.Selector{Atom: selector.Atom{ResourceID: nativeDemoPkg + ":id/lang_toggle"}}
		delayStart := selector.Selector{Atom: selector.Atom{ResourceID: nativeDemoPkg + ":id/delay_start"}}
		delayed := selector.Selector{Atom: selector.Atom{ResourceID: nativeDemoPkg + ":id/delayed"}}

		waitForElement(t, ctx, h.sess, delayStart, 15*time.Second)

		// The demo starts in Arabic; either language's words count.
		isWaiting := func(s string) bool { return s == "Waiting" || s == "انتظار" }
		isReady := func(s string) bool { return s == "Ready" || s == "جاهز" }

		// The tap is itself a Fahis action: it invalidates every earlier ref and (re)starts the app's own 2 s timer.
		// The capture after it must land inside that timer. On a loaded host the tap's own post-action observation
		// and this capture can take longer, so when the label already reads Ready, tap again (the demo restarts its
		// timer) and capture again: three tries in all.
		var snap *snapshot.Snapshot
		var delayedIdx int
		var err error
		for try := 1; ; try++ {
			if _, _, err := h.sess.Do(ctx, action.Action{
				Op:     action.OpTap,
				Target: &action.Target{Selector: &delayStart},
			}, h.policy); err != nil {
				t.Fatalf("tap delay_start: %v", err)
			}
			// Fresh capture taken after the mutation; its refs are valid until the screen changes by itself.
			snap, err = h.sess.Observe(ctx)
			if err != nil {
				t.Fatalf("observe after delay_start: %v", err)
			}
			// The label always has text while the app's timer runs (the demo shows "Waiting"), so it is always in
			// the capture and its own text changes: no assumption about how the platform lays out an empty TextView.
			var derr, lerr error
			delayedIdx, derr = selector.Resolve(delayed, snap.Elements)
			_, lerr = selector.Resolve(langToggle, snap.Elements)
			if derr != nil || lerr != nil {
				t.Fatalf("resolve delayed/lang_toggle: %v / %v", derr, lerr)
			}
			e := snap.Elements[delayedIdx]
			if isWaiting(e.Text) || isWaiting(e.Name) {
				break
			}
			if try < 3 && (isReady(e.Text) || isReady(e.Name)) {
				t.Logf("capture after delay_start (try %d) already reads Ready: slow host, tapping again", try)
				continue
			}
			t.Fatalf("delayed label after delay_start (try %d): text %q, name %q, want Waiting or انتظار", try, e.Text, e.Name)
		}
		moved := snap.Elements[delayedIdx].Ref
		t.Logf("capture 2: delayed ref=%s", moved)

		// Wait for the app's own change by observing it. Observing does not mutate and does not invalidate earlier
		// refs. At most 24 observations stay below snapshot.Retained (32), so the capture above is never evicted.
		ready := false
		for i := 0; i < 24 && !ready; i++ {
			if i > 0 {
				time.Sleep(500 * time.Millisecond) // poll interval, not an assumption about the timer
			}
			cur, err := h.sess.Observe(ctx)
			if err != nil {
				t.Fatalf("observe while waiting for the delayed label: %v", err)
			}
			if ci, err := selector.Resolve(delayed, cur.Elements); err == nil {
				ready = isReady(cur.Elements[ci].Text) || isReady(cur.Elements[ci].Name)
			}
		}
		if !ready {
			t.Fatalf("the delayed label never read Ready or جاهز within 24 observations")
		}

		execBefore := h.driver.execs.Load()
		_, _, err = h.sess.Do(ctx, action.Action{
			Op:     action.OpTap,
			Target: &action.Target{Ref: moved},
		}, h.policy)
		if errcode.CodeOf(err) != errcode.StaleReference {
			t.Fatalf("act on drifted ref err = %v (code %s), want %s", err, errcode.CodeOf(err), errcode.StaleReference)
		}
		if !strings.Contains(err.Error(), "element drifted") {
			t.Fatalf("stale error is not a drift error (eviction or invalidation?): %v", err)
		}
		if execAfter := h.driver.execs.Load(); execAfter != execBefore {
			t.Fatalf("driver.Execute was called %d times for a drifted ref, want 0", execAfter-execBefore)
		}

		// Positive control: an element that did not change, from a fresh capture, is actionable with one dispatch.
		fresh, err := h.sess.Observe(ctx)
		if err != nil {
			t.Fatalf("observe for control: %v", err)
		}
		idx, err := selector.Resolve(langToggle, fresh.Elements)
		if err != nil {
			t.Fatalf("resolve lang_toggle: %v", err)
		}
		execBefore = h.driver.execs.Load()
		if _, _, err := h.sess.Do(ctx, action.Action{
			Op:     action.OpTap,
			Target: &action.Target{Ref: fresh.Elements[idx].Ref},
		}, h.policy); err != nil {
			t.Fatalf("tap unchanged ref: %v", err)
		}
		if execAfter := h.driver.execs.Load(); execAfter-execBefore != 1 {
			t.Fatalf("driver.Execute was called %d times for the unchanged ref, want exactly 1", execAfter-execBefore)
		}
	})
}

func TestPhase1AmbiguityNoDispatch(t *testing.T) {
	h := openSession(t, nativeDemoPkg, nativeDemoActivity, redact.Policy{})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	openList := selector.Selector{Atom: selector.Atom{ResourceID: nativeDemoPkg + ":id/open_list"}}
	waitForElement(t, ctx, h.sess, openList, 15*time.Second)

	if _, _, err := h.sess.Do(ctx, action.Action{
		Op:     action.OpTap,
		Target: &action.Target{Selector: &openList},
	}, h.policy); err != nil {
		t.Fatalf("tap open_list: %v", err)
	}

	itemsSel := selector.Selector{Atom: selector.Atom{ResourceID: nativeDemoPkg + ":id/items"}}
	waitForElement(t, ctx, h.sess, itemsSel, 15*time.Second)

	ambiguousSel := selector.Selector{Atom: selector.Atom{Role: string(distiller.RoleListItem)}}
	execBefore := h.driver.execs.Load()
	_, _, err := h.sess.Do(ctx, action.Action{
		Op:     action.OpTap,
		Target: &action.Target{Selector: &ambiguousSel},
	}, h.policy)
	if errcode.CodeOf(err) != errcode.AmbiguousSelector {
		t.Fatalf("ambiguous selector err = %v (code %s), want %s", err, errcode.CodeOf(err), errcode.AmbiguousSelector)
	}
	if execAfter := h.driver.execs.Load(); execAfter != execBefore {
		t.Fatalf("driver.Execute was called %d times for ambiguous selector, want 0", execAfter-execBefore)
	}
}

func TestPhase1SensitiveAbsent(t *testing.T) {
	fahisHome := t.TempDir()
	t.Setenv("FAHIS_HOME", fahisHome)

	h := openSession(t, nativeDemoPkg, nativeDemoActivity, redact.Policy{})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	pwSel := selector.Selector{Atom: selector.Atom{ResourceID: nativeDemoPkg + ":id/password"}}
	waitForElement(t, ctx, h.sess, pwSel, 15*time.Second)

	var stderrLog bytes.Buffer
	res, after, err := h.sess.Do(ctx, action.Action{
		Op:        action.OpFill,
		Target:    &action.Target{Selector: &pwSel},
		Text:      strPtr(dummyPassword),
		InputMode: action.InputModeAuto,
	}, h.policy)
	if err != nil {
		fmt.Fprintf(&stderrLog, "fill error: %v\n", err)
		t.Fatalf("fill password: %v", err)
	}
	fmt.Fprintf(&stderrLog, "fill result: outcome=%s verification=%s inputMode=%s\n",
		res.Outcome, res.Verification, res.InputMode)

	outDir := t.TempDir()
	snapBytes, err := json.MarshalIndent(after, "", "  ")
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "snapshot.json"), snapBytes, 0o600); err != nil {
		t.Fatalf("write snapshot.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "stderr.log"), stderrLog.Bytes(), 0o600); err != nil {
		t.Fatalf("write stderr.log: %v", err)
	}

	for _, dir := range []string{outDir, fahisHome} {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				if errors.Is(walkErr, os.ErrNotExist) {
					return nil
				}
				return walkErr
			}
			if d.IsDir() {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if bytes.Contains(data, []byte(dummyPassword)) {
				t.Errorf("secret %q leaked into %s", dummyPassword, path)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
	}
}

// TestPhase1SecretEnvRedacted (T24b, review finding 3): a secretEnv value filled into the native demo's readable
// user field (which the app echoes into a label) never reaches output: not the action result, not the post-action
// snapshot, not a later snapshot, and nothing written under FAHIS_HOME. Android does not mask this field, so only
// session redaction can hide the value; the echo label showing [REDACTED] proves the value landed and was redacted.
func TestPhase1SecretEnvRedacted(t *testing.T) {
	const (
		secretEnv   = "FAHIS_E2E_T24B_SECRET"
		secretValue = "Fahis-T24b-Sx9kq"
	)
	t.Setenv(secretEnv, secretValue)
	fahisHome := t.TempDir()
	t.Setenv("FAHIS_HOME", fahisHome)

	h := openSession(t, nativeDemoPkg, nativeDemoActivity, redact.Policy{})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	userSel := selector.Selector{Atom: selector.Atom{ResourceID: nativeDemoPkg + ":id/user"}}
	echoSel := selector.Selector{Atom: selector.Atom{ResourceID: nativeDemoPkg + ":id/echo"}}
	waitForElement(t, ctx, h.sess, userSel, 15*time.Second)

	policy := h.policy
	policy.AllowedSecretEnv = []string{secretEnv}
	res, after, err := h.sess.Do(ctx, action.Action{
		Op:        action.OpFill,
		Target:    &action.Target{Selector: &userSel},
		SecretEnv: secretEnv,
		InputMode: action.InputModeAuto,
	}, policy)
	if err != nil {
		t.Fatalf("secretEnv fill: %v (result: %+v)", err, res)
	}
	if eff := h.sess.RedactPolicy(); len(eff.SecretValues) != 1 {
		t.Fatalf("RedactPolicy lists %d secret values, want 1", len(eff.SecretValues))
	}

	// The app echoes the value; the session shows the echo redacted.
	_, echo := waitForElement(t, ctx, h.sess, echoSel, 10*time.Second)
	if got := displayText(echo); !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("echo label = %q, want the echoed secret shown as [REDACTED]", got)
	}
	later, err := h.sess.Observe(ctx)
	if err != nil {
		t.Fatalf("observe after fill: %v", err)
	}

	outDir := t.TempDir()
	outputs := map[string]any{
		"result.json":         res,
		"snapshot-after.json": after,
		"snapshot-later.json": later,
	}
	for name, v := range outputs {
		data, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			t.Fatalf("marshal %s: %v", name, err)
		}
		if err := os.WriteFile(filepath.Join(outDir, name), data, 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	for _, dir := range []string{outDir, fahisHome} {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				if errors.Is(walkErr, os.ErrNotExist) {
					return nil
				}
				return walkErr
			}
			if d.IsDir() {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if bytes.Contains(data, []byte(secretValue)) {
				t.Errorf("secretEnv value leaked into %s", path)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
	}
}
