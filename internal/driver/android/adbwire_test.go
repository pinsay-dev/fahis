package android

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// fakeADBServer speaks the adb host protocol over net.Pipe (no sockets).
type fakeADBServer struct {
	mu       sync.Mutex
	shells   []string
	answer   func(cmd string) []byte // shell output
	failWith string                  // non-empty: FAIL on host:transport
}

func (s *fakeADBServer) dial(context.Context) (net.Conn, error) {
	c, srv := net.Pipe()
	go s.serve(srv)
	return c, nil
}

func (s *fakeADBServer) readReq(c net.Conn) (string, error) {
	var l [4]byte
	if _, err := io.ReadFull(c, l[:]); err != nil {
		return "", err
	}
	n, _ := strconv.ParseUint(string(l[:]), 16, 16)
	b := make([]byte, n)
	_, err := io.ReadFull(c, b)
	return string(b), err
}

func (s *fakeADBServer) serve(c net.Conn) {
	defer c.Close()
	req, err := s.readReq(c)
	if err != nil || !strings.HasPrefix(req, "host:transport:") {
		return
	}
	if s.failWith != "" {
		_, _ = fmt.Fprintf(c, "FAIL%04x%s", len(s.failWith), s.failWith)
		return
	}
	_, _ = io.WriteString(c, "OKAY")
	req, err = s.readReq(c)
	if err != nil || !strings.HasPrefix(req, "shell:") {
		return
	}
	cmd := strings.TrimPrefix(req, "shell:")
	s.mu.Lock()
	s.shells = append(s.shells, cmd)
	s.mu.Unlock()
	_, _ = io.WriteString(c, "OKAY")
	_, _ = c.Write(s.answer(cmd))
}

func (s *fakeADBServer) commands() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.shells...)
}

func TestWireShellOKAY(t *testing.T) {
	srv := &fakeADBServer{answer: func(string) []byte { return []byte("hello\n") }}
	a := NewADB("adb", &fakeRunner{}, WithWireDialer(srv.dial))
	out, err := a.FastShell(context.Background(), "S", "echo hello")
	if err != nil || string(out) != "hello\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if got := srv.commands(); len(got) != 1 || got[0] != "echo hello" {
		t.Fatalf("commands = %v", got)
	}
}

func TestWireFailKeepsWireOn(t *testing.T) {
	srv := &fakeADBServer{failWith: "device 'S' not found"}
	runner := &fakeRunner{}
	a := NewADB("adb", runner, WithWireDialer(srv.dial))
	_, err := a.FastShell(context.Background(), "S", "echo hi")
	var e *errcode.Error
	if !errors.As(err, &e) || e.Code != errcode.DriverError || !strings.Contains(err.Error(), "device 'S' not found") {
		t.Fatalf("err = %v", err)
	}
	if a.wire.disabled() {
		t.Fatal("wire switched off after a FAIL reply")
	}
	if len(runner.calls) != 0 {
		t.Fatalf("runner called: %v", runner.calls)
	}
}

func TestWireDialErrorFallsBackToRunner(t *testing.T) {
	runner := &fakeRunner{results: []scriptedResult{{stdout: []byte("viaadb\n")}}}
	a := NewADB("adb", runner, WithWireDialer(func(context.Context) (net.Conn, error) {
		return nil, errors.New("connection refused")
	}))
	out, err := a.FastShell(context.Background(), "S", "echo hi; true")
	if err != nil || string(out) != "viaadb\n" {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if !a.wire.disabled() {
		t.Fatal("wire still on after a dial error")
	}
	if len(runner.calls) != 1 || strings.Join(runner.calls[0].args, " ") != "-s S shell echo hi; true" {
		t.Fatalf("calls = %+v", runner.calls)
	}
}

func TestWireOutputOverCapIsError(t *testing.T) {
	srv := &fakeADBServer{answer: func(string) []byte { return make([]byte, wireMaxOutput+1) }}
	a := NewADB("adb", &fakeRunner{}, WithWireDialer(srv.dial))
	if _, err := a.FastShell(context.Background(), "S", "big"); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("err = %v", err)
	}
}

const focusFixture = "  mCurrentFocus=Window{123 u0 com.example/com.example.Main}\n"

func newWireDriver(t *testing.T, srv *fakeADBServer, runner Runner) *Driver {
	t.Helper()
	return New(Config{
		ADB:      NewADB("adb", runner, WithWireDialer(srv.dial)),
		Serial:   "S",
		Platform: driver.Android,
	})
}

func TestWireCurrentFocusMatchesFullDumpsys(t *testing.T) {
	full := string(readDumpsysFixture(t))
	wantApp, wantWin := parseCurrentFocus(full)
	var grepped []string
	for _, l := range strings.Split(full, "\n") {
		if strings.Contains(l, "mCurrentFocus=") {
			grepped = append(grepped, l)
		}
	}
	srv := &fakeADBServer{answer: func(string) []byte { return []byte(strings.Join(grepped, "\n") + "\n") }}
	runner := &fakeRunner{}
	app, win, err := CurrentFocus(context.Background(), NewADB("adb", runner, WithWireDialer(srv.dial)), "S")
	if err != nil || app != wantApp || win != wantWin || win == "" {
		t.Fatalf("got %q %q %v, want %q %q", app, win, err, wantApp, wantWin)
	}
}

func TestWireObserveSpawnsNoProcess(t *testing.T) {
	displays := 0
	srv := &fakeADBServer{answer: func(cmd string) []byte {
		switch {
		case strings.HasPrefix(cmd, "getprop"):
			return []byte("\nar-SA\n")
		case strings.HasPrefix(cmd, "dumpsys window windows"):
			return nil // API 37: nothing in "windows"
		case strings.HasPrefix(cmd, "dumpsys window displays"):
			displays++
			return []byte(focusFixture)
		}
		return nil
	}}
	runner := &fakeRunner{}
	d := newWireDriver(t, srv, runner)
	xmlData := readSyntheticFixture(t, "login_ar.xml")
	d.cfg.UIA2 = observeUIA2(t, string(xmlData))
	for i := 0; i < 10; i++ {
		obs, err := d.Observe(context.Background(), driver.ObserveOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if obs.Locale != "ar-SA" || obs.AppID != "com.example" || obs.Window != "com.example/com.example.Main" {
			t.Fatalf("obs = %q %q %q", obs.Locale, obs.AppID, obs.Window)
		}
	}
	if len(runner.calls) != 0 {
		t.Fatalf("runner calls: %v", runner.calls)
	}
	locale, focus := 0, 0
	for _, c := range srv.commands() {
		if strings.HasPrefix(c, "getprop") {
			locale++
		} else {
			focus++
		}
	}
	if locale != 1 || focus != 20 || displays != 10 {
		t.Fatalf("locale=%d focus=%d displays=%d", locale, focus, displays)
	}

	// A relaunch clears the cache: the next Observe reads the locale again.
	if _, err := d.execLaunch(context.Background(), driver.ResolvedAction{TargetApp: "com.example"}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Observe(context.Background(), driver.ObserveOptions{}); err != nil {
		t.Fatal(err)
	}
	locale = 0
	for _, c := range srv.commands() {
		if strings.HasPrefix(c, "getprop") {
			locale++
		}
	}
	if locale != 2 {
		t.Fatalf("locale reads after launch = %d, want 2", locale)
	}
}

type sourceTransport struct{ xml string }

func (st sourceTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	body, _ := json.Marshal(map[string]any{"sessionId": "sess-1", "value": st.xml})
	return &http.Response{
		StatusCode: 200,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(bytes.NewReader(body)),
		Request:    r,
	}, nil
}

// observeUIA2 serves the page source without a socket.
func observeUIA2(t *testing.T, xml string) *UIA2 {
	t.Helper()
	return &UIA2{BaseURL: "http://127.0.0.1:1/wd/hub", SessionID: "sess-1", Transport: sourceTransport{xml}}
}
