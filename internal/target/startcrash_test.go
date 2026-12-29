package target

import (
	"context"
	"errors"
	"io"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/android"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// shortLaunchWait makes the setup launch's waits short for one test.
func shortLaunchWait(t *testing.T) {
	t.Helper()
	a, b, c, d := launchTimeout, startEndedRecheck, foregroundTimeout, foregroundPoll
	launchTimeout, startEndedRecheck, foregroundTimeout, foregroundPoll = 30*time.Millisecond, time.Millisecond, 30*time.Millisecond, 5*time.Millisecond
	t.Cleanup(func() { launchTimeout, startEndedRecheck, foregroundTimeout, foregroundPoll = a, b, c, d })
}

// hubLaunch opens an Android hub session with setup.launch whose app never comes to the front; states are the answers
// of queryAppState in turn (the last repeats; "" is an HTTP 500).
func hubLaunch(t *testing.T, states ...string) (asked int, err error) {
	t.Helper()
	asked, _, err = hubLaunchVerdict(t, states...)
	return asked, err
}

// hubLaunchVerdict is hubLaunch that also returns the verdict sent for the session.
func hubLaunchVerdict(t *testing.T, states ...string) (asked int, verdict url.Values, err error) {
	t.Helper()
	shortLaunchWait(t)
	srv, x := tbSetup(t)
	srv.Hub["GET /appium/device/current_package"] = func([]byte) (int, string) { return 200, `{"value":"com.android.launcher"}` }
	exec := srv.Hub["POST /execute/sync"]
	var n atomic.Int32
	srv.Hub["POST /execute/sync"] = func(b []byte) (int, string) {
		if !strings.Contains(string(b), "mobile: queryAppState") {
			if exec != nil {
				return exec(b)
			}
			return 200, `{"value":null}`
		}
		s := states[min(int(n.Add(1))-1, len(states)-1)]
		if s == "" {
			return 500, `{"value":{"error":"unknown error","message":"boom"}}`
		}
		return 200, `{"value":` + s + `}`
	}
	o := tbOpts(t, tbConfig(srv, nil), "s1", "a.fahis.yaml")
	o.Launch = true
	_, err = x.Open(context.Background(), o)
	if err == nil {
		t.Fatal("the app never came to the front, yet Open succeeded")
	}
	if len(srv.Updates) != 1 {
		t.Fatalf("verdicts: %v", srv.Updates)
	}
	return int(n.Load()), srv.Updates[0], err
}

// The app under test died while a setup launch waited for it (TestingBot, Pixel 8: DRIVER_ERROR, exit code 4): the
// device says it does not run, so it crashed.
func TestTestingBotSetupLaunchOfACrashingApp(t *testing.T) {
	asked, err := hubLaunch(t, "1")
	wantCode(t, err, errcode.PreconditionFailed)
	if !errors.Is(err, driver.ErrAppCrashed) || !strings.Contains(err.Error(), "the app under test crashed (") || asked != 2 {
		t.Fatalf("asked %d times: %v", asked, err)
	}
}

// An app that runs, or whose state is not known, is never called crashed: the launch fails as before.
func TestTestingBotSetupLaunchOfALiveAppIsNoCrash(t *testing.T) {
	for name, states := range map[string][]string{
		"in the background": {"3"}, "suspended": {"2"}, "in front by now": {"4"}, "not installed": {"0"},
		"the state cannot be read": {""}, "still starting": {"1", "3"}, "then unreadable": {"1", ""},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := hubLaunch(t, states...)
			wantCode(t, err, errcode.DriverError)
			if errors.Is(err, driver.ErrAppCrashed) || !strings.Contains(err.Error(), "did not reach the foreground") {
				t.Fatalf("%v", err)
			}
		})
	}
}

// A phone that shows a message about the crash keeps the process (Galaxy S21: state 3), so only the device's log tells.
func TestTestingBotSetupLaunchReadsTheDeviceLog(t *testing.T) {
	const rt, am = "12-29 07:27:12.235  4242  4242 E AndroidRuntime: ", "12-29 07:27:12.238  1351  1421 I ActivityManager: "
	crash := []string{rt + "FATAL EXCEPTION: main", rt + "Process: " + demoApp + ", PID: 4242", rt + "java.lang.IllegalStateException: private text"}
	for name, tc := range map[string]struct {
		log  []string
		want bool
	}{
		"a crash":                        {crash, true},
		"an earlier crash, then a start": {append(slices.Clone(crash), am+"Start proc 4300:"+demoApp+"/u0a65 for top-activity {"+demoApp+"/.Main}"), false},
		"another app started after it":   {append(slices.Clone(crash), am+"Start proc 4300:com.other/u0a66 for service {com.other/.S}"), true},
		"an earlier test's crash":        {[]string{"12-29 07:20:00.000  4242  4242 E AndroidRuntime: Process: " + demoApp + ", PID: 4242"}, false},
		"another app's crash":            {[]string{rt + "Process: com.other, PID: 4242"}, false},
		"an empty log":                   {nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			shortLaunchWait(t)
			srv, x := tbSetup(t)
			srv.Hub["GET /appium/device/current_package"] = func([]byte) (int, string) { return 200, `{"value":"com.android.launcher"}` }
			srv.Hub["POST /execute/sync"] = func(b []byte) (int, string) {
				if strings.Contains(string(b), "mobile: queryAppState") {
					return 200, `{"value":3}`
				}
				if strings.Contains(string(b), "mobile: getDeviceTime") {
					return deviceTime(b, "12-29 07:27:12.240") // the wait is only 30 ms here
				}
				return 200, `{"value":null}`
			}
			srv.Hub["POST /se/log"] = func([]byte) (int, string) { return 200, logAnswer(tc.log) }
			o := tbOpts(t, tbConfig(srv, nil), "s1", "a.fahis.yaml")
			o.Launch = true
			_, err := x.Open(t.Context(), o)
			if errors.Is(err, driver.ErrAppCrashed) != tc.want || (errcode.CodeOf(err) == errcode.PreconditionFailed) != tc.want || strings.Contains(err.Error(), "private") {
				t.Fatalf("%v", err)
			}
			if tc.want && !strings.Contains(err.Error(), "the app under test crashed (process 4242 ended; java.lang.IllegalStateException)") {
				t.Fatalf("%v", err)
			}
		})
	}
}

// crashLogRunner is a local device whose launcher stays in front; log answers the crash-log read ("" = it fails).
type crashLogRunner struct {
	log, date string
	calls     *[]string // gets the device commands
	from      *string   // gets the time the log is read from
}

func (r crashLogRunner) Run(_ context.Context, _ string, args []string, _ io.Reader) ([]byte, []byte, error) {
	if r.calls != nil {
		*r.calls = append(*r.calls, args[len(args)-1])
	}
	switch line := args[len(args)-1]; {
	case strings.HasPrefix(line, "date "):
		return []byte(r.date + "\n"), nil, nil
	case strings.Contains(line, "logcat"):
		if _, f, ok := strings.Cut(line, "-T "); ok && r.from != nil {
			*r.from, _, _ = strings.Cut(f, " ")
		}
		if r.log == "" {
			return nil, []byte("device offline"), errors.New("exit status 1")
		}
		return []byte(r.log), nil, nil
	case strings.HasSuffix(line, "dumpsys window windows"):
		return []byte("  mCurrentFocus=Window{abc u0 com.android.launcher/.Main}\n"), nil, nil
	}
	return nil, nil, nil
}

// The provider's verdict follows: the test failed, though Open returned no session to report on.
func TestTestingBotSetupLaunchCrashIsAFailedVerdict(t *testing.T) {
	_, v, err := hubLaunchVerdict(t, "1")
	if !errors.Is(err, driver.ErrAppCrashed) || v.Get("test[success]") != "0" || !strings.Contains(v.Get("test[status_message]"), "a.fahis.yaml") {
		t.Errorf("crash: %v, verdict %v", err, v)
	}
	if _, v, _ = hubLaunchVerdict(t, "4"); v.Has("test[success]") {
		t.Errorf("no crash: verdict %v", v)
	}
}

// A device whose date has no fractions: the app starts only after the full second the log is read from, so a crash right
// after the launch counts and one before it does not.
func TestLocalSetupLaunchWaitsForAWholeSecond(t *testing.T) {
	for date, want := range map[string]bool{"1798105922.%N": true, "1798105922.747123456": false} {
		shortLaunchWait(t)
		var calls []string
		_ = launchAndWait(context.Background(), android.NewADB("adb", crashLogRunner{log: "fahis-crash-log-read\n", date: date, calls: &calls}), "s", demoApp, nil)
		if len(calls) < 2 || !strings.HasPrefix(calls[0], "date ") || (calls[1] == "sleep 1") != want {
			t.Errorf("%s: %q", date, calls)
		}
	}
}

// Only the log since the launch is read: from the device's own time just before it, never earlier.
func TestLocalSetupLaunchReadsTheLogSinceTheLaunch(t *testing.T) {
	const crash = "12-24 12:00:01.000  4242  4242 E AndroidRuntime: Process: " + demoApp + ", PID: 4242\nfahis-crash-log-read\n"
	for _, tc := range []struct{ date, from string }{
		{"1798105922.747123456", "1798105922.747"},
		{"1798105922.%N", "1798105923.000"}, // no fractions: the next full second, so no earlier crash counts
		{"1798105922.N", "1798105923.000"},
		{"garbage", ""}, // unknown: the log is not read
	} {
		shortLaunchWait(t)
		var from string
		err := launchAndWait(context.Background(), android.NewADB("adb", crashLogRunner{log: crash, date: tc.date, from: &from}), "s", demoApp, nil)
		if from != tc.from || errors.Is(err, driver.ErrAppCrashed) != (tc.from != "") {
			t.Errorf("%s: read from %q, want %q; %v", tc.date, from, tc.from, err)
		}
	}
}

func TestLocalSetupLaunchReadsTheCrashLog(t *testing.T) {
	const head, done = "12-24 12:00:01.000  4242  4242 E AndroidRuntime: ", "fahis-crash-log-read\n"
	for name, tc := range map[string]struct {
		log, want string // want "" = no crash
	}{
		"a crash of the app": {head + "FATAL EXCEPTION: main\n" + head + "Process: " + demoApp + ", PID: 4242\n" + head +
			"java.lang.IllegalStateException: private text\n" + done, "process 4242 ended; java.lang.IllegalStateException"},
		"a native crash": {"12-24 12:00:01.000  99  99 F DEBUG   : pid: 77, tid: 77, name: x  >>> " + demoApp + " <<<\n" + done, "process 77 ended"},
		"text that looks like a record": {head + "Process: " + demoApp + ", PID: 4242\n" + head + "java.lang.IllegalStateException: Process: " + demoApp + ", PID: private text\n" +
			head + "java.lang.Error: pid: private, >>> " + demoApp + " <<<\n" + done, "process 4242 ended; java.lang.IllegalStateException"},
		"a tombstone's text that looks like a record": {"12-24 12:00:01.000  99  99 F DEBUG   : Abort message: ' DEBUG   : pid: 77, tid: 77 >>> " + demoApp + " <<<'\n" + done, ""},
		"only such text":           {"12-24 12:00:01.000  9  9 E AndroidRuntime: java.lang.Error: Process: " + demoApp + ", PID: 4242\n" + done, ""},
		"another app's":            {head + "Process: com.other, PID: 4242\n" + done, ""},
		"the app's second process": {head + "Process: " + demoApp + ":push, PID: 4242\n" + done, ""},
		"an empty log":             {done, ""},
		"a log that was cut":       {head + "Process: " + demoApp + ", PID: 4242\n", ""},
		"a log that is not read":   {"", ""},
	} {
		t.Run(name, func(t *testing.T) {
			shortLaunchWait(t)
			err := launchAndWait(context.Background(), android.NewADB("adb", crashLogRunner{log: tc.log, date: "1798105922.747123456"}), "s", demoApp, nil)
			if tc.want == "" {
				wantCode(t, err, errcode.DriverError)
				if errors.Is(err, driver.ErrAppCrashed) {
					t.Fatal(err)
				}
				return
			}
			wantCode(t, err, errcode.PreconditionFailed)
			if !errors.Is(err, driver.ErrAppCrashed) || !strings.Contains(err.Error(), "the app under test crashed ("+tc.want) || strings.Contains(err.Error(), "private") {
				t.Fatalf("%v", err)
			}
		})
	}
}
