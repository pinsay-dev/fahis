package buildinfo

import (
	"runtime"
	"strings"
	"testing"
)

func TestGet(t *testing.T) {
	info := Get()
	if info.Version != Version {
		t.Fatalf("Get().Version = %q, want %q", info.Version, Version)
	}
	if info.OS != runtime.GOOS {
		t.Fatalf("Get().OS = %q, want %q", info.OS, runtime.GOOS)
	}
	if !strings.HasPrefix(String(), "fahis ") {
		t.Fatalf("String() = %q, want prefix %q", String(), "fahis ")
	}
}
