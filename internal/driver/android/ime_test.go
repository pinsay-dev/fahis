package android

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// ---- fake adb + device ----

type imeFakeDevice struct {
	mu        sync.Mutex
	calls     [][]string
	enabled   []string
	all       []string
	def       string
	installed bool
	sha       string
	installs  int
	installEr error
	forwards  map[string]string
	removed   []string
	token     []byte
	tokens    [][]byte // every provisioned token, for leak checks
	provOut   string
	offline   bool
	onShell   func(args []string)
}

func newIMEFakeDevice() *imeFakeDevice {
	latin := "com.google.android.inputmethod.latin/com.android.inputmethod.latin.LatinIME"
	return &imeFakeDevice{
		enabled:  []string{latin},
		all:      []string{latin, IMEService},
		def:      latin,
		forwards: map[string]string{},
	}
}

func (d *imeFakeDevice) record(op string, args ...string) {
	d.calls = append(d.calls, append([]string{op}, args...))
}

func imeStripUser(args []string) []string {
	out := []string{}
	for i := 0; i < len(args); i++ {
		if args[i] == "--user" {
			i++
			continue
		}
		out = append(out, args[i])
	}
	return out
}

func (d *imeFakeDevice) Shell(_ context.Context, serial string, args ...string) ([]byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.record("shell", append([]string{serial}, args...)...)
	if d.offline {
		return nil, errors.New("device offline")
	}
	if d.onShell != nil {
		d.onShell(args)
	}
	a := imeStripUser(args)
	j := strings.Join(a, " ")
	switch {
	case j == "settings get secure default_input_method":
		if d.def == "" {
			return []byte("null\n"), nil
		}
		return []byte(d.def + "\n"), nil
	case j == "ime list -s":
		return []byte(strings.Join(d.enabled, "\n") + "\n"), nil
	case j == "ime list -s -a":
		return []byte(strings.Join(d.all, "\n") + "\n"), nil
	case len(a) == 3 && a[0] == "ime" && a[1] == "enable":
		if !containsIME(d.enabled, a[2]) {
			d.enabled = append(d.enabled, a[2])
		}
		return nil, nil
	case len(a) == 3 && a[0] == "ime" && a[1] == "set":
		if containsIME(d.enabled, a[2]) {
			d.def = a[2]
		}
		return nil, nil
	case len(a) == 3 && a[0] == "ime" && a[1] == "disable":
		d.enabled = slices.DeleteFunc(d.enabled, func(x string) bool { return sameIME(x, a[2]) })
		if sameIME(d.def, a[2]) {
			d.def = ""
			if len(d.enabled) > 0 {
				d.def = d.enabled[0]
			}
		}
		return nil, nil
	case len(a) == 3 && a[0] == "pm" && a[1] == "path":
		if d.installed {
			return []byte("package:/data/app/~~x==/dev.pinsay.fahis.ime-y==/base.apk\n"), nil
		}
		return nil, errors.New("exit status 1")
	case len(a) == 2 && a[0] == "sha256sum":
		return []byte(d.sha + "  " + a[1] + "\n"), nil
	case len(a) == 3 && a[0] == "pm" && a[1] == "uninstall":
		d.installed = false
		return []byte("Success\n"), nil
	}
	return nil, errors.New("fake device: unexpected shell " + j)
}

func (d *imeFakeDevice) ShellStdin(_ context.Context, serial string, stdin io.Reader, args ...string) ([]byte, error) {
	data, err := io.ReadAll(stdin)
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.record("shellstdin", append([]string{serial}, args...)...)
	if d.offline {
		return nil, errors.New("device offline")
	}
	if strings.Join(imeStripUser(args), " ") != "content write --uri "+imeTokenURI {
		return nil, errors.New("fake device: unexpected stdin shell")
	}
	if d.provOut != "" {
		return []byte(d.provOut), nil
	}
	if len(data) == imeTokenBytes {
		d.token = bytes.Clone(data)
		d.tokens = append(d.tokens, bytes.Clone(data))
	}
	return nil, nil
}

func (d *imeFakeDevice) Forward(_ context.Context, serial, local, remote string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.record("forward", serial, local, remote)
	d.forwards[local] = remote
	return nil
}

func (d *imeFakeDevice) RemoveForward(_ context.Context, serial, local string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.record("forward-remove", serial, local)
	if _, ok := d.forwards[local]; !ok {
		return errcode.New(errcode.PolicyDenied, "not owned")
	}
	delete(d.forwards, local)
	d.removed = append(d.removed, local)
	return nil
}

func (d *imeFakeDevice) Install(_ context.Context, serial, apk string, replace, grant bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.record("install", serial, apk, strconv.FormatBool(replace), strconv.FormatBool(grant))
	if d.installEr != nil {
		err := d.installEr
		d.installEr = nil
		return err
	}
	data, err := os.ReadFile(apk)
	if err != nil {
		return err
	}
	s := sha256.Sum256(data)
	d.installed, d.sha = true, hex.EncodeToString(s[:])
	d.installs++
	return nil
}

func (d *imeFakeDevice) takeToken(candidate []byte) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	ok := d.token != nil && bytes.Equal(d.token, candidate)
	if ok {
		d.token = nil // single use, like TokenStore
	}
	return ok
}

// ---- fake IME (mirrors android/unicode-ime Channel) ----

type imeFakeServer struct {
	dev        *imeFakeDevice
	peerUID    int
	dropBefore int // connections closed before reading anything (service not bound yet)
	behave     func(c imeCommand) (resp *imeResponse, hang bool)

	mu    sync.Mutex
	cmds  []imeCommand
	conns int
}

func (f *imeFakeServer) serve(conn net.Conn) {
	defer conn.Close()
	f.mu.Lock()
	f.conns++
	drop := f.dropBefore > 0
	if drop {
		f.dropBefore--
	}
	f.mu.Unlock()
	if drop || !(f.peerUID == 0 || f.peerUID == 2000) {
		return
	}
	first, err := imeReadFrame(conn)
	if err != nil {
		return
	}
	var auth struct {
		V     int    `json:"v"`
		Token string `json:"token"`
	}
	if json.Unmarshal(first, &auth) != nil {
		return
	}
	tok, _ := base64.StdEncoding.DecodeString(auth.Token)
	if auth.V != 1 || !f.dev.takeToken(tok) {
		_, _ = imeWriteFrame(conn, []byte(`{"id":"","status":"error","codePoints":0}`))
		return
	}
	_, _ = imeWriteFrame(conn, []byte(`{"id":"","status":"ok","codePoints":0}`))
	for {
		p, err := imeReadFrame(conn)
		if err != nil {
			return
		}
		var c imeCommand
		if json.Unmarshal(p, &c) != nil {
			return
		}
		f.mu.Lock()
		f.cmds = append(f.cmds, c)
		f.mu.Unlock()
		resp := &imeResponse{ID: c.ID, Status: imeStatusOK, CodePoints: len([]rune(c.Text))}
		hang := false
		if f.behave != nil {
			resp, hang = f.behave(c)
		}
		if hang {
			time.Sleep(time.Hour)
		}
		if resp == nil {
			return // lost acknowledgement
		}
		b, _ := json.Marshal(map[string]any{"id": resp.ID, "status": resp.Status, "codePoints": resp.CodePoints})
		if _, err := imeWriteFrame(conn, b); err != nil {
			return
		}
	}
}

func (f *imeFakeServer) connCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.conns
}

func (f *imeFakeServer) commands() []imeCommand {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.cmds)
}

type imeFakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *imeFakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *imeFakeClock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func newTestIME(t *testing.T, dev *imeFakeDevice, srv *imeFakeServer) (*IME, *imeFakeClock) {
	t.Helper()
	m := NewIME(dev, "emulator-5554", 0, t.TempDir())
	clk := &imeFakeClock{t: time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)}
	port := 40000
	m.freePort = func() (int, error) { port++; return port, nil }
	m.now = clk.now
	m.sleep = func(context.Context, time.Duration) error { clk.add(250 * time.Millisecond); return nil }
	m.dial = func(_ context.Context, addr string) (net.Conn, error) {
		if srv == nil {
			return nil, errors.New("connection refused")
		}
		c, s := net.Pipe()
		go srv.serve(s)
		return c, nil
	}
	t.Cleanup(func() { _ = m.Close(context.Background()) })
	return m, clk
}

func imeWantCode(t *testing.T, err error, code errcode.Code, outcome errcode.Outcome) {
	t.Helper()
	e, ok := errcode.As(err)
	if !ok {
		t.Fatalf("err = %v, want %s", err, code)
	}
	if e.Code != code || e.Outcome != outcome {
		t.Fatalf("err = %v (outcome %s), want %s (outcome %s)", err, e.Outcome, code, outcome)
	}
}

const imeArabic = "مرحبا بالعالم ١٢٣"

// ---- frame codec ----

func TestIMEFrameCodec(t *testing.T) {
	var b bytes.Buffer
	n, err := imeWriteFrame(&b, []byte(`{"a":1}`))
	if err != nil || n != 11 {
		t.Fatalf("write = %d, %v", n, err)
	}
	if !bytes.Equal(b.Bytes()[:4], []byte{0, 0, 0, 7}) {
		t.Fatalf("header = %v, want big-endian 7", b.Bytes()[:4])
	}
	got, err := imeReadFrame(&b)
	if err != nil || string(got) != `{"a":1}` {
		t.Fatalf("read = %q, %v", got, err)
	}
	max := bytes.Repeat([]byte{' '}, imeMaxFrame)
	b.Reset()
	if _, err := imeWriteFrame(&b, max); err != nil {
		t.Fatal(err)
	}
	if got, err := imeReadFrame(&b); err != nil || len(got) != imeMaxFrame {
		t.Fatalf("128 KiB frame: %d, %v", len(got), err)
	}
	if _, err := imeWriteFrame(io.Discard, append(max, ' ')); err == nil {
		t.Fatal("writer accepted 128 KiB + 1")
	}
	if _, err := imeWriteFrame(io.Discard, nil); err == nil {
		t.Fatal("writer accepted an empty frame")
	}
	for name, in := range map[string][]byte{
		"zero length":     {0, 0, 0, 0},
		"over 128 KiB":    {0, 2, 0, 1},
		"huge":            {0xff, 0xff, 0xff, 0xff},
		"truncated body":  {0, 0, 0, 5, 'x'},
		"truncated head":  {0, 0},
		"empty stream":    {},
		"body missing":    {0, 0, 0, 1},
		"one byte header": {7},
	} {
		if _, err := imeReadFrame(bytes.NewReader(in)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := imeReadFrame(bytes.NewReader([]byte{0, 0, 0, 5, 'x'})); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("truncated body: %v, want ErrUnexpectedEOF", err)
	}
}

func TestIMECommandPayload(t *testing.T) {
	p, err := imeCommandPayload("r-1", "<&>"+imeArabic, true)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"v":1,"id":"r-1","replace":true,"text":"<&>` + imeArabic + `"}`; string(p) != want {
		t.Fatalf("payload = %s, want %s", p, want)
	}
	cases := map[string]string{
		"invalid UTF-8":   "a\xffb",
		"over 64 KiB":     strings.Repeat("a", imeMaxTextBytes+1),
		"frame too large": strings.Repeat("\x01", imeMaxTextBytes),
	}
	for name, text := range cases {
		_, err := imeCommandPayload("r", text, false)
		imeWantCode(t, err, errcode.InvalidInput, errcode.NotStarted)
		_ = name
	}
	if _, err := imeCommandPayload("r", strings.Repeat("a", imeMaxTextBytes), false); err != nil {
		t.Fatalf("64 KiB text: %v", err)
	}
	if _, err := imeCommandPayload("r", strings.Repeat("م", imeMaxTextBytes/2), false); err != nil {
		t.Fatalf("64 KiB of Arabic: %v", err)
	}
}

func TestIMEDecodeResponse(t *testing.T) {
	r, err := imeDecodeResponse([]byte(`{"id":"a","status":"ok","codePoints":3}`))
	if err != nil || r != (imeResponse{ID: "a", Status: "ok", CodePoints: 3}) {
		t.Fatalf("decode = %+v, %v", r, err)
	}
	for _, bad := range []string{
		`{"id":"a","status":"ok"}`,
		`{"id":"a","status":"done","codePoints":1}`,
		`{"id":"a","status":"ok","codePoints":-1}`,
		`{"id":"a b","status":"ok","codePoints":1}`,
		`{"id":"a","status":"ok","codePoints":1,"x":1}`,
		`{"id":"a","status":"ok","codePoints":1,"id":"b"}`,
		`{"ID":"a","status":"ok","codePoints":1}`,
		`[]`,
	} {
		if _, err := imeDecodeResponse([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

// ---- connect / commit ----

func TestIMEConnectCommitArabic(t *testing.T) {
	dev := newIMEFakeDevice()
	srv := &imeFakeServer{dev: dev, peerUID: 2000}
	m, _ := newTestIME(t, dev, srv)
	ctx := context.Background()
	if err := m.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	if got := dev.forwards["tcp:40001"]; got != "localabstract:fahis_ime_v1_0" {
		t.Fatalf("forward = %q", got)
	}
	cp, err := m.Commit(ctx, "req-1", imeArabic, true)
	if err != nil || cp != 17 {
		t.Fatalf("commit = %d, %v; want 17 code points", cp, err)
	}
	cmds := srv.commands()
	if len(cmds) != 1 || cmds[0] != (imeCommand{V: 1, ID: "req-1", Replace: true, Text: imeArabic}) {
		t.Fatalf("commands = %+v", cmds)
	}
	if err := m.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if len(dev.forwards) != 0 || !slices.Equal(dev.removed, []string{"tcp:40001"}) {
		t.Fatalf("forwards after close = %v, removed %v", dev.forwards, dev.removed)
	}
	if err := m.Close(ctx); err != nil {
		t.Fatalf("second close: %v", err)
	}
}

func TestIMESecondaryUserQualifiesEveryCommand(t *testing.T) {
	dev := newIMEFakeDevice()
	srv := &imeFakeServer{dev: dev, peerUID: 2000}
	m, _ := newTestIME(t, dev, srv)
	m.userID = 10
	ctx := context.Background()
	if err := m.Activate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	for _, c := range dev.calls {
		switch {
		case c[0] == "forward":
			if c[3] != "localabstract:fahis_ime_v1_10" {
				t.Errorf("forward %v", c)
			}
		case c[0] == "shell" || c[0] == "shellstdin":
			if i := slices.Index(c, "--user"); i < 0 || c[i+1] != "10" {
				t.Errorf("call without --user 10: %v", c)
			}
		}
	}
	want := []string{"shellstdin", "emulator-5554", "content", "write", "--user", "10", "--uri", imeTokenURI}
	if !slices.ContainsFunc(dev.calls, func(c []string) bool { return slices.Equal(c, want) }) {
		t.Fatalf("no qualified content write in %v", dev.calls)
	}
}

func TestIMETokenNeverInArgvOrErrors(t *testing.T) {
	dev := newIMEFakeDevice()
	srv := &imeFakeServer{dev: dev, peerUID: 2000}
	m, _ := newTestIME(t, dev, srv)
	ctx := context.Background()
	var errs []error
	errs = append(errs, m.Connect(ctx))
	_, err := m.Commit(ctx, "a", "x", false)
	errs = append(errs, err)
	// A wrong token and a refused provisioning produce errors; none may carry either token.
	wrong := bytes.Repeat([]byte{7}, imeTokenBytes)
	right := bytes.Repeat([]byte{9}, imeTokenBytes)
	errs = append(errs, m.connectWith(ctx, right, wrong))
	dev.provOut = "Error while accessing provider"
	errs = append(errs, m.Connect(ctx))
	dev.provOut = ""

	if len(dev.tokens) < 2 {
		t.Fatalf("tokens provisioned = %d", len(dev.tokens))
	}
	tokens := append(slices.Clone(dev.tokens), wrong)
	for _, tok := range tokens {
		forms := []string{
			string(tok), base64.StdEncoding.EncodeToString(tok), base64.RawStdEncoding.EncodeToString(tok),
			base64.URLEncoding.EncodeToString(tok), base64.RawURLEncoding.EncodeToString(tok),
			hex.EncodeToString(tok), strings.ToUpper(hex.EncodeToString(tok)),
		}
		for _, c := range dev.calls {
			for _, a := range c {
				for _, f := range forms {
					if strings.Contains(a, f) {
						t.Fatalf("token form in argv %v", c)
					}
				}
			}
		}
		for _, e := range errs {
			if e == nil {
				continue
			}
			for _, f := range forms {
				if strings.Contains(e.Error(), f) {
					t.Fatalf("token in error %q", e)
				}
			}
		}
	}
	// Exactly 32 bytes were provisioned each time, and each token was fresh.
	for i, tok := range dev.tokens {
		if len(tok) != imeTokenBytes {
			t.Fatalf("token %d has %d bytes", i, len(tok))
		}
		for j := 0; j < i; j++ {
			if bytes.Equal(tok, dev.tokens[j]) {
				t.Fatal("token reused")
			}
		}
	}
}

func TestIMEWrongTokenPolicyDenied(t *testing.T) {
	dev := newIMEFakeDevice()
	srv := &imeFakeServer{dev: dev, peerUID: 2000}
	m, _ := newTestIME(t, dev, srv)
	ctx := context.Background()
	err := m.connectWith(ctx, bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32))
	imeWantCode(t, err, errcode.PolicyDenied, errcode.NotStarted)
	if len(dev.forwards) != 0 {
		t.Fatalf("forward left behind: %v", dev.forwards)
	}
	// A token is single use: authenticating twice with the same token fails the second time.
	tok := bytes.Repeat([]byte{3}, 32)
	if err := m.connectWith(ctx, tok, tok); err != nil {
		t.Fatal(err)
	}
	m.conn, m.local = nil, ""
	imeWantCode(t, m.connectWith(ctx, nil, tok), errcode.PolicyDenied, errcode.NotStarted)
}

func TestIMEProvisioningRefused(t *testing.T) {
	dev := newIMEFakeDevice()
	dev.provOut = "Error while accessing provider:dev.pinsay.fahis.ime.session\njava.lang.SecurityException"
	m, _ := newTestIME(t, dev, &imeFakeServer{dev: dev, peerUID: 2000})
	imeWantCode(t, m.Connect(context.Background()), errcode.DriverError, errcode.NotStarted)
}

func TestIMEUntrustedPeerIsNotSuccess(t *testing.T) {
	// The peer-credential check itself lives in the IME (HostTests.channelPeerCredentials). Here: a channel the
	// IME closes before authenticating is never treated as connected.
	dev := newIMEFakeDevice()
	srv := &imeFakeServer{dev: dev, peerUID: 10123}
	m, _ := newTestIME(t, dev, srv)
	err := m.Connect(context.Background())
	imeWantCode(t, err, errcode.DriverError, errcode.NotStarted)
	if srv.connCount() < 2 {
		t.Fatalf("connection attempts = %d, want retries until imeBindWait ends", srv.connCount())
	}
	if len(dev.tokens) != srv.connCount() {
		t.Fatalf("each attempt must use a fresh token; provisioned %d for %d attempts", len(dev.tokens), srv.connCount())
	}
	if len(dev.forwards) != 0 {
		t.Fatalf("forwards left: %v", dev.forwards)
	}
	if _, err := m.Commit(context.Background(), "a", "x", false); err == nil {
		t.Fatal("commit without a channel succeeded")
	}
}

// A reconnect inside a step gives up before the step's own time limit, so the user reads the real error.
func TestIMECommitReconnectGivesUpEarly(t *testing.T) {
	dev := newIMEFakeDevice()
	srv := &imeFakeServer{dev: dev, peerUID: 2000}
	m, clk := newTestIME(t, dev, srv)
	if err := m.Connect(context.Background()); err != nil {
		t.Fatal(err)
	}
	m.dial = func(context.Context, string) (net.Conn, error) { // the keyboard stopped answering
		c, s := net.Pipe()
		_ = s.Close()
		return c, nil
	}
	clk.add(imeIdleReconnect + time.Second)
	start := clk.now()
	_, err := m.Commit(context.Background(), "a", "x", false)
	imeWantCode(t, err, errcode.DriverError, errcode.NotStarted)
	if took := clk.now().Sub(start); took > imeReconnectWait+time.Second {
		t.Fatalf("the reconnect took %s, want about %s", took, imeReconnectWait)
	}
}

func TestIMEConnectRetriesUntilServiceBound(t *testing.T) {
	dev := newIMEFakeDevice()
	// A device that has just booted took more than 2 s to start the IME after its first install.
	srv := &imeFakeServer{dev: dev, peerUID: 2000, dropBefore: 20}
	m, _ := newTestIME(t, dev, srv)
	if err := m.Connect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if srv.connCount() != 21 {
		t.Fatalf("attempts = %d", srv.connCount())
	}
}

// While the app in front does not respond, Android never starts the keyboard's service, however long Fahis waits. Connect
// then leaves it pending, and the first commit, with the app under test in front, connects.
func TestIMECommitConnectsPendingIME(t *testing.T) {
	dev := newIMEFakeDevice()
	srv := &imeFakeServer{dev: dev, peerUID: 2000, dropBefore: 1 << 30}
	m, clk := newTestIME(t, dev, srv)
	ctx := context.Background()
	imeWantCode(t, m.Connect(ctx), errcode.DriverError, errcode.NotStarted)
	if !m.Pending() {
		t.Fatal("an IME whose service did not answer is not pending")
	}

	start := clk.now()
	_, err := m.Commit(ctx, "a", "x", false)
	imeWantCode(t, err, errcode.DriverError, errcode.NotStarted)
	if took := clk.now().Sub(start); took > imeLateBindWait+time.Second {
		t.Fatalf("the late connect took %s, want about %s", took, imeLateBindWait)
	}
	if !m.Pending() || m.Ready(ctx) == nil {
		t.Fatal("a late connect that failed must stay pending and Ready must report it")
	}

	srv.mu.Lock()
	srv.dropBefore = 2
	srv.mu.Unlock()
	if n, err := m.Commit(ctx, "b", "سر", false); err != nil || n != 2 {
		t.Fatalf("Commit = %d, %v", n, err)
	}
	if m.Pending() || m.Ready(ctx) != nil {
		t.Fatal("still pending after it connected")
	}
	if got := srv.commands(); len(got) != 1 || got[0].ID != "b" {
		t.Fatalf("commands = %+v", got)
	}
}

// A step that ends during the late connect does not lose the keyboard: the next step connects.
func TestIMELateConnectInterruptedStaysPending(t *testing.T) {
	dev := newIMEFakeDevice()
	srv := &imeFakeServer{dev: dev, peerUID: 2000, dropBefore: 1 << 30}
	m, _ := newTestIME(t, dev, srv)
	if err := m.Connect(context.Background()); err == nil || !m.Pending() {
		t.Fatalf("Connect = %v, want a pending IME", err)
	}
	dial := m.dial
	ctx, cancel := context.WithCancel(context.Background())
	m.dial = func(context.Context, string) (net.Conn, error) { cancel(); return nil, context.Canceled }
	if _, err := m.Commit(ctx, "a", "x", false); err == nil || !m.Pending() {
		t.Fatalf("Commit = %v, pending = %v, want an error and a pending IME", err, m.Pending())
	}
	m.dial = dial
	srv.mu.Lock()
	srv.dropBefore = 0
	srv.mu.Unlock()
	if err := m.Ready(context.Background()); err != nil || m.Pending() {
		t.Fatalf("Ready = %v, pending = %v", err, m.Pending())
	}
	if _, err := m.Commit(context.Background(), "b", "x", false); err != nil {
		t.Fatal(err)
	}
}

// Only a service that does not answer is pending: a refusal is final, and a closed IME is never connected again.
func TestIMENotPending(t *testing.T) {
	dev := newIMEFakeDevice()
	dev.provOut = "java.lang.SecurityException"
	m, _ := newTestIME(t, dev, &imeFakeServer{dev: dev, peerUID: 2000})
	if err := m.Connect(context.Background()); err == nil || m.Pending() {
		t.Fatalf("err = %v, pending = %v", err, m.Pending())
	}

	dev = newIMEFakeDevice()
	m, _ = newTestIME(t, dev, &imeFakeServer{dev: dev, peerUID: 2000, dropBefore: 1 << 30})
	if err := m.Connect(context.Background()); err == nil || !m.Pending() {
		t.Fatalf("err = %v, pending = %v", err, m.Pending())
	}
	if err := m.Close(context.Background()); err != nil || m.Pending() {
		t.Fatalf("after Close: err = %v, pending = %v", err, m.Pending())
	}
	if m.Ready(context.Background()) == nil {
		t.Fatal("a closed IME is ready")
	}
}

func TestIMEUnsupportedReplace(t *testing.T) {
	dev := newIMEFakeDevice()
	srv := &imeFakeServer{dev: dev, peerUID: 2000, behave: func(c imeCommand) (*imeResponse, bool) {
		if c.Replace {
			return &imeResponse{ID: c.ID, Status: imeStatusUnsupported}, false
		}
		return &imeResponse{ID: c.ID, Status: imeStatusOK, CodePoints: len([]rune(c.Text))}, false
	}}
	m, _ := newTestIME(t, dev, srv)
	ctx := context.Background()
	if err := m.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	_, err := m.Commit(ctx, "r1", imeArabic, true)
	imeWantCode(t, err, errcode.InputVerificationUnavailable, errcode.NotStarted)
	// The channel stays usable after a clean refusal.
	if cp, err := m.Commit(ctx, "r2", "x", false); err != nil || cp != 1 {
		t.Fatalf("append after unsupported = %d, %v", cp, err)
	}
}

func TestIMENoEditor(t *testing.T) {
	dev := newIMEFakeDevice()
	srv := &imeFakeServer{dev: dev, peerUID: 2000, behave: func(c imeCommand) (*imeResponse, bool) {
		return &imeResponse{ID: c.ID, Status: imeStatusNoEditor}, false
	}}
	m, _ := newTestIME(t, dev, srv)
	ctx := context.Background()
	if err := m.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	_, err := m.Commit(ctx, "r1", "x", false)
	imeWantCode(t, err, errcode.PreconditionFailed, errcode.NotStarted)
}

func TestIMELostAckIsUncertainAndNeverResent(t *testing.T) {
	for name, behave := range map[string]func(c imeCommand) (*imeResponse, bool){
		"closed":   func(imeCommand) (*imeResponse, bool) { return nil, false },
		"wrong id": func(c imeCommand) (*imeResponse, bool) { return &imeResponse{ID: "other", Status: imeStatusOK}, false },
		"error":    func(c imeCommand) (*imeResponse, bool) { return &imeResponse{ID: c.ID, Status: imeStatusError}, false },
		"count differs": func(c imeCommand) (*imeResponse, bool) {
			return &imeResponse{ID: c.ID, Status: imeStatusOK, CodePoints: 1}, false
		},
	} {
		t.Run(name, func(t *testing.T) {
			dev := newIMEFakeDevice()
			srv := &imeFakeServer{dev: dev, peerUID: 2000, behave: behave}
			m, _ := newTestIME(t, dev, srv)
			ctx := context.Background()
			if err := m.Connect(ctx); err != nil {
				t.Fatal(err)
			}
			_, err := m.Commit(ctx, "r1", imeArabic, true)
			imeWantCode(t, err, errcode.UncertainOutcome, errcode.Unknown)
			time.Sleep(20 * time.Millisecond)
			if n := len(srv.commands()); n != 1 {
				t.Fatalf("commands sent = %d, want exactly 1", n)
			}
			if m.conn != nil || len(dev.forwards) != 0 {
				t.Fatal("channel kept after an uncertain outcome")
			}
		})
	}
}

func TestIMEAckTimeoutIsUncertain(t *testing.T) {
	dev := newIMEFakeDevice()
	srv := &imeFakeServer{dev: dev, peerUID: 2000, behave: func(imeCommand) (*imeResponse, bool) { return nil, true }}
	m, _ := newTestIME(t, dev, srv)
	if err := m.Connect(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, err := m.Commit(ctx, "r1", "x", false)
	imeWantCode(t, err, errcode.UncertainOutcome, errcode.Unknown)
	if n := len(srv.commands()); n != 1 {
		t.Fatalf("commands sent = %d", n)
	}
}

func TestIMECommitValidationSendsNothing(t *testing.T) {
	dev := newIMEFakeDevice()
	srv := &imeFakeServer{dev: dev, peerUID: 2000}
	m, _ := newTestIME(t, dev, srv)
	ctx := context.Background()
	if err := m.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ id, text string }{
		{"", "x"}, {"has space", "x"}, {strings.Repeat("a", 65), "x"}, {"ok", "\xff"},
		{"ok", strings.Repeat("a", imeMaxTextBytes+1)}, {"ok", strings.Repeat("\x01", imeMaxTextBytes)},
	} {
		_, err := m.Commit(ctx, c.id, c.text, false)
		imeWantCode(t, err, errcode.InvalidInput, errcode.NotStarted)
	}
	if n := len(srv.commands()); n != 0 {
		t.Fatalf("commands sent = %d", n)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err := m.Commit(cancelled, "ok", "x", false)
	imeWantCode(t, err, errcode.ActionTimeout, errcode.NotStarted)
	if n := len(srv.commands()); n != 0 {
		t.Fatalf("commands sent after cancel = %d", n)
	}
}

func TestIMEIdleReconnectsBeforeSending(t *testing.T) {
	dev := newIMEFakeDevice()
	srv := &imeFakeServer{dev: dev, peerUID: 2000}
	m, clk := newTestIME(t, dev, srv)
	ctx := context.Background()
	if err := m.Connect(ctx); err != nil {
		t.Fatal(err)
	}
	clk.add(imeIdleReconnect + time.Second)
	if _, err := m.Commit(ctx, "r1", "x", false); err != nil {
		t.Fatal(err)
	}
	if len(dev.tokens) != 2 || srv.connCount() != 2 {
		t.Fatalf("tokens %d, connections %d; want a fresh token and channel", len(dev.tokens), srv.connCount())
	}
	if len(dev.forwards) != 1 {
		t.Fatalf("forwards = %v, want only the new one", dev.forwards)
	}
}

// ---- activation, restore, recovery ----

func TestIMEActivateRecordsBeforeChangeAndRestores(t *testing.T) {
	dev := newIMEFakeDevice()
	m, _ := newTestIME(t, dev, nil)
	path, err := imeRecordPath(m.recoveryDir, m.serial, m.userID)
	if err != nil {
		t.Fatal(err)
	}
	checked := false
	dev.onShell = func(args []string) {
		if len(args) > 1 && args[0] == "ime" && (args[1] == "enable" || args[1] == "set") {
			st, err := os.Stat(path)
			if err != nil {
				t.Errorf("record missing when %v ran: %v", args, err)
				return
			}
			if runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
				t.Errorf("record mode = %v, want 0600", st.Mode().Perm())
			}
			checked = true
		}
	}
	ctx := context.Background()
	if err := m.Activate(ctx); err != nil {
		t.Fatal(err)
	}
	if !checked || !sameIME(dev.def, IMEService) {
		t.Fatalf("activation: checked %v, default %q", checked, dev.def)
	}
	rec, err := readIMERecord(path)
	if err != nil {
		t.Fatal(err)
	}
	if rec.PreviousDefault != "com.google.android.inputmethod.latin/com.android.inputmethod.latin.LatinIME" ||
		len(rec.PreviousEnabled) != 1 || rec.Serial != "emulator-5554" {
		t.Fatalf("record = %+v", rec)
	}
	dev.onShell = nil
	// A second Activate (e.g. after a crash before Restore) keeps the original record.
	if err := m.Activate(ctx); err != nil {
		t.Fatal(err)
	}
	if rec2, _ := readIMERecord(path); rec2.PreviousDefault != rec.PreviousDefault {
		t.Fatalf("record overwritten: %+v", rec2)
	}
	if err := m.Restore(ctx); err != nil {
		t.Fatal(err)
	}
	if dev.def != rec.PreviousDefault || containsIME(dev.enabled, IMEService) {
		t.Fatalf("after restore: default %q, enabled %v", dev.def, dev.enabled)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("record not deleted: %v", err)
	}
	if err := m.Restore(ctx); err != nil {
		t.Fatalf("restore without record: %v", err)
	}
}

func TestIMERestoreKeepsPreviouslyEnabledFahis(t *testing.T) {
	dev := newIMEFakeDevice()
	dev.enabled = append(dev.enabled, IMEService)
	m, _ := newTestIME(t, dev, nil)
	ctx := context.Background()
	if err := m.Activate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.Restore(ctx); err != nil {
		t.Fatal(err)
	}
	if !containsIME(dev.enabled, IMEService) {
		t.Fatal("restore disabled an IME the user had enabled")
	}
}

func TestIMERestoreFailureKeepsRecord(t *testing.T) {
	dev := newIMEFakeDevice()
	m, _ := newTestIME(t, dev, nil)
	ctx := context.Background()
	if err := m.Activate(ctx); err != nil {
		t.Fatal(err)
	}
	dev.offline = true
	if err := m.Restore(ctx); err == nil {
		t.Fatal("restore on an offline device succeeded")
	}
	path, _ := imeRecordPath(m.recoveryDir, m.serial, m.userID)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("record lost after failed restore: %v", err)
	}
}

func TestIMERecordOfAnotherUserIsRefused(t *testing.T) {
	ctx := context.Background()
	for _, rec := range []string{
		`{"v":1,"serial":"emulator-5554","userId":0,"previousDefault":"a/.B","previousEnabled":["a/.B"],"recordedAt":""}`,
		`{"v":1,"serial":"other-device","userId":10,"previousDefault":"a/.B","previousEnabled":["a/.B"],"recordedAt":""}`,
	} {
		dev := newIMEFakeDevice()
		m := NewIME(dev, "emulator-5554", 10, t.TempDir())
		path, err := imeRecordPath(m.recoveryDir, m.serial, m.userID)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(m.recoveryDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(rec), 0o600); err != nil {
			t.Fatal(err)
		}
		before := dev.def
		imeWantCode(t, m.Activate(ctx), errcode.PolicyDenied, errcode.NotStarted)
		imeWantCode(t, m.Restore(ctx), errcode.PolicyDenied, errcode.NotStarted)
		if len(dev.calls) != 0 || dev.def != before {
			t.Fatalf("a refused record still changed the device: calls %v", dev.calls)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != rec {
			t.Fatalf("refused record changed or deleted: %v", err)
		}
	}
}

// RecoverIMEFor (ported from the former global RecoverIME tests, T70g): each device's records are recovered only
// when that serial is named; an unreachable device keeps its record; malformed or misnamed records of the named
// serial are reported and kept, while those of other serials are skipped without an error.
func TestRecoverIMEFor(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	devA := newIMEFakeDevice()
	mA := NewIME(devA, "emulator-5554", 0, dir)
	if err := mA.Activate(ctx); err != nil {
		t.Fatal(err)
	}
	devB := newIMEFakeDevice()
	mB := NewIME(devB, "192.168.1.5:5555", 10, dir)
	if err := mB.Activate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "192.168.1.5%3A5555-u10.json")); err != nil {
		t.Fatalf("escaped record name: %v", err)
	}
	// One adb serves both serials in reality; route by serial here.
	adb := &imeSerialRouter{devs: map[string]*imeFakeDevice{"emulator-5554": devA, "192.168.1.5:5555": devB}}
	devB.offline = true
	if err := RecoverIMEFor(ctx, adb, dir, "192.168.1.5:5555"); err == nil {
		t.Fatal("offline device reported recovered")
	}
	if err := RecoverIMEFor(ctx, adb, dir, "emulator-5554"); err != nil {
		t.Fatalf("an unreachable other device failed this device's recovery: %v", err)
	}
	if sameIME(devA.def, IMEService) || containsIME(devA.enabled, IMEService) {
		t.Fatalf("device A not restored: %q %v", devA.def, devA.enabled)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "192.168.1.5%3A5555-u10.json" {
		t.Fatalf("records left = %v, want only the offline device's", entries)
	}
	devB.offline = false
	if err := RecoverIMEFor(ctx, adb, dir, "192.168.1.5:5555"); err != nil {
		t.Fatal(err)
	}
	if sameIME(devB.def, IMEService) {
		t.Fatal("device B not restored")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("records left: %v", entries)
	}
	if err := RecoverIMEFor(ctx, adb, filepath.Join(dir, "missing"), "emulator-5554"); err != nil {
		t.Fatalf("missing dir: %v", err)
	}
	// A malformed or misnamed record of the named serial is reported and kept, never guessed at.
	_ = os.WriteFile(filepath.Join(dir, "emulator-5554-u0.json"), []byte(`{"v":1,"serial":"other","userId":0,"previousDefault":"","previousEnabled":[],"recordedAt":""}`), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "emulator-5554-u10.json"), []byte(`{"v":1,"serial":"emulator-5554","extra":1}`), 0o600)
	devA.calls = nil
	if err := RecoverIMEFor(ctx, adb, dir, "emulator-5554"); err == nil {
		t.Fatal("bad records accepted")
	}
	if len(devA.calls) != 0 {
		t.Fatalf("a bad record drove adb: %v", devA.calls)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Fatalf("bad records removed: %v", entries)
	}
	// The same bad records do not concern any other serial: skipped by file name, no error.
	if err := RecoverIMEFor(ctx, adb, dir, "192.168.1.5:5555"); err != nil {
		t.Fatalf("another serial's bad records failed this recovery: %v", err)
	}
}

func TestIMERecordOf(t *testing.T) {
	for name, want := range map[string]bool{
		"a-u0.json":    true,
		"a-u10.json":   true,
		"a-u1-u0.json": false, // serial "a-u1"
		"a-u.json":     false,
		"a-ux.json":    false,
		"a-u0.json.x":  false,
		"ab-u0.json":   false,
		"x.json":       false,
	} {
		if got := imeRecordOf(name, "a-u"); got != want {
			t.Errorf("imeRecordOf(%q) = %v, want %v", name, got, want)
		}
	}
}

type imeSerialRouter struct{ devs map[string]*imeFakeDevice }

func (r *imeSerialRouter) Shell(ctx context.Context, s string, args ...string) ([]byte, error) {
	return r.devs[s].Shell(ctx, s, args...)
}
func (r *imeSerialRouter) ShellStdin(ctx context.Context, s string, in io.Reader, args ...string) ([]byte, error) {
	return r.devs[s].ShellStdin(ctx, s, in, args...)
}
func (r *imeSerialRouter) Forward(ctx context.Context, s, l, rem string) error {
	return r.devs[s].Forward(ctx, s, l, rem)
}
func (r *imeSerialRouter) RemoveForward(ctx context.Context, s, l string) error {
	return r.devs[s].RemoveForward(ctx, s, l)
}
func (r *imeSerialRouter) Install(ctx context.Context, s, apk string, rep, g bool) error {
	return r.devs[s].Install(ctx, s, apk, rep, g)
}

func TestIMERecordName(t *testing.T) {
	type key struct {
		serial string
		user   int
	}
	for in, want := range map[key]string{
		{"emulator-5554", 0}:     "emulator-5554-u0.json",
		{"emulator-5554", 10}:    "emulator-5554-u10.json",
		{"192.168.1.5:5555", 10}: "192.168.1.5%3A5555-u10.json",
		{"a/b\\c", 0}:            "a%2Fb%5Cc-u0.json",
		{"adb-X._adb-tls", 0}:    "adb-X._adb-tls-u0.json",
	} {
		got, err := imeRecordName(in.serial, in.user)
		if err != nil || got != want {
			t.Errorf("imeRecordName(%q, %d) = %q, %v; want %q", in.serial, in.user, got, err, want)
		}
	}
	for _, bad := range []string{"", ".", "..", strings.Repeat("a", 201)} {
		if _, err := imeRecordName(bad, 0); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if _, err := imeRecordName("emulator-5554", -1); err == nil {
		t.Error("accepted user -1")
	}
}

func TestIMEEnsure(t *testing.T) {
	ctx := context.Background()
	apk := filepath.Join(t.TempDir(), "fahis-ime.apk")
	if err := os.WriteFile(apk, []byte("apk bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	dev := newIMEFakeDevice()
	m, _ := newTestIME(t, dev, nil)
	if err := m.Ensure(ctx, apk); err != nil {
		t.Fatal(err)
	}
	if dev.installs != 1 {
		t.Fatalf("installs = %d", dev.installs)
	}
	if err := m.Ensure(ctx, apk); err != nil || dev.installs != 1 {
		t.Fatalf("same APK reinstalled: %d, %v", dev.installs, err)
	}
	if err := os.WriteFile(apk, []byte("new apk bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	dev.installEr = errors.New("adb: failed to install: Failure [INSTALL_FAILED_UPDATE_INCOMPATIBLE: signatures do not match]")
	if err := m.Ensure(ctx, apk); err != nil || dev.installs != 2 {
		t.Fatalf("signature mismatch: %d, %v", dev.installs, err)
	}
	if !slices.ContainsFunc(dev.calls, func(c []string) bool {
		return slices.Equal(c, []string{"shell", "emulator-5554", "pm", "uninstall", IMEPackage})
	}) {
		t.Fatal("old IME not uninstalled")
	}
	dev.all = dev.all[:1] // the input method manager never lists the IME
	err := m.Ensure(ctx, apk)
	imeWantCode(t, err, errcode.DriverError, errcode.NotStarted)
	imeWantCode(t, m.Ensure(ctx, filepath.Join(t.TempDir(), "missing.apk")), errcode.DriverError, errcode.NotStarted)
}

func TestIMEComponentNames(t *testing.T) {
	if !sameIME("dev.pinsay.fahis.ime/.FahisInputMethodService", "dev.pinsay.fahis.ime/dev.pinsay.fahis.ime.FahisInputMethodService") {
		t.Fatal("short and long forms differ")
	}
	if sameIME("", "") || sameIME("a/.B", "a/.C") {
		t.Fatal("unexpected match")
	}
}

func TestRecoverIMEForTouchesOnlyTheNamedSerial(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	devA := newIMEFakeDevice()
	if err := NewIME(devA, "emulator-5580", 0, dir).Activate(ctx); err != nil {
		t.Fatal(err)
	}
	devB := newIMEFakeDevice()
	if err := NewIME(devB, "emulator-5554", 0, dir).Activate(ctx); err != nil {
		t.Fatal(err)
	}
	devA.calls, devB.calls = nil, nil
	// A malformed record of another serial (and one with the selected serial only as a prefix) is skipped.
	_ = os.WriteFile(filepath.Join(dir, "emulator-5554-u10.json"), []byte(`{not json`), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "emulator-5580-u1-u0.json"), []byte(`{not json`), 0o600)
	adb := &imeSerialRouter{devs: map[string]*imeFakeDevice{"emulator-5580": devA, "emulator-5554": devB}}
	if err := RecoverIMEFor(ctx, adb, dir, "emulator-5580"); err != nil {
		t.Fatal(err)
	}
	if len(devA.calls) == 0 || sameIME(devA.def, IMEService) {
		t.Fatalf("selected device not recovered: calls %v def %q", devA.calls, devA.def)
	}
	if len(devB.calls) != 0 || !sameIME(devB.def, IMEService) {
		t.Fatalf("another serial was touched: calls %v def %q", devB.calls, devB.def)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 3 || entries[0].Name() != "emulator-5554-u0.json" {
		t.Fatalf("records left = %v, want emulator-5554's two and the emulator-5580-u1 one", entries)
	}
	if err := RecoverIMEFor(ctx, adb, dir, ""); err == nil {
		t.Fatal("empty serial accepted")
	}
}
