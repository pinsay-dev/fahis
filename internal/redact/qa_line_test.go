package redact

import (
	"crypto/rand"
	"strings"
	"testing"
)

// qaSecret is made up for one test; a failure never prints it.
func qaSecret() string { return "Q" + rand.Text()[:15] }

// qaGone checks that no part of secret (8 characters or more) is left of in.
func qaGone(t *testing.T, name string, values []string, in, secret string) {
	t.Helper()
	out := line(t, values, in)
	for i := 0; i+8 <= len(secret); i++ {
		if strings.Contains(out, secret[i:i+8]) {
			t.Errorf("%s: the secret is left in %q", name, strings.ReplaceAll(out, secret, "<SECRET>"))
			return
		}
	}
}

// AC 19: the value after authorization, whatever its scheme is.
func TestQALineAuthorizationSchemes(t *testing.T) {
	s := qaSecret()
	for name, in := range map[string]string{
		"Token":      "Authorization: Token " + s,
		"ApiKey":     "authorization: ApiKey " + s,
		"equals":     "authorization=Token " + s + " sent",
		"Digest":     `Authorization: Digest username="u", response="` + s + `"`,
		"cookies":    "Cookie: lang=ar; sid=" + s,
		"Set-Cookie": "set-cookie: lang=ar; sid=" + s,
	} {
		qaGone(t, name, nil, in, s)
	}
}
