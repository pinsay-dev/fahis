package webtv

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

// debugHTTPLimit bounds every DevTools HTTP reply read (/json/list, /json/version).
const debugHTTPLimit = 1 << 20

// getDebugJSON GETs path of the loopback debug endpoint httpBase and decodes the bounded JSON reply into out. what
// names the reply in messages. A transport failure is returned as transportErr(err) so callers choose its code.
func getDebugJSON(ctx context.Context, httpBase, path, what string, out any, transportErr func(error) error) error {
	u, err := url.Parse(httpBase)
	if err != nil || u.Host == "" || u.Scheme != "http" {
		return errcode.New(errcode.InvalidInput, "invalid debug base URL")
	}
	if !loopbackHost(u.Hostname()) {
		return errcode.New(errcode.PolicyDenied, "debug base host must be loopback")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(httpBase, "/")+path, nil)
	if err != nil {
		return errcode.Wrap(errcode.InvalidInput, "invalid debug base URL", err)
	}
	client := &http.Client{
		Transport:     &http.Transport{Proxy: nil, DialContext: (&net.Dialer{}).DialContext},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return transportErr(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errcode.New(errcode.DriverError, fmt.Sprintf("%s status %d", what, resp.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, debugHTTPLimit+1))
	if err != nil {
		return errcode.Wrap(errcode.DriverError, what+" read failed", err)
	}
	if len(body) > debugHTTPLimit {
		return errcode.New(errcode.ResourceLimit, what+" exceeds 1 MiB")
	}
	if err := strictjson.Decode(body, out, protocolJSON); err != nil {
		return errcode.Wrap(errcode.DriverError, what+" is invalid", err)
	}
	return nil
}

// PageTargets returns every target of the loopback debug endpoint's /json/list, unfiltered.
func PageTargets(ctx context.Context, httpBase string) ([]Target, error) {
	var targets []Target
	err := getDebugJSON(ctx, httpBase, "/json/list", "debug target list", &targets, func(err error) error {
		return errcode.Wrap(errcode.DriverError, "debug target list failed", err)
	})
	if err != nil {
		return nil, err
	}
	return targets, nil
}

// Version holds the fields Fahis reads from a DevTools endpoint's /json/version.
type Version struct {
	Browser         string `json:"Browser"`
	ProtocolVersion string `json:"Protocol-Version"`
}

// maxBrowserLen bounds the Browser string Fahis keeps for reports.
const maxBrowserLen = 128

// ReadVersion reads /json/version of the loopback debug endpoint httpBase. Nothing answering is
// PREREQUISITE_MISSING naming the endpoint (scheme, host and port only) and how to start a browser on it. The
// Browser string is kept to printable ASCII and at most 128 bytes.
func ReadVersion(ctx context.Context, httpBase string) (Version, error) {
	var v Version
	err := getDebugJSON(ctx, httpBase, "/json/version", "DevTools version", &v, func(err error) error {
		port := "<port>"
		if u, perr := url.Parse(httpBase); perr == nil && u.Port() != "" {
			port = u.Port()
		}
		return errcode.Wrap(errcode.PrerequisiteMissing, fmt.Sprintf("the DevTools endpoint %s does not answer; start the browser with --remote-debugging-port=%s", endpointOf(httpBase), port), err)
	})
	if err != nil {
		return Version{}, err
	}
	v.Browser = printableASCII(v.Browser, maxBrowserLen)
	v.ProtocolVersion = printableASCII(v.ProtocolVersion, 16)
	return v, nil
}

// endpointOf returns scheme://host of a debug base URL (no user info, path or query).
func endpointOf(httpBase string) string {
	u, err := url.Parse(httpBase)
	if err != nil || u.Host == "" {
		return "(invalid URL)"
	}
	return u.Scheme + "://" + u.Host
}

func printableASCII(s string, max int) string {
	var b strings.Builder
	for _, r := range s {
		if b.Len() >= max {
			break
		}
		if r >= 0x20 && r < 0x7f {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// PageMatcher chooses the app's page among a browser's targets: Segment matches a whole URL path segment
// (/<Segment>/); Prefix matches the start of the page URL without its query and fragment. Exactly one is set.
type PageMatcher struct{ Segment, Prefix string }

func (m PageMatcher) String() string {
	if m.Prefix != "" {
		return "URL prefix " + m.Prefix
	}
	return "path segment /" + m.Segment + "/"
}

// Matches reports whether the page URL raw is the app's document. The zero matcher matches every URL. A prefix is
// compared case-insensitively on scheme and host, and case-sensitively on the path.
func (m PageMatcher) Matches(raw string) bool {
	if m.Segment == "" && m.Prefix == "" {
		return true
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	if m.Prefix != "" {
		p, err := url.Parse(m.Prefix)
		if err != nil {
			return false
		}
		u.RawQuery, u.ForceQuery, u.Fragment, u.RawFragment = "", false, "", ""
		return strings.HasPrefix(canonicalURL(u), canonicalURL(p))
	}
	return strings.Contains(u.Path, "/"+m.Segment+"/")
}

// canonicalURL lowercases the scheme and host of u and keeps its path as is.
func canonicalURL(u *url.URL) string {
	c := *u
	c.Scheme, c.Host = strings.ToLower(c.Scheme), strings.ToLower(c.Host)
	return c.String()
}

// maxListedPages bounds the open pages named in a "no page matches" message.
const maxListedPages = 10

// redactedURL returns scheme, host and path of a page URL: never its user info, query or fragment.
func redactedURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "(unparsable URL)"
	}
	if u.Host == "" {
		return u.Scheme + ":" + u.Path
	}
	return u.Scheme + "://" + u.Host + u.Path
}

// SelectPage returns the one "page" target m matches. None is PREREQUISITE_MISSING naming the matcher and the open
// pages (count, and up to 10 URLs with query and fragment removed); more than one is AMBIGUOUS_SELECTOR. hint, when
// set, is appended to both messages (e.g. "set targets.tv.page"). The chosen target's WebSocket must be a loopback
// ws URL (POLICY_DENIED otherwise).
func SelectPage(ts []Target, m PageMatcher, hint string) (Target, error) {
	if (m.Segment == "") == (m.Prefix == "") || strings.Contains(m.Segment, "/") {
		return Target{}, errcode.New(errcode.InvalidInput, "invalid page matcher")
	}
	var found []Target
	var open []string
	for _, t := range ts {
		if t.Type != "page" {
			continue
		}
		if len(open) < maxListedPages {
			open = append(open, redactedURL(t.URL))
		}
		if m.Matches(t.URL) {
			found = append(found, t)
		}
	}
	suffix := ""
	if hint != "" {
		suffix = "; " + hint
	}
	switch len(found) {
	case 0:
		pages := 0
		for _, t := range ts {
			if t.Type == "page" {
				pages++
			}
		}
		list := "none"
		if len(open) > 0 {
			list = strings.Join(open, ", ")
			if pages > len(open) {
				list += ", …"
			}
		}
		return Target{}, errcode.New(errcode.PrerequisiteMissing, fmt.Sprintf("no open page matches the %s (%d open pages: %s)%s", m, pages, list, suffix))
	case 1:
	default:
		return Target{}, errcode.New(errcode.AmbiguousSelector, fmt.Sprintf("%d open pages match the %s; close the extra tabs or narrow the page matcher%s", len(found), m, suffix))
	}
	wu, err := url.Parse(found[0].WebSocketDebuggerURL)
	if err != nil || wu.Scheme != "ws" || !loopbackHost(wu.Hostname()) {
		return Target{}, errcode.New(errcode.PolicyDenied, "debug target WebSocket must be a loopback ws URL (127.0.0.1, localhost or ::1)")
	}
	return found[0], nil
}

// SelectAppPage returns the one page target whose URL path holds /<segment>/ as a whole path segment
// (SelectPage with a segment matcher and no hint).
func SelectAppPage(ts []Target, segment string) (Target, error) {
	if segment == "" || strings.Contains(segment, "/") {
		return Target{}, errcode.New(errcode.InvalidInput, "invalid app path segment")
	}
	return SelectPage(ts, PageMatcher{Segment: segment}, "")
}
