// Package apple talks to WebDriverAgent (WDA) over HTTP and parses its XML source (SPEC §5.3, §17.1).
//
// The client only reaches a WDA on this machine (a simulator or an iproxy tunnel); remote Apple runs go through
// workers. Routes follow appium-webdriveragent 16.16.0.
package apple

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

const (
	bigResponseLimit   = 64 << 20 // source and screenshot
	smallResponseLimit = 1 << 20
	maxActionMs        = 600_000

	elementKeyLegacy = "ELEMENT"
	elementKeyW3C    = "element-6066-11e4-a52e-4f735466cecf"
)

// Client is a WDA HTTP client for one session. A Client is safe for concurrent use.
type Client struct {
	base *url.URL
	hc   *http.Client

	remote   *RemoteHub // nil for a local WDA
	basePath string     // the hub path (e.g. "/wd/hub"); "" locally

	mu        sync.Mutex
	sessionID string
}

// NewClient returns a client for a WDA at baseURL, which must be http on 127.0.0.1, [::1] or localhost with an
// explicit port. hc nil uses a client with a 60 second timeout. Redirects are never followed.
func NewClient(baseURL string, hc *http.Client) (*Client, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, errcode.New(errcode.InvalidInput, "WDA base URL is not a valid URL")
	}
	host := u.Hostname()
	if u.Scheme != "http" || u.User != nil || (host != "127.0.0.1" && host != "::1" && host != "localhost") ||
		u.Port() == "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return nil, errcode.New(errcode.PolicyDenied,
			"WDA base URL must be http://127.0.0.1:<port>, http://[::1]:<port> or http://localhost:<port>")
	}
	var c http.Client
	if hc == nil {
		c = http.Client{Timeout: 60 * time.Second}
	} else {
		c = *hc
	}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{base: &url.URL{Scheme: "http", Host: u.Host}, hc: &c}, nil
}

// RemoteHub configures a remote Appium XCUITest hub (TestingBot). Authorization is a full header value ("Basic …");
// it is a secret and never appears in an error or log.
type RemoteHub struct{ Authorization string }

// Remote reports whether the client drives a session on a remote hub (TestingBot).
func (c *Client) Remote() bool { return c.remote != nil }

// NewRemoteClient returns a client for an existing session on a remote Appium XCUITest hub at baseURL: https
// (any host), or http only for a loopback host, with no user info, query or fragment. The URL's path is kept as
// the hub path. hc nil uses a client with a 120 second timeout. Redirects are never followed.
func NewRemoteClient(baseURL string, hub RemoteHub, sessionID string, hc *http.Client) (*Client, error) {
	deny := errcode.New(errcode.PolicyDenied, "remote hub URL must be https:// (http only for loopback), with no user info, query or fragment")
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, deny
	}
	host := u.Hostname()
	loopback := host == "127.0.0.1" || host == "::1" || host == "localhost"
	if host == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" ||
		!(u.Scheme == "https" || (u.Scheme == "http" && loopback)) {
		return nil, deny
	}
	if hub.Authorization == "" {
		return nil, errcode.New(errcode.InvalidInput, "remote hub authorization is empty")
	}
	if sessionID == "" || strings.ContainsAny(sessionID, "/?#") || strings.IndexFunc(sessionID, func(r rune) bool { return r < 0x20 || r == 0x7f }) >= 0 {
		return nil, errcode.New(errcode.InvalidInput, "remote session id is not valid")
	}
	var c http.Client
	if hc == nil {
		c = http.Client{Timeout: 120 * time.Second, Transport: &http.Transport{
			Proxy:               http.ProxyFromEnvironment,
			DialContext:         (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
			TLSHandshakeTimeout: 10 * time.Second,
		}}
	} else {
		c = *hc
	}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{
		base:      &url.URL{Scheme: u.Scheme, Host: u.Host},
		hc:        &c,
		remote:    &hub,
		basePath:  strings.TrimRight(u.Path, "/"),
		sessionID: sessionID,
	}, nil
}

var errNotOnHub = errcode.New(errcode.UnsupportedCapability, "not available on a remote hub session")

// hubMessage returns the first line of the body's top-level "message", at most 200 bytes ("" when there is none).
func hubMessage(raw []byte) string {
	var body struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &body) != nil {
		return ""
	}
	m := body.Message
	if i := strings.IndexAny(m, "\r\n"); i >= 0 {
		m = m[:i]
	}
	m = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, m)
	return clip(m, 200)
}

// SessionID returns the current WDA session id, or "" when there is none.
func (c *Client) SessionID() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.sessionID
}

func (c *Client) session() (string, error) {
	id := c.SessionID()
	if id == "" {
		return "", errcode.New(errcode.SessionNotFound, "no WDA session; call CreateSession first")
	}
	return id, nil
}

// request describes one WDA call. route is a template relative to the session (when session is set) or to the
// base; "{eid}" and "{name}" are replaced from params (escaped once on the wire). The template, never the
// substituted values, is what appears in errors.
type request struct {
	method        string
	route         string
	query         string
	params        map[string]string
	body          any
	session       bool
	limit         int64
	legacySession bool // CreateSession only: accept a top-level sessionId when there is no value
}

// reply is a validated WDA response envelope.
type reply struct {
	value    json.RawMessage
	label    string
	mutating bool
}

// bad is a malformed or unexpected response (DRIVER_ERROR, never retryable). After a mutating request was
// written it cannot prove the command was rejected, so the outcome is unknown.
func (r reply) bad(msg string) error { return badResponse(r.label, r.mutating, msg) }

func badResponse(label string, mutating bool, msg string) error {
	return uncertainIf(mutating, errcode.New(errcode.DriverError, label+": "+msg))
}

// decode decodes the reply value into v with strictjson (duplicates and case twins rejected, extra members
// accepted). Decoder errors are never copied: they can quote server content.
func (r reply) decode(v any, what string) error {
	if strictjson.Decode(r.value, v, strictjson.Options{MaxBytes: bigResponseLimit, MaxDepth: 64, AllowUnknownFields: true}) != nil {
		return r.bad(what)
	}
	return nil
}

func (c *Client) call(ctx context.Context, rq request) (reply, error) {
	mutating := rq.method != http.MethodGet
	route, decoded, escaped := rq.route, rq.route, rq.route
	if len(rq.params) > 0 {
		// One pass over the original template: inserted values are never reread as placeholders.
		var dp, ep []string
		for k, v := range rq.params {
			dp = append(dp, "{"+k+"}", v)
			ep = append(ep, "{"+k+"}", url.PathEscape(v))
		}
		decoded = strings.NewReplacer(dp...).Replace(rq.route)
		escaped = strings.NewReplacer(ep...).Replace(rq.route)
	}
	if rq.session {
		id, err := c.session()
		if err != nil {
			return reply{}, err
		}
		route = "/session/{id}" + route
		decoded = "/session/" + id + decoded
		escaped = "/session/" + url.PathEscape(id) + escaped
	}
	label := rq.method + " " + route
	rp := reply{label: label, mutating: mutating}

	var rd io.Reader
	if rq.body != nil {
		b, err := json.Marshal(rq.body)
		if err != nil {
			return rp, errcode.New(errcode.InvalidInput, label+": request body is not encodable")
		}
		rd = bytes.NewReader(b)
	}
	u := *c.base
	u.Path = c.basePath + decoded
	u.RawPath = c.basePath + escaped
	u.RawQuery = rq.query
	req, err := http.NewRequestWithContext(ctx, rq.method, u.String(), rd)
	if err != nil {
		return rp, errcode.New(errcode.InvalidInput, label+": cannot build request")
	}
	req.Header.Set("Accept", "application/json")
	if c.remote != nil {
		req.Header.Set("Authorization", c.remote.Authorization)
	}
	if rq.body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.hc.Do(req)
	if err != nil {
		return rp, transportError(ctx, rq.method, label, "transport error", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, rq.limit+1))
	if err != nil {
		return rp, transportError(ctx, rq.method, label, "response read error", err)
	}
	if int64(len(data)) > rq.limit {
		if mutating {
			// ResourceLimit is retryable as not-started; a response over the cap proves nothing about the command.
			return rp, errcode.New(errcode.UncertainOutcome, fmt.Sprintf("%s: response exceeds %d bytes", label, rq.limit))
		}
		return rp, errcode.New(errcode.ResourceLimit, fmt.Sprintf("%s: response exceeds %d bytes", label, rq.limit))
	}

	httpFail := func() error { return badResponse(label, mutating, fmt.Sprintf("HTTP %d", resp.StatusCode)) }
	ok2xx := resp.StatusCode >= 200 && resp.StatusCode <= 299

	if c.remote != nil && resp.StatusCode == http.StatusUnauthorized {
		e := errcode.New(errcode.PrerequisiteMissing, "TestingBot rejected the credentials (HTTP 401)")
		if mutating {
			e = e.WithOutcome(errcode.NotStarted) // a 401 means the command never ran
		}
		return rp, e
	}
	if c.remote != nil && !ok2xx && !hasW3CError(data, rq.limit) {
		msg := fmt.Sprintf("testingbot hub HTTP %d", resp.StatusCode)
		if m := hubMessage(data); m != "" {
			msg += ": " + m
		}
		switch resp.StatusCode {
		case http.StatusNotFound:
			return rp, errcode.Wrap(errcode.SessionNotFound, msg, driver.ErrDeviceGone)
		case http.StatusForbidden:
			return rp, errcode.New(errcode.PrerequisiteMissing, msg)
		}
		return rp, uncertainIf(mutating, errcode.New(errcode.DriverError, msg))
	}

	var env struct {
		Value     json.RawMessage `json:"value"`
		SessionID string          `json:"sessionId"`
	}
	if strictjson.Decode(data, &env, strictjson.Options{MaxBytes: rq.limit, MaxDepth: 64, AllowUnknownFields: true}) != nil ||
		(len(env.Value) == 0 && !(rq.legacySession && env.SessionID != "")) {
		if !ok2xx {
			return rp, httpFail()
		}
		return rp, badResponse(label, mutating, "response is not a valid WDA envelope")
	}
	if len(env.Value) == 0 {
		// Older shapes put the session id at the top level (CreateSession only).
		b, _ := json.Marshal(map[string]string{"sessionId": env.SessionID})
		env.Value = b
	}
	isErr, err := w3cError(label, mutating, env.Value)
	if isErr {
		return rp, err
	}
	if err != nil {
		if !ok2xx {
			return rp, httpFail()
		}
		return rp, err
	}
	if !ok2xx {
		return rp, httpFail()
	}
	rp.value = env.Value
	return rp, nil
}

// hasW3CError reports whether data is an envelope whose value is a W3C error object.
func hasW3CError(data []byte, limit int64) bool {
	var env struct {
		Value json.RawMessage `json:"value"`
	}
	if strictjson.Decode(data, &env, strictjson.Options{MaxBytes: limit, MaxDepth: 64, AllowUnknownFields: true}) != nil || len(env.Value) == 0 {
		return false
	}
	isErr, err := w3cError("", false, env.Value)
	return isErr && err != nil
}

// transportError classifies err (timeout or not) and returns a fixed-text error with no cause: Go's HTTP
// parser errors can quote server bytes.
func transportError(ctx context.Context, method, label, what string, err error) error {
	code := errcode.DriverError
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		code = errcode.ActionTimeout
	} else if ne, ok := errors.AsType[net.Error](err); ok && ne.Timeout() {
		code = errcode.ActionTimeout
	}
	e := errcode.New(code, label+": "+what)
	if method != http.MethodGet {
		e = e.WithOutcome(errcode.Unknown)
	}
	return e
}

// confusable reports a key that equals name ignoring case but is not name itself.
func confusable(members map[string]json.RawMessage, names ...string) bool {
	for k := range members {
		for _, n := range names {
			if k != n && strings.EqualFold(k, n) {
				return true
			}
		}
	}
	return false
}

// errAppNotRunning is carried by WebDriverAgent's refusal to serve a session whose app stopped on its own. It never
// says so of an app the session terminated (measured on TestingBot, iOS 26.5).
var errAppNotRunning = errors.New("refused by WebDriverAgent")

// AppNotRunning reports whether err is that refusal: the device answers, the app under test does not run.
func AppNotRunning(err error) bool { return errors.Is(err, errAppNotRunning) }

// appNotRunning recognises that refusal ("The application under test with bundle id '…' is not running, possibly crashed").
func appNotRunning(name, message string) bool {
	return name == "invalid element state" && strings.HasPrefix(message, "The application under test ") &&
		strings.Contains(message, " is not running, possibly crashed")
}

// errLaunchedNotRunning is carried by WebDriverAgent's refusal to create a session whose app it has launched and that does
// not run right after it. It says the same of an app that is not installed.
var errLaunchedNotRunning = errors.New("the app does not run after its launch")

// LaunchedNotRunning reports whether err is that refusal (of CreateSession).
func LaunchedNotRunning(err error) bool { return errors.Is(err, errLaunchedNotRunning) }

// launchedNotRunning recognises it ("Cannot launch … application. Make sure the correct bundle identifier has been provided
// in capabilities and check the device log for possible crash report occurrences").
func launchedNotRunning(name, message string) bool {
	return name == "session not created" && strings.HasPrefix(message, "Cannot launch ") &&
		strings.HasSuffix(message, " possible crash report occurrences")
}

// w3cError inspects a response value. When the value is an object with an "error" member it returns
// (true, the mapped error); a malformed error object returns (false, error). Otherwise (false, nil).
// Server text (error name outside the fixed list, message, stack trace) never enters the error (D1).
func w3cError(label string, mutating bool, value json.RawMessage) (bool, error) {
	if len(value) == 0 || value[0] != '{' {
		return false, nil
	}
	var members map[string]json.RawMessage
	if json.Unmarshal(value, &members) != nil {
		return false, badResponse(label, mutating, "response is not a valid WDA envelope")
	}
	if confusable(members, "error", "message") {
		return true, badResponse(label, mutating, "response has a malformed error value")
	}
	if _, has := members["error"]; !has {
		return false, nil
	}
	var v struct {
		Error      string `json:"error"`
		Message    string `json:"message"`
		Stacktrace string `json:"stacktrace"`
		Traceback  string `json:"traceback"`
	}
	if strictjson.Decode(value, &v, strictjson.Options{MaxBytes: smallResponseLimit, MaxDepth: 64, AllowUnknownFields: true}) != nil || v.Error == "" {
		return true, badResponse(label, mutating, "response has a malformed error value")
	}
	if appNotRunning(v.Error, v.Message) {
		return true, uncertainIf(mutating, errcode.Wrap(errcode.DriverError, label+": the app under test is not running, possibly crashed", errAppNotRunning))
	}
	if launchedNotRunning(v.Error, v.Message) {
		return true, uncertainIf(mutating, errcode.Wrap(errcode.DriverError, label+": server error", errLaunchedNotRunning))
	}
	code, rejected := errcode.DriverError, false
	switch v.Error {
	case "no such element":
		code, rejected = errcode.ElementNotFound, true
	case "stale element reference":
		code, rejected = errcode.StaleReference, true
	case "invalid session id":
		code, rejected = errcode.SessionNotFound, true
	case "unknown command", "unknown method", "unsupported operation":
		code, rejected = errcode.UnsupportedCapability, true
	case "invalid argument":
		rejected = true
	case "timeout":
		code = errcode.ActionTimeout
	default:
		return true, uncertainIf(mutating, errcode.New(errcode.DriverError, label+": server error"))
	}
	e := errcode.New(code, label+": "+v.Error)
	if !rejected {
		e = uncertainIf(mutating, e)
	}
	return true, e
}

func uncertainIf(mutating bool, e *errcode.Error) *errcode.Error {
	if mutating {
		return e.WithOutcome(errcode.Unknown)
	}
	return e
}

// clip returns at most n bytes of s, cut on a UTF-8 boundary.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}

// Status is the WDA /status summary.
type Status struct {
	Ready   bool
	Message string
	Version string
}

// Status calls GET /status (no session needed).
func (c *Client) Status(ctx context.Context) (Status, error) {
	if c.remote != nil {
		return Status{}, errNotOnHub
	}
	r, err := c.call(ctx, request{method: http.MethodGet, route: "/status", limit: smallResponseLimit})
	if err != nil {
		return Status{}, err
	}
	var s struct {
		Ready   bool   `json:"ready"`
		Message string `json:"message"`
		Build   struct {
			Version string `json:"version"`
		} `json:"build"`
	}
	if err := r.decode(&s, "unexpected value"); err != nil {
		return Status{}, err
	}
	return Status{Ready: s.Ready, Message: s.Message, Version: s.Build.Version}, nil
}

// CreateSession calls POST /session for bundleID and keeps the returned session id.
func (c *Client) CreateSession(ctx context.Context, bundleID string) (string, error) {
	if c.remote != nil {
		return "", errNotOnHub
	}
	if bundleID == "" {
		return "", errcode.New(errcode.InvalidInput, "bundle ID is required")
	}
	// shouldTerminateApp false: deleting the session leaves the app running, so a later launch:false session attaches
	// to it (the Android driver behaves the same way).
	return c.createSession(ctx, map[string]any{"bundleId": bundleID, "shouldTerminateApp": false})
}

// CreateAttachedSession calls POST /session without a bundle ID: WDA follows the foreground app.
func (c *Client) CreateAttachedSession(ctx context.Context) (string, error) {
	return c.createSession(ctx, map[string]any{})
}

// SetSnapshotMaxDepth calls POST /session/{id}/appium/settings {"settings":{"snapshotMaxDepth":n}}: how deep WDA's
// source and element queries descend. WDA keeps the setting for its process.
func (c *Client) SetSnapshotMaxDepth(ctx context.Context, n int) error {
	if n < 1 {
		return errcode.New(errcode.InvalidInput, "snapshot depth must be at least 1")
	}
	body := map[string]any{"settings": map[string]any{"snapshotMaxDepth": n}}
	_, err := c.call(ctx, request{method: http.MethodPost, route: "/appium/settings", body: body, session: true, limit: smallResponseLimit})
	return err
}

func (c *Client) createSession(ctx context.Context, alwaysMatch map[string]any) (string, error) {
	if c.remote != nil {
		return "", errNotOnHub
	}
	body := map[string]any{"capabilities": map[string]any{"alwaysMatch": alwaysMatch}}
	r, err := c.call(ctx, request{method: http.MethodPost, route: "/session", body: body, limit: smallResponseLimit, legacySession: true})
	if err != nil {
		return "", err
	}
	var s struct {
		SessionID string `json:"sessionId"`
	}
	if err := r.decode(&s, "response has no session id"); err != nil {
		return "", err
	}
	if s.SessionID == "" {
		return "", r.bad("response has no session id")
	}
	c.mu.Lock()
	c.sessionID = s.SessionID
	c.mu.Unlock()
	return s.SessionID, nil
}

// DeleteSession calls DELETE /session/{id} and forgets the session id on success.
func (c *Client) DeleteSession(ctx context.Context) error {
	if c.remote != nil {
		return errNotOnHub
	}
	id, err := c.session()
	if err != nil {
		return err
	}
	if _, err := c.call(ctx, request{method: http.MethodDelete, session: true, limit: smallResponseLimit}); err != nil {
		return err
	}
	c.mu.Lock()
	if c.sessionID == id {
		c.sessionID = ""
	}
	c.mu.Unlock()
	return nil
}

func (c *Client) stringValue(ctx context.Context, rq request) (string, error) {
	r, err := c.call(ctx, rq)
	if err != nil {
		return "", err
	}
	var s string
	if err := r.decode(&s, "value is not a string"); err != nil {
		return "", err
	}
	return s, nil
}

// Source calls GET /session/{id}/source?format=xml and returns the XML.
func (c *Client) Source(ctx context.Context) ([]byte, error) {
	if c.remote != nil {
		return c.hubSource(ctx)
	}
	s, err := c.stringValue(ctx, request{method: http.MethodGet, route: "/source", query: "format=xml", session: true, limit: bigResponseLimit})
	if err != nil {
		return nil, err
	}
	return []byte(s), nil
}

func (c *Client) hubSource(ctx context.Context) ([]byte, error) {
	s, err := c.stringValue(ctx, request{method: http.MethodGet, route: "/source", session: true, limit: bigResponseLimit})
	if err != nil {
		return nil, err
	}
	return []byte(s), nil
}

// Execute calls POST /session/{id}/execute/sync {"script": script, "args": [arg]} and decodes value into out
// (out may be nil). arg may be a secret and is never put in an error.
func (c *Client) Execute(ctx context.Context, script string, arg any, out any) error {
	body := map[string]any{"script": script, "args": []any{arg}}
	r, err := c.call(ctx, request{method: http.MethodPost, route: "/execute/sync", body: body, session: true, limit: smallResponseLimit})
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	return r.decode(out, "value of "+script+" is not the expected shape")
}

// FrontSource calls the session-less GET /source?format=xml: the tree of whichever app is in front (SpringBoard
// after a terminate or home, a system dialog, another app), not of the session's app.
func (c *Client) FrontSource(ctx context.Context) ([]byte, error) {
	if c.remote != nil {
		return c.hubSource(ctx) // the hub has no session-less source
	}
	s, err := c.stringValue(ctx, request{method: http.MethodGet, route: "/source", query: "format=xml", session: false, limit: bigResponseLimit})
	if err != nil {
		return nil, err
	}
	return []byte(s), nil
}

// ActiveBundleID calls the session-less GET /wda/activeAppInfo and returns the bundle id of the app in front.
func (c *Client) ActiveBundleID(ctx context.Context) (string, error) {
	id, _, err := c.ActiveApp(ctx)
	return id, err
}

// ActiveApp calls the session-less GET /wda/activeAppInfo (mobile: activeAppInfo on a hub) and returns the bundle id
// and the process id of the app in front (pid 0 when WDA does not name one).
func (c *Client) ActiveApp(ctx context.Context) (string, int, error) {
	var v struct {
		BundleID string `json:"bundleId"`
		PID      int    `json:"pid"`
	}
	if c.remote != nil {
		if err := c.Execute(ctx, "mobile: activeAppInfo", map[string]any{}, &v); err != nil {
			return "", 0, err
		}
		return v.BundleID, v.PID, nil
	}
	r, err := c.call(ctx, request{method: http.MethodGet, route: "/wda/activeAppInfo", session: false, limit: smallResponseLimit})
	if err != nil {
		return "", 0, err
	}
	if err := r.decode(&v, "activeAppInfo value is not an object"); err != nil {
		return "", 0, err
	}
	return v.BundleID, v.PID, nil
}

// App states of POST /wda/apps/state (XCUIApplicationState).
const (
	AppStateUnknown           = 0
	AppStateNotRunning        = 1
	AppStateRunningForeground = 4
)

// AppState calls POST /session/{id}/wda/apps/state (mobile: queryAppState on a hub) for bundleID: 1 = not running,
// 2 = suspended in the background, 3 = running in the background, 4 = in front.
func (c *Client) AppState(ctx context.Context, bundleID string) (int, error) {
	var state int
	if c.remote != nil {
		if err := c.Execute(ctx, "mobile: queryAppState", map[string]any{"bundleId": bundleID}, &state); err != nil {
			return AppStateUnknown, err
		}
		return state, nil
	}
	r, err := c.call(ctx, request{method: http.MethodPost, route: "/wda/apps/state", body: map[string]string{"bundleId": bundleID},
		session: true, limit: smallResponseLimit})
	if err != nil {
		return AppStateUnknown, err
	}
	if err := r.decode(&state, "apps/state value is not a number"); err != nil {
		return AppStateUnknown, err
	}
	return state, nil
}

var validUsing = map[string]bool{"accessibility id": true, "class name": true, "predicate string": true, "class chain": true}

// hubUsing maps WebDriverAgent's own locator names to the ones an Appium hub accepts.
var hubUsing = map[string]string{"predicate string": "-ios predicate string", "class chain": "-ios class chain"}

// FindElements calls POST /session/{id}/elements and returns the element ids.
func (c *Client) FindElements(ctx context.Context, using, value string) ([]string, error) {
	if !validUsing[using] {
		return nil, errcode.New(errcode.InvalidInput, "unsupported locator strategy")
	}
	if name, ok := hubUsing[using]; ok && c.remote != nil {
		using = name
	}
	r, err := c.call(ctx, request{method: http.MethodPost, route: "/elements", body: map[string]string{"using": using, "value": value},
		session: true, limit: smallResponseLimit})
	if err != nil {
		return nil, err
	}
	var raw []json.RawMessage
	if err := r.decode(&raw, "value is not a list"); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(raw))
	for _, e := range raw {
		id, err := parseElementID(r, e)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// parseElementID reads an element reference. Presence is tracked apart from type: every id member that is
// present must be a non-empty string, and when both are present they must match.
func parseElementID(r reply, raw json.RawMessage) (string, error) {
	var m map[string]json.RawMessage
	if strictjson.Decode(raw, &m, strictjson.Options{MaxBytes: smallResponseLimit, AllowUnknownFields: true}) != nil || m == nil {
		return "", r.bad("element reference is not an object")
	}
	if confusable(m, elementKeyLegacy, elementKeyW3C) {
		return "", r.bad("element reference has a malformed id member")
	}
	var ids []string
	for _, key := range []string{elementKeyLegacy, elementKeyW3C} {
		v, present := m[key]
		if !present {
			continue
		}
		var s string
		if json.Unmarshal(v, &s) != nil || s == "" || string(v) == "null" {
			return "", r.bad("element reference has an invalid id")
		}
		ids = append(ids, s)
	}
	switch {
	case len(ids) == 0:
		return "", r.bad("element reference has no id")
	case len(ids) == 2 && ids[0] != ids[1]:
		return "", r.bad("element reference has conflicting ids")
	}
	return ids[0], nil
}

func elementRoute(elementID, suffix string) (string, error) {
	if elementID == "" {
		return "", errcode.New(errcode.InvalidInput, "element id is required")
	}
	return "/element/{eid}" + suffix, nil
}

func (c *Client) elementPost(ctx context.Context, elementID, suffix string, body any) error {
	if _, err := c.session(); err != nil {
		return err
	}
	rt, err := elementRoute(elementID, suffix)
	if err != nil {
		return err
	}
	if body == nil {
		body = struct{}{}
	}
	_, err = c.call(ctx, request{method: http.MethodPost, route: rt, params: map[string]string{"eid": elementID},
		body: body, session: true, limit: smallResponseLimit})
	return err
}

// Click calls POST /session/{id}/element/{eid}/click.
func (c *Client) Click(ctx context.Context, elementID string) error {
	return c.elementPost(ctx, elementID, "/click", nil)
}

// SetValue calls POST /session/{id}/element/{eid}/value. text may be a secret and is never put in an error.
func (c *Client) SetValue(ctx context.Context, elementID, text string) error {
	return c.elementPost(ctx, elementID, "/value", map[string]string{"text": text})
}

// SetValueAt is SetValue at a typing speed of frequency keys per second (WDA's per-request "frequency"; WDA's own
// default is 60). text may be a secret and is never put in an error.
func (c *Client) SetValueAt(ctx context.Context, elementID, text string, frequency int) error {
	return c.elementPost(ctx, elementID, "/value", map[string]any{"text": text, "frequency": frequency})
}

// Clear calls POST /session/{id}/element/{eid}/clear.
func (c *Client) Clear(ctx context.Context, elementID string) error {
	return c.elementPost(ctx, elementID, "/clear", nil)
}

// Rect is an element frame in points.
type Rect struct{ X, Y, Width, Height float64 }

// Rect calls GET /session/{id}/element/{eid}/rect.
func (c *Client) Rect(ctx context.Context, elementID string) (Rect, error) {
	if _, err := c.session(); err != nil {
		return Rect{}, err
	}
	rt, err := elementRoute(elementID, "/rect")
	if err != nil {
		return Rect{}, err
	}
	r, err := c.call(ctx, request{method: http.MethodGet, route: rt, params: map[string]string{"eid": elementID}, session: true, limit: smallResponseLimit})
	if err != nil {
		return Rect{}, err
	}
	r2 := struct {
		X      *float64 `json:"x"`
		Y      *float64 `json:"y"`
		Width  *float64 `json:"width"`
		Height *float64 `json:"height"`
	}{}
	if err := r.decode(&r2, "value is not a rect"); err != nil {
		return Rect{}, err
	}
	if r2.X == nil || r2.Y == nil || r2.Width == nil || r2.Height == nil {
		return Rect{}, r.bad("value is not a rect")
	}
	return Rect{X: *r2.X, Y: *r2.Y, Width: *r2.Width, Height: *r2.Height}, nil
}

// Attribute calls GET /session/{id}/element/{eid}/attribute/{name}; a JSON null value returns ("", false).
func (c *Client) Attribute(ctx context.Context, elementID, name string) (string, bool, error) {
	if _, err := c.session(); err != nil {
		return "", false, err
	}
	if name == "" {
		return "", false, errcode.New(errcode.InvalidInput, "attribute name is required")
	}
	rt, err := elementRoute(elementID, "/attribute/{name}")
	if err != nil {
		return "", false, err
	}
	r, err := c.call(ctx, request{method: http.MethodGet, route: rt, params: map[string]string{"eid": elementID, "name": name},
		session: true, limit: smallResponseLimit})
	if err != nil {
		return "", false, err
	}
	v := r.value
	if len(v) == 0 || string(v) == "null" {
		return "", false, nil
	}
	// The whole body was already checked for duplicate members; these probes only pick the scalar type.
	var s string
	if json.Unmarshal(v, &s) == nil {
		return s, true, nil
	}
	var b bool
	if json.Unmarshal(v, &b) == nil {
		return strconv.FormatBool(b), true, nil
	}
	var n json.Number
	if json.Unmarshal(v, &n) == nil {
		return n.String(), true, nil
	}
	return "", false, r.bad("value is not a scalar")
}

// ActiveElement calls GET /session/{id}/element/active (the focused element on tvOS).
func (c *Client) ActiveElement(ctx context.Context) (string, error) {
	r, err := c.call(ctx, request{method: http.MethodGet, route: "/element/active", session: true, limit: smallResponseLimit})
	if err != nil {
		return "", err
	}
	return parseElementID(r, r.value)
}

// PointerAction is one W3C pointer action step. Coordinates are points relative to the viewport.
type PointerAction struct {
	Type       string // "pointerMove", "pointerDown", "pointerUp" or "pause"
	X, Y       float64
	DurationMs int
}

// MarshalJSON writes the W3C form of one pointer action.
func (a PointerAction) MarshalJSON() ([]byte, error) {
	switch a.Type {
	case "pointerMove":
		return json.Marshal(map[string]any{"type": a.Type, "duration": a.DurationMs, "x": a.X, "y": a.Y, "origin": "viewport"})
	case "pointerDown", "pointerUp":
		return json.Marshal(map[string]any{"type": a.Type, "button": 0})
	case "pause":
		return json.Marshal(map[string]any{"type": a.Type, "duration": a.DurationMs})
	}
	return nil, fmt.Errorf("unknown pointer action type %q", a.Type)
}

func start(x, y float64) []PointerAction {
	return []PointerAction{{Type: "pointerMove", X: x, Y: y}, {Type: "pointerDown"}}
}

// Tap is a touch tap at (x, y) points.
func Tap(x, y float64) []PointerAction {
	return append(start(x, y), PointerAction{Type: "pause", DurationMs: 50}, PointerAction{Type: "pointerUp"})
}

// LongPress holds a touch at (x, y) points for ms milliseconds.
func LongPress(x, y float64, ms int) []PointerAction {
	return append(start(x, y), PointerAction{Type: "pause", DurationMs: ms}, PointerAction{Type: "pointerUp"})
}

// Swipe drags a touch from (x1, y1) to (x2, y2) points over ms milliseconds.
func Swipe(x1, y1, x2, y2 float64, ms int) []PointerAction {
	return append(start(x1, y1),
		PointerAction{Type: "pointerMove", X: x2, Y: y2, DurationMs: ms}, PointerAction{Type: "pointerUp"})
}

func finite(fs ...float64) bool {
	for _, f := range fs {
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return false
		}
	}
	return true
}

// PerformActions calls POST /session/{id}/actions with one touch pointer.
func (c *Client) PerformActions(ctx context.Context, actions []PointerAction) error {
	if _, err := c.session(); err != nil {
		return err
	}
	if len(actions) == 0 {
		return errcode.New(errcode.InvalidInput, "no pointer actions")
	}
	for _, a := range actions {
		switch a.Type {
		case "pointerMove", "pointerDown", "pointerUp", "pause":
		default:
			return errcode.New(errcode.InvalidInput, "unknown pointer action type")
		}
		if !finite(a.X, a.Y) || a.DurationMs < 0 || a.DurationMs > maxActionMs {
			return errcode.New(errcode.InvalidInput, "pointer action coordinates or duration out of range")
		}
	}
	body := map[string]any{"actions": []any{map[string]any{
		"type": "pointer", "id": "finger1",
		"parameters": map[string]string{"pointerType": "touch"},
		"actions":    actions,
	}}}
	_, err := c.call(ctx, request{method: http.MethodPost, route: "/actions", body: body, session: true, limit: smallResponseLimit})
	return err
}

var buttons = map[driver.Platform][]string{
	driver.IOS:  {"home", "volumeUp", "volumeDown"},
	driver.TVOS: {"up", "down", "left", "right", "select", "menu", "home", "playpause"},
}

// PressButton calls POST /session/{id}/wda/pressButton. Valid names depend on the platform (ios, tvos).
func (c *Client) PressButton(ctx context.Context, platform driver.Platform, name string) error {
	ok := false
	for _, b := range buttons[platform] {
		if b == name {
			ok = true
		}
	}
	if !ok {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("button %q is not valid on %q", clip(name, 32), platform))
	}
	if _, err := c.session(); err != nil {
		return err
	}
	if c.remote != nil {
		return c.Execute(ctx, "mobile: pressButton", map[string]any{"name": name}, nil)
	}
	_, err := c.call(ctx, request{method: http.MethodPost, route: "/wda/pressButton", body: map[string]string{"name": name}, session: true, limit: smallResponseLimit})
	return err
}

// Homescreen calls POST /wda/homescreen (a session-less WDA route; an open session is still required).
func (c *Client) Homescreen(ctx context.Context) error {
	if _, err := c.session(); err != nil {
		return err
	}
	if c.remote != nil {
		return c.Execute(ctx, "mobile: pressButton", map[string]any{"name": "home"}, nil)
	}
	_, err := c.call(ctx, request{method: http.MethodPost, route: "/wda/homescreen", body: struct{}{}, session: false, limit: smallResponseLimit})
	return err
}

// Keys calls POST /session/{id}/wda/keys with {"value": keys}: each element is typed into the focused element.
func (c *Client) Keys(ctx context.Context, keys []string) error {
	if _, err := c.session(); err != nil {
		return err
	}
	if len(keys) == 0 {
		return errcode.New(errcode.InvalidInput, "no keys to send")
	}
	if c.remote != nil {
		return c.Execute(ctx, "mobile: keys", map[string]any{"keys": keys}, nil)
	}
	_, err := c.call(ctx, request{method: http.MethodPost, route: "/wda/keys", body: map[string][]string{"value": keys}, session: true, limit: smallResponseLimit})
	return err
}

// DismissKeyboard asks WDA to hide the keyboard with one of keyNames (never Return: it can submit a form):
// POST /session/{id}/wda/keyboard/dismiss with {"keyNames": [...]}.
func (c *Client) DismissKeyboard(ctx context.Context, keyNames []string) error {
	if _, err := c.session(); err != nil {
		return err
	}
	if len(keyNames) == 0 {
		return errcode.New(errcode.InvalidInput, "no keyboard keys to try")
	}
	if c.remote != nil {
		return c.Execute(ctx, "mobile: hideKeyboard", map[string]any{"keys": keyNames}, nil)
	}
	_, err := c.call(ctx, request{method: http.MethodPost, route: "/wda/keyboard/dismiss", body: map[string][]string{"keyNames": keyNames}, session: true, limit: smallResponseLimit})
	return err
}

// Screenshot calls GET /screenshot and returns the decoded PNG (no session needed).
func (c *Client) Screenshot(ctx context.Context) ([]byte, error) {
	r, err := c.call(ctx, request{method: http.MethodGet, route: "/screenshot", session: c.remote != nil, limit: bigResponseLimit})
	if err != nil {
		return nil, err
	}
	var s string
	if err := r.decode(&s, "value is not a string"); err != nil {
		return nil, err
	}
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, s)
	png, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, r.bad("value is not base64")
	}
	return png, nil
}

// WindowSize calls GET /session/{id}/window/size (points).
func (c *Client) WindowSize(ctx context.Context) (width, height float64, err error) {
	route := "/window/size"
	if c.remote != nil {
		route = "/window/rect"
	}
	r, err := c.call(ctx, request{method: http.MethodGet, route: route, session: true, limit: smallResponseLimit})
	if err != nil {
		return 0, 0, err
	}
	var s struct {
		Width  *float64 `json:"width"`
		Height *float64 `json:"height"`
	}
	if err := r.decode(&s, "value is not a size"); err != nil {
		return 0, 0, err
	}
	if s.Width == nil || s.Height == nil || !finite(*s.Width, *s.Height) {
		return 0, 0, r.bad("value is not a size")
	}
	return *s.Width, *s.Height, nil
}
