//go:build !windows

package qatizen

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// mcpClient speaks JSON-RPC to `fahis mcp` over stdio, as an MCP client does.
type mcpClient struct {
	t     *testing.T
	cmd   *exec.Cmd
	stdin io.WriteCloser
	lines chan map[string]any
	id    atomic.Int64
	req   atomic.Int64
}

// startMCP starts `fahis mcp --target tv [extra...]` in dir with env and initializes the session.
func startMCP(t *testing.T, dir string, env []string, extra ...string) *mcpClient {
	t.Helper()
	args := append([]string{"--lang", "en", "mcp", "--target", "tv"}, extra...)
	cmd := exec.Command(fahisBin(t), args...)
	cmd.Dir, cmd.Env = dir, env
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	c := &mcpClient{t: t, cmd: cmd, stdin: stdin, lines: make(chan map[string]any, 64)}
	t.Cleanup(c.close)
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 1<<20), 64<<20)
		for sc.Scan() {
			var m map[string]any
			if json.Unmarshal(sc.Bytes(), &m) == nil {
				c.lines <- m
			}
		}
		close(c.lines)
	}()
	c.rpc("initialize", map[string]any{"protocolVersion": "2025-11-25", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "qa-tizen", "version": "0"}})
	c.send(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	return c
}

func (c *mcpClient) close() {
	if c.cmd.Process != nil {
		_ = c.stdin.Close()
		done := make(chan struct{})
		go func() { _ = c.cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			_ = c.cmd.Process.Kill()
			<-done
		}
		c.cmd.Process = nil
	}
}

func (c *mcpClient) send(m map[string]any) {
	c.t.Helper()
	b, _ := json.Marshal(m)
	if _, err := c.stdin.Write(append(b, '\n')); err != nil {
		c.t.Fatalf("write to fahis mcp: %v", err)
	}
}

// rpc sends one request and returns its reply.
func (c *mcpClient) rpc(method string, params map[string]any) map[string]any {
	c.t.Helper()
	id := c.id.Add(1)
	c.send(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	deadline := time.After(2 * time.Minute)
	for {
		select {
		case m, ok := <-c.lines:
			if !ok {
				c.t.Fatalf("fahis mcp closed stdout before reply %d (%s)", id, method)
			}
			if fmt.Sprint(m["id"]) == fmt.Sprint(id) {
				return m
			}
		case <-deadline:
			c.t.Fatalf("no reply to %s within 2 minutes", method)
		}
	}
}

// reply is one tool result: the structuredContent envelope {ok, data, error{code, message}} (internal/mcp
// envelope.go), plus the raw JSON-RPC reply for messages.
type reply struct {
	OK      bool
	Data    map[string]any
	Code    string
	Message string
	Raw     string
}

// call calls tool with args. A mutating tool gets a fresh requestId when args has none.
func (c *mcpClient) call(tool string, args map[string]any) reply {
	c.t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	switch tool {
	case "start_session", "press_dpad", "execute_batch", "save_test":
		if _, ok := args["requestId"]; !ok {
			args["requestId"] = fmt.Sprintf("qa-%d", c.req.Add(1))
		}
	}
	m := c.rpc("tools/call", map[string]any{"name": tool, "arguments": args})
	r := reply{Raw: asJSON(m)}
	if e, ok := m["error"].(map[string]any); ok {
		r.Code, r.Message = "JSONRPC", fmt.Sprint(e["message"])
		return r
	}
	res, _ := m["result"].(map[string]any)
	sc, _ := res["structuredContent"].(map[string]any)
	if sc == nil {
		// Some servers only send the envelope as text content.
		if content, ok := res["content"].([]any); ok && len(content) > 0 {
			if first, ok := content[0].(map[string]any); ok {
				_ = json.Unmarshal([]byte(fmt.Sprint(first["text"])), &sc)
			}
		}
	}
	r.OK, _ = sc["ok"].(bool)
	r.Data, _ = sc["data"].(map[string]any)
	if e, ok := sc["error"].(map[string]any); ok {
		r.Code, r.Message = fmt.Sprint(e["code"]), fmt.Sprint(e["message"])
	}
	return r
}

// must calls tool and fails the test unless it succeeds.
func (c *mcpClient) must(tool string, args map[string]any) reply {
	c.t.Helper()
	r := c.call(tool, args)
	if !r.OK {
		c.t.Fatalf("%s %s: %s %s\n%s", tool, asJSON(args), r.Code, r.Message, r.Raw)
	}
	return r
}

// refused calls tool and fails the test unless it fails with code (and a message holding every want).
func (c *mcpClient) refused(tool string, args map[string]any, code string, want ...string) reply {
	c.t.Helper()
	r := c.call(tool, args)
	if r.OK || r.Code != code {
		c.t.Errorf("%s %s: ok=%v code %q, want %s\n%s", tool, asJSON(args), r.OK, r.Code, code, r.Raw)
	}
	for _, w := range want {
		if !strings.Contains(r.Message, w) {
			c.t.Errorf("%s: message %q lacks %q", tool, r.Message, w)
		}
	}
	return r
}

// start opens a session on target tv (launch false unless given) and returns its sessionId and reply.
func (c *mcpClient) start(args map[string]any) (string, reply) {
	c.t.Helper()
	a := map[string]any{"target": "tv"}
	for k, v := range args {
		a[k] = v
	}
	r := c.must("start_session", a)
	sid, _ := r.Data["sessionId"].(string)
	if sid == "" {
		c.t.Fatalf("start_session returned no sessionId: %s", r.Raw)
	}
	return sid, r
}

// rid is a predicate / target selector by resource id (the DOM id).
func rid(id string) map[string]any { return map[string]any{"resourceId": id} }

// target is an MCP action target by resource id.
func target(id string) map[string]any { return map[string]any{"selector": rid(id)} }

// textIs is a text predicate: exact text of resource id.
func textIs(id, expected string) map[string]any {
	return map[string]any{"kind": "text", "selector": rid(id), "expected": expected, "match": "exact"}
}

// waitText waits (MCP wait_for) until resource id shows expected, and fails the test otherwise.
func (c *mcpClient) waitText(sid, id, expected string) {
	c.t.Helper()
	r := c.call("wait_for", map[string]any{"sessionId": sid, "predicate": textIs(id, expected), "timeoutMs": 5000})
	if !r.OK {
		c.t.Errorf("wait_for %s = %q: %s %s", id, expected, r.Code, r.Message)
	}
}
