package apple

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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

// portClaim is one reservation of a WDA port: the cross-process claim file (portclaim.go) and, once xcodebuild
// started, the process group it guards.
type portClaim struct {
	f    *os.File
	pgid int // 0 until the group exists
}

// reservedPorts are the WDA ports this process holds a claim on. A claim is released by the WDAProcess's Stop or,
// when its whole process group is gone without that Stop (another process reclaimed it, or a failed stop was
// recovered elsewhere), by the reaper.
var (
	portMu        sync.Mutex
	reservedPorts = map[int]*portClaim{}
	reaperRunning bool
	// claimReapInterval is how often the reaper looks for claims whose group is gone; a variable for tests.
	claimReapInterval = 2 * time.Second
)

// reapLocked releases every claim whose process group is known and gone. portMu must be held.
func reapLocked() {
	for p, c := range reservedPorts {
		if c.pgid > 0 && !groupAlive(c.pgid) {
			delete(reservedPorts, p)
			c.f.Close()
		}
	}
}

// reservePort claims p in this process and, through its claim file, against every other Fahis process. The
// error wraps ErrWDAPortTaken when another holder has it.
func reservePort(p int) (*portClaim, error) {
	portMu.Lock()
	defer portMu.Unlock()
	reapLocked()
	if _, ok := reservedPorts[p]; ok {
		return nil, errcode.Wrap(errcode.ResourceLimit, fmt.Sprintf("WDA port %d is in use by this process", p), ErrWDAPortTaken)
	}
	f, err := claimPort(p)
	if err != nil {
		return nil, errcode.Wrap(errcode.DriverError, fmt.Sprintf("claim WDA port %d", p), err)
	}
	if f == nil {
		return nil, errcode.Wrap(errcode.ResourceLimit, fmt.Sprintf("WDA port %d is claimed by another Fahis process", p), ErrWDAPortTaken)
	}
	c := &portClaim{f: f}
	reservedPorts[p] = c
	return c, nil
}

// claimGroup records the process group c guards and makes sure the reaper runs.
func claimGroup(c *portClaim, pgid int) {
	portMu.Lock()
	defer portMu.Unlock()
	c.pgid = pgid
	if !reaperRunning {
		reaperRunning = true
		go reapLoop()
	}
}

// reapLoop releases claims whose group is gone until no claim is left.
func reapLoop() {
	for {
		portMu.Lock()
		interval := claimReapInterval
		portMu.Unlock()
		time.Sleep(interval)
		portMu.Lock()
		reapLocked()
		if len(reservedPorts) == 0 {
			reaperRunning = false
			portMu.Unlock()
			return
		}
		portMu.Unlock()
	}
}

// releasePort releases c, but only while it is still p's claim: a claim the reaper already released, and a
// later claim on the same port, are left alone.
func releasePort(p int, c *portClaim) {
	portMu.Lock()
	defer portMu.Unlock()
	if c == nil || reservedPorts[p] != c {
		return
	}
	delete(reservedPorts, p)
	c.f.Close()
}

func portReserved(p int) bool {
	portMu.Lock()
	defer portMu.Unlock()
	reapLocked()
	_, ok := reservedPorts[p]
	return ok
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

// ErrWDANotStopped is in the chain of a StartWDA error whose cleanup could not stop the started process group:
// the group may still run, so whatever recorded it must be kept.
var ErrWDANotStopped = errors.New("the WDA process group could not be stopped")

// StartWDA starts WDA for the simulator udid on a loopback port and waits until /status is ready and provably
// belongs to the launched process. The destination must be an available Fahis simulator of platform p (checked
// first, nothing starts otherwise). The process runs in its own process group, listens on 127.0.0.1 only
// (USE_IP), writes its output to logPath (capped at 32 MiB) and outlives ctx; call Stop to end it. ready <= 0
// means 180 seconds. On a timeout, an exit, a cancellation or a failed ownership proof the whole group is stopped;
// when that stop fails the error wraps ErrWDANotStopped.
func StartWDA(ctx context.Context, b WDABuild, p driver.Platform, udid string, port int, logPath string, ready time.Duration) (*WDAProcess, error) {
	return StartWDAHook(ctx, b, p, udid, port, logPath, ready, nil)
}

// StartWDAHook is StartWDA with onStart, which (when not nil) runs with the new process group right after the
// process started and before the readiness wait, so the caller can record the group before anything can fail.
func StartWDAHook(ctx context.Context, b WDABuild, p driver.Platform, udid string, port int, logPath string, ready time.Duration, onStart func(pgid int)) (*WDAProcess, error) {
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
	claim, err := reservePort(port)
	if err != nil {
		return nil, err
	}
	started := false
	defer func() {
		if !started {
			releasePort(port, claim)
		}
	}()
	if c, err := net.DialTimeout("tcp", net.JoinHostPort(wdaLoopback, strconv.Itoa(port)), time.Second); err == nil {
		c.Close()
		return nil, errcode.Wrap(errcode.ResourceLimit, fmt.Sprintf("WDA port %d is in use", port), ErrWDAPortTaken)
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
	w := &WDAProcess{pgid: cmd.Process.Pid, port: port, logPath: logPath, done: make(chan struct{}), claim: claim}
	claimGroup(claim, w.pgid)
	go func() {
		_ = cmd.Wait()
		logf.Close()
		close(w.done)
	}()
	if onStart != nil {
		onStart(w.pgid)
	}
	fail := func(err error) (*WDAProcess, error) {
		if serr := w.Stop(); serr != nil {
			return nil, errcode.Wrap(errcode.DriverError, err.Error()+"; and "+serr.Error(), fmt.Errorf("%w: %w", ErrWDANotStopped, serr))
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
	lastWhy := "nothing listens"
	for {
		if exited() {
			return fail(errcode.New(errcode.DriverError, "WDA exited before it was ready:\n"+w.logTail()))
		}
		// Nothing is sent to the port until its listener is proven to be this simulator's: a WebDriverAgent
		// another process started there is never talked to.
		st, why, lerr := b.portListener(ctx, port, udid)
		if lerr != nil {
			return fail(lerr)
		}
		lastWhy = why
		switch st {
		case listenerForeign:
			return fail(errcode.Wrap(errcode.ResourceLimit, fmt.Sprintf("WDA port %d was taken by another process while WebDriverAgent started: %s", port, why), ErrWDAPortTaken))
		case listenerOurs:
			sctx, cancel := context.WithTimeout(ctx, 3*time.Second)
			s, serr := client.Status(sctx)
			cancel()
			if serr == nil && s.Ready {
				if exited() {
					return fail(errcode.New(errcode.DriverError, "WDA exited before it was ready:\n"+w.logTail()))
				}
				if err := b.VerifyOwnership(ctx, port, udid); err != nil {
					return fail(err)
				}
				return w, nil
			}
		}
		select {
		case <-w.done:
		case <-ctx.Done():
			return fail(errcode.Wrap(errcode.ActionTimeout, "starting WDA was cancelled", ctx.Err()))
		case <-deadline.C:
			return fail(errcode.New(errcode.ActionTimeout, fmt.Sprintf("WDA was not ready after %s (port %d: %s):\n%s", ready, port, lastWhy, w.logTail())))
		case <-tick.C:
		}
	}
}

// listenerState is what lsof and ps say about the listener of a WDA loopback port.
type listenerState int

const (
	listenerNone    listenerState = iota // nothing (provable) listens yet
	listenerOurs                         // exactly one listener, only on 127.0.0.1:port, running from /Devices/<udid>/
	listenerForeign                      // any other listener
)

// simulatorInPath finds the simulator UDID in a command line that runs from a simulator's data folder.
var simulatorInPath = regexp.MustCompile(`/Devices/([0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12})/`)

// portListener classifies the listener of the loopback port for udid with lsof and ps, without connecting to
// it. why says what was found, for messages.
func (b WDABuild) portListener(ctx context.Context, port int, udid string) (listenerState, string, error) {
	run := b.Run
	if run == nil {
		run = ExecRunner{}
	}
	out, _, err := run.Run(ctx, "lsof", []string{"-nP", "-a", "-iTCP:" + strconv.Itoa(port), "-sTCP:LISTEN", "-Fpn"}, nil)
	if err != nil {
		if e, ok := errcode.As(err); ok && e.Code == errcode.ResourceLimit {
			return listenerNone, "", e
		}
		if ctx.Err() != nil {
			return listenerNone, "", errcode.Wrap(errcode.ActionTimeout, "starting WDA was cancelled", ctx.Err())
		}
		if len(bytes.TrimSpace(out)) == 0 {
			return listenerNone, "lsof found no listener or failed", nil // lsof exits 1 when nothing listens
		}
	}
	pids := map[string]bool{}
	var pid string
	var addrs []string
	for _, l := range strings.Split(string(out), "\n") {
		l = strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(l, "p"):
			pid = l[1:]
			pids[pid] = true
		case strings.HasPrefix(l, "n"):
			addrs = append(addrs, l[1:])
		}
	}
	switch {
	case len(pids) == 0 && len(addrs) == 0:
		return listenerNone, "lsof found no listener or failed", nil
	case len(pids) != 1:
		return listenerForeign, fmt.Sprintf("%d listening processes, want exactly one", len(pids)), nil
	case len(addrs) == 0:
		return listenerNone, "lsof printed no listener address", nil
	}
	if n, err := strconv.Atoi(pid); err != nil || n < 1 {
		return listenerForeign, "lsof printed an invalid pid", nil
	}
	cmdline, _, err := run.Run(ctx, "ps", []string{"-o", "command=", "-p", pid}, nil)
	if err != nil {
		// The process may have exited since lsof ran: not proven ours, so wait.
		return listenerNone, "cannot read the listener's command line (pid " + pid + ")", nil
	}
	cmd := strings.TrimSpace(string(cmdline))
	who := "pid " + pid
	if m := simulatorInPath.FindStringSubmatch(cmd); m != nil {
		who += ", a process of simulator " + m[1]
	} else {
		who += ", " + clip(cmd, 80)
	}
	if !strings.Contains(cmd, "/Devices/"+udid+"/") {
		return listenerForeign, "the listener does not run from this simulator's data folder (" + who + ")", nil
	}
	want := net.JoinHostPort(wdaLoopback, strconv.Itoa(port))
	for _, a := range addrs {
		if a != want {
			return listenerForeign, "the listener address is " + clip(a, 80) + ", not " + want + " (" + who + ")", nil
		}
	}
	return listenerOurs, who, nil
}

// VerifyOwnership proves that the only listener on the loopback port is a process of the simulator udid: lsof
// must show exactly one listening pid, bound to 127.0.0.1:port (not * or another address), and its command line
// must run from that simulator's data folder (/Devices/<udid>/).
func (b WDABuild) VerifyOwnership(ctx context.Context, port int, udid string) error {
	st, why, err := b.portListener(ctx, port, udid)
	if err != nil {
		if e, ok := errcode.As(err); ok && e.Code == errcode.ResourceLimit {
			return e
		}
		why = "lsof found no listener or failed"
	}
	if err != nil || st != listenerOurs {
		return errcode.New(errcode.PolicyDenied, fmt.Sprintf("WDA readiness on port %d cannot be attributed to simulator %s: %s", port, udid, why))
	}
	return nil
}

// WDAProcess is a running xcodebuild test-without-building that hosts WDA.
type WDAProcess struct {
	pgid    int
	port    int
	logPath string
	done    chan struct{}
	claim   *portClaim // this WDA's port claim (released by Stop or the reaper)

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

// psInfo reads `ps -o pgid=,lstart=,command= -p <pid>`: the process group, the start time (lstart, its five
// fields joined by single spaces) and the command line (fields joined by single spaces). alive is false, with no
// error, when no process has that pid.
func psInfo(ctx context.Context, run Runner, pid int) (pgid int, lstart, command string, alive bool, err error) {
	out, _, err := run.Run(ctx, "ps", []string{"-o", "pgid=,lstart=,command=", "-p", strconv.Itoa(pid)}, nil)
	line := strings.TrimSpace(string(out))
	if err != nil {
		if line == "" && !errors.Is(err, exec.ErrNotFound) && ctx.Err() == nil {
			return 0, "", "", false, nil // ps exits 1 when no process has that pid
		}
		return 0, "", "", false, errcode.Wrap(errcode.DriverError, fmt.Sprintf("cannot read process %d", pid), err)
	}
	if line == "" {
		return 0, "", "", false, nil
	}
	f := strings.Fields(strings.SplitN(line, "\n", 2)[0])
	if len(f) < 7 {
		return 0, "", "", false, errcode.New(errcode.DriverError, fmt.Sprintf("cannot parse ps output for process %d", pid))
	}
	g, err := strconv.Atoi(f[0])
	if err != nil {
		return 0, "", "", false, errcode.New(errcode.DriverError, fmt.Sprintf("cannot parse the process group of process %d", pid))
	}
	return g, strings.Join(f[1:6], " "), strings.Join(f[6:], " "), true, nil
}

// Processes lists the Mac's processes: the command line of each pid. The apps of a simulator are among them.
func Processes(ctx context.Context, run Runner) (map[int]string, error) {
	out, _, err := run.Run(ctx, "ps", []string{"-axo", "pid=,command="}, nil)
	if err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "cannot list the processes", err)
	}
	all := map[int]string{}
	for line := range strings.Lines(string(out)) {
		id, cmd, _ := strings.Cut(strings.TrimSpace(line), " ")
		if pid, err := strconv.Atoi(id); err == nil {
			all[pid] = strings.TrimSpace(cmd)
		}
	}
	return all, nil
}

// RunsApp reports whether cmd, a command line, is the program of the app bundle at path (Simctl.AppPath), not one of the
// extensions inside the bundle.
func RunsApp(cmd, path string) bool {
	path = strings.TrimSuffix(path, "/")
	rest, ok := strings.CutPrefix(cmd, path+"/")
	if !ok || path == "" {
		return false
	}
	program, _, _ := strings.Cut(rest, " ")
	return program != "" && !strings.Contains(program, "/")
}

// ProcessStart returns the start time of process pid as ps prints it (lstart), for WDAGroupMatches.
func ProcessStart(ctx context.Context, run Runner, pid int) (string, error) {
	if pid <= 0 {
		return "", errcode.New(errcode.InvalidInput, "process id is not valid")
	}
	_, lstart, _, alive, err := psInfo(ctx, run, pid)
	if err != nil {
		return "", err
	}
	if !alive {
		return "", errcode.New(errcode.DriverError, fmt.Sprintf("process %d is not running", pid))
	}
	return lstart, nil
}

// hasArg reports whether cmd contains arg followed by a space or the end of cmd.
func hasArg(cmd, arg string) bool {
	for i := 0; ; {
		k := strings.Index(cmd[i:], arg)
		if k < 0 {
			return false
		}
		end := i + k + len(arg)
		if end == len(cmd) || cmd[end] == ' ' {
			return true
		}
		i = end
	}
}

// WDAGroupMatches reports whether pgid is a live WDA process group of the simulator udid that StartWDA started:
// the process pgid is alive and leads its group (its pgid is its pid), its command line is an xcodebuild
// test-without-building of the WDA project and the WebDriverAgentRunner scheme with -destination id=<udid> as a
// whole argument, and, when leaderStart is not empty, its start time equals leaderStart (a reused pid differs). A
// process that does not exist gives false and no error.
func WDAGroupMatches(ctx context.Context, run Runner, pgid int, udid, leaderStart string) (bool, error) {
	if pgid <= 0 || udid == "" {
		return false, nil
	}
	g, lstart, cmd, alive, err := psInfo(ctx, run, pgid)
	if err != nil || !alive {
		return false, err
	}
	return g == pgid &&
		strings.Contains(cmd, "xcodebuild") &&
		strings.Contains(cmd, " test-without-building") &&
		strings.Contains(cmd, wdaProject) &&
		hasArg(cmd, " -scheme WebDriverAgentRunner") &&
		hasArg(cmd, " -destination id="+udid) &&
		(leaderStart == "" || lstart == leaderStart), nil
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
			releasePort(w.port, w.claim)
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
		if portReserved(p) || portClaimedElsewhere(p) {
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
