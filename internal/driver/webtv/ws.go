// Package webtv drives a TV web app (Tizen, webOS) through the Chrome DevTools Protocol over a loopback
// WebSocket (SPEC §4.2, §5.6). Vendor tools forward the TV's debug port to loopback.
package webtv

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // RFC 6455 mandates SHA-1 for the handshake accept value
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

const (
	wsGUID            = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	defaultMaxMessage = 64 << 20
	handshakeTimeout  = 10 * time.Second
	controlWriteLimit = 5 * time.Second

	maxHandshakeBlock = 16 << 10 // whole response header block
	maxHandshakeLine  = 8 << 10  // any single line
)

// loopbackHost reports whether host (without port) is a loopback name.
func loopbackHost(host string) bool {
	switch strings.ToLower(host) {
	case "127.0.0.1", "::1", "localhost":
		return true
	}
	return false
}

type wsConn struct {
	conn       net.Conn
	br         *bufio.Reader
	wsem       chan struct{} // 1-slot writer admission
	maxMessage int64
	closeOnce  sync.Once
	closeSent  bool
	// skipLong: a message over maxMessage is read past, unseen, and readMessage returns errLongMessage; the connection
	// goes on. Off, it ends the connection.
	skipLong bool
}

func dialWS(ctx context.Context, rawURL string, maxMessage int64) (*wsConn, error) {
	if maxMessage <= 0 {
		maxMessage = defaultMaxMessage
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return nil, errcode.New(errcode.InvalidInput, "invalid WebSocket URL")
	}
	if u.Scheme != "ws" {
		return nil, errcode.New(errcode.InvalidInput, "WebSocket URL scheme must be ws")
	}
	if !loopbackHost(u.Hostname()) {
		return nil, errcode.New(errcode.PolicyDenied, "WebSocket host must be loopback")
	}
	port := u.Port()
	if port == "" {
		port = "80"
	}
	dctx := ctx
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		dctx, cancel = context.WithTimeout(ctx, handshakeTimeout)
		defer cancel()
	}
	var d net.Dialer
	conn, err := d.DialContext(dctx, "tcp", net.JoinHostPort(u.Hostname(), port))
	if err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "WebSocket dial failed", err)
	}
	if dl, ok := dctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	// Close the connection when the context ends during the handshake.
	stop := context.AfterFunc(dctx, func() { _ = conn.Close() })
	failCode := func(code errcode.Code, msg string, cause error) (*wsConn, error) {
		stop()
		_ = conn.Close()
		if cause != nil {
			return nil, errcode.Wrap(code, msg, cause)
		}
		return nil, errcode.New(code, msg)
	}
	fail := func(msg string, cause error) (*wsConn, error) { return failCode(errcode.DriverError, msg, cause) }

	keyRaw := make([]byte, 16)
	if _, err := rand.Read(keyRaw); err != nil {
		return fail("WebSocket key generation failed", err)
	}
	key := base64.StdEncoding.EncodeToString(keyRaw)
	path := u.RequestURI()
	req := "GET " + path + " HTTP/1.1\r\nHost: " + u.Host + "\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Key: " + key + "\r\nSec-WebSocket-Version: 13\r\n\r\n"
	if _, err := io.WriteString(conn, req); err != nil {
		return fail("WebSocket handshake write failed", err)
	}
	br := bufio.NewReader(conn)
	block, err := readHeaderBlock(br)
	if errors.Is(err, errHandshakeTooLarge) {
		return failCode(errcode.ResourceLimit, "WebSocket handshake response exceeds its size limit", nil)
	}
	if err != nil {
		return fail("WebSocket handshake read failed", err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(block)), &http.Request{Method: http.MethodGet})
	if err != nil {
		return fail("WebSocket handshake read failed", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusSwitchingProtocols {
		return fail(fmt.Sprintf("WebSocket handshake status %d", resp.StatusCode), nil)
	}
	if !strings.EqualFold(strings.TrimSpace(resp.Header.Get("Upgrade")), "websocket") {
		return fail("WebSocket handshake missing Upgrade header", nil)
	}
	sum := sha1.Sum([]byte(key + wsGUID)) //nolint:gosec
	if resp.Header.Get("Sec-WebSocket-Accept") != base64.StdEncoding.EncodeToString(sum[:]) {
		return fail("WebSocket handshake accept mismatch", nil)
	}
	if !stop() {
		_ = conn.Close()
		return nil, errcode.Wrap(errcode.DriverError, "WebSocket dial cancelled", dctx.Err())
	}
	_ = conn.SetDeadline(time.Time{})
	return &wsConn{conn: conn, br: br, wsem: make(chan struct{}, 1), maxMessage: maxMessage}, nil
}

var errHandshakeTooLarge = errors.New("handshake header block too large")

// readHeaderBlock reads the response status line and headers up to and including the blank line, bounded
// in total and per line. Bytes after the block stay buffered in br (the first frames may already be there).
func readHeaderBlock(br *bufio.Reader) ([]byte, error) {
	var block []byte
	lineLen := 0
	for {
		b, err := br.ReadByte()
		if err != nil {
			return nil, err
		}
		block = append(block, b)
		if len(block) > maxHandshakeBlock {
			return nil, errHandshakeTooLarge
		}
		if b == '\n' {
			lineLen = 0
			if bytes.HasSuffix(block, []byte("\r\n\r\n")) {
				return block, nil
			}
			continue
		}
		lineLen++
		if lineLen > maxHandshakeLine {
			return nil, errHandshakeTooLarge
		}
	}
}

// writeFrame sends one masked frame. Admission to the single writer slot, the socket write and the wait are
// bound to ctx. sent reports that some bytes may have gone out; a failed write after that closes the
// connection, because a partly written frame cannot be completed.
func (w *wsConn) writeFrame(ctx context.Context, opcode byte, payload []byte) (sent bool, err error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	var hdr [14]byte
	hdr[0] = 0x80 | opcode
	n := 2
	switch l := len(payload); {
	case l < 126:
		hdr[1] = 0x80 | byte(l)
	case l <= 0xFFFF:
		hdr[1] = 0x80 | 126
		binary.BigEndian.PutUint16(hdr[2:], uint16(l))
		n = 4
	default:
		hdr[1] = 0x80 | 127
		binary.BigEndian.PutUint64(hdr[2:], uint64(l))
		n = 10
	}
	var mask [4]byte
	if _, err := rand.Read(mask[:]); err != nil {
		return false, err
	}
	copy(hdr[n:], mask[:])
	n += 4
	buf := make([]byte, 0, n+len(payload))
	buf = append(buf, hdr[:n]...)
	for i, b := range payload {
		buf = append(buf, b^mask[i%4])
	}
	select {
	case w.wsem <- struct{}{}:
	case <-ctx.Done():
		return false, ctx.Err()
	}
	defer func() { <-w.wsem }()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = w.conn.SetWriteDeadline(dl)
	} else {
		_ = w.conn.SetWriteDeadline(time.Time{})
	}
	fired := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(fired)
		_ = w.conn.SetWriteDeadline(time.Unix(1, 0))
	})
	written, werr := w.conn.Write(buf)
	if !stop() {
		<-fired
	}
	if werr != nil {
		if written > 0 {
			_ = w.close()
		}
		return written > 0, werr
	}
	return true, nil
}

func (w *wsConn) writeText(ctx context.Context, p []byte) (bool, error) {
	return w.writeFrame(ctx, 1, p)
}

// writeControl sends a pong or close frame under its own time limit.
func (w *wsConn) writeControl(opcode byte, payload []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), controlWriteLimit)
	defer cancel()
	_, err := w.writeFrame(ctx, opcode, payload)
	return err
}

func (w *wsConn) protoErr(msg string) error {
	_ = w.close()
	return errcode.New(errcode.DriverError, "WebSocket protocol error: "+msg)
}

// readMessage returns the next complete text message. Single reader only.
func (w *wsConn) readMessage() ([]byte, error) {
	var msg []byte
	started, long := false, false
	for {
		var h [2]byte
		if _, err := io.ReadFull(w.br, h[:]); err != nil {
			return nil, err
		}
		fin := h[0]&0x80 != 0
		if h[0]&0x70 != 0 {
			return nil, w.protoErr("RSV bits set")
		}
		op := h[0] & 0x0F
		if h[1]&0x80 != 0 {
			return nil, w.protoErr("masked server frame")
		}
		length := uint64(h[1] & 0x7F)
		switch length {
		case 126:
			var b [2]byte
			if _, err := io.ReadFull(w.br, b[:]); err != nil {
				return nil, err
			}
			length = uint64(binary.BigEndian.Uint16(b[:]))
		case 127:
			var b [8]byte
			if _, err := io.ReadFull(w.br, b[:]); err != nil {
				return nil, err
			}
			length = binary.BigEndian.Uint64(b[:])
			if length>>63 != 0 {
				return nil, w.protoErr("invalid frame length")
			}
		}
		isControl := op >= 8
		if isControl && (length > 125 || !fin) {
			return nil, w.protoErr("invalid control frame")
		}
		switch op {
		case 0:
			if !started {
				return nil, w.protoErr("continuation without a started message")
			}
		case 1:
			if started {
				return nil, w.protoErr("new data frame inside a fragmented message")
			}
		case 2:
			return nil, w.protoErr("binary message")
		case 8, 9, 10:
		default:
			return nil, w.protoErr("unknown opcode")
		}
		if !isControl {
			if long || length > uint64(w.maxMessage) || uint64(len(msg))+length > uint64(w.maxMessage) {
				if !w.skipLong {
					return nil, w.protoErr("message too large")
				}
				if _, err := io.CopyN(io.Discard, w.br, int64(length)); err != nil {
					return nil, err
				}
				if fin {
					return nil, errLongMessage
				}
				started, long, msg = true, true, nil
				continue
			}
		}
		payload := make([]byte, length)
		if _, err := io.ReadFull(w.br, payload); err != nil {
			return nil, err
		}
		switch op {
		case 9:
			if err := w.writeControl(10, payload); err != nil {
				return nil, err
			}
			continue
		case 10:
			continue
		case 8:
			if !w.closeSent {
				w.closeSent = true
				_ = w.writeControl(8, payload)
			}
			_ = w.close()
			return nil, io.EOF
		}
		started = true
		msg = append(msg, payload...)
		if fin {
			if !utf8.Valid(msg) {
				return nil, w.protoErr("invalid UTF-8 in text message")
			}
			return msg, nil
		}
	}
}

func (w *wsConn) close() error {
	var err error
	w.closeOnce.Do(func() { err = w.conn.Close() })
	return err
}
