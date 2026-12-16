package android

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
)

func firstFreeEvenPort(t *testing.T, skip ...int) int {
	t.Helper()
	skipped := make(map[int]bool, len(skip))
	for _, p := range skip {
		skipped[p] = true
	}
	for port := emulatorPortMin; port <= emulatorPortMax; port += 2 {
		if skipped[port] {
			continue
		}
		if isLoopbackPortFree(port) {
			return port
		}
	}
	t.Fatal("no free even port in 5554..5584")
	return 0
}

func TestEmulatorStartHeadlessAndHeaded(t *testing.T) {
	// Skip 5554 by listing it in adb devices; also skip any port currently bound on the host
	// by listing all busy ports prior to our expected port so port selection is deterministic.
	var adbLines strings.Builder
	adbLines.WriteString("List of devices attached\n")
	adbLines.WriteString("emulator-5554          device product:sdk model:sdk transport_id:1\n")

	wantPort := firstFreeEvenPort(t, 5554)
	for p := 5556; p < wantPort; p += 2 {
		fmt.Fprintf(&adbLines, "emulator-%d          device product:sdk model:sdk transport_id:2\n", p)
	}
	wantSerial := fmt.Sprintf("emulator-%d", wantPort)

	for _, tc := range []struct {
		name     string
		headed   bool
		managed  bool
		wantArgs []string
	}{
		{
			name:    "headless",
			headed:  false,
			managed: false,
			wantArgs: []string{
				"-avd", "Pixel_8",
				"-port", fmt.Sprintf("%d", wantPort),
				"-no-audio", "-no-boot-anim", "-no-window",
			},
		},
		{
			name:    "headed managed",
			headed:  true,
			managed: true,
			wantArgs: []string{
				"-avd", "Pixel_8",
				"-port", fmt.Sprintf("%d", wantPort),
				"-no-audio", "-no-boot-anim",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeRunner{
				results: []scriptedResult{
					{stdout: []byte("Medium_Phone_API_37.0\nPixel_8\n")},
					{stdout: []byte(adbLines.String())},
					{stdout: []byte(""), err: errors.New("exit status 1")},
					{stdout: []byte("0\n")},
					{stdout: []byte("1\n")},
					{stdout: []byte("Pixel_8\r\nOK\r\n")},
				},
			}
			child := startHelperChild(t)

			var gotBin string
			var gotArgs []string
			var gotEnv []string
			store := session.OwnershipStore{Dir: t.TempDir()}
			sdkRoot := filepath.Join(t.TempDir(), "android-sdk")
			emu := &Emulator{
				SDKRoot:      sdkRoot,
				ADB:          NewADB("adb", fake),
				Store:        store,
				Managed:      tc.managed,
				pollInterval: time.Millisecond,
				ports:        listensOn(child.Pid, wantPort),
				Launch: func(name string, args []string, env []string) (*os.Process, error) {
					gotBin = name
					gotArgs = append([]string(nil), args...)
					gotEnv = append([]string(nil), env...)
					return child, nil
				},
			}

			dev, err := emu.StartAVD(context.Background(), "Pixel_8", tc.headed, 5*time.Second)
			if err != nil {
				t.Fatalf("StartAVD: %v", err)
			}

			wantBase := "emulator"
			if runtime.GOOS == "windows" {
				wantBase = "emulator.exe"
			}
			wantBin := filepath.Join(sdkRoot, "emulator", wantBase)
			if gotBin != wantBin {
				t.Fatalf("binary = %q, want %q", gotBin, wantBin)
			}
			if !reflect.DeepEqual(gotArgs, tc.wantArgs) {
				t.Fatalf("argv = %q, want %q", gotArgs, tc.wantArgs)
			}
			for _, arg := range gotArgs {
				if arg == "-no-accel" || arg == "-accel" {
					t.Fatalf("unexpected acceleration flag in argv: %q", gotArgs)
				}
			}

			if tc.managed {
				wantAVDHome := "ANDROID_AVD_HOME=" + filepath.Join(sdkRoot, "avd")
				foundEnv := false
				for _, kv := range gotEnv {
					if kv == wantAVDHome {
						foundEnv = true
						break
					}
				}
				if !foundEnv {
					t.Fatalf("Managed=true did not set %q in env", wantAVDHome)
				}
			} else if len(gotEnv) != 0 {
				t.Fatalf("Managed=false set env unexpectedly (%d entries)", len(gotEnv))
			}

			if dev.ID != driver.DeviceID(wantSerial) || dev.Name != "Pixel_8" || !dev.Virtual || dev.Platform != driver.Android {
				t.Fatalf("unexpected device: %+v", dev)
			}

			rec, ok, err := store.Get(emulatorOwnershipKind, wantSerial)
			if err != nil || !ok {
				t.Fatalf("ownership record missing: ok=%v err=%v", ok, err)
			}
			if rec.Name != "Pixel_8" || rec.Process.PID != int32(child.Pid) || rec.Owner.PID != int32(os.Getpid()) || rec.ConsolePort != wantPort {
				t.Fatalf("unexpected ownership record: %+v", rec)
			}
		})
	}
}

func TestEmulatorStartUnknownAVD(t *testing.T) {
	fake := &fakeRunner{
		results: []scriptedResult{
			{stdout: []byte("Pixel_8\n")},
		},
	}
	started := false
	emu := &Emulator{
		SDKRoot: t.TempDir(),
		ADB:     NewADB("adb", fake),
		Store:   session.OwnershipStore{Dir: t.TempDir()},
		Launch: func(string, []string, []string) (*os.Process, error) {
			started = true
			return nil, errors.New("must not launch")
		},
	}

	_, err := emu.StartAVD(context.Background(), "Missing_AVD", false, time.Minute)
	if errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("unknown AVD code = %q, want %q", errcode.CodeOf(err), errcode.InvalidInput)
	}
	if started {
		t.Fatal("Start should not be called for unknown AVD")
	}
}

func TestEmulatorPortSkipsBoundPort(t *testing.T) {
	// Bind the first free even port on 127.0.0.1 and verify StartAVD skips it.
	p1 := firstFreeEvenPort(t)
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p1))
	if err != nil {
		t.Fatalf("listen %d: %v", p1, err)
	}
	defer ln.Close()

	wantPort := firstFreeEvenPort(t, p1)
	var adbLines strings.Builder
	adbLines.WriteString("List of devices attached\n")
	for p := emulatorPortMin; p < wantPort; p += 2 {
		if p == p1 {
			continue
		}
		fmt.Fprintf(&adbLines, "emulator-%d          device\n", p)
	}

	fake := &fakeRunner{
		results: []scriptedResult{
			{stdout: []byte("Pixel_8\n")},
			{stdout: []byte(adbLines.String())},
			{stdout: []byte("1\n")},
			{stdout: []byte("Pixel_8\r\nOK\r\n")},
		},
	}
	child := startHelperChild(t)
	emu := &Emulator{
		SDKRoot:      t.TempDir(),
		ADB:          NewADB("adb", fake),
		Store:        session.OwnershipStore{Dir: t.TempDir()},
		pollInterval: time.Millisecond,
		ports:        listensOn(child.Pid, wantPort),
		Launch:       func(string, []string, []string) (*os.Process, error) { return child, nil },
	}

	// Nothing here waits for the timeout; 1 s was too short for a slow Windows runner.
	dev, err := emu.StartAVD(context.Background(), "Pixel_8", false, time.Minute)
	if err != nil {
		t.Fatalf("StartAVD: %v", err)
	}
	wantSerial := fmt.Sprintf("emulator-%d", wantPort)
	if string(dev.ID) != wantSerial {
		t.Fatalf("selected serial = %q, want %q (bound port %d should be skipped)", dev.ID, wantSerial, p1)
	}
}

// expiringCtx is a parent context whose deadline the test ends by an event: Err() is DeadlineExceeded after
// expire(), so StartAVD reports its boot timeout exactly when the test chooses, independent of load.
type expiringCtx struct {
	context.Context
	done    chan struct{}
	once    sync.Once
	expired atomic.Bool
}

func newExpiringCtx() *expiringCtx {
	return &expiringCtx{Context: context.Background(), done: make(chan struct{})}
}
func (c *expiringCtx) Done() <-chan struct{} { return c.done }
func (c *expiringCtx) Err() error {
	if c.expired.Load() {
		return context.DeadlineExceeded
	}
	return nil
}
func (c *expiringCtx) expire() { c.once.Do(func() { c.expired.Store(true); close(c.done) }) }

func TestEmulatorStartTimeoutKillsAndDeletes(t *testing.T) {
	ctx := newExpiringCtx()
	wantPort := firstFreeEvenPort(t)
	wantSerial := fmt.Sprintf("emulator-%d", wantPort)
	fake := &emuFakeRunner{fn: func(_ context.Context, args []string) ([]byte, []byte, error) {
		switch {
		case len(args) == 1 && args[0] == "-list-avds":
			return []byte("Pixel_8\n"), nil, nil
		case len(args) == 2 && args[0] == "devices":
			return devicesBelow(wantPort), nil, nil
		case argsHave(args, "getprop"):
			ctx.expire()
			return []byte("0\n"), nil, nil
		case argsHave(args, "avd", "name"):
			return []byte("Pixel_8\r\nOK\r\n"), nil, nil
		}
		return nil, nil, nil
	}}
	store := session.OwnershipStore{Dir: t.TempDir()}
	child := startHelperChild(t)
	emu := &Emulator{
		SDKRoot:      t.TempDir(),
		ADB:          NewADB("adb", fake),
		Store:        store,
		pollInterval: 5 * time.Millisecond,
		stopTimeout:  2 * time.Second,
		stopPoll:     5 * time.Millisecond,
		ports:        listensOn(child.Pid, wantPort),
		Launch:       func(string, []string, []string) (*os.Process, error) { return child, nil },
	}

	_, err := emu.StartAVD(ctx, "Pixel_8", false, time.Minute)
	if errcode.CodeOf(err) != errcode.ActionTimeout {
		t.Fatalf("timeout code = %q, want %q (err=%v)", errcode.CodeOf(err), errcode.ActionTimeout, err)
	}
	if !fake.called([]string{"-s", wantSerial, "emu", "kill"}) {
		t.Fatalf("expected emu kill on %s in calls, got %v", wantSerial, fake.snapshot())
	}
	assertChildGone(t, child)
	assertNoRecordOrClaim(t, store, wantSerial)
}

func TestEmulatorStopNonOwnedDeniedAndForce(t *testing.T) {
	fake := &fakeRunner{}
	emu := &Emulator{
		SDKRoot: t.TempDir(),
		ADB:     NewADB("adb", fake),
		Store:   session.OwnershipStore{Dir: t.TempDir()},
	}

	err := emu.StopDevice(context.Background(), "emulator-5554", false)
	if errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("StopDevice non-owned code = %q, want %q", errcode.CodeOf(err), errcode.PolicyDenied)
	}
	if !strings.Contains(err.Error(), "device not started by fahis; use --force") {
		t.Fatalf("StopDevice non-owned msg = %q", err.Error())
	}
	if len(fake.calls) != 0 {
		t.Fatalf("StopDevice non-owned invoked adb: %+v", fake.calls)
	}

	if err := emu.StopDevice(context.Background(), "emulator-5554", true); err != nil {
		t.Fatalf("StopDevice force: %v", err)
	}
	wantKill := []string{"-s", "emulator-5554", "emu", "kill"}
	if len(fake.calls) != 1 || !reflect.DeepEqual(fake.calls[0].args, wantKill) {
		t.Fatalf("StopDevice force calls = %+v, want %q", fake.calls, wantKill)
	}
}

func TestEmulatorStaleRecordCleanupAndRecover(t *testing.T) {
	selfID, err := session.CurrentIdentity(int32(os.Getpid()))
	if err != nil {
		t.Fatalf("CurrentIdentity: %v", err)
	}
	staleID := selfID
	staleID.CreatedMs++

	store := session.OwnershipStore{Dir: t.TempDir()}
	if err := store.Put(session.Ownership{
		Kind:      emulatorOwnershipKind,
		Resource:  "emulator-5556",
		Name:      "Pixel_8",
		Process:   staleID,
		Owner:     selfID,
		StartedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("Put stale 5556: %v", err)
	}
	if err := store.Put(session.Ownership{
		Kind:      emulatorOwnershipKind,
		Resource:  "emulator-5558",
		Name:      "Pixel_8",
		Process:   staleID,
		Owner:     selfID,
		StartedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("Put stale 5558: %v", err)
	}
	if err := store.Put(session.Ownership{
		Kind:      emulatorOwnershipKind,
		Resource:  "emulator-5560",
		Name:      "Pixel_8",
		Process:   selfID,
		Owner:     selfID,
		StartedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("Put alive 5560: %v", err)
	}

	fake := &fakeRunner{}
	emu := &Emulator{
		SDKRoot: t.TempDir(),
		ADB:     NewADB("adb", fake),
		Store:   store,
	}

	// StopDevice on stale record deletes it without calling adb.
	if err := emu.StopDevice(context.Background(), "emulator-5556", false); err != nil {
		t.Fatalf("StopDevice stale: %v", err)
	}
	if len(fake.calls) != 0 {
		t.Fatalf("StopDevice stale invoked adb: %+v", fake.calls)
	}
	if _, ok, err := store.Get(emulatorOwnershipKind, "emulator-5556"); err != nil || ok {
		t.Fatalf("stale 5556 still present: ok=%v err=%v", ok, err)
	}

	// Recover deletes remaining stale records and keeps alive ones.
	removed, err := emu.Recover(context.Background())
	if err != nil {
		t.Fatalf("Recover: %v", err)
	}
	if !reflect.DeepEqual(removed, []string{"emulator-5558"}) {
		t.Fatalf("Recover removed = %q, want [emulator-5558]", removed)
	}
	if _, ok, err := store.Get(emulatorOwnershipKind, "emulator-5558"); err != nil || ok {
		t.Fatalf("stale 5558 still present: ok=%v err=%v", ok, err)
	}
	if _, ok, err := store.Get(emulatorOwnershipKind, "emulator-5560"); err != nil || !ok {
		t.Fatalf("alive 5560 should remain: ok=%v err=%v", ok, err)
	}
}
