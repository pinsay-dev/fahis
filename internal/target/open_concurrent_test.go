package target

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver/android"
)

const (
	devSerial  = "emulator-5580"
	prevIME    = "com.google.latin/.Svc"
	devSrvPath = "/data/app/server/base.apk"
	devTstPath = "/data/app/test/base.apk"
)

// devRunner is a fake device for whole-Open tests: it answers every adb call the IME and UIA2 setup makes, runs
// a loopback UIA2 HTTP server and a loopback IME peer behind the forwards it hands out, and records every call
// (without the "-s serial " prefix) in order. It is safe for concurrent calls.
type devRunner struct {
	t       *testing.T
	lock    buildinfo.Lock
	uiaPort int
	// hook sees each call first; handled=true makes its answer the call's answer.
	hook func(cmd string) (handled bool, out []byte, err error)

	mu     sync.Mutex
	calls  []string
	fwds   []string
	imeSet bool

	sessionsDeleted atomic.Int32
}

func newDevRunner(t *testing.T, lock buildinfo.Lock) *devRunner {
	t.Helper()
	r := &devRunner{t: t, lock: lock}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch {
		case req.Method == http.MethodDelete:
			r.sessionsDeleted.Add(1)
			_, _ = io.WriteString(w, `{"value":null}`)
		case req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/session"):
			_, _ = io.WriteString(w, `{"value":{"sessionId":"sid1","capabilities":{}}}`)
		default:
			_, _ = io.WriteString(w, `{"value":{"ready":true}}`)
		}
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	r.uiaPort, _ = strconv.Atoi(u.Port())
	return r
}

func (r *devRunner) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.calls)
}

func (r *devRunner) index(sub string) int {
	for i, c := range r.snapshot() {
		if strings.Contains(c, sub) {
			return i
		}
	}
	return -1
}

func (r *devRunner) Run(_ context.Context, _ string, args []string, _ io.Reader) ([]byte, []byte, error) {
	cmd := strings.TrimPrefix(strings.Join(args, " "), "-s "+devSerial+" ")
	r.mu.Lock()
	r.calls = append(r.calls, cmd)
	r.mu.Unlock()
	if r.hook != nil {
		if handled, out, err := r.hook(cmd); handled {
			return out, nil, err
		}
	}
	ok := func(s string) ([]byte, []byte, error) { return []byte(s), nil, nil }
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case cmd == "devices -l":
		return ok("List of devices attached\n" + devSerial + "\tdevice\n")
	case cmd == "shell getprop ro.build.characteristics":
		return ok("nosdcard\n")
	case cmd == "forward --list":
		return ok(strings.Join(r.fwds, "\n"))
	case strings.HasPrefix(cmd, "forward --no-rebind tcp:0 "):
		r.fwds = append(r.fwds, devSerial+" tcp:"+strconv.Itoa(r.uiaPort)+" "+strings.TrimPrefix(cmd, "forward --no-rebind tcp:0 "))
		return ok(strconv.Itoa(r.uiaPort) + "\n")
	case strings.HasPrefix(cmd, "forward --remove "):
		local := strings.TrimPrefix(cmd, "forward --remove ")
		r.fwds = slices.DeleteFunc(r.fwds, func(l string) bool { return strings.Contains(l, " "+local+" ") })
		return ok("")
	case strings.HasPrefix(cmd, "forward --no-rebind tcp:"):
		f := strings.Fields(cmd)
		r.fwds = append(r.fwds, devSerial+" "+f[2]+" "+f[3])
		r.startIMEPeer(strings.TrimPrefix(f[2], "tcp:"))
		return ok("")
	case strings.HasPrefix(cmd, "shell sh -c "), strings.HasPrefix(cmd, "shell am force-stop "),
		strings.HasPrefix(cmd, "shell content write "), strings.HasPrefix(cmd, "install -r "),
		strings.HasPrefix(cmd, "shell ime enable "), strings.HasPrefix(cmd, "shell ime disable "):
		return ok("")
	case cmd == "shell pm path "+android.UIA2ServerPackage:
		return ok("package:" + devSrvPath + "\n")
	case cmd == "shell pm path "+android.UIA2TestPackage:
		return ok("package:" + devTstPath + "\n")
	case cmd == "shell sha256sum "+devSrvPath:
		c, _ := r.lock.Component("appium-uiautomator2-server")
		return ok(c.SHA256 + "  " + devSrvPath + "\n")
	case cmd == "shell sha256sum "+devTstPath:
		c, _ := r.lock.Component("appium-uiautomator2-server-test")
		return ok(c.SHA256 + "  " + devTstPath + "\n")
	case cmd == "shell ime list -s -a":
		return ok(android.IMEService + "\n")
	case cmd == "shell ime list -s":
		return ok(prevIME + "\n")
	case cmd == "shell settings get secure default_input_method":
		if r.imeSet {
			return ok(android.IMEService + "\n")
		}
		return ok(prevIME + "\n")
	case strings.HasPrefix(cmd, "shell ime set "):
		r.imeSet = strings.HasSuffix(cmd, android.IMEService)
		return ok("")
	}
	return nil, []byte("not found"), errors.New("exit status 1")
}

// startIMEPeer listens where the IME forward points and accepts the authentication frame.
func (r *devRunner) startIMEPeer(port string) {
	ln, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		r.t.Errorf("IME peer: %v", err)
		return
	}
	r.t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				var hdr [4]byte
				if _, err := io.ReadFull(conn, hdr[:]); err != nil {
					return
				}
				if _, err := io.CopyN(io.Discard, conn, int64(binary.BigEndian.Uint32(hdr[:]))); err != nil {
					return
				}
				resp := []byte(`{"id":"","status":"ok","codePoints":0}`)
				out := binary.BigEndian.AppendUint32(nil, uint32(len(resp)))
				_, _ = conn.Write(append(out, resp...))
				_, _ = io.Copy(io.Discard, conn)
			}()
		}
	}()
}

// fakeAdbBin is an "adb" whose "shell am instrument" stays alive until it is killed.
func fakeAdbBin(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stub adb is a POSIX shell script; this test runs on macOS and Linux")
	}
	p := filepath.Join(t.TempDir(), "adb")
	if err := os.WriteFile(p, []byte("#!/bin/sh\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func devOpener(t *testing.T, r *devRunner) (Android, Options) {
	t.Helper()
	o := opts(t, cfg(map[string]config.Target{"a": androidTarget()}, demoApp))
	r.lock = o.Lock
	apk := filepath.Join(t.TempDir(), "fahis-ime.apk")
	if err := os.WriteFile(apk, []byte("apk"), 0o600); err != nil {
		t.Fatal(err)
	}
	o.IMEAPK = apk
	bin := fakeAdbBin(t)
	return Android{NewADB: func(string) (*android.ADB, error) { return android.NewADB(bin, r), nil }}, o
}

func devRunnerFor(t *testing.T) *devRunner {
	t.Helper()
	return newDevRunner(t, buildinfo.Lock{}) // devOpener sets the lock of the Options it builds
}

func requireOrder(t *testing.T, r *devRunner, group string, subs ...string) {
	t.Helper()
	prev := -1
	for _, s := range subs {
		i := r.index(s)
		if i < 0 {
			t.Fatalf("%s: call %q missing: %q", group, s, r.snapshot())
		}
		if i < prev {
			t.Fatalf("%s: call %q ran out of order: %q", group, s, r.snapshot())
		}
		prev = i
	}
}

// The IME's "ime list" and UIA2's "pm path" each wait for the other to have started: they only finish when the
// two setups run side by side.
func TestOpenIMEAndUIA2RunConcurrently(t *testing.T) {
	r := devRunnerFor(t)
	imeStarted, uiaStarted := make(chan struct{}), make(chan struct{})
	var imeOnce, uiaOnce sync.Once
	meet := func(mine chan struct{}, once *sync.Once, theirs chan struct{}) {
		once.Do(func() {
			close(mine)
			select {
			case <-theirs:
			case <-time.After(2 * time.Second):
				t.Error("the other setup never started: IME and UIA2 do not run concurrently")
			}
		})
	}
	r.hook = func(cmd string) (bool, []byte, error) {
		switch cmd {
		case "shell ime list -s -a":
			meet(imeStarted, &imeOnce, uiaStarted)
		case "shell pm path " + android.UIA2ServerPackage:
			meet(uiaStarted, &uiaOnce, imeStarted)
		}
		return false, nil, nil
	}
	a, o := devOpener(t, r)
	opened, err := a.Open(context.Background(), o)
	if err != nil {
		t.Fatalf("Open: %v\ncalls: %q", err, r.snapshot())
	}
	defer func() { _ = opened.Session.Close(context.Background()) }()
	if len(opened.Warnings) != 0 {
		t.Fatalf("warnings: %q", opened.Warnings)
	}
	// Order inside each group, not between them.
	requireOrder(t, r, "IME", "shell pm path "+android.IMEPackage, "install -r ", "shell ime list -s -a", "shell ime enable ", "shell ime set ", "shell content write ")
	requireOrder(t, r, "UIA2", "shell pm path "+android.UIA2ServerPackage, "shell pm path "+android.UIA2TestPackage, "shell am force-stop "+android.UIA2ServerPackage, "forward --no-rebind tcp:0 ")
}

// UIA2 cannot start: the IME the other setup changed is put back, and Open returns the UIA2 error.
func TestOpenUIA2FailureRestoresIME(t *testing.T) {
	r := devRunnerFor(t)
	boom := errors.New("uia2 boom")
	r.hook = func(cmd string) (bool, []byte, error) {
		if cmd == "shell am force-stop "+android.UIA2ServerPackage {
			return true, nil, boom
		}
		return false, nil, nil
	}
	a, o := devOpener(t, r)
	_, err := a.Open(context.Background(), o)
	if err == nil || !strings.Contains(err.Error(), "uia2 boom") {
		t.Fatalf("Open error %v, want the UIA2 error", err)
	}
	calls := r.snapshot()
	set := slices.Index(calls, "shell ime set "+android.IMEService)
	restore := slices.Index(calls, "shell ime set "+prevIME)
	if set < 0 || restore < set || !slices.Contains(calls, "shell ime disable "+android.IMEService) {
		t.Fatalf("the IME was not put back: %q", calls)
	}
	if _, serr := os.Stat(filepath.Join(o.Home, "ime-recovery", devSerial+"-u0.json")); !os.IsNotExist(serr) {
		t.Fatalf("recovery record left behind: %v", serr)
	}
}

// The IME recovery fails after UIA2 started: UIA2 is stopped again (session deleted, forward removed) and Open
// returns the IME error.
func TestOpenIMERecoveryErrorStopsUIA2(t *testing.T) {
	r := devRunnerFor(t)
	a, o := devOpener(t, r)
	dir := filepath.Join(o.Home, "ime-recovery")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, devSerial+"-u0.json"), []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := a.Open(context.Background(), o)
	if err == nil || strings.Contains(err.Error(), "uia2") {
		t.Fatalf("Open error %v, want the IME recovery error", err)
	}
	if r.sessionsDeleted.Load() != 1 {
		t.Fatalf("UIA2 session not deleted: calls %q", r.snapshot())
	}
	if r.index("forward --remove tcp:"+strconv.Itoa(r.uiaPort)) < 0 {
		t.Fatalf("UIA2 forward not removed: %q", r.snapshot())
	}
	if r.index("shell ime enable ") >= 0 || r.index("install -r ") >= 0 {
		t.Fatalf("IME setup ran after a failed recovery: %q", r.snapshot())
	}
}
