package android

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/pinsay-dev/fahis/internal/driver"
)

func crashDriverWith(pid *string, ok *bool) *Driver {
	d := New(Config{Platform: driver.Android, AppID: "com.x"})
	d.pidOf = func(context.Context, string) (string, bool) { return *pid, *ok }
	return d
}

func TestCheckCrash(t *testing.T) {
	ctx := context.Background()
	pid, ok := "100", true
	d := crashDriverWith(&pid, &ok)

	// (a) not learned while another app is in front
	if got := d.checkCrash(ctx, "com.launcher"); got != "" {
		t.Fatalf("a: %q", got)
	}
	pid = "200"
	if got := d.checkCrash(ctx, "com.launcher"); got != "" {
		t.Fatalf("a2: %q", got)
	}
	d.resetPID()

	// (b) learned at 100, same pid next
	pid = "100"
	if got := d.checkCrash(ctx, "com.x"); got != "" {
		t.Fatalf("b: %q", got)
	}
	if got := d.checkCrash(ctx, "com.launcher"); got != "" {
		t.Fatalf("b2: %q", got)
	}
	// (e) cannot tell: no crash
	ok = false
	pid = "999"
	if got := d.checkCrash(ctx, "com.x"); got != "" {
		t.Fatalf("e: %q", got)
	}
	ok = true

	// (c) replaced by 200, latched
	pid = "200"
	got := d.checkCrash(ctx, "com.x")
	if !strings.Contains(got, "process 100 ended") || !strings.Contains(got, "restarted the app as process 200") {
		t.Fatalf("c: %q", got)
	}
	if again := d.checkCrash(ctx, "com.x"); again != got {
		t.Fatalf("c latched: %q vs %q", again, got)
	}
	ok = false
	if again := d.checkCrash(ctx, "com.x"); again != got {
		t.Fatalf("c latched without wire: %q", again)
	}
	ok = true
	d.resetPID()
	if got := d.checkCrash(ctx, "com.x"); got != "" {
		t.Fatalf("c reset: %q", got)
	}

	// (d) process gone after learned (200)
	pid = ""
	got = d.checkCrash(ctx, "com.x")
	if !strings.Contains(got, "process 200 ended") || strings.Contains(got, "restarted") {
		t.Fatalf("d: %q", got)
	}
}

func TestParseFatalClass(t *testing.T) {
	log := strings.Join([]string{
		"--------- beginning of crash",
		"12-05 02:00:00.000  100  100 E AndroidRuntime: FATAL EXCEPTION: main",
		"12-05 02:00:00.000  100  100 E AndroidRuntime: Process: com.x, PID: 100",
		"12-05 02:00:00.000  100  100 E AndroidRuntime: java.lang.IllegalStateException: secret token 42",
		"12-05 02:00:00.000  100  100 E AndroidRuntime: \tat com.x.Main.onCreate(Main.java:10)",
		"",
	}, "\r\n")
	got := parseFatalClass(log, "com.x", "100")
	if got != "java.lang.IllegalStateException" || strings.Contains(got, "secret") {
		t.Fatalf("got %q", got)
	}
	if got := parseFatalClass(log, "com.x", "101"); got != "" {
		t.Fatalf("wrong pid: %q", got)
	}
	if got := parseFatalClass(log, "com.y", "100"); got != "" {
		t.Fatalf("other package: %q", got)
	}
}

func TestParsePIDs(t *testing.T) {
	for _, c := range []struct {
		in   string
		want string
		ok   bool
	}{
		{"", "", true},
		{"100\n", "100", true},
		{"200 100", "100 200", true},
		{"100 200", "100 200", true},
		{"9 10", "9 10", true},
		{"pidof: /proc: Permission denied", "", false},
		{"100 abc", "", false},
		{"12345678901", "", false},
	} {
		got, ok := parsePIDs(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("parsePIDs(%q) = (%q, %v), want (%q, %v)", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestCheckCrashPIDOrderIsNotACrash(t *testing.T) {
	ctx := context.Background()
	out := "200 100"
	d := New(Config{Platform: driver.Android, AppID: "com.x"})
	d.pidOf = func(context.Context, string) (string, bool) { return parsePIDs(out) }
	if got := d.checkCrash(ctx, "com.x"); got != "" {
		t.Fatalf("learn: %q", got)
	}
	out = "100 200"
	if got := d.checkCrash(ctx, "com.x"); got != "" {
		t.Fatalf("reordered pids reported a crash: %q", got)
	}
}

func TestCheckCrashDetailCapped(t *testing.T) {
	ctx := context.Background()
	pid := "100"
	d := New(Config{Platform: driver.Android, AppID: "com.x"})
	d.pidOf = func(context.Context, string) (string, bool) { return pid, true }
	d.checkCrash(ctx, "com.x")
	pid = strings.Repeat("é", 400) // not a real pid; only the detail length matters
	got := d.checkCrash(ctx, "com.x")
	if len(got) > 512 || !utf8.ValidString(got) {
		t.Fatalf("len %d valid %v", len(got), utf8.ValidString(got))
	}
}

func TestDevicePIDWireOnly(t *testing.T) {
	runner := &fakeRunner{}
	d := New(Config{
		ADB:      NewADB("adb", runner, WithWireDialer(func(context.Context) (net.Conn, error) { return nil, errors.New("refused") })),
		Serial:   "S",
		Platform: driver.Android,
	})
	for i := 0; i < 2; i++ { // the first call disables the wire; the second meets it disabled
		if pid, ok := d.devicePID(context.Background(), "com.x"); ok || pid != "" {
			t.Fatalf("call %d: pid=%q ok=%v", i, pid, ok)
		}
	}
	if cls := d.fatalClass(context.Background(), "com.x", "100"); cls != "" {
		t.Fatalf("fatalClass = %q", cls)
	}
	if len(runner.calls) != 0 {
		t.Fatalf("host adb process spawned: %+v", runner.calls)
	}
}
