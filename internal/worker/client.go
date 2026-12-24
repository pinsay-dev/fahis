package worker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

// maxResponseBytes bounds every JSON response body the client reads.
const maxResponseBytes = 8 << 20

// Client is a controller's connection to one named worker (SPEC §14).
type Client struct {
	base *url.URL
	http *http.Client
	Name string
}

// NewClient builds a client for worker name from its config entry. certFile and keyFile are required
// (INVALID_INPUT): workers accept only clients with a certificate. timeout bounds connecting, the TLS
// handshake and the wait for response headers; callers bound whole calls with their context.
func NewClient(name string, w config.Worker, timeout time.Duration) (*Client, error) {
	tlsCfg, err := ClientTLS(w.CAFile, w.CertFile, w.KeyFile)
	if err != nil {
		return nil, err
	}
	base, err := url.Parse(w.URL)
	if err != nil || base.Scheme != "https" || base.Host == "" {
		return nil, errcode.New(errcode.InvalidInput, "worker "+name+": url must be an https URL")
	}
	if base.User != nil || base.RawQuery != "" || base.Fragment != "" || (base.Path != "" && base.Path != "/") {
		return nil, errcode.New(errcode.InvalidInput, "worker "+name+": url must be https://host[:port] with no credentials, path, query or fragment")
	}
	tr := &http.Transport{
		TLSClientConfig:       tlsCfg,
		ForceAttemptHTTP2:     true,
		ResponseHeaderTimeout: timeout,
		TLSHandshakeTimeout:   timeout,
		DialContext:           (&net.Dialer{Timeout: timeout}).DialContext,
	}
	// A worker's answer is untrusted: a redirect is never followed (it then fails as a non-envelope body).
	hc := &http.Client{
		Transport:     tr,
		Timeout:       0,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return &Client{base: base, http: hc, Name: name}, nil
}

// CloseIdleConnections closes the client's idle connections to the worker.
func (c *Client) CloseIdleConnections() { c.http.CloseIdleConnections() }

func (c *Client) fail(reason string, cause error) *errcode.Error {
	return errcode.Wrap(errcode.WorkerError, "worker "+c.Name+": "+reason, cause)
}

func (c *Client) endpoint(path string) string {
	return strings.TrimRight(c.base.String(), "/") + path
}

func reasonOf(err error) string {
	var ne net.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return "timed out"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case strings.Contains(err.Error(), "tls:") || strings.Contains(err.Error(), "x509:"):
		return "TLS failed"
	}
	return "connection failed"
}

type response struct {
	status int
	ctype  string
	crash  bool // crashHeader
	body   []byte
}

// send performs one request. A failure is WORKER_ERROR; with mutating set, a failure after the request was
// written has outcome unknown (the worker may have acted), before it not_started.
func (c *Client) send(ctx context.Context, method, path string, body io.Reader, length int64, limit int64, mutating bool) (*response, error) {
	var written atomic.Bool
	trace := &httptrace.ClientTrace{WroteRequest: func(i httptrace.WroteRequestInfo) {
		if i.Err == nil {
			written.Store(true)
		}
	}}
	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), method, c.endpoint(path), body)
	if err != nil {
		return nil, c.fail("request could not be built", err)
	}
	if body != nil {
		req.ContentLength = length
		req.Header.Set("Content-Type", "application/json")
	}
	wrap := func(reason string, err error) error {
		e := c.fail(reason, err)
		if mutating && written.Load() {
			return e.WithOutcome(errcode.Unknown)
		}
		return e
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, wrap(reasonOf(err), err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, wrap("response could not be read ("+reasonOf(err)+")", err)
	}
	if int64(len(data)) > limit {
		return nil, wrap("response is too large", nil)
	}
	return &response{status: resp.StatusCode, ctype: resp.Header.Get("Content-Type"), crash: resp.Header.Get(crashHeader) != "", body: data}, nil
}

func (c *Client) envelope(r *response, mutating bool) (Envelope, error) {
	var env Envelope
	if err := strictjson.Decode(r.body, &env, strictjson.Options{MaxBytes: maxResponseBytes}); err != nil || (!env.OK && env.Error == nil) {
		e := c.fail("response is not a worker envelope", err)
		if mutating {
			return Envelope{}, e.WithOutcome(errcode.Unknown)
		}
		return Envelope{}, e
	}
	env.appCrashed = r.crash
	return env, nil
}

func envError(env Envelope) *errcode.Error {
	return &errcode.Error{
		Code:    errcode.Code(env.Error.Code),
		Message: env.Error.Message,
		Outcome: errcode.Outcome(env.Error.Outcome),
	}
}

func (c *Client) jsonBody(v any) (io.Reader, int64, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, 0, c.fail("request could not be encoded", err)
	}
	return bytes.NewReader(raw), int64(len(raw)), nil
}

// call sends a request and returns its envelope as is.
func (c *Client) call(ctx context.Context, method, path string, payload any, mutating bool) (Envelope, error) {
	var (
		body   io.Reader
		length int64
	)
	if payload != nil {
		var err error
		if body, length, err = c.jsonBody(payload); err != nil {
			return Envelope{}, err
		}
	}
	r, err := c.send(ctx, method, path, body, length, maxResponseBytes, mutating)
	if err != nil {
		return Envelope{}, err
	}
	return c.envelope(r, mutating)
}

// data is call for routes whose failure envelope is an error and whose success carries v.
func (c *Client) data(ctx context.Context, method, path string, v any) error {
	env, err := c.call(ctx, method, path, nil, false)
	if err != nil {
		return err
	}
	if !env.OK {
		return envError(env)
	}
	if err := strictjson.Decode(env.Data, v, strictjson.Options{MaxBytes: maxResponseBytes}); err != nil {
		return c.fail("response data is not valid", err)
	}
	return nil
}

// Info returns the worker's GET /v1/info data.
func (c *Client) Info(ctx context.Context) (Info, error) {
	var v Info
	err := c.data(ctx, http.MethodGet, "/v1/info", &v)
	return v, err
}

// Devices returns the worker's policy devices and their states.
func (c *Client) Devices(ctx context.Context) (Devices, error) {
	var v Devices
	err := c.data(ctx, http.MethodGet, "/v1/devices", &v)
	return v, err
}

// CreateSession starts a session. The envelope is returned as is; a transport error after the request was
// written has outcome unknown.
func (c *Client) CreateSession(ctx context.Context, req CreateRequest) (Envelope, error) {
	return c.call(ctx, http.MethodPost, "/v1/sessions", req, true)
}

// Command runs one command in a session. The envelope is returned as is; a transport error after the request
// was written has outcome unknown.
func (c *Client) Command(ctx context.Context, sessionID string, req CommandRequest) (Envelope, error) {
	return c.call(ctx, http.MethodPost, "/v1/sessions/"+url.PathEscape(sessionID)+"/commands", req, true)
}

// Heartbeat renews a session's lease.
func (c *Client) Heartbeat(ctx context.Context, sessionID string) (Heartbeat, error) {
	var v Heartbeat
	err := c.data(ctx, http.MethodPost, "/v1/sessions/"+url.PathEscape(sessionID)+"/heartbeat", &v)
	return v, err
}

// CloseSession ends a session. The envelope is returned as is.
func (c *Client) CloseSession(ctx context.Context, sessionID string) (Envelope, error) {
	return c.call(ctx, http.MethodDelete, "/v1/sessions/"+url.PathEscape(sessionID), nil, false)
}

// Artifact downloads one session artifact of at most max bytes and returns its bytes and media type.
func (c *Client) Artifact(ctx context.Context, sessionID, artifactID string, max int64) ([]byte, string, error) {
	path := "/v1/sessions/" + url.PathEscape(sessionID) + "/artifacts/" + url.PathEscape(artifactID)
	r, err := c.send(ctx, http.MethodGet, path, nil, 0, max, false)
	if err != nil {
		return nil, "", err
	}
	if r.status != http.StatusOK {
		env, err := c.envelope(r, false)
		if err != nil {
			return nil, "", err
		}
		if env.OK {
			return nil, "", c.fail("unexpected response", nil)
		}
		return nil, "", envError(env)
	}
	return r.body, r.ctype, nil
}

// Upload streams the file at path to the worker as PUT /v1/artifacts/<sha256 of the file>.
func (c *Client) Upload(ctx context.Context, path string) (Upload, error) {
	f, err := os.Open(path)
	if err != nil {
		return Upload{}, errcode.Wrap(errcode.InvalidInput, "file could not be read: "+path, err)
	}
	defer f.Close()
	h := sha256.New()
	size, err := io.Copy(h, f)
	if err != nil {
		return Upload{}, errcode.Wrap(errcode.InvalidInput, "file could not be read: "+path, err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return Upload{}, errcode.Wrap(errcode.InvalidInput, "file could not be read: "+path, err)
	}
	sum := hex.EncodeToString(h.Sum(nil))
	r, err := c.send(ctx, http.MethodPut, "/v1/artifacts/"+sum, io.NopCloser(f), size, maxResponseBytes, false)
	if err != nil {
		return Upload{}, err
	}
	env, err := c.envelope(r, false)
	if err != nil {
		return Upload{}, err
	}
	if !env.OK {
		return Upload{}, envError(env)
	}
	var v Upload
	if err := strictjson.Decode(env.Data, &v, strictjson.Options{MaxBytes: maxResponseBytes}); err != nil {
		return Upload{}, c.fail("response data is not valid", err)
	}
	return v, nil
}
