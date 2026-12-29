package session

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/selector"
)

// allowExample allows the foreground app every sampleObs reports.
var allowExample = action.Policy{AllowedApps: []string{"com.example.app"}}

const testSecretValue = "Sx-9f2!kq"

func rawField(id, text, handle string, b driver.Bounds) *driver.RawNode {
	displayed := true
	return &driver.RawNode{
		Class:      "android.widget.EditText",
		ResourceID: id,
		Text:       text,
		Bounds:     b,
		Enabled:    true,
		Displayed:  &displayed,
		Clickable:  true,
		Focusable:  true,
		Editable:   true,
		Handle:     handle,
	}
}

func rawLabel(id, text string, b driver.Bounds) *driver.RawNode {
	displayed := true
	return &driver.RawNode{
		Class:      "android.widget.TextView",
		ResourceID: id,
		Text:       text,
		Bounds:     b,
		Enabled:    true,
		Displayed:  &displayed,
	}
}

// echoScreen is a readable (non-password) field holding text and a label echoing it, as the demo apps do.
func echoScreen(text string) driver.RawObservation {
	return sampleObs(
		rawField("com.example:id/user", text, "h-user", driver.Bounds{10, 10, 510, 90}),
		rawLabel("com.example:id/echo", text, driver.Bounds{10, 110, 510, 190}),
	)
}

func requireNoSecret(t *testing.T, what string, v any) {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal %s: %v", what, err)
	}
	if strings.Contains(string(data), testSecretValue) {
		t.Fatalf("%s serializes the secret value: %s", what, data)
	}
}

func secretFill() action.Action {
	sel := selector.Selector{Atom: selector.Atom{ResourceID: "com.example:id/user"}}
	return action.Action{Op: action.OpFill, Target: &action.Target{Selector: &sel}, SecretEnv: "FAHIS_T24B_SECRET"}
}

var secretPolicy = action.Policy{AllowedApps: []string{"com.example.app"}, AllowedSecretEnv: []string{"FAHIS_T24B_SECRET"}}

// Finding 3: a resolved secretEnv value is redacted from the post-action snapshot, app echoes, every later snapshot
// and errors, even though the field itself is readable.
func TestSecretEnvValueJoinsRedaction(t *testing.T) {
	t.Setenv("FAHIS_T24B_SECRET", testSecretValue)
	d := newFakeDriver(echoScreen(""))
	d.executeHook = func(_ context.Context, ra driver.ResolvedAction) (driver.ActionResult, error) {
		if !ra.Secret || ra.Text != testSecretValue {
			t.Errorf("driver got secret=%v text=%q", ra.Secret, ra.Text)
		}
		d.setObservation(echoScreen(ra.Text)) // the app shows the value in the field and echoes it
		return driver.ActionResult{Outcome: driver.OutcomeConfirmed}, nil
	}
	base := redact.Policy{SensitiveIDs: []string{"com.example:id/other"}}
	s := New("sess_secret", d, base, time.Minute)
	defer s.Close(context.Background())

	_, after, err := s.Do(context.Background(), secretFill(), secretPolicy)
	if err != nil {
		t.Fatalf("secret fill: %v", err)
	}
	requireNoSecret(t, "post-action snapshot", after)
	redacted := 0
	for _, el := range after.Elements {
		if el.Text == "[REDACTED]" || el.Name == "[REDACTED]" {
			redacted++
		}
	}
	if redacted < 2 {
		t.Fatalf("want the field and its echo redacted, got %d redacted elements: %+v", redacted, after.Elements)
	}

	// Later observations keep redacting it.
	again, err := s.Observe(context.Background())
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	requireNoSecret(t, "later snapshot", again)

	// The effective policy lists it; the caller's base policy is not mutated.
	eff := s.RedactPolicy()
	if len(eff.SecretValues) != 1 || eff.SecretValues[0] != testSecretValue || len(eff.SensitiveIDs) != 1 {
		t.Fatalf("RedactPolicy = %+v", eff)
	}
	if len(s.Redact.SecretValues) != 0 {
		t.Fatalf("base policy mutated: %+v", s.Redact)
	}

	// A second fill of the same value does not duplicate it.
	if _, _, err := s.Do(context.Background(), secretFill(), secretPolicy); err != nil {
		t.Fatalf("second fill: %v", err)
	}
	if n := len(s.RedactPolicy().SecretValues); n != 1 {
		t.Fatalf("secret registered %d times", n)
	}
}

// Finding 3, failed action: the value is registered before dispatch, so a failed fill's error and the next
// snapshot do not expose it either.
func TestSecretEnvValueRedactedAfterFailedFill(t *testing.T) {
	t.Setenv("FAHIS_T24B_SECRET", testSecretValue)
	d := newFakeDriver(echoScreen(""))
	d.executeHook = func(_ context.Context, ra driver.ResolvedAction) (driver.ActionResult, error) {
		d.setObservation(echoScreen(ra.Text)) // partly applied before the transport failed
		return driver.ActionResult{Outcome: driver.OutcomeUnknown},
			&errcode.Error{Code: errcode.UncertainOutcome, Message: "commit of " + ra.Text + " timed out", Outcome: errcode.Unknown}
	}
	s := New("sess_secret_fail", d, redact.Policy{}, time.Minute)
	defer s.Close(context.Background())

	_, _, err := s.Do(context.Background(), secretFill(), secretPolicy)
	if err == nil {
		t.Fatal("want an error")
	}
	if strings.Contains(err.Error(), testSecretValue) {
		t.Fatalf("error exposes the secret: %v", err)
	}
	e, ok := errcode.As(err)
	if !ok || e.Code != errcode.UncertainOutcome || e.Outcome != errcode.Unknown {
		t.Fatalf("scrubbed error lost its code/outcome: %#v", err)
	}
	next, err := s.Observe(context.Background())
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	requireNoSecret(t, "snapshot after failed fill", next)

	// A secret carried only in the cause (e.g. an adb argument list) is scrubbed too: same code and outcome, no cause.
	d.executeHook = func(_ context.Context, ra driver.ResolvedAction) (driver.ActionResult, error) {
		return driver.ActionResult{}, &errcode.Error{Code: errcode.DriverError, Message: "adb input failed",
			Outcome: errcode.NotStarted, Cause: fmt.Errorf("adb shell input text %s: exit 1", ra.Text)}
	}
	_, _, err = s.Do(context.Background(), secretFill(), secretPolicy)
	if err == nil || strings.Contains(err.Error(), testSecretValue) {
		t.Fatalf("cause exposes the secret: %v", err)
	}
	if e, ok := errcode.As(err); !ok || e.Code != errcode.DriverError || e.Outcome != errcode.NotStarted || e.Cause != nil {
		t.Fatalf("scrubbed cause error = %#v", err)
	}

	// An uncoded error that carries no secret keeps its cause; after Execute it is DRIVER_ERROR with outcome unknown
	// (review B1, T90).
	d.executeHook = func(context.Context, driver.ResolvedAction) (driver.ActionResult, error) {
		return driver.ActionResult{}, context.Canceled
	}
	sel := selector.Selector{Atom: selector.Atom{ResourceID: "com.example:id/user"}}
	_, _, err = s.Do(context.Background(), action.Action{Op: action.OpTap, Target: &action.Target{Selector: &sel}}, allowExample)
	if e, ok := errcode.As(err); !ok || e.Code != errcode.DriverError || e.Outcome != errcode.Unknown || !errors.Is(err, context.Canceled) {
		t.Fatalf("plain error = %#v, want DRIVER_ERROR, outcome unknown, cause kept", err)
	}
}

// Finding 4: a foreground app outside AllowedApps (after HOME, an app switch, a notification) gets POLICY_DENIED and
// zero Execute calls for subject and input actions; launch of the allowed app still dispatches.
func TestForegroundAppPolicyZeroExecute(t *testing.T) {
	for _, fg := range []string{"com.example.app", "com.google.android.apps.nexuslauncher", ""} {
		obs := sampleObs(rawButton("com.example:id/go", "Go", "h1", driver.Bounds{10, 10, 210, 90}))
		obs.AppID = fg
		d := newFakeDriver(obs)
		s := New("sess_fg", d, redact.Policy{}, time.Minute)
		policy := action.Policy{AllowedApps: []string{"com.example.allowed"}}
		sel := selector.Selector{Atom: selector.Atom{ResourceID: "com.example:id/go"}}
		text := "x"
		for _, a := range []action.Action{
			{Op: action.OpTap, Target: &action.Target{Selector: &sel}},
			{Op: action.OpLongPress, Target: &action.Target{Selector: &sel}},
			{Op: action.OpFill, Target: &action.Target{Selector: &sel}, Text: &text},
			{Op: action.OpSwipe, Direction: "up"},
			{Op: action.OpNavigate, Target: &action.Target{Selector: &sel}, Direction: "next", ForwardSwipe: "left"},
			{Op: action.OpPressDPad, Key: "SELECT"},
		} {
			_, _, err := s.Do(context.Background(), a, policy)
			if got := errcode.CodeOf(err); got != errcode.PolicyDenied {
				t.Fatalf("foreground %q %s: got %s (%v), want POLICY_DENIED", fg, a.Op, got, err)
			}
		}
		if n := d.executeCount(); n != 0 {
			t.Fatalf("foreground %q: %d Execute calls, want 0", fg, n)
		}
		if _, _, err := s.Do(context.Background(), action.Action{Op: action.OpLaunch, AppID: "com.example.allowed"}, policy); err != nil {
			t.Fatalf("foreground %q: launch allowed app: %v", fg, err)
		}
		if n := d.executeCount(); n != 1 {
			t.Fatalf("foreground %q: launch made %d Execute calls, want 1", fg, n)
		}
		_ = s.Close(context.Background())
	}
}

// Finding 5: Open requires a held lease recorded for its session id; Close releases it after the driver's cleanup.
func TestOpenRequiresHeldLeaseAndCloseReleasesIt(t *testing.T) {
	store := LeaseStore{Dir: LeaseDir(t.TempDir())}
	d := newFakeDriver(sampleObs())

	if _, err := Open("sess_a", nil, d, redact.Policy{}, time.Minute); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("nil lease: got %v, want INVALID_INPUT", err)
	}

	other, err := store.Acquire("emulator-5580", "sess_other")
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	if _, err := Open("sess_a", other, d, redact.Policy{}, time.Minute); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("lease of another session: got %v, want INVALID_INPUT", err)
	}
	if !other.Held() {
		t.Fatal("a refused Open must leave the lease with the caller")
	}
	if err := other.Release(); err != nil {
		t.Fatalf("release: %v", err)
	}
	if _, err := Open("sess_other", other, d, redact.Policy{}, time.Minute); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("released lease: got %v, want INVALID_INPUT", err)
	}

	lease, err := store.Acquire("emulator-5580", "sess_a")
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	s, err := Open("sess_a", lease, d, redact.Policy{}, time.Minute)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if _, err := store.Acquire("emulator-5580", "sess_b"); errcode.CodeOf(err) != errcode.SessionBusy {
		t.Fatalf("second session on a leased device: got %v, want SESSION_BUSY", err)
	}
	if err := s.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if lease.Held() {
		t.Fatal("Close must release the lease")
	}
	if d.closeCount() != 1 {
		t.Fatalf("driver closed %d times", d.closeCount())
	}
	again, err := store.Acquire("emulator-5580", "sess_b")
	if err != nil {
		t.Fatalf("acquire after Close: %v", err)
	}
	_ = again.Release()
}

// Finding 5, across processes: while another process holds the device lease, a session opener's first step
// (Acquire) fails with SESSION_BUSY, so it reaches no device setup and no driver.
func TestSessionOpenerBusyAcrossProcesses(t *testing.T) {
	dir := LeaseDir(t.TempDir())
	cmd := exec.Command(os.Args[0], "-test.run=^TestLeaseHelperProcess$")
	cmd.Env = append(os.Environ(),
		"FAHIS_LEASE_HELPER=1",
		"FAHIS_LEASE_DIR="+dir,
		"FAHIS_LEASE_DEVICE=emulator-5580",
		"FAHIS_LEASE_SESSION=sess_holder",
	)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = fmt.Fprintln(stdin, "RELEASE")
		_ = stdin.Close()
		_ = cmd.Wait()
	}()
	sc := bufio.NewScanner(stdout)
	if !sc.Scan() || sc.Text() != "ACQUIRED" {
		t.Fatalf("helper did not acquire: %q", sc.Text())
	}

	setupRan := false
	open := func() (*Session, error) {
		lease, err := LeaseStore{Dir: dir}.Acquire("emulator-5580", "sess_second")
		if err != nil {
			return nil, err
		}
		setupRan = true
		return Open("sess_second", lease, newFakeDriver(sampleObs()), redact.Policy{}, time.Minute)
	}
	if _, err := open(); errcode.CodeOf(err) != errcode.SessionBusy {
		t.Fatalf("got %v, want SESSION_BUSY", err)
	}
	if setupRan {
		t.Fatal("device setup ran without the lease")
	}
	if _, err := os.Stat(filepath.Join(dir, "emulator-5580.lock")); err != nil {
		t.Fatalf("holder's lease file: %v", err)
	}
}

// Integrate fix pass, new finding 3: once a secret is registered, errors from a standalone Observe and from the
// pre-action observation are scrubbed too, and so are values from the caller's base policy.
func TestObserveErrorsAreScrubbed(t *testing.T) {
	t.Setenv("FAHIS_T24B_SECRET", testSecretValue)
	d := newFakeDriver(echoScreen(""))
	d.executeHook = func(_ context.Context, ra driver.ResolvedAction) (driver.ActionResult, error) {
		d.setObservation(echoScreen(ra.Text))
		return driver.ActionResult{Outcome: driver.OutcomeConfirmed}, nil
	}
	s := New("sess_secret_obs", d, redact.Policy{SecretValues: []string{"base-only-value"}}, time.Minute)
	defer s.Close(context.Background())
	if _, _, err := s.Do(context.Background(), secretFill(), secretPolicy); err != nil {
		t.Fatalf("secret fill: %v", err)
	}
	d.observeHook = func(context.Context) (driver.RawObservation, error) {
		return driver.RawObservation{}, &errcode.Error{Code: errcode.DriverError, Outcome: errcode.NotStarted,
			Message: "source parse failed near <node text=\"" + testSecretValue + "\"> and base-only-value"}
	}
	_, err := s.Observe(context.Background())
	if err == nil || strings.Contains(err.Error(), testSecretValue) || strings.Contains(err.Error(), "base-only-value") {
		t.Fatalf("Observe error exposes a secret: %v", err)
	}
	if e, ok := errcode.As(err); !ok || e.Code != errcode.DriverError {
		t.Fatalf("scrubbed Observe error lost its code: %#v", err)
	}
	sel := selector.Selector{Atom: selector.Atom{ResourceID: "com.example:id/user"}}
	_, _, err = s.Do(context.Background(), action.Action{Op: action.OpTap, Target: &action.Target{Selector: &sel}}, allowExample)
	if err == nil || strings.Contains(err.Error(), testSecretValue) {
		t.Fatalf("pre-action observation error exposes the secret: %v", err)
	}
}

// A secret that is part of Fahis's own sentence is redacted there too; the error still says that the app crashed
// (driver.ErrAppCrashed), or the runner's end check would take it for a screen it could not read.
func TestScrubbedErrorKeepsTheCrashMark(t *testing.T) {
	s := &Session{Redact: redact.Policy{SecretValues: []string{"test"}}}
	got := s.scrubErr(errcode.Wrap(errcode.PreconditionFailed, driver.AppKeepsEndingMessage, driver.ErrAppCrashed))
	if !errors.Is(got, driver.ErrAppCrashed) || errcode.CodeOf(got) != errcode.PreconditionFailed || strings.Contains(got.Error(), "test") {
		t.Fatalf("%v", got)
	}
	if got := s.scrubErr(errcode.Wrap(errcode.DriverError, "test", errors.New("test"))); errors.Unwrap(got) != nil || strings.Contains(got.Error(), "test") {
		t.Fatalf("another cause is dropped: %v", got)
	}
}
