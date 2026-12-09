package testingbot

import (
	"encoding/base64"
	"strings"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// EnvNames lists every environment variable that can hold a TestingBot credential.
var EnvNames = []string{"TESTINGBOT_KEY", "TESTINGBOT_SECRET", "TB_KEY", "TB_SECRET"}

// Credentials are a TestingBot client key and secret.
type Credentials struct{ Key, Secret string }

// LoadCredentials reads TESTINGBOT_KEY else TB_KEY, and TESTINGBOT_SECRET else TB_SECRET, trimmed.
// A missing value is PREREQUISITE_MISSING naming only the missing variables.
func LoadCredentials(getenv func(string) string) (Credentials, error) {
	pick := func(names ...string) string {
		for _, n := range names {
			if v := strings.TrimSpace(getenv(n)); v != "" {
				return v
			}
		}
		return ""
	}
	c := Credentials{
		Key:    pick("TESTINGBOT_KEY", "TB_KEY"),
		Secret: pick("TESTINGBOT_SECRET", "TB_SECRET"),
	}
	switch {
	case c.Key == "" && c.Secret == "":
		return Credentials{}, errcode.New(errcode.PrerequisiteMissing,
			"TestingBot credentials are not set: set TESTINGBOT_KEY and TESTINGBOT_SECRET (or TB_KEY and TB_SECRET)")
	case c.Key == "":
		return Credentials{}, errcode.New(errcode.PrerequisiteMissing,
			"TestingBot credentials are not set: set TESTINGBOT_KEY (or TB_KEY)")
	case c.Secret == "":
		return Credentials{}, errcode.New(errcode.PrerequisiteMissing,
			"TestingBot credentials are not set: set TESTINGBOT_SECRET (or TB_SECRET)")
	}
	return c, nil
}

// Authorization returns the HTTP Basic header value.
func (c Credentials) Authorization() string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(c.Key+":"+c.Secret))
}

// Values returns the secret values, for redaction.
func (c Credentials) Values() []string { return []string{c.Key, c.Secret} }
