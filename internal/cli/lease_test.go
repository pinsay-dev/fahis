package cli

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver/android/apktest"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
)

// TestCLILeaseHelperProcess holds a device lease in a separate process until told to release it.
func TestCLILeaseHelperProcess(t *testing.T) {
	if os.Getenv("FAHIS_CLI_LEASE_HELPER") != "1" {
		return
	}
	lease, err := session.LeaseStore{Dir: os.Getenv("FAHIS_CLI_LEASE_DIR")}.Acquire(os.Getenv("FAHIS_CLI_LEASE_DEVICE"), "sess_holder")
	if err != nil {
		fmt.Fprintf(os.Stderr, "helper acquire failed: %v\n", err)
		os.Exit(2)
	}
	fmt.Println("ACQUIRED")
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		if sc.Text() == "RELEASE" {
			break
		}
	}
	_ = lease.Release()
	os.Exit(0)
}

type countingRunner struct {
	mu    sync.Mutex
	calls []string
}

func (r *countingRunner) Run(_ context.Context, name string, args []string, _ io.Reader) ([]byte, []byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	if len(args) > 2 && args[2] == "install" {
		return []byte("Success\n"), nil, nil
	}
	return nil, nil, nil
}

func (r *countingRunner) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.calls)
}

// leaseCLIEnv makes a FAHIS_HOME with a fake adb binary and a config whose target is device.
func leaseCLIEnv(t *testing.T, device string) (home, cfg string, d deps, r *countingRunner) {
	t.Helper()
	isolateEnv(t)
	home = os.Getenv("FAHIS_HOME")
	adbPath := filepath.Join(home, "android-sdk", "platform-tools", "adb")
	if err := os.MkdirAll(filepath.Dir(adbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(adbPath, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg = writeConfig(t, `{
  "schemaVersion": 1,
  "allowedApps": ["com.example.allowed"],
  "targets": {
    "android-local": {"platform": "android", "device": "`+device+`", "app": "com.example.allowed"}
  }
}`)
	r = &countingRunner{}
	d = defaultDeps()
	d.runner = r
	d.goos = "darwin"
	return home, cfg, d, r
}

func holdLease(t *testing.T, dir, device string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestCLILeaseHelperProcess$")
	cmd.Env = append(os.Environ(),
		"FAHIS_CLI_LEASE_HELPER=1",
		"FAHIS_CLI_LEASE_DIR="+dir,
		"FAHIS_CLI_LEASE_DEVICE="+device,
	)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = fmt.Fprintln(stdin, "RELEASE")
		_ = stdin.Close()
		_ = cmd.Wait()
	})
	sc := bufio.NewScanner(stdout)
	if !sc.Scan() || sc.Text() != "ACQUIRED" {
		t.Fatalf("helper did not acquire the lease: %q", sc.Text())
	}
}

// Finding 5: CLI device mutations take the device lease; a device leased by another process (a live session) gets
// SESSION_BUSY (exit 4) and zero adb commands.
func TestCLIDeviceMutationsRespectLease(t *testing.T) {
	const device = "emulator-5580"
	home, cfg, d, r := leaseCLIEnv(t, device)
	apk := apktest.WriteAPK(t, apktest.BuildAXML("com.example.allowed", "1.0.0", 1, true))
	holdLease(t, session.LeaseDir(home), device)

	for _, args := range [][]string{
		{"app", "launch", "com.example.allowed"},
		{"app", "stop", "com.example.allowed"},
		{"app", "install", apk},
		{"device", "stop", device},
	} {
		var stdout, stderr bytes.Buffer
		code := execute(context.Background(), append(args, "--config", cfg, "--lang", "en", "--json"), &stdout, &stderr, d)
		if code != errcode.ExitCode(errcode.SessionBusy) {
			t.Fatalf("%v: exit %d, want %d; stdout=%s stderr=%s", args, code, errcode.ExitCode(errcode.SessionBusy), stdout.String(), stderr.String())
		}
		if !strings.Contains(stdout.String()+stderr.String(), string(errcode.SessionBusy)) {
			t.Fatalf("%v: output does not name SESSION_BUSY: stdout=%s stderr=%s", args, stdout.String(), stderr.String())
		}
	}
	if n := r.count(); n != 0 {
		t.Fatalf("adb ran %d times on a leased device: %v", n, r.calls)
	}
}

// Positive control: with no holder, the command runs and leaves the lease free.
func TestCLIDeviceMutationReleasesLease(t *testing.T) {
	const device = "emulator-5580"
	home, cfg, d, r := leaseCLIEnv(t, device)

	var stdout, stderr bytes.Buffer
	code := execute(context.Background(), []string{"app", "launch", "com.example.allowed", "--config", cfg, "--lang", "en"}, &stdout, &stderr, d)
	if code != errcode.ExitOK {
		t.Fatalf("exit %d; stderr=%s", code, stderr.String())
	}
	if r.count() == 0 {
		t.Fatal("adb did not run")
	}
	lease, err := session.LeaseStore{Dir: session.LeaseDir(home)}.Acquire(device, "sess_after")
	if err != nil {
		t.Fatalf("lease not released after the command: %v", err)
	}
	_ = lease.Release()

	// A target without a device serial cannot be leased.
	_, cfg2, d2, r2 := leaseCLIEnv(t, "")
	code = execute(context.Background(), []string{"app", "launch", "com.example.allowed", "--config", cfg2, "--lang", "en"}, &stdout, &stderr, d2)
	if code != errcode.ExitCode(errcode.InvalidInput) || r2.count() != 0 {
		t.Fatalf("empty device: exit %d, adb calls %d", code, r2.count())
	}
}

// device stop accepts --platform (QA-BUG-11): it passes flag parsing and reaches the stop logic (the lease check).
func TestDeviceStopAcceptsPlatform(t *testing.T) {
	const device = "emulator-5581"
	home, cfg, d, _ := leaseCLIEnv(t, device)
	holdLease(t, session.LeaseDir(home), device)

	var stdout, stderr bytes.Buffer
	code := execute(context.Background(), []string{"device", "stop", device, "--platform", "android", "--config", cfg, "--lang", "en", "--json"}, &stdout, &stderr, d)
	if code != errcode.ExitCode(errcode.SessionBusy) {
		t.Fatalf("exit %d, want SESSION_BUSY; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code = execute(context.Background(), []string{"device", "stop", device, "--platform", "palm", "--config", cfg, "--lang", "en"}, &stdout, &stderr, d)
	if code != errcode.ExitInvalidInput || !strings.Contains(stdout.String()+stderr.String(), "unsupported platform") {
		t.Fatalf("exit %d; out=%s err=%s", code, stdout.String(), stderr.String())
	}
}
