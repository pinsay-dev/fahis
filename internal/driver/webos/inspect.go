package webos

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const (
	inspectReadCap     = 64 << 10
	inspectStderrCap   = 4 << 10
	defaultInspectWait = 30 * time.Second
	inspectStopGrace   = 5 * time.Second
	inspectStopKill    = 4 * time.Second
)

var targetIDRE = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

// Inspector is a running ares-inspect process that tunnels the TV's web inspector to a local port.
type Inspector struct {
	// BaseURL is the local inspector base URL the process printed, e.g. http://localhost:9998.
	BaseURL string
	// TargetID is the page id named by the frontend URL the process printed, or "" when it named none.
	TargetID string

	cmd  *exec.Cmd
	pipe *os.File      // read end of the child's stdout
	done chan struct{} // closed when cmd.Wait returned
	once sync.Once
}

// capBuffer keeps the first n bytes written and drops the rest, so a chatty child never blocks.
type capBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
	n   int
}

func (b *capBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if room := b.n - b.buf.Len(); room > 0 {
		b.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

func (b *capBuffer) bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]byte(nil), b.buf.Bytes()...)
}

type inspectResult struct {
	url, targetID string
	err           error
}

// startInspector starts "ares-inspect -d <device> --app <appid>" and waits for the line carrying the local
// inspector URL (at most InspectTimeout, at most 64 KiB of output). The inspector chooses the local port and
// prints it; ares-inspect 3.2.6 has a hidden --host-port/-P option that Fahis does not use. The process stays
// running until Inspector.Stop. It is reached only through connect, which the exported Connect refuses
// while loopbackTunnelQualified is false.
func (c CLI) startInspector(ctx context.Context, device string, id driver.AppID) (*Inspector, error) {
	if err := checkDevice(device); err != nil {
		return nil, err
	}
	if err := checkAppID(id); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	bin, err := c.lookPath(toolInspect)
	if err != nil {
		return nil, err
	}
	prog, prefix, err := resolveLauncher(bin, runtime.GOOS, os.Stat)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(prog, append(prefix, "-d", device, "--app", string(id))...) //nolint:gosec // fixed tool, validated arguments
	cmd.WaitDelay = 2 * time.Second
	ownProcessGroup(cmd)
	stderr := &capBuffer{n: inspectStderrCap}
	cmd.Stderr = stderr
	// An os.File stdout is handed to the child as is: no copy goroutine in exec, so Wait returns when the
	// direct child exits even if a descendant keeps the pipe open. We read and close our end ourselves.
	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "ares-inspect could not start", err)
	}
	cmd.Stdout = pw
	if err := cmd.Start(); err != nil {
		_ = pr.Close()
		_ = pw.Close()
		return nil, errcode.Wrap(errcode.DriverError, "ares-inspect could not start", err)
	}
	_ = pw.Close()
	in := &Inspector{cmd: cmd, pipe: pr, done: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(in.done)
	}()
	res := make(chan inspectResult, 1)
	go func() {
		res <- scanInspectURL(pr)
		_, _ = io.Copy(io.Discard, pr) // keep draining so the child never blocks on a full pipe
	}()
	wait := c.InspectTimeout
	if wait <= 0 {
		wait = defaultInspectWait
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case r := <-res:
		if r.err != nil {
			in.Stop()
			if errcode.CodeOf(r.err) == errcode.DriverError {
				return nil, errcode.Wrap(errcode.DriverError, "ares-inspect ended before it printed an inspector URL: "+snippet(stderr.bytes()), r.err)
			}
			return nil, r.err
		}
		in.BaseURL, in.TargetID = r.url, r.targetID
		return in, nil
	case <-timer.C:
		in.Stop()
		return nil, errcode.New(errcode.ActionTimeout, "ares-inspect printed no inspector URL in time")
	case <-ctx.Done():
		in.Stop()
		return nil, ctx.Err()
	}
}

// scanInspectURL reads lines until one carries a valid local inspector URL.
func scanInspectURL(r io.Reader) inspectResult {
	lr := &io.LimitedReader{R: r, N: inspectReadCap}
	br := bufio.NewReaderSize(lr, 4096)
	for {
		line, err := br.ReadString('\n')
		if base, id, ok := parseInspectLine(line); ok {
			return inspectResult{url: base, targetID: id}
		}
		if err != nil {
			if lr.N <= 0 {
				return inspectResult{err: errcode.New(errcode.ResourceLimit, "ares-inspect printed 64 KiB without an inspector URL")}
			}
			return inspectResult{err: errcode.Wrap(errcode.DriverError, "ares-inspect output ended", err)}
		}
	}
}

// parseInspectLine returns the first http:// token of the line that is a whole, valid loopback URL: no
// userinfo, host localhost or 127.0.0.1, a numeric port in 1..65535, and the authority followed by "/", "?",
// "#" or the end. base is scheme://host:port; id is the page id the frontend URL names, if any.
func parseInspectLine(line string) (base, id string, ok bool) {
	for _, tok := range strings.Fields(line) {
		if !strings.HasPrefix(tok, "http://") {
			continue
		}
		u, err := url.Parse(tok)
		if err != nil || u.User != nil || u.Opaque != "" {
			continue
		}
		if h := u.Hostname(); h != "localhost" && h != "127.0.0.1" {
			continue
		}
		rest := tok[len("http://"):]
		auth := rest
		if i := strings.IndexAny(rest, "/?#"); i >= 0 {
			auth = rest[:i]
		}
		if auth != u.Host {
			continue
		}
		if p, err := strconv.Atoi(u.Port()); err != nil || p < 1 || p > 65535 || strings.TrimLeft(u.Port(), "0123456789") != "" {
			continue
		}
		return "http://" + u.Host, frontendTargetID(u), true
	}
	return "", "", false
}

// frontendTargetID extracts the page id from the vendor frontend URL
// (.../devtools/inspector.html?ws=localhost:<port>/devtools/page/<id>); "" when it names none.
func frontendTargetID(u *url.URL) string {
	const marker = "/devtools/page/"
	for _, cand := range []string{u.Query().Get("ws"), u.Query().Get("wss"), u.Path} {
		if _, after, found := strings.Cut(cand, marker); found && targetIDRE.MatchString(after) {
			return after
		}
	}
	return ""
}

// signalGroupFn is what Stop uses to signal the process group; tests replace it.
var signalGroupFn = signalGroup

// Stop ends the inspector and its descendants within 10 s whatever they do: SIGTERM to the process group,
// 5 s of grace, SIGKILL to the group, a final SIGKILL to the group once the child is reaped (for descendants),
// then the read end of the pipe is closed. When the child had already exited and been reaped before Stop
// was called, no signal is sent (its process group id may have been reused); only the pipe is closed.
// Stop is idempotent.
func (in *Inspector) Stop() {
	in.once.Do(func() {
		if in.cmd.Process == nil {
			return
		}
		select {
		case <-in.done:
			_ = in.pipe.Close()
			return
		default:
		}
		signalGroupFn(in.cmd, true)
		select {
		case <-in.done:
		case <-time.After(inspectStopGrace):
			signalGroupFn(in.cmd, false)
			select {
			case <-in.done:
			case <-time.After(inspectStopKill):
			}
		}
		signalGroupFn(in.cmd, false) // descendants that outlived the direct child
		_ = in.pipe.Close()
	})
}
