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
	if got, _, _ := d.checkCrash(ctx, "com.launcher"); got != "" {
		t.Fatalf("a: %q", got)
	}
	pid = "200"
	if got, _, _ := d.checkCrash(ctx, "com.launcher"); got != "" {
		t.Fatalf("a2: %q", got)
	}
	d.resetPID()

	// (b) learned at 100, same pid next
	pid = "100"
	if got, _, _ := d.checkCrash(ctx, "com.x"); got != "" {
		t.Fatalf("b: %q", got)
	}
	if got, _, _ := d.checkCrash(ctx, "com.launcher"); got != "" {
		t.Fatalf("b2: %q", got)
	}
	// (e) cannot tell: no crash
	ok = false
	pid = "999"
	if got, _, _ := d.checkCrash(ctx, "com.x"); got != "" {
		t.Fatalf("e: %q", got)
	}
	ok = true

	// (c) replaced by 200, latched
	pid = "200"
	got, _, _ := d.checkCrash(ctx, "com.x")
	if !strings.Contains(got, "process 100 ended") || !strings.Contains(got, "restarted the app as process 200") {
		t.Fatalf("c: %q", got)
	}
	if again, _, _ := d.checkCrash(ctx, "com.x"); again != got {
		t.Fatalf("c latched: %q vs %q", again, got)
	}
	ok = false
	if again, _, _ := d.checkCrash(ctx, "com.x"); again != got {
		t.Fatalf("c latched without wire: %q", again)
	}
	ok = true
	d.resetPID()
	if got, _, _ := d.checkCrash(ctx, "com.x"); got != "" {
		t.Fatalf("c reset: %q", got)
	}

	// (d) process gone after learned (200)
	pid = ""
	got, _, _ = d.checkCrash(ctx, "com.x")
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
	if got, _, _ := d.checkCrash(ctx, "com.x"); got != "" {
		t.Fatalf("learn: %q", got)
	}
	out = "100 200"
	if got, _, _ := d.checkCrash(ctx, "com.x"); got != "" {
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
	got, _, _ := d.checkCrash(ctx, "com.x")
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
	if out, ok := d.deviceCrashLog(context.Background()); ok || out != "" {
		t.Fatalf("deviceCrashLog = (%q, %v)", out, ok)
	}
	if len(runner.calls) != 0 {
		t.Fatalf("host adb process spawned: %+v", runner.calls)
	}
}

// crashLogDriver is a driver whose pid and crash log are set by the test.
func crashLogDriver(pid, log *string, logOK *bool) *Driver {
	d := New(Config{Platform: driver.Android, AppID: "com.x"})
	d.pidOf = func(context.Context, string) (string, bool) { return *pid, true }
	d.crashLog = func(context.Context) (string, bool) { return *log, *logOK }
	return d
}

// B4: a process change is a crash only when the crash log records one for the ended process. An app that restarts
// itself (or Android ending it) leaves no record: the detail says so and changed is true. An unreadable log cannot tell.
func TestCheckCrashProcessChanged(t *testing.T) {
	ctx := context.Background()
	const empty = "--------- beginning of crash\n"
	javaCrash := func(p string) string {
		return empty + "12-05 02:00:00.000 " + p + " " + p + " E AndroidRuntime: FATAL EXCEPTION: main\n" +
			"12-05 02:00:00.000 " + p + " " + p + " E AndroidRuntime: Process: com.x, PID: " + p + "\n" +
			"12-05 02:00:00.000 " + p + " " + p + " E AndroidRuntime: java.lang.IllegalStateException: secret\n"
	}
	native := empty + "12-05 02:00:00.000 500 500 F libc    : Fatal signal 11 (SIGSEGV), code 1 (SEGV_MAPERR), fault addr 0x0 in tid 500 (com.x), pid 500 (com.x)\n"
	for _, c := range []struct {
		name, log  string
		logOK      bool
		base, next string
		changed    bool
		want, not  string
	}{
		{"restart, no crash logged", empty, true, "100", "200", true, "process 100 ended; Android restarted the app as process 200; no crash in the device's crash log", ""},
		{"gone, no crash logged", empty, true, "100", "", true, "process 100 ended; no crash in the device's crash log", "restarted"},
		{"another pid's crash only", javaCrash("101"), true, "100", "200", true, "no crash in the device's crash log", "Exception"},
		{"java crash", javaCrash("300"), true, "300", "400", false, "process 300 ended; Android restarted the app as process 400; java.lang.IllegalStateException", "no crash"},
		{"native crash", native, true, "500", "", false, "process 500 ended", "no crash"},
		{"log unreadable", "", false, "100", "200", false, "process 100 ended; Android restarted the app as process 200", "no crash"},
		{"deep java stack", "12-05 02:00:00.000  600  600 E AndroidRuntime: \tat com.x.Main.recurse(Main.java:10)\n", true, "600", "", false, "process 600 ended", "no crash"},
		{"tombstone only", "12-05 02:00:00.000  900  900 F DEBUG   : pid: 700, tid: 700, name: main  >>> com.x <<<\n", true, "700", "", false, "process 700 ended", "no crash"},
		{"second pid's java crash", javaCrash("200"), true, "100 200", "300", false, "java.lang.IllegalStateException", "no crash"},
	} {
		t.Run(c.name, func(t *testing.T) {
			pid, log, logOK := c.base, c.log, c.logOK
			d := crashLogDriver(&pid, &log, &logOK)
			if got, changed, _ := d.checkCrash(ctx, "com.x"); got != "" || changed {
				t.Fatalf("learn: %q %v", got, changed)
			}
			pid = c.next
			got, changed, _ := d.checkCrash(ctx, "com.x")
			if got != c.want && !strings.Contains(got, c.want) || changed != c.changed || c.not != "" && strings.Contains(got, c.not) {
				t.Fatalf("got (%q, %v), want %q containing, changed %v, without %q", got, changed, c.want, c.changed, c.not)
			}
			if strings.Contains(got, "secret") {
				t.Fatalf("exception message leaked: %q", got)
			}
			if again, ch, _ := d.checkCrash(ctx, "com.x"); again != got || ch != changed {
				t.Fatalf("latched: (%q, %v)", again, ch)
			}
			d.resetPID()
			if again, ch, _ := d.checkCrash(ctx, "com.x"); again != "" || ch {
				t.Fatalf("after reset: (%q, %v)", again, ch)
			}
		})
	}
}

func TestCrashLogged(t *testing.T) {
	java := "12-05 02:00:00.000  100  100 E AndroidRuntime: Process: com.x, PID: 100\r\n"
	sig := "12-05 02:00:00.000  100  100 F libc    : Fatal signal 6 (SIGABRT), code -1 (SI_QUEUE) in tid 100 (main), pid 100 (com.x)\n"
	tomb := "12-05 02:00:00.000  900  900 F DEBUG   : pid: 100, tid: 100, name: main  >>> com.x <<<\n"
	// deep: a Java crash's tail only, its FATAL EXCEPTION and Process: lines pushed out of the read
	deep := "12-05 02:00:00.000  300  300 E AndroidRuntime: \tat com.x.Main.recurse(Main.java:10)\n" +
		"12-05 02:00:00.000  300  300 E AndroidRuntime: \tat com.x.Main.recurse(Main.java:10)\n" +
		"12-05 02:00:00.000  301  301 I Other   : \tat nothing\n"
	sigOther := "12-05 02:00:00.000  100  100 F libc    : Fatal signal 11 (SIGSEGV), code 1 (SEGV_MAPERR) in tid 100 (main), pid 100 (com.other)\n"
	sigLong := "12-05 02:00:00.000  100  100 F libc    : Fatal signal 6 (SIGABRT), code -1 (SI_QUEUE) in tid 100 (main), pid 100 (his.example.app)\n" // last 15 bytes of dev.pinsay.fahis.example.app
	sigLongHead := strings.Replace(sigLong, "(his.example.app)", "(dev.pinsay.fahi)", 1)                                                              // first 15 bytes
	for _, c := range []struct {
		out, pkg, pid string
		want          bool
	}{
		{java, "com.x", "100", true},
		{java, "com.x", "10", false},
		{java, "com.x", "1100", false},
		{java, "com.y", "100", false},
		{sig, "com.x", "100", true},
		{sig, "com.x", "10", false},
		{tomb, "com.x", "100", true},
		{tomb, "com.y", "100", false},
		{tomb, "com.x", "10", false},
		{deep, "com.x", "300", true},
		{deep, "com.x", "301", false},
		{deep + "12-05 02:00:00.000  300  300 E AndroidRuntime: Process: com.y, PID: 300\n", "com.x", "300", false},
		{sigOther, "com.x", "100", false},
		{sigLong, "dev.pinsay.fahis.example.app", "100", true},
		{sigLongHead, "dev.pinsay.fahis.example.app", "100", true},
		{sigLong, "dev.pinsay.fahis.other.app", "100", false},
		{"--------- beginning of crash\n", "com.x", "100", false},
		{"", "com.x", "100", false},
	} {
		if got := crashLogged(c.out, c.pkg, c.pid); got != c.want {
			t.Errorf("crashLogged(%q, %q, %q) = %v, want %v", c.out, c.pkg, c.pid, got, c.want)
		}
	}
}

func TestParseCrashLogOutput(t *testing.T) {
	for _, c := range []struct {
		in, out string
		ok      bool
	}{
		{"--------- beginning of crash\nline\n" + crashLogDone + "\n", "--------- beginning of crash\nline\n", true},
		{crashLogDone + "\n", "", true},
		{"logcat: permission denied\n", "", false},
		{"", "", false},
		{"line\r\n" + crashLogDone + "\r\n", "line\n", true},
		{"logcat: error" + crashLogDone + "\n", "", false},
		{crashLogDone + "\nerror\n", "", false},
	} {
		out, ok := parseCrashLogOutput(c.in)
		if out != c.out || ok != c.ok {
			t.Errorf("parseCrashLogOutput(%q) = (%q, %v), want (%q, %v)", c.in, out, ok, c.out, c.ok)
		}
	}
}

// A process change stays latched, with its wording, while the pid cannot be read.
func TestCheckCrashChangedLatchedWithoutPid(t *testing.T) {
	ctx := context.Background()
	pid, ok := "100", true
	d := crashDriverWith(&pid, &ok)
	d.crashLog = func(context.Context) (string, bool) { return "--------- beginning of crash\n", true }
	d.checkCrash(ctx, "com.x")
	pid = "200"
	got, changed, _ := d.checkCrash(ctx, "com.x")
	if !changed || !strings.Contains(got, "no crash in the device's crash log") {
		t.Fatalf("got (%q, %v)", got, changed)
	}
	ok = false
	if again, ch, _ := d.checkCrash(ctx, "com.x"); again != got || !ch {
		t.Fatalf("latched without pid: (%q, %v)", again, ch)
	}
}

// CodeRabbit #34: a pid set that only grows ended nothing; when it later loses a pid, only that one is named and checked.
func TestCheckCrashOnlyVanishedPIDs(t *testing.T) {
	ctx := context.Background()
	pid, log, logOK := "100", "--------- beginning of crash\n", true
	d := crashLogDriver(&pid, &log, &logOK)
	d.checkCrash(ctx, "com.x")
	pid = "100 200" // Android added a process; 100 is still alive
	if got, ch, _ := d.checkCrash(ctx, "com.x"); got != "" || ch {
		t.Fatalf("added only: (%q, %v)", got, ch)
	}
	pid = "200" // now 100 is gone
	got, ch, _ := d.checkCrash(ctx, "com.x")
	if got != "process 100 ended; no crash in the device's crash log" || !ch {
		t.Fatalf("vanished: (%q, %v)", got, ch)
	}

	// A crash record of a surviving pid does not count; the new pid is named as the restart.
	d.resetPID()
	pid = "100 200"
	d.checkCrash(ctx, "com.x")
	log = "--------- beginning of crash\n" +
		"12-05 02:00:00.000  200  200 E AndroidRuntime: Process: com.x, PID: 200\n" +
		"12-05 02:00:00.000  200  200 E AndroidRuntime: java.lang.IllegalStateException: x\n"
	pid = "200 300"
	got, ch, _ = d.checkCrash(ctx, "com.x")
	if got != "process 100 ended; Android restarted the app as process 300; no crash in the device's crash log" || !ch {
		t.Fatalf("survivor's record: (%q, %v)", got, ch)
	}
}

// CodeRabbit #34: the class comes from the crashed pid's own lines, never from an interleaved line of another process.
func TestParseFatalClassSamePID(t *testing.T) {
	head := "12-05 02:00:00.000  100  100 E AndroidRuntime: Process: com.x, PID: 100\n"
	other := "12-05 02:00:00.000  555  555 E AndroidRuntime: com.other.SecretException: x\n"
	own := "12-05 02:00:00.000  100  100 E AndroidRuntime: java.lang.IllegalStateException: y\n"
	if got := parseFatalClass(head+other+own, "com.x", "100"); got != "java.lang.IllegalStateException" {
		t.Fatalf("interleaved: %q", got)
	}
	if got := parseFatalClass(head+other, "com.x", "100"); got != "" {
		t.Fatalf("other pid only: %q", got)
	}
}
