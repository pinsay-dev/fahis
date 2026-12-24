package target

import (
	"context"
	"errors"
	"io"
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
	return int(n.Load()), err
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

// crashLogRunner is a local device whose launcher stays in front; log answers the crash-log read ("" = it fails).
type crashLogRunner struct{ log string }

func (r crashLogRunner) Run(_ context.Context, _ string, args []string, _ io.Reader) ([]byte, []byte, error) {
	switch line := args[len(args)-1]; {
	case strings.Contains(line, "logcat"):
		if r.log == "" {
			return nil, []byte("device offline"), errors.New("exit status 1")
		}
		return []byte(r.log), nil, nil
	case strings.HasSuffix(line, "dumpsys window windows"):
		return []byte("  mCurrentFocus=Window{abc u0 com.android.launcher/.Main}\n"), nil, nil
	}
	return nil, nil, nil
}

func TestLocalSetupLaunchReadsTheCrashLog(t *testing.T) {
	const head, done = "12-24 12:00:01.000  4242  4242 E AndroidRuntime: ", "fahis-crash-log-read\n"
	for name, tc := range map[string]struct {
		log, want string // want "" = no crash
	}{
		"a crash of the app": {head + "FATAL EXCEPTION: main\n" + head + "Process: " + demoApp + ", PID: 4242\n" + head +
			"java.lang.IllegalStateException: private text\n" + done, "process 4242 ended; java.lang.IllegalStateException"},
		"a native crash":           {"12-24 12:00:01.000  99  99 F DEBUG   : pid: 77, tid: 77, name: x  >>> " + demoApp + " <<<\n" + done, "process 77 ended"},
		"another app's":            {head + "Process: com.other, PID: 4242\n" + done, ""},
		"the app's second process": {head + "Process: " + demoApp + ":push, PID: 4242\n" + done, ""},
		"an empty log":             {done, ""},
		"a log that was cut":       {head + "Process: " + demoApp + ", PID: 4242\n", ""},
		"a log that is not read":   {"", ""},
	} {
		t.Run(name, func(t *testing.T) {
			shortLaunchWait(t)
			err := launchAndWait(context.Background(), android.NewADB("adb", crashLogRunner{tc.log}), "s", demoApp)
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
