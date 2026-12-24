package tizen

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func TestCheckLauncher(t *testing.T) {
	cases := []struct {
		path, goos string
		code       errcode.Code
	}{
		{`C:\tizen-studio\tools\sdb.exe`, "windows", ""},
		{`C:\tizen-studio\tools\SDB.EXE`, "windows", ""},
		{`C:\tizen-studio\tools\sdb.bat`, "windows", errcode.UnsupportedCapability},
		{`C:\tizen-studio\tools\sdb`, "windows", errcode.UnsupportedCapability},
		{`C:\tizen-studio\tools\ide\bin\tizen.bat`, "windows", errcode.UnsupportedCapability},
		{`C:\tizen-studio\tools\ide\bin\tizen.CMD`, "windows", errcode.UnsupportedCapability},
		{`C:\tizen-studio\tools\ide\bin\tizen.exe`, "windows", ""},
		{`C:\x\tizen.ps1`, "windows", errcode.UnsupportedCapability},
		{`tizen`, "windows", errcode.UnsupportedCapability},
		{`C:\x y\tizen.exe`, "windows", ""},
		{`sdb.exe`, "windows", ""},
		{"/opt/tizen/sdb", "linux", ""},
		{"/opt/tizen/tizen.bat", "darwin", ""},
	}
	for _, tc := range cases {
		if err := checkLauncher(tc.path, tc.goos); errcode.CodeOf(err) != tc.code {
			t.Errorf("%s on %s: %v", tc.path, tc.goos, err)
		}
	}
	if err := checkLauncher(`C:\x\tizen.bat`, "windows"); err == nil || !strings.Contains(err.Error(), "tizen batch launcher is not qualified on Windows") {
		t.Errorf("message: %v", err)
	}
}

func TestToolRefusesBatchLauncherBeforeRunning(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("launcher policy is applied for the host OS")
	}
	r := &fakeRunner{}
	c := CLI{Run: r, LookPath: func(string) (string, error) { return `C:\t\tizen.bat`, nil }}
	_, _, err := c.tool(context.Background(), "tizen", "version")
	wantCode(t, err, errcode.UnsupportedCapability)
	if len(r.got()) != 0 {
		t.Fatalf("ran: %v", r.got())
	}
}

// TestHelperProcess is the child of the ExecRunner tests: it writes forever and never exits by itself.
func TestHelperProcess(t *testing.T) {
	mode := os.Getenv("FAHIS_TIZEN_HELPER")
	if mode == "" {
		return
	}
	_ = os.WriteFile(os.Getenv("FAHIS_TIZEN_PID"), []byte(strconv.Itoa(os.Getpid())), 0o600)
	w := os.Stdout
	if mode == "stderr" {
		w = os.Stderr
	}
	chunk := bytes.Repeat([]byte("x"), 64<<10)
	for {
		if _, err := w.Write(chunk); err != nil {
			time.Sleep(time.Hour)
		}
	}
}

// childLimit is how long a test waits for a child process before it calls it a hang. macOS can take over 10 s to
// start one (seen just after the Mac woke from sleep), so no shorter limit may include a start.
const childLimit = 2 * time.Minute

func TestExecRunnerKillsOnOutputOverflow(t *testing.T) {
	for _, mode := range []string{"stdout", "stderr"} {
		t.Run(mode, func(t *testing.T) {
			pidFile := filepath.Join(t.TempDir(), "pid")
			t.Setenv("FAHIS_TIZEN_HELPER", mode)
			t.Setenv("FAHIS_TIZEN_PID", pidFile)
			// Without the kill the child never exits, so only this limit would end it.
			ctx, cancel := context.WithTimeout(context.Background(), childLimit)
			defer cancel()
			out, errOut, err := ExecRunner{}.Run(ctx, os.Args[0], []string{"-test.run=^TestHelperProcess$"}, nil)
			if ctx.Err() != nil {
				t.Fatalf("the child was not killed on overflow within %v", childLimit)
			}
			wantCode(t, err, errcode.ResourceLimit)
			if len(out) > outputCap || len(errOut) > outputCap {
				t.Fatalf("returned %d/%d bytes", len(out), len(errOut))
			}
			if runtime.GOOS == "windows" {
				return
			}
			b, err := os.ReadFile(pidFile)
			if err != nil {
				t.Fatal(err)
			}
			pid, _ := strconv.Atoi(string(b))
			p, _ := os.FindProcess(pid)
			if p.Signal(syscall.Signal(0)) == nil {
				t.Fatalf("child %d still running", pid)
			}
		})
	}
}

func TestExecRunnerSmallOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip()
	}
	out, _, err := ExecRunner{}.Run(context.Background(), "echo", []string{"hi"}, nil)
	if err != nil || string(out) != "hi\n" {
		t.Fatalf("%q %v", out, err)
	}
}

// --- forward cleanup ---

type ctxRunner struct {
	forward func(ctx context.Context) error
	remove  func(ctx context.Context) error
	removes atomic.Int32
	lastCtx atomic.Pointer[context.Context]
}

func (r *ctxRunner) Run(ctx context.Context, name string, args []string, in io.Reader) ([]byte, []byte, error) {
	s := strings.Join(args, " ")
	switch {
	case strings.Contains(s, "shell 0 debug"):
		return []byte("... port: 34567\n"), nil, nil
	case strings.Contains(s, "forward --remove"):
		r.removes.Add(1)
		r.lastCtx.Store(&ctx)
		if r.remove != nil {
			return nil, nil, r.remove(ctx)
		}
	case strings.Contains(s, "forward tcp:"):
		if r.forward != nil {
			return nil, nil, r.forward(ctx)
		}
	}
	return nil, nil, nil
}

func ctxCLI(r *ctxRunner) CLI { return CLI{Run: r, LookPath: fakeLook} }

func TestForwardOverflowRemovesOnce(t *testing.T) {
	r := &ctxRunner{forward: func(context.Context) error { return errcode.New(errcode.ResourceLimit, "sdb output exceeds 1 MiB") }}
	_, err := Connect(context.Background(), ctxCLI(r), testSerial, testApp, 9333)
	wantCode(t, err, errcode.ResourceLimit)
	if r.removes.Load() != 1 {
		t.Fatalf("removals %d", r.removes.Load())
	}
}

func TestForwardCancelledStillRemoves(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var cleanupLive atomic.Bool
	r := &ctxRunner{
		forward: func(context.Context) error { cancel(); return context.Canceled },
		remove:  func(c context.Context) error { cleanupLive.Store(c.Err() == nil); return nil },
	}
	_, err := Connect(ctx, ctxCLI(r), testSerial, testApp, 9333)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err %v", err)
	}
	if r.removes.Load() != 1 {
		t.Fatalf("removals %d", r.removes.Load())
	}
	if !cleanupLive.Load() {
		t.Fatal("cleanup context inherited cancellation")
	}
}

func TestRemovalFailureJoinsBothErrors(t *testing.T) {
	r := &ctxRunner{
		forward: func(context.Context) error { return errcode.New(errcode.DriverError, "forward boom") },
		remove:  func(context.Context) error { return errors.New("remove boom") },
	}
	_, err := Connect(context.Background(), ctxCLI(r), testSerial, testApp, 9333)
	if err == nil || !strings.Contains(err.Error(), "forward boom") || !strings.Contains(err.Error(), "remove boom") {
		t.Fatalf("err %v", err)
	}
}

func TestHungRemovalIsBoundedAndKeepsDeadline(t *testing.T) {
	r := &ctxRunner{
		forward: func(context.Context) error { return errcode.New(errcode.DriverError, "forward boom") },
		remove:  func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() },
	}
	old := cleanupTimeout
	cleanupTimeout = 300 * time.Millisecond
	defer func() { cleanupTimeout = old }()
	start := time.Now()
	_, err := Connect(context.Background(), ctxCLI(r), testSerial, testApp, 9333)
	if err == nil || time.Since(start) > 3*time.Second {
		t.Fatalf("err %v after %v", err, time.Since(start))
	}
	// Real budget: a cancelled caller context still gets a 10 s deadline for the removal.
	cleanupTimeout = old
	r2 := &ctxRunner{forward: func(context.Context) error { return errors.New("x") }}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _ = Connect(ctx, ctxCLI(r2), testSerial, testApp, 9333)
	dl, ok := (*r2.lastCtx.Load()).Deadline()
	if !ok || time.Until(dl) > 10*time.Second || time.Until(dl) < 8*time.Second {
		t.Fatalf("deadline %v ok=%v", dl, ok)
	}
}

func TestCloseRemovalIsBounded(t *testing.T) {
	srv := fakeTV(t, false)
	r := &ctxRunner{remove: func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }}
	s, err := Connect(context.Background(), ctxCLI(r), testSerial, testApp, portOf(t, srv))
	if err != nil {
		t.Fatal(err)
	}
	old := cleanupTimeout
	cleanupTimeout = 300 * time.Millisecond
	defer func() { cleanupTimeout = old }()
	start := time.Now()
	err = s.Close(context.Background())
	if err == nil || time.Since(start) > 3*time.Second {
		t.Fatalf("err %v after %v", err, time.Since(start))
	}
}

// --- app-bound target ---

func TestConnectFailsClosedWithoutAppPage(t *testing.T) {
	srv := fakeTVPages(t, []string{"file:///opt/usr/globalapps/OtherApp01/res/wgt/index.html"})
	r := sessionRunner(t)
	s, err := Connect(context.Background(), testCLI(r), testSerial, testApp, portOf(t, srv))
	if s != nil {
		t.Fatal("connected to an unrelated page")
	}
	wantCode(t, err, errcode.PrerequisiteMissing)
	if add, remove := forwardCalls(r.got()); add != 1 || remove != 1 {
		t.Fatalf("add=%d remove=%d", add, remove)
	}
}

func TestConnectAmbiguousAppPages(t *testing.T) {
	srv := fakeTVPages(t, []string{
		"file:///opt/usr/globalapps/FahisDemo0/res/wgt/index.html",
		"file:///opt/usr/globalapps/FahisDemo0/res/wgt/other.html",
	})
	_, err := Connect(context.Background(), testCLI(sessionRunner(t)), testSerial, testApp, portOf(t, srv))
	wantCode(t, err, errcode.AmbiguousSelector)
}

func TestConnectPicksAppPageAfterUnrelatedOne(t *testing.T) {
	srv := fakeTVPages(t, []string{
		"file:///opt/usr/globalapps/OtherApp01/res/wgt/index.html",
		"file:///opt/usr/globalapps/FahisDemo0/res/wgt/index.html",
	})
	s, err := Connect(context.Background(), testCLI(sessionRunner(t)), testSerial, testApp, portOf(t, srv))
	if err != nil {
		t.Fatal(err)
	}
	if got := srvHits(srv); got != "/devtools/page/2" {
		t.Fatalf("attached to %q", got)
	}
	_ = s.Close(context.Background())
}

// --- wgt directory bound ---

func countingZip(t *testing.T) *atomic.Int32 {
	t.Helper()
	var n atomic.Int32
	old := newZipReader
	newZipReader = func(r io.ReaderAt, size int64) (*zip.Reader, error) { n.Add(1); return old(r, size) }
	t.Cleanup(func() { newZipReader = old })
	return &n
}

func TestWGTHugeDirectoryRejectedBeforeZipReader(t *testing.T) {
	n := countingZip(t)
	p := filepath.Join(t.TempDir(), "big.wgt")
	f, _ := os.Create(p)
	zw := zip.NewWriter(f)
	for i := range 100000 {
		_, _ = zw.Create(fmt.Sprintf("f%d", i))
	}
	_ = zw.Close()
	_ = f.Close()
	_, err := ReadWGTIdentity(p)
	wantCode(t, err, errcode.ResourceLimit)
	if n.Load() != 0 {
		t.Fatal("zip.NewReader was reached")
	}
}

func TestWGTDeclaredCountOverLimitBeforeZipReader(t *testing.T) {
	n := countingZip(t)
	p := filepath.Join(t.TempDir(), "many.wgt")
	f, _ := os.Create(p)
	zw := zip.NewWriter(f)
	for i := range maxWGTEntries + 1 {
		_, _ = zw.Create(fmt.Sprintf("f%d", i))
	}
	_ = zw.Close()
	_ = f.Close()
	_, err := ReadWGTIdentity(p)
	wantCode(t, err, errcode.ResourceLimit)
	if n.Load() != 0 {
		t.Fatal("zip.NewReader was reached")
	}
}

func TestWGTForgedCountRejected(t *testing.T) {
	n := countingZip(t)
	p := filepath.Join(t.TempDir(), "forged.wgt")
	writeWGT(t, p, demoConfig(t), map[string][]byte{"a": nil, "b": nil})
	b, _ := os.ReadFile(p)
	i := bytes.LastIndex(b, []byte("PK\x05\x06"))
	binary.LittleEndian.PutUint16(b[i+10:], 1) // declare 1 entry, directory holds 3
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := ReadWGTIdentity(p)
	wantCode(t, err, errcode.InvalidInput)
	if n.Load() != 0 {
		t.Fatal("zip.NewReader was reached")
	}
}

func TestWGTFileSizeBound(t *testing.T) {
	p := filepath.Join(t.TempDir(), "huge.wgt")
	f, _ := os.Create(p)
	_ = f.Truncate(maxWGTSize + 1)
	_ = f.Close()
	_, err := ReadWGTIdentity(p)
	wantCode(t, err, errcode.ResourceLimit)
}

func TestWGTDirectoryByteBound(t *testing.T) {
	p := filepath.Join(t.TempDir(), "dir.wgt")
	writeWGT(t, p, demoConfig(t), nil)
	b, _ := os.ReadFile(p)
	i := bytes.LastIndex(b, []byte("PK\x05\x06"))
	binary.LittleEndian.PutUint32(b[i+12:], maxWGTDir+1)
	_ = os.WriteFile(p, b, 0o600)
	_, err := ReadWGTIdentity(p)
	wantCode(t, err, errcode.ResourceLimit)
}
