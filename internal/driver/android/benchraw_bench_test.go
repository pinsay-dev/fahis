//go:build bench

package android

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBenchTeeCapturesInBenchBuild(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FAHIS_BENCH_RAW_DIR", dir)
	rc := benchTee(io.NopCloser(strings.NewReader("<x/>")))
	got, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "<x/>" {
		t.Fatalf("read %q", got)
	}
	if err := rc.Close(); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("got %d files, want 1", len(entries))
	}
	b, err := os.ReadFile(filepath.Join(dir, entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "<x/>" {
		t.Fatalf("file content %q", b)
	}
}
