package webtv

import (
	"bufio"
	"context"
	"crypto/sha1" //nolint:gosec
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// wsHandler runs after the handshake with the raw connection.
type wsHandler func(c net.Conn, br *bufio.Reader)

func acceptFor(key string) string {
	sum := sha1.Sum([]byte(key + wsGUID)) //nolint:gosec
	return base64.StdEncoding.EncodeToString(sum[:])
}

func newWSServer(t *testing.T, badAccept bool, h wsHandler) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "no hijack", 500)
			return
		}
		c, rw, err := hj.Hijack()
		if err != nil {
			return
		}
		defer c.Close()
		acc := acceptFor(r.Header.Get("Sec-WebSocket-Key"))
		if badAccept {
			acc = acceptFor("other")
		}
		_, _ = io.WriteString(c, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: WebSocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: "+acc+"\r\n\r\n")
		if h != nil {
			h(c, rw.Reader)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func wsURLOf(srv *httptest.Server) string { return "ws" + strings.TrimPrefix(srv.URL, "http") }

// frame builds an unmasked server frame.
func frame(op byte, fin bool, payload []byte) []byte {
	b0 := op
	if fin {
		b0 |= 0x80
	}
	return frameRaw(b0, 0, payload, len(payload))
}

func frameRaw(b0, maskBit byte, payload []byte, claimed int) []byte {
	out := []byte{b0}
	switch {
	case claimed < 126:
		out = append(out, maskBit|byte(claimed))
	case claimed <= 0xFFFF:
		out = append(out, maskBit|126, byte(claimed>>8), byte(claimed))
	default:
		out = append(out, maskBit|127)
		var l [8]byte
		binary.BigEndian.PutUint64(l[:], uint64(claimed))
		out = append(out, l[:]...)
	}
	return append(out, payload...)
}

// readClient reads one masked client frame and returns opcode and unmasked payload.
func readClient(br *bufio.Reader) (byte, []byte, error) {
	var h [2]byte
	if _, err := io.ReadFull(br, h[:]); err != nil {
		return 0, nil, err
	}
	if h[1]&0x80 == 0 || h[0]&0x80 == 0 {
		return 0, nil, errors.New("client frame not masked or not final")
	}
	l := int(h[1] & 0x7F)
	switch l {
	case 126:
		var b [2]byte
		_, _ = io.ReadFull(br, b[:])
		l = int(binary.BigEndian.Uint16(b[:]))
	case 127:
		var b [8]byte
		_, _ = io.ReadFull(br, b[:])
		l = int(binary.BigEndian.Uint64(b[:]))
	}
	var mask [4]byte
	if _, err := io.ReadFull(br, mask[:]); err != nil {
		return 0, nil, err
	}
	p := make([]byte, l)
	if _, err := io.ReadFull(br, p); err != nil {
		return 0, nil, err
	}
	for i := range p {
		p[i] ^= mask[i%4]
	}
	return h[0] & 0x0F, p, nil
}

func dialTest(t *testing.T, srv *httptest.Server, max int64) (*wsConn, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return dialWS(ctx, wsURLOf(srv), max)
}

func TestWSHandshakeAndEcho(t *testing.T) {
	srv := newWSServer(t, false, func(c net.Conn, br *bufio.Reader) {
		_, p, err := readClient(br)
		if err != nil {
			return
		}
		_, _ = c.Write(frame(1, true, p))
	})
	w, err := dialTest(t, srv, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer w.close()
	if _, err := w.writeText(context.Background(), []byte("hello")); err != nil {
		t.Fatal(err)
	}
	m, err := w.readMessage()
	if err != nil || string(m) != "hello" {
		t.Fatalf("got %q %v", m, err)
	}
}

func TestWSWrongAccept(t *testing.T) {
	srv := newWSServer(t, true, nil)
	if _, err := dialTest(t, srv, 0); err == nil {
		t.Fatal("expected error")
	}
}

func TestWSNonLoopback(t *testing.T) {
	for _, u := range []string{"ws://192.0.2.1:9222/x", "ws://example.com/x"} {
		_, err := dialWS(context.Background(), u, 0)
		if errcode.CodeOf(err) != errcode.PolicyDenied {
			t.Fatalf("%s: %v", u, err)
		}
	}
	if _, err := dialWS(context.Background(), "wss://127.0.0.1/x", 0); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("wss: %v", err)
	}
}

func TestWSLengths(t *testing.T) {
	for _, n := range []int{300, 70000} {
		payload := []byte(strings.Repeat("a", n))
		srv := newWSServer(t, false, func(c net.Conn, _ *bufio.Reader) { _, _ = c.Write(frame(1, true, payload)) })
		w, err := dialTest(t, srv, 0)
		if err != nil {
			t.Fatal(err)
		}
		m, err := w.readMessage()
		if err != nil || len(m) != n {
			t.Fatalf("n=%d got %d %v", n, len(m), err)
		}
		w.close()
	}
}

func TestWSFragmented(t *testing.T) {
	srv := newWSServer(t, false, func(c net.Conn, _ *bufio.Reader) {
		_, _ = c.Write(frame(1, false, []byte("ab")))
		_, _ = c.Write(frame(0, false, []byte("cd")))
		_, _ = c.Write(frame(0, true, []byte("ef")))
	})
	w, err := dialTest(t, srv, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer w.close()
	m, err := w.readMessage()
	if err != nil || string(m) != "abcdef" {
		t.Fatalf("got %q %v", m, err)
	}
}

func TestWSPingPong(t *testing.T) {
	got := make(chan string, 1)
	srv := newWSServer(t, false, func(c net.Conn, br *bufio.Reader) {
		_, _ = c.Write(frame(9, true, []byte("pp")))
		op, p, err := readClient(br)
		if err == nil && op == 10 {
			got <- string(p)
		}
		_, _ = c.Write(frame(10, true, nil)) // unsolicited pong ignored
		_, _ = c.Write(frame(1, true, []byte("after")))
	})
	w, err := dialTest(t, srv, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer w.close()
	m, err := w.readMessage()
	if err != nil || string(m) != "after" {
		t.Fatalf("got %q %v", m, err)
	}
	if p := <-got; p != "pp" {
		t.Fatalf("pong payload %q", p)
	}
}

func TestWSRejectedFrames(t *testing.T) {
	cases := map[string][]byte{
		"masked server frame": frameRaw(0x81, 0x80, []byte{0, 0, 0, 0, 'a'}, 1),
		"rsv set":             frameRaw(0xC1, 0, []byte("a"), 1),
		"binary":              frame(2, true, []byte("a")),
		"unknown opcode":      frame(3, true, nil),
		"long ping":           frame(9, true, make([]byte, 126)),
		"fragmented ping":     frame(9, false, []byte("a")),
		"stray continuation":  frame(0, true, []byte("a")),
		"oversize header":     frameRaw(0x81, 0, nil, 1<<40),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			srv := newWSServer(t, false, func(c net.Conn, _ *bufio.Reader) {
				_, _ = c.Write(raw)
				time.Sleep(200 * time.Millisecond)
			})
			w, err := dialTest(t, srv, 1<<20)
			if err != nil {
				t.Fatal(err)
			}
			defer w.close()
			if _, err := w.readMessage(); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestWSMessageTooLargeAcrossFragments(t *testing.T) {
	srv := newWSServer(t, false, func(c net.Conn, _ *bufio.Reader) {
		_, _ = c.Write(frame(1, false, make([]byte, 60)))
		_, _ = c.Write(frame(0, true, make([]byte, 60)))
		time.Sleep(200 * time.Millisecond)
	})
	w, err := dialTest(t, srv, 100)
	if err != nil {
		t.Fatal(err)
	}
	defer w.close()
	if _, err := w.readMessage(); err == nil {
		t.Fatal("expected error")
	}
}

func TestWSSkipLong(t *testing.T) {
	long := func(c net.Conn) {
		_, _ = c.Write(frame(1, false, make([]byte, 60)))
		_, _ = c.Write(frame(0, false, make([]byte, 60)))
		_, _ = c.Write(frame(0, true, []byte("tail")))
	}
	t.Run("skips the long message and reads the next", func(t *testing.T) {
		srv := newWSServer(t, false, func(c net.Conn, _ *bufio.Reader) {
			long(c)
			_, _ = c.Write(frame(1, true, []byte("next")))
		})
		w, err := dialTest(t, srv, 100)
		if err != nil {
			t.Fatal(err)
		}
		defer w.close()
		w.skipLong = true
		if _, err := w.readMessage(); !errors.Is(err, errLongMessage) {
			t.Fatalf("got %v", err)
		}
		if m, err := w.readMessage(); err != nil || string(m) != "next" {
			t.Fatalf("got %q %v", m, err)
		}
	})
	t.Run("without skipLong ends the connection", func(t *testing.T) {
		srv := newWSServer(t, false, func(c net.Conn, _ *bufio.Reader) {
			long(c)
			_, _ = io.Copy(io.Discard, c) // until the client closes
		})
		w, err := dialTest(t, srv, 100)
		if err != nil {
			t.Fatal(err)
		}
		defer w.close()
		if _, err := w.readMessage(); err == nil || !strings.Contains(err.Error(), "message too large") {
			t.Fatalf("got %v", err)
		}
		if err := w.conn.SetDeadline(time.Now()); !errors.Is(err, net.ErrClosed) {
			t.Fatalf("the socket is not closed: %v", err)
		}
	})
}

func TestWSClose(t *testing.T) {
	srv := newWSServer(t, false, func(c net.Conn, br *bufio.Reader) {
		_, _ = c.Write(frame(8, true, []byte{0x03, 0xe8}))
		_, _, _ = readClient(br)
	})
	w, err := dialTest(t, srv, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.readMessage(); !errors.Is(err, io.EOF) {
		t.Fatalf("got %v", err)
	}
}
