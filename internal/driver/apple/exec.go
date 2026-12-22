package apple

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// outputLimit caps the stdout and stderr ExecRunner keeps for one program.
const outputLimit = 16 << 20

// Runner runs a host program. Production uses ExecRunner; tests use a fake.
type Runner interface {
	Run(ctx context.Context, name string, args []string, stdin io.Reader) (stdout, stderr []byte, err error)
}

// ExecRunner runs host programs directly via exec.CommandContext without a shell.
type ExecRunner struct{}

type startedKey struct{}

// withStarted returns a context whose ExecRunner.Run calls f once the program has started.
func withStarted(ctx context.Context, f func()) context.Context {
	return context.WithValue(ctx, startedKey{}, f)
}

// processStarted calls the hook withStarted put in ctx, if any.
func processStarted(ctx context.Context) {
	if f, ok := ctx.Value(startedKey{}).(func()); ok && f != nil {
		f()
	}
}

// capBuffer keeps at most outputLimit bytes and cancels the program once more arrive.
type capBuffer struct {
	buf    bytes.Buffer
	cancel context.CancelFunc
	over   bool
}

func (c *capBuffer) Write(p []byte) (int, error) {
	if c.over {
		return len(p), nil
	}
	if c.buf.Len()+len(p) > outputLimit {
		c.over = true
		c.cancel()
		return len(p), nil
	}
	return c.buf.Write(p)
}

// Run executes name with args and stdin. Output over 16 MiB on either stream stops the program and returns
// errcode.ResourceLimit. Errors name the program and its first argument, never stdin.
func (ExecRunner) Run(ctx context.Context, name string, args []string, stdin io.Reader) ([]byte, []byte, error) {
	ctx2, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx2, name, args...)
	cmd.Stdin = stdin
	// A descendant holding a pipe open must not keep Wait blocked after the child exits or the context ends.
	cmd.WaitDelay = 2 * time.Second
	if filepath.Base(name) == "xcodebuild" {
		cmd.Env = xcodebuildEnv(os.Environ())
	}
	stdout := &capBuffer{cancel: cancel}
	stderr := &capBuffer{cancel: cancel}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	err := cmd.Start()
	if err == nil {
		processStarted(ctx)
		err = cmd.Wait()
	}
	label := name
	if len(args) > 0 {
		label += " " + args[0]
	}
	if stdout.over || stderr.over {
		return nil, nil, errcode.New(errcode.ResourceLimit, fmt.Sprintf("%s output exceeds %d bytes", label, outputLimit))
	}
	if err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return stdout.buf.Bytes(), stderr.buf.Bytes(), fmt.Errorf("%s: %w", label, err)
	}
	return stdout.buf.Bytes(), stderr.buf.Bytes(), nil
}

// compilerEnv are variables that change what clang and the linker search. A shell that exports them (CPATH=/usr/local/include
// is common) makes Xcode's clang fail with -Wpoison-system-directories when it builds for a simulator.
var compilerEnv = []string{"CPATH", "C_INCLUDE_PATH", "CPLUS_INCLUDE_PATH", "OBJC_INCLUDE_PATH", "OBJCPLUS_INCLUDE_PATH", "LIBRARY_PATH", "SDKROOT"}

// xcodebuildEnv returns env without the compilerEnv variables.
func xcodebuildEnv(env []string) []string {
	out := make([]string, 0, len(env))
next:
	for _, kv := range env {
		for _, k := range compilerEnv {
			if strings.HasPrefix(kv, k+"=") {
				continue next
			}
		}
		out = append(out, kv)
	}
	return out
}
