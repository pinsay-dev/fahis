package apple

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

var videoNameRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

const recordingStarted = "Recording started"

// simProc is a running simctl recordVideo process.
type simProc interface {
	Started() <-chan struct{} // closed once stderr showed "Recording started"
	Done() <-chan struct{}    // closed once the process exited
	Err() error               // the exit error; valid after Done is closed
	Interrupt() error         // SIGINT: simctl finalizes the file and exits
	Kill() error
}

// SimVideoRecorder records the screen of one Fahis-owned simulator with simctl io recordVideo (SPEC §17.3).
type SimVideoRecorder struct {
	sim  Simctl
	udid string

	startProc    func(name string, args ...string) (simProc, error) // tests replace it; nil runs the real xcrun
	startTimeout time.Duration                                      // wait for "Recording started"
	stopTimeout  time.Duration                                      // wait for simctl to exit after SIGINT
}

var _ driver.VideoRecorder = (*SimVideoRecorder)(nil)

// NewSimVideoRecorder returns a recorder for the simulator udid, which must be named fahis-*.
func NewSimVideoRecorder(s Simctl, udid string) *SimVideoRecorder {
	return &SimVideoRecorder{sim: s, udid: udid, startTimeout: 10 * time.Second, stopTimeout: 15 * time.Second}
}

// Start begins recording into a private temp file; Stop moves it to its destination.
func (v *SimVideoRecorder) Start(ctx context.Context, name string) (driver.VideoRecording, error) {
	if !videoNameRe.MatchString(name) {
		return nil, errcode.New(errcode.InvalidInput, "video name must match ^[A-Za-z0-9_-]{1,64}$")
	}
	if runtime.GOOS == "windows" {
		return nil, errcode.New(errcode.UnsupportedCapability, "Apple simulator video runs on macOS only")
	}
	if _, err := v.sim.owned(ctx, v.udid, "record video on"); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "fahis-simvideo-")
	if err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "video temp dir could not be created", err)
	}
	tmp := filepath.Join(dir, "fahis-video-"+name+".mp4")
	start := v.startProc
	if start == nil {
		start = startSimProc
	}
	p, err := start("xcrun", "simctl", "io", v.udid, "recordVideo", "--codec=h264", "--force", tmp)
	if err != nil {
		_ = os.RemoveAll(dir)
		if _, ok := errcode.As(err); ok {
			return nil, err
		}
		return nil, errcode.Wrap(errcode.DriverError, "video recording could not start", err)
	}
	fail := func(err error) (driver.VideoRecording, error) {
		_ = p.Kill()
		<-p.Done()
		_ = os.RemoveAll(dir)
		return nil, err
	}
	timer := time.NewTimer(v.startTimeout)
	defer timer.Stop()
	select {
	case <-p.Started():
	case <-p.Done():
		return fail(errcode.Wrap(errcode.DriverError, "video recording exited before it started", p.Err()))
	case <-timer.C:
		return fail(errcode.New(errcode.DriverError, "video recording did not start within "+v.startTimeout.String()))
	case <-ctx.Done():
		return fail(errcode.Wrap(errcode.DriverError, "video recording not started", ctx.Err()))
	}
	return &simRecording{v: v, p: p, dir: dir, tmp: tmp}, nil
}

type simRecording struct {
	v   *SimVideoRecorder
	p   simProc
	dir string
	tmp string

	mu      sync.Mutex
	stopped bool
}

// Stop interrupts simctl, moves the finished file to dst (mode 0600) and removes the temp dir. A second call does nothing.
func (r *simRecording) Stop(ctx context.Context, dst string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stopped {
		return nil
	}
	r.stopped = true
	defer os.RemoveAll(r.dir)

	if err := r.p.Interrupt(); err != nil {
		select {
		case <-r.p.Done(): // already gone: the file may still be complete
		default:
			_ = r.p.Kill()
			<-r.p.Done()
			return errcode.Wrap(errcode.DriverError, "video recording could not be interrupted", err)
		}
	}
	t := time.NewTimer(r.v.stopTimeout)
	defer t.Stop()
	select {
	case <-r.p.Done():
	case <-t.C:
		_ = r.p.Kill()
		<-r.p.Done()
		return errcode.New(errcode.DriverError, "video recording did not finish within "+r.v.stopTimeout.String()+" after interrupt (timeout)")
	case <-ctx.Done():
		_ = r.p.Kill()
		<-r.p.Done()
		return errcode.Wrap(errcode.DriverError, "video recording stop canceled", ctx.Err())
	}
	if err := moveFile(r.tmp, dst); err != nil {
		return errcode.Wrap(errcode.DriverError, "video file could not be saved", err)
	}
	if err := os.Chmod(dst, 0o600); err != nil {
		return errcode.Wrap(errcode.DriverError, "video file permissions could not be set", err)
	}
	return nil
}

// moveFile renames src to dst, copying and removing when they are on different devices.
func moveFile(src, dst string) error {
	if _, err := os.Stat(src); err != nil {
		return err
	}
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(dst)
		return err
	}
	return os.Remove(src)
}

// realSimProc is an xcrun simctl recordVideo process started with exec.
type realSimProc struct {
	cmd     *exec.Cmd
	started chan struct{}
	done    chan struct{}
	err     error
}

// startWatcher closes started when the stream first contains recordingStarted and keeps only a short tail.
type startWatcher struct {
	mu   sync.Mutex
	buf  bytes.Buffer
	seen bool
	out  chan struct{}
}

func (w *startWatcher) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.seen {
		return len(p), nil
	}
	w.buf.Write(p)
	if strings.Contains(w.buf.String(), recordingStarted) {
		w.seen = true
		close(w.out)
		w.buf.Reset()
	} else if w.buf.Len() > 4096 {
		tail := append([]byte(nil), w.buf.Bytes()[w.buf.Len()-len(recordingStarted):]...)
		w.buf.Reset()
		w.buf.Write(tail)
	}
	return len(p), nil
}

func startSimProc(name string, args ...string) (simProc, error) {
	cmd := exec.Command(name, args...)
	if err := setProcessGroup(cmd); err != nil {
		return nil, err
	}
	p := &realSimProc{cmd: cmd, started: make(chan struct{}), done: make(chan struct{})}
	cmd.Stderr = &startWatcher{out: p.started}
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	go func() {
		p.err = cmd.Wait()
		close(p.done)
	}()
	return p, nil
}

func (p *realSimProc) Started() <-chan struct{} { return p.started }
func (p *realSimProc) Done() <-chan struct{}    { return p.done }
func (p *realSimProc) Err() error               { return p.err }
func (p *realSimProc) Interrupt() error         { return p.cmd.Process.Signal(os.Interrupt) }
func (p *realSimProc) Kill() error {
	if err := killGroup(p.cmd.Process.Pid); err != nil {
		return err
	}
	return p.cmd.Process.Kill()
}
