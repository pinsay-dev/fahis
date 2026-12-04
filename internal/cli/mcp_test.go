package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func TestMCPHTTPStartupRefusalsExitInvalidInput(t *testing.T) {
	isolateEnv(t)
	dir := t.TempDir()
	loose := filepath.Join(dir, "loose")
	if err := os.WriteFile(loose, []byte("0123456789abcdef0123456789abcdef0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(loose, 0o644); err != nil {
		t.Fatal(err)
	}
	strict := filepath.Join(dir, "strict")
	if err := os.WriteFile(strict, []byte("0123456789abcdef0123456789abcdef0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := map[string][]string{
		"no token file":     {"mcp", "--transport", "http"},
		"token mode 0644":   {"mcp", "--transport", "http", "--token-file", loose},
		"non-loopback":      {"mcp", "--transport", "http", "--token-file", strict, "--listen", "0.0.0.0:7331"},
		"unknown transport": {"mcp", "--transport", "sse"},
		"unknown target":    {"mcp", "--target", "nope"},
	}
	if runtime.GOOS == "windows" {
		// Windows has no unix mode bits, so the group/other-readable token refusal does not apply there (the
		// server accepts the file and would start listening).
		delete(cases, "token mode 0644")
	}
	for name, args := range cases {
		var stdout, stderr bytes.Buffer
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan int, 1)
		go func() {
			done <- Execute(ctx, append(args, "--lang", "en"), &stdout, &stderr)
		}()
		var code int
		select {
		case code = <-done:
		case <-time.After(10 * time.Second):
			cancel()
			t.Fatalf("%s: command did not refuse within 10s (the server started)", name)
		}
		cancel()
		if code != errcode.ExitInvalidInput {
			t.Errorf("%s: exit %d, want %d; stderr=%s", name, code, errcode.ExitInvalidInput, stderr.String())
		}
		if stdout.Len() != 0 {
			t.Errorf("%s: wrote to stdout: %q", name, stdout.String())
		}
	}
}
