package target

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/android"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// endingLog is the device's log of an app that ends n times as it starts and is started again each time.
func endingLog(n int) []string {
	at := func(ms int) string {
		return time.Date(0, 12, 29, 7, 3, 0, 0, time.UTC).Add(time.Duration(ms) * time.Millisecond).Format("01-02 15:04:05.000")
	}
	var out []string
	for i := range n {
		out = append(out, fmt.Sprintf("%s  2612  2805 I ActivityManager: Start proc %d:%s/u0a65 for top-activity {%s/.Main}", at(i*130), 100+i, demoApp, demoApp),
			fmt.Sprintf("%s  2612  3385 I ActivityManager: Process %s (pid %d) has died: fg  TOP (401,3231)", at(i*130+110), demoApp, 100+i))
	}
	return append(out, fmt.Sprintf("%s  2612  2805 I ActivityManager: Start proc %d:%s/u0a65 for top-activity {%s/.Main}", at(n*130), 100+n, demoApp, demoApp))
}

// logAnswer is a hub's answer to a read of the device's log.
func logAnswer(lines []string) string {
	entries := []map[string]any{}
	for _, l := range lines {
		entries = append(entries, map[string]any{"timestamp": 1, "level": "ALL", "message": l})
	}
	b, _ := json.Marshal(map[string]any{"value": entries})
	return string(b)
}

// deviceTime answers the hub's "mobile: getDeviceTime" for the format Fahis asks for.
func deviceTime(body []byte, now string) (int, string) {
	if !strings.Contains(string(body), `"MM-DD HH:mm:ss.SSS"`) {
		return 500, `{"value":{"error":"unknown error","message":"format"}}`
	}
	return 200, `{"value":"` + now + `"}`
}

// endingHub is an Android hub session whose app shows no window until it is stopped; log is the phone's log, now the
// seconds of the phone's time after it.
func endingHub(t *testing.T, now string, log []string) (o *Opened, stops, logReads *int) {
	t.Helper()
	shortLaunchWait(t)
	srv, x := tbSetup(t)
	stops, logReads = new(int), new(int)
	exec := srv.Hub["POST /execute/sync"]
	srv.Hub["GET /source"] = func([]byte) (int, string) {
		if *stops == 0 {
			return 500, `{"value":{"error":"unknown error","message":"Timed out after 10093ms waiting for the root AccessibilityNodeInfo in the active window. Make sure the active window is not constantly hogging the main UI thread"}}`
		}
		return 200, `{"value":"<?xml version='1.0'?><hierarchy rotation=\"0\" width=\"100\" height=\"200\"></hierarchy>"}`
	}
	srv.Hub["GET /appium/device/current_package"] = func([]byte) (int, string) {
		if *stops == 0 {
			return 200, `{"value":"` + demoApp + `"}`
		}
		return 200, `{"value":"com.android.launcher"}`
	}
	srv.Hub["POST /se/log"] = func([]byte) (int, string) {
		*logReads++
		return 200, logAnswer(log)
	}
	srv.Hub["POST /execute/sync"] = func(b []byte) (int, string) {
		switch {
		case strings.Contains(string(b), "mobile: terminateApp") && strings.Contains(string(b), demoApp):
			*stops++
			return 200, `{"value":true}`
		case strings.Contains(string(b), "mobile: queryAppState"):
			return 200, `{"value":1}`
		case strings.Contains(string(b), "mobile: getDeviceTime"):
			if now == "" {
				return 500, `{"value":{"error":"unknown error","message":"boom"}}`
			}
			return deviceTime(b, "12-29 07:03:"+now)
		case exec != nil:
			return exec(b)
		case strings.Contains(string(b), "mobile: deviceInfo"):
			return 200, `{"value":{"locale":"ar_SA","apiVersion":"33","model":"SM-S911B","manufacturer":"samsung","platformVersion":"13"}}`
		}
		return 200, `{"value":null}`
	}
	opts := tbOpts(t, tbConfig(srv, nil), "s1", "a.fahis.yaml")
	opts.Launch = true
	o, err := x.Open(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = o.Session.Close(context.Background()) })
	return o, stops, logReads
}

// An app that calls System.exit() in onCreate (Galaxy S21 and S23): Android starts it again without end, no screen can be
// read, and every later test of the session ended DRIVER_ERROR. The app is stopped and the test failed.
func TestTestingBotAppThatEndsAsItStarts(t *testing.T) {
	o, stops, logReads := endingHub(t, "03.000", endingLog(20))
	for range 2 { // the error stays: the home screen that is left is not the app's
		_, err := o.Session.Observe(t.Context())
		if errcode.CodeOf(err) != errcode.PreconditionFailed || !errors.Is(err, driver.ErrAppCrashed) ||
			!strings.Contains(err.Error(), "the app under test keeps ending as it starts (its process ended 20 times") {
			t.Fatalf("Observe: %v", err)
		}
	}
	if *stops != 1 || *logReads != 1 {
		t.Fatalf("the app was stopped %d times, the log read %d times; want 1, 1", *stops, *logReads)
	}
	// The next terminate or launch is judged anew.
	if _, _, err := o.Session.Do(t.Context(), action.Action{Op: action.OpTerminate, AppID: demoApp}, action.Policy{AllowedApps: []string{demoApp}}); err != nil {
		t.Fatalf("terminate: %v", err)
	}
	if snap, err := o.Session.Observe(t.Context()); err != nil || snap.AppID != "com.android.launcher" || snap.AppCrash != "" {
		t.Fatalf("after the terminate: %+v, %v", snap, err)
	}
}

// An app that is alive but shows no window yet is never stopped or called crashed.
func TestTestingBotSlowAppIsNotStopped(t *testing.T) {
	for name, tc := range map[string]struct {
		now string
		log []string
	}{
		"one start":           {"11.000", endingLog(0)},
		"two restarts":        {"01.000", endingLog(2)},
		"alive for 10 s":      {"13.000", endingLog(20)},
		"nothing in the log":  {"11.000", nil},
		"the time is unknown": {"", endingLog(20)},
	} {
		t.Run(name, func(t *testing.T) {
			o, stops, _ := endingHub(t, tc.now, tc.log)
			_, err := o.Session.Observe(t.Context())
			if errcode.CodeOf(err) != errcode.DriverError || errors.Is(err, driver.ErrAppCrashed) || *stops != 0 {
				t.Fatalf("stopped %d times: %v", *stops, err)
			}
		})
	}
}

// An app that showed its window during the setup launch and died before the first read (Pixel 8, Galaxy S23: "not in
// front", never "crashed"): the launch saw it in front, so its end is a crash; one that still runs is not.
func TestTestingBotCrashRightAfterTheSetupLaunch(t *testing.T) {
	for state, crashed := range map[string]bool{"1": true, "2": false, "3": false, "4": false, "0": false} {
		shortLaunchWait(t)
		srv, x := tbSetup(t)
		launched := false
		srv.Hub["GET /source"] = func([]byte) (int, string) {
			launched = true
			return 200, `{"value":"<?xml version='1.0'?><hierarchy rotation=\"0\" width=\"100\" height=\"200\"></hierarchy>"}`
		}
		srv.Hub["GET /appium/device/current_package"] = func([]byte) (int, string) {
			if launched {
				return 200, `{"value":"com.android.launcher"}`
			}
			return 200, `{"value":"` + demoApp + `"}`
		}
		srv.Hub["POST /execute/sync"] = func(b []byte) (int, string) {
			if strings.Contains(string(b), "mobile: queryAppState") {
				return 200, `{"value":` + state + `}`
			}
			return 200, `{"value":null}`
		}
		opts := tbOpts(t, tbConfig(srv, nil), "s1", "a.fahis.yaml")
		opts.Launch = true
		o, err := x.Open(t.Context(), opts)
		if err != nil {
			t.Fatal(err)
		}
		snap, err := o.Session.Observe(t.Context())
		if err != nil || (snap.AppCrash != "") != crashed {
			t.Errorf("state %s: crash %q, %v; want a crash: %v", state, snap.AppCrash, err, crashed)
		}
		_ = o.Session.Close(t.Context())
	}
}

// endingRunner is a local device where no window has the focus; log answers the read of the activity manager's log.
type endingRunner struct {
	log   string
	calls *[]string
}

func (r endingRunner) Run(_ context.Context, _ string, args []string, _ io.Reader) ([]byte, []byte, error) {
	line := args[len(args)-1]
	*r.calls = append(*r.calls, line)
	switch {
	case strings.HasPrefix(line, "date "):
		return []byte("1798105922.747123456\n"), nil, nil
	case strings.Contains(line, "-b crash"):
		return []byte("fahis-crash-log-read\n"), nil, nil
	case strings.Contains(line, "-b system"):
		return []byte(r.log + "\nfahis-crash-log-read\n"), nil, nil
	}
	return nil, nil, nil
}

func TestLocalSetupLaunchOfAnAppThatEndsAsItStarts(t *testing.T) {
	for name, tc := range map[string]struct {
		log  string
		loop bool
	}{
		"ends again and again": {strings.Join(endingLog(20), "\n") + "\n12-29 07:03:02.000", true},
		"slow":                 {strings.Join(endingLog(0), "\n") + "\n12-29 07:03:15.000", false},
	} {
		shortLaunchWait(t)
		var calls []string
		err := launchAndWait(t.Context(), android.NewADB("adb", endingRunner{tc.log, &calls}), "s", demoApp, nil)
		stopped := strings.Contains(strings.Join(calls, "\n"), "force-stop "+demoApp) || strings.Contains(strings.Join(calls, "\n"), "'force-stop' '"+demoApp+"'")
		if errors.Is(err, driver.ErrAppCrashed) != tc.loop || stopped != tc.loop || (errcode.CodeOf(err) == errcode.PreconditionFailed) != tc.loop {
			t.Errorf("%s: %v; stopped %v, calls %q", name, err, stopped, calls)
		}
	}
}
