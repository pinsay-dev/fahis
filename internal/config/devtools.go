package config

import (
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// LoopbackHost reports whether host (no port, no brackets) is a loopback name Fahis accepts for Tizen DevTools
// endpoints and WebSockets: 127.0.0.1, ::1 or localhost (any case).
func LoopbackHost(host string) bool {
	switch strings.ToLower(host) {
	case "127.0.0.1", "::1", "localhost":
		return true
	}
	return false
}

// CheckDevTools validates a tizen target's devtools value: an http URL of a loopback host with an explicit port,
// and nothing else (no user info, path other than "/", query or fragment). A non-loopback host is POLICY_DENIED;
// every other problem is INVALID_INPUT. field is the JSON path named in messages, e.g. "targets.tv.devtools".
// Messages never repeat the value (it could carry credentials).
func CheckDevTools(field, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.Host == "" || u.Opaque != "" {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("%s: must be an http:// URL such as http://127.0.0.1:9222", field))
	}
	if u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#") {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("%s: must hold only scheme, host and port, such as http://127.0.0.1:9222", field))
	}
	if !LoopbackHost(u.Hostname()) {
		return errcode.New(errcode.PolicyDenied, fmt.Sprintf("%s: the DevTools endpoint must be loopback (127.0.0.1, localhost or ::1)", field))
	}
	n, err := strconv.Atoi(u.Port())
	if err != nil || n < 1 || n > 65535 {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("%s: needs a port, such as http://127.0.0.1:9222", field))
	}
	return nil
}

var pageSegment = regexp.MustCompile(`^[A-Za-z0-9._~-]{1,128}$`)

// IsPagePrefix reports whether a valid page matcher is a URL prefix (else it is a path segment).
func IsPagePrefix(page string) bool { return strings.Contains(page, "://") }

// CheckPage validates a tizen target's page matcher: a path segment such as "demo-web" (letters, digits, . _ ~ -;
// not "." or "..") or an http(s) URL prefix with a host and no user info, query or fragment, at most 2048 bytes.
// Every problem is INVALID_INPUT.
func CheckPage(field, raw string) error {
	if !IsPagePrefix(raw) {
		if pageSegment.MatchString(raw) && raw != "." && raw != ".." {
			return nil
		}
	} else if u, err := url.Parse(raw); err == nil && len(raw) <= 2048 && (u.Scheme == "http" || u.Scheme == "https") &&
		u.Host != "" && u.User == nil && u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" && !strings.Contains(raw, "#") {
		return nil
	}
	return errcode.New(errcode.InvalidInput, fmt.Sprintf("%s: must be a path segment such as demo-web, or an http(s) URL prefix such as http://127.0.0.1:8080/app/", field))
}

// CheckFocusClass validates a tizen browser target's focusClass: one CSS class name, without the leading dot, white
// space or control characters, at most 128 bytes. Every problem is INVALID_INPUT.
func CheckFocusClass(field, raw string) error {
	bad := raw == "" || len(raw) > 128 || strings.HasPrefix(raw, ".") || strings.ContainsFunc(raw, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	})
	if bad {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("%s: must be one CSS class name without the dot, such as focused", field))
	}
	return nil
}

// CheckInitScript validates the name of a tizen browser target's initScript: a .js file. The file itself is read when
// a session opens. Every problem is INVALID_INPUT.
func CheckInitScript(field, raw string) error {
	if !strings.EqualFold(filepath.Ext(raw), ".js") {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("%s: must be a .js file, such as tizen-stub.js", field))
	}
	return nil
}
