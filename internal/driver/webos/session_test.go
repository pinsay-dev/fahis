package webos

import (
	"bufio"
	"context"
	"crypto/sha1" //nolint:gosec // WebSocket handshake, not security
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// readFrame reads one masked client frame (final, <=64 KiB) and returns its payload.
func readFrame(br *bufio.Reader) ([]byte, error) {
	var h [2]byte
	if _, err := io.ReadFull(br, h[:]); err != nil {
		return nil, err
	}
	l := int(h[1] & 0x7F)
	if l == 126 {
		var b [2]byte
		if _, err := io.ReadFull(br, b[:]); err != nil {
			return nil, err
		}
		l = int(binary.BigEndian.Uint16(b[:]))
	}
	var mask [4]byte
	if _, err := io.ReadFull(br, mask[:]); err != nil {
		return nil, err
	}
	p := make([]byte, l)
	if _, err := io.ReadFull(br, p); err != nil {
		return nil, err
	}
	for i := range p {
		p[i] ^= mask[i%4]
	}
	return p, nil
}

func writeFrame(c net.Conn, payload []byte) {
	out := []byte{0x81}
	if len(payload) < 126 {
		out = append(out, byte(len(payload)))
	} else {
		out = append(out, 126, byte(len(payload)>>8), byte(len(payload)))
	}
	_, _ = c.Write(append(out, payload...))
}

type tvPage struct{ id, url string }

// fakeTV serves /json/list and a CDP WebSocket per page id answering the calls webtv.New probes with:
// Runtime.evaluate("1+1") -> 2; every other method -> an empty result (present). dialed records the ids
// that received a WebSocket upgrade.
type tvServer struct {
	*httptest.Server
	mu     sync.Mutex
	dialed []string
}

func (s *tvServer) dials() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.dialed...)
}

const demoPageURL = "file:///media/developer/apps/usr/palm/applications/dev.pinsay.fahis.demoweb/index.html"

func fakeTV(t *testing.T, noPages bool) *tvServer {
	if noPages {
		return fakeTVPages(t, nil)
	}
	return fakeTVPages(t, []tvPage{{"1", demoPageURL}})
}

func fakeTVPages(t *testing.T, pages []tvPage) *tvServer {
	t.Helper()
	ts := &tvServer{}
	ts.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/json/list":
			list := []map[string]string{}
			for _, p := range pages {
				list = append(list, map[string]string{
					"id": p.id, "type": "page", "title": "Fahis", "url": p.url,
					"webSocketDebuggerUrl": "ws://" + ts.Listener.Addr().String() + "/devtools/page/" + p.id,
				})
			}
			_ = json.NewEncoder(w).Encode(list)
		case strings.HasPrefix(r.URL.Path, "/devtools/page/"):
			ts.mu.Lock()
			ts.dialed = append(ts.dialed, strings.TrimPrefix(r.URL.Path, "/devtools/page/"))
			ts.mu.Unlock()
			hj, ok := w.(http.Hijacker)
			if !ok {
				return
			}
			c, rw, err := hj.Hijack()
			if err != nil {
				return
			}
			defer c.Close()
			sum := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + wsGUID)) //nolint:gosec
			_, _ = io.WriteString(c, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: "+base64.StdEncoding.EncodeToString(sum[:])+"\r\n\r\n")
			for {
				p, err := readFrame(rw.Reader)
				if err != nil {
					return
				}
				var req struct {
					ID     int64  `json:"id"`
					Method string `json:"method"`
				}
				if json.Unmarshal(p, &req) != nil {
					return
				}
				result := `{}`
				if req.Method == "Runtime.evaluate" {
					result = `{"result":{"type":"number","value":2}}`
				}
				writeFrame(c, []byte(fmt.Sprintf(`{"id":%d,"result":%s}`, req.ID, result)))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	return ts
}

func TestConnectEndToEnd(t *testing.T) {
	srv := fakeTV(t, false)
	c, argsFile := helperCLI(t, "delay", "http://"+srv.Listener.Addr().String(), 10*time.Second)
	// The helper prints http://127.0.0.1:<port>; the fake TV listens on exactly that.
	ctx := context.Background()
	s, err := connect(ctx, c, testDevice, testApp)
	if err != nil {
		t.Fatal(err)
	}
	caps, err := s.Driver.Capabilities(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if caps.Get(driver.CapDPad).Status != driver.StatusSupported || caps.Get(driver.CapScreenshot).Status != driver.StatusSupported || caps.Get(driver.CapTree).Status != driver.StatusSupported {
		t.Fatalf("caps %+v", caps)
	}
	args, _ := os.ReadFile(argsFile)
	if string(args) != "-d tv1 --app dev.pinsay.fahis.demoweb" {
		t.Fatalf("argv %q", args)
	}
	if err := s.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(ctx); err != nil {
		t.Fatalf("second close: %v", err)
	}
	if !processGone(t, argsFile) {
		t.Fatal("inspector still running after Close")
	}
}

func TestConnectStopsInspectorWhenCDPFails(t *testing.T) {
	srv := fakeTV(t, true) // no debuggable page
	c, argsFile := helperCLI(t, "delay", "http://"+srv.Listener.Addr().String(), 10*time.Second)
	s, err := connect(context.Background(), c, testDevice, testApp)
	if s != nil || errcode.CodeOf(err) != errcode.PrerequisiteMissing {
		t.Fatalf("s=%v err=%v", s, err)
	}
	if !processGone(t, argsFile) {
		t.Fatal("inspector still running after a failed Connect")
	}
}

func TestConnectInspectorFailureIsReturned(t *testing.T) {
	c, _ := helperCLI(t, "exit", "", 10*time.Second)
	s, err := connect(context.Background(), c, testDevice, testApp)
	if s != nil {
		t.Fatal("session returned")
	}
	wantCode(t, err, errcode.DriverError)
}

func TestStopKillsStubbornInspector(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the 5 s grace period")
	}
	if runtime.GOOS == "windows" {
		t.Skip("Windows Stop kills the inspector at once (proc_windows.go signalGroup has no SIGTERM grace period), so the 5 s grace assertion does not apply")
	}
	c, _ := helperCLI(t, "stubborn", "http://localhost:1234", 10*time.Second)
	in, err := c.startInspector(context.Background(), testDevice, testApp)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	in.Stop()
	d := time.Since(start)
	if runtime.GOOS == "windows" {
		// No SIGTERM on Windows: Stop kills at once, so there is no grace period to measure.
		if d > 9*time.Second {
			t.Fatalf("stop took %v", d)
		}
		select {
		case <-in.done:
		default:
			t.Fatal("inspector process still running after Stop")
		}
		return
	}
	if d < 4*time.Second || d > 9*time.Second {
		t.Fatalf("stop took %v", d)
	}
}

func TestConnectRefusesExposedTunnel(t *testing.T) {
	r := &fakeRunner{}
	c := CLI{Run: r, LookPath: func(name string) (string, error) {
		t.Errorf("LookPath(%s) called", name)
		return "", os.ErrNotExist
	}}
	s, err := Connect(context.Background(), c, testDevice, testApp)
	wantCode(t, err, errcode.PolicyDenied)
	if s != nil || len(r.got()) != 0 {
		t.Fatalf("session %v, commands %v", s, r.got())
	}
	if !strings.Contains(err.Error(), "ares-inspect 3.2.6 forwards the inspector on all network interfaces") {
		t.Fatalf("message: %v", err)
	}
	if loopbackTunnelQualified(ExpectedCLIVersion) || loopbackTunnelQualified("") {
		t.Fatal("a version is qualified")
	}
}

func TestConnectSelectsTheAppPage(t *testing.T) {
	other := "file:///media/developer/apps/usr/palm/applications/dev.other.app/index.html"
	srv := fakeTVPages(t, []tvPage{{"7", other}, {"8", demoPageURL}})
	c, argsFile := helperCLI(t, "delay", "http://"+srv.Listener.Addr().String(), 10*time.Second)
	s, err := connect(context.Background(), c, testDevice, testApp)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close(context.Background())
	if d := srv.dials(); len(d) != 1 || d[0] != "8" {
		t.Fatalf("dialed %v, want only page 8", d)
	}
	_ = argsFile
}

func TestConnectAppPageErrors(t *testing.T) {
	other := "file:///media/developer/apps/usr/palm/applications/dev.other.app/index.html"
	cases := []struct {
		name  string
		pages []tvPage
		want  errcode.Code
	}{
		{"no match", []tvPage{{"7", other}}, errcode.PrerequisiteMissing},
		{"two matches", []tvPage{{"7", demoPageURL}, {"8", demoPageURL}}, errcode.AmbiguousSelector},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := fakeTVPages(t, tc.pages)
			c, argsFile := helperCLI(t, "delay", "http://"+srv.Listener.Addr().String(), 10*time.Second)
			s, err := connect(context.Background(), c, testDevice, testApp)
			if s != nil {
				t.Fatal("session returned")
			}
			wantCode(t, err, tc.want)
			if len(srv.dials()) != 0 {
				t.Fatalf("dialed %v", srv.dials())
			}
			if !processGone(t, argsFile) {
				t.Fatal("inspector still running")
			}
		})
	}
}

func TestConnectInspectorNamedTargetMustMatch(t *testing.T) {
	srv := fakeTVPages(t, []tvPage{{"8", demoPageURL}})
	addr := srv.Listener.Addr().String()
	frontend := func(id string) string {
		return "http://" + addr + "/devtools/inspector.html?ws=" + addr + "/devtools/page/" + id
	}
	c, argsFile := helperCLI(t, "delay", frontend("9"), 10*time.Second)
	s, err := connect(context.Background(), c, testDevice, testApp)
	if s != nil {
		t.Fatal("session returned")
	}
	wantCode(t, err, errcode.DriverError)
	if len(srv.dials()) != 0 || !processGone(t, argsFile) {
		t.Fatalf("dialed %v", srv.dials())
	}
	c, _ = helperCLI(t, "delay", frontend("8"), 10*time.Second)
	s, err = connect(context.Background(), c, testDevice, testApp)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Close(context.Background())
	if d := srv.dials(); len(d) != 1 || d[0] != "8" {
		t.Fatalf("dialed %v", d)
	}
}
