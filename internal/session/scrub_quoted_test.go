package session

import (
	"fmt"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/redact"
)

// An error that shows a secret only in its quoted form (%q escapes the quote) is scrubbed too.
func TestScrubErrFindsAQuotedSecret(t *testing.T) {
	const secret = `hunter2"SECRET`
	s := &Session{Redact: redact.Policy{SecretValues: []string{secret}}}
	err := s.scrubErr(errcode.New(errcode.DriverError, fmt.Sprintf("bad text %q", secret)).WithOutcome(errcode.Unknown))
	e, ok := errcode.As(err)
	if !ok || e.Message != `bad text "[REDACTED]"` || e.Code != errcode.DriverError || e.Outcome != errcode.Unknown {
		t.Fatalf("err = %v", err)
	}
}
