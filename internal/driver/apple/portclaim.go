package apple

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

// ErrWDAPortTaken marks a WDA start that failed because another process holds or took its port; the caller may
// try another port.
var ErrWDAPortTaken = errors.New("the WDA port is taken by another process")

// portClaimDir is where WDA port claims live: one lock file per port, shared by every Fahis process of this user
// whatever its FAHIS_HOME. A variable so tests use their own folder.
var portClaimDir = func() string {
	if d, err := os.UserCacheDir(); err == nil && d != "" {
		return filepath.Join(d, "fahis", "wda-ports")
	}
	return filepath.Join(os.TempDir(), "fahis-wda-ports")
}

// claimPort takes the cross-process claim on port p: an exclusive lock on <portClaimDir>/<p>.lock, which the
// kernel drops when the file is closed or this process exits (no stale claims). It returns (nil, nil) when
// another open file holds the claim, in this process or another one. Closing the file releases it.
func claimPort(p int) (*os.File, error) {
	dir := portClaimDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create the WDA port claim folder: %w", err)
	}
	f, err := os.OpenFile(filepath.Join(dir, strconv.Itoa(p)+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open the WDA port claim: %w", err)
	}
	ok, err := tryLockFile(f)
	if err != nil || !ok {
		f.Close()
		return nil, err
	}
	// The pid is for people reading the folder; the lock is what counts.
	_ = f.Truncate(0)
	_, _ = f.WriteAt([]byte(strconv.Itoa(os.Getpid())+"\n"), 0)
	return f, nil
}

// portClaimedElsewhere reports whether another open file holds p's claim. It only probes: a claim it gets is
// dropped at once, and an I/O error reports false so reservePort can report it.
func portClaimedElsewhere(p int) bool {
	f, err := claimPort(p)
	if err != nil {
		return false
	}
	if f == nil {
		return true
	}
	f.Close()
	return false
}
