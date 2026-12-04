package android

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

var (
	videoNameRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	videoPidRe  = regexp.MustCompile(`^[0-9]+$`)
)

// proc is a running local host process (the adb shell that runs screenrecord).
type proc interface {
	// Lines delivers the first line of the process's stdout (without the newline); it never delivers a second one.
	Lines() <-chan string
	Wait() error
	Kill() error
}

// VideoRecorder records the screen of one Android device with screenrecord (SPEC §17.3).
type VideoRecorder struct {
	adb    *ADB
	serial string

	startProc func(name string, args ...string) (proc, error) // tests replace it; nil runs the real adb

	pidTimeout   time.Duration // wait for the remote pid
	waitTimeout  time.Duration // wait for screenrecord to finish after SIGINT
	stableEvery  time.Duration // interval between size reads
	stableBudget time.Duration // longest wait for a stable size
}

var _ driver.VideoRecorder = (*VideoRecorder)(nil)

// NewVideoRecorder returns a recorder for the device serial reached through adb.
func NewVideoRecorder(adb *ADB, serial string) *VideoRecorder {
	return &VideoRecorder{
		adb: adb, serial: serial,
		pidTimeout: 5 * time.Second, waitTimeout: 10 * time.Second,
		stableEvery: 300 * time.Millisecond, stableBudget: 5 * time.Second,
	}
}

func videoRemotePath(name string) string { return "/data/local/tmp/fahis-video-" + name + ".mp4" }

// VideoSweepCommand is the fixed remote command that deletes every Fahis recording left on a device. It is a
// literal: no caller input ever goes into it.
const VideoSweepCommand = "rm -f /data/local/tmp/fahis-video-*.mp4"

// SweepVideoLeftovers deletes the recordings (unredacted video) a Fahis process killed while recording left on
// serial: `adb -s SERIAL shell sh -c 'rm -f /data/local/tmp/fahis-video-*.mp4'`. The caller holds serial's device
// lease, so no other Fahis session is recording there.
func SweepVideoLeftovers(ctx context.Context, adb *ADB, serial string) error {
	_, err := adb.Shell(ctx, serial, "sh", "-c", VideoSweepCommand)
	return err
}

// Start begins recording to /data/local/tmp/fahis-video-<name>.mp4 on the device.
func (v *VideoRecorder) Start(ctx context.Context, name string) (driver.VideoRecording, error) {
	if !videoNameRe.MatchString(name) {
		return nil, errcode.New(errcode.InvalidInput, "video name must match ^[A-Za-z0-9_-]{1,64}$")
	}
	if err := ctx.Err(); err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "video recording not started", err)
	}
	remote := videoRemotePath(name)
	start := v.startProc
	if start == nil {
		start = startRealProc
	}
	p, err := start(v.adb.Path, "-s", v.serial, "shell",
		"sh -c 'echo $$; exec screenrecord --time-limit 180 --bit-rate 4000000 "+remote+"'")
	if err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "video recording could not start", err)
	}
	timer := time.NewTimer(v.pidTimeout)
	defer timer.Stop()
	var pid string
	select {
	case line, ok := <-p.Lines():
		pid = strings.TrimSpace(line)
		if !ok || !videoPidRe.MatchString(pid) {
			_ = p.Kill()
			_ = p.Wait()
			rmErr := v.removeRemote(remote)
			return nil, errors.Join(errcode.New(errcode.DriverError, "video recording did not report a process id"), rmErr)
		}
	case <-timer.C:
		_ = p.Kill()
		_ = p.Wait()
		rmErr := v.removeRemote(remote)
		return nil, errors.Join(errcode.New(errcode.DriverError, "video recording did not start in time"), rmErr)
	case <-ctx.Done():
		_ = p.Kill()
		_ = p.Wait()
		rmErr := v.removeRemote(remote)
		return nil, errors.Join(errcode.Wrap(errcode.DriverError, "video recording not started", ctx.Err()), rmErr)
	}
	return &videoRecording{v: v, p: p, pid: pid, remote: remote}, nil
}

type videoRecording struct {
	v      *VideoRecorder
	p      proc
	pid    string
	remote string

	mu       sync.Mutex
	finished bool // the recording was stopped and pulled, or failed
	removed  bool // the device copy is gone
}

// removeRemote deletes the device copy with its own 5 s budget (ctx may already be done).
func (v *VideoRecorder) removeRemote(remote string) error {
	rmCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := v.adb.Shell(rmCtx, v.serial, "rm", "-f", remote); err != nil {
		return errcode.Wrap(errcode.DriverError, "the device copy of the video could not be removed", err)
	}
	return nil
}

// Stop ends the recording, pulls the file to dst (mode 0600) and removes the device copy.
// A second call retries only a failed device-copy removal.
func (r *videoRecording) Stop(ctx context.Context, dst string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.finished && r.removed {
		return nil
	}
	if r.finished {
		err := r.v.removeRemote(r.remote)
		if err == nil {
			r.removed = true
		}
		return err
	}
	r.finished = true
	v := r.v

	// The device copy goes away whatever happens, even when ctx is already done.
	finish := func(err error) error {
		rmErr := v.removeRemote(r.remote)
		if rmErr == nil {
			r.removed = true
		}
		return errors.Join(err, rmErr)
	}

	_, killErr := v.adb.Shell(ctx, v.serial, "kill", "-2", r.pid)
	done := make(chan error, 1)
	go func() { done <- r.p.Wait() }()
	t := time.NewTimer(v.waitTimeout)
	defer t.Stop()
	select {
	case <-done:
	case <-t.C:
		_ = r.p.Kill()
		<-done
	case <-ctx.Done():
		_ = r.p.Kill()
		<-done
	}
	if killErr != nil && ctx.Err() != nil {
		return finish(killErr)
	}

	v.waitStable(ctx, r.remote)
	if _, err := v.adb.run(ctx, "pull", []string{"-s", v.serial, "pull", r.remote, dst}, nil); err != nil {
		return finish(err)
	}
	if err := os.Chmod(dst, 0o600); err != nil {
		return finish(errcode.Wrap(errcode.DriverError, "video file permissions could not be set", err))
	}
	return finish(nil)
}

// waitStable returns once the remote size read twice in a row is the same, or after stableBudget.
func (v *VideoRecorder) waitStable(ctx context.Context, remote string) {
	deadline := time.Now().Add(v.stableBudget)
	last := int64(-1)
	for time.Now().Before(deadline) {
		size := v.remoteSize(ctx, remote)
		if size >= 0 && size == last {
			return
		}
		last = size
		select {
		case <-time.After(v.stableEvery):
		case <-ctx.Done():
			return
		}
	}
}

// remoteSize reads the size column of `ls -l`; -1 when it cannot be read.
func (v *VideoRecorder) remoteSize(ctx context.Context, remote string) int64 {
	out, err := v.adb.Shell(ctx, v.serial, "ls", "-l", remote)
	if err != nil {
		return -1
	}
	f := strings.Fields(string(out))
	if len(f) < 5 {
		return -1
	}
	n, err := strconv.ParseInt(f[4], 10, 64)
	if err != nil {
		return -1
	}
	return n
}

// realProc is an adb process started with exec.
type realProc struct {
	cmd   *exec.Cmd
	lines chan string
}

type firstLineWriter struct {
	mu   sync.Mutex
	buf  bytes.Buffer
	done bool
	out  chan string
}

func (w *firstLineWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.done {
		return len(p), nil
	}
	if w.buf.Len() < 256 {
		w.buf.Write(p)
	}
	if i := bytes.IndexByte(w.buf.Bytes(), '\n'); i >= 0 || w.buf.Len() >= 256 {
		line := w.buf.String()
		if i >= 0 {
			line = line[:i]
		}
		w.done = true
		w.out <- line
	}
	return len(p), nil
}

func startRealProc(name string, args ...string) (proc, error) {
	cmd := exec.Command(name, args...)
	lines := make(chan string, 1)
	cmd.Stdout = &firstLineWriter{out: lines}
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNotStarted, err)
	}
	return &realProc{cmd: cmd, lines: lines}, nil
}

func (p *realProc) Lines() <-chan string { return p.lines }
func (p *realProc) Wait() error          { return p.cmd.Wait() }
func (p *realProc) Kill() error          { return p.cmd.Process.Kill() }
