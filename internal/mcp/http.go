package mcp

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	gomcp "github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

const (
	// DefaultListen is the default Streamable HTTP listen address.
	DefaultListen = "127.0.0.1:7331"
	endpointPath  = "/mcp"
	minTokenBytes = 32
	maxHTTPBody   = maxRequestBytes
)

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

// HTTPNeedsTLS reports whether listen is reachable beyond the loopback interface.
func HTTPNeedsTLS(listen string) bool {
	host, _, err := net.SplitHostPort(listen)
	return err != nil || !isLoopbackHost(host)
}

func readToken(path string) ([]byte, error) {
	if path == "" {
		return nil, errcode.New(errcode.InvalidInput, "--token-file is required for the http transport")
	}
	fi, err := os.Stat(path)
	if err != nil {
		return nil, errcode.New(errcode.InvalidInput, "token file cannot be read")
	}
	if !fi.Mode().IsRegular() {
		return nil, errcode.New(errcode.InvalidInput, "token file is not a regular file")
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm()&0o077 != 0 {
		return nil, errcode.New(errcode.InvalidInput, "token file must be mode 0600 or stricter")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, errcode.New(errcode.InvalidInput, "token file cannot be read")
	}
	tok := []byte(strings.TrimSpace(string(b)))
	if len(tok) < minTokenBytes {
		return nil, errcode.New(errcode.InvalidInput, "token must be at least 32 bytes")
	}
	return tok, nil
}

// HTTPHandler returns the Streamable HTTP handler: the endpoint /mcp only, a bearer token on every request,
// Host and Origin validation, and no SSE endpoint. It refuses (INVALID_INPUT) a non-loopback listen address
// without TLS, a TLS certificate without its key, and a missing, weak or group/world-readable token file.
func (s *Server) HTTPHandler() (http.Handler, error) {
	h := s.cfg.HTTP
	if h.Listen == "" {
		h.Listen = DefaultListen
	}
	host, port, err := net.SplitHostPort(h.Listen)
	if err != nil || port == "" {
		return nil, errcode.New(errcode.InvalidInput, "--listen must be host:port")
	}
	if (h.TLSCert == "") != (h.TLSKey == "") {
		return nil, errcode.New(errcode.InvalidInput, "--tls-cert and --tls-key go together")
	}
	if HTTPNeedsTLS(h.Listen) && h.TLSCert == "" {
		return nil, errcode.New(errcode.InvalidInput, "a non-loopback --listen address requires --tls-cert and --tls-key")
	}
	token, err := readToken(h.TokenFile)
	if err != nil {
		return nil, err
	}
	tokenSum := sha256.Sum256(token)
	identity := "bearer:" + hex.EncodeToString(tokenSum[:])[:16]

	hosts := map[string]bool{
		strings.ToLower(h.Listen):          true,
		"localhost:" + port:                true,
		"127.0.0.1:" + port:                true,
		"[::1]:" + port:                    true,
		strings.ToLower(host + ":" + port): true,
	}
	origins := map[string]bool{}
	for _, o := range h.AllowedOrigins {
		origins[o] = true
	}

	inner := server.NewStreamableHTTPServer(s.mcp,
		server.WithEndpointPath(endpointPath),
		server.WithDisableStreaming(true),           // no GET event stream: no SSE endpoint
		server.WithDisableLocalhostProtection(true), // Host is validated below
		server.WithMaxRequestBodyBytes(maxHTTPBody),
	)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !boundBody(w, r) {
			return
		}
		if r.URL.Path != endpointPath {
			http.NotFound(w, r)
			return
		}
		if !hosts[strings.ToLower(r.Host)] {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if o := r.Header.Values("Origin"); len(o) > 0 && !originAllowed(o, origins) {
			http.Error(w, "forbidden origin", http.StatusForbidden)
			return
		}
		if !bearerOK(r.Header.Get("Authorization"), tokenSum) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="fahis"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if v := r.Header.Get("MCP-Protocol-Version"); v != "" && v != ProtocolVersion {
			writeRPCError(w, http.StatusBadRequest, gomcp.INVALID_REQUEST, "unsupported MCP-Protocol-Version "+v+"; this server speaks "+ProtocolVersion)
			return
		}
		if r.Method == http.MethodPost && r.Body != nil && r.Body != http.NoBody && !readBodyBounded(w, r) {
			return
		}
		inner.ServeHTTP(w, r.WithContext(withClient(r.Context(), identity)))
	}), nil
}

// bodyReadBudget bounds the read of a POST body (T70i) and the drain of any unread body (T70n): the server sets only
// ReadHeaderTimeout, so a client that announces a body and stalls would otherwise hold the handler (or net/http's
// drain after an early refusal) forever. A var so tests can lower it.
var bodyReadBudget = 30 * time.Second

// announcesBody reports whether r carries a body: a positive Content-Length or a chunked transfer.
func announcesBody(r *http.Request) bool {
	return r.ContentLength > 0 || len(r.TransferEncoding) > 0
}

// boundBody runs first for every request, before routing and auth (T70n): net/http drains an unread body before it
// completes a response, so every request starts under a connection read deadline of bodyReadBudget, and no refusal
// (wrong path, host, origin or token) can wait forever on a stalled body. A request without a body has nothing to
// drain, so its deadline is cleared at once; a POST body keeps it until readBodyBounded clears it. Only POST takes a
// body: a GET, DELETE, HEAD or other request that announces one is answered 400 with the connection closed. It
// reports whether the request may go on; otherwise it has written the answer.
func boundBody(w http.ResponseWriter, r *http.Request) bool {
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(bodyReadBudget))
	if !announcesBody(r) {
		_ = rc.SetReadDeadline(time.Time{})
		return true
	}
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Connection", "close")
	writeRPCError(w, http.StatusBadRequest, gomcp.INVALID_REQUEST, "a "+r.Method+" request takes no body")
	return false
}

// readBodyBounded reads r's body (at most maxHTTPBody) under a connection read deadline of bodyReadBudget, clears
// the deadline after a complete read so the tool call keeps only its own budget, and hands the inner handler the bytes read. It writes
// the failure itself: 413 for an oversize body, 408 (connection closed) for a stalled one, 400 for a broken one.
func readBodyBounded(w http.ResponseWriter, r *http.Request) bool {
	if r.ContentLength > maxHTTPBody {
		w.Header().Set("Connection", "close")
		writeRPCError(w, http.StatusRequestEntityTooLarge, gomcp.INVALID_REQUEST, "request body exceeds "+strconv.Itoa(maxHTTPBody)+" bytes")
		return false
	}
	budget := bodyReadBudget
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(budget))
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxHTTPBody))
	if err != nil {
		// The deadline stays: net/http drains an unread body before closing, and that drain must not block.
		var mbe *http.MaxBytesError
		switch {
		case errors.Is(err, os.ErrDeadlineExceeded):
			w.Header().Set("Connection", "close")
			writeRPCError(w, http.StatusRequestTimeout, gomcp.INVALID_REQUEST,
				"request body was not received within "+budget.Round(time.Millisecond).String())
		case errors.As(err, &mbe):
			writeRPCError(w, http.StatusRequestEntityTooLarge, gomcp.INVALID_REQUEST, "request body exceeds "+strconv.Itoa(maxHTTPBody)+" bytes")
		default:
			writeRPCError(w, http.StatusBadRequest, gomcp.PARSE_ERROR, "request body could not be read")
		}
		return false
	}
	_ = rc.SetReadDeadline(time.Time{})
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.ContentLength = int64(len(body))
	return true
}

func originAllowed(values []string, allowed map[string]bool) bool {
	if len(values) != 1 {
		return false
	}
	o := values[0]
	if allowed[o] {
		return true
	}
	u, err := url.Parse(o)
	if err != nil || u.User != nil || u.Opaque != "" || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	return isLoopbackHost(u.Hostname())
}

func bearerOK(header string, want [sha256.Size]byte) bool {
	scheme, tok, ok := strings.Cut(header, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return false
	}
	got := sha256.Sum256([]byte(strings.TrimSpace(tok)))
	return subtle.ConstantTimeCompare(got[:], want[:]) == 1
}

// writeRPCError answers with a JSON-RPC error (null id) and the given HTTP status.
func writeRPCError(w http.ResponseWriter, status, code int, msg string) {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": code, "message": msg}})
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(b, '\n'))
}
