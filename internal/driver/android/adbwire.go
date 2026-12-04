package android

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// errWireUnavailable marks a dial or protocol failure of the adb server connection: callers use the adb binary.
var errWireUnavailable = errors.New("adb server protocol unavailable")

const (
	wireMaxOutput      = 4 << 20
	wireDefaultTimeout = 10 * time.Second
	wireDialTimeout    = 2 * time.Second
)

// wire talks to the local adb server over TCP so hot-path shell commands need no `adb` process.
type wire struct {
	dial func(ctx context.Context) (net.Conn, error)
	mu   sync.Mutex
	off  bool // set after the first dial/protocol failure: every later call uses the adb binary
}

// defaultWire dials ANDROID_ADB_SERVER_ADDRESS (default 127.0.0.1) on ANDROID_ADB_SERVER_PORT (default 5037).
func defaultWire() *wire {
	return &wire{dial: func(ctx context.Context) (net.Conn, error) {
		host := os.Getenv("ANDROID_ADB_SERVER_ADDRESS")
		if host == "" {
			host = "127.0.0.1"
		}
		port := os.Getenv("ANDROID_ADB_SERVER_PORT")
		if port == "" {
			port = "5037"
		}
		d := net.Dialer{Timeout: wireDialTimeout}
		return d.DialContext(ctx, "tcp", net.JoinHostPort(host, port))
	}}
}

func (w *wire) disabled() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.off
}

func (w *wire) disable() {
	w.mu.Lock()
	w.off = true
	w.mu.Unlock()
}

// shell runs cmd (one device-shell command line) on serial and returns its combined output.
func (w *wire) shell(ctx context.Context, serial, cmd string) ([]byte, error) {
	if w == nil || w.dial == nil || w.disabled() {
		return nil, errWireUnavailable
	}
	conn, err := w.dial(ctx)
	if err != nil {
		w.disable()
		return nil, errWireUnavailable
	}
	defer conn.Close()
	deadline := time.Now().Add(wireDefaultTimeout)
	if d, ok := ctx.Deadline(); ok {
		deadline = d
	}
	_ = conn.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Unix(1, 0)) })
	defer stop()

	if err := w.request(conn, "host:transport:"+serial); err != nil {
		return nil, w.classify(ctx, err)
	}
	if err := w.request(conn, "shell:"+cmd); err != nil {
		return nil, w.classify(ctx, err)
	}
	out, err := io.ReadAll(io.LimitReader(conn, wireMaxOutput+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		w.disable()
		return nil, errWireUnavailable
	}
	if len(out) > wireMaxOutput {
		return nil, errcode.New(errcode.DriverError, fmt.Sprintf("adb shell output exceeds %d bytes", wireMaxOutput))
	}
	return out, nil
}

// wireFail is a FAIL answer from the adb server: the server is fine, the request was refused.
type wireFail string

func (f wireFail) Error() string { return string(f) }

func (w *wire) classify(ctx context.Context, err error) error {
	var f wireFail
	if errors.As(err, &f) {
		return errcode.New(errcode.DriverError, "adb: "+string(f))
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	w.disable()
	return errWireUnavailable
}

// request sends one length-prefixed request and reads the OKAY/FAIL status.
func (w *wire) request(conn net.Conn, req string) error {
	if _, err := io.WriteString(conn, fmt.Sprintf("%04x", len(req))+req); err != nil {
		return err
	}
	var status [4]byte
	if _, err := io.ReadFull(conn, status[:]); err != nil {
		return err
	}
	switch string(status[:]) {
	case "OKAY":
		return nil
	case "FAIL":
		var l [4]byte
		if _, err := io.ReadFull(conn, l[:]); err != nil {
			return err
		}
		n, err := strconv.ParseUint(string(l[:]), 16, 16)
		if err != nil {
			return fmt.Errorf("malformed FAIL length %q", l[:])
		}
		msg := make([]byte, n)
		if _, err := io.ReadFull(conn, msg); err != nil {
			return err
		}
		return wireFail(strings.TrimSpace(string(msg)))
	default:
		return fmt.Errorf("malformed reply %q", status[:])
	}
}
