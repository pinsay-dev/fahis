package apple

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const (
	wdaLogLimit      = 32 << 20
	defaultWDAReady  = 180 * time.Second
	wdaPollInterval  = 500 * time.Millisecond
	failureTailLines = 40
	wdaGroupPoll     = 100 * time.Millisecond
	wdaLoopback      = "127.0.0.1"
)

// Process-group shutdown times; variables so tests can shorten them.
var (
	wdaStopGrace = 10 * time.Second // SIGTERM until SIGKILL
	wdaKillWait  = 5 * time.Second  // SIGKILL until the group is gone
)

// reservedPorts are the WDA ports of the live WDAProcess values of this process, so two launches never share one.
var (
	portMu        sync.Mutex
	reservedPorts = map[int]bool{}
)

func reservePort(p int) bool {
	portMu.Lock()
	defer portMu.Unlock()
	if reservedPorts[p] {
		return false
	}
	reservedPorts[p] = true
	return true
}

func releasePort(p int) {
	portMu.Lock()
	delete(reservedPorts, p)
	portMu.Unlock()
}

func portReserved(p int) bool {
	portMu.Lock()
	defer portMu.Unlock()
	return reservedPorts[p]
}

// WDABuild builds and starts WebDriverAgent from a locked source with xcodebuild.
type WDABuild struct {
	Run         Runner // runs xcodebuild builds, lsof and ps; ExecRunner when nil
	Sim         Simctl // resolves and authorizes the destination simulator in StartWDA
	ProjectDir  string // EnsureWDASource result
	DerivedData string // e.g. <cache>/wda/<version>/dd-<platform>

	// Command builds the xcodebuild process of StartWDA; exec.Command when nil (a test hook).
	Command func(name string, args ...string) *exec.Cmd
}

// Scheme returns the XCTest runner scheme of the WDA project for p.
func (b WDABuild) Scheme(p driver.Platform) (string, error) {
	switch p {
	case driver.IOS:
		return "WebDriverAgentRunner", nil
	case driver.TVOS:
		return "WebDriverAgentRunner_tvOS", nil
	}
	return "", errcode.New(errcode.InvalidInput, "WDA runs on ios or tvos, not "+string(p))
}

// Built reports whether BuildForTesting has produced the test bundle for p in b.DerivedData: a file
// Build/Products/<scheme>_<sdk>*.xctestrun, sdk iphonesimulator (ios) or appletvsimulator (tvos).
func (b WDABuild) Built(p driver.Platform) bool {
	scheme, err := b.Scheme(p)
	if err != nil || b.DerivedData == "" {
		return false
	}
	sdk := "iphonesimulator"
	if p == driver.TVOS {
		sdk = "appletvsimulator"
	}
	m, err := filepath.Glob(filepath.Join(b.DerivedData, "Build", "Products", scheme+"_"+sdk+"*.xctestrun"))
	if err != nil {
		return false
	}
	for _, f := range m {
		if st, err := os.Stat(f); err == nil && st.Mode().IsRegular() {
			return true
		}
	}
	return false
}

func (b WDABuild) args(verb string, p driver.Platform, udid string, extra ...string) ([]string, error) {
	scheme, err := b.Scheme(p)
	if err != nil {
		return nil, err
	}
	if err := checkUDID(udid); err != nil {
		return nil, err
	}
	if b.ProjectDir == "" || b.DerivedData == "" {
		return nil, errcode.New(errcode.InvalidInput, "WDA project and derived data directories are required")
	}
	args := []string{verb,
		"-project", filepath.Join(b.ProjectDir, wdaProject),
		"-scheme", scheme,
		"-destination", "id=" + udid,
		"-derivedDataPath", b.DerivedData,
	}
	return append(args, extra...), nil
}

// BuildForTesting builds the WDA runner for the simulator udid without code signing.
func (b WDABuild) BuildForTesting(ctx context.Context, p driver.Platform, udid string) error {
	args, err := b.args("build-for-testing", p, udid, "CODE_SIGNING_ALLOWED=NO")
	if err != nil {
		return err
	}
	run := b.Run
	if run == nil {
		run = ExecRunner{}
	}
	stdout, stderr, err := run.Run(ctx, "xcodebuild", args, nil)
	if err == nil {
		return nil
	}
	if e, ok := errcode.As(err); ok {
		return e
	}
	if ctx.Err() != nil {
		return errcode.Wrap(errcode.ActionTimeout, "WDA build was cancelled or timed out", err)
	}
	return errcode.Wrap(errcode.DriverError, "WDA build failed:\n"+failureReport(append(append([]byte{}, stdout...), stderr...)), err)
}

// failureReport is the last 40 lines of out, preceded by the first "error:" lines when they fall outside that tail
// (xcodebuild prints the cause, then pages of command lines).
func failureReport(out []byte) string {
	tail := tailLines(out, failureTailLines)
	var errs []string
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); strings.Contains(l, "error:") && !strings.Contains(tail, clip(l, 400)) && len(errs) < 5 {
			errs = append(errs, clip(l, 400))
		}
	}
	if len(errs) == 0 {
		return tail
	}
	return strings.Join(errs, "\n") + "\n...\n" + tail
}

// tailLines returns the last n non-empty lines of out, trimmed.
func tailLines(out []byte, n int) string {
	var lines []string
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimRight(l, " \t\r"); strings.TrimSpace(l) != "" {
			lines = append(lines, clip(l, 400))
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// limitWriter writes at most limit bytes and silently drops the rest, so the producer never blocks.
type limitWriter struct {
	w    io.Writer
	left int64
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if l.left <= 0 {
		return len(p), nil
	}
	n := int64(len(p))
	if n > l.left {
		n = l.left
	}
	_, err := l.w.Write(p[:n])
	l.left -= n
	if err != nil {
		return 0, err
	}
	return len(p), nil
}

// startArgs is the test-without-building command line: WDA listens on port of the loopback address only.
func (b WDABuild) startArgs(p driver.Platform, udid string, port int) ([]string, error) {
	return b.args("test-without-building", p, udid, "USE_PORT="+strconv.Itoa(port), "USE_IP="+wdaLoopback)
}

// wdaEnv is base without compiler variables and without any inherited USE_IP or USE_PORT, plus the loopback
// address and port WDA must use.
func wdaEnv(base []string, port int) []string {
	out := make([]string, 0, len(base)+2)
	for _, kv := range xcodebuildEnv(base) {
		if strings.HasPrefix(kv, "USE_IP=") || strings.HasPrefix(kv, "USE_PORT=") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "USE_IP="+wdaLoopback, "USE_PORT="+strconv.Itoa(port))
}

// authorizeDestination requires udid to be an available, Fahis-owned simulator of platform p.
func (b WDABuild) authorizeDestination(ctx context.Context, p driver.Platform, udid string) error {
	devs, err := b.Sim.Devices(ctx)
	if err != nil {
		return err
	}
	for _, d := range devs {
		if d.UDID != udid {
			continue
		}
		switch {
		case !d.Available:
			return errcode.New(errcode.PolicyDenied, fmt.Sprintf("simulator %q is not available", d.Name))
		case !strings.HasPrefix(d.Name, OwnedPrefix):
			return errcode.New(errcode.PolicyDenied, fmt.Sprintf("refusing to run WDA on simulator %q: Fahis only drives simulators named %s*", d.Name, OwnedPrefix))
		case d.Platform != p:
			return errcode.New(errcode.PolicyDenied, fmt.Sprintf("simulator %q is %s, not %s", d.Name, d.Platform, p))
		}
		return nil
	}
	return errcode.New(errcode.PolicyDenied, "simulator "+udid+" does not exist")
}

// StartWDA starts WDA for the simulator udid on a loopback port and waits until /status is ready and provably
// belongs to the launched process. The destination must be an available Fahis simulator of platform p (checked
// first, nothing starts otherwise). The process runs in its own process group, listens on 127.0.0.1 only
// (USE_IP), writes its output to logPath (capped at 32 MiB) and outlives ctx; call Stop to end it. ready <= 0
// means 180 seconds. On a timeout, an exit, a cancellation or a failed ownership proof the whole group is stopped.
func StartWDA(ctx context.Context, b WDABuild, p driver.Platform, udid string, port int, logPath string, ready time.Duration) (*WDAProcess, error) {
	if port < 1 || port > 65535 {
		return nil, errcode.New(errcode.InvalidInput, "WDA port is not valid")
	}
	if logPath == "" {
		return nil, errcode.New(errcode.InvalidInput, "a WDA log path is required")
	}
	if ready <= 0 {
		ready = defaultWDAReady
	}
	args, err := b.startArgs(p, udid, port)
	if err != nil {
		return nil, err
	}
	if err := b.authorizeDestination(ctx, p, udid); err != nil {
		return nil, err
	}
	if !reservePort(port) {
		return nil, errcode.New(errcode.ResourceLimit, fmt.Sprintf("WDA port %d is in use", port))
	}
	started := false
	defer func() {
		if !started {
			releasePort(port)
		}
	}()
	if c, err := net.DialTimeout("tcp", net.JoinHostPort(wdaLoopback, strconv.Itoa(port)), time.Second); err == nil {
		c.Close()
		return nil, errcode.New(errcode.ResourceLimit, fmt.Sprintf("WDA port %d is in use", port))
	}
	client, err := NewClient(fmt.Sprintf("http://%s:%d", wdaLoopback, port), &http.Client{Timeout: 3 * time.Second})
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "cannot create the WDA log directory", err)
	}
	logf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "cannot create the WDA log file", err)
	}
	command := b.Command
	if command == nil {
		command = exec.Command
	}
	cmd := command("xcodebuild", args...)
	cmd.Env = wdaEnv(os.Environ(), port)
	lw := &limitWriter{w: logf, left: wdaLogLimit}
	cmd.Stdout, cmd.Stderr = lw, lw
	if err := setProcessGroup(cmd); err != nil {
		logf.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		logf.Close()
		return nil, errcode.Wrap(errcode.DriverError, "cannot start xcodebuild", err)
	}
	started = true
	w := &WDAProcess{pgid: cmd.Process.Pid, port: port, logPath: logPath, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		logf.Close()
		close(w.done)
	}()
	fail := func(err error) (*WDAProcess, error) {
		if serr := w.Stop(); serr != nil {
			return nil, errcode.Wrap(errcode.DriverError, err.Error()+"; and "+serr.Error(), serr)
		}
		return nil, err
	}
	exited := func() bool {
		select {
		case <-w.done:
			return true
		default:
			return false
		}
	}

	deadline := time.NewTimer(ready)
	defer deadline.Stop()
	tick := time.NewTicker(wdaPollInterval)
	defer tick.Stop()
	for {
		if exited() {
			return fail(errcode.New(errcode.DriverError, "WDA exited before it was ready:\n"+w.logTail()))
		}
		sctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		st, serr := client.Status(sctx)
		cancel()
		if serr == nil && st.Ready {
			if exited() {
				return fail(errcode.New(errcode.DriverError, "WDA exited before it was ready:\n"+w.logTail()))
			}
			if err := b.verifyOwnership(ctx, port, udid); err != nil {
				return fail(err)
			}
			return w, nil
		}
		select {
		case <-w.done:
		case <-ctx.Done():
			return fail(errcode.Wrap(errcode.ActionTimeout, "starting WDA was cancelled", ctx.Err()))
		case <-deadline.C:
			return fail(errcode.New(errcode.ActionTimeout, fmt.Sprintf("WDA was not ready after %s:\n%s", ready, w.logTail())))
		case <-tick.C:
		}
	}
}

// verifyOwnership proves that the only listener on the loopback port is a process of the simulator udid: lsof
// must show exactly one listening pid, bound to 127.0.0.1:port (not * or another address), and its command line
// must run from that simulator's data folder (/Devices/<udid>/).
func (b WDABuild) verifyOwnership(ctx context.Context, port int, udid string) error {
	run := b.Run
	if run == nil {
		run = ExecRunner{}
	}
	deny := func(why string) error {
		return errcode.New(errcode.PolicyDenied, fmt.Sprintf("WDA readiness on port %d cannot be attributed to simulator %s: %s", port, udid, why))
	}
	out, _, err := run.Run(ctx, "lsof", []string{"-nP", "-a", "-iTCP:" + strconv.Itoa(port), "-sTCP:LISTEN", "-Fpn"}, nil)
	if err != nil {
		if e, ok := errcode.As(err); ok && e.Code == errcode.ResourceLimit {
			return e
		}
		return deny("lsof found no listener or failed")
	}
	pids := map[string]bool{}
	var pid string
	seenAddr := false
	want := net.JoinHostPort(wdaLoopback, strconv.Itoa(port))
	for _, l := range strings.Split(string(out), "\n") {
		l = strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(l, "p"):
			pid = l[1:]
			pids[pid] = true
		case strings.HasPrefix(l, "n"):
			if l[1:] != want {
				return deny("the listener address is " + clip(l[1:], 80) + ", not " + want)
			}
			seenAddr = true
		}
	}
	if !seenAddr {
		return deny("lsof printed no listener address")
	}
	if len(pids) != 1 {
		return deny(fmt.Sprintf("%d listening processes, want exactly one", len(pids)))
	}
	if n, err := strconv.Atoi(pid); err != nil || n < 1 {
		return deny("lsof printed an invalid pid")
	}
	cmdline, _, err := run.Run(ctx, "ps", []string{"-o", "command=", "-p", pid}, nil)
	if err != nil {
		return deny("cannot read the listener's command line")
	}
	if !strings.Contains(string(cmdline), "/Devices/"+udid+"/") {
		return deny("the listener does not run from this simulator's data folder")
	}
	return nil
}

// WDAProcess is a running xcodebuild test-without-building that hosts WDA.
type WDAProcess struct {
	pgid    int
	port    int
	logPath string
	done    chan struct{}

	stopOnce sync.Once
	stopErr  error
}

func (w *WDAProcess) logTail() string {
	b, err := os.ReadFile(w.logPath)
	if err != nil {
		return ""
	}
	if len(b) > 1<<20 {
		b = b[len(b)-1<<20:]
	}
	return tailLines(b, failureTailLines)
}

// BaseURL is the WDA address, for NewClient.
func (w *WDAProcess) BaseURL() string { return fmt.Sprintf("http://127.0.0.1:%d", w.port) }

// PGID is the process group (and group leader pid) of the xcodebuild that hosts WDA.
func (w *WDAProcess) PGID() int { return w.pgid }

// Port is the loopback port WDA listens on.
func (w *WDAProcess) Port() int { return w.port }

// WDAGroupMatches reports whether the process pgid (the leader of a WDA process group) is alive and its command line
// (ps -o command= -p <pgid>) is an xcodebuild test-without-building for the simulator udid. A process that does not
// exist gives false and no error.
func WDAGroupMatches(ctx context.Context, run Runner, pgid int, udid string) (bool, error) {
	if pgid <= 0 || udid == "" {
		return false, nil
	}
	out, _, err := run.Run(ctx, "ps", []string{"-o", "command=", "-p", strconv.Itoa(pgid)}, nil)
	cmdline := strings.TrimSpace(string(out))
	if err != nil {
		if cmdline == "" && !errors.Is(err, exec.ErrNotFound) && ctx.Err() == nil {
			return false, nil // ps exits 1 when no process has that pid
		}
		return false, errcode.Wrap(errcode.DriverError, fmt.Sprintf("cannot read the command line of process %d", pgid), err)
	}
	return strings.Contains(cmdline, "xcodebuild") && strings.Contains(cmdline, "test-without-building") &&
		strings.Contains(cmdline, "id="+udid), nil
}

// Stop ends the whole process group: SIGTERM, then 10 seconds of polling the group (not only the parent), then
// SIGKILL and up to 5 more seconds until no member is left. A group that survives gives a DriverError. It is
// idempotent and frees the port.
func (w *WDAProcess) Stop() error {
	if w == nil || w.pgid <= 0 {
		return nil
	}
	w.stopOnce.Do(func() {
		w.stopErr = stopGroup(w.pgid)
		if w.stopErr == nil {
			select {
			case <-w.done:
			case <-time.After(wdaKillWait):
			}
			releasePort(w.port)
		}
	})
	return w.stopErr
}

func waitGroupGone(pgid int, d time.Duration) bool {
	end := time.Now().Add(d)
	for {
		if !groupAlive(pgid) {
			return true
		}
		if !time.Now().Before(end) {
			return false
		}
		time.Sleep(wdaGroupPoll)
	}
}

func stopGroup(pgid int) error {
	if !groupAlive(pgid) {
		return nil
	}
	if err := termGroup(pgid); err != nil {
		return err
	}
	if waitGroupGone(pgid, wdaStopGrace) {
		return nil
	}
	if err := killGroup(pgid); err != nil {
		return err
	}
	if waitGroupGone(pgid, wdaKillWait) {
		return nil
	}
	return errcode.New(errcode.DriverError, fmt.Sprintf("WDA process group %d is still alive after SIGKILL", pgid))
}

// FreePort returns the first port in lo..hi that 127.0.0.1 can listen on.
func FreePort(lo, hi int) (int, error) {
	if lo < 1 || hi > 65535 || lo > hi {
		return 0, errcode.New(errcode.InvalidInput, "port range is not valid")
	}
	for p := lo; p <= hi; p++ {
		if portReserved(p) {
			continue
		}
		l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(p))
		if err == nil {
			l.Close()
			return p, nil
		}
	}
	return 0, errcode.New(errcode.ResourceLimit, fmt.Sprintf("no free loopback port in %d-%d", lo, hi))
}
