package android

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

var logStart = time.Date(0, 12, 29, 7, 3, 0, 0, time.UTC)

// amLine is a line the activity manager writes ms after logStart (the wording of Android 11 and 13, Samsung S21 and S23).
func amLine(ms int, text string) string {
	at := logStart.Add(time.Duration(ms) * time.Millisecond)
	return at.Format("01-02 15:04:05.000") + "  2612  2805 I ActivityManager: " + text
}

func startLine(ms, pid int, pkg, why string) string {
	return amLine(ms, fmt.Sprintf("Start proc %d:%s/u0a65 for %s {%s/%s.Main}", pid, pkg, why, pkg, pkg))
}

func diedLine(ms, pid int, pkg string) string {
	return amLine(ms, fmt.Sprintf("Process %s (pid %d) has died: fg  TOP (401,3231)", pkg, pid))
}

// loopLines is an app that ends n times, every `every` ms, and is started again each time.
func loopLines(from, every, n int, pkg string) []string {
	out := []string{startLine(from, 100, pkg, "next-top-activity")}
	for i := range n {
		at := from + (i+1)*every
		out = append(out, diedLine(at-10, 100+i, pkg), startLine(at, 101+i, pkg, "top-activity"))
	}
	return out
}

func TestRestartLoop(t *testing.T) {
	const pkg = "com.x"
	cat := func(parts ...[]string) []string {
		var out []string
		for _, p := range parts {
			out = append(out, p...)
		}
		return out
	}
	one := func(l ...string) []string { return l }
	clock := func(ms int) string {
		return logStart.Add(time.Duration(ms) * time.Millisecond).Format("01-02 15:04:05.000")
	}
	for name, tc := range map[string]struct {
		log  []string
		want int
	}{
		"a loop":                       {loopLines(0, 130, 20, pkg), 20},
		"a loop, cut at both ends":     {loopLines(0, 130, 20, pkg)[3:39], 18},
		"a slow loop":                  {loopLines(0, 3000, 6, pkg), 5}, // the first end is older than the window
		"a loop on an old Android":     {strings.Split(strings.ReplaceAll(strings.Join(loopLines(0, 130, 4, pkg), "\n"), "top-activity", "activity"), "\n"), 4},
		"two ends":                     {loopLines(0, 130, 2, pkg), 0},
		"an app that starts slowly":    {one(startLine(0, 100, pkg, "top-activity"), clock(10200)), 0},
		"alive after three restarts":   {cat(loopLines(0, 130, 3, pkg), one(clock(6000))), 0},
		"a loop that ended long ago":   {cat(loopLines(0, 130, 20, pkg), one(clock(60000), startLine(61000, 900, pkg, "top-activity"))), 0},
		"stopped by somebody":          {cat(loopLines(0, 130, 20, pkg), one(amLine(2700, "Force stopping com.x appid=11065 user=0: from pid 24755"))), 0},
		"stopped, then a new start":    {cat(loopLines(0, 130, 20, pkg), one(amLine(2700, "Force stopping com.x appid=11065 user=0: from pid 1"), startLine(2800, 900, pkg, "top-activity"))), 0},
		"another app's loop":           {cat(one(startLine(0, 100, pkg, "top-activity")), loopLines(10, 130, 20, "com.x.other")), 0},
		"the app's second process":     {cat(one(startLine(0, 100, pkg, "top-activity")), loopLines(10, 130, 20, "com.x:push")), 0},
		"a service that is restarted":  {strings.Split(strings.ReplaceAll(strings.Join(loopLines(0, 130, 20, pkg), "\n"), "top-activity", "service"), "\n"), 0},
		"over, then a service starts":  {cat(loopLines(0, 130, 3, pkg), one(diedLine(9000, 103, pkg), startLine(11000, 104, pkg, "service"), clock(12000))), 0},
		"ends without a start":         {one(diedLine(0, 1, pkg), diedLine(100, 2, pkg), diedLine(200, 3, pkg), diedLine(300, 4, pkg)), 0},
		"the app's own log looks like": {one("12-29 07:03:00.000  9  9 I MyApp   : ActivityManager: Process com.x (pid 1) has died: fg  TOP"), 0},
		"no log":                       {nil, 0},
	} {
		t.Run(name, func(t *testing.T) {
			if got := restartLoop(strings.Join(tc.log, "\n"), pkg); got != tc.want {
				t.Errorf("got %d, want %d", got, tc.want)
			}
		})
	}
}

// Only the answer for a missing window is looked into, and only the log decides.
func TestEndedWhileStartingKeepsOtherErrors(t *testing.T) {
	loop := strings.Join(loopLines(0, 130, 20, "com.x"), "\n")
	noRoot := errcode.New(errcode.DriverError, "unknown error: Timed out after 10093ms waiting for the root AccessibilityNodeInfo in the active window.")
	for name, tc := range map[string]struct {
		err   error
		log   string
		ok    bool
		reads int
	}{
		"another failure":           {errcode.New(errcode.DriverError, "UIA2 transport error"), loop, true, 0},
		"a slow app":                {noRoot, startLine(0, 1, "com.x", "top-activity"), true, 1},
		"a log that cannot be read": {noRoot, loop, false, 1},
	} {
		t.Run(name, func(t *testing.T) {
			reads := 0
			d := New(Config{Platform: driver.Android, AppID: "com.x", DeviceLog: func(context.Context) (string, bool) { reads++; return tc.log, tc.ok }})
			if got := d.endedWhileStarting(t.Context(), tc.err); got != tc.err || errors.Is(got, driver.ErrAppCrashed) || reads != tc.reads || d.keepsEnding != nil {
				t.Errorf("%v, reads %d", got, reads)
			}
		})
	}
}

// logRunner answers every device command with a loop that is over, and keeps the command.
type logRunner struct{ line *string }

func (r logRunner) Run(_ context.Context, _ string, args []string, _ io.Reader) ([]byte, []byte, error) {
	*r.line = args[len(args)-1]
	return []byte(strings.Join(loopLines(0, 130, 3, "com.x"), "\n") + "\n12-29 07:03:10.000\n" + crashLogDone + "\n"), nil, nil
}

func TestSystemLogEndsWithTheDevicesTime(t *testing.T) {
	var line string
	d := NewADB("adb", logRunner{&line})
	log, ok := systemLog(t.Context(), d, "s")
	if !ok || !strings.Contains(line, "-b system ") || !strings.Contains(line, "date '+%m-%d %H:%M:%S.999'") || restartLoop(log, "com.x") != 0 {
		t.Errorf("%v %q: an app alive for 10 s is no loop", ok, line)
	}
}

// crashRunner answers the read of the crash log and counts it.
type crashRunner struct {
	log   string
	reads *int
}

func (r crashRunner) Run(_ context.Context, _ string, args []string, _ io.Reader) ([]byte, []byte, error) {
	if !strings.Contains(args[len(args)-1], "logcat -b crash -d -T 1798105922.747 ") {
		return nil, nil, errors.New("unexpected command")
	}
	*r.reads++
	if r.log == "" {
		return nil, nil, errors.New("refused")
	}
	return []byte(r.log), nil, nil
}

// An app that left the front right after the setup launch saw it there: locally only the crash log proves a crash.
func TestCrashRightAfterTheSetupLaunch(t *testing.T) {
	const head = "12-24 12:00:01.000  4242  4242 E AndroidRuntime: "
	for name, tc := range map[string]struct{ log, want string }{
		"a crash": {head + "FATAL EXCEPTION: main\n" + head + "Process: com.x, PID: 4242\n" + head + "java.lang.IllegalStateException: private\n" +
			crashLogDone + "\n", "process 4242 ended; java.lang.IllegalStateException"},
		"in the background":  {crashLogDone + "\n", ""},
		"the log is refused": {"", ""},
	} {
		t.Run(name, func(t *testing.T) {
			reads := 0
			d := New(Config{ADB: NewADB("adb", crashRunner{tc.log, &reads}), Serial: "s", Platform: driver.Android, AppID: "com.x"})
			d.pidOf = func(context.Context, string) (string, bool) { return "", true }
			if got, _, _ := d.checkCrash(t.Context(), "com.launcher"); got != "" || reads != 0 {
				t.Fatalf("no launch noted: %q, reads %d", got, reads)
			}
			d.NoteLaunched(time.Now(), "1798105922.747")
			for range 2 {
				if got, changed, _ := d.checkCrash(t.Context(), "com.launcher"); got != tc.want || changed {
					t.Fatalf("%q, changed %v; want %q", got, changed, tc.want)
				}
			}
			d.resetPID()
			if got, _, _ := d.checkCrash(t.Context(), "com.launcher"); got != "" {
				t.Fatalf("after a reset: %q", got)
			}
			// Seen in front since: the pid decides from here on, not the log.
			d.NoteLaunched(time.Now(), "1798105922.747")
			d.pidOf = func(context.Context, string) (string, bool) { return "7", true }
			reads = 0
			d.checkCrash(t.Context(), "com.x")
			if got, _, _ := d.checkCrash(t.Context(), "com.launcher"); got != "" || reads != 0 {
				t.Fatalf("alive in the background: %q, reads %d", got, reads)
			}
		})
	}
}

// Behind a hub a phone may keep a crashed app's process (state 3) while it shows a message: the device's log is read once.
func TestHubCrashRightAfterTheSetupLaunch(t *testing.T) {
	const rt = "12-29 07:27:12.235  4242  4242 E AndroidRuntime: "
	const now = "\n12-29 07:27:13.500"
	record := rt + "FATAL EXCEPTION: main\n" + rt + "Process: com.x, PID: 4242\n" + rt + "java.lang.IllegalStateException: private"
	start := func(at string, pid int) string {
		return fmt.Sprintf("12-29 07:27:%s  1351  1421 I ActivityManager: Start proc %d:com.x/u0a65 for top-activity {com.x/.Main}\n", at, pid)
	}
	tombstone := "12-29 07:27:12.500  99  99 F DEBUG   : pid: 4242, tid: 4242, name: x  >>> com.x <<<"
	crash := record + now
	for name, tc := range map[string]struct {
		log    string
		ok     bool
		noted  bool
		want   string
		nReads int
	}{
		"a crash":                        {crash, true, true, "process 4242 ended; java.lang.IllegalStateException", 1},
		"sent to the background":         {start("11.000", 1) + now[1:], true, true, "", 1},
		"an earlier crash, then a start": {record + "\n" + start("13.000", 4300) + now[1:], true, true, "", 1},
		"a crash of this launch":         {start("12.000", 4242) + crash, true, true, "process 4242 ended; java.lang.IllegalStateException", 1},
		"an earlier process's tombstone": {start("12.000", 4300) + tombstone + now, true, true, "", 1},
		"a crash before this launch":     {record + "\n12-29 07:27:40.000", true, true, "", 1},
		"the log cannot be read":         {crash, false, true, "", 1},
		"no setup launch":                {crash, true, false, "", 0},
	} {
		t.Run(name, func(t *testing.T) {
			state, err, calls, reads := 3, error(nil), 0, 0
			d := hubDriver(&state, &err, &calls)
			d.cfg.DeviceLog = func(context.Context) (string, bool) { reads++; return tc.log, tc.ok }
			if tc.noted {
				d.NoteLaunched(time.Now().Add(-5*time.Second), "")
			} else {
				d.checkCrash(t.Context(), "com.x")
			}
			for range 3 {
				if got, changed, unread := d.checkCrash(t.Context(), "com.android.launcher"); got != tc.want || changed || unread {
					t.Fatalf("%q, changed %v, unread %v; want %q", got, changed, unread, tc.want)
				}
			}
			if reads != tc.nReads {
				t.Fatalf("log read %d times, want %d", reads, tc.nReads)
			}
		})
	}
}

// Seen in front at an observation, the app is past its launch: leaving it later reads no log (a slow read would use up a
// later step's time).
func TestHubLaunchLogIsNotReadLater(t *testing.T) {
	state, err, calls, reads := 3, error(nil), 0, 0
	d := hubDriver(&state, &err, &calls)
	d.cfg.DeviceLog = func(context.Context) (string, bool) { reads++; return "", true }
	d.NoteLaunched(time.Now(), "")
	d.checkCrash(t.Context(), "com.x")
	if got, _, _ := d.checkCrash(t.Context(), "com.android.launcher"); got != "" || reads != 0 {
		t.Fatalf("%q, log read %d times", got, reads)
	}
}

// What was read before the app was launched or stopped again says nothing about the new process.
func TestAReadThatAResetOvertakesIsNotLatched(t *testing.T) {
	state, err, calls := 3, error(nil), 0
	d := hubDriver(&state, &err, &calls)
	line := ""
	d.cfg.ADB = NewADB("adb", logRunner{&line})
	d.cfg.DeviceLog = func(context.Context) (string, bool) {
		d.resetPID()
		return "12-29 07:27:12.235  4242  4242 E AndroidRuntime: Process: com.x, PID: 4242\n12-29 07:27:13.000", true
	}
	d.NoteLaunched(time.Now().Add(-5*time.Second), "")
	if got, _, _ := d.checkCrash(t.Context(), "com.android.launcher"); got != "" || d.crash != "" {
		t.Errorf("crash %q, latched %q", got, d.crash)
	}
	d.cfg.DeviceLog = func(context.Context) (string, bool) {
		d.resetPID()
		return strings.Join(loopLines(0, 130, 20, "com.x"), "\n"), true
	}
	noRoot := errcode.New(errcode.DriverError, "waiting for the root AccessibilityNodeInfo")
	if got := d.endedWhileStarting(t.Context(), noRoot); !errors.Is(got, driver.ErrAppCrashed) || d.keepsEnding != nil {
		t.Errorf("%v, latched %v", got, d.keepsEnding)
	}
}

// stopRunner fails with ctx's error, or refuses the stop.
type stopRunner struct{ refuse bool }

func (r stopRunner) Run(ctx context.Context, _ string, _ []string, _ io.Reader) ([]byte, []byte, error) {
	if r.refuse {
		return nil, nil, errors.New("refused")
	}
	return nil, nil, ctx.Err()
}

// The step's time may be used up when the loop is proven: the app is stopped all the same, and a stop that failed is said.
func TestALoopIsStoppedAfterTheStepsTime(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	read := func(context.Context) (string, bool) { return strings.Join(loopLines(0, 130, 20, "com.x"), "\n"), true }
	for refuse, want := range map[bool]string{false: "; Fahis stopped the app", true: "; Fahis could not stop the app"} {
		if err := stopRestartLoop(ctx, NewADB("adb", stopRunner{refuse}), "s", "com.x", false, read); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("refuse %v: %v", refuse, err)
		}
	}
}

// A read-only session only observes: the loop is reported and the app is left alone.
func TestAReadOnlySessionStopsNothing(t *testing.T) {
	line := ""
	d := New(Config{ADB: NewADB("adb", logRunner{&line}), Serial: "s", Platform: driver.Android, AppID: "com.x", ReadOnly: true,
		DeviceLog: func(context.Context) (string, bool) { return strings.Join(loopLines(0, 130, 20, "com.x"), "\n"), true }})
	err := d.endedWhileStarting(t.Context(), errcode.New(errcode.DriverError, "waiting for the root AccessibilityNodeInfo"))
	if !errors.Is(err, driver.ErrAppCrashed) || !strings.Contains(err.Error(), "this read-only session leaves the app as it is") || line != "" || d.keepsEnding != nil {
		t.Fatalf("%v; device command %q, latched %v", err, line, d.keepsEnding)
	}
}
