package worker

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// An app that crashed while the worker set the session up is a failed test on the controller too (driver.ErrAppCrashed);
// no other refusal is.
func TestRemoteOpenKeepsTheCrashMark(t *testing.T) {
	for _, tc := range []struct {
		code  errcode.Code
		msg   string
		crash bool
	}{
		{errcode.PreconditionFailed, driver.AppCrashedMessage + " (process 42 ended)", true},
		{errcode.PreconditionFailed, "the locale could not be set", false},
		{errcode.DriverError, "app a did not reach the foreground within 15s", false},
	} {
		fw := startFakeWorker(t, func(w http.ResponseWriter, _ *http.Request, _ *fakeWorker) {
			_ = json.NewEncoder(w).Encode(Envelope{Error: &EnvelopeError{Code: string(tc.code), Message: tc.msg}})
		})
		_, err := fw.open(t, Opener{}, demoApp)
		if errcode.CodeOf(err) != tc.code || errors.Is(err, driver.ErrAppCrashed) != tc.crash {
			t.Errorf("%s %q: %v, crash %v", tc.code, tc.msg, err, errors.Is(err, driver.ErrAppCrashed))
		}
	}
}
