//go:build unix

package session

import (
	"os"
	"testing"
)

// assertLeaseFileReleased checks the unix release: the lease file is removed.
func assertLeaseFileReleased(t *testing.T, lockPath string) {
	t.Helper()
	if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
		t.Fatalf("expected lock file removed after release, stat err=%v", err)
	}
}
