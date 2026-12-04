package session

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// TestLeaseHelperProcess is re-execed by TestLeaseContentionAcrossProcesses to hold a device lease in a child process.
func TestLeaseHelperProcess(t *testing.T) {
	if os.Getenv("FAHIS_LEASE_HELPER") != "1" {
		return
	}
	dir := os.Getenv("FAHIS_LEASE_DIR")
	device := os.Getenv("FAHIS_LEASE_DEVICE")
	sessionID := os.Getenv("FAHIS_LEASE_SESSION")

	store := LeaseStore{Dir: dir}
	lease, err := store.Acquire(device, sessionID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "helper acquire failed: %v\n", err)
		os.Exit(2)
	}
	fmt.Println("ACQUIRED")

	// Wait until parent closes stdin, then release cleanly.
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		if scanner.Text() == "RELEASE" {
			break
		}
	}
	if err := lease.Release(); err != nil {
		fmt.Fprintf(os.Stderr, "helper release failed: %v\n", err)
		os.Exit(3)
	}
	os.Exit(0)
}

func TestLeaseContentionAcrossProcesses(t *testing.T) {
	dir := t.TempDir()
	device := "emulator-5554"

	cmd := exec.Command(os.Args[0], "-test.run=^TestLeaseHelperProcess$")
	cmd.Env = append(os.Environ(),
		"FAHIS_LEASE_HELPER=1",
		"FAHIS_LEASE_DIR="+dir,
		"FAHIS_LEASE_DEVICE="+device,
		"FAHIS_LEASE_SESSION=sess_child",
	)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("stdin pipe: %v", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	var stderrBuf strings.Builder
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		t.Fatalf("start helper: %v", err)
	}
	defer func() {
		_ = stdin.Close()
		_ = cmd.Wait()
	}()

	// Wait for helper to print ACQUIRED.
	ready := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "ACQUIRED" {
				ready <- line
				return
			}
		}
		ready <- ""
	}()

	select {
	case line := <-ready:
		if line != "ACQUIRED" {
			t.Fatalf("helper exited before acquiring lease; stderr=%s", stderrBuf.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for helper to acquire lease")
	}

	// Parent must get SESSION_BUSY while child holds the OS lock.
	store := LeaseStore{Dir: dir}
	if _, err := store.Acquire(device, "sess_parent"); errcode.CodeOf(err) != errcode.SessionBusy {
		t.Fatalf("expected SESSION_BUSY while child holds lease, got %v", err)
	}

	// Tell child to release and exit.
	_, _ = fmt.Fprintln(stdin, "RELEASE")
	_ = stdin.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatalf("helper failed: %v (stderr=%s)", err, stderrBuf.String())
	}

	// Now parent can acquire the lease.
	lease, err := store.Acquire(device, "sess_parent")
	if err != nil {
		t.Fatalf("parent acquire after release: %v", err)
	}
	defer lease.Release()
	if lease.Record.SessionID != "sess_parent" || lease.Record.Device != device {
		t.Fatalf("unexpected lease record: %+v", lease.Record)
	}
}

func TestLeaseDeadOwnerRecovery(t *testing.T) {
	dir := t.TempDir()
	device := "emulator-5556"
	lockPath := filepath.Join(dir, device+".lock")

	// Write a stale lease record belonging to a dead owner (impossible start timestamp).
	dead := LeaseRecord{
		SessionID: "sess_dead",
		Owner: ProcessIdentity{
			PID:       int32(os.Getpid()),
			CreatedMs: 1, // mismatched CreatedMs: Alive() must be false even if PID exists
		},
		Device:     device,
		AcquiredAt: time.Now().Add(-time.Hour).UTC(),
	}
	data, err := json.Marshal(dead)
	if err != nil {
		t.Fatalf("marshal dead record: %v", err)
	}
	if err := os.WriteFile(lockPath, data, 0o600); err != nil {
		t.Fatalf("write dead record: %v", err)
	}

	store := LeaseStore{Dir: dir}
	lease, err := store.Acquire(device, "sess_recovered")
	if err != nil {
		t.Fatalf("acquire over dead owner: %v", err)
	}
	if !lease.Recovered {
		t.Fatalf("expected Recovered=true when taking over dead owner's lease")
	}
	if lease.Record.SessionID != "sess_recovered" {
		t.Fatalf("got sessionId %q, want sess_recovered", lease.Record.SessionID)
	}

	if err := lease.Release(); err != nil {
		t.Fatalf("release: %v", err)
	}
	assertLeaseFileReleased(t, lockPath)
}

// TestLeaseEmptyRecordIsFree checks the rule Windows release depends on: a lease file whose record is empty (as
// releaseLockedFile leaves it on Windows) is free, and Acquire takes it without reporting a recovery. It releases
// the first lease the Windows way (emptyLockedFile under the lock, then unlock and close), so it runs everywhere.
func TestLeaseEmptyRecordIsFree(t *testing.T) {
	dir := t.TempDir()
	device := "emulator-5558"
	lockPath := filepath.Join(dir, device+".lock")
	store := LeaseStore{Dir: dir}

	first, err := store.Acquire(device, "sess_first")
	if err != nil {
		t.Fatalf("first acquire: %v", err)
	}
	if err := emptyLockedFile(first.file); err != nil {
		t.Fatalf("empty lease file: %v", err)
	}
	if err := unlockFile(first.file); err != nil {
		t.Fatalf("unlock: %v", err)
	}
	if err := first.file.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	first.file = nil
	first.released = true

	info, err := os.Stat(lockPath)
	if err != nil || info.Size() != 0 {
		t.Fatalf("lease file after Windows-style release: info=%v err=%v, want an empty file", info, err)
	}

	second, err := store.Acquire(device, "sess_second")
	if err != nil {
		t.Fatalf("acquire over empty record: %v", err)
	}
	defer second.Release()
	if second.Recovered {
		t.Fatalf("empty record reported as recovered; it must count as free")
	}
	if second.Record.SessionID != "sess_second" {
		t.Fatalf("got sessionId %q, want sess_second", second.Record.SessionID)
	}
	// Read through the lease's own handle: on Windows another handle cannot read the locked byte range.
	data, err := readLockedFile(second.file)
	if err != nil || !strings.Contains(string(data), "sess_second") {
		t.Fatalf("lease file does not hold the new record: %q err=%v", data, err)
	}
}
