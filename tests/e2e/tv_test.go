//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/pinsay-dev/fahis/internal/testsupport/avdguard"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	gomcp "github.com/mark3labs/mcp-go/mcp"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/android"
	"github.com/pinsay-dev/fahis/internal/mcp"
	"github.com/pinsay-dev/fahis/internal/target"
)

// requireTVSerial returns FAHIS_E2E_TV_SERIAL after the AVD allowlist guard (Pixel_8 is never allowed).
func requireTVSerial(t *testing.T) (string, *android.ADB) {
	t.Helper()
	serial := strings.TrimSpace(os.Getenv("FAHIS_E2E_TV_SERIAL"))
	if serial == "" {
		t.Skip("FAHIS_E2E_TV_SERIAL not set")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir: %v", err)
	}
	adbPath, err := android.FindADB(os.Getenv, runtime.GOOS, home)
	if err != nil {
		t.Fatalf("FindADB: %v", err)
	}
	avdguard.RequireSerial(t, adbPath, serial)
	return serial, android.NewADB(adbPath, nil)
}

// tvClient is an MCP client wired in-process (pipes) to an mcp.Server that opens the real device.
type tvClient struct {
	t   *testing.T
	c   *client.Client
	ctx context.Context
	n   atomic.Int64
}

type tvEnvelope struct {
	OK    bool            `json:"ok"`
	Data  json.RawMessage `json:"data"`
	Error *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func newTVClient(t *testing.T, ctx context.Context, cfg config.Config, fahisHome string) *tvClient {
	t.Helper()
	lock, err := buildinfo.LoadLock(fahis.DriversLock)
	if err != nil {
		t.Fatalf("LoadLock: %v", err)
	}
	srv, err := mcp.New(mcp.Config{Config: cfg, Opener: target.Android{}, Home: fahisHome, Lock: lock})
	if err != nil {
		t.Fatalf("mcp.New: %v", err)
	}
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	served := make(chan error, 1)
	go func() { served <- srv.ServeStdio(ctx, c2sR, s2cW) }()
	c := client.NewClient(transport.NewIO(s2cR, c2sW, io.NopCloser(strings.NewReader(""))))
	if err := c.Start(ctx); err != nil {
		t.Fatalf("client.Start: %v", err)
	}
	t.Cleanup(func() {
		_ = c.Close()
		_ = c2sW.Close()
		select {
		case <-served:
		case <-time.After(30 * time.Second):
			t.Error("mcp server did not stop")
		}
	})
	if _, err := c.Initialize(ctx, gomcp.InitializeRequest{Params: gomcp.InitializeParams{
		ProtocolVersion: mcp.ProtocolVersion, ClientInfo: gomcp.Implementation{Name: "tv-e2e", Version: "0"},
	}}); err != nil {
		t.Fatalf("Initialize: %v", err)
	}
	return &tvClient{t: t, c: c, ctx: ctx}
}

func (c *tvClient) call(name string, args map[string]any) tvEnvelope {
	c.t.Helper()
	if _, ok := args["requestId"]; !ok && name != "get_screen" && name != "get_focused_element" && name != "assert_state" && name != "wait_for" && name != "end_session" {
		args["requestId"] = fmt.Sprintf("tv-%s-%d", name, c.n.Add(1))
	}
	res, err := c.c.CallTool(c.ctx, gomcp.CallToolRequest{Params: gomcp.CallToolParams{Name: name, Arguments: args}})
	if err != nil {
		c.t.Fatalf("%s: protocol error: %v", name, err)
	}
	if len(res.Content) != 1 {
		c.t.Fatalf("%s: %d content blocks", name, len(res.Content))
	}
	text, ok := res.Content[0].(gomcp.TextContent)
	if !ok {
		c.t.Fatalf("%s: content is %T", name, res.Content[0])
	}
	var env tvEnvelope
	if err := json.Unmarshal([]byte(text.Text), &env); err != nil {
		c.t.Fatalf("%s: %v: %s", name, err, text.Text)
	}
	return env
}

func (c *tvClient) mustOK(name string, args map[string]any) json.RawMessage {
	c.t.Helper()
	env := c.call(name, args)
	if !env.OK {
		c.t.Fatalf("%s failed: %+v", name, env.Error)
	}
	return env.Data
}

type tvElement struct {
	Key        string `json:"key"`
	Role       string `json:"role"`
	Name       string `json:"name"`
	ResourceID string `json:"resourceId"`
}

func (c *tvClient) focused(sessionID string) tvElement {
	c.t.Helper()
	var d struct {
		Element tvElement `json:"element"`
	}
	if err := json.Unmarshal(c.mustOK("get_focused_element", map[string]any{"sessionId": sessionID}), &d); err != nil {
		c.t.Fatal(err)
	}
	return d.Element
}

func resPred(kind, id string) map[string]any {
	return map[string]any{"kind": kind, "selector": map[string]any{"resourceId": id}}
}

func TestTVFocusContracts(t *testing.T) {
	serial, adb := requireTVSerial(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	if out, err := adb.Shell(ctx, serial, "pm", "list", "packages", flutterDemoPkg); err != nil || !strings.Contains(string(out), flutterDemoPkg) {
		t.Fatalf("the Flutter demo (%s) is not installed on %s: build examples/demo-app and adb -s %s install -r it", flutterDemoPkg, serial, serial)
	}
	// A cold start every run: the demo keeps its state in memory only.
	if _, err := adb.Shell(ctx, serial, "am", "force-stop", flutterDemoPkg); err != nil {
		t.Fatalf("force-stop: %v", err)
	}

	userHome, _ := os.UserHomeDir()
	fahisHome := t.TempDir()
	if err := os.Symlink(uia2CacheDir(t, userHome), filepath.Join(fahisHome, "cache")); err != nil {
		t.Fatalf("symlink cache: %v", err)
	}
	cfg := config.Defaults()
	cfg.ArtifactsDir = filepath.Join(fahisHome, "artifacts")
	cfg.Targets = map[string]config.Target{"tv": {Platform: "android-tv", Device: serial, App: flutterDemoPkg}}
	cfg.AllowedApps = []string{flutterDemoPkg}
	cfg.Privacy.Screenshots = "off"
	c := newTVClient(t, ctx, cfg, fahisHome)

	// Capabilities: dpad and focus supported, touch swipe unsupported.
	var start struct {
		SessionID    string              `json:"sessionId"`
		Capabilities driver.Capabilities `json:"capabilities"`
	}
	if err := json.Unmarshal(c.mustOK("start_session", map[string]any{"target": "tv"}), &start); err != nil {
		t.Fatal(err)
	}
	id := start.SessionID
	defer c.call("end_session", map[string]any{"sessionId": id})
	if got := start.Capabilities.Get(driver.CapDPad); got.Status != driver.StatusSupported {
		t.Errorf("dpad = %+v, want supported", got)
	}
	if got := start.Capabilities.Get(driver.CapFocus); got.Status != driver.StatusSupported {
		t.Errorf("focus = %+v, want supported", got)
	}
	if got := start.Capabilities.Get(driver.CapPhysicalSwipe); got.Status != driver.StatusUnsupported {
		t.Errorf("physical_swipe = %+v, want unsupported", got)
	}

	// Home -> English (LTR) -> cards. Touch is emulator-only on TV but works there.
	// The demo's nav buttons are found by name (their identifier sits on a wrapper node around the button).
	for _, name := range []string{"EN", "Cards"} {
		sel := map[string]any{"role": "button", "name": map[string]any{"value": name}}
		c.mustOK("wait_for", map[string]any{"sessionId": id, "predicate": map[string]any{"kind": "exists", "selector": sel}, "timeoutMs": 15000})
		c.mustOK("execute_batch", map[string]any{"sessionId": id, "actions": []map[string]any{
			{"op": "tap", "target": map[string]any{"selector": sel}},
		}})
	}
	c.mustOK("wait_for", map[string]any{"sessionId": id, "predicate": resPred("exists", "card-1"), "timeoutMs": 15000})

	// get_focused_element returns exactly one element, and each DPAD key moves the focus to a different one:
	// DOWN (host view -> Back), DOWN (-> card-1), RIGHT (-> card-2).
	prev := c.focused(id)
	t.Logf("focus at start: %+v", prev)
	var last tvElement
	for _, key := range []string{"DOWN", "DOWN", "RIGHT"} {
		c.mustOK("press_dpad", map[string]any{"sessionId": id, "key": key})
		now := c.focused(id)
		t.Logf("after %s: %+v", key, now)
		if now.Key == "" || now.Key == prev.Key {
			t.Fatalf("after %s the focused element is still %+v", key, prev)
		}
		prev, last = now, now
	}
	if last.ResourceID != "card-2" {
		t.Fatalf("focus after DOWN, DOWN, RIGHT = %+v, want card-2", last)
	}

	// SELECT updates card-selected; the text lives in the accessibility label (Flutter leaves text empty), so it is
	// asserted as the element's name. It equals the focused card's identifier.
	c.mustOK("press_dpad", map[string]any{"sessionId": id, "key": "SELECT"})
	pred := map[string]any{"kind": "exists", "selector": map[string]any{
		"resourceId": "card-selected", "name": map[string]any{"value": last.ResourceID},
	}}
	c.mustOK("assert_state", map[string]any{"sessionId": id, "predicate": pred})
	if still := c.focused(id); still.Key != last.Key {
		t.Errorf("SELECT moved the focus: %+v -> %+v", last, still)
	}
}
