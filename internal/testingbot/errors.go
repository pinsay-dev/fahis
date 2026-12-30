package testingbot

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

const maxMessage = 200

// classifyHTTP maps a non-2xx response to a catalog error. what names the operation, e.g. "user".
func classifyHTTP(status int, body []byte, what string) error {
	switch status {
	case 401, 403:
		return errcode.New(errcode.PrerequisiteMissing, fmt.Sprintf("TestingBot rejected the credentials (HTTP %d)", status))
	case 404:
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("testingbot %s: not found (HTTP 404)", what))
	}
	return errcode.New(errcode.DriverError, fmt.Sprintf("testingbot %s: HTTP %d: %s", what, status, bodyMessage(body)))
}

// transportError maps a transport failure to DRIVER_ERROR. It uses url.Error.Err only, so the URL never appears.
func transportError(err error, what string) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return errcode.New(errcode.DriverError, fmt.Sprintf("testingbot %s: %v", what, err))
}

func bodyMessage(body []byte) string {
	var m map[string]json.RawMessage
	if json.Unmarshal(bytes.TrimSpace(body), &m) == nil {
		for _, k := range []string{"message", "error"} {
			var s string
			if raw, ok := m[k]; ok && json.Unmarshal(raw, &s) == nil && s != "" {
				return clean(s)
			}
		}
	}
	return clean(string(body))
}

// clean cuts s to at most maxMessage bytes (on a rune boundary) and replaces control characters with spaces.
func clean(s string) string {
	if len(s) > maxMessage {
		s = s[:maxMessage]
		for len(s) > 0 && !utf8.ValidString(s) {
			s = s[:len(s)-1]
		}
	}
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			return ' '
		}
		return r
	}, s)
}

// scrub replaces any occurrence of the key or secret with <redacted>.
func scrub(msg string, c Credentials) string {
	for _, v := range c.Values() {
		if v != "" {
			msg = strings.ReplaceAll(msg, v, "<redacted>")
		}
	}
	return msg
}

// scrubError returns err with its message scrubbed. Non-catalog errors become DRIVER_ERROR.
func scrubError(err error, c Credentials) error {
	if err == nil {
		return nil
	}
	if e, ok := errcode.As(err); ok {
		out := *e
		out.Message = scrub(e.Message, c)
		out.Cause = nil
		return &out
	}
	return errcode.New(errcode.DriverError, scrub(err.Error(), c))
}

// IsDeviceBusy reports whether err is the hub's "device is in use" answer to a session create:
// HTTP 400 "TestingBot was unable to fulfill your request, most likely the device is currently in use…".
func IsDeviceBusy(err error) bool {
	e, ok := errcode.As(err)
	if !ok {
		return false
	}
	return strings.HasPrefix(e.Message, "testingbot hub HTTP 400:") && strings.Contains(e.Message, "unable to fulfill your request")
}

// AppDidNotStart reports whether err is the hub's answer to a session create whose app, installed and started, did not
// come to the front: "Cannot start the '<app>' application…" (Android), "Cannot launch <app> application…" (iPhone).
// It proves no crash: an app that opens another one is refused with the same words (measured on a Galaxy S25).
func AppDidNotStart(err error, app string) bool {
	e, ok := errcode.As(err)
	return ok && app != "" && e.Code == errcode.DriverError &&
		(strings.Contains(e.Message, "Cannot start the '"+app+"' application") || strings.Contains(e.Message, "Cannot launch "+app+" application"))
}
