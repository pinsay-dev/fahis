//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	gomcp "github.com/mark3labs/mcp-go/mcp"

	"github.com/pinsay-dev/fahis/internal/config"
	fahismcp "github.com/pinsay-dev/fahis/internal/mcp"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/target"
)

const (
	recoveryIMEPkg = "dev.pinsay.fahis.ime"
	uia2Marker     = "io.appium.uiautomator2"
)

// recoveryEnv is one crash-recovery scenario: a built fahis binary, a config targeting the Flutter demo and a
// FAHIS_HOME kept for the whole test.
type recoveryEnv struct {
	t   *testing.T
	ctx context.Context
	adb interface {
		Shell(ctx context.Context, serial string, args ...string) ([]byte, error)
	}
	adbPath string
	serial  string
	bin     string
	cfgPath string
	home    string
}

// fahisProc is a running `fahis mcp` child driven as an MCP agent over its stdio.
type fahisProc struct {
	cmd   *exec.Cmd
	agent *mcpAgent
	stdin io.WriteCloser
}

func newRecoveryEnv(t *testing.T) *recoveryEnv {
	t.Helper()
	adb, userHome := setupADB(t)
	serial := requireSerial(t, adb)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	t.Cleanup(cancel)
	if _, err := adb.Shell(ctx, serial, "pm", "path", flutterDemoPkg); err != nil {
		t.Fatalf("the Flutter demo (%s) is not installed on %s", flutterDemoPkg, serial)
	}
	apk, err := os.ReadFile(imeAPK(t))
	if err != nil {
		t.Fatalf("read IME APK: %v", err)
	}

	root := repoRoot(t)
	bin := filepath.Join(t.TempDir(), "fahis")
	build := exec.CommandContext(ctx, "go", "build", "-o", bin, "./cmd/fahis")
	build.Dir = root
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build fahis: %v\n%s", err, out)
	}

	home := t.TempDir()
	cacheDir := uia2CacheDir(t, userHome)
	if err := os.Symlink(cacheDir, filepath.Join(home, "cache")); err != nil {
		t.Fatalf("symlink cache: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(cacheDir, "ime"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target.DefaultIMEAPK(home), apk, 0o644); err != nil {
		t.Fatalf("write IME APK: %v", err)
	}

	cfg := config.Defaults()
	cfg.ArtifactsDir = filepath.Join(home, "artifacts")
	cfg.Targets = map[string]config.Target{"demo": {Platform: "android", Device: serial, App: flutterDemoPkg}}
	cfg.AllowedApps = []string{flutterDemoPkg}
	cfg.Privacy.Screenshots = "off"
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(t.TempDir(), "fahis.config.json")
	if err := os.WriteFile(cfgPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return &recoveryEnv{t: t, ctx: ctx, adb: adb, adbPath: adb.Path, serial: serial, bin: bin, cfgPath: cfgPath, home: home}
}

func (e *recoveryEnv) shell(args ...string) string {
	e.t.Helper()
	out, err := e.adb.Shell(e.ctx, e.serial, args...)
	if err != nil {
		e.t.Fatalf("adb shell %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

func (e *recoveryEnv) defaultIME() string {
	e.t.Helper()
	return e.shell("settings", "get", "secure", "default_input_method")
}

// forwards returns the `adb forward --list` lines of the serial.
func (e *recoveryEnv) forwards() []string {
	e.t.Helper()
	out, err := exec.CommandContext(e.ctx, e.adbPath, "forward", "--list").Output()
	if err != nil {
		e.t.Fatalf("adb forward --list: %v", err)
	}
	var lines []string
	for _, l := range strings.Split(string(out), "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, e.serial+" ") {
			lines = append(lines, l)
		}
	}
	return lines
}

// uia2Procs returns the device processes that belong to the UIA2 instrumentation.
func (e *recoveryEnv) uia2Procs() []string {
	e.t.Helper()
	out, err := e.adb.Shell(e.ctx, e.serial, "ps", "-A", "-o", "PID,ARGS")
	if err != nil {
		e.t.Fatalf("adb shell ps: %v", err)
	}
	var procs []string
	for _, l := range strings.Split(string(out), "\n") {
		if strings.Contains(l, uia2Marker) {
			procs = append(procs, strings.TrimSpace(l))
		}
	}
	return procs
}

// removeForwards removes every forward of the serial that is not in known (the ones a test left behind).
func (e *recoveryEnv) removeForwards(known map[string]bool) {
	for _, l := range e.forwards() {
		if known[l] {
			continue
		}
		if f := strings.Fields(l); len(f) >= 2 && strings.HasPrefix(f[1], "tcp:") {
			_ = exec.Command(e.adbPath, "-s", e.serial, "forward", "--remove", f[1]).Run()
		}
	}
}

// start launches `fahis mcp` with FAHIS_HOME pinned (everything else inherited) and initializes an MCP client.
func (e *recoveryEnv) start() *fahisProc {
	e.t.Helper()
	cmd := exec.Command(e.bin, "--config", e.cfgPath, "mcp")
	cmd.Env = append(os.Environ(), "FAHIS_HOME="+e.home)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		e.t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		e.t.Fatal(err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		e.t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		e.t.Fatalf("start fahis mcp: %v", err)
	}
	go func() { _, _ = io.Copy(io.Discard, stderr) }()
	c := client.NewClient(transport.NewIO(stdout, stdin, io.NopCloser(strings.NewReader(""))))
	if err := c.Start(e.ctx); err != nil {
		e.t.Fatalf("mcp client start: %v", err)
	}
	if _, err := c.Initialize(e.ctx, gomcp.InitializeRequest{Params: gomcp.InitializeParams{
		ProtocolVersion: fahismcp.ProtocolVersion, ClientInfo: gomcp.Implementation{Name: "recovery-e2e", Version: "0"},
	}}); err != nil {
		e.t.Fatalf("mcp initialize: %v", err)
	}
	p := &fahisProc{cmd: cmd, agent: &mcpAgent{t: e.t, ctx: e.ctx, c: c}, stdin: stdin}
	e.t.Cleanup(func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})
	return p
}

// crashSession starts fahis, opens a session on the Flutter demo, fills Arabic text so the Fahis IME is active,
// then kills the process with SIGKILL and returns its PID.
func (e *recoveryEnv) crashSession() int {
	e.t.Helper()
	forceStop(e.t, e.ctx, e.serial, flutterDemoPkg)
	p := e.start()
	a := p.agent
	started := a.call("start_session", map[string]any{"requestId": a.reqID("start"), "target": "demo", "launch": true})
	sid := started["sessionId"].(string)
	a.actOn(sid, "nav-unicode", byRoleName("button", "النصوص والترميز"), map[string]any{"op": "tap"})
	a.actOn(sid, "unicode-input", byID("unicode-input"), map[string]any{"op": "fill", "replace": true, "text": "مرحبا"})
	if ime := e.defaultIME(); !strings.Contains(ime, recoveryIMEPkg) {
		e.t.Fatalf("default_input_method = %q while the session fills Arabic, want it to contain %s", ime, recoveryIMEPkg)
	}
	pid := p.cmd.Process.Pid
	if err := p.cmd.Process.Kill(); err != nil {
		e.t.Fatalf("SIGKILL: %v", err)
	}
	_ = p.cmd.Wait()
	return pid
}

// deadForwards returns the "serial local remote" mappings the forward records under FAHIS_HOME attribute to pid.
func (e *recoveryEnv) deadForwards(pid int) []string {
	e.t.Helper()
	var out []string
	root := filepath.Join(e.home, "run", "forwards")
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".json") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			e.t.Fatalf("read forward record: %v", err)
		}
		var rec struct {
			Serial, Local, Remote string
			PID                   int `json:"pid"`
		}
		if err := json.Unmarshal(data, &rec); err != nil {
			e.t.Fatalf("forward record %s: %v", path, err)
		}
		if rec.PID == pid {
			out = append(out, rec.Serial+" "+rec.Local+" "+rec.Remote)
		}
		return nil
	})
	return out
}

// videoLeftovers lists the fahis-video-*.mp4 files in the device's /data/local/tmp.
func (e *recoveryEnv) videoLeftovers() []string {
	e.t.Helper()
	var out []string
	for _, f := range strings.Fields(e.shell("ls", "/data/local/tmp")) {
		if strings.HasPrefix(f, "fahis-video-") && strings.HasSuffix(f, ".mp4") {
			out = append(out, f)
		}
	}
	return out
}

func (e *recoveryEnv) observeAfterKill() {
	e.t.Helper()
	e.t.Logf("after SIGKILL: default_input_method=%q", e.defaultIME())
	e.t.Logf("after SIGKILL: forwards=%q", e.forwards())
	e.t.Logf("after SIGKILL: uia2 processes=%q", e.uia2Procs())
	_ = filepath.Walk(e.home, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(e.home, path)
		if strings.HasPrefix(rel, "run"+string(filepath.Separator)) || strings.HasPrefix(rel, "ime-recovery"+string(filepath.Separator)) {
			e.t.Logf("after SIGKILL: FAHIS_HOME/%s (%d bytes)", rel, info.Size())
		}
		return nil
	})
}

func TestCrashRecovery(t *testing.T) {
	e := newRecoveryEnv(t)
	before := e.defaultIME()
	fwdBefore := e.forwards()
	t.Cleanup(func() {
		// Leave the device as found whatever happened.
		if before != "" && before != "null" {
			_, _ = e.adb.Shell(context.Background(), e.serial, "ime", "set", before)
		}
	})

	pid := e.crashSession()
	e.observeAfterKill()
	dead := e.deadForwards(pid)
	t.Logf("after SIGKILL: forward records of pid %d: %q", pid, dead)
	if len(dead) == 0 {
		t.Fatalf("no forward record names the killed pid %d", pid)
	}
	listedDead := 0
	for _, l := range e.forwards() {
		if slices.Contains(dead, strings.Join(strings.Fields(l), " ")) {
			listedDead++
		}
	}
	if listedDead == 0 {
		t.Fatalf("none of the killed process's forwards %q is listed after SIGKILL: the scenario reproduces nothing", dead)
	}
	// A recording the killed process would have left (the MCP session records no video; the file stands in for
	// one interrupted by SIGKILL).
	e.shell("sh", "-c", "echo leftover > /data/local/tmp/fahis-video-e2e-crash.mp4")
	if v := e.videoLeftovers(); !slices.Contains(v, "fahis-video-e2e-crash.mp4") {
		t.Fatalf("planted recording not on the device: %q", v)
	}

	p := e.start()
	a := p.agent
	started := a.call("start_session", map[string]any{"requestId": a.reqID("start"), "target": "demo", "launch": true})
	a.call("end_session", map[string]any{"sessionId": started["sessionId"].(string)})
	_ = p.stdin.Close()
	waitErr := make(chan error, 1)
	go func() { waitErr <- p.cmd.Wait() }()
	select {
	case <-waitErr:
	case <-time.After(30 * time.Second):
		_ = p.cmd.Process.Kill()
		t.Error("the second fahis mcp did not exit after stdin closed")
	}

	if got := e.defaultIME(); got != before {
		t.Errorf("default_input_method = %q after recovery, want the original %q", got, before)
	}
	var leftover []string
	known := map[string]bool{}
	for _, l := range fwdBefore {
		known[l] = true
	}
	for _, l := range e.forwards() {
		if !known[l] {
			leftover = append(leftover, l)
		}
	}
	leases, err := os.ReadDir(session.LeaseDir(e.home))
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("read lease dir: %v", err)
	}
	for _, f := range leases {
		if strings.Contains(f.Name(), e.serial) {
			if data, _ := os.ReadFile(filepath.Join(session.LeaseDir(e.home), f.Name())); len(strings.TrimSpace(string(data))) > 0 {
				t.Errorf("lease record left for %s: %s: %s", e.serial, f.Name(), data)
			}
		}
	}
	owned, err := session.OwnershipStore{Dir: filepath.Join(e.home, "run", "owned")}.List()
	if err != nil {
		t.Fatalf("list ownership records: %v", err)
	}
	for _, o := range owned {
		if o.Resource == e.serial {
			t.Errorf("ownership claim left for %s: %+v", e.serial, o)
		}
	}
	var instr int
	procs := e.uia2Procs()
	for _, l := range procs {
		if strings.Contains(l, uia2Marker+".server.test") {
			instr++
		}
	}
	if instr > 1 {
		t.Errorf("%d UIA2 instrumentation processes on the device: %q", instr, procs)
	}
	t.Logf("final: ime=%q forwards=%q uia2=%q", e.defaultIME(), e.forwards(), procs)
	for _, l := range e.forwards() {
		if slices.Contains(dead, strings.Join(strings.Fields(l), " ")) {
			t.Errorf("forward of the killed pid %d still listed: %s", pid, l)
		}
	}
	if len(leftover) > 0 {
		t.Errorf("forwards left behind: %q", leftover)
		e.removeForwards(known) // leave the device as found
	}
	if left := e.deadForwards(pid); len(left) > 0 {
		t.Errorf("forward records of the killed pid %d left: %q", pid, left)
	}
	if v := e.videoLeftovers(); len(v) > 0 {
		t.Errorf("recordings left on the device: %q", v)
		_, _ = e.adb.Shell(context.Background(), e.serial, "sh", "-c", "rm -f /data/local/tmp/fahis-video-*.mp4")
	}
}

func TestCrashRecoveryDoctor(t *testing.T) {
	e := newRecoveryEnv(t)
	before := e.defaultIME()
	known := map[string]bool{}
	for _, l := range e.forwards() {
		known[l] = true
	}
	t.Cleanup(func() {
		if before != "" && before != "null" {
			_, _ = e.adb.Shell(context.Background(), e.serial, "ime", "set", before)
		}
		e.removeForwards(known)
	})

	e.crashSession()
	e.observeAfterKill()

	cmd := exec.CommandContext(e.ctx, e.bin, "--config", e.cfgPath, "doctor", "--json", "--platform", "android", "--device", e.serial)
	cmd.Env = append(os.Environ(), "FAHIS_HOME="+e.home)
	out, _ := cmd.Output() // a warning or failure exits non-zero; the report is what matters
	var report struct {
		Checks []struct {
			ID       string `json:"id"`
			Status   string `json:"status"`
			Evidence string `json:"evidence"`
		} `json:"checks"`
	}
	if err := json.Unmarshal(out, &report); err != nil {
		t.Fatalf("doctor --json is not JSON: %v\n%s", err, out)
	}
	for _, c := range report.Checks {
		if c.ID == "android.ime" {
			t.Logf("android.ime: status=%s evidence=%s", c.Status, c.Evidence)
			if !strings.Contains(c.Evidence, "recovery record") {
				t.Errorf("doctor does not report the leftover IME recovery record: status=%s evidence=%q", c.Status, c.Evidence)
			}
			return
		}
	}
	t.Fatalf("doctor report has no android.ime check:\n%s", out)
}
