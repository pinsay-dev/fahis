package android

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

const (
	uia2MaxResponseBytes int64 = 16 << 20 // 16 MiB
	uia2MaxSourceBytes   int64 = 8 << 20  // 8 MiB
	w3cElementKey              = "element-6066-11e4-a52e-4f735466cecf"
	legacyElementKey           = "ELEMENT"
)

// UIA2 is a typed HTTP client for the native appium-uiautomator2-server (v10.6.6).
//
// Every call goes through one package-built http.Client that never follows redirects (any 3xx is DRIVER_ERROR)
// and only to BaseURL on http://127.0.0.1:<port>. Transport may be injected (tests); both rules still apply.
// Responses are decoded strictly (SPEC §17.1): duplicate or case-confusable members are rejected and the
// {"value": ...} envelope is required. A mutation reports not_started only when the request provably never left
// (failure before any request byte was written); any failure after that is UNCERTAIN_OUTCOME / unknown.
type UIA2 struct {
	BaseURL   string            // http://127.0.0.1:<forwarded port>/wd/hub
	Transport http.RoundTripper // nil -> a dedicated transport without proxies; timeouts come from the context
	SessionID string
	// DeviceGone, when set, is asked after a plain transport failure: a non-nil result replaces the transport error.
	DeviceGone func(ctx context.Context, cause error) error
	// Remote, when set, lets BaseURL be a remote Appium hub (https://, or http:// to loopback) and sends its
	// Authorization header with every request. nil = the local UIA2 server on http://127.0.0.1 (the default).
	Remote *RemoteHub
	// SessionCapabilities is value.capabilities of the last CreateSession response (raw JSON); nil before.
	SessionCapabilities json.RawMessage

	once sync.Once
	hc   *http.Client
}

// RemoteHub configures a remote Appium hub. Authorization is a full header value ("Basic …"); it is a secret and
// never appears in errors.
type RemoteHub struct{ Authorization string }

// Rect is an element bounding rectangle returned by UIA2.
type Rect struct{ X, Y, Width, Height int }

type uia2Envelope struct {
	SessionID *string         `json:"sessionId"`
	Value     json.RawMessage `json:"value"`
}

type uia2ErrorValue struct {
	Error      string          `json:"error"`
	Message    string          `json:"message"`
	Stacktrace string          `json:"stacktrace"`
	Data       json.RawMessage `json:"data"`
}

// sendState records whether any byte of a request may have reached the server.
type sendState struct{ sent atomic.Bool }

type sendStateKey struct{}

// markingTransport wraps an injected transport. Its internals are opaque, so entering RoundTrip counts as sent.
type markingTransport struct{ rt http.RoundTripper }

func (m markingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if st, ok := r.Context().Value(sendStateKey{}).(*sendState); ok {
		st.sent.Store(true)
	}
	return m.rt.RoundTrip(r)
}

func (c *UIA2) client() *http.Client {
	c.once.Do(func() {
		var rt http.RoundTripper
		if c.Transport != nil {
			rt = markingTransport{rt: c.Transport}
		} else if c.Remote != nil {
			rt = &http.Transport{
				Proxy:               http.ProxyFromEnvironment,
				DialContext:         (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
				TLSHandshakeTimeout: 10 * time.Second,
				MaxIdleConnsPerHost: 2,
				IdleConnTimeout:     90 * time.Second,
			}
		} else {
			rt = &http.Transport{
				Proxy:               nil, // loopback only; never route through a proxy
				DialContext:         (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
				MaxIdleConnsPerHost: 2,
				IdleConnTimeout:     30 * time.Second,
			}
		}
		c.hc = &http.Client{
			Transport: rt,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	})
	return c.hc
}

// checkBaseURL accepts only http://127.0.0.1:<port>[/path] with no user info, query or fragment. In remote mode
// it accepts https with any host, or http to a loopback host, with the same restrictions.
func (c *UIA2) checkBaseURL() error {
	raw := c.BaseURL
	if c.Remote != nil {
		u, err := url.Parse(raw)
		msg := "remote hub URL must be https:// (http only for loopback) without credentials"
		if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || u.Hostname() == "" {
			return errcode.New(errcode.InvalidInput, msg)
		}
		switch u.Scheme {
		case "https":
		case "http":
			if h := u.Hostname(); h != "127.0.0.1" && h != "localhost" && h != "::1" {
				return errcode.New(errcode.InvalidInput, msg)
			}
		default:
			return errcode.New(errcode.InvalidInput, msg)
		}
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return errcode.Wrap(errcode.InvalidInput, "invalid UIA2 base URL", err)
	}
	if u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("UIA2 base URL %q must be http://127.0.0.1:<port>/...", raw))
	}
	if u.Hostname() != "127.0.0.1" {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("UIA2 endpoint host %q is not 127.0.0.1", u.Hostname()))
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port <= 0 || port > 65535 || u.Host != "127.0.0.1:"+strconv.Itoa(port) {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("UIA2 endpoint %q must be 127.0.0.1:<port>", u.Host))
	}
	return nil
}

func (c *UIA2) requireSession() (string, error) {
	if c.SessionID == "" {
		return "", errcode.New(errcode.SessionNotFound, "UIA2 session id is empty")
	}
	return url.PathEscape(c.SessionID), nil
}

func (c *UIA2) do(ctx context.Context, method, path string, reqBody any, mutating bool, maxBytes int64) (uia2Envelope, error) {
	if err := c.checkBaseURL(); err != nil {
		return uia2Envelope{}, err
	}
	var bodyReader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return uia2Envelope{}, errcode.Wrap(errcode.InvalidInput, "marshal UIA2 request body", err)
		}
		bodyReader = bytes.NewReader(raw)
	}

	st := &sendState{}
	ctx = context.WithValue(ctx, sendStateKey{}, st)
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		WroteHeaderField: func(string, []string) { st.sent.Store(true) },
		WroteHeaders:     func() { st.sent.Store(true) },
	})
	fullURL := strings.TrimRight(c.BaseURL, "/") + path
	req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
	if err != nil {
		return uia2Envelope{}, errcode.Wrap(errcode.DriverError, "build UIA2 request", err)
	}
	req.Header.Set("Accept", "application/json")
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	if c.Remote != nil {
		req.Header.Set("Authorization", c.Remote.Authorization)
	}
	if req.URL.Host != mustHost(c.BaseURL) {
		return uia2Envelope{}, errcode.New(errcode.InvalidInput, "UIA2 request left the configured endpoint")
	}

	// afterSend classifies a failure once the request may have reached the server.
	afterSend := func(code errcode.Code, msg string, cause error) error {
		if mutating {
			return errcode.Wrap(errcode.UncertainOutcome, "UIA2 mutating request: "+msg, cause).WithOutcome(errcode.Unknown)
		}
		if cause == nil {
			return errcode.New(code, msg)
		}
		return errcode.Wrap(code, msg, cause)
	}

	resp, err := c.client().Do(req)
	if err != nil {
		return uia2Envelope{}, c.transportError(ctx, err, mutating, st.sent.Load())
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		e := errcode.New(errcode.DriverError, fmt.Sprintf("UIA2 HTTP %d redirect refused", resp.StatusCode))
		if mutating {
			return uia2Envelope{}, e.WithOutcome(errcode.Unknown)
		}
		return uia2Envelope{}, e
	}

	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		if !mutating {
			return uia2Envelope{}, c.transportError(ctx, err, false, true)
		}
		return uia2Envelope{}, afterSend(errcode.DriverError, "read response body", err)
	}
	if int64(len(rawResp)) > maxBytes {
		return uia2Envelope{}, afterSend(errcode.DriverError, fmt.Sprintf("UIA2 response exceeds %d bytes", maxBytes), nil)
	}

	remote := c.Remote != nil
	env, jsonErr := decodeUIA2Envelope(rawResp, maxBytes, remote)
	if remote && (resp.StatusCode < 200 || resp.StatusCode >= 300) {
		if resp.StatusCode == http.StatusUnauthorized {
			e := errcode.New(errcode.PrerequisiteMissing, "TestingBot rejected the credentials (HTTP 401)")
			if mutating {
				e = e.WithOutcome(errcode.NotStarted) // a 401 means the command never ran
			}
			return uia2Envelope{}, e
		}
		hasW3C := false
		if jsonErr == nil {
			if _, isErr, err := uia2ErrorFromValue(env.Value, maxBytes, true); err == nil && isErr {
				hasW3C = true
			}
		}
		if !hasW3C {
			msg := fmt.Sprintf("testingbot hub HTTP %d: %s", resp.StatusCode, hubMessage(rawResp))
			switch resp.StatusCode {
			case http.StatusNotFound:
				return uia2Envelope{}, errcode.Wrap(errcode.SessionNotFound, msg, driver.ErrDeviceGone)
			case http.StatusForbidden:
				return uia2Envelope{}, errcode.New(errcode.PrerequisiteMissing, msg)
			default:
				return uia2Envelope{}, afterSend(errcode.DriverError, msg, nil)
			}
		}
	}
	if jsonErr == nil {
		if ev, isErr, err := uia2ErrorFromValue(env.Value, maxBytes, remote); err != nil {
			jsonErr = err
		} else if isErr {
			werr := mapUIA2Error(ev.Error, ev.Message)
			if mutating {
				// The server received the mutation and answered it with a refusal: a known failure (T101 R1).
				return uia2Envelope{}, werr.WithOutcome(errcode.Failed)
			}
			return uia2Envelope{}, werr
		}
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := fmt.Sprintf("UIA2 HTTP %d", resp.StatusCode)
		if len(rawResp) > 0 && jsonErr != nil {
			msg = fmt.Sprintf("%s: non-JSON response", msg)
		}
		return uia2Envelope{}, afterSend(errcode.DriverError, msg, nil)
	}
	if jsonErr != nil {
		return uia2Envelope{}, afterSend(errcode.DriverError, "invalid JSON in UIA2 response", jsonErr)
	}
	return env, nil
}

func mustHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Host
}

// decodeUIA2Envelope strictly decodes {"sessionId"?, "value"} and requires the value member.
func decodeUIA2Envelope(raw []byte, maxBytes int64, allowUnknown bool) (uia2Envelope, error) {
	var env uia2Envelope
	if err := strictjson.Decode(raw, &env, strictjson.Options{MaxBytes: maxBytes, AllowUnknownFields: allowUnknown}); err != nil {
		return uia2Envelope{}, err
	}
	if len(env.Value) == 0 {
		return uia2Envelope{}, errors.New(`UIA2 response has no "value" member`)
	}
	return env, nil
}

// uia2ErrorFromValue reports whether value is a W3C error object. Members that differ from "error" only by case
// make the response invalid, so a case variant can never hide or forge an error.
func uia2ErrorFromValue(value json.RawMessage, maxBytes int64, allowUnknown bool) (uia2ErrorValue, bool, error) {
	trimmed := bytes.TrimSpace(value)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return uia2ErrorValue{}, false, nil
	}
	var members map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &members); err != nil {
		return uia2ErrorValue{}, false, err
	}
	hasError := false
	for k := range members {
		if k == "error" {
			hasError = true
		} else if strings.EqualFold(k, "error") {
			return uia2ErrorValue{}, false, fmt.Errorf("member %q differs from \"error\" only by case", k)
		}
	}
	if !hasError {
		return uia2ErrorValue{}, false, nil
	}
	var ev uia2ErrorValue
	if err := strictjson.Decode(trimmed, &ev, strictjson.Options{MaxBytes: maxBytes, AllowUnknownFields: allowUnknown}); err != nil {
		return uia2ErrorValue{}, false, err
	}
	if ev.Error == "" {
		return uia2ErrorValue{}, false, errors.New("UIA2 error object has an empty error")
	}
	return ev, true, nil
}

// hubMessage returns the first line of the top-level "message" member of a hub error body (at most 200 bytes,
// control characters as spaces), or "non-JSON response".
func hubMessage(raw []byte) string {
	var body struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || body.Message == "" {
		return "non-JSON response"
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
	if len(m) > 200 {
		m = strings.ToValidUTF8(m[:200], "")
	}
	return m
}

// decodeValue strictly decodes an envelope value into v.
func decodeValue(value json.RawMessage, v any, what string) error {
	if err := strictjson.Decode(value, v, strictjson.Options{MaxBytes: uia2MaxResponseBytes}); err != nil {
		return errcode.Wrap(errcode.DriverError, "decode "+what+" response", err)
	}
	return nil
}

// transportError classifies a Do error and, for a plain transport failure, lets DeviceGone name a device that left.
func (c *UIA2) transportError(ctx context.Context, err error, mutating, sent bool) error {
	out := classifyTransportError(ctx, err, mutating, sent)
	if c.DeviceGone == nil || (mutating && sent) || isTimeoutError(ctx, err) {
		return out
	}
	if gone := c.DeviceGone(ctx, err); gone != nil {
		return gone
	}
	return out
}

// classifyTransportError maps a Do error. For mutations, not_started only when nothing was written.
func classifyTransportError(ctx context.Context, err error, mutating, sent bool) error {
	timeout := isTimeoutError(ctx, err)
	if mutating && sent {
		return errcode.Wrap(errcode.UncertainOutcome, "UIA2 mutating request failed after it was sent", err).WithOutcome(errcode.Unknown)
	}
	if timeout {
		return errcode.Wrap(errcode.ActionTimeout, "UIA2 request timed out", err).WithOutcome(errcode.NotStarted)
	}
	return errcode.Wrap(errcode.DriverError, "UIA2 transport error", err)
}

func isTimeoutError(ctx context.Context, err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func mapUIA2Error(wdErr, msg string) *errcode.Error {
	if msg == "" {
		msg = wdErr
	}
	switch wdErr {
	case "no such element":
		return errcode.New(errcode.ElementNotFound, msg)
	case "stale element reference":
		return errcode.New(errcode.StaleReference, msg)
	case "invalid argument":
		return errcode.New(errcode.InvalidInput, msg)
	default:
		return errcode.New(errcode.DriverError, fmt.Sprintf("%s: %s", wdErr, msg))
	}
}

// Status checks UIA2 server readiness (GET /status).
func (c *UIA2) Status(ctx context.Context) error {
	_, err := c.do(ctx, http.MethodGet, "/status", nil, false, uia2MaxResponseBytes)
	return err
}

// CreateSession opens a UIA2 session (POST /session) and stores SessionID.
func (c *UIA2) CreateSession(ctx context.Context, caps map[string]any) error {
	if caps == nil {
		caps = map[string]any{}
	}
	body := map[string]any{
		"capabilities": map[string]any{
			"firstMatch":  []map[string]any{caps},
			"alwaysMatch": map[string]any{},
		},
	}
	env, err := c.do(ctx, http.MethodPost, "/session", body, false, uia2MaxResponseBytes)
	if err != nil {
		return err
	}
	var val struct {
		SessionID    string          `json:"sessionId"`
		Capabilities json.RawMessage `json:"capabilities"`
	}
	if err := decodeValue(env.Value, &val, "create session"); err != nil {
		return err
	}
	sid := val.SessionID
	if sid == "" && env.SessionID != nil {
		sid = *env.SessionID
	}
	if sid == "" {
		return errcode.New(errcode.DriverError, "create session response missing sessionId")
	}
	c.SessionID = sid
	c.SessionCapabilities = val.Capabilities
	return nil
}

// DeleteSession closes the active UIA2 session (DELETE /session/{sid}).
func (c *UIA2) DeleteSession(ctx context.Context) error {
	sid, err := c.requireSession()
	if err != nil {
		return err
	}
	_, err = c.do(ctx, http.MethodDelete, "/session/"+sid, nil, false, uia2MaxResponseBytes)
	if err != nil {
		return err
	}
	c.SessionID = ""
	return nil
}

// Source fetches the XML view hierarchy (GET /session/{sid}/source).
// Response body is bounded to 8 MiB + 1 and checked.
func (c *UIA2) Source(ctx context.Context) (io.ReadCloser, error) {
	sid, err := c.requireSession()
	if err != nil {
		return nil, err
	}
	env, err := c.do(ctx, http.MethodGet, "/session/"+sid+"/source", nil, false, uia2MaxSourceBytes)
	if err != nil {
		return nil, err
	}
	var xmlStr string
	if err := strictjson.Decode(env.Value, &xmlStr, strictjson.Options{MaxBytes: uia2MaxSourceBytes}); err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "decode source response", err)
	}
	return io.NopCloser(strings.NewReader(xmlStr)), nil
}

// UIA2DefaultIdleTimeoutMs is the UIA2 server's default waitForIdleTimeout setting.
const UIA2DefaultIdleTimeoutMs = 10000

// SetWaitForIdleTimeout sets the session's waitForIdleTimeout (POST /session/{sid}/appium/settings): how long a
// tree read waits for the UI to go idle; 0 reads at once.
func (c *UIA2) SetWaitForIdleTimeout(ctx context.Context, ms int) error {
	sid, err := c.requireSession()
	if err != nil {
		return err
	}
	_, err = c.do(ctx, http.MethodPost, "/session/"+sid+"/appium/settings",
		map[string]any{"settings": map[string]any{"waitForIdleTimeout": ms}}, false, uia2MaxResponseBytes)
	return err
}

// FindElements locates matching elements (POST /session/{sid}/elements).
func (c *UIA2) FindElements(ctx context.Context, using, value string) ([]string, error) {
	sid, err := c.requireSession()
	if err != nil {
		return nil, err
	}
	body := map[string]any{
		"strategy": using,
		"selector": value,
		"context":  "",
	}
	if c.Remote != nil {
		body = map[string]any{"using": using, "value": value} // the hub takes the W3C form
	}
	env, err := c.do(ctx, http.MethodPost, "/session/"+sid+"/elements", body, false, uia2MaxResponseBytes)
	if err != nil {
		return nil, err
	}
	var items []map[string]string
	if err := decodeValue(env.Value, &items, "find elements"); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		id := item[w3cElementKey]
		if id == "" {
			id = item[legacyElementKey]
		}
		if id == "" {
			return nil, errcode.New(errcode.DriverError, "element entry missing id")
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// refreshSelector matches no element. A find with it makes the UIA2 server refresh its accessibility cache (B2: a UiSelector handle
// otherwise answers text and attribute reads from that cache, and an app that changes only a field's text never invalidates it).
const refreshSelector = `new UiSelector().resourceId("dev.pinsay.fahis:id/refresh-accessibility-cache")`

// RefreshCache asks the UIA2 server to refresh its accessibility cache with a find that matches nothing. It changes nothing on the device.
func (c *UIA2) RefreshCache(ctx context.Context) error {
	_, err := c.FindElements(ctx, "-android uiautomator", refreshSelector)
	return err
}

// Click taps an element (POST /session/{sid}/element/{id}/click).
func (c *UIA2) Click(ctx context.Context, id string) error {
	sid, err := c.requireSession()
	if err != nil {
		return err
	}
	path := fmt.Sprintf("/session/%s/element/%s/click", sid, url.PathEscape(id))
	_, err = c.do(ctx, http.MethodPost, path, map[string]any{}, true, uia2MaxResponseBytes)
	return err
}

// Clear clears an element's text (POST /session/{sid}/element/{id}/clear).
func (c *UIA2) Clear(ctx context.Context, id string) error {
	sid, err := c.requireSession()
	if err != nil {
		return err
	}
	path := fmt.Sprintf("/session/%s/element/%s/clear", sid, url.PathEscape(id))
	_, err = c.do(ctx, http.MethodPost, path, map[string]any{}, true, uia2MaxResponseBytes)
	return err
}

// SetText enters text into an element (POST /session/{sid}/element/{id}/value). On a hub a replace goes through "mobile: replaceElementValue":
// Appium's value command has no "replace", so the server appends to what the field holds, or not, depending on how fresh its read is. A
// driver that does not know the script did nothing with it, so the value command is sent then.
func (c *UIA2) SetText(ctx context.Context, id, text string, replace bool) error {
	sid, err := c.requireSession()
	if err != nil {
		return err
	}
	if c.Remote != nil && replace {
		err := c.Execute(ctx, "mobile: replaceElementValue", map[string]any{"elementId": id, "text": text}, nil, true)
		if err == nil || !unknownScript(err) {
			return err
		}
	}
	path := fmt.Sprintf("/session/%s/element/%s/value", sid, url.PathEscape(id))
	body := map[string]any{
		"text":    text,
		"replace": replace,
	}
	_, err = c.do(ctx, http.MethodPost, path, body, true, uia2MaxResponseBytes)
	return err
}

// unknownScript reports whether err is the driver's answer that it does not know a "mobile:" script: nothing ran.
func unknownScript(err error) bool {
	e, ok := errcode.As(err)
	return ok && e.Code == errcode.DriverError && (strings.HasPrefix(e.Message, "unknown method: ") || strings.HasPrefix(e.Message, "unknown command: "))
}

// Text reads an element's text (GET /session/{sid}/element/{id}/text).
func (c *UIA2) Text(ctx context.Context, id string) (string, error) {
	sid, err := c.requireSession()
	if err != nil {
		return "", err
	}
	path := fmt.Sprintf("/session/%s/element/%s/text", sid, url.PathEscape(id))
	env, err := c.do(ctx, http.MethodGet, path, nil, false, uia2MaxResponseBytes)
	if err != nil {
		return "", err
	}
	var text string
	if err := decodeValue(env.Value, &text, "element text"); err != nil {
		return "", err
	}
	return text, nil
}

// Execute runs an Appium "mobile:" script (POST /session/{sid}/execute/sync {"script":script,"args":[arg]}) and
// decodes value into out (out may be nil). mutating marks the call for outcome classification.
func (c *UIA2) Execute(ctx context.Context, script string, arg any, out any, mutating bool) error {
	sid, err := c.requireSession()
	if err != nil {
		return err
	}
	if arg == nil {
		arg = map[string]any{}
	}
	env, err := c.do(ctx, http.MethodPost, "/session/"+sid+"/execute/sync",
		map[string]any{"script": script, "args": []any{arg}}, mutating, uia2MaxResponseBytes)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if err := strictjson.Decode(env.Value, out, strictjson.Options{AllowUnknownFields: true, MaxBytes: uia2MaxResponseBytes}); err != nil {
		return errcode.Wrap(errcode.DriverError, "decode execute response", err)
	}
	return nil
}

// Logcat returns the lines the hub has collected from the device's log since the last call (POST /session/{sid}/se/log),
// oldest first. A busy device's hub keeps only the newest ones.
func (c *UIA2) Logcat(ctx context.Context) ([]string, error) {
	sid, err := c.requireSession()
	if err != nil {
		return nil, err
	}
	env, err := c.do(ctx, http.MethodPost, "/session/"+sid+"/se/log", map[string]any{"type": "logcat"}, false, uia2MaxResponseBytes)
	if err != nil {
		return nil, err
	}
	var entries []struct {
		Message string `json:"message"`
	}
	if err := strictjson.Decode(env.Value, &entries, strictjson.Options{AllowUnknownFields: true, MaxBytes: uia2MaxResponseBytes}); err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "decode device log response", err)
	}
	lines := make([]string, len(entries))
	for i, e := range entries {
		lines[i] = e.Message
	}
	return lines, nil
}

// CurrentPackage returns GET /session/{sid}/appium/device/current_package.
func (c *UIA2) CurrentPackage(ctx context.Context) (string, error) {
	return c.deviceString(ctx, "current_package")
}

// CurrentActivity returns GET /session/{sid}/appium/device/current_activity.
func (c *UIA2) CurrentActivity(ctx context.Context) (string, error) {
	return c.deviceString(ctx, "current_activity")
}

func (c *UIA2) deviceString(ctx context.Context, what string) (string, error) {
	sid, err := c.requireSession()
	if err != nil {
		return "", err
	}
	env, err := c.do(ctx, http.MethodGet, "/session/"+sid+"/appium/device/"+what, nil, false, uia2MaxResponseBytes)
	if err != nil {
		return "", err
	}
	var s string
	if err := decodeValue(env.Value, &s, what); err != nil {
		return "", err
	}
	return s, nil
}

// Rect reads an element's bounding rectangle (GET /session/{sid}/element/{id}/rect).
func (c *UIA2) Rect(ctx context.Context, id string) (Rect, error) {
	sid, err := c.requireSession()
	if err != nil {
		return Rect{}, err
	}
	path := fmt.Sprintf("/session/%s/element/%s/rect", sid, url.PathEscape(id))
	env, err := c.do(ctx, http.MethodGet, path, nil, false, uia2MaxResponseBytes)
	if err != nil {
		return Rect{}, err
	}
	var r struct {
		X      int `json:"x"`
		Y      int `json:"y"`
		Width  int `json:"width"`
		Height int `json:"height"`
	}
	if err := decodeValue(env.Value, &r, "element rect"); err != nil {
		return Rect{}, err
	}
	return Rect{X: r.X, Y: r.Y, Width: r.Width, Height: r.Height}, nil
}

// Attribute reads a named element attribute (GET /session/{sid}/element/{id}/attribute/{name}).
func (c *UIA2) Attribute(ctx context.Context, id, name string) (string, error) {
	sid, err := c.requireSession()
	if err != nil {
		return "", err
	}
	path := fmt.Sprintf("/session/%s/element/%s/attribute/%s", sid, url.PathEscape(id), url.PathEscape(name))
	env, err := c.do(ctx, http.MethodGet, path, nil, false, uia2MaxResponseBytes)
	if err != nil {
		return "", err
	}
	var val *string
	if err := decodeValue(env.Value, &val, "element attribute"); err != nil {
		return "", err
	}
	if val == nil {
		return "", nil
	}
	return *val, nil
}

// Actions executes W3C actions (POST /session/{sid}/actions).
func (c *UIA2) Actions(ctx context.Context, actions []map[string]any) error {
	sid, err := c.requireSession()
	if err != nil {
		return err
	}
	path := fmt.Sprintf("/session/%s/actions", sid)
	body := map[string]any{
		"actions": actions,
	}
	_, err = c.do(ctx, http.MethodPost, path, body, true, uia2MaxResponseBytes)
	return err
}

// PressKeyCode sends an Android keycode (POST /session/{sid}/appium/device/press_keycode).
func (c *UIA2) PressKeyCode(ctx context.Context, code int) error {
	sid, err := c.requireSession()
	if err != nil {
		return err
	}
	path := fmt.Sprintf("/session/%s/appium/device/press_keycode", sid)
	body := map[string]any{
		"keycode": code,
	}
	_, err = c.do(ctx, http.MethodPost, path, body, true, uia2MaxResponseBytes)
	return err
}

// PressKeyCodeMeta sends an Android keycode with a meta state (for example META_CTRL_ON) in the same press.
func (c *UIA2) PressKeyCodeMeta(ctx context.Context, code, metaState int) error {
	sid, err := c.requireSession()
	if err != nil {
		return err
	}
	path := fmt.Sprintf("/session/%s/appium/device/press_keycode", sid)
	body := map[string]any{
		"keycode":   code,
		"metastate": metaState,
	}
	_, err = c.do(ctx, http.MethodPost, path, body, true, uia2MaxResponseBytes)
	return err
}

// Screenshot captures a PNG screenshot (GET /session/{sid}/screenshot).
func (c *UIA2) Screenshot(ctx context.Context) ([]byte, error) {
	sid, err := c.requireSession()
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/session/%s/screenshot", sid)
	env, err := c.do(ctx, http.MethodGet, path, nil, false, uia2MaxResponseBytes)
	if err != nil {
		return nil, err
	}
	var b64 string
	if err := decodeValue(env.Value, &b64, "screenshot"); err != nil {
		return nil, err
	}
	pngBytes, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "decode screenshot base64", err)
	}
	return pngBytes, nil
}

// DeviceInfo reads device metadata (GET /session/{sid}/appium/device/info).
func (c *UIA2) DeviceInfo(ctx context.Context) (map[string]any, error) {
	sid, err := c.requireSession()
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/session/%s/appium/device/info", sid)
	env, err := c.do(ctx, http.MethodGet, path, nil, false, uia2MaxResponseBytes)
	if err != nil {
		return nil, err
	}
	var info map[string]any
	if err := decodeValue(env.Value, &info, "device info"); err != nil {
		return nil, err
	}
	return info, nil
}

// WindowSize reads the current window dimensions (GET /session/{sid}/window/current/size).
func (c *UIA2) WindowSize(ctx context.Context) (width, height int, err error) {
	sid, err := c.requireSession()
	if err != nil {
		return 0, 0, err
	}
	path := fmt.Sprintf("/session/%s/window/current/size", sid)
	env, err := c.do(ctx, http.MethodGet, path, nil, false, uia2MaxResponseBytes)
	if err != nil {
		return 0, 0, err
	}
	var sz struct {
		Width  int `json:"width"`
		Height int `json:"height"`
	}
	if err := decodeValue(env.Value, &sz, "window size"); err != nil {
		return 0, 0, err
	}
	return sz.Width, sz.Height, nil
}
