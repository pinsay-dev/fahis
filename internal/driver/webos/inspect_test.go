package webos

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// TestMain doubles as the fake ares-inspect: the tests point LookPath at this test binary and set
// GO_WANT_HELPER_PROCESS=1; HELPER_MODE picks the behaviour, HELPER_URL is the URL line to print.
func TestMain(m *testing.M) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") == "1" {
		helperMain()
		return
	}
	os.Exit(m.Run())
}

func helperMain() {
	if f := os.Getenv("HELPER_ARGS_FILE"); f != "" {
		_ = os.WriteFile(f, []byte(strings.Join(os.Args[1:], " ")), 0o600)
	}
	if f := os.Getenv("HELPER_PID_FILE"); f != "" {
		_ = os.WriteFile(f, []byte(strconv.Itoa(os.Getpid())), 0o600)
	}
	url := os.Getenv("HELPER_URL")
	waitForInterrupt := func() {
		c := make(chan os.Signal, 1)
		signal.Notify(c, os.Interrupt)
		<-c
		os.Exit(0)
	}
	switch os.Getenv("HELPER_MODE") {
	case "delay":
		fmt.Println("Launching inspector...")
		time.Sleep(300 * time.Millisecond)
		fmt.Println("Application Debugging - " + url)
		waitForInterrupt()
	case "never":
		fmt.Println("still working")
		waitForInterrupt()
	case "print-exit": // prints the URL and exits on its own
		fmt.Println("Application Debugging - " + url)
		os.Exit(0)
	case "exit":
		fmt.Fprintln(os.Stderr, "ERR! Unable to connect to device tv1")
		os.Exit(3)
	case "flood":
		line := strings.Repeat("x", 1000) + "\n"
		for i := 0; i < 80; i++ {
			fmt.Print(line)
		}
		waitForInterrupt()
	case "stubborn": // ignores the termination signals so Stop must kill it
		signal.Ignore(os.Interrupt, syscall.SIGTERM)
		fmt.Println("Application Debugging - " + url)
		time.Sleep(time.Hour)
	case "tree": // a descendant inherits stdout, ignores SIGTERM and sleeps; the parent exits on SIGTERM
		child := exec.Command(os.Args[0])
		child.Env = append(os.Environ(), "HELPER_MODE=sleeper", "HELPER_PID_FILE="+os.Getenv("HELPER_DESC_PID"))
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		if err := child.Start(); err != nil {
			os.Exit(4)
		}
		fmt.Println("Application Debugging - " + url)
		time.Sleep(time.Hour)
	case "sleeper":
		signal.Ignore(os.Interrupt, syscall.SIGTERM)
		time.Sleep(time.Hour)
	case "spam-stdout", "spam-stderr":
		w := os.Stdout
		if os.Getenv("HELPER_MODE") == "spam-stderr" {
			w = os.Stderr
		}
		chunk := strings.Repeat("x", 64<<10)
		for {
			if _, err := w.WriteString(chunk); err != nil {
				time.Sleep(time.Hour)
			}
		}
	}
	os.Exit(0)
}

// childLimit is how long a test waits for a child process before it calls it a hang. macOS can take over 10 s to
// start one (seen just after the Mac woke from sleep), so no shorter limit may include a start.
const childLimit = 2 * time.Minute

func helperCLI(t *testing.T, mode, url string, wait time.Duration) (CLI, string) {
	t.Helper()
	argsFile := t.TempDir() + "/args"
	t.Setenv("GO_WANT_HELPER_PROCESS", "1")
	t.Setenv("HELPER_MODE", mode)
	t.Setenv("HELPER_URL", url)
	t.Setenv("HELPER_ARGS_FILE", argsFile)
	t.Setenv("HELPER_PID_FILE", argsFile+".pid")
	return CLI{
		LookPath:       func(string) (string, error) { return os.Args[0], nil },
		InspectTimeout: wait,
	}, argsFile
}

func TestStartInspectorPrintsURLAfterDelay(t *testing.T) {
	c, argsFile := helperCLI(t, "delay", "http://localhost:9998", childLimit)
	in, err := c.startInspector(context.Background(), testDevice, testApp)
	if err != nil {
		t.Fatal(err)
	}
	if in.BaseURL != "http://localhost:9998" {
		t.Fatalf("base %q", in.BaseURL)
	}
	args, _ := os.ReadFile(argsFile)
	if string(args) != "-d tv1 --app dev.pinsay.fahis.demoweb" {
		t.Fatalf("argv %q", args)
	}
	in.Stop()
	in.Stop() // idempotent
	select {
	case <-in.done:
	default:
		t.Fatal("process still running after Stop")
	}
}

func TestStartInspectorTimeout(t *testing.T) {
	c, _ := helperCLI(t, "never", "", 400*time.Millisecond)
	start := time.Now()
	_, err := c.startInspector(context.Background(), testDevice, testApp)
	wantCode(t, err, errcode.ActionTimeout)
	if time.Since(start) > 5*time.Second {
		t.Fatalf("took %v", time.Since(start))
	}
}

func TestStartInspectorEarlyExit(t *testing.T) {
	c, _ := helperCLI(t, "exit", "", childLimit)
	_, err := c.startInspector(context.Background(), testDevice, testApp)
	wantCode(t, err, errcode.DriverError)
	if !strings.Contains(err.Error(), "Unable to connect") {
		t.Fatalf("error lacks stderr: %v", err)
	}
}

func TestStartInspectorReadCap(t *testing.T) {
	c, _ := helperCLI(t, "flood", "", childLimit)
	_, err := c.startInspector(context.Background(), testDevice, testApp)
	wantCode(t, err, errcode.ResourceLimit)
}

func TestStartInspectorContextCancel(t *testing.T) {
	c, _ := helperCLI(t, "never", "", childLimit)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	_, err := c.startInspector(ctx, testDevice, testApp)
	if err != context.DeadlineExceeded {
		t.Fatalf("got %v", err)
	}
}

func TestStartInspectorMissingTool(t *testing.T) {
	c := CLI{LookPath: func(string) (string, error) { return "", os.ErrNotExist }}
	_, err := c.startInspector(context.Background(), testDevice, testApp)
	wantCode(t, err, errcode.UnavailableFeature)
	if !strings.Contains(err.Error(), "ares-inspect") {
		t.Fatalf("error does not name the tool: %v", err)
	}
}

func TestScanInspectURL(t *testing.T) {
	r := scanInspectURL(strings.NewReader(fixture(t, "inspect_url.txt")))
	if r.err != nil || r.url != "http://localhost:9998" {
		t.Fatalf("%+v", r)
	}
	r = scanInspectURL(strings.NewReader("see http://127.0.0.1:70000 and http://example.com:9\nhttp://127.0.0.1:1234/x\n"))
	if r.err != nil || r.url != "http://127.0.0.1:1234" {
		t.Fatalf("%+v", r)
	}
	r = scanInspectURL(strings.NewReader("last line http://localhost:55")) // no trailing newline
	if r.err != nil || r.url != "http://localhost:55" {
		t.Fatalf("%+v", r)
	}
}

func TestParseInspectLine(t *testing.T) {
	cases := []struct {
		line, base, id string
	}{
		{"Application Debugging - http://localhost:9998", "http://localhost:9998", ""},
		{"Application Debugging - http://localhost:9998/devtools/inspector.html?ws=localhost:9998/devtools/page/ABC-1.x_2", "http://localhost:9998", "ABC-1.x_2"},
		{"http://127.0.0.1:1234/?x#y", "http://127.0.0.1:1234", ""},
		{"http://localhost:1234@evil.example/x", "", ""},
		{"http://user:pw@localhost:1234/x", "", ""},
		{"http://localhost:1234.evil.example/x", "", ""},
		{"http://localhost.evil.example:1234/x", "", ""},
		{"http://localhost/x", "", ""},
		{"http://localhost:0/x", "", ""},
		{"http://localhost:65536/x", "", ""},
		{"http://localhost:+80/x", "", ""},
		{"http://evil.example:80 http://127.0.0.1:81", "http://127.0.0.1:81", ""},
		{"http://localhost:1234@evil.example/x http://localhost:5678/", "http://localhost:5678", ""},
		{"http://localhost:1111/a http://localhost:2222/b", "http://localhost:1111", ""},
		{"https://localhost:1234/", "", ""},
		{"xhttp://localhost:1234/", "", ""},
	}
	for _, tc := range cases {
		base, id, ok := parseInspectLine(tc.line)
		if ok != (tc.base != "") || base != tc.base || id != tc.id {
			t.Errorf("%q -> %q %q %v, want %q %q", tc.line, base, id, ok, tc.base, tc.id)
		}
	}
}

func TestStopReturnsWithDescendantHoldingStdout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("process groups are unix only")
	}
	descPID := t.TempDir() + "/desc.pid"
	t.Setenv("HELPER_DESC_PID", descPID)
	c, _ := helperCLI(t, "tree", "http://localhost:1234", childLimit)
	in, err := c.startInspector(context.Background(), testDevice, testApp)
	if err != nil {
		t.Fatal(err)
	}
	var pid int
	for deadline := time.Now().Add(childLimit); pid == 0 && time.Now().Before(deadline); {
		b, _ := os.ReadFile(descPID)
		pid, _ = strconv.Atoi(string(b))
		time.Sleep(50 * time.Millisecond)
	}
	if pid == 0 {
		t.Fatal("descendant did not start")
	}
	start := time.Now()
	in.Stop()
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("Stop took %v", d)
	}
	p, _ := os.FindProcess(pid)
	for i := 0; i < 100 && p.Signal(syscall.Signal(0)) == nil; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	if p.Signal(syscall.Signal(0)) == nil {
		_ = p.Kill()
		t.Fatalf("descendant %d still running", pid)
	}
}

func TestStopWithDescendantDuringStartupFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("process groups are unix only")
	}
	t.Setenv("HELPER_DESC_PID", t.TempDir()+"/desc.pid")
	c, _ := helperCLI(t, "tree", "", childLimit) // prints no URL: the print line is "Application Debugging - "
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := c.startInspector(ctx, testDevice, testApp)
	if err != context.DeadlineExceeded {
		t.Fatalf("got %v", err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("took %v", d)
	}
}

func TestExecRunnerKillsOnOutputOverflow(t *testing.T) {
	for _, mode := range []string{"spam-stdout", "spam-stderr"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("GO_WANT_HELPER_PROCESS", "1")
			t.Setenv("HELPER_MODE", mode)
			pidFile := t.TempDir() + "/pid"
			t.Setenv("HELPER_PID_FILE", pidFile)
			// Without the kill the child never exits, so only this limit would end it.
			ctx, cancel := context.WithTimeout(context.Background(), childLimit)
			defer cancel()
			out, errOut, err := ExecRunner{}.Run(ctx, os.Args[0], nil, nil)
			if ctx.Err() != nil {
				t.Fatalf("the child was not killed on overflow within %v", childLimit)
			}
			wantCode(t, err, errcode.ResourceLimit)
			if len(out) > outputCap || len(errOut) > outputCap {
				t.Fatalf("returned %d/%d bytes", len(out), len(errOut))
			}
			if runtime.GOOS == "windows" {
				return
			}
			b, err := os.ReadFile(pidFile)
			if err != nil {
				t.Fatal(err)
			}
			pid, _ := strconv.Atoi(string(b))
			p, _ := os.FindProcess(pid)
			if p.Signal(syscall.Signal(0)) == nil {
				t.Fatalf("child %d still running", pid)
			}
		})
	}
}

func TestExecRunnerSmallOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip()
	}
	out, _, err := ExecRunner{}.Run(context.Background(), "echo", []string{"hi"}, nil)
	if err != nil || string(out) != "hi\n" {
		t.Fatalf("%q %v", out, err)
	}
}

func TestToolPassesThroughOutputOverflow(t *testing.T) {
	r := &fakeRunner{reply: func(call) (string, string, error) {
		return "", "", errcode.New(errcode.ResourceLimit, "command output exceeds 1 MiB")
	}}
	_, _, err := testCLI(r).tool(context.Background(), toolSetupDevice, "--list")
	wantCode(t, err, errcode.ResourceLimit)
}

// processGone reports whether the helper that wrote argsFile+".pid" no longer exists.
func processGone(t *testing.T, argsFile string) bool {
	t.Helper()
	b, err := os.ReadFile(argsFile + ".pid")
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(string(b))
	p, err := os.FindProcess(pid)
	if err != nil {
		return true
	}
	return p.Signal(syscall.Signal(0)) != nil
}

func TestStartInspectorCancelledContextStartsNothing(t *testing.T) {
	c, argsFile := helperCLI(t, "never", "", childLimit)
	looked := 0
	inner := c.LookPath
	c.LookPath = func(n string) (string, error) { looked++; return inner(n) }
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := c.startInspector(ctx, testDevice, testApp)
	if err != context.Canceled {
		t.Fatalf("got %v", err)
	}
	if looked != 0 {
		t.Fatal("tool was looked up")
	}
	if _, statErr := os.Stat(argsFile + ".pid"); statErr == nil {
		t.Fatal("a process was started")
	}
}

func TestStopSendsNoSignalAfterChildExited(t *testing.T) {
	c, _ := helperCLI(t, "print-exit", "http://localhost:1234", childLimit)
	in, err := c.startInspector(context.Background(), testDevice, testApp)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-in.done:
	case <-time.After(childLimit):
		t.Fatal("child did not exit")
	}
	var calls atomic.Int32
	signalGroupFn = func(*exec.Cmd, bool) { calls.Add(1) }
	t.Cleanup(func() { signalGroupFn = signalGroup })
	in.Stop()
	if n := calls.Load(); n != 0 {
		t.Fatalf("Stop signalled %d times after the child was reaped", n)
	}
}
