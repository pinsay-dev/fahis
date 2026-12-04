//go:build !bench

package android

import (
	"io"
	"os"
	"strings"
	"testing"
)

func TestBenchTeeOffInDefaultBuild(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FAHIS_BENCH_RAW_DIR", dir)
	rc := io.NopCloser(strings.NewReader("<x/>"))
	if got := benchTee(rc); got != rc {
		t.Fatal("benchTee wrapped the reader in the default build")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("default build wrote %d files", len(entries))
	}
}
