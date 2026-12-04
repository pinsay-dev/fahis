//go:build unix

package testspec

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func TestParseFileFIFODoesNotBlock(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.fahis.yaml")
	if err := syscall.Mkfifo(p, 0o600); err != nil {
		t.Skip(err)
	}
	done := make(chan error, 1)
	go func() { _, err := ParseFile(p, ""); done <- err }()
	select {
	case err := <-done:
		if errcode.CodeOf(err) != errcode.InvalidInput {
			t.Fatalf("want INVALID_INPUT, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ParseFile blocked on a FIFO")
	}
}
