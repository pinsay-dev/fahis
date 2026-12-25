//go:build e2e && !windows

package e2e

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type cdpCall struct {
	Method string `json:"method"`
	Params struct {
		Rate float64 `json:"rate"`
	} `json:"params"`
	At time.Time `json:"-"`
}

// cdpRecorder is a loopback relay in front of a browser's DevTools port that notes every command sent to it. It changes
// nothing: the browser names the relay's own address in its page list, because it repeats the request's Host.
type cdpRecorder struct {
	port    string
	mu      sync.Mutex
	sent    []cdpCall
	wsConns int
}

func (r *cdpRecorder) calls() []cdpCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.sent)
}

func (r *cdpRecorder) sockets() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.wsConns
}

func startCDPRecorder(t *testing.T, browserPort string) *cdpRecorder {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	_, port, err := net.SplitHostPort(l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	r := &cdpRecorder{port: port}
	go func() {
		for {
			in, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer in.Close()
				up, err := net.Dial("tcp", "127.0.0.1:"+browserPort)
				if err != nil {
					return
				}
				defer up.Close()
				go func() { _, _ = io.Copy(in, up); _ = in.Close() }()
				tee := io.TeeReader(in, up)
				r.read(bufio.NewReader(tee))
				_, _ = io.Copy(io.Discard, tee) // whatever read could not follow is still passed on
			}()
		}
	}()
	return r
}

// read follows the client's side of one connection: HTTP requests without a body, then WebSocket frames.
func (r *cdpRecorder) read(br *bufio.Reader) {
	for upgraded := false; !upgraded; {
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.ToLower(strings.TrimSpace(line))
			if line == "" {
				break
			}
			if strings.HasPrefix(line, "upgrade:") && strings.Contains(line, "websocket") {
				upgraded = true
				r.mu.Lock()
				r.wsConns++
				r.mu.Unlock()
			}
		}
	}
	var message []byte
	for {
		var head [2]byte
		if _, err := io.ReadFull(br, head[:]); err != nil {
			return
		}
		size := uint64(head[1] & 0x7f)
		if size >= 126 {
			ext := make([]byte, 8)
			n := 2
			if size == 127 {
				n = 8
			}
			if _, err := io.ReadFull(br, ext[8-n:]); err != nil {
				return
			}
			size = binary.BigEndian.Uint64(ext)
		}
		var mask [4]byte
		if head[1]&0x80 != 0 {
			if _, err := io.ReadFull(br, mask[:]); err != nil {
				return
			}
		}
		if size > 64<<20 {
			return
		}
		payload := make([]byte, size)
		if _, err := io.ReadFull(br, payload); err != nil {
			return
		}
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
		if head[0]&0x08 != 0 { // ping, pong, close
			continue
		}
		message = append(message, payload...)
		if head[0]&0x80 == 0 {
			continue
		}
		var c cdpCall
		if json.Unmarshal(message, &c) == nil && c.Method != "" {
			c.At = time.Now()
			r.mu.Lock()
			r.sent = append(r.sent, c)
			r.mu.Unlock()
		}
		message = nil
	}
}
