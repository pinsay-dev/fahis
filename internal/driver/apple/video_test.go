package apple

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

const (
	videoOwnedUDID = "AAAAAAAA-1111-2222-3333-444444444444"
	videoOtherUDID = "BBBBBBBB-1111-2222-3333-444444444444"
)

// listRunner answers simctl list devices with one owned and one foreign simulator and records every call.
type listRunner struct {
	mu    sync.Mutex
	calls []string
}

func (l *listRunner) Run(_ context.Context, name string, args []string, _ io.Reader) ([]byte, []byte, error) {
	l.mu.Lock()
	l.calls = append(l.calls, name+" "+strings.Join(args, " "))
	l.mu.Unlock()
	return []byte(`{"devices":{"com.apple.CoreSimulator.SimRuntime.iOS-27-2":[
{"udid":"` + videoOwnedUDID + `","name":"fahis-test","state":"Booted","isAvailable":true},
{"udid":"` + videoOtherUDID + `","name":"Someone Else","state":"Booted","isAvailable":true}]}}`), nil, nil
}

// fakeSimProc is a scripted recordVideo process.
type fakeSimProc struct {
	started, done chan struct{}
	err           error
	file          string // written on Interrupt
	ignoreSIGINT  bool
	mu            sync.Mutex
	interrupts    int
	kills         int
}

func newFakeSimProc(file string) *fakeSimProc {
	return &fakeSimProc{started: make(chan struct{}), done: make(chan struct{}), file: file}
}

func (f *fakeSimProc) Started() <-chan struct{} { return f.started }
func (f *fakeSimProc) Done() <-chan struct{}    { return f.done }
func (f *fakeSimProc) Err() error               { return f.err }
func (f *fakeSimProc) Interrupt() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.interrupts++
	if f.ignoreSIGINT {
		return nil
	}
	if err := os.WriteFile(f.file, []byte("....ftypmp42 video"), 0o644); err != nil {
		return err
	}
	close(f.done)
	return nil
}
func (f *fakeSimProc) Kill() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.kills++
	select {
	case <-f.done:
	default:
		close(f.done)
	}
	return nil
}

func newTestRecorder(t *testing.T, udid string, p **fakeSimProc, args *[]string, ready bool) (*SimVideoRecorder, *listRunner) {
	t.Helper()
	lr := &listRunner{}
	v := NewSimVideoRecorder(Simctl{Run: lr}, udid)
	v.startTimeout, v.stopTimeout = 200*time.Millisecond, 200*time.Millisecond
	v.startProc = func(name string, a ...string) (simProc, error) {
		*args = append([]string{name}, a...)
		fp := newFakeSimProc(a[len(a)-1])
		if ready {
			close(fp.started)
		}
		*p = fp
		return fp, nil
	}
	return v, lr
}

func TestVideoRefusesForeignSimulatorBeforeExec(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("simulators are macOS only")
	}
	var p *fakeSimProc
	var args []string
	v, lr := newTestRecorder(t, videoOtherUDID, &p, &args, true)
	_, err := v.Start(t.Context(), "attempt-1")
	if errcode.CodeOf(err) != errcode.PolicyDenied || !strings.Contains(err.Error(), "record video on") {
		t.Fatalf("err = %v", err)
	}
	if p != nil || args != nil {
		t.Fatal("recordVideo was started for a simulator Fahis does not own")
	}
	for _, c := range lr.calls {
		if strings.Contains(c, "recordVideo") {
			t.Fatalf("call %q", c)
		}
	}
}

func TestVideoRejectsBadNameAndBadUDID(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("simulators are macOS only")
	}
	var p *fakeSimProc
	var args []string
	v, _ := newTestRecorder(t, videoOwnedUDID, &p, &args, true)
	for _, n := range []string{"", "a/b", "../x", strings.Repeat("a", 65), "a b"} {
		if _, err := v.Start(t.Context(), n); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("name %q: %v", n, err)
		}
	}
	bad, _ := newTestRecorder(t, "not-a-udid", &p, &args, true)
	if _, err := bad.Start(t.Context(), "ok"); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Errorf("udid: %v", err)
	}
	if p != nil {
		t.Fatal("process started")
	}
}

func TestVideoStartStopMovesFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("simulators are macOS only")
	}
	var p *fakeSimProc
	var args []string
	v, _ := newTestRecorder(t, videoOwnedUDID, &p, &args, true)
	rec, err := v.Start(t.Context(), "attempt-1")
	if err != nil {
		t.Fatal(err)
	}
	tmp := args[len(args)-1]
	want := []string{"xcrun", "simctl", "io", videoOwnedUDID, "recordVideo", "--codec=h264", "--force", tmp}
	if strings.Join(args, "|") != strings.Join(want, "|") {
		t.Fatalf("args = %v", args)
	}
	dst := filepath.Join(t.TempDir(), "out.mp4")
	if err := rec.Stop(t.Context(), dst); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(dst)
	if err != nil || !strings.Contains(string(b), "ftyp") {
		t.Fatalf("dst = %q, %v", b, err)
	}
	if fi, _ := os.Stat(dst); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %v", fi.Mode())
	}
	if _, err := os.Stat(filepath.Dir(tmp)); !os.IsNotExist(err) {
		t.Fatalf("temp dir left behind: %v", err)
	}
	if p.interrupts != 1 || p.kills != 0 {
		t.Fatalf("interrupts=%d kills=%d", p.interrupts, p.kills)
	}
	if err := rec.Stop(t.Context(), dst); err != nil || p.interrupts != 1 {
		t.Fatalf("second Stop: %v (interrupts %d)", err, p.interrupts)
	}
}

func TestVideoStopTimeoutKills(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("simulators are macOS only")
	}
	var p *fakeSimProc
	var args []string
	v, _ := newTestRecorder(t, videoOwnedUDID, &p, &args, true)
	rec, err := v.Start(t.Context(), "slow")
	if err != nil {
		t.Fatal(err)
	}
	p.ignoreSIGINT = true
	dst := filepath.Join(t.TempDir(), "out.mp4")
	err = rec.Stop(t.Context(), dst)
	if errcode.CodeOf(err) != errcode.DriverError || !strings.Contains(err.Error(), "timeout") {
		t.Fatalf("err = %v", err)
	}
	if p.kills != 1 {
		t.Fatalf("kills = %d", p.kills)
	}
	if _, err := os.Stat(dst); err == nil {
		t.Fatal("dst written after a timeout")
	}
	if _, err := os.Stat(filepath.Dir(args[len(args)-1])); !os.IsNotExist(err) {
		t.Fatalf("temp dir left behind: %v", err)
	}
}

func TestVideoStartTimeoutAndEarlyExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("simulators are macOS only")
	}
	var p *fakeSimProc
	var args []string
	v, _ := newTestRecorder(t, videoOwnedUDID, &p, &args, false)
	_, err := v.Start(t.Context(), "never")
	if errcode.CodeOf(err) != errcode.DriverError || p.kills != 1 {
		t.Fatalf("err = %v kills = %d", err, p.kills)
	}
	if _, err := os.Stat(filepath.Dir(args[len(args)-1])); !os.IsNotExist(err) {
		t.Fatalf("temp dir left behind: %v", err)
	}

	v.startProc = func(name string, a ...string) (simProc, error) {
		fp := newFakeSimProc("")
		fp.err = errors.New("exit status 1")
		close(fp.done)
		return fp, nil
	}
	if _, err := v.Start(t.Context(), "dies"); errcode.CodeOf(err) != errcode.DriverError || !strings.Contains(err.Error(), "exited") {
		t.Fatalf("early exit: %v", err)
	}
}

func TestVideoStartWatcher(t *testing.T) {
	ch := make(chan struct{})
	w := &startWatcher{out: ch}
	_, _ = w.Write([]byte("Recording st"))
	select {
	case <-ch:
		t.Fatal("started too early")
	default:
	}
	_, _ = w.Write([]byte("arted\nmore"))
	select {
	case <-ch:
	default:
		t.Fatal("not started")
	}
	_, _ = w.Write([]byte("again")) // must not close twice
}

func TestVideoWindowsUnsupported(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows only")
	}
	v := NewSimVideoRecorder(Simctl{}, videoOwnedUDID)
	if _, err := v.Start(t.Context(), "x"); errcode.CodeOf(err) != errcode.UnsupportedCapability {
		t.Fatalf("err = %v", err)
	}
}
