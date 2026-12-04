package android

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

// videoRunner scripts adb calls: it records them and writes the pulled file when pull is not failed.
type videoRunner struct {
	mu       sync.Mutex
	calls    []string
	failPull bool
	failRm   int // the next failRm rm calls fail
}

func (r *videoRunner) Run(_ context.Context, _ string, args []string, _ io.Reader) ([]byte, []byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	line := strings.Join(args, " ")
	r.calls = append(r.calls, line)
	switch {
	case strings.Contains(line, "rm -f") && r.failRm > 0:
		r.failRm--
		return nil, []byte("rm failed"), errors.New("exit 1")
	case strings.Contains(line, " pull "):
		if r.failPull {
			return nil, []byte("remote object does not exist"), errors.New("exit 1")
		}
		return nil, nil, os.WriteFile(args[len(args)-1], []byte("\x00\x00\x00\x18ftypmp42"), 0o644)
	case strings.Contains(line, "ls -l"):
		return []byte("-rw-rw---- 1 shell shell 4096 2026-12-03 10:00 /data/local/tmp/x.mp4\n"), nil, nil
	}
	return nil, nil, nil
}

func (r *videoRunner) index(sub string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, c := range r.calls {
		if strings.Contains(c, sub) {
			return i
		}
	}
	return -1
}

// fakeProc is a local process that has printed line (when not empty) and exits when Kill or exit is called.
type fakeProc struct {
	lines  chan string
	done   chan struct{}
	once   sync.Once
	killed bool
}

func newFakeProc(line string) *fakeProc {
	p := &fakeProc{lines: make(chan string, 1), done: make(chan struct{})}
	if line != "" {
		p.lines <- line
	}
	return p
}

func (p *fakeProc) Lines() <-chan string { return p.lines }
func (p *fakeProc) Wait() error          { <-p.done; return nil }
func (p *fakeProc) Kill() error          { p.killed = true; p.once.Do(func() { close(p.done) }); return nil }
func (p *fakeProc) exit()                { p.once.Do(func() { close(p.done) }) }

func testRecorder(r *videoRunner, p *fakeProc) (*VideoRecorder, *[]string) {
	var started []string
	v := NewVideoRecorder(NewADB("adb", r), "emulator-5580")
	v.startProc = func(name string, args ...string) (proc, error) {
		started = append([]string{name}, args...)
		return p, nil
	}
	v.pidTimeout, v.waitTimeout, v.stableEvery, v.stableBudget = 200*time.Millisecond, 200*time.Millisecond, time.Millisecond, 200*time.Millisecond
	return v, &started
}

func TestVideoStartParsesPid(t *testing.T) {
	p := newFakeProc("4242\n")
	v, started := testRecorder(&videoRunner{}, p)
	rec, err := v.Start(context.Background(), "20261203T1-1-1")
	if err != nil || rec == nil {
		t.Fatalf("Start: %v", err)
	}
	got := strings.Join(*started, "|")
	want := "adb|-s|emulator-5580|shell|sh -c 'echo $$; exec screenrecord --time-limit 180 --bit-rate 4000000 /data/local/tmp/fahis-video-20261203T1-1-1.mp4'"
	if got != want {
		t.Fatalf("command = %q, want %q", got, want)
	}
}

func TestVideoStartGarbagePid(t *testing.T) {
	for _, line := range []string{"not-a-pid", "12 34", ""} {
		p := newFakeProc(line)
		v, _ := testRecorder(&videoRunner{}, p)
		_, err := v.Start(context.Background(), "ok")
		if errcode.CodeOf(err) != errcode.DriverError {
			t.Errorf("line %q: err = %v, want DRIVER_ERROR", line, err)
		}
		if !p.killed {
			t.Errorf("line %q: local process not killed", line)
		}
	}
}

func TestVideoStartRejectsBadName(t *testing.T) {
	v, started := testRecorder(&videoRunner{}, newFakeProc("1"))
	for _, name := range []string{"", "a b", "a;rm", "../x", "a'b", strings.Repeat("a", 65)} {
		if _, err := v.Start(context.Background(), name); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("name %q: err = %v, want INVALID_INPUT", name, err)
		}
	}
	if len(*started) != 0 {
		t.Fatal("a bad name must not start a process")
	}
}

func TestVideoStopOrderAndMode(t *testing.T) {
	r := &videoRunner{}
	p := newFakeProc("4242")
	v, _ := testRecorder(r, p)
	rec, err := v.Start(context.Background(), "n1")
	if err != nil {
		t.Fatal(err)
	}
	go func() { time.Sleep(10 * time.Millisecond); p.exit() }()
	dst := filepath.Join(t.TempDir(), "v.mp4")
	if err := rec.Stop(context.Background(), dst); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	kill, pull, rm := r.index("kill -2 4242"), r.index(" pull "), r.index("rm -f /data/local/tmp/fahis-video-n1.mp4")
	if kill < 0 || pull < 0 || rm < 0 || !(kill < pull && pull < rm) {
		t.Fatalf("order kill=%d pull=%d rm=%d, calls: %v", kill, pull, rm, r.calls)
	}
	st, err := os.Stat(dst)
	if err != nil {
		t.Fatalf("dst: %v %v", st, err)
	}
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("dst mode: %v", st.Mode().Perm())
	}
	n := len(r.calls)
	if err := rec.Stop(context.Background(), dst); err != nil || len(r.calls) != n {
		t.Fatalf("second Stop must do nothing: err=%v calls %d -> %d", err, n, len(r.calls))
	}
}

func TestVideoStopRemovesWhenPullFails(t *testing.T) {
	r := &videoRunner{failPull: true}
	p := newFakeProc("7")
	v, _ := testRecorder(r, p)
	rec, _ := v.Start(context.Background(), "n2")
	p.exit()
	if err := rec.Stop(context.Background(), filepath.Join(t.TempDir(), "v.mp4")); err == nil {
		t.Fatal("Stop must report the pull failure")
	}
	if r.index("rm -f /data/local/tmp/fahis-video-n2.mp4") < 0 {
		t.Fatalf("rm did not run: %v", r.calls)
	}
}

func TestVideoStopKillsStuckProcess(t *testing.T) {
	r := &videoRunner{}
	p := newFakeProc("9")
	v, _ := testRecorder(r, p)
	rec, _ := v.Start(context.Background(), "n3")
	if err := rec.Stop(context.Background(), filepath.Join(t.TempDir(), "v.mp4")); err != nil {
		t.Fatal(err)
	}
	if !p.killed {
		t.Fatal("a local process that ignores SIGINT must be killed after the wait")
	}
}

func (r *videoRunner) count(sub string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, c := range r.calls {
		if strings.Contains(c, sub) {
			n++
		}
	}
	return n
}

func TestVideoStartFailureRemovesRemote(t *testing.T) {
	const rm = "rm -f /data/local/tmp/fahis-video-sf.mp4"
	t.Run("bad pid", func(t *testing.T) {
		r := &videoRunner{}
		v, _ := testRecorder(r, newFakeProc("notapid"))
		if _, err := v.Start(context.Background(), "sf"); err == nil {
			t.Fatal("Start must fail")
		}
		if r.index(rm) < 0 {
			t.Fatalf("rm did not run: %v", r.calls)
		}
	})
	t.Run("timeout", func(t *testing.T) {
		r := &videoRunner{}
		v, _ := testRecorder(r, newFakeProc(""))
		v.pidTimeout = 20 * time.Millisecond
		if _, err := v.Start(context.Background(), "sf"); err == nil {
			t.Fatal("Start must fail")
		}
		if r.index(rm) < 0 {
			t.Fatalf("rm did not run: %v", r.calls)
		}
	})
	t.Run("ctx cancel", func(t *testing.T) {
		r := &videoRunner{}
		v, _ := testRecorder(r, newFakeProc(""))
		ctx, cancel := context.WithCancel(context.Background())
		go func() { time.Sleep(20 * time.Millisecond); cancel() }()
		if _, err := v.Start(ctx, "sf"); err == nil {
			t.Fatal("Start must fail")
		}
		if r.index(rm) < 0 {
			t.Fatalf("rm did not run: %v", r.calls)
		}
	})
}

func TestVideoRemoveFailureReported(t *testing.T) {
	r := &videoRunner{failRm: 1}
	p := newFakeProc("4242")
	v, _ := testRecorder(r, p)
	rec, err := v.Start(context.Background(), "rf")
	if err != nil {
		t.Fatal(err)
	}
	p.exit()
	dst := filepath.Join(t.TempDir(), "v.mp4")
	err = rec.Stop(context.Background(), dst)
	if err == nil || !strings.Contains(err.Error(), "could not be removed") {
		t.Fatalf("Stop err = %v, want removal failure", err)
	}
	if n := r.count("rm -f"); n != 1 {
		t.Fatalf("rm calls = %d, want 1", n)
	}
	if err := rec.Stop(context.Background(), dst); err != nil {
		t.Fatalf("second Stop: %v", err)
	}
	if n := r.count("rm -f"); n != 2 {
		t.Fatalf("rm calls = %d, want 2", n)
	}
	if err := rec.Stop(context.Background(), dst); err != nil || r.count("rm -f") != 2 {
		t.Fatalf("third Stop must do nothing: %v, rm calls %d", err, r.count("rm -f"))
	}
}
