// Package webos drives LG webOS TVs through the vendor tools ares-install, ares-launch, ares-inspect,
// ares-setup-device and ares-device, then hands the inspector URL to the shared web TV driver (SPEC §5.5,
// §5.6). It never bundles or downloads vendor binaries.
package webos

import (
	"bytes"
	"context"
	"io"
	"os/exec"
	"sync/atomic"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// Runner runs a host program. Production uses ExecRunner; tests use a fake.
type Runner interface {
	Run(ctx context.Context, name string, args []string, stdin io.Reader) (stdout, stderr []byte, err error)
}

// ExecRunner runs host programs directly via exec.CommandContext without a shell. Each of stdout and stderr is
// held to outputCap while the child runs: on overflow the child is killed and Run returns ResourceLimit.
type ExecRunner struct{}

// limitWriter keeps at most limit bytes; the first write past it cancels the command.
type limitWriter struct {
	buf      bytes.Buffer
	limit    int
	overflow *atomic.Bool
	cancel   context.CancelFunc
}

func (w *limitWriter) Write(p []byte) (int, error) {
	if w.buf.Len()+len(p) > w.limit {
		w.overflow.Store(true)
		w.cancel()
		return 0, errcode.New(errcode.ResourceLimit, "command output exceeds 1 MiB")
	}
	return w.buf.Write(p)
}

// Run executes name with args and stdin, returning stdout, stderr, and any error unchanged, except that
// output beyond outputCap on either stream kills the command and returns ResourceLimit.
func (ExecRunner) Run(ctx context.Context, name string, args []string, stdin io.Reader) ([]byte, []byte, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var overflow atomic.Bool
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = stdin
	// A descendant holding a pipe open must not keep Wait blocked after the child is killed.
	cmd.WaitDelay = 2 * time.Second
	stdout := &limitWriter{limit: outputCap, overflow: &overflow, cancel: cancel}
	stderr := &limitWriter{limit: outputCap, overflow: &overflow, cancel: cancel}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	err := cmd.Run()
	if overflow.Load() {
		return nil, nil, errcode.New(errcode.ResourceLimit, "command output exceeds 1 MiB")
	}
	return stdout.buf.Bytes(), stderr.buf.Bytes(), err
}
