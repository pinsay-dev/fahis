package android

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
)

// ADB wraps the adb binary with argument arrays, explicit device targeting,
// safe remote-shell quoting, and owned port-forward tracking.
type ADB struct {
	Path   string
	Runner Runner
	// Home is FAHIS_HOME: forwards this process creates are recorded under Home/run/forwards so a later session
	// can remove them if this process dies without cleaning up (ReclaimDeadForwards). "" -> nothing is recorded.
	Home  string
	wire  *wire // adb server protocol for FastShell; nil -> always the adb binary
	mu    sync.Mutex
	owned map[string]ownedForward // local spec -> forward this process created
	fwdMu sync.Mutex              // serializes forward create/remove with the ownership map and its records

	selfOnce sync.Once
	self     session.ProcessIdentity
	selfErr  error
}

// ADBOption configures an ADB at construction.
type ADBOption func(*ADB)

// WithHome sets the FAHIS_HOME under which forward ownership is persisted (see ADB.Home).
func WithHome(home string) ADBOption {
	return func(a *ADB) { a.Home = home }
}

// WithWireDialer makes FastShell talk to the adb server through d instead of the default TCP address.
func WithWireDialer(d func(ctx context.Context) (net.Conn, error)) ADBOption {
	return func(a *ADB) { a.wire = &wire{dial: d} }
}

// ownedForward is a forward this ADB instance created with --no-rebind.
type ownedForward struct {
	serial string
	remote string
}

// NewADB returns an ADB wrapper using path and r (defaulting to ExecRunner when r is nil).
func NewADB(path string, r Runner, opts ...ADBOption) *ADB {
	if r == nil {
		r = ExecRunner{}
	}
	a := &ADB{
		Path:   path,
		Runner: r,
		owned:  make(map[string]ownedForward),
	}
	if _, ok := r.(ExecRunner); ok {
		a.wire = defaultWire()
	}
	for _, o := range opts {
		o(a)
	}
	return a
}

// FindADB locates the adb binary using Fahis's lookup order:
// $FAHIS_HOME/android-sdk/platform-tools/adb (when FAHIS_HOME is unset: $HOME/.fahis/android-sdk, then
// <home>/.fahis/android-sdk, the managed SDK that `fahis doctor --fix` installs), $ANDROID_HOME/platform-tools/adb,
// $ANDROID_SDK_ROOT/platform-tools/adb, the OS default Android SDK path, and PATH.
func FindADB(env func(string) string, goos, home string) (string, error) {
	if env == nil {
		env = os.Getenv
	}
	bin := "adb"
	if goos == "windows" {
		bin = "adb.exe"
	}

	var candidates []string
	if v := env("FAHIS_HOME"); v != "" {
		candidates = append(candidates, filepath.Join(v, "android-sdk", "platform-tools", bin))
	} else {
		// Same order as config resolveHome: $HOME/.fahis, else the user home.
		if v := env("HOME"); v != "" {
			candidates = append(candidates, filepath.Join(v, ".fahis", "android-sdk", "platform-tools", bin))
		}
		if home != "" && home != env("HOME") {
			candidates = append(candidates, filepath.Join(home, ".fahis", "android-sdk", "platform-tools", bin))
		}
	}
	if v := env("ANDROID_HOME"); v != "" {
		candidates = append(candidates, filepath.Join(v, "platform-tools", bin))
	}
	if v := env("ANDROID_SDK_ROOT"); v != "" {
		candidates = append(candidates, filepath.Join(v, "platform-tools", bin))
	}

	switch goos {
	case "darwin":
		if home != "" {
			candidates = append(candidates, filepath.Join(home, "Library", "Android", "sdk", "platform-tools", bin))
		}
	case "linux":
		if home != "" {
			candidates = append(candidates, filepath.Join(home, "Android", "Sdk", "platform-tools", bin))
		}
	case "windows":
		if v := env("LOCALAPPDATA"); v != "" {
			candidates = append(candidates, filepath.Join(v, "Android", "Sdk", "platform-tools", bin))
		}
	}

	for _, p := range candidates {
		if isRegularFile(p) {
			return p, nil
		}
	}

	if p, err := exec.LookPath(bin); err == nil && isRegularFile(p) {
		return p, nil
	}

	return "", errcode.New(errcode.UnsupportedCapability, "adb not found")
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// Devices runs "adb devices -l" and parses the discovered devices.
func (a *ADB) Devices(ctx context.Context) ([]driver.Device, error) {
	out, err := a.run(ctx, "devices", []string{"devices", "-l"}, nil)
	if err != nil {
		return nil, err
	}
	return parseDevices(string(out)), nil
}

// GetState runs "adb -s <serial> get-state" and returns its trimmed output ("device" when connected).
func (a *ADB) GetState(ctx context.Context, serial string) (string, error) {
	out, err := a.run(ctx, "get-state", []string{"-s", serial, "get-state"}, nil)
	return strings.TrimSpace(string(out)), err
}

func parseDevices(output string) []driver.Device {
	var devices []driver.Device
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "List of devices attached") || strings.HasPrefix(line, "* ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		serial, state := fields[0], fields[1]
		dev := driver.Device{
			ID:       driver.DeviceID(serial),
			Platform: driver.Android,
			State:    state,
			Virtual:  isEmulatorSerial(serial),
		}
		for _, field := range fields[2:] {
			k, v, ok := strings.Cut(field, ":")
			if !ok {
				continue
			}
			switch k {
			case "model":
				dev.Model = v
			case "product":
				dev.Product = v
			case "transport_id":
				dev.Transport = v
			case "usb":
				if dev.Transport == "" {
					dev.Transport = v
				}
			}
		}
		devices = append(devices, dev)
	}
	return devices
}

func isEmulatorSerial(serial string) bool {
	rest, ok := strings.CutPrefix(serial, "emulator-")
	if !ok || rest == "" {
		return false
	}
	for i := 0; i < len(rest); i++ {
		if rest[i] < '0' || rest[i] > '9' {
			return false
		}
	}
	return true
}

// Shell runs a remote shell command on serial with each argument safely quoted.
func (a *ADB) Shell(ctx context.Context, serial string, args ...string) ([]byte, error) {
	return a.ShellStdin(ctx, serial, nil, args...)
}

func (a *ADB) hasWire() bool { return a.wire != nil }

// FastShell runs one device-shell command line. It uses the adb server protocol when available and falls
// back to `adb -s <serial> shell <cmdline>` otherwise; the output is the same either way.
func (a *ADB) FastShell(ctx context.Context, serial, cmdline string) ([]byte, error) {
	if strings.TrimSpace(serial) == "" {
		return nil, errcode.New(errcode.InvalidInput, "device serial is required")
	}
	if a.wire != nil {
		out, err := a.wire.shell(ctx, serial, cmdline)
		if !errors.Is(err, errWireUnavailable) {
			return out, err
		}
	}
	return a.runDevice(ctx, serial, []string{"shell", cmdline}, nil)
}

// WireShell runs one device-shell command line over the adb server protocol only. ok=false when the wire is
// not configured or is unavailable (disabled after a failure); it never falls back to a host adb process.
func (a *ADB) WireShell(ctx context.Context, serial, cmdline string) (out []byte, ok bool, err error) {
	if a == nil || a.wire == nil || strings.TrimSpace(serial) == "" {
		return nil, false, nil
	}
	out, err = a.wire.shell(ctx, serial, cmdline)
	if errors.Is(err, errWireUnavailable) {
		return nil, false, nil
	}
	return out, err == nil, err
}

// ShellStdin runs a remote shell command on serial with stdin and safely quoted arguments.
func (a *ADB) ShellStdin(ctx context.Context, serial string, stdin io.Reader, args ...string) ([]byte, error) {
	if len(args) == 0 {
		return nil, errcode.New(errcode.InvalidInput, "adb shell command is required")
	}
	return a.runDevice(ctx, serial, []string{"shell", joinRemote(args)}, stdin)
}

// ShellLine runs one device-shell command line exactly as given (no per-argument quoting): the device shell parses
// line itself, so a caller that quotes a value inside line (a URL with "&") gets it whole.
func (a *ADB) ShellLine(ctx context.Context, serial, line string) ([]byte, error) {
	if strings.TrimSpace(line) == "" {
		return nil, errcode.New(errcode.InvalidInput, "adb shell command is required")
	}
	return a.runDevice(ctx, serial, []string{"shell", line}, nil)
}

// Push copies the host file local to remote on serial ("adb -s SERIAL push local remote").
func (a *ADB) Push(ctx context.Context, serial, local, remote string) error {
	if strings.TrimSpace(local) == "" || strings.TrimSpace(remote) == "" {
		return errcode.New(errcode.InvalidInput, "adb push needs a local and a remote path")
	}
	_, err := a.runDevice(ctx, serial, []string{"push", local, remote}, nil)
	return err
}

// ExecOut runs "adb -s SERIAL exec-out" with safely quoted arguments.
func (a *ADB) ExecOut(ctx context.Context, serial string, args ...string) ([]byte, error) {
	if len(args) == 0 {
		return nil, errcode.New(errcode.InvalidInput, "adb exec-out command is required")
	}
	return a.runDevice(ctx, serial, []string{"exec-out", joinRemote(args)}, nil)
}

// Forward creates a port forward with "--no-rebind" (never taking over an existing local endpoint) and records
// ownership for cleanup (in memory, and under Home when set). A forward whose record cannot be written is removed
// again and the error returned.
func (a *ADB) Forward(ctx context.Context, serial, local, remote string) error {
	if strings.TrimSpace(local) == "" || strings.TrimSpace(remote) == "" {
		return errcode.New(errcode.InvalidInput, "forward local and remote specs are required")
	}
	if local == "tcp:0" {
		return errcode.New(errcode.InvalidInput, "use ForwardAny to let adb pick the local port")
	}
	a.fwdMu.Lock()
	defer a.fwdMu.Unlock()
	if _, err := a.runDevice(ctx, serial, []string{"forward", "--no-rebind", local, remote}, nil); err != nil {
		return err
	}
	if err := a.persistForward(serial, local, remote); err != nil {
		_, _ = a.runDevice(ctx, serial, []string{"forward", "--remove", local}, nil)
		return err
	}
	a.own(local, serial, remote)
	return nil
}

// ForwardAny forwards a loopback port that adb itself allocates ("forward --no-rebind tcp:0 REMOTE") to remote,
// records ownership of the exact mapping, and returns the local port adb printed.
func (a *ADB) ForwardAny(ctx context.Context, serial, remote string) (int, error) {
	if strings.TrimSpace(remote) == "" {
		return 0, errcode.New(errcode.InvalidInput, "forward remote spec is required")
	}
	a.fwdMu.Lock()
	defer a.fwdMu.Unlock()
	out, err := a.runDevice(ctx, serial, []string{"forward", "--no-rebind", "tcp:0", remote}, nil)
	if err != nil {
		return 0, err
	}
	port, convErr := strconv.Atoi(strings.TrimSpace(string(out)))
	if convErr != nil || port <= 0 || port > 65535 {
		return 0, errcode.New(errcode.DriverError, fmt.Sprintf("adb forward tcp:0 printed %q, not a port", strings.TrimSpace(string(out))))
	}
	local := fmt.Sprintf("tcp:%d", port)
	if err := a.persistForward(serial, local, remote); err != nil {
		_, _ = a.runDevice(ctx, serial, []string{"forward", "--remove", local}, nil)
		return 0, err
	}
	a.own(local, serial, remote)
	return port, nil
}

func (a *ADB) own(local, serial, remote string) {
	a.mu.Lock()
	if a.owned == nil {
		a.owned = make(map[string]ownedForward)
	}
	a.owned[local] = ownedForward{serial: serial, remote: remote}
	a.mu.Unlock()
}

// RemoveForward removes a port forward only if this ADB instance created it and "adb forward --list" still shows
// exactly that mapping (same serial, local and remote). A mapping that is already gone counts as removed. A mapping
// now held by someone else (another serial or remote on that local spec) is left in place, dropped from this
// instance's ownership, and reported as POLICY_DENIED. A failed removal keeps ownership so it can be retried.
func (a *ADB) RemoveForward(ctx context.Context, serial, local string) error {
	if strings.TrimSpace(serial) == "" || strings.TrimSpace(local) == "" {
		return errcode.New(errcode.InvalidInput, "serial and local forward spec are required")
	}
	a.fwdMu.Lock()
	defer a.fwdMu.Unlock()
	a.mu.Lock()
	fwd, ok := a.owned[local]
	a.mu.Unlock()
	if !ok || fwd.serial != serial {
		return errcode.New(errcode.PolicyDenied, fmt.Sprintf("forward %q is not owned by this process", local))
	}
	listed, err := a.listForwards(ctx)
	if err != nil {
		return err
	}
	m, found := listed[local]
	if !found {
		a.disown(serial, local)
		return nil
	}
	if m.serial != serial || m.remote != fwd.remote {
		a.disown(serial, local)
		return errcode.New(errcode.PolicyDenied, fmt.Sprintf("forward %q was replaced by another client; left in place", local))
	}
	if _, err := a.runDevice(ctx, serial, []string{"forward", "--remove", local}, nil); err != nil {
		return err
	}
	a.disown(serial, local)
	return nil
}

// disown forgets an owned forward and deletes its record.
func (a *ADB) disown(serial, local string) {
	a.mu.Lock()
	delete(a.owned, local)
	a.mu.Unlock()
	a.dropForwardRecord(serial, local)
}

// RemoveOwnedForwards removes every port forward created by this ADB instance.
func (a *ADB) RemoveOwnedForwards(ctx context.Context) error {
	type entry struct {
		local  string
		serial string
	}
	a.mu.Lock()
	list := make([]entry, 0, len(a.owned))
	for local, fwd := range a.owned {
		list = append(list, entry{local: local, serial: fwd.serial})
	}
	a.mu.Unlock()

	sort.Slice(list, func(i, j int) bool {
		return list[i].local < list[j].local
	})

	var errs []error
	for _, fwd := range list {
		if err := a.RemoveForward(ctx, fwd.serial, fwd.local); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Install installs an APK on serial with optional replace (-r) and grant (-g) flags.
func (a *ADB) Install(ctx context.Context, serial, apk string, replace, grant bool) error {
	if strings.TrimSpace(apk) == "" {
		return errcode.New(errcode.InvalidInput, "apk path is required")
	}
	args := []string{"install"}
	if replace {
		args = append(args, "-r")
	}
	if grant {
		args = append(args, "-g")
	}
	args = append(args, apk)
	_, err := a.runDevice(ctx, serial, args, nil)
	return err
}

// Uninstall removes pkg from serial ("adb -s SERIAL uninstall PKG"). Some adb versions report a failure on stdout
// with exit status 0 ("Failure [DELETE_FAILED_INTERNAL_ERROR]"): that is DRIVER_ERROR too.
func (a *ADB) Uninstall(ctx context.Context, serial, pkg string) error {
	if strings.TrimSpace(pkg) == "" {
		return errcode.New(errcode.InvalidInput, "package is required")
	}
	out, err := a.runDevice(ctx, serial, []string{"uninstall", pkg}, nil)
	if err != nil {
		return err
	}
	if s := strings.TrimSpace(string(out)); strings.Contains(s, "Failure") {
		return errcode.New(errcode.DriverError, fmt.Sprintf("adb uninstall %s: %s", pkg, s))
	}
	return nil
}

// StreamRunner is implemented by runners that can stream a program's stdout into w without buffering it.
// Implementations stop the program and return an error once more than limit bytes arrive.
type StreamRunner interface {
	Stream(ctx context.Context, name string, args []string, w io.Writer, limit int64) (stderr []byte, err error)
}

// ExecOutSHA256 streams "adb -s SERIAL exec-out ARGS..." through SHA-256 without buffering it and returns the
// lowercase hex digest and byte count. More than maxBytes bytes is RESOURCE_LIMIT.
func (a *ADB) ExecOutSHA256(ctx context.Context, serial string, maxBytes int64, args ...string) (string, int64, error) {
	if len(args) == 0 {
		return "", 0, errcode.New(errcode.InvalidInput, "adb exec-out command is required")
	}
	if strings.TrimSpace(serial) == "" {
		return "", 0, errcode.New(errcode.InvalidInput, "device serial is required")
	}
	if maxBytes <= 0 {
		return "", 0, errcode.New(errcode.InvalidInput, "maxBytes must be positive")
	}
	full := []string{"-s", serial, "exec-out", joinRemote(args)}
	h := sha256.New()
	cw := &countingWriter{w: h}
	r := a.Runner
	if r == nil {
		r = ExecRunner{}
	}
	if sr, ok := r.(StreamRunner); ok {
		stderr, err := sr.Stream(ctx, a.Path, full, cw, maxBytes)
		if cw.n > maxBytes {
			return "", cw.n, errcode.New(errcode.ResourceLimit, fmt.Sprintf("adb exec-out output exceeds %d bytes", maxBytes))
		}
		if err != nil {
			return "", cw.n, wrapADBErr(ctx, "exec-out", stderr, err)
		}
	} else {
		stdout, stderr, err := r.Run(ctx, a.Path, full, nil)
		if err != nil {
			return "", 0, wrapADBErr(ctx, "exec-out", stderr, err)
		}
		if int64(len(stdout)) > maxBytes {
			return "", int64(len(stdout)), errcode.New(errcode.ResourceLimit, fmt.Sprintf("adb exec-out output exceeds %d bytes", maxBytes))
		}
		_, _ = cw.Write(stdout)
	}
	return hex.EncodeToString(h.Sum(nil)), cw.n, nil
}

type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// GetProp reads a single Android system property from serial.
func (a *ADB) GetProp(ctx context.Context, serial, key string) (string, error) {
	if strings.TrimSpace(key) == "" {
		return "", errcode.New(errcode.InvalidInput, "property key is required")
	}
	out, err := a.Shell(ctx, serial, "getprop", key)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// QuoteRemote quotes a single argument for the Android remote POSIX shell.
// Non-empty strings composed solely of [A-Za-z0-9_./:=@%+,-] are returned unquoted.
func QuoteRemote(arg string) string {
	if arg == "" {
		return "''"
	}
	if isSafeRemoteArg(arg) {
		return arg
	}
	return "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
}

func isSafeRemoteArg(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z':
		case c >= 'a' && c <= 'z':
		case c >= '0' && c <= '9':
		case c == '_' || c == '.' || c == '/' || c == ':' || c == '=' || c == '@' || c == '%' || c == '+' || c == ',' || c == '-':
		default:
			return false
		}
	}
	return true
}

func joinRemote(args []string) string {
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = QuoteRemote(arg)
	}
	return strings.Join(quoted, " ")
}

func (a *ADB) runDevice(ctx context.Context, serial string, args []string, stdin io.Reader) ([]byte, error) {
	if strings.TrimSpace(serial) == "" {
		return nil, errcode.New(errcode.InvalidInput, "device serial is required")
	}
	subcmd := ""
	if len(args) > 0 {
		subcmd = args[0]
	}
	full := make([]string, 0, len(args)+2)
	full = append(full, "-s", serial)
	full = append(full, args...)
	return a.run(ctx, subcmd, full, stdin)
}

func (a *ADB) run(ctx context.Context, subcmd string, args []string, stdin io.Reader) ([]byte, error) {
	r := a.Runner
	if r == nil {
		r = ExecRunner{}
	}
	stdout, stderr, err := r.Run(ctx, a.Path, args, stdin)
	if err != nil {
		if e, ok := errcode.As(err); ok && e.Code != errcode.DriverError {
			return nil, err
		}
		return nil, wrapADBErr(ctx, subcmd, stderr, err)
	}
	return stdout, nil
}

func wrapADBErr(ctx context.Context, subcmd string, stderr []byte, err error) error {
	if !errors.Is(err, ErrNotStarted) && (errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded)) {
		return errcode.Wrap(errcode.ActionTimeout, fmt.Sprintf("adb %s: timed out", subcmd), err).WithOutcome(errcode.Unknown)
	}
	detail := strings.TrimSpace(string(stderr))
	msg := fmt.Sprintf("adb %s", subcmd)
	if detail != "" {
		msg = fmt.Sprintf("adb %s: %s", subcmd, detail)
	}
	return errcode.Wrap(errcode.DriverError, msg, err)
}
