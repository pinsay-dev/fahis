package config

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// Regression tests for REVIEW-p1-core-gpt.md finding 8.

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func TestReadBoundedStopsAtLimit(t *testing.T) {
	cr := &countingReader{r: io.LimitReader(zeros{}, 32<<20)}
	_, err := readBounded(cr, "test")
	if errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "JSON exceeds 1048576 bytes") {
		t.Fatalf("err = %v, want the 1 MiB size error", err)
	}
	if cr.n > maxConfigBytes+1 {
		t.Fatalf("read %d bytes, want at most %d", cr.n, maxConfigBytes+1)
	}
}

func TestLoadRejectsSparseOversizedConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "big.json")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(32 << 20); err != nil { // sparse 32 MiB
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	_, err = Load(Options{ExplicitPath: path, Env: envFrom(map[string]string{"FAHIS_HOME": filepath.Join(dir, "home")})})
	runtime.ReadMemStats(&after)

	if errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "JSON exceeds 1048576 bytes") {
		t.Fatalf("err = %v, want the 1 MiB size error", err)
	}
	if alloc := after.TotalAlloc - before.TotalAlloc; alloc > 8<<20 {
		t.Fatalf("allocated %d bytes before rejecting, want under %d (bounded read)", alloc, 8<<20)
	}
}
