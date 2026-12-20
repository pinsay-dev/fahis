package tizen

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
	"strconv"
	"strings"
	"sync"
	"testing"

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

// fakeTV serves /json/list and a CDP WebSocket answering the calls webtv.New probes with:
// Runtime.evaluate("1+1") -> 2; every other method -> an empty result (present).
// When noPages is set /json/list is empty.
func fakeTV(t *testing.T, noPages bool) *httptest.Server {
	t.Helper()
	if noPages {
		return fakeTVPages(t, nil)
	}
	return fakeTVPages(t, []string{"file:///opt/usr/globalapps/FahisDemo0/res/wgt/index.html"})
}

var tvHits sync.Map // *httptest.Server -> last WebSocket path

func srvHits(s *httptest.Server) string { v, _ := tvHits.Load(s); p, _ := v.(string); return p }

// fakeTVPages serves one page target per URL, page i at /devtools/page/<i+1>.
func fakeTVPages(t *testing.T, urls []string) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/json/list":
			list := []map[string]string{}
			for i, u := range urls {
				list = append(list, map[string]string{
					"id": strconv.Itoa(i + 1), "type": "page", "title": "Fahis", "url": u,
					"webSocketDebuggerUrl": "ws://" + srv.Listener.Addr().String() + "/devtools/page/" + strconv.Itoa(i+1),
				})
			}
			_ = json.NewEncoder(w).Encode(list)
		case "/devtools/page/1", "/devtools/page/2":
			tvHits.Store(srv, r.URL.Path)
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
	t.Cleanup(srv.Close)
	return srv
}

func portOf(t *testing.T, srv *httptest.Server) int {
	t.Helper()
	_, p, _ := net.SplitHostPort(srv.Listener.Addr().String())
	n, _ := strconv.Atoi(p)
	return n
}

func sessionRunner(t *testing.T) *fakeRunner {
	return &fakeRunner{reply: func(c call) (string, string, error) {
		if len(c.Args) >= 5 && c.Args[4] == "debug" {
			return fixture(t, "debug_launch.txt"), "", nil
		}
		return "", "", nil
	}}
}

func forwardCalls(calls []call) (add, remove int) {
	for _, c := range calls {
		s := strings.Join(c.Args, " ")
		switch {
		case strings.Contains(s, "forward --remove"):
			remove++
		case strings.Contains(s, "forward tcp:"):
			add++
		}
	}
	return
}

func TestConnectEndToEnd(t *testing.T) {
	srv := fakeTV(t, false)
	local := portOf(t, srv)
	r := sessionRunner(t)
	ctx := context.Background()
	s, err := Connect(ctx, testCLI(r), testSerial, testApp, local)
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
	want := []call{
		{fakePath("sdb"), []string{"-s", testSerial, "shell", "0", "debug", "FahisDemo0.demoweb"}},
		{fakePath("sdb"), []string{"-s", testSerial, "forward", "tcp:" + strconv.Itoa(local), "tcp:34567"}},
	}
	if got := r.got(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("before close\n got %v\nwant %v", got, want)
	}
	if err := s.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(ctx); err != nil {
		t.Fatalf("second close: %v", err)
	}
	add, remove := forwardCalls(r.got())
	if add != 1 || remove != 1 {
		t.Fatalf("forward add=%d remove=%d: %v", add, remove, r.got())
	}
	last := r.got()[len(r.got())-1]
	if fmt.Sprint(last.Args) != fmt.Sprint([]string{"-s", testSerial, "forward", "--remove", "tcp:" + strconv.Itoa(local)}) {
		t.Fatalf("last call %v", last)
	}
}

func TestConnectRemovesForwardWhenCDPFails(t *testing.T) {
	srv := fakeTV(t, true) // no debuggable page
	local := portOf(t, srv)
	r := sessionRunner(t)
	s, err := Connect(context.Background(), testCLI(r), testSerial, testApp, local)
	if s != nil || errcode.CodeOf(err) != errcode.PrerequisiteMissing {
		t.Fatalf("s=%v err=%v", s, err)
	}
	add, remove := forwardCalls(r.got())
	if add != 1 || remove != 1 {
		t.Fatalf("forward add=%d remove=%d: %v", add, remove, r.got())
	}
}

func TestConnectNoForwardWhenDebugLaunchFails(t *testing.T) {
	r := &fakeRunner{reply: replyWith(fixture(t, "debug_launch_noport.txt"))}
	_, err := Connect(context.Background(), testCLI(r), testSerial, testApp, 9222)
	wantCode(t, err, errcode.DriverError)
	if add, remove := forwardCalls(r.got()); add != 0 || remove != 0 || len(r.got()) != 1 {
		t.Fatalf("calls %v", r.got())
	}
}

func TestConnectRejectsBadLocalPort(t *testing.T) {
	r := sessionRunner(t)
	_, err := Connect(context.Background(), testCLI(r), testSerial, testApp, 0)
	wantCode(t, err, errcode.InvalidInput)
	if len(r.got()) != 0 {
		t.Fatalf("calls %v", r.got())
	}
}
