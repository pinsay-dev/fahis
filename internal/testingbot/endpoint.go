package testingbot

import (
	"net/url"
	"strings"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// Default TestingBot endpoints.
const (
	DefaultHubURL = "https://hub.testingbot.com/wd/hub"
	DefaultAPIURL = "https://api.testingbot.com/v1"
	DashboardBase = "https://testingbot.com/members/tests/"
)

// CheckEndpoint accepts https://host[/path], or http:// only to 127.0.0.1, localhost or ::1; never user info, query or fragment.
func CheckEndpoint(raw, field string) error {
	httpsOnly := errcode.New(errcode.InvalidInput, field+": must be https:// (http only for loopback)")
	u, err := url.Parse(raw)
	if err != nil {
		return httpsOnly
	}
	if u.User != nil || strings.Contains(raw, "@") {
		return errcode.New(errcode.InvalidInput, field+": credentials are never read from fahis.config.json; set TESTINGBOT_KEY and TESTINGBOT_SECRET in the environment")
	}
	if u.Hostname() == "" {
		return httpsOnly
	}
	switch u.Scheme {
	case "https":
	case "http":
		switch strings.ToLower(u.Hostname()) {
		case "127.0.0.1", "localhost", "::1":
		default:
			return httpsOnly
		}
	default:
		return httpsOnly
	}
	if strings.ContainsAny(raw, "?#") {
		return errcode.New(errcode.InvalidInput, field+": must not contain a query or fragment")
	}
	return nil
}
