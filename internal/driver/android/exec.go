// Package android implements the Android platform driver transport using adb (SPEC §5.2).
package android

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
)

// ErrNotStarted marks an error returned only when the host program provably never started (cmd.Start failed,
// including a context already done before the start). Any other error from a Runner may follow a start.
var ErrNotStarted = errors.New("process not started")

// Runner runs a host program. Production uses ExecRunner; tests use a fake.
type Runner interface {
	Run(ctx context.Context, name string, args []string, stdin io.Reader) (stdout, stderr []byte, err error)
}

// ExecRunner runs host programs directly via exec.CommandContext without a shell.
type ExecRunner struct{}

// Run executes name with args and stdin, returning stdout, stderr, and any error unchanged.
func (ExecRunner) Run(ctx context.Context, name string, args []string, stdin io.Reader) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = stdin
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrNotStarted, err)
	}
	err := cmd.Wait()
	return stdout.Bytes(), stderr.Bytes(), err
}

// Stream runs name with args and copies stdout into w, stopping the program once more than limit bytes arrive.
func (ExecRunner) Stream(ctx context.Context, name string, args []string, w io.Writer, limit int64) ([]byte, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNotStarted, err)
	}
	n, copyErr := io.Copy(w, io.LimitReader(stdout, limit+1))
	if n > limit {
		cancel() // over the limit: stop the producer instead of draining it
	}
	waitErr := cmd.Wait()
	if n > limit {
		return stderr.Bytes(), fmt.Errorf("output exceeds %d bytes", limit)
	}
	if copyErr != nil {
		return stderr.Bytes(), copyErr
	}
	return stderr.Bytes(), waitErr
}
