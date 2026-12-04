package compiler

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/safefs"
)

// A destination that another process holds open for a moment (no delete sharing) must not fail the overwrite.
func TestWriteAtomicOverwriteWaitsForBusyDestination(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "t.fahis.yaml")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	busy, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(300 * time.Millisecond)
		_ = busy.Close()
	}()
	root, err := safefs.OpenExisting(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := writeAtomic(root, "t.fahis.yaml", []byte("new"), true); err != nil {
		t.Fatalf("overwrite: %v", err)
	}
	if b, _ := os.ReadFile(path); string(b) != "new" {
		t.Fatalf("content = %q", b)
	}
}
