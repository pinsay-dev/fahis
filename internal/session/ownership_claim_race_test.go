package session

import (
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"
)

const deadClaim = `{"kind":"android-emulator","resource":"emulator-5558","owner":{"pid":2147483647,"createdMs":1}}`

// T14c finding 1 (the fix-pass reviewer's probe): concurrent callers over one stale claim. At most one may hold it.
func TestOwnershipClaimStaleTakeoverSingleWinner(t *testing.T) {
	const workers = 16
	for trial := 0; trial < 100; trial++ {
		store := OwnershipStore{Dir: t.TempDir()}
		path := filepath.Join(store.Dir, "android-emulator-emulator-5558.claim")
		if err := os.WriteFile(path, []byte(deadClaim), 0o600); err != nil {
			t.Fatal(err)
		}
		start := make(chan struct{})
		var wg sync.WaitGroup
		type result struct {
			release func() error
			ok      bool
			err     error
		}
		results := make(chan result, workers)
		for j := 0; j < workers; j++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				r, ok, err := store.Claim("android-emulator", "emulator-5558")
				results <- result{r, ok, err}
			}()
		}
		close(start)
		wg.Wait()
		close(results)
		winners := 0
		var releases []func() error
		for r := range results {
			if r.err != nil {
				t.Fatalf("trial %d: Claim error: %v", trial, r.err)
			}
			if r.ok {
				winners++
				releases = append(releases, r.release)
			}
		}
		if winners > 1 {
			t.Fatalf("trial %d: %d simultaneous holders for one stale claim", trial, winners)
		}
		if winners != 1 {
			t.Fatalf("trial %d: nobody took over the stale claim", trial)
		}
		if _, ok, _ := store.Claim("android-emulator", "emulator-5558"); ok {
			t.Fatalf("trial %d: claim taken again while held", trial)
		}
		for _, rel := range releases {
			if err := rel(); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("trial %d: claim not released: %v", trial, err)
		}
	}
}

// claimTrial releases workers callers into Claim at once and returns every winner's release, all withheld until
// the caller has counted them.
func claimTrial(t *testing.T, store OwnershipStore, workers int) []func() error {
	t.Helper()
	type result struct {
		release func() error
		ok      bool
		err     error
	}
	start := make(chan struct{})
	results := make(chan result, workers)
	var wg sync.WaitGroup
	for j := 0; j < workers; j++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			r, ok, err := store.Claim("android-emulator", "emulator-5558")
			results <- result{r, ok, err}
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	var releases []func() error
	for r := range results {
		if r.err != nil {
			t.Fatalf("Claim error: %v", r.err)
		}
		if r.ok {
			releases = append(releases, r.release)
		}
	}
	return releases
}

// T14d finding 17 (the fix-pass reviewer's probe): a stale claim plus an abandoned <claim>.takeover left by an
// earlier build (dead owner, an hour old), 32 concurrent callers, every release withheld until the holders are
// counted. Exactly one holder per trial.
func TestOwnershipClaimAbandonedTakeoverConcurrent(t *testing.T) {
	const workers = 32
	store := OwnershipStore{Dir: t.TempDir()}
	path := filepath.Join(store.Dir, "android-emulator-emulator-5558.claim")
	old := time.Now().Add(-time.Hour)
	for trial := 0; trial < 200; trial++ {
		if err := os.WriteFile(path, []byte(deadClaim), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path+".takeover", []byte(deadClaim), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path+".takeover", old, old); err != nil {
			t.Fatal(err)
		}
		releases := claimTrial(t, store, workers)
		if len(releases) != 1 {
			t.Fatalf("trial %d: %d simultaneous holders (none released), want 1", trial, len(releases))
		}
		if err := releases[0](); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("trial %d: claim not released: %v", trial, err)
		}
		_ = os.Remove(path + ".takeover")
	}
}

// Leftover <claim>.takeover files (from an earlier build), fresh or old, with a live or dead owner, play no part:
// a stale claim is taken over and a live one is not.
func TestOwnershipClaimAbandonedTakeoverFileIgnored(t *testing.T) {
	self, err := CurrentIdentity(int32(os.Getpid()))
	if err != nil {
		t.Fatal(err)
	}
	live := `{"kind":"android-emulator","resource":"emulator-5558","owner":{"pid":` + strconv.Itoa(int(self.PID)) + `,"createdMs":` + strconv.FormatInt(self.CreatedMs, 10) + `}}`
	for _, takeover := range []string{deadClaim, live} {
		store := OwnershipStore{Dir: t.TempDir()}
		path := filepath.Join(store.Dir, "android-emulator-emulator-5558.claim")
		if err := os.WriteFile(path, []byte(deadClaim), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path+".takeover", []byte(takeover), 0o600); err != nil {
			t.Fatal(err)
		}
		release, ok, err := store.Claim("android-emulator", "emulator-5558")
		if err != nil || !ok {
			t.Fatalf("stale claim with a leftover takeover file: ok=%v err=%v", ok, err)
		}
		if _, ok, err := store.Claim("android-emulator", "emulator-5558"); err != nil || ok {
			t.Fatalf("claim taken twice: ok=%v err=%v", ok, err)
		}
		if got, _ := os.ReadFile(path + ".takeover"); string(got) != takeover {
			t.Fatalf("takeover file touched: %s", got)
		}
		if err := release(); err != nil {
			t.Fatal(err)
		}
	}
}

// The claim lock is OS-held: while another open file description holds it, Claim waits; the lock file is never
// removed, and the store holds only it once the claim is released.
func TestOwnershipClaimWaitsForLock(t *testing.T) {
	store := OwnershipStore{Dir: t.TempDir()}
	path := filepath.Join(store.Dir, "android-emulator-emulator-5558.claim")
	unlock, err := lockClaim(path)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan bool, 1)
	var release func() error
	go func() {
		r, ok, err := store.Claim("android-emulator", "emulator-5558")
		release = r
		done <- ok && err == nil
	}()
	select {
	case <-done:
		t.Fatal("Claim returned while another holder had the claim lock")
	case <-time.After(100 * time.Millisecond):
	}
	unlock()
	select {
	case ok := <-done:
		if !ok {
			t.Fatal("Claim failed after the lock was released")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Claim still waiting after the lock was released")
	}
	if err := release(); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(store.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(path)+".lock" {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("store holds %v, want only the claim lock", names)
	}
}

// A claim lock path that is not a regular file (a symlink planted next to the claim) is refused.
func TestOwnershipClaimRefusesSymlinkedLock(t *testing.T) {
	store := OwnershipStore{Dir: t.TempDir()}
	path := filepath.Join(store.Dir, "android-emulator-emulator-5558.claim")
	target := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.WriteFile(target, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path+".lock"); err != nil {
		t.Skipf("symlink: %v", err)
	}
	if _, ok, err := store.Claim("android-emulator", "emulator-5558"); err == nil || ok {
		t.Fatalf("Claim through a symlinked lock: ok=%v err=%v", ok, err)
	}
}
