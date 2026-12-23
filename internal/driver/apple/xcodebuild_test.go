package apple

import (
	"context"
	"errors"
	"io"
	"net"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

type argRunner struct {
	name   string
	args   []string
	stdout string
	stderr string
	err    error
}

func (r *argRunner) Run(_ context.Context, name string, args []string, _ io.Reader) ([]byte, []byte, error) {
	r.name, r.args = name, args
	return []byte(r.stdout), []byte(r.stderr), r.err
}

func TestSchemeNames(t *testing.T) {
	b := WDABuild{}
	if s, err := b.Scheme(driver.IOS); err != nil || s != "WebDriverAgentRunner" {
		t.Fatalf("ios = %q, %v", s, err)
	}
	if s, err := b.Scheme(driver.TVOS); err != nil || s != "WebDriverAgentRunner_tvOS" {
		t.Fatalf("tvos = %q, %v", s, err)
	}
	_, err := b.Scheme(driver.Android)
	wantCode(t, err, errcode.InvalidInput)
}

func TestBuildForTestingArgs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the local Apple driver (xcodebuild, simctl, WDA) runs only on macOS; Windows controllers reach iOS through a worker (SPEC 14)")
	}
	for p, scheme := range map[driver.Platform]string{driver.IOS: "WebDriverAgentRunner", driver.TVOS: "WebDriverAgentRunner_tvOS"} {
		r := &argRunner{}
		b := WDABuild{Run: r, ProjectDir: "/c/wda/16.16.0/package", DerivedData: "/c/wda/16.16.0/dd-" + string(p)}
		if err := b.BuildForTesting(t.Context(), p, ownedUDID); err != nil {
			t.Fatal(err)
		}
		want := []string{"build-for-testing",
			"-project", "/c/wda/16.16.0/package/WebDriverAgent.xcodeproj",
			"-scheme", scheme,
			"-destination", "id=" + ownedUDID,
			"-derivedDataPath", "/c/wda/16.16.0/dd-" + string(p),
			"CODE_SIGNING_ALLOWED=NO"}
		if r.name != "xcodebuild" || !reflect.DeepEqual(r.args, want) {
			t.Fatalf("%s: %s %v", p, r.name, r.args)
		}
	}
}

func TestBuildForTestingFailureTail(t *testing.T) {
	var out strings.Builder
	for i := 1; i <= 100; i++ {
		out.WriteString("line " + strconv.Itoa(i) + "   \n\n")
	}
	r := &argRunner{stdout: out.String(), stderr: "error: signing failed\n", err: errors.New("xcodebuild build-for-testing: exit status 65")}
	b := WDABuild{Run: r, ProjectDir: "/p", DerivedData: "/d"}
	err := b.BuildForTesting(t.Context(), driver.IOS, ownedUDID)
	wantCode(t, err, errcode.DriverError)
	msg := err.Error()
	if !strings.Contains(msg, "error: signing failed") || !strings.Contains(msg, "line 100") || strings.Contains(msg, "line 50\n") {
		t.Fatalf("tail wrong: %s", msg)
	}
	e, _ := errcode.As(err)
	if n := strings.Count(e.Message, "\n"); n != 40 { // header line + 40 lines = 40 newlines
		t.Fatalf("message has %d newlines", n)
	}
}

func TestBuildForTestingInvalid(t *testing.T) {
	r := &argRunner{}
	b := WDABuild{Run: r, ProjectDir: "/p", DerivedData: "/d"}
	wantCode(t, b.BuildForTesting(t.Context(), driver.IOS, "booted"), errcode.InvalidInput)
	wantCode(t, b.BuildForTesting(t.Context(), driver.Android, ownedUDID), errcode.InvalidInput)
	wantCode(t, WDABuild{Run: r}.BuildForTesting(t.Context(), driver.IOS, ownedUDID), errcode.InvalidInput)
	if r.name != "" {
		t.Fatal("xcodebuild ran")
	}
}

func TestBuildForTestingResourceLimitPassesThrough(t *testing.T) {
	r := &argRunner{err: errcode.New(errcode.ResourceLimit, "too much")}
	wantCode(t, WDABuild{Run: r, ProjectDir: "/p", DerivedData: "/d"}.BuildForTesting(t.Context(), driver.IOS, ownedUDID), errcode.ResourceLimit)
}

func TestStartWDAArgsValidated(t *testing.T) {
	b := WDABuild{ProjectDir: "/p", DerivedData: "/d"}
	_, err := StartWDA(t.Context(), b, driver.IOS, "x", 8100, "/tmp/log", 0)
	wantCode(t, err, errcode.InvalidInput)
	_, err = StartWDA(t.Context(), b, driver.IOS, ownedUDID, 0, "/tmp/log", 0)
	wantCode(t, err, errcode.InvalidInput)
	_, err = StartWDA(t.Context(), b, driver.IOS, ownedUDID, 8100, "", 0)
	wantCode(t, err, errcode.InvalidInput)
}

func TestStartWDAArgsLayout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the local Apple driver (xcodebuild, simctl, WDA) runs only on macOS; Windows controllers reach iOS through a worker (SPEC 14)")
	}
	b := WDABuild{ProjectDir: "/p", DerivedData: "/d"}
	got, err := b.args("test-without-building", driver.TVOS, ownedUDID, "USE_PORT=8123")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"test-without-building", "-project", "/p/WebDriverAgent.xcodeproj", "-scheme", "WebDriverAgentRunner_tvOS",
		"-destination", "id=" + ownedUDID, "-derivedDataPath", "/d", "USE_PORT=8123"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %v", got)
	}
}

// The range is below every OS's default dynamic range (Windows and macOS 49152-65535, Linux 32768-60999): the OS hands a port
// of that range to the next program that asks for any free port, so a port FreePort found there could be taken again
// before this test listens on it (Windows CI, port 64906). 30000-30999 is testPort's.
func TestFreePort(t *testing.T) {
	var l net.Listener
	busy := 0
	for p := 31000; p <= 31900 && l == nil; p++ {
		if c, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(p)); err == nil {
			l, busy = c, p
		}
	}
	if l == nil {
		t.Fatal("no port to listen on in 31000-31900")
	}
	defer l.Close()
	got, err := FreePort(busy, busy+99)
	if err != nil {
		t.Fatal(err)
	}
	if got <= busy || got > busy+99 {
		t.Fatalf("FreePort = %d, want a port after the busy %d and at most %d", got, busy, busy+99)
	}
	l2, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(got))
	if err != nil {
		t.Fatalf("port %d not free: %v", got, err)
	}
	l2.Close()
}

func TestFreePortNoneAndInvalid(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	busy := l.Addr().(*net.TCPAddr).Port
	_, err = FreePort(busy, busy)
	wantCode(t, err, errcode.ResourceLimit)
	_, err = FreePort(9, 8)
	wantCode(t, err, errcode.InvalidInput)
	_, err = FreePort(0, 10)
	wantCode(t, err, errcode.InvalidInput)
}

func TestLimitWriter(t *testing.T) {
	var sb strings.Builder
	w := &limitWriter{w: &sb, left: 5}
	if n, err := w.Write([]byte("abc")); n != 3 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := w.Write([]byte("defgh")); n != 5 || err != nil {
		t.Fatal(n, err)
	}
	if n, err := w.Write([]byte("more")); n != 4 || err != nil {
		t.Fatal(n, err)
	}
	if sb.String() != "abcde" {
		t.Fatalf("kept %q", sb.String())
	}
}

func TestXcodebuildEnvDropsCompilerVariables(t *testing.T) {
	got := xcodebuildEnv([]string{"HOME=/h", "CPATH=/usr/local/include", "SDKROOT=/x", "LIBRARY_PATH=/l", "CPATHX=keep", "PATH=/bin"})
	if strings.Join(got, "|") != "HOME=/h|CPATHX=keep|PATH=/bin" {
		t.Fatalf("env = %v", got)
	}
}

func TestFailureReportKeepsEarlyErrorLine(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("error: include location '/usr/local/include' is unsafe\n")
	for i := 0; i < 100; i++ {
		sb.WriteString("noise " + strconv.Itoa(i) + "\n")
	}
	got := failureReport([]byte(sb.String()))
	if !strings.HasPrefix(got, "error: include location") || !strings.HasSuffix(got, "noise 99") || strings.Contains(got, "noise 10\n") {
		t.Fatalf("report = %s", got)
	}
}
