//go:build !windows

package apple

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// TestHelperProcess is the fake xcodebuild of the launch tests (the os.Args[0] helper-process pattern). It does
// nothing unless GO_WANT_HELPER_PROCESS=1; the mode is the argument after "--".
func TestHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	args := os.Args
	for len(args) > 0 && args[0] != "--" {
		args = args[1:]
	}
	if len(args) < 2 {
		os.Exit(2)
	}
	switch args[1] {
	case "serve": // WDA stand-in: listens on USE_IP:USE_PORT and says what it was given
		ip, port := os.Getenv("USE_IP"), os.Getenv("USE_PORT")
		ln, err := net.Listen("tcp", net.JoinHostPort(ip, port))
		if err != nil {
			fmt.Println("listen:", err)
			os.Exit(3)
		}
		fmt.Println("serving on", ln.Addr())
		_ = http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{"value": map[string]any{"ready": true, "message": ip + "|" + port}})
		}))
		os.Exit(0)
	case "exit":
		fmt.Println("boom: signing failed")
		os.Exit(3)
	case "sleep-exit": // optional arg 2: a file to write this process's pid to
		if len(args) > 2 {
			_ = os.WriteFile(args[2], []byte(strconv.Itoa(os.Getpid())), 0o600)
		}
		time.Sleep(300 * time.Millisecond)
		fmt.Println("gave up")
		os.Exit(3)
	case "sleep":
		time.Sleep(time.Minute)
	case "claim": // arg 2: a port; claims it, says so, and holds it until killed
		p, _ := strconv.Atoi(args[2])
		f, err := claimPort(p)
		if err != nil || f == nil {
			fmt.Println("not claimed:", err)
			os.Exit(3)
		}
		fmt.Println("claimed")
		time.Sleep(time.Minute)
	case "ignoreterm": // arg 2: a file to create once SIGTERM is ignored
		signal.Ignore(syscall.SIGTERM)
		_ = os.WriteFile(args[2], nil, 0o600)
		time.Sleep(time.Minute)
	case "orphan": // spawns a SIGTERM-ignoring child in the same group, prints its pid and exits
		ready := args[2]
		child := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$", "--", "ignoreterm", ready)
		child.Env = append(os.Environ(), "GO_WANT_HELPER_PROCESS=1")
		if err := child.Start(); err != nil {
			os.Exit(4)
		}
		for i := 0; i < 100; i++ {
			if _, err := os.Stat(ready); err == nil {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		fmt.Println(child.Process.Pid)
		os.Exit(0)
	}
	os.Exit(0)
}

// launcher is a WDABuild.Command that runs the helper in the given mode and records every start.
type launcher struct {
	mu    sync.Mutex
	mode  string
	extra []string
	cmds  []*exec.Cmd
	argvs [][]string
}

func (l *launcher) command(_ string, args ...string) *exec.Cmd {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.argvs = append(l.argvs, args)
	cmd := exec.Command(os.Args[0], append([]string{"-test.run=^TestHelperProcess$", "--", l.mode}, l.extra...)...)
	l.cmds = append(l.cmds, cmd)
	return cmd
}

func (l *launcher) starts() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.cmds)
}

func (l *launcher) pgid() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.cmds) == 0 || l.cmds[0].Process == nil {
		return 0
	}
	return l.cmds[0].Process.Pid
}

// fnRunner answers lsof and ps (and anything else) from a function.
type fnRunner func(name string, args []string) ([]byte, []byte, error)

func (f fnRunner) Run(_ context.Context, name string, args []string, _ io.Reader) ([]byte, []byte, error) {
	return f(name, args)
}

// ownedRunner is what lsof and ps print for a WDA that listens on addr and runs from udid's data folder.
func ownedRunner(addr, udid string) fnRunner {
	return func(name string, _ []string) ([]byte, []byte, error) {
		switch name {
		case "lsof":
			return []byte("p4242\nn" + addr + "\n"), nil, nil
		case "ps":
			return []byte("/Users/x/Library/Developer/CoreSimulator/Devices/" + udid + "/data/Containers/Bundle/Application/1/WebDriverAgentRunner-Runner.app/WebDriverAgentRunner-Runner\n"), nil, nil
		}
		return nil, nil, errors.New("unexpected " + name)
	}
}

func launchBuild(t *testing.T, l *launcher, run Runner) WDABuild {
	t.Helper()
	t.Setenv("GO_WANT_HELPER_PROCESS", "1")
	f := newFakeSimctl(t)
	f.addOwned("Shutdown")
	f.devices["com.apple.CoreSimulator.SimRuntime.iOS-27-2"] = append(f.devices["com.apple.CoreSimulator.SimRuntime.iOS-27-2"],
		map[string]any{"udid": "EEEEEEEE-1111-2222-3333-444444444444", "name": "Other Shut", "state": "Shutdown", "isAvailable": true},
		map[string]any{"udid": "FFFFFFFF-1111-2222-3333-444444444444", "name": "fahis-gone", "state": "Shutdown", "isAvailable": false})
	return WDABuild{Run: run, Sim: Simctl{Run: f}, ProjectDir: "/p", DerivedData: "/d", Command: l.command}
}

func testPort(t *testing.T) int {
	t.Helper()
	p, err := FreePort(30000, 30999)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func fastStop(t *testing.T) {
	t.Helper()
	g, k := wdaStopGrace, wdaKillWait
	wdaStopGrace, wdaKillWait = 300*time.Millisecond, 5*time.Second
	t.Cleanup(func() { wdaStopGrace, wdaKillWait = g, k })
}

func groupGone(t *testing.T, pgid int) {
	t.Helper()
	if pgid == 0 {
		t.Fatal("no process was started")
	}
	if groupAlive(pgid) {
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
		t.Fatalf("process group %d is still alive", pgid)
	}
}

func TestStartArgsAndEnvAreLoopbackOnly(t *testing.T) {
	b := WDABuild{ProjectDir: "/p", DerivedData: "/d"}
	for p, scheme := range map[driver.Platform]string{driver.IOS: "WebDriverAgentRunner", driver.TVOS: "WebDriverAgentRunner_tvOS"} {
		got, err := b.startArgs(p, ownedUDID, 8123)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"test-without-building", "-project", "/p/WebDriverAgent.xcodeproj", "-scheme", scheme,
			"-destination", "id=" + ownedUDID, "-derivedDataPath", "/d", "USE_PORT=8123", "USE_IP=127.0.0.1"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s args = %v", p, got)
		}
	}
	env := wdaEnv([]string{"HOME=/h", "USE_IP=0.0.0.0", "USE_PORT=1", "CPATH=/x", "USE_IPX=keep", "PATH=/bin"}, 8123)
	if want := "HOME=/h|USE_IPX=keep|PATH=/bin|USE_IP=127.0.0.1|USE_PORT=8123"; strings.Join(env, "|") != want {
		t.Fatalf("env = %v", env)
	}
}

func TestStartWDARefusesForeignDestinations(t *testing.T) {
	l := &launcher{mode: "serve"}
	b := launchBuild(t, l, ownedRunner("127.0.0.1:1", ownedUDID))
	port := testPort(t)
	for name, tc := range map[string]struct {
		p    driver.Platform
		udid string
	}{
		"not owned and shut down": {driver.IOS, "EEEEEEEE-1111-2222-3333-444444444444"},
		"owned but unavailable":   {driver.IOS, "FFFFFFFF-1111-2222-3333-444444444444"},
		"wrong platform":          {driver.TVOS, ownedUDID},
		"unknown":                 {driver.IOS, "99999999-1111-2222-3333-444444444444"},
	} {
		_, err := StartWDA(t.Context(), b, tc.p, tc.udid, port, filepath.Join(t.TempDir(), "wda.log"), time.Second)
		if errcode.CodeOf(err) != errcode.PolicyDenied {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if l.starts() != 0 {
		t.Fatalf("xcodebuild started %d times for a refused destination", l.starts())
	}
	if portReserved(port) {
		t.Fatal("a refused launch kept the port")
	}
}

func TestStartWDAPortInUse(t *testing.T) {
	l := &launcher{mode: "serve"}
	b := launchBuild(t, l, ownedRunner("127.0.0.1:1", ownedUDID))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	busy := ln.Addr().(*net.TCPAddr).Port
	_, err = StartWDA(t.Context(), b, driver.IOS, ownedUDID, busy, filepath.Join(t.TempDir(), "wda.log"), time.Second)
	wantCode(t, err, errcode.ResourceLimit)
	if !errors.Is(err, ErrWDAPortTaken) {
		t.Fatalf("err = %v, want ErrWDAPortTaken", err)
	}

	free := testPort(t)
	fc, err := reservePort(free)
	if err != nil {
		t.Fatal("port was not free")
	}
	defer releasePort(free, fc)
	_, err = StartWDA(t.Context(), b, driver.IOS, ownedUDID, free, filepath.Join(t.TempDir(), "wda.log"), time.Second)
	wantCode(t, err, errcode.ResourceLimit)
	if !errors.Is(err, ErrWDAPortTaken) {
		t.Fatalf("err = %v, want ErrWDAPortTaken", err)
	}
	if p, err := FreePort(free, free); err == nil {
		t.Fatalf("FreePort returned the reserved port %d", p)
	}
	if l.starts() != 0 {
		t.Fatal("xcodebuild started on a port in use")
	}
}

func TestStartWDAReadyOwnedAndStop(t *testing.T) {
	fastStop(t)
	t.Setenv("USE_IP", "0.0.0.0") // an inherited value must not reach WDA
	t.Setenv("USE_PORT", "1")
	port := testPort(t)
	l := &launcher{mode: "serve"}
	b := launchBuild(t, l, ownedRunner("127.0.0.1:"+strconv.Itoa(port), ownedUDID))
	w, err := StartWDA(t.Context(), b, driver.IOS, ownedUDID, port, filepath.Join(t.TempDir(), "wda.log"), 20*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	pgid := l.pgid()
	defer w.Stop()
	if w.BaseURL() != "http://127.0.0.1:"+strconv.Itoa(port) {
		t.Fatalf("BaseURL = %s", w.BaseURL())
	}
	c, err := NewClient(w.BaseURL(), nil)
	if err != nil {
		t.Fatal(err)
	}
	st, err := c.Status(t.Context())
	if err != nil || st.Message != "127.0.0.1|"+strconv.Itoa(port) {
		t.Fatalf("WDA saw %q, %v", st.Message, err)
	}
	want, _ := b.startArgs(driver.IOS, ownedUDID, port)
	if !reflect.DeepEqual(l.argvs[0], want) {
		t.Fatalf("argv = %v", l.argvs[0])
	}
	// a second launch on the same port is refused while the first lives
	_, err = StartWDA(t.Context(), b, driver.IOS, ownedUDID, port, filepath.Join(t.TempDir(), "wda2.log"), time.Second)
	wantCode(t, err, errcode.ResourceLimit)
	if err := w.Stop(); err != nil {
		t.Fatal(err)
	}
	if err := w.Stop(); err != nil {
		t.Fatalf("second Stop: %v", err)
	}
	groupGone(t, pgid)
	if portReserved(port) {
		t.Fatal("Stop kept the port")
	}
}

func TestStartWDAExitedLauncherIsNotReady(t *testing.T) {
	fastStop(t)
	port := testPort(t)
	l := &launcher{mode: "exit"}
	b := launchBuild(t, l, ownedRunner("127.0.0.1:"+strconv.Itoa(port), ownedUDID))
	_, err := StartWDA(t.Context(), b, driver.IOS, ownedUDID, port, filepath.Join(t.TempDir(), "wda.log"), 20*time.Second)
	wantCode(t, err, errcode.DriverError)
	if !strings.Contains(err.Error(), "boom: signing failed") {
		t.Fatalf("log tail missing: %v", err)
	}
	groupGone(t, l.pgid())
	if portReserved(port) {
		t.Fatal("a failed launch kept the port")
	}
}

func TestStartWDAReadyFromAnotherListenerAfterExit(t *testing.T) {
	fastStop(t)
	port := testPort(t)
	pidFile := filepath.Join(t.TempDir(), "pid")
	l := &launcher{mode: "sleep-exit", extra: []string{pidFile}}
	b := launchBuild(t, l, ownedRunner("127.0.0.1:"+strconv.Itoa(port), ownedUDID))
	helperPid := func() int {
		raw, _ := os.ReadFile(pidFile)
		n, _ := strconv.Atoi(string(raw))
		return n
	}
	// An unrelated ready endpoint that appears once the launcher runs (StartWDA refuses a port that is already
	// taken) and answers only after the launcher has exited, so the exit is always seen before the readiness
	// reply: no timing decides the outcome.
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		end := time.Now().Add(5 * time.Second)
		for time.Now().Before(end) {
			if errors.Is(syscall.Kill(helperPid(), 0), syscall.ESRCH) {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		_, _ = w.Write([]byte(`{"value":{"ready":true}}`))
	})}
	t.Cleanup(func() { _ = srv.Close() })
	go func() {
		for helperPid() == 0 && t.Context().Err() == nil {
			time.Sleep(5 * time.Millisecond)
		}
		if ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port)); err == nil {
			_ = srv.Serve(ln)
		}
	}()
	_, err := StartWDA(t.Context(), b, driver.IOS, ownedUDID, port, filepath.Join(t.TempDir(), "wda.log"), 20*time.Second)
	wantCode(t, err, errcode.DriverError)
	groupGone(t, l.pgid())
}

func TestStartWDACancelAndTimeoutStopTheGroup(t *testing.T) {
	fastStop(t)
	port := testPort(t)
	l := &launcher{mode: "sleep"}
	b := launchBuild(t, l, ownedRunner("127.0.0.1:"+strconv.Itoa(port), ownedUDID))
	_, err := StartWDA(t.Context(), b, driver.IOS, ownedUDID, port, filepath.Join(t.TempDir(), "wda.log"), 300*time.Millisecond)
	wantCode(t, err, errcode.ActionTimeout)
	groupGone(t, l.pgid())

	l2 := &launcher{mode: "sleep"}
	b.Command = l2.command
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(200*time.Millisecond, cancel)
	_, err = StartWDA(ctx, b, driver.IOS, ownedUDID, port, filepath.Join(t.TempDir(), "wda.log"), 20*time.Second)
	wantCode(t, err, errcode.ActionTimeout)
	groupGone(t, l2.pgid())
	if portReserved(port) {
		t.Fatal("a cancelled launch kept the port")
	}
}

func TestStartWDAFailedOwnershipStopsTheGroup(t *testing.T) {
	fastStop(t)
	port := testPort(t)
	addr := "127.0.0.1:" + strconv.Itoa(port)
	l := &launcher{mode: "serve"}
	b := launchBuild(t, l, ownedRunner(addr, "99999999-1111-2222-3333-444444444444")) // runs from another simulator
	_, err := StartWDA(t.Context(), b, driver.IOS, ownedUDID, port, filepath.Join(t.TempDir(), "wda.log"), 20*time.Second)
	wantCode(t, err, errcode.ResourceLimit)
	if !errors.Is(err, ErrWDAPortTaken) {
		t.Fatalf("err = %v, want ErrWDAPortTaken", err)
	}
	groupGone(t, l.pgid())
	if portReserved(port) {
		t.Fatal("a denied launch kept the port")
	}
}

func TestVerifyOwnershipBranches(t *testing.T) {
	const port = 8100
	good := "/Users/x/Library/Developer/CoreSimulator/Devices/" + ownedUDID + "/data/x/WebDriverAgentRunner-Runner\n"
	run := func(lsof string, lsofErr error, ps string, psErr error) fnRunner {
		return func(name string, args []string) ([]byte, []byte, error) {
			if name == "lsof" {
				if got := strings.Join(args, " "); got != "-nP -a -iTCP:8100 -sTCP:LISTEN -Fpn" {
					t.Errorf("lsof args = %s", got)
				}
				return []byte(lsof), nil, lsofErr
			}
			if got := strings.Join(args, " "); got != "-o command= -p 4242" {
				t.Errorf("ps args = %s", got)
			}
			return []byte(ps), nil, psErr
		}
	}
	for name, tc := range map[string]struct {
		r    fnRunner
		code errcode.Code
	}{
		"ok":                {run("p4242\nn127.0.0.1:8100\n", nil, good, nil), ""},
		"ok twice":          {run("p4242\nn127.0.0.1:8100\nn127.0.0.1:8100\n", nil, good, nil), ""},
		"all interfaces":    {run("p4242\nn*:8100\n", nil, good, nil), errcode.PolicyDenied},
		"other host":        {run("p4242\nn192.168.1.5:8100\n", nil, good, nil), errcode.PolicyDenied},
		"ipv6 too":          {run("p4242\nn127.0.0.1:8100\nn[::1]:8100\n", nil, good, nil), errcode.PolicyDenied},
		"two pids":          {run("p4242\nn127.0.0.1:8100\np4343\nn127.0.0.1:8100\n", nil, good, nil), errcode.PolicyDenied},
		"no listener":       {run("", errors.New("lsof: exit status 1"), good, nil), errcode.PolicyDenied},
		"empty output":      {run("", nil, good, nil), errcode.PolicyDenied},
		"bad pid":           {run("pabc\nn127.0.0.1:8100\n", nil, good, nil), errcode.PolicyDenied},
		"other simulator":   {run("p4242\nn127.0.0.1:8100\n", nil, "/x/Devices/99999999-1111-2222-3333-444444444444/data/y\n", nil), errcode.PolicyDenied},
		"not a simulator":   {run("p4242\nn127.0.0.1:8100\n", nil, "/usr/bin/python3 -m http.server\n", nil), errcode.PolicyDenied},
		"udid as a prefix":  {run("p4242\nn127.0.0.1:8100\n", nil, "/x/Devices/"+ownedUDID+"-other/data\n", nil), errcode.PolicyDenied},
		"ps fails":          {run("p4242\nn127.0.0.1:8100\n", nil, "", errors.New("exit status 1")), errcode.PolicyDenied},
		"lsof output limit": {run("", errcode.New(errcode.ResourceLimit, "too much"), good, nil), errcode.ResourceLimit},
	} {
		err := WDABuild{Run: tc.r}.VerifyOwnership(t.Context(), port, ownedUDID)
		if tc.code == "" {
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if errcode.CodeOf(err) != tc.code {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestStopEndsSurvivingChildren(t *testing.T) {
	fastStop(t)
	t.Setenv("GO_WANT_HELPER_PROCESS", "1")
	dir := t.TempDir()
	out, err := os.Create(filepath.Join(dir, "out"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$", "--", "orphan", filepath.Join(dir, "ready"))
	cmd.Stdout = out
	if err := setProcessGroup(cmd); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	w := &WDAProcess{pgid: cmd.Process.Pid, port: 1, done: make(chan struct{})}
	go func() { _ = cmd.Wait(); close(w.done) }()
	<-w.done // the parent is gone; its child lives on in the group
	b, _ := os.ReadFile(filepath.Join(dir, "out"))
	child, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || child < 2 {
		t.Fatalf("child pid from %q: %v", b, err)
	}
	if err := syscall.Kill(child, 0); err != nil {
		t.Fatalf("the child is not running before Stop: %v", err)
	}
	if err := w.Stop(); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(child, 0); !errors.Is(err, syscall.ESRCH) {
		_ = syscall.Kill(child, syscall.SIGKILL)
		t.Fatalf("the SIGTERM-ignoring child survived Stop: %v", err)
	}
	if err := w.Stop(); err != nil {
		t.Fatalf("second Stop: %v", err)
	}
}

// StartWDAHook calls onStart with the process group as soon as the process exists, before the readiness wait: on a
// launch that never gets ready the hook has already seen the group that the timeout then stops.
func TestStartWDAHookRunsBeforeReadiness(t *testing.T) {
	fastStop(t)
	port := testPort(t)
	l := &launcher{mode: "sleep"}
	b := launchBuild(t, l, ownedRunner("127.0.0.1:"+strconv.Itoa(port), ownedUDID))
	var hooked []int
	_, err := StartWDAHook(t.Context(), b, driver.IOS, ownedUDID, port, filepath.Join(t.TempDir(), "wda.log"), 300*time.Millisecond,
		func(pgid int) {
			if !groupAlive(pgid) {
				t.Errorf("group %d not alive in the hook", pgid)
			}
			hooked = append(hooked, pgid)
		})
	wantCode(t, err, errcode.ActionTimeout)
	if errors.Is(err, ErrWDANotStopped) {
		t.Fatalf("a stopped group is marked not stopped: %v", err)
	}
	if len(hooked) != 1 || hooked[0] != l.pgid() {
		t.Fatalf("hook saw %v, launched group %d", hooked, l.pgid())
	}
	groupGone(t, l.pgid())

	// The ready path calls it exactly once too, with the returned group.
	l2 := &launcher{mode: "serve"}
	b = launchBuild(t, l2, ownedRunner("127.0.0.1:"+strconv.Itoa(port), ownedUDID))
	hooked = nil
	w, err := StartWDAHook(t.Context(), b, driver.IOS, ownedUDID, port, filepath.Join(t.TempDir(), "wda.log"), 20*time.Second,
		func(pgid int) { hooked = append(hooked, pgid) })
	if err != nil {
		t.Fatal(err)
	}
	defer w.Stop()
	if len(hooked) != 1 || hooked[0] != w.PGID() {
		t.Fatalf("hook saw %v, WDA group %d", hooked, w.PGID())
	}
}

func TestReservePortAcrossProcesses(t *testing.T) {
	port := testPort(t)
	helper := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$", "--", "claim", strconv.Itoa(port))
	helper.Env = append(os.Environ(), "GO_WANT_HELPER_PROCESS=1")
	out, err := helper.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := helper.Start(); err != nil {
		t.Fatal(err)
	}
	var killOnce sync.Once
	stop := func() {
		killOnce.Do(func() {
			_ = helper.Process.Kill()
			_ = helper.Wait()
		})
	}
	t.Cleanup(stop)
	line, _ := bufio.NewReader(out).ReadString('\n')
	if strings.TrimSpace(line) != "claimed" {
		t.Fatalf("helper said %q, want claimed", line)
	}

	_, err = reservePort(port)
	wantCode(t, err, errcode.ResourceLimit)
	if !errors.Is(err, ErrWDAPortTaken) {
		t.Fatalf("err = %v, want ErrWDAPortTaken", err)
	}
	if p, err := FreePort(port, port); err == nil {
		t.Fatalf("FreePort returned the claimed port %d", p)
	}
	l := &launcher{mode: "serve"}
	b := launchBuild(t, l, ownedRunner("127.0.0.1:"+strconv.Itoa(port), ownedUDID))
	_, err = StartWDA(t.Context(), b, driver.IOS, ownedUDID, port, filepath.Join(t.TempDir(), "wda.log"), time.Second)
	wantCode(t, err, errcode.ResourceLimit)
	if !errors.Is(err, ErrWDAPortTaken) {
		t.Fatalf("err = %v, want ErrWDAPortTaken", err)
	}
	if l.starts() != 0 {
		t.Fatal("xcodebuild started on a port claimed by another process")
	}

	stop()
	hc, err := reservePort(port)
	if err != nil {
		t.Fatalf("reservePort after the holder died: %v", err)
	}
	releasePort(port, hc)
}

func TestStartWDANeverTalksToAForeignListener(t *testing.T) {
	fastStop(t)
	port := testPort(t)
	var hits atomic.Int32
	foreign := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"value": map[string]any{"ready": true}})
	})}
	defer foreign.Close()
	other := "99999999-1111-2222-3333-444444444444"
	l := &launcher{mode: "sleep"} // our WDA never listens
	b := launchBuild(t, l, ownedRunner("127.0.0.1:"+strconv.Itoa(port), other))
	_, err := StartWDAHook(t.Context(), b, driver.IOS, ownedUDID, port, filepath.Join(t.TempDir(), "wda.log"), 20*time.Second, func(int) {
		// another simulator's WebDriverAgent binds the port while ours starts
		ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			t.Errorf("listen: %v", err)
			return
		}
		go foreign.Serve(ln)
	})
	wantCode(t, err, errcode.ResourceLimit)
	if !errors.Is(err, ErrWDAPortTaken) || !strings.Contains(err.Error(), other) {
		t.Fatalf("err = %v", err)
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("the foreign listener got %d requests", n)
	}
	if portReserved(port) {
		t.Fatal("the port is still reserved after the failed start")
	}
}

func TestPortListenerNamesTheOtherSimulator(t *testing.T) {
	other := "99999999-1111-2222-3333-444444444444"
	r := fnRunner(func(name string, _ []string) ([]byte, []byte, error) {
		if name == "lsof" {
			return []byte("p4242\nn127.0.0.1:8100\n"), nil, nil
		}
		return []byte("/x/Devices/" + other + "/data/y\n"), nil, nil
	})
	st, why, err := WDABuild{Run: r}.portListener(t.Context(), 8100, ownedUDID)
	if st != listenerForeign || err != nil || !strings.Contains(why, other) {
		t.Fatalf("got %v, %q, %v", st, why, err)
	}
	none := fnRunner(func(name string, _ []string) ([]byte, []byte, error) {
		return nil, nil, errors.New("exit status 1")
	})
	if st, _, err := (WDABuild{Run: none}).portListener(t.Context(), 8100, ownedUDID); st != listenerNone || err != nil {
		t.Fatalf("no listener: got %v, %v", st, err)
	}
	if st, _, err := (WDABuild{Run: ownedRunner("127.0.0.1:8100", ownedUDID)}).portListener(t.Context(), 8100, ownedUDID); st != listenerOurs || err != nil {
		t.Fatalf("ours: got %v, %v", st, err)
	}
}

func fastReap(t *testing.T) {
	t.Helper()
	set := func(d time.Duration) time.Duration {
		portMu.Lock()
		defer portMu.Unlock()
		old := claimReapInterval
		claimReapInterval = d
		return old
	}
	old := set(20 * time.Millisecond)
	t.Cleanup(func() { set(old) })
}

func sleepGroup(t *testing.T) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$", "--", "sleep")
	cmd.Env = append(os.Environ(), "GO_WANT_HELPER_PROCESS=1")
	if err := setProcessGroup(cmd); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// the owner reaps its child, as WDAProcess does; a zombie leader would keep the group "alive"
	reaped := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(reaped)
	}()
	t.Cleanup(func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-reaped
	})
	return cmd
}

func waitUnreserved(t *testing.T, port int) {
	t.Helper()
	for end := time.Now().Add(3 * time.Second); portReserved(port); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the claim was never released after its group was gone")
		}
	}
}

func TestClaimReleasedWhenGroupGoneWithoutStop(t *testing.T) {
	fastReap(t)
	port := testPort(t)
	cmd := sleepGroup(t)
	c, err := reservePort(port)
	if err != nil {
		t.Fatal(err)
	}
	claimGroup(c, cmd.Process.Pid)
	// stop the group the way another process's reclaim does
	if err := StopProcessGroup(cmd.Process.Pid); err != nil {
		t.Fatal(err)
	}
	waitUnreserved(t, port)
	f, err := claimPort(port)
	if err != nil || f == nil {
		t.Fatalf("claimPort after the reap = %v, %v, want the lock free", f, err)
	}
	f.Close()
}

func TestLateReleaseKeepsTheSuccessorClaim(t *testing.T) {
	port := testPort(t)
	c1, err := reservePort(port)
	if err != nil {
		t.Fatal(err)
	}
	releasePort(port, c1)
	c2, err := reservePort(port)
	if err != nil {
		t.Fatal(err)
	}
	releasePort(port, c1) // a late, stale release
	if !portReserved(port) {
		t.Fatal("a stale release closed the successor's claim")
	}
	if f, err := claimPort(port); err != nil || f != nil {
		t.Fatalf("claimPort = %v, %v, want nil (still held)", f, err)
	}
	releasePort(port, c2)
	if portReserved(port) {
		t.Fatal("releasing the successor's own claim kept the port")
	}

	// a claim with a dead group is reaped by reservePort
	cmd := sleepGroup(t)
	c3, err := reservePort(port)
	if err != nil {
		t.Fatal(err)
	}
	claimGroup(c3, cmd.Process.Pid)
	if err := StopProcessGroup(cmd.Process.Pid); err != nil {
		t.Fatal(err)
	}
	c4, err := reservePort(port)
	if err != nil {
		t.Fatalf("reservePort did not reap the dead group's claim: %v", err)
	}
	releasePort(port, c4)
}

func TestStartWDAClaimReleasedAfterExternalReclaim(t *testing.T) {
	fastStop(t)
	fastReap(t)
	port := testPort(t)
	l := &launcher{mode: "serve"}
	b := launchBuild(t, l, ownedRunner("127.0.0.1:"+strconv.Itoa(port), ownedUDID))
	w, err := StartWDA(t.Context(), b, driver.IOS, ownedUDID, port, filepath.Join(t.TempDir(), "wda.log"), 20*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Stop()
	if err := StopProcessGroup(w.PGID()); err != nil {
		t.Fatal(err)
	}
	waitUnreserved(t, port)
	c, err := reservePort(port) // a successor claim
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Stop(); err != nil { // the late stop of the discarded object
		t.Fatal(err)
	}
	if !portReserved(port) {
		t.Fatal("the late Stop closed the successor's claim")
	}
	releasePort(port, c)
}
