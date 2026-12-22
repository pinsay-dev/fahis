package apple

import (
	"context"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func TestLaunchArgv(t *testing.T) {
	got := launchArgv(map[string]driver.LaunchArg{
		"s":   {Kind: driver.LaunchArgString, Str: "مرحبا"},
		"n":   {Kind: driver.LaunchArgInt, Int: 42},
		"big": {Kind: driver.LaunchArgInt, Int: 5000000000},
		"f":   {Kind: driver.LaunchArgBool, Bool: true},
	})
	want := []string{"-big", "5000000000", "-f", "true", "-n", "42", "-s", "مرحبا"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("argv = %q, want %q", got, want)
	}
}

func TestSimctlLaunchArguments(t *testing.T) {
	const bundle = "dev.pinsay.fahis.demo"
	a, r := newApps("x.y")
	if err := a.LaunchWithArguments(t.Context(), bundle, []string{"-a", "1"}); err != nil {
		t.Fatal(err)
	}
	if err := a.Launch(t.Context(), bundle); err != nil {
		t.Fatal(err)
	}
	c := r.got()
	if len(c) != 2 {
		t.Fatalf("calls = %+v", c)
	}
	if got, want := strings.Join(c[0].Args, " "), "simctl launch --terminate-running-process "+testUDID+" "+bundle+" -a 1"; got != want {
		t.Fatalf("with args: %q, want %q", got, want)
	}
	if got, want := strings.Join(c[1].Args, " "), "simctl launch "+testUDID+" "+bundle; got != want {
		t.Fatalf("without args: %q, want %q", got, want)
	}
}

const reviewSecret = "review-private-value"

// failingLaunchRunner fails every "simctl launch" with stderr and an error that both hold the secret.
func failingLaunchRunner(err error) *scriptRunner {
	r := &scriptRunner{}
	r.reply = func(name string, args []string) ([]byte, []byte, error) {
		if name == "xcrun" && len(args) > 1 && args[1] == "list" {
			return []byte(ownedDevicesJSON), nil, nil
		}
		if name == "xcrun" && len(args) > 1 && args[1] == "launch" {
			return nil, []byte("launch failed for " + reviewSecret + "\n"), err
		}
		return nil, nil, nil
	}
	return r
}

func TestSimctlLaunchFailureHidesArguments(t *testing.T) {
	const bundle = "dev.pinsay.fahis.demo"
	execErr := errors.New("exit status 1: launch failed for " + reviewSecret)
	sim := Simctl{Run: failingLaunchRunner(execErr)}

	err := sim.Launch(t.Context(), testUDID, bundle, "-tok", reviewSecret)
	if errcode.CodeOf(err) != errcode.DriverError {
		t.Fatalf("err = %v, want DRIVER_ERROR", err)
	}
	e, _ := errcode.As(err)
	if strings.Contains(err.Error(), reviewSecret) || strings.Contains(e.Message, reviewSecret) {
		t.Fatalf("error %q holds the argument value", err)
	}

	err = sim.Launch(t.Context(), testUDID, bundle)
	if err == nil || !strings.Contains(err.Error(), "launch failed for "+reviewSecret) {
		t.Fatalf("without arguments the stderr line stays: %v", err)
	}

	ctx, cancel := context.WithDeadline(t.Context(), time.Unix(0, 0))
	defer cancel()
	timeoutSim := Simctl{Run: failingLaunchRunner(context.DeadlineExceeded)}
	err = timeoutSim.Launch(ctx, testUDID, bundle, "-tok", reviewSecret)
	if errcode.CodeOf(err) != errcode.ActionTimeout || strings.Contains(err.Error(), reviewSecret) {
		t.Fatalf("deadline: %v", err)
	}
}

func TestDriverLaunchWithSecretArgumentFailure(t *testing.T) {
	r := failingLaunchRunner(errors.New("exit status 1: launch failed for " + reviewSecret))
	apps := &Apps{Sim: Simctl{Run: r}, Run: r, UDID: testUDID}
	d, _, _ := newTestDriver(t, driver.IOS, apps)
	_, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindLaunch, Arguments: map[string]driver.LaunchArg{
		"tok": {Kind: driver.LaunchArgString, Str: reviewSecret, Secret: true},
	}})
	if err == nil {
		t.Fatal("launch succeeded")
	}
	if strings.Contains(err.Error(), reviewSecret) {
		t.Fatalf("error %q holds the argument value", err)
	}
}

func TestSimctlLaunchCarriesLocaleBeforeArguments(t *testing.T) {
	const bundle = "dev.pinsay.fahis.demo"
	a, r := newApps("x.y")
	a.Locale = "ar-SA"
	if err := a.Launch(t.Context(), bundle); err != nil {
		t.Fatal(err)
	}
	if err := a.LaunchWithArguments(t.Context(), bundle, []string{"-a", "1"}); err != nil {
		t.Fatal(err)
	}
	c := r.got()
	const loc = "-AppleLanguages (ar-SA) -AppleLocale ar_SA"
	if got, want := strings.Join(c[0].Args, " "), "simctl launch --terminate-running-process "+testUDID+" "+bundle+" "+loc; got != want {
		t.Fatalf("launch: %q, want %q", got, want)
	}
	if got, want := strings.Join(c[1].Args, " "), "simctl launch --terminate-running-process "+testUDID+" "+bundle+" "+loc+" -a 1"; got != want {
		t.Fatalf("with args: %q, want %q", got, want)
	}
}

func TestAppsLaunchSent(t *testing.T) {
	const bundle = "dev.pinsay.fahis.demo"
	a, r := newApps("x.y")
	if a.LaunchSent() {
		t.Fatal("LaunchSent before any launch")
	}
	if err := a.Launch(t.Context(), "bad id"); errcode.CodeOf(err) != errcode.InvalidInput || a.LaunchSent() {
		t.Fatalf("invalid bundle id: err=%v sent=%v", err, a.LaunchSent())
	}
	if err := a.Launch(t.Context(), bundle); err != nil || !a.LaunchSent() {
		t.Fatalf("launch: err=%v sent=%v", err, a.LaunchSent())
	}
	// The ownership lookup (`simctl list`) runs before `simctl launch`: at the entry of the next launch it must read false.
	var atEntry []bool
	inner := r.reply
	r.reply = func(name string, args []string) ([]byte, []byte, error) {
		if name == "xcrun" && len(args) > 1 && args[1] == "list" {
			atEntry = append(atEntry, a.LaunchSent())
		}
		return inner(name, args)
	}
	if err := a.Launch(t.Context(), bundle); err != nil {
		t.Fatal(err)
	}
	if len(atEntry) == 0 || atEntry[0] {
		t.Fatalf("LaunchSent at the entry of the next launch = %v, want false", atEntry)
	}
	if !a.LaunchSent() {
		t.Fatal("LaunchSent after the second launch")
	}
}

type runnerFunc func(ctx context.Context, name string, args []string, stdin io.Reader) ([]byte, []byte, error)

func (f runnerFunc) Run(ctx context.Context, name string, args []string, stdin io.Reader) ([]byte, []byte, error) {
	return f(ctx, name, args, stdin)
}

// A launch whose runner ends with the context's error without starting the process was not sent.
func TestAppsLaunchSentNeedsAStartedProcess(t *testing.T) {
	a, r := newApps("x.y")
	a.Sim.Run = runnerFunc(func(ctx context.Context, name string, args []string, in io.Reader) ([]byte, []byte, error) {
		if name == "xcrun" && len(args) > 1 && args[1] == "launch" {
			return nil, nil, ctx.Err() // never started: no processStarted
		}
		return r.Run(ctx, name, args, in)
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	// The ownership lookup runs first and does not see the cancellation in the script runner; the launch does.
	if err := a.Launch(ctx, "dev.pinsay.fahis.demo"); a.LaunchSent() {
		t.Fatalf("a launch that never started counts as sent (err=%v)", err)
	}
	a.Sim.Run = runnerFunc(func(ctx context.Context, name string, args []string, in io.Reader) ([]byte, []byte, error) {
		if name == "xcrun" && len(args) > 1 && args[1] == "launch" {
			processStarted(ctx)
			return nil, nil, context.DeadlineExceeded // started, then the deadline
		}
		return r.Run(ctx, name, args, in)
	})
	_ = a.Launch(t.Context(), "dev.pinsay.fahis.demo")
	if !a.LaunchSent() {
		t.Fatal("a launch whose process started is not sent")
	}
}

func TestRemoteAppsLaunchSent(t *testing.T) {
	h, c := newFakeHub(t)
	r := &RemoteApps{C: c}
	if r.LaunchSent() {
		t.Fatal("LaunchSent before any launch")
	}
	if err := r.Launch(t.Context(), "com.x.app"); err != nil || !r.LaunchSent() {
		t.Fatalf("launch: err=%v sent=%v", err, r.LaunchSent())
	}
	h.set(500, `{"value":{"error":"unknown error","message":"boom"}}`)
	if err := r.Launch(t.Context(), "com.x.app"); err == nil || r.LaunchSent() {
		t.Fatalf("a terminate that fails: err=%v sent=%v, want an error and false", err, r.LaunchSent())
	}
}

// The mark is set when the launch request was written to the connection: a launch that never answers was still sent.
func TestRemoteAppsLaunchSentWhenWrittenButNotAnswered(t *testing.T) {
	_, apps, _ := hangDriver(t, "launchApp")
	if err := apps.Launch(shortCtx(t), "com.x.app"); err == nil {
		t.Fatal("the launch should not have answered")
	}
	if !apps.LaunchSent() {
		t.Fatal("LaunchSent = false for a launch request that was written")
	}
}

// A request that never left (the transport fails or waits before writing) is not a sent launch.
func TestRemoteAppsLaunchNotSentWhenNeverWritten(t *testing.T) {
	for name, rt := range map[string]memoryTransport{
		"fails": func(r *http.Request) (*http.Response, error) {
			if strings.Contains(requestBody(r), "launchApp") {
				return nil, errors.New("dial tcp: connection refused")
			}
			return okReply(`{"value":null}`), nil
		},
		"waits": func(r *http.Request) (*http.Response, error) {
			if strings.Contains(requestBody(r), "launchApp") {
				<-r.Context().Done()
				return nil, r.Context().Err()
			}
			return okReply(`{"value":null}`), nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			c, err := NewRemoteClient("https://hub.test/wd/hub/", RemoteHub{Authorization: hubAuth}, "abc", &http.Client{Transport: rt})
			if err != nil {
				t.Fatal(err)
			}
			r := &RemoteApps{C: c}
			if err := r.Launch(shortCtx(t), "com.x.app"); err == nil || r.LaunchSent() {
				t.Fatalf("err=%v sent=%v, want an error and false", err, r.LaunchSent())
			}
		})
	}
}

func requestBody(r *http.Request) string {
	if r.Body == nil {
		return ""
	}
	b, _ := io.ReadAll(r.Body)
	return string(b)
}

func okReply(body string) *http.Response {
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
}
