//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	gomcp "github.com/mark3labs/mcp-go/mcp"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/config"
	fahismcp "github.com/pinsay-dev/fahis/internal/mcp"
	"github.com/pinsay-dev/fahis/internal/runner"
	"github.com/pinsay-dev/fahis/internal/target"
)

const demoPasswordEnv = "FAHIS_DEMO_PASSWORD"

// mcpAgent drives a fahis MCP server over in-memory pipes the way an agent would.
type mcpAgent struct {
	t   *testing.T
	ctx context.Context
	c   *client.Client
	n   int
}

func newMCPAgent(t *testing.T, ctx context.Context, srv *fahismcp.Server) *mcpAgent {
	t.Helper()
	serverIn, clientOut := io.Pipe()
	clientIn, serverOut := io.Pipe()
	go func() {
		_ = srv.ServeStdio(ctx, serverIn, serverOut)
		_ = serverOut.Close()
	}()
	c := client.NewClient(transport.NewIO(clientIn, clientOut, io.NopCloser(strings.NewReader(""))))
	if err := c.Start(ctx); err != nil {
		t.Fatalf("mcp client start: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if _, err := c.Initialize(ctx, gomcp.InitializeRequest{Params: gomcp.InitializeParams{
		ProtocolVersion: fahismcp.ProtocolVersion, ClientInfo: gomcp.Implementation{Name: "e2e-agent", Version: "0"},
	}}); err != nil {
		t.Fatalf("mcp initialize: %v", err)
	}
	return &mcpAgent{t: t, ctx: ctx, c: c}
}

// call invokes a tool and returns the envelope's data; an error envelope fails the test.
func (a *mcpAgent) call(name string, args map[string]any) map[string]any {
	a.t.Helper()
	data, code, msg := a.tryCall(name, args)
	if code != "" {
		a.t.Fatalf("%s failed: %s %s", name, code, msg)
	}
	return data
}

// tryCall is call that returns the error code and message of a failed envelope instead of failing the test.
func (a *mcpAgent) tryCall(name string, args map[string]any) (data map[string]any, code, msg string) {
	a.t.Helper()
	res, err := a.c.CallTool(a.ctx, gomcp.CallToolRequest{Params: gomcp.CallToolParams{Name: name, Arguments: args}})
	if err != nil {
		a.t.Fatalf("%s: %v", name, err)
	}
	raw, _ := json.Marshal(res.StructuredContent)
	var env struct {
		OK    bool           `json:"ok"`
		Data  map[string]any `json:"data"`
		Error *struct{ Code, Message string }
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		a.t.Fatalf("%s: bad envelope %s", name, raw)
	}
	if !env.OK {
		return nil, env.Error.Code, env.Error.Message
	}
	return env.Data, "", ""
}

func (a *mcpAgent) reqID(prefix string) string {
	a.n++
	return fmt.Sprintf("%s-%d", prefix, a.n)
}

// screenRef returns the ref of the element with the given accessibility/resource id on a fresh screen, polling
// until it shows up (Flutter screens settle about half a second after navigation).
func (a *mcpAgent) screenRef(sessionID, id string, timeout time.Duration) string {
	a.t.Helper()
	return a.screenMatch(sessionID, id, func(m map[string]any) bool { return m["accessibilityId"] == id || m["resourceId"] == id }, timeout)
}

// screenMatch is screenRef for an element chosen by match; what names it in a failure message.
func (a *mcpAgent) screenMatch(sessionID, what string, match func(map[string]any) bool, timeout time.Duration) string {
	a.t.Helper()
	deadline := time.Now().Add(timeout)
	var last []any
	for {
		data := a.call("get_screen", map[string]any{"sessionId": sessionID})
		els, _ := data["elements"].([]any)
		last = els
		for _, e := range els {
			m, _ := e.(map[string]any)
			if match(m) {
				return m["ref"].(string)
			}
		}
		if time.Now().After(deadline) {
			dump, _ := json.Marshal(last)
			a.t.Fatalf("element %q not on screen after %s; last screen: %s", what, timeout, dump)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// actOn performs action on the element chosen by match, by ref, the way an agent does: observe, act at once, and
// observe again when the screen was still moving (STALE_REFERENCE: nothing was dispatched).
func (a *mcpAgent) actOn(sessionID, what string, match func(map[string]any) bool, action map[string]any) {
	a.t.Helper()
	for attempt := 0; attempt < 6; attempt++ {
		act := map[string]any{"target": map[string]any{"ref": a.screenMatch(sessionID, what, match, 30*time.Second)}}
		for k, v := range action {
			act[k] = v
		}
		_, code, msg := a.tryCall("execute_batch", map[string]any{"sessionId": sessionID, "requestId": a.reqID("act"), "actions": []any{act}})
		switch code {
		case "":
			return
		case "STALE_REFERENCE":
			time.Sleep(500 * time.Millisecond)
		default:
			a.t.Fatalf("%s on %s failed: %s %s", action["op"], what, code, msg)
		}
	}
	a.t.Fatalf("%s on %s: the screen never settled", action["op"], what)
}

func byID(id string) func(map[string]any) bool {
	return func(m map[string]any) bool { return m["accessibilityId"] == id || m["resourceId"] == id }
}

func byRoleName(role, name string) func(map[string]any) bool {
	return func(m map[string]any) bool { return m["role"] == role && m["name"] == name }
}

func forceStop(t *testing.T, ctx context.Context, serial, pkg string) {
	t.Helper()
	adb, _ := setupADB(t)
	if _, err := adb.Shell(ctx, serial, "am", "force-stop", pkg); err != nil {
		t.Fatalf("force-stop %s: %v", pkg, err)
	}
}

// TestReplayExportedFlutterLogin explores the Flutter demo through the MCP server, exports the session as YAML,
// and replays that file twice with the runner, with HTTPS_PROXY pointing at a dead port: any outbound HTTPS
// (there is no model call anywhere in replay) would fail the run.
func TestReplayExportedFlutterLogin(t *testing.T) {
	adbForGuard, _ := setupADB(t)
	serial := requireSerial(t, adbForGuard)
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:9")
	t.Setenv("https_proxy", "http://127.0.0.1:9")
	t.Setenv(demoPasswordEnv, dummyPassword)

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()

	fahisHome := t.TempDir()
	_, userHome := setupADB(t)
	cacheDir := uia2CacheDir(t, userHome)
	if err := os.Symlink(cacheDir, filepath.Join(fahisHome, "cache")); err != nil {
		t.Fatalf("symlink cache: %v", err)
	}
	imeAPK := os.Getenv("FAHIS_E2E_IME_APK")
	if imeAPK == "" {
		imeAPK = filepath.Join(repoRoot(t), "android", "unicode-ime", "build", "fahis-ime.apk")
	}
	if data, err := os.ReadFile(imeAPK); err == nil {
		if err := os.MkdirAll(filepath.Join(cacheDir, "ime"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target.DefaultIMEAPK(fahisHome), data, 0o644); err != nil {
			t.Fatal(err)
		}
	} else {
		t.Logf("no Unicode IME APK at %s: Arabic input runs without it", imeAPK)
	}
	lock, err := buildinfo.LoadLock(fahis.DriversLock)
	if err != nil {
		t.Fatal(err)
	}

	project := t.TempDir()
	cfg := config.Defaults()
	cfg.ArtifactsDir = filepath.Join(project, ".fahis", "artifacts")
	cfg.Targets = map[string]config.Target{"demo": {Platform: "android", Device: serial, App: flutterDemoPkg}}
	cfg.AllowedApps = []string{flutterDemoPkg}
	cfg.AllowedSecretEnv = []string{demoPasswordEnv}

	forceStop(t, ctx, serial, flutterDemoPkg)

	srv, err := fahismcp.New(fahismcp.Config{
		Config: cfg, Opener: target.Android{}, Home: fahisHome, Lock: lock, ProjectRoot: project, Logger: io.Discard,
	})
	if err != nil {
		t.Fatal(err)
	}
	agent := newMCPAgent(t, ctx, srv)

	// Explore like an agent: open the demo, go to the login form, sign in, check the welcome title.
	// The app was force-stopped above; launch:true returns once the demo holds the foreground window.
	started := agent.call("start_session", map[string]any{"requestId": agent.reqID("start"), "target": "demo", "launch": true})
	sid := started["sessionId"].(string)

	// The demo's nav and submit buttons carry no identifier in the UIA2 tree (the Semantics wrapper is dropped);
	// they are found by role and Arabic name. The form fields have identifiers.
	agent.actOn(sid, "nav-login button", byRoleName("button", "تسجيل الدخول"), map[string]any{"op": "tap"})
	agent.screenRef(sid, "login-form", 15*time.Second)
	agent.actOn(sid, "user-name", byID("user-name"), map[string]any{"op": "fill", "replace": true, "text": "مستخدم تجريبي"})
	agent.actOn(sid, "password", byID("password"), map[string]any{"op": "fill", "replace": true, "secretEnv": demoPasswordEnv})
	agent.actOn(sid, "submit button", byRoleName("button", "دخول"), map[string]any{"op": "tap"})

	agent.call("wait_for", map[string]any{"sessionId": sid, "timeoutMs": 15000, "stableForMs": 300,
		"predicate": map[string]any{"kind": "visible", "selector": map[string]any{"accessibilityId": "home-title"}}})
	// The demo's title is a Flutter Semantics container: its label is the element's name, not its text, so the
	// welcome check is an exists predicate on the name (a text predicate would see an empty text).
	agent.call("assert_state", map[string]any{"sessionId": sid,
		"predicate": map[string]any{"kind": "exists", "selector": map[string]any{
			"accessibilityId": "home-title", "name": map[string]any{"value": "مرحبًا", "match": "exact"}}}})

	if err := os.MkdirAll(filepath.Join(project, "tests"), 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(project, "tests", "flutter-login.fahis.yaml")
	saved := agent.call("save_test", map[string]any{"sessionId": sid, "requestId": agent.reqID("save"),
		"path": file, "name": "Flutter demo login"})
	if saved["status"] != "validated" {
		t.Fatalf("the exported test is %v, want validated; warnings: %v", saved["status"], saved["warnings"])
	}
	agent.call("end_session", map[string]any{"sessionId": sid})
	yaml, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("exported test:\n%s", yaml)
	if strings.Contains(string(yaml), dummyPassword) {
		t.Fatal("the exported YAML contains the secret value")
	}

	// Replay twice, each time from a cold app, with no LLM and no network.
	for i := 1; i <= 2; i++ {
		forceStop(t, ctx, serial, flutterDemoPkg)
		res, err := runner.Run(ctx, []string{file}, runner.Options{
			Config: cfg, Opener: target.Android{}, Targets: []string{"demo"}, Timeout: 2 * time.Minute,
			Home: fahisHome, Lock: lock, Log: io.Discard,
		})
		if err != nil {
			t.Fatalf("replay %d: %v", i, err)
		}
		if len(res.Tests) != 1 {
			t.Fatalf("replay %d: %d tests", i, len(res.Tests))
		}
		tr := res.Tests[0]
		if tr.Result != runner.Passed || res.ExitCode != 0 {
			out, _ := json.MarshalIndent(res, "", "  ")
			t.Fatalf("replay %d: result=%s exit=%d\n%s", i, tr.Result, res.ExitCode, out)
		}
		if tr.RequiredAssertionsExecuted < 1 || len(tr.Attempts) != 1 {
			t.Fatalf("replay %d: required assertions=%d attempts=%d", i, tr.RequiredAssertionsExecuted, len(tr.Attempts))
		}
		t.Logf("replay %d: passed in %d ms", i, res.DurationMs)
	}
}
