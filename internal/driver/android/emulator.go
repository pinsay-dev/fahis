package android

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
)

const (
	emulatorOwnershipKind = "android-emulator"
	emulatorPortMin       = 5554
	emulatorPortMax       = 5584
	defaultBootTimeout    = 120 * time.Second
	defaultPollInterval   = time.Second
	defaultStopTimeout    = 30 * time.Second
	defaultStopPoll       = 200 * time.Millisecond
)

// Emulator manages headless and headed Android emulator lifecycle and ownership records (SPEC §4.1, §5.2).
type Emulator struct {
	SDKRoot string // emulator binary at SDKRoot/emulator/emulator(.exe)
	ADB     *ADB
	Store   session.OwnershipStore
	Managed bool // true when SDKRoot is $FAHIS_HOME/android-sdk: set ANDROID_AVD_HOME=SDKRoot/avd
	// Launch starts the emulator process and returns its handle, which StartAVD keeps to roll back the child it
	// just started (the handle cannot target a reused pid). The caller must reap the child. nil -> os/exec Start,
	// detached and reaped.
	Launch func(name string, args []string, env []string) (*os.Process, error)

	// Optional test hooks (zero values use production defaults).
	ports        portProver // proves the recorded process listens on the console port
	pollInterval time.Duration
	stopTimeout  time.Duration
	stopPoll     time.Duration
}

func (e *Emulator) binary() (string, error) {
	if strings.TrimSpace(e.SDKRoot) == "" {
		return "", errcode.New(errcode.InvalidInput, "android SDK root is required")
	}
	bin := "emulator"
	if runtime.GOOS == "windows" {
		bin = "emulator.exe"
	}
	return filepath.Join(e.SDKRoot, "emulator", bin), nil
}

func (e *Emulator) env() []string {
	if !e.Managed {
		return nil
	}
	avdHome := filepath.Join(e.SDKRoot, "avd")
	base := os.Environ()
	out := make([]string, 0, len(base)+1)
	replaced := false
	for _, kv := range base {
		if strings.HasPrefix(kv, "ANDROID_AVD_HOME=") {
			if !replaced {
				out = append(out, "ANDROID_AVD_HOME="+avdHome)
				replaced = true
			}
			continue
		}
		out = append(out, kv)
	}
	if !replaced {
		out = append(out, "ANDROID_AVD_HOME="+avdHome)
	}
	return out
}

func (e *Emulator) bootPollInterval() time.Duration {
	if e.pollInterval > 0 {
		return e.pollInterval
	}
	return defaultPollInterval
}

func (e *Emulator) exitWaitTimeout() time.Duration {
	if e.stopTimeout > 0 {
		return e.stopTimeout
	}
	return defaultStopTimeout
}

func (e *Emulator) exitPollInterval() time.Duration {
	if e.stopPoll > 0 {
		return e.stopPoll
	}
	return defaultStopPoll
}

func (e *Emulator) runEmulator(ctx context.Context, args []string) ([]byte, error) {
	bin, err := e.binary()
	if err != nil {
		return nil, err
	}
	if e.ADB != nil && e.ADB.Runner != nil {
		if _, isExec := e.ADB.Runner.(ExecRunner); !isExec {
			stdout, stderr, err := e.ADB.Runner.Run(ctx, bin, args, nil)
			if err != nil {
				return nil, wrapEmulatorErr(ctx, stderr, err)
			}
			return stdout, nil
		}
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	if env := e.env(); env != nil {
		cmd.Env = env
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, wrapEmulatorErr(ctx, stderr.Bytes(), err)
	}
	return stdout.Bytes(), nil
}

func wrapEmulatorErr(ctx context.Context, stderr []byte, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return errcode.Wrap(errcode.ActionTimeout, "emulator: timed out", err).WithOutcome(errcode.Unknown)
	}
	detail := strings.TrimSpace(string(stderr))
	msg := "emulator"
	if detail != "" {
		msg = "emulator: " + detail
	}
	return errcode.Wrap(errcode.DriverError, msg, err)
}

func startDetached(name string, args []string, env []string) (*os.Process, error) {
	cmd := exec.Command(name, args...)
	if len(env) > 0 {
		cmd.Env = env
	}
	detachCmd(cmd)
	if err := cmd.Start(); err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "start emulator", err)
	}
	// Reap the child process when it exits so it does not linger as a zombie.
	go func() {
		_ = cmd.Wait()
	}()
	return cmd.Process, nil
}

// ListAVDs runs `emulator -list-avds` and returns the available AVD names.
func (e *Emulator) ListAVDs(ctx context.Context) ([]string, error) {
	out, err := e.runEmulator(ctx, []string{"-list-avds"})
	if err != nil {
		return nil, err
	}
	var avds []string
	for _, rawLine := range strings.Split(string(out), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "INFO ") || strings.HasPrefix(line, "WARNING ") {
			continue
		}
		avds = append(avds, line)
	}
	return avds, nil
}

// StartAVD starts the named AVD headless (or headed when headed is true), records ownership, and waits until
// sys.boot_completed reports "1". timeout bounds the whole operation: every launch, discovery and probe call runs
// under one deadline context, and success is accepted only before that deadline and only after the recorded
// process is alive with its recorded start time and the console on the chosen port reports the requested AVD.
// The console port is reserved across Fahis processes with a claim file for the duration of the start. Any
// failure after launch rolls back the child just started (through its process handle when its binding cannot be
// verified) under its own bounded context; the ownership record is deleted only once the process is gone.
func (e *Emulator) StartAVD(ctx context.Context, name string, headed bool, timeout time.Duration) (driver.Device, error) {
	if strings.TrimSpace(name) == "" {
		return driver.Device{}, errcode.New(errcode.InvalidInput, "avd name is required")
	}
	if e.ADB == nil {
		return driver.Device{}, errcode.New(errcode.InvalidInput, "adb is required")
	}
	if timeout <= 0 {
		timeout = defaultBootTimeout
	}
	bootCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	timedOut := func() error {
		if err := ctx.Err(); err != nil && !errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		return errcode.New(errcode.ActionTimeout, fmt.Sprintf("emulator %s did not boot within %s", name, timeout)).WithOutcome(errcode.Unknown)
	}

	avds, err := e.ListAVDs(bootCtx)
	if err != nil {
		if bootCtx.Err() != nil {
			return driver.Device{}, timedOut()
		}
		return driver.Device{}, err
	}
	if !slices.Contains(avds, name) {
		return driver.Device{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("unknown avd %q", name))
	}

	port, release, err := e.reserveConsolePort(bootCtx)
	if err != nil {
		if bootCtx.Err() != nil {
			return driver.Device{}, timedOut()
		}
		return driver.Device{}, err
	}
	defer func() { _ = release() }()
	serial := fmt.Sprintf("emulator-%d", port)

	bin, err := e.binary()
	if err != nil {
		return driver.Device{}, err
	}
	args := []string{"-avd", name, "-port", strconv.Itoa(port), "-no-audio", "-no-boot-anim"}
	if !headed {
		args = append(args, "-no-window")
	}

	launch := e.Launch
	if launch == nil {
		launch = startDetached
	}
	if err := bootCtx.Err(); err != nil {
		return driver.Device{}, timedOut()
	}
	proc, err := launch(bin, args, e.env())
	if err != nil {
		return driver.Device{}, err
	}
	if proc == nil || proc.Pid <= 0 {
		return driver.Device{}, errcode.New(errcode.DriverError, "emulator launch returned no process")
	}

	ownerID, err := session.CurrentIdentity(int32(os.Getpid()))
	if err != nil {
		return driver.Device{}, errors.Join(errcode.Wrap(errcode.DriverError, "current process identity", err), e.rollback(nil, proc, session.ProcessIdentity{}))
	}
	procID, err := session.CurrentIdentity(int32(proc.Pid))
	if err != nil {
		return driver.Device{}, errors.Join(errcode.Wrap(errcode.DriverError, "emulator process identity", err), e.rollback(nil, proc, session.ProcessIdentity{}))
	}

	rec := session.Ownership{
		Kind:        emulatorOwnershipKind,
		Resource:    serial,
		Name:        name,
		ConsolePort: port,
		Process:     procID,
		Owner:       ownerID,
		StartedAt:   time.Now().UTC(),
	}
	if err := e.Store.Put(rec); err != nil {
		return driver.Device{}, errors.Join(errcode.Wrap(errcode.DriverError, "write emulator ownership record", err), e.rollback(nil, proc, procID))
	}

	pollInterval := e.bootPollInterval()
	for {
		val, err := e.ADB.GetProp(bootCtx, serial, "sys.boot_completed")
		if err == nil && val == "1" && bootCtx.Err() == nil {
			if err := e.verifyBinding(bootCtx, serial, rec); err != nil {
				if bootCtx.Err() != nil {
					err = timedOut()
				}
				return driver.Device{}, errors.Join(err, e.rollback(&rec, proc, procID))
			}
			if bootCtx.Err() == nil {
				return driver.Device{
					ID:       driver.DeviceID(serial),
					Platform: driver.Android,
					State:    "device",
					Name:     name,
					Virtual:  true,
				}, nil
			}
		}
		if bootCtx.Err() != nil {
			return driver.Device{}, errors.Join(timedOut(), e.rollback(&rec, proc, procID))
		}
		timer := time.NewTimer(pollInterval)
		select {
		case <-bootCtx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
}

// rollback stops the child StartAVD just launched under its own bounded context. When the ownership record exists
// and its binding verifies, it asks the console to exit first; otherwise (or if that does not end the process) it
// kills the child through its handle. The record is deleted only after the process is confirmed gone.
func (e *Emulator) rollback(rec *session.Ownership, proc *os.Process, procID session.ProcessIdentity) error {
	ctx, cancel := context.WithTimeout(context.Background(), e.exitWaitTimeout()+10*time.Second)
	defer cancel()
	if rec != nil && procID.Alive() {
		if err := e.verifyBinding(ctx, rec.Resource, *rec); err == nil {
			_, _ = e.ADB.runDevice(ctx, rec.Resource, []string{"emu", "kill"}, nil)
		}
	}
	if procID.PID == 0 || procID.Alive() {
		if err := proc.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			return errcode.Wrap(errcode.DriverError, fmt.Sprintf("kill emulator pid %d", proc.Pid), err)
		}
	}
	if procID.PID == 0 {
		// Identity unknown: the kill went to our own child's handle, which cannot target another process.
		return nil
	}
	if err := e.waitForExit(ctx, procID); err != nil {
		return err
	}
	if rec != nil {
		return e.Store.Delete(emulatorOwnershipKind, rec.Resource)
	}
	return nil
}

// verifyBinding checks that rec still describes the emulator answering on serial: serial is
// emulator-<recorded console port>, the recorded process is alive with its recorded start time, the OS shows that
// process listening on the console port (portProver: lsof, /proc or netstat), and the console reports the recorded
// AVD name. A live PID or a matching AVD name alone proves nothing: an unrelated process, or the same AVD launched by
// someone else on another port, is refused. Any mismatch, or a proof that cannot be made, is POLICY_DENIED.
func (e *Emulator) verifyBinding(ctx context.Context, serial string, rec session.Ownership) error {
	if rec.Resource != serial {
		return errcode.New(errcode.PolicyDenied, fmt.Sprintf("ownership record is for %s, not %s", rec.Resource, serial))
	}
	port := rec.ConsolePort
	if port == 0 {
		// Records written before consolePort existed: the serial names the port.
		p, err := strconv.Atoi(strings.TrimPrefix(serial, "emulator-"))
		if err != nil || !strings.HasPrefix(serial, "emulator-") {
			return errcode.New(errcode.PolicyDenied, fmt.Sprintf("cannot derive a console port from %s", serial))
		}
		port = p
	}
	if serial != fmt.Sprintf("emulator-%d", port) {
		return errcode.New(errcode.PolicyDenied, fmt.Sprintf("ownership record console port %d does not match %s", port, serial))
	}
	if !rec.Process.Alive() {
		return errcode.New(errcode.PolicyDenied, fmt.Sprintf("recorded emulator process %d is not running", rec.Process.PID))
	}
	if err := e.ports.verify(ctx, rec.Process.PID, port); err != nil {
		return err
	}
	out, err := e.ADB.runDevice(ctx, serial, []string{"emu", "avd", "name"}, nil)
	if err != nil {
		return err
	}
	got := parseAVDName(out)
	if got != rec.Name {
		return errcode.New(errcode.PolicyDenied, fmt.Sprintf("%s reports AVD %q, ownership record says %q", serial, got, rec.Name))
	}
	return nil
}

// parseAVDName returns the first line of "adb emu avd name" output that is not the console's "OK" status.
func parseAVDName(out []byte) string {
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line == "OK" {
			continue
		}
		return line
	}
	return ""
}

// reserveConsolePort picks the first even console port in 5554..5584 that adb does not list, that has no
// ownership record, whose claim this process wins, and that is free on loopback. The returned release drops the
// claim.
func (e *Emulator) reserveConsolePort(ctx context.Context) (int, func() error, error) {
	devices, err := e.ADB.Devices(ctx)
	if err != nil {
		return 0, nil, err
	}
	used := make(map[string]bool, len(devices))
	for _, dev := range devices {
		used[string(dev.ID)] = true
	}
	for port := emulatorPortMin; port <= emulatorPortMax; port += 2 {
		serial := fmt.Sprintf("emulator-%d", port)
		if used[serial] {
			continue
		}
		if _, exists, err := e.Store.Get(emulatorOwnershipKind, serial); err != nil || exists {
			continue
		}
		release, ok, err := e.Store.Claim(emulatorOwnershipKind, serial)
		if err != nil {
			return 0, nil, errcode.Wrap(errcode.DriverError, "reserve emulator console port", err)
		}
		if !ok {
			continue
		}
		if isLoopbackPortFree(port) {
			return port, release, nil
		}
		_ = release()
	}
	return 0, nil, errcode.New(errcode.ResourceLimit, "no free emulator console port in 5554..5584")
}

func isLoopbackPortFree(port int) bool {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
}

// StopDevice stops an emulator owned by Fahis, or a non-owned emulator when force is true. An owned emulator is
// stopped only after its record verifies (regular file, strict, for this serial) and its binding verifies (process
// alive with the recorded start time and proven to listen on the console port, console reports the recorded AVD);
// any mismatch is POLICY_DENIED and the
// record is kept. The record is deleted only once the process is confirmed gone; if it outlives the stop timeout,
// StopDevice returns an error and keeps the record. Stale records whose process is gone are deleted without a
// kill. The force contract (emu kill on an emulator-* serial with no record) is unchanged.
func (e *Emulator) StopDevice(ctx context.Context, serial string, force bool) error {
	if strings.TrimSpace(serial) == "" {
		return errcode.New(errcode.InvalidInput, "device serial is required")
	}
	if e.ADB == nil {
		return errcode.New(errcode.InvalidInput, "adb is required")
	}

	rec, ok, err := e.Store.Get(emulatorOwnershipKind, serial)
	if err != nil {
		return err
	}

	if ok {
		if !rec.Process.Alive() {
			return e.Store.Delete(emulatorOwnershipKind, serial)
		}
		if err := e.verifyBinding(ctx, serial, rec); err != nil {
			return err
		}
		if _, err := e.ADB.runDevice(ctx, serial, []string{"emu", "kill"}, nil); err != nil {
			if rec.Process.Alive() {
				return err
			}
		}
		if err := e.waitForExit(ctx, rec.Process); err != nil {
			return err
		}
		return e.Store.Delete(emulatorOwnershipKind, serial)
	}

	if !force {
		return errcode.New(errcode.PolicyDenied, "device not started by fahis; use --force")
	}
	if !strings.HasPrefix(serial, "emulator-") {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("cannot force-stop non-emulator serial %q", serial))
	}
	_, err = e.ADB.runDevice(ctx, serial, []string{"emu", "kill"}, nil)
	return err
}

// waitForExit polls until proc is gone. It returns ACTION_TIMEOUT (outcome unknown) when the process is still
// alive at the stop timeout or when ctx ends first.
func (e *Emulator) waitForExit(ctx context.Context, proc session.ProcessIdentity) error {
	deadline := time.Now().Add(e.exitWaitTimeout())
	poll := e.exitPollInterval()
	for proc.Alive() {
		if ctx.Err() != nil {
			return errcode.Wrap(errcode.ActionTimeout, fmt.Sprintf("emulator pid %d still running when the stop was cancelled", proc.PID), ctx.Err()).WithOutcome(errcode.Unknown)
		}
		if !time.Now().Before(deadline) {
			return errcode.New(errcode.ActionTimeout, fmt.Sprintf("emulator pid %d still running after %s", proc.PID, e.exitWaitTimeout())).WithOutcome(errcode.Unknown)
		}
		wait := poll
		if rem := time.Until(deadline); rem < wait {
			wait = rem
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
	return nil
}

// Recover removes ownership records whose emulator process is no longer alive and returns their resources.
func (e *Emulator) Recover(ctx context.Context) ([]string, error) {
	records, err := e.Store.List()
	if err != nil {
		return nil, err
	}
	var removed []string
	for _, rec := range records {
		if ctx.Err() != nil {
			return removed, ctx.Err()
		}
		if rec.Kind != emulatorOwnershipKind {
			continue
		}
		if !rec.Process.Alive() {
			if err := e.Store.Delete(rec.Kind, rec.Resource); err != nil {
				return removed, err
			}
			removed = append(removed, rec.Resource)
		}
	}
	return removed, nil
}
