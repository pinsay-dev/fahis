//go:build unix

package cli

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestReportFIFORejected(t *testing.T) {
	out := filepath.Join(t.TempDir(), "runs")
	isolateEnv(t)
	mkRunDir(t, out, "run_f")
	if err := syscall.Mkfifo(filepath.Join(out, "run_f", "run.json"), 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	reportRejected(t, out, "run_f")
}

func reportRejected(t *testing.T, out, id string) {
	t.Helper()
	done := make(chan int, 1)
	go func() { code, _, _ := execReport(out, id); done <- code }()
	select {
	case code := <-done:
		if code != 2 {
			t.Fatalf("exit=%d, want invalid input", code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("report blocked on a non-regular file")
	}
}
