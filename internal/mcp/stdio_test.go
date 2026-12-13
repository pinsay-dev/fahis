package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const (
	rpcInit     = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`
	rpcInited   = `{"jsonrpc":"2.0","method":"notifications/initialized"}`
	rpcToolList = `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`
)

// jsonLines parses stdout: every line must be a JSON-RPC 2.0 message.
func jsonLines(t *testing.T, out string) []map[string]any {
	t.Helper()
	var msgs []map[string]any
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		line := sc.Text()
		if strings.TrimSpace(line) == "" {
			t.Fatalf("blank line on stdout")
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil || m["jsonrpc"] != "2.0" {
			t.Fatalf("stdout line is not JSON-RPC: %q", line)
		}
		msgs = append(msgs, m)
	}
	return msgs
}

func TestServeStdioUsesStdioIdentityAndClosesSessions(t *testing.T) {
	dir := t.TempDir()
	op := newFakeOpener(listScene(3, 0))
	var stderr bytes.Buffer
	srv, err := New(Config{Config: testConfig(dir, "off"), Opener: op, Home: dir, Logger: &stderr})
	if err != nil {
		t.Fatal(err)
	}
	call := `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"start_session","arguments":{"requestId":"r","target":"tv"}}}`
	in := strings.Join([]string{rpcInit, rpcInited, rpcToolList, call}, "\n") + "\n"
	var out bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := srv.ServeStdio(ctx, strings.NewReader(in), &out); err != nil && err != io.EOF {
		t.Fatal(err)
	}
	msgs := jsonLines(t, out.String())
	if len(msgs) != 3 {
		t.Fatalf("%d messages on stdout: %s", len(msgs), out.String())
	}
	var started bool
	for _, m := range msgs {
		if m["id"] == float64(3) {
			sc := m["result"].(map[string]any)["structuredContent"].(map[string]any)
			started = sc["ok"] == true
		}
	}
	if !started {
		t.Fatalf("start_session over stdio failed: %s", out.String())
	}
	srv.reg.mu.Lock()
	for _, e := range srv.reg.active {
		if e.owner != "stdio" {
			t.Errorf("owner %q", e.owner)
		}
	}
	srv.reg.mu.Unlock()
	// Ending the stream closed the session; the warning went to the logger, not stdout.
	if op.last().closedCount() != 1 {
		t.Errorf("driver closed %d times at shutdown", op.last().closedCount())
	}
	if !strings.Contains(stderr.String(), "unicode IME not available") {
		t.Errorf("warning not logged to the logger: %q", stderr.String())
	}
	if strings.Contains(out.String(), "unicode IME") {
		t.Error("log text reached stdout")
	}
}

func TestStdioSmokeThroughFahisCommand(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the CLI")
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go toolchain not on PATH")
	}
	home := t.TempDir()
	bin := filepath.Join(t.TempDir(), "fahis")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.Command(goBin, "build", "-o", bin, "./cmd/fahis")
	build.Dir = filepath.Join("..", "..")
	if b, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, b)
	}
	cmd := exec.Command(bin, "mcp")
	cmd.Env = append(os.Environ(), "FAHIS_HOME="+home, "FAHIS_LANG=en")
	cmd.Dir = t.TempDir()
	cmd.Stdin = strings.NewReader(strings.Join([]string{rpcInit, rpcInited, rpcToolList}, "\n") + "\n")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("fahis mcp: %v\nstderr: %s", err, stderr.String())
		}
	case <-time.After(30 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("fahis mcp did not exit at end of input")
	}
	msgs := jsonLines(t, stdout.String())
	if len(msgs) != 2 {
		t.Fatalf("%d lines on stdout: %s", len(msgs), stdout.String())
	}
	// JSON-RPC does not order responses: match each reply to its request by id.
	byID := map[string]map[string]any{}
	for _, m := range msgs {
		byID[fmt.Sprint(m["id"])] = m
	}
	initMsg, ok := byID["1"]
	if !ok {
		t.Fatalf("no response to initialize (id 1): %s", stdout.String())
	}
	init, ok := initMsg["result"].(map[string]any)
	if !ok {
		t.Fatalf("initialize has no result object: %v", initMsg)
	}
	if init["protocolVersion"] != "2025-11-25" {
		t.Errorf("initialize: %v", init)
	}
	listMsg, ok := byID["2"]
	if !ok {
		t.Fatalf("no response to tools/list (id 2): %s", stdout.String())
	}
	list, ok := listMsg["result"].(map[string]any)
	if !ok {
		t.Fatalf("tools/list has no result object: %v", listMsg)
	}
	tools, ok := list["tools"].([]any)
	if !ok {
		t.Fatalf("tools/list result has no tools array: %v", list)
	}
	if len(tools) != 12 {
		t.Errorf("%d tools listed", len(tools))
	}
}
