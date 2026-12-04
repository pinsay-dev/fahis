//go:build unix

package config

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// Regression test for REVIEW-p1-core-gpt.md finding 8: a FIFO config path is rejected without blocking.
func TestLoadRejectsFIFOImmediately(t *testing.T) {
	for _, tc := range []struct {
		name     string
		explicit bool
	}{{"explicit", true}, {"discovered", false}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/main\n")
			fifo := filepath.Join(dir, projectFileName)
			if err := syscall.Mkfifo(fifo, 0o600); err != nil {
				t.Skipf("mkfifo: %v", err)
			}
			opts := Options{WorkDir: dir, Env: envFrom(map[string]string{"FAHIS_HOME": filepath.Join(dir, "home")})}
			if tc.explicit {
				opts.ExplicitPath = fifo
			}
			done := make(chan error, 1)
			go func() {
				_, err := Load(opts)
				done <- err
			}()
			select {
			case err := <-done:
				if errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "not a regular file") {
					t.Fatalf("err = %v, want INVALID_INPUT not a regular file", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("Load blocked on a FIFO config path")
			}
		})
	}
}
