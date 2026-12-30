package worker

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/target"
)

// An app that crashed while the worker set the session up is a failed test on the controller too (driver.ErrAppCrashed);
// no other refusal is. The mark does not depend on the message, which the worker's secrets may change.
func TestRemoteOpenKeepsTheCrashMark(t *testing.T) {
	for name, tc := range map[string]struct {
		err    error
		secret string
		crash  bool
	}{
		"crash":                              {errcode.Wrap(errcode.PreconditionFailed, driver.AppCrashedMessage+" (process 42 ended)", driver.ErrAppCrashed), "pw-1234", true},
		"ends as it starts":                  {errcode.Wrap(errcode.PreconditionFailed, driver.AppKeepsEndingMessage+" (x)", driver.ErrAppCrashed), "pw-1234", true},
		"crash, a secret inside the message": {errcode.Wrap(errcode.PreconditionFailed, driver.AppCrashedMessage+" (process 42 ended)", driver.ErrAppCrashed), "test", true},
		"another precondition":               {errcode.New(errcode.PreconditionFailed, "the locale could not be set"), "pw-1234", false},
		"not in front":                       {errcode.New(errcode.DriverError, "app a did not reach the foreground within 15s"), "pw-1234", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("FAHIS_TEST_PW", tc.secret)
			e := startRemote(t, nil)
			e.op.err = tc.err
			_, err := e.opener.Open(context.Background(), target.Options{Config: e.cfg, TargetName: "dev", SessionID: "sess_x/1"})
			if errcode.CodeOf(err) != errcode.CodeOf(tc.err) || errors.Is(err, driver.ErrAppCrashed) != tc.crash {
				t.Fatalf("%v, crash %v", err, errors.Is(err, driver.ErrAppCrashed))
			}
			if tc.secret == "test" && strings.Contains(err.Error(), "test") {
				t.Fatalf("the secret is in the message: %v", err)
			}
		})
	}
}

// The same mark on an answer during the session: the runner's end check fails a test whose last action left the app ending
// again and again only when it sees driver.ErrAppCrashed.
func TestRemoteObserveKeepsTheCrashMark(t *testing.T) {
	for name, tc := range map[string]struct {
		err    error
		secret string // the value of the worker's secret, masked in the message before the worker's answer is built
		crash  bool
	}{
		"ends as it starts": {errcode.Wrap(errcode.PreconditionFailed, driver.AppKeepsEndingMessage+" (x)", driver.ErrAppCrashed), "pw-1234", true},
		"ends as it starts, a secret inside the message": {errcode.Wrap(errcode.PreconditionFailed, driver.AppKeepsEndingMessage+" (x)", driver.ErrAppCrashed), "test", true},
		"crash, a secret is the message's first word":    {errcode.Wrap(errcode.PreconditionFailed, driver.AppCrashedMessage+" (x)", driver.ErrAppCrashed), "the", true},
		"another precondition":                           {errcode.New(errcode.PreconditionFailed, "something else"), "pw-1234", false},
		"only the words, not the mark":                   {errcode.New(errcode.PreconditionFailed, driver.AppCrashedMessage), "pw-1234", false},
		"a device fault":                                 {errcode.New(errcode.DriverError, "UIA2 transport error"), "pw-1234", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("FAHIS_TEST_PW", tc.secret)
			e := startRemote(t, nil)
			o := e.open(t, nil)
			d := e.op.last()
			d.mu.Lock()
			d.obsErr = tc.err
			d.mu.Unlock()
			_, err := o.Stepper.Observe(context.Background())
			if errcode.CodeOf(err) != errcode.CodeOf(tc.err) || errors.Is(err, driver.ErrAppCrashed) != tc.crash {
				t.Fatalf("%v, crash %v", err, errors.Is(err, driver.ErrAppCrashed))
			}
			if strings.Contains(err.Error(), tc.secret) {
				t.Fatalf("the secret is in the message: %v", err)
			}
		})
	}
}
