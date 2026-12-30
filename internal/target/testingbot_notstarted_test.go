package target

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/testingbot/tbtest"
)

// What TestingBot answered on 2026-12-30 to a session whose app it could not bring to the front: the app crashed in
// onCreate, and word for word the same for a living app that opens the phone's settings (Galaxy S25); an iPhone's app
// that crashed in init (iOS 27.0).
const (
	androidNotStarted = "Cannot start the '%s' application. Consider checking the driver's troubleshooting documentation. Original error: '*' or '%[1]s.*' never started. Consider checking the driver's troubleshooting documentation."
	iosNotStarted     = "Unable to start WebDriverAgent session. Original error: A new session could not be created. Details: Cannot launch %s application. Make sure the correct bundle identifier has been provided in capabilities and check the device log for possible crash report occurrences"
)

// hubError is the hub's envelope of an Appium error: the whole answer of the phone's server is the message.
func hubError(message string) string {
	inner, _ := json.Marshal(map[string]any{"value": map[string]string{"error": "unknown error", "message": message, "stacktrace": "UnknownError"}})
	b, _ := json.Marshal(map[string]any{"message": string(inner), "status": 33, "value": map[string]string{"error": "unknown error", "message": string(inner)}})
	return string(b)
}

// refuseStart makes the hub refuse every session that starts the app; without gets the answer to one that does not
// (status 0: the session opens). The counters are the two kinds of requests.
func refuseStart(srv *tbtest.Server, message string, without func() (int, string)) (with, withoutN *atomic.Int32) {
	with, withoutN = new(atomic.Int32), new(atomic.Int32)
	srv.Create = func(b []byte) (int, string) {
		if strings.Contains(string(b), `"appium:autoLaunch":false`) {
			withoutN.Add(1)
			if without != nil {
				return without()
			}
			return 0, ""
		}
		with.Add(1)
		return 500, hubError(message)
	}
	return with, withoutN
}

// An app that ends at every start got no session (DRIVER_ERROR, exit code 4). Fahis starts it itself in a second session,
// which stays for the next tests, and each reports the crash.
func TestTestingBotAppThatEndsAtEveryStart(t *testing.T) {
	shortLaunchWait(t)
	srv, x := tbSetup(t)
	x.Pool = NewTestingBotPool(nil)
	srv.Hub["GET /appium/device/current_package"] = func([]byte) (int, string) { return 200, `{"value":"com.android.launcher"}` }
	srv.Hub["POST /execute/sync"] = func(b []byte) (int, string) {
		if strings.Contains(string(b), "mobile: queryAppState") {
			return 200, `{"value":1}`
		}
		return 200, `{"value":null}`
	}
	with, without := refuseStart(srv, fmt.Sprintf(androidNotStarted, demoApp), nil)
	for i := range 3 {
		o := tbOpts(t, tbConfig(srv, nil), fmt.Sprintf("sess_r1_%d", i), fmt.Sprintf("%d.fahis.yaml", i))
		o.Launch = true
		_, err := x.Open(t.Context(), o)
		wantCode(t, err, errcode.PreconditionFailed)
		if !errors.Is(err, driver.ErrAppCrashed) || !strings.Contains(err.Error(), "the app under test crashed (") {
			t.Fatalf("%v", err)
		}
	}
	if with.Load() != 1 || without.Load() != 1 {
		t.Fatalf("sessions asked for: %d with the start, %d without; want 1 and 1", with.Load(), without.Load())
	}
}

// The hub refuses a living app with the same words: it is never called crashed, and one that comes to the front when
// Fahis starts it is tested as usual.
func TestTestingBotAppThatDidNotStartIsNotCalledCrashed(t *testing.T) {
	for name, tc := range map[string]struct {
		front, state string
		opens        bool
	}{
		"behind another app": {"com.android.settings", "3", false},
		"in front this time": {demoApp, "4", true},
	} {
		t.Run(name, func(t *testing.T) {
			shortLaunchWait(t)
			srv, x := tbSetup(t)
			srv.Hub["GET /appium/device/current_package"] = func([]byte) (int, string) { return 200, `{"value":"` + tc.front + `"}` }
			srv.Hub["POST /execute/sync"] = func(b []byte) (int, string) {
				if strings.Contains(string(b), "mobile: queryAppState") {
					return 200, `{"value":` + tc.state + `}`
				}
				return 200, `{"value":null}`
			}
			refuseStart(srv, fmt.Sprintf(androidNotStarted, demoApp), nil)
			o := tbOpts(t, tbConfig(srv, nil), "s1", "a.fahis.yaml")
			o.Launch = true
			op, err := x.Open(t.Context(), o)
			if tc.opens {
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(strings.Join(op.Warnings, "\n"), "opened one without starting the app") {
					t.Fatalf("warnings: %v", op.Warnings)
				}
				_ = op.Session.Close(t.Context())
				return
			}
			wantCode(t, err, errcode.DriverError)
			if errors.Is(err, driver.ErrAppCrashed) || !strings.Contains(err.Error(), "did not reach the foreground") {
				t.Fatalf("%v", err)
			}
		})
	}
}

// Android's own message "<app> keeps stopping" is a window of the app under test for the hub: the app looks like it is in
// front, and only the phone's log says that it crashed. A crash before this launch, or of another process, is not this one.
func TestTestingBotCrashMessageInFrontIsNotTheApp(t *testing.T) {
	const at = "12-30 10:27:28.000"
	crash := func(at, process string) string {
		return at + "  900  900 E AndroidRuntime: Process: " + process + ", PID: 900\n" + at + "  900  900 E AndroidRuntime: java.lang.RuntimeException: secret words"
	}
	for name, tc := range map[string]struct {
		log     string
		crashed bool
	}{
		"crashed":             {crash(at, demoApp), true},
		"alive":               {at + "  100  100 I ActivityManager: Start proc 900:" + demoApp + "/u0a1 for activity", false},
		"crashed before this": {crash("12-30 10:20:00.000", demoApp), false},
		"another process":     {crash(at, demoApp+":push"), false},
	} {
		t.Run(name, func(t *testing.T) {
			shortLaunchWait(t)
			var stopped atomic.Bool
			srv, x := tbSetup(t)
			srv.Hub["GET /appium/device/current_package"] = func([]byte) (int, string) { return 200, `{"value":"` + demoApp + `"}` }
			srv.Hub["POST /execute/sync"] = func(b []byte) (int, string) {
				if strings.Contains(string(b), "mobile: terminateApp") {
					stopped.Store(true)
				}
				if strings.Contains(string(b), "mobile: getDeviceTime") {
					return 200, `{"value":"` + at + `"}`
				}
				return 200, `{"value":null}`
			}
			srv.Hub["POST /se/log"] = func([]byte) (int, string) {
				var lines []map[string]string
				for _, l := range strings.Split(tc.log, "\n") {
					lines = append(lines, map[string]string{"message": l})
				}
				b, _ := json.Marshal(map[string]any{"value": lines})
				return 200, string(b)
			}
			refuseStart(srv, fmt.Sprintf(androidNotStarted, demoApp), nil)
			o := tbOpts(t, tbConfig(srv, nil), "s1", "a.fahis.yaml")
			o.Launch = true
			op, err := x.Open(t.Context(), o)
			if err == nil {
				_ = op.Session.Close(t.Context())
			}
			if stopped.Load() != tc.crashed {
				t.Fatalf("the app was stopped: %v; its message must not stay for the next test, and a living app must", stopped.Load())
			}
			if errors.Is(err, driver.ErrAppCrashed) != tc.crashed || (err == nil) == tc.crashed || (err != nil && strings.Contains(err.Error(), "secret")) {
				t.Fatalf("%v", err)
			}
		})
	}
}

// No second session: what is known is only that the app did not start, in plain words and with the code it had.
func TestTestingBotAppDidNotStartInPlainWords(t *testing.T) {
	srv, x := tbSetup(t)
	refuseStart(srv, fmt.Sprintf(androidNotStarted, demoApp), func() (int, string) { return 500, hubError("no phone") })
	_, err := x.Open(t.Context(), tbOpts(t, tbConfig(srv, nil), "s1", "a.fahis.yaml"))
	wantCode(t, err, errcode.DriverError)
	if errors.Is(err, driver.ErrAppCrashed) || !strings.Contains(err.Error(), "TestingBot could not start the app "+demoApp) || strings.Contains(err.Error(), "crash") {
		t.Fatalf("%v", err)
	}
}

// The test's time ended before the second session opened: the next test of the run asks for that one at once.
func TestTestingBotNextTestSkipsTheRefusedStart(t *testing.T) {
	shortLaunchWait(t)
	srv, x := tbSetup(t)
	x.Pool = NewTestingBotPool(nil)
	n := 0
	with, without := refuseStart(srv, fmt.Sprintf(androidNotStarted, demoApp), func() (int, string) {
		if n++; n == 1 {
			return 500, hubError("no phone")
		}
		return 0, ""
	})
	c := tbConfig(srv, nil)
	_, err := x.Open(t.Context(), tbOpts(t, c, "sess_r1_1", "a.fahis.yaml"))
	wantCode(t, err, errcode.DriverError)
	op, err := x.Open(t.Context(), tbOpts(t, c, "sess_r1_2", "b.fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	_ = op.Session.Close(t.Context())
	if with.Load() != 1 || without.Load() != 2 {
		t.Fatalf("sessions asked for: %d with the start, %d without; want 1 and 2", with.Load(), without.Load())
	}
}

// What one target learned about an app is not used for another target, whose phone may start it.
func TestTestingBotRefusedStartIsOfOneTarget(t *testing.T) {
	shortLaunchWait(t)
	srv, x := tbSetup(t)
	x.Pool = NewTestingBotPool(nil)
	with, without := refuseStart(srv, fmt.Sprintf(androidNotStarted, demoApp), nil)
	c := tbConfig(srv, nil)
	for n, tg := range c.Targets {
		c.Targets["other"] = tg
		for i, name := range []string{n, "other", n} {
			o := tbOpts(t, c, fmt.Sprintf("sess_r1_%d", i), "a.fahis.yaml")
			o.TargetName = name
			op, err := x.Open(t.Context(), o)
			if err != nil {
				t.Fatal(err)
			}
			_ = op.Session.Close(t.Context())
		}
		break
	}
	if with.Load() != 2 || without.Load() != 2 {
		t.Fatalf("sessions asked for: %d with the start, %d without; want 2 and 2", with.Load(), without.Load())
	}
	x.Pool.Shutdown(t.Context())
	if len(x.Pool.noStart) != 0 {
		t.Fatal("remembered after Shutdown")
	}
}

// The second session is asked for once, and not when the test's time is over or the run was cancelled.
func TestTestingBotSecondSessionOnlyWhenItCanHelp(t *testing.T) {
	t.Run("refused with the same words", func(t *testing.T) {
		srv, x := tbSetup(t)
		x.Pool = NewTestingBotPool(nil)
		refusal := hubError(fmt.Sprintf(androidNotStarted, demoApp))
		_, without := refuseStart(srv, fmt.Sprintf(androidNotStarted, demoApp), func() (int, string) { return 500, refusal })
		for i := range 2 {
			_, err := x.Open(t.Context(), tbOpts(t, tbConfig(srv, nil), fmt.Sprintf("sess_r1_%d", i), "a.fahis.yaml"))
			wantCode(t, err, errcode.DriverError)
		}
		if without.Load() != 2 {
			t.Fatalf("%d sessions without the start, want one for each test", without.Load())
		}
	})
	t.Run("cancelled while it is asked for", func(t *testing.T) {
		srv, x := tbSetup(t)
		ctx := &endedCtx{Context: t.Context()}
		refuseStart(srv, fmt.Sprintf(androidNotStarted, demoApp), func() (int, string) {
			ctx.end(context.Canceled)
			return 500, hubError("gone")
		})
		if _, err := x.Open(ctx, tbOpts(t, tbConfig(srv, nil), "s1", "a.fahis.yaml")); !errors.Is(err, context.Canceled) {
			t.Fatalf("%v", err)
		}
	})
	for name, cause := range map[string]error{"cancelled": context.Canceled, "time is over": context.DeadlineExceeded} {
		t.Run(name, func(t *testing.T) {
			srv, x := tbSetup(t)
			ctx := &endedCtx{Context: t.Context()}
			_, without := refuseStart(srv, fmt.Sprintf(androidNotStarted, demoApp), nil)
			refuse := srv.Create
			srv.Create = func(b []byte) (int, string) { ctx.end(cause); return refuse(b) }
			_, err := x.Open(ctx, tbOpts(t, tbConfig(srv, nil), "s1", "a.fahis.yaml"))
			if err == nil || without.Load() != 0 || errors.Is(err, context.Canceled) != (cause == context.Canceled) || strings.Contains(err.Error(), "allocated") {
				t.Fatalf("%d more sessions: %v", without.Load(), err)
			}
		})
	}
}

// endedCtx reports an end that the request under way does not notice, as when the time ends just as the hub answers.
type endedCtx struct {
	context.Context
	cause atomic.Value
}

func (c *endedCtx) end(err error) { c.cause.Store(&err) }
func (c *endedCtx) Err() error {
	if e, ok := c.cause.Load().(*error); ok {
		return *e
	}
	return c.Context.Err()
}

// A bad app file, a wrong name and a busy device keep their own errors: no second session is asked for.
func TestTestingBotOtherRefusalsKeepTheirError(t *testing.T) {
	for name, answer := range map[string]struct {
		message string
		code    errcode.Code
	}{
		"an app that cannot be installed": {"The application at 'x.apk' cannot be installed: INSTALL_PARSE_FAILED_NO_CERTIFICATES", errcode.DriverError},
		"another app":                     {fmt.Sprintf(androidNotStarted, "com.other"), errcode.DriverError},
	} {
		t.Run(name, func(t *testing.T) {
			srv, x := tbSetup(t)
			_, without := refuseStart(srv, answer.message, nil)
			_, err := x.Open(t.Context(), tbOpts(t, tbConfig(srv, nil), "s1", "a.fahis.yaml"))
			wantCode(t, err, answer.code)
			if without.Load() != 0 || strings.Contains(err.Error(), "TestingBot could not start") {
				t.Fatalf("%d more sessions: %v", without.Load(), err)
			}
		})
	}
	t.Run("a busy device", func(t *testing.T) {
		srv, x := tbSetup(t)
		n := 0
		srv.Create = func([]byte) (int, string) {
			n++
			return 400, `{"message":"TestingBot was unable to fulfill your request, most likely the device is currently in use","status":33}`
		}
		_, err := x.Open(t.Context(), tbOpts(t, tbConfig(srv, nil), "s1", "a.fahis.yaml"))
		wantCode(t, err, errcode.ResourceLimit)
		if n != 1 {
			t.Fatalf("%d sessions asked for", n)
		}
	})
}

// On an iPhone the session without the app reads the home screen, so the app's state tells: not running after its start.
func TestTestingBotIOSAppThatEndsAtEveryStart(t *testing.T) {
	for name, tc := range map[string]struct {
		state   string
		launch  int // the hub's status for the launch
		crashed bool
	}{
		"it ended":                    {"1", 200, true},
		"never ran, launch refused":   {"1", 500, false},
		"it runs":                     {"4", 200, false},
		"it runs, the launch refused": {"4", 500, false},
		"its state is not known":      {"0", 500, false},
	} {
		t.Run(name, func(t *testing.T) {
			shortLaunchWait(t)
			srv, x := tbSetup(t)
			front := "com.apple.springboard"
			iosHub(t, srv, &front)
			exec := srv.Hub["POST /execute/sync"]
			srv.Hub["POST /execute/sync"] = func(b []byte) (int, string) {
				switch {
				case strings.Contains(string(b), "mobile: queryAppState"):
					return 200, `{"value":` + tc.state + `}`
				case strings.Contains(string(b), "mobile: launchApp") && tc.launch != 200:
					return tc.launch, `{"value":{"error":"unknown error","message":"boom"}}`
				}
				return exec(b)
			}
			_, without := refuseStart(srv, fmt.Sprintf(iosNotStarted, iosApp), nil)
			o := tbOpts(t, tbIOSConfig(srv), "s1", "a.fahis.yaml")
			o.Launch = true
			op, err := x.Open(t.Context(), o)
			if err == nil {
				_ = op.Session.Close(t.Context())
			}
			if without.Load() != 1 || errors.Is(err, driver.ErrAppCrashed) != tc.crashed || (err == nil) != (tc.launch == 200 && !tc.crashed) {
				t.Fatalf("%d more sessions: %v", without.Load(), err)
			}
		})
	}
}
