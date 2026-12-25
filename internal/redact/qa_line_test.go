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

// AC 19: a known value URL-encoded, also the way encodeURI and the browser write a path: @ ! ' ( ) * and the like stay.
func TestQALineKnownValueInAPath(t *testing.T) {
	s := qaSecret()
	for _, c := range []struct{ name, value, written string }{
		{"encodeURI, @ and !", "p@ " + s + "!", "p@%20" + s + "!"},
		{"encodeURI, ? and #", "a?b#c " + s, "a?b#c%20" + s},
		{"browser path, Arabic and !", "سر!@" + s, "/media/%D8%B3%D8%B1!@" + s + "/a.png"},
	} {
		qaGone(t, c.name, []string{c.value}, "x "+c.written+" y", s)
	}
	// A value of 2 characters that stands alone, encoded.
	if out := line(t, []string{"سر"}, "pin %D8%B3%D8%B1 end"); strings.Contains(out, "%D8%B3%D8%B1") {
		t.Errorf("a value of 2 characters, URL-encoded, is left: %q", out)
	}
}

// AC 20: an address loses its query, fragment and user name whole, also with a quote in them.
func TestQALineAddressWithAQuote(t *testing.T) {
	s := qaSecret()
	for name, in := range map[string]string{
		"query":     "GET https://h.test/find?name=O'Brien&code=" + s + " failed",
		"fragment":  "at https://h.test/app#state='a'&code=" + s,
		"user name": "GET https://user:o'" + s + "@h.test/a failed",
		"data":      `load data:text/javascript,run("` + s + `") failed`,
	} {
		qaGone(t, name, nil, in, s)
	}
}
