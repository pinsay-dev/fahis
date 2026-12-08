package testingbot_test

import (
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/testingbot"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoadCredentials(t *testing.T) {
	cases := []struct {
		name    string
		env     map[string]string
		key     string
		secret  string
		wantMsg string
	}{
		{"testingbot vars", map[string]string{"TESTINGBOT_KEY": " k1 ", "TESTINGBOT_SECRET": "s1\n"}, "k1", "s1", ""},
		{"tb vars only", map[string]string{"TB_KEY": "k2", "TB_SECRET": "s2"}, "k2", "s2", ""},
		{"mixed precedence", map[string]string{"TESTINGBOT_KEY": "k1", "TB_KEY": "k2", "TB_SECRET": "s2"}, "k1", "s2", ""},
		{"both set, testingbot wins", map[string]string{"TESTINGBOT_KEY": "k1", "TESTINGBOT_SECRET": "s1", "TB_KEY": "k2", "TB_SECRET": "s2"}, "k1", "s1", ""},
		{"secret missing", map[string]string{"TESTINGBOT_KEY": "k"}, "", "",
			"TestingBot credentials are not set: set TESTINGBOT_SECRET (or TB_SECRET)"},
		{"key missing", map[string]string{"TB_SECRET": "s", "TESTINGBOT_KEY": "  "}, "", "",
			"TestingBot credentials are not set: set TESTINGBOT_KEY (or TB_KEY)"},
		{"both missing", nil, "", "",
			"TestingBot credentials are not set: set TESTINGBOT_KEY and TESTINGBOT_SECRET (or TB_KEY and TB_SECRET)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := testingbot.LoadCredentials(env(c.env))
			if c.wantMsg != "" {
				e, ok := errcode.As(err)
				if !ok || e.Code != errcode.PrerequisiteMissing || e.Message != c.wantMsg {
					t.Fatalf("err = %v, want PREREQUISITE_MISSING %q", err, c.wantMsg)
				}
				return
			}
			if err != nil || got.Key != c.key || got.Secret != c.secret {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
}

func TestCredentialsAuthorization(t *testing.T) {
	c := testingbot.Credentials{Key: "a", Secret: "b"}
	if got := c.Authorization(); got != "Basic YTpi" {
		t.Fatalf("Authorization = %q", got)
	}
	if v := c.Values(); len(v) != 2 || v[0] != "a" || v[1] != "b" {
		t.Fatalf("Values = %v", v)
	}
}
