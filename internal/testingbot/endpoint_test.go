package testingbot_test

import (
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/testingbot"
)

func TestCheckEndpoint(t *testing.T) {
	const httpsMsg = "f: must be https:// (http only for loopback)"
	cases := []struct {
		raw     string
		wantMsg string // "" = accepted; prefix match otherwise
	}{
		{testingbot.DefaultHubURL, ""},
		{testingbot.DefaultAPIURL, ""},
		{"https://example.com", ""},
		{"http://127.0.0.1:4723/wd/hub", ""},
		{"http://localhost:8080", ""},
		{"http://[::1]:8080/v1", ""},
		{"http://example.com/v1", httpsMsg},
		{"ftp://example.com", httpsMsg},
		{"example.com", httpsMsg},
		{"https://user:pw@example.com", "f: credentials are never read from fahis.config.json; set TESTINGBOT_KEY and TESTINGBOT_SECRET in the environment"},
		{"https://user@example.com", "f: credentials are never read"},
		{"https://example.com/v1?key=1", "f: must not contain a query or fragment"},
		{"https://example.com/v1#x", "f: must not contain a query or fragment"},
	}
	for _, c := range cases {
		err := testingbot.CheckEndpoint(c.raw, "f")
		if c.wantMsg == "" {
			if err != nil {
				t.Errorf("%q: unexpected %v", c.raw, err)
			}
			continue
		}
		e, ok := errcode.As(err)
		if !ok || e.Code != errcode.InvalidInput || !strings.HasPrefix(e.Message, c.wantMsg) {
			t.Errorf("%q: err = %v, want INVALID_INPUT %q", c.raw, err, c.wantMsg)
		}
	}
}
