//go:build windows

package session

import (
	"os"
	"testing"
)

// assertLeaseFileReleased checks the Windows release: the lease file stays and its record is empty.
func assertLeaseFileReleased(t *testing.T, lockPath string) {
	t.Helper()
	info, err := os.Stat(lockPath)
	if err != nil {
		t.Fatalf("expected lock file kept after release, stat err=%v", err)
	}
	if info.Size() != 0 {
		t.Fatalf("expected empty lease record after release, size=%d", info.Size())
	}
}
