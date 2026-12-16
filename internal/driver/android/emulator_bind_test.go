package android

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
)

const helperEnv = "FAHIS_ANDROID_TEST_HELPER"

// TestHelperProcess is not a real test: startHelperChild runs the test binary with it as a long-lived stand-in
// for an emulator process, so tests can kill and wait on a real child without touching real emulators.
func TestHelperProcess(t *testing.T) {
	if os.Getenv(helperEnv) != "sleep" {
		return
	}
	time.Sleep(2 * time.Minute)
	os.Exit(0)
}

// startHelperChild starts a stand-in emulator process, reaps it in the background, and kills it at cleanup.
func startHelperChild(t *testing.T) *os.Process {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$")
	cmd.Env = append(os.Environ(), helperEnv+"=sleep")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start helper child: %v", err)
	}
	go func() { _ = cmd.Wait() }()
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	// Wait until the process identity is readable.
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := session.CurrentIdentity(int32(cmd.Process.Pid)); err == nil {
			return cmd.Process
		}
		if time.Now().After(deadline) {
			t.Fatalf("helper child %d has no identity", cmd.Process.Pid)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func assertChildGone(t *testing.T, p *os.Process) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := session.CurrentIdentity(int32(p.Pid)); err != nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("child %d is still running", p.Pid)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func assertNoRecordOrClaim(t *testing.T, store session.OwnershipStore, serial string) {
	t.Helper()
	if _, ok, err := store.Get(emulatorOwnershipKind, serial); err != nil || ok {
		t.Fatalf("ownership record for %s: ok=%v err=%v, want none", serial, ok, err)
	}
	claims, _ := filepath.Glob(filepath.Join(store.Dir, "*.claim"))
	if len(claims) != 0 {
		t.Fatalf("claims left behind: %v", claims)
	}
}

// emuFakeRunner answers adb and emulator calls through fn and records them; safe for concurrent use.
type emuFakeRunner struct {
	mu    sync.Mutex
	calls [][]string
	fn    func(ctx context.Context, args []string) ([]byte, []byte, error)
}

func (f *emuFakeRunner) Run(ctx context.Context, _ string, args []string, _ io.Reader) ([]byte, []byte, error) {
	f.mu.Lock()
	f.calls = append(f.calls, append([]string(nil), args...))
	f.mu.Unlock()
	return f.fn(ctx, args)
}

func (f *emuFakeRunner) snapshot() [][]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]string(nil), f.calls...)
}

func (f *emuFakeRunner) called(want []string) bool {
	for _, c := range f.snapshot() {
		if reflect.DeepEqual(c, want) {
			return true
		}
	}
	return false
}

func (f *emuFakeRunner) count(pred func([]string) bool) int {
	n := 0
	for _, c := range f.snapshot() {
		if pred(c) {
			n++
		}
	}
	return n
}

func isEmuKill(args []string) bool { return argsHave(args, "emu", "kill") }

// argsHave reports whether args contains want as a contiguous run, or a single argument (a quoted remote shell
// command) contains the words of want joined by spaces.
func argsHave(args []string, want ...string) bool {
	for i := 0; i+len(want) <= len(args); i++ {
		if reflect.DeepEqual(args[i:i+len(want)], want) {
			return true
		}
	}
	joined := strings.Join(want, " ")
	for _, a := range args {
		if a == joined || strings.HasPrefix(a, joined+" ") {
			return true
		}
	}
	return false
}

// devicesBelow lists every even console port below port as busy, so port selection lands on port.
func devicesBelow(port int) []byte {
	var b strings.Builder
	b.WriteString("List of devices attached\n")
	for p := emulatorPortMin; p < port; p += 2 {
		fmt.Fprintf(&b, "emulator-%d          device\n", p)
	}
	return []byte(b.String())
}

func putLiveRecord(t *testing.T, store session.OwnershipStore, serial, avd string, port int, proc *os.Process) session.Ownership {
	t.Helper()
	procID, err := session.CurrentIdentity(int32(proc.Pid))
	if err != nil {
		t.Fatalf("CurrentIdentity(child): %v", err)
	}
	self, _ := session.CurrentIdentity(int32(os.Getpid()))
	rec := session.Ownership{Kind: emulatorOwnershipKind, Resource: serial, Name: avd, ConsolePort: port, Process: procID, Owner: self, StartedAt: time.Now().UTC()}
	if err := store.Put(rec); err != nil {
		t.Fatalf("Put: %v", err)
	}
	return rec
}

// Finding 2: the review's reproduction. A record for emulator-5556 copied to the emulator-5554 file name, with a
// live process identity, must not authorize "emu kill" on emulator-5554.
func TestEmulatorStopRefusesCopiedRecord(t *testing.T) {
	store := session.OwnershipStore{Dir: t.TempDir()}
	child := startHelperChild(t)
	putLiveRecord(t, store, "emulator-5556", "fahis-api-34", 5556, child)
	data, err := os.ReadFile(filepath.Join(store.Dir, "android-emulator-emulator-5556.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(store.Dir, "android-emulator-emulator-5554.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	fake := &emuFakeRunner{fn: func(context.Context, []string) ([]byte, []byte, error) {
		return []byte("fahis-api-34\r\nOK\r\n"), nil, nil
	}}
	emu := &Emulator{SDKRoot: t.TempDir(), ADB: NewADB("adb", fake), Store: store}

	err = emu.StopDevice(context.Background(), "emulator-5554", false)
	if errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("code = %v, want POLICY_DENIED (err=%v)", errcode.CodeOf(err), err)
	}
	if n := fake.count(isEmuKill); n != 0 {
		t.Fatalf("emu kill sent %d times: %v", n, fake.snapshot())
	}
}

// Finding 2: a record whose AVD differs from what the console on that port reports (e.g. another developer's AVD now
// listening there) is refused, and the record is kept.
func TestEmulatorStopRefusesRecordForAnotherAVD(t *testing.T) {
	store := session.OwnershipStore{Dir: t.TempDir()}
	child := startHelperChild(t)
	putLiveRecord(t, store, "emulator-5554", "fahis-api-34", 5554, child)
	fake := &emuFakeRunner{fn: func(_ context.Context, args []string) ([]byte, []byte, error) {
		if argsHave(args, "avd", "name") {
			return []byte("Pixel_8\r\nOK\r\n"), nil, nil
		}
		return nil, nil, nil
	}}
	emu := &Emulator{SDKRoot: t.TempDir(), ADB: NewADB("adb", fake), Store: store}

	err := emu.StopDevice(context.Background(), "emulator-5554", false)
	if errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("code = %v, want POLICY_DENIED (err=%v)", errcode.CodeOf(err), err)
	}
	if n := fake.count(isEmuKill); n != 0 {
		t.Fatalf("emu kill sent %d times: %v", n, fake.snapshot())
	}
	if _, ok, err := store.Get(emulatorOwnershipKind, "emulator-5554"); err != nil || !ok {
		t.Fatalf("record must be kept: ok=%v err=%v", ok, err)
	}
}

// Finding 2: a symlinked record is never trusted.
func TestEmulatorStopRefusesSymlinkedRecord(t *testing.T) {
	tmp := t.TempDir()
	elsewhere := session.OwnershipStore{Dir: filepath.Join(tmp, "elsewhere")}
	child := startHelperChild(t)
	putLiveRecord(t, elsewhere, "emulator-5554", "fahis-api-34", 5554, child)
	store := session.OwnershipStore{Dir: filepath.Join(tmp, "owned")}
	if err := os.MkdirAll(store.Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(elsewhere.Dir, "android-emulator-emulator-5554.json"), filepath.Join(store.Dir, "android-emulator-emulator-5554.json")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	fake := &emuFakeRunner{fn: func(context.Context, []string) ([]byte, []byte, error) {
		return []byte("fahis-api-34\r\nOK\r\n"), nil, nil
	}}
	emu := &Emulator{SDKRoot: t.TempDir(), ADB: NewADB("adb", fake), Store: store}

	err := emu.StopDevice(context.Background(), "emulator-5554", false)
	if errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("code = %v, want POLICY_DENIED (err=%v)", errcode.CodeOf(err), err)
	}
	if n := fake.count(isEmuKill); n != 0 {
		t.Fatalf("emu kill sent %d times: %v", n, fake.snapshot())
	}
}

// Finding 2: a console port claimed by another live Fahis process is skipped.
func TestEmulatorStartSkipsClaimedPort(t *testing.T) {
	claimed := firstFreeEvenPort(t)
	wantPort := firstFreeEvenPort(t, claimed)
	store := session.OwnershipStore{Dir: t.TempDir()}
	release, ok, err := store.Claim(emulatorOwnershipKind, fmt.Sprintf("emulator-%d", claimed))
	if err != nil || !ok {
		t.Fatalf("Claim: ok=%v err=%v", ok, err)
	}
	defer func() { _ = release() }()

	fake := &emuFakeRunner{fn: func(_ context.Context, args []string) ([]byte, []byte, error) {
		switch {
		case len(args) == 1 && args[0] == "-list-avds":
			return []byte("fahis-api-34\n"), nil, nil
		case len(args) == 2 && args[0] == "devices":
			var b strings.Builder
			b.WriteString("List of devices attached\n")
			for p := emulatorPortMin; p < wantPort; p += 2 {
				if p != claimed {
					fmt.Fprintf(&b, "emulator-%d          device\n", p)
				}
			}
			return []byte(b.String()), nil, nil
		case argsHave(args, "getprop"):
			return []byte("1\n"), nil, nil
		case argsHave(args, "avd", "name"):
			return []byte("fahis-api-34\r\nOK\r\n"), nil, nil
		}
		return nil, nil, nil
	}}
	child := startHelperChild(t)
	emu := &Emulator{SDKRoot: t.TempDir(), ADB: NewADB("adb", fake), Store: store, pollInterval: time.Millisecond,
		ports:  listensOn(child.Pid, wantPort),
		Launch: func(string, []string, []string) (*os.Process, error) { return child, nil }}
	dev, err := emu.StartAVD(context.Background(), "fahis-api-34", false, 5*time.Second)
	if err != nil {
		t.Fatalf("StartAVD: %v", err)
	}
	if want := fmt.Sprintf("emulator-%d", wantPort); string(dev.ID) != want {
		t.Fatalf("serial = %s, want %s (claimed port %d must be skipped)", dev.ID, want, claimed)
	}
	if _, err := os.Stat(filepath.Join(store.Dir, fmt.Sprintf("android-emulator-emulator-%d.claim", claimed))); err != nil {
		t.Fatalf("the other holder's claim must be untouched: %v", err)
	}
}

// Finding 2: boot success is not accepted when the console on the chosen port reports another AVD; the child
// just started is rolled back.
func TestEmulatorStartRefusesWrongAVDOnPort(t *testing.T) {
	wantPort := firstFreeEvenPort(t)
	serial := fmt.Sprintf("emulator-%d", wantPort)
	fake := &emuFakeRunner{fn: func(_ context.Context, args []string) ([]byte, []byte, error) {
		switch {
		case len(args) == 1 && args[0] == "-list-avds":
			return []byte("fahis-api-34\n"), nil, nil
		case len(args) == 2 && args[0] == "devices":
			return devicesBelow(wantPort), nil, nil
		case argsHave(args, "getprop"):
			return []byte("1\n"), nil, nil
		case argsHave(args, "avd", "name"):
			return []byte("Pixel_8\r\nOK\r\n"), nil, nil
		}
		return nil, nil, nil
	}}
	store := session.OwnershipStore{Dir: t.TempDir()}
	child := startHelperChild(t)
	emu := &Emulator{SDKRoot: t.TempDir(), ADB: NewADB("adb", fake), Store: store, pollInterval: time.Millisecond, stopPoll: 5 * time.Millisecond,
		Launch: func(string, []string, []string) (*os.Process, error) { return child, nil }}
	_, err := emu.StartAVD(context.Background(), "fahis-api-34", false, 5*time.Second)
	if errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("code = %v, want POLICY_DENIED (err=%v)", errcode.CodeOf(err), err)
	}
	if n := fake.count(isEmuKill); n != 0 {
		t.Fatalf("emu kill must not target %s, whose console reports another AVD: %v", serial, fake.snapshot())
	}
	assertChildGone(t, child)
	assertNoRecordOrClaim(t, store, serial)
}

// Finding 12: emu kill succeeds but the process does not exit. StopDevice must report an error and keep the record.
func TestEmulatorStopIgnoredKillKeepsRecord(t *testing.T) {
	store := session.OwnershipStore{Dir: t.TempDir()}
	child := startHelperChild(t)
	putLiveRecord(t, store, "emulator-5556", "fahis-api-34", 5556, child)
	fake := &emuFakeRunner{fn: func(_ context.Context, args []string) ([]byte, []byte, error) {
		if argsHave(args, "avd", "name") {
			return []byte("fahis-api-34\r\nOK\r\n"), nil, nil
		}
		return []byte("OK\r\n"), nil, nil // emu kill "succeeds" but nothing exits
	}}
	emu := &Emulator{SDKRoot: t.TempDir(), ADB: NewADB("adb", fake), Store: store, stopTimeout: 50 * time.Millisecond, stopPoll: 5 * time.Millisecond,
		ports: listensOn(child.Pid, 5556)}

	err := emu.StopDevice(context.Background(), "emulator-5556", false)
	if err == nil {
		t.Fatal("StopDevice returned nil while the process is still running")
	}
	if errcode.CodeOf(err) != errcode.ActionTimeout {
		t.Fatalf("code = %v, want ACTION_TIMEOUT (err=%v)", errcode.CodeOf(err), err)
	}
	if fake.count(isEmuKill) != 1 {
		t.Fatalf("want one emu kill, calls %v", fake.snapshot())
	}
	if _, ok, err := store.Get(emulatorOwnershipKind, "emulator-5556"); err != nil || !ok {
		t.Fatalf("record must survive while the process lives: ok=%v err=%v", ok, err)
	}

	// A cancelled stop is not a success either.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := emu.StopDevice(ctx, "emulator-5556", false); err == nil {
		t.Fatal("cancelled StopDevice returned nil")
	}
	if _, ok, _ := store.Get(emulatorOwnershipKind, "emulator-5556"); !ok {
		t.Fatal("record must survive a cancelled stop")
	}
}

// Finding 12: writing the ownership record fails after launch; the child just started is killed through its
// handle and no unverified serial is targeted.
func TestEmulatorStartOwnershipWriteFailureKillsChild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses directory permissions to make the record write fail")
	}
	wantPort := firstFreeEvenPort(t)
	store := session.OwnershipStore{Dir: t.TempDir()}
	t.Cleanup(func() { _ = os.Chmod(store.Dir, 0o700) })
	fake := &emuFakeRunner{fn: func(_ context.Context, args []string) ([]byte, []byte, error) {
		switch {
		case len(args) == 1 && args[0] == "-list-avds":
			return []byte("fahis-api-34\n"), nil, nil
		case len(args) == 2 && args[0] == "devices":
			return devicesBelow(wantPort), nil, nil
		}
		return nil, nil, nil
	}}
	child := startHelperChild(t)
	emu := &Emulator{SDKRoot: t.TempDir(), ADB: NewADB("adb", fake), Store: store, stopPoll: 5 * time.Millisecond,
		Launch: func(string, []string, []string) (*os.Process, error) {
			// The port claim is taken; now make the store unwritable so the ownership record cannot be written.
			if err := os.Chmod(store.Dir, 0o500); err != nil {
				return nil, err
			}
			return child, nil
		}}
	_, err := emu.StartAVD(context.Background(), "fahis-api-34", false, 5*time.Second)
	if err == nil {
		t.Fatal("StartAVD succeeded without an ownership record")
	}
	assertChildGone(t, child)
	if n := fake.count(isEmuKill); n != 0 {
		t.Fatalf("emu kill must not be sent on an unverified serial: %v", fake.snapshot())
	}
}

// Finding 13: an adb probe that blocks until its context ends. The boot timeout must bound it, return
// ACTION_TIMEOUT promptly, and clean up the child and the record.
func TestEmulatorBootTimeoutBoundsBlockingProbe(t *testing.T) {
	wantPort := firstFreeEvenPort(t)
	serial := fmt.Sprintf("emulator-%d", wantPort)
	fake := &emuFakeRunner{fn: func(ctx context.Context, args []string) ([]byte, []byte, error) {
		switch {
		case len(args) == 1 && args[0] == "-list-avds":
			return []byte("fahis-api-34\n"), nil, nil
		case len(args) == 2 && args[0] == "devices":
			return devicesBelow(wantPort), nil, nil
		case argsHave(args, "getprop"):
			select {
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			case <-time.After(60 * time.Second): // bound for code that never cancels the probe
				return nil, nil, errors.New("probe gave up")
			}
		case argsHave(args, "avd", "name"):
			return []byte("fahis-api-34\r\nOK\r\n"), nil, nil
		}
		return nil, nil, nil
	}}
	store := session.OwnershipStore{Dir: t.TempDir()}
	child := startHelperChild(t)
	var launched atomic.Bool
	emu := &Emulator{SDKRoot: t.TempDir(), ADB: NewADB("adb", fake), Store: store, pollInterval: time.Millisecond,
		stopTimeout: 2 * time.Second, stopPoll: 5 * time.Millisecond,
		Launch: func(string, []string, []string) (*os.Process, error) { launched.Store(true); return child, nil }}

	// The boot timeout covers the work before the launch too (ListAVDs, the port claim), and a loaded machine can spend it
	// all there: then nothing was launched, and the test tries again with more time.
	var elapsed, used time.Duration
	var err error
	for timeout := time.Second; ; timeout *= 4 {
		start := time.Now()
		_, err = emu.StartAVD(context.Background(), "fahis-api-34", false, timeout)
		elapsed = time.Since(start)
		if launched.Load() {
			used = timeout
			break
		}
		if timeout > 10*time.Second {
			t.Fatalf("the emulator was not launched within %s (err=%v)", timeout, err)
		}
	}
	if errcode.CodeOf(err) != errcode.ActionTimeout {
		t.Fatalf("code = %v, want ACTION_TIMEOUT (err=%v)", errcode.CodeOf(err), err)
	}
	if elapsed > used+30*time.Second { // the rollback takes seconds; the probe alone blocks for 60 s when nothing cancels it
		t.Fatalf("StartAVD took %s: the boot timeout did not cancel the probe", elapsed)
	}
	assertChildGone(t, child)
	assertNoRecordOrClaim(t, store, serial)
}
