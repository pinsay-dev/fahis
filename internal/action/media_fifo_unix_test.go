//go:build unix

package action

import (
	"context"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func TestConfineMediaFIFODoesNotBlock(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, "image.png"), 0o600); err != nil {
		t.Skip(err)
	}
	done := make(chan error, 1)
	go func() { _, _, err := ConfineMedia(dir, []string{"image.png"}); done <- err }()
	select {
	case err := <-done:
		if errcode.CodeOf(err) != errcode.InvalidInput {
			t.Fatalf("want INVALID_INPUT, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ConfineMedia blocked on a FIFO")
	}
}

func TestStageMediaFIFODoesNotBlock(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, "image.png"), 0o600); err != nil {
		t.Skip(err)
	}
	done := make(chan error, 1)
	go func() { _, _, err := StageMedia(context.Background(), dir, []string{"image.png"}); done <- err }()
	select {
	case err := <-done:
		if errcode.CodeOf(err) != errcode.InvalidInput {
			t.Fatalf("want INVALID_INPUT, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("StageMedia blocked on a FIFO")
	}
}
