package webtv

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

// protocolJSON bounds every decoded CDP message, discovery list and method result (SPEC §17.1). Unknown
// members are allowed (CDP adds fields); duplicate and case-confusable members are not.
var protocolJSON = strictjson.Options{MaxBytes: defaultMaxMessage, MaxDepth: 32, AllowUnknownFields: true}

// Error is a CDP protocol error reply. It never carries request params.
type Error struct {
	Method  string
	Code    int
	Message string
}

func (e *Error) Error() string { return fmt.Sprintf("cdp %s: %d %s", e.Method, e.Code, e.Message) }

// IsMethodNotFound reports whether err is a CDP "method not found" (-32601) reply.
func IsMethodNotFound(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == -32601
}

type reply struct {
	result   json.RawMessage
	err      error // connection failure
	rejected bool  // protocol error reply
	code     int
	message  string
}

// callOutcome tells a mutating caller how far one call got.
type callOutcome struct {
	dispatched bool // the request may have reached the endpoint
	rejected   bool // the endpoint answered with a protocol error reply: the only reply that proves nothing ran
}

// Client is a CDP client over one WebSocket.
type Client struct {
	ws      *wsConn
	mu      sync.Mutex
	nextID  int64
	pending map[int64]chan reply
	done    chan struct{}
	err     error
	closed  bool
	leaving bool // a leave-page prompt is accepted: Fahis is reloading the page itself

	listeners    map[string]map[int]func(json.RawMessage)
	nextListener int
}

// Dial connects to a loopback CDP WebSocket URL and starts the reader goroutine.
func Dial(ctx context.Context, wsURL string) (*Client, error) {
	ws, err := dialWS(ctx, wsURL, defaultMaxMessage)
	if err != nil {
		return nil, err
	}
	c := &Client{ws: ws, pending: map[int64]chan reply{}, done: make(chan struct{})}
	go c.readLoop()
	return c, nil
}

type envelope struct {
	ID     *int64          `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

// answerDialog closes a JavaScript dialog. Only a client that enabled the Page domain gets the event, and the page is
// then blocked until the client answers. A dialog is dismissed, as headless browsers do; a leave-page prompt is
// accepted only while Fahis reloads the page itself (allowLeave). A dialog that closed before the answer is no
// failure; any other failure ends the connection with its cause, since the page stays blocked.
func (c *Client) answerDialog(accept bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := c.Call(ctx, "Page.handleJavaScriptDialog", map[string]any{"accept": accept}, nil)
	var perr *Error
	if err == nil || c.broken() || (errors.As(err, &perr) && strings.Contains(perr.Message, "No dialog is showing")) {
		return
	}
	c.fail(errcode.Wrap(errcode.DriverError, "the page's JavaScript dialog could not be answered", err))
}

// allowLeave sets whether a leave-page prompt is accepted (only during Fahis's own reload).
func (c *Client) allowLeave(on bool) {
	c.mu.Lock()
	c.leaving = on
	c.mu.Unlock()
}

// listen calls fn with the params of every event named method, in arrival order, until stop is called. fn runs on the
// reader goroutine: it must not block and must not wait for a reply (a reply is read by the same goroutine).
func (c *Client) listen(method string, fn func(json.RawMessage)) (stop func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.listeners == nil {
		c.listeners = map[string]map[int]func(json.RawMessage){}
	}
	if c.listeners[method] == nil {
		c.listeners[method] = map[int]func(json.RawMessage){}
	}
	c.nextListener++
	id := c.nextListener
	c.listeners[method][id] = fn
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.listeners[method], id)
	}
}

func (c *Client) readLoop() {
	var cause error
	for {
		msg, err := c.ws.readMessage()
		if err != nil {
			cause = err
			break
		}
		var env envelope
		if strictjson.Decode(msg, &env, protocolJSON) != nil {
			// Fail closed with a fixed cause: the endpoint's text never reaches an error.
			cause = errcode.New(errcode.DriverError, "CDP message is not strict JSON")
			break
		}
		if env.ID == nil { // events carry no id
			if env.Method == "Page.javascriptDialogOpening" {
				var dialog struct {
					Type string `json:"type"`
				}
				_ = strictjson.Decode(env.Params, &dialog, protocolJSON) // an unreadable dialog is dismissed like any other
				// Decided here, in event order: a prompt read after the reload ended is never accepted.
				c.mu.Lock()
				accept := dialog.Type == "beforeunload" && c.leaving
				c.mu.Unlock()
				go c.answerDialog(accept)
			}
			c.mu.Lock()
			fns := make([]func(json.RawMessage), 0, len(c.listeners[env.Method]))
			for _, fn := range c.listeners[env.Method] {
				fns = append(fns, fn)
			}
			c.mu.Unlock()
			for _, fn := range fns {
				fn(env.Params)
			}
			continue
		}
		c.mu.Lock()
		ch, ok := c.pending[*env.ID]
		delete(c.pending, *env.ID)
		c.mu.Unlock()
		if !ok {
			continue
		}
		r := reply{result: env.Result}
		if env.Error != nil {
			r.rejected, r.code, r.message = true, env.Error.Code, env.Error.Message
		}
		ch <- r
	}
	c.mu.Lock()
	if c.err == nil {
		if c.closed {
			c.err = errcode.New(errcode.DriverError, "CDP client closed")
		} else {
			c.err = errcode.Wrap(errcode.DriverError, "CDP connection failed", cause)
		}
	}
	err := c.err
	pending := c.pending
	c.pending = map[int64]chan reply{}
	c.mu.Unlock()
	for _, ch := range pending {
		ch <- reply{err: err}
	}
	close(c.done)
	_ = c.ws.close()
}

// Call sends one CDP command. result may be nil: the reply must then still carry a JSON object result.
func (c *Client) Call(ctx context.Context, method string, params, result any) error {
	_, err := c.do(ctx, method, params, result, false)
	return err
}

// CallSensitive is Call for params that may hold a secret. Every error it returns carries only the method
// and, for a protocol error, the numeric code: no server message, no decode cause.
func (c *Client) CallSensitive(ctx context.Context, method string, params, result any) error {
	_, err := c.sensitive(ctx, method, params, result)
	return err
}

func (c *Client) sensitive(ctx context.Context, method string, params, result any) (callOutcome, error) {
	return c.do(ctx, method, params, result, true)
}

func (c *Client) do(ctx context.Context, method string, params, result any, sensitive bool) (callOutcome, error) {
	var out callOutcome
	fixed := func(what string) error {
		return errcode.New(errcode.DriverError, "cdp "+method+": "+what)
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	body := map[string]any{"method": method}
	if params != nil {
		body["params"] = params
	}
	c.mu.Lock()
	if c.err != nil || c.closed {
		err := c.err
		c.mu.Unlock()
		if sensitive {
			return out, fixed("connection closed")
		}
		if err == nil {
			err = errcode.New(errcode.DriverError, "CDP client closed")
		}
		return out, err
	}
	c.nextID++
	id := c.nextID
	ch := make(chan reply, 1)
	c.pending[id] = ch
	c.mu.Unlock()
	body["id"] = id
	data, err := json.Marshal(body)
	if err != nil {
		c.drop(id)
		return out, errcode.New(errcode.InvalidInput, "cannot encode CDP params for "+method)
	}
	sent, err := c.ws.writeText(ctx, data)
	out.dispatched = sent
	if err != nil {
		c.drop(id)
		if cerr := ctx.Err(); cerr != nil {
			return out, cerr
		}
		if sensitive {
			return out, fixed("write failed")
		}
		return out, errcode.Wrap(errcode.DriverError, "CDP write failed", err)
	}
	select {
	case r := <-ch:
		if r.err != nil {
			if sensitive {
				return out, fixed("connection lost")
			}
			return out, r.err
		}
		if r.rejected {
			out.rejected = true
			if sensitive {
				return out, fixed(fmt.Sprintf("error %d", r.code))
			}
			return out, &Error{Method: method, Code: r.code, Message: r.message}
		}
		{
			// A caller that discards the result still needs a present JSON object as the acknowledgement.
			var err error
			if result == nil {
				if !bytes.HasPrefix(bytes.TrimSpace(r.result), []byte("{")) {
					err = errors.New("result is not an object")
				} else {
					var discard map[string]json.RawMessage
					err = strictjson.Decode(r.result, &discard, protocolJSON)
				}
			} else {
				err = strictjson.Decode(r.result, result, protocolJSON)
			}
			if err != nil {
				// A result that fails strict decoding is a connection failure, like a malformed envelope.
				c.fail(errcode.New(errcode.DriverError, "CDP result is not strict JSON"))
				if sensitive {
					return out, fixed("result malformed")
				}
				return out, errcode.Wrap(errcode.DriverError, "CDP result decode failed for "+method, err)
			}
		}
		return out, nil
	case <-ctx.Done():
		c.drop(id)
		return out, ctx.Err()
	}
}

// fail records cause as the connection failure and closes the socket; the reader goroutine then fails every
// pending call with it and later calls are rejected.
func (c *Client) fail(cause error) {
	c.mu.Lock()
	if c.err == nil {
		c.err = errcode.Wrap(errcode.DriverError, "CDP connection failed", cause)
	}
	c.mu.Unlock()
	_ = c.ws.close()
}

func (c *Client) drop(id int64) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

// broken reports whether the connection failed or was closed: no later call can succeed.
func (c *Client) broken() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err != nil || c.closed
}

// Close closes the connection and fails pending calls. Idempotent.
func (c *Client) Close() error {
	c.mu.Lock()
	c.closed = true
	c.mu.Unlock()
	err := c.ws.close()
	<-c.done
	return err
}

// Target is one entry of /json/list.
type Target struct {
	ID                   string `json:"id"`
	Type                 string `json:"type"`
	Title                string `json:"title"`
	URL                  string `json:"url"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

// PageWebSocketURL returns the WebSocket URL of the first page target whose URL has urlPrefix.
func PageWebSocketURL(ctx context.Context, httpBase, urlPrefix string) (string, error) {
	u, err := url.Parse(httpBase)
	if err != nil || u.Host == "" || (u.Scheme != "http") {
		return "", errcode.New(errcode.InvalidInput, "invalid debug base URL")
	}
	if !loopbackHost(u.Hostname()) {
		return "", errcode.New(errcode.PolicyDenied, "debug base host must be loopback")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	listURL := strings.TrimRight(httpBase, "/") + "/json/list"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, listURL, nil)
	if err != nil {
		return "", errcode.Wrap(errcode.InvalidInput, "invalid debug base URL", err)
	}
	client := &http.Client{
		Transport:     &http.Transport{Proxy: nil, DialContext: (&net.Dialer{}).DialContext},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", errcode.Wrap(errcode.DriverError, "debug target list failed", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", errcode.New(errcode.DriverError, fmt.Sprintf("debug target list status %d", resp.StatusCode))
	}
	const limit = 1 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return "", errcode.Wrap(errcode.DriverError, "debug target list read failed", err)
	}
	if len(body) > limit {
		return "", errcode.New(errcode.ResourceLimit, "debug target list exceeds 1 MiB")
	}
	var targets []Target
	if err := strictjson.Decode(body, &targets, protocolJSON); err != nil {
		return "", errcode.Wrap(errcode.DriverError, "debug target list is invalid", err)
	}
	for _, t := range targets {
		if t.Type != "page" || !strings.HasPrefix(t.URL, urlPrefix) {
			continue
		}
		wu, err := url.Parse(t.WebSocketDebuggerURL)
		if err != nil || wu.Scheme != "ws" || !loopbackHost(wu.Hostname()) {
			return "", errcode.New(errcode.PolicyDenied, "debug target WebSocket must be a loopback ws URL")
		}
		return t.WebSocketDebuggerURL, nil
	}
	return "", errcode.New(errcode.DriverError, "no debuggable page")
}
