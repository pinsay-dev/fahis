package mcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/client"
	gomcp "github.com/mark3labs/mcp-go/mcp"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/docs"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/mcp/schema"
)

type envelope struct {
	OK    bool            `json:"ok"`
	Data  json.RawMessage `json:"data"`
	Error *errBody        `json:"error"`
}

type harness struct {
	t   *testing.T
	srv *Server
	op  *fakeOpener
	c   *client.Client
	dir string
	// nstart numbers start() requests: a repeated requestId is deduplicated.
	nstart int
}

func testConfig(dir, screenshots string) config.Config {
	cfg := config.Defaults()
	cfg.ArtifactsDir = filepath.Join(dir, "artifacts")
	cfg.Targets = map[string]config.Target{"tv": {Platform: "android", Device: "emulator-5580", App: "dev.pinsay.fahis.demo"}}
	cfg.AllowedApps = []string{"dev.pinsay.fahis.demo"}
	cfg.Privacy.Screenshots = screenshots
	return cfg
}

func newHarness(t *testing.T, scene func() driver.RawObservation, mod func(*Config)) *harness {
	t.Helper()
	dir := t.TempDir()
	op := newFakeOpener(scene)
	cfg := Config{Config: testConfig(dir, "off"), Opener: op, Home: dir}
	if mod != nil {
		mod(&cfg)
	}
	srv, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	c, err := client.NewInProcessClient(srv.mcp)
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, srv: srv, op: op, c: c, dir: dir}
	ctx := h.ctx("A")
	if err := c.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close(); srv.Close() })
	res, err := c.Initialize(ctx, gomcp.InitializeRequest{Params: gomcp.InitializeParams{
		ProtocolVersion: ProtocolVersion, ClientInfo: gomcp.Implementation{Name: "test", Version: "0"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if res.ProtocolVersion != ProtocolVersion {
		t.Fatalf("protocol version %q", res.ProtocolVersion)
	}
	return h
}

func (h *harness) ctx(owner string) context.Context {
	return withClient(context.Background(), owner)
}

// callAs calls a tool as owner and checks every envelope rule of SPEC §10.2 against the output schema.
func (h *harness) callAs(owner, name string, args map[string]any) envelope {
	h.t.Helper()
	res, err := h.c.CallTool(h.ctx(owner), gomcp.CallToolRequest{Params: gomcp.CallToolParams{Name: name, Arguments: args}})
	if err != nil {
		h.t.Fatalf("%s: protocol error: %v", name, err)
	}
	if len(res.Content) != 1 {
		h.t.Fatalf("%s: %d content blocks, want 1", name, len(res.Content))
	}
	text, ok := res.Content[0].(gomcp.TextContent)
	if !ok {
		h.t.Fatalf("%s: content is %T", name, res.Content[0])
	}
	structured, _ := json.Marshal(res.StructuredContent)
	var a, b any
	if err := json.Unmarshal(structured, &a); err != nil {
		h.t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(text.Text), &b); err != nil {
		h.t.Fatalf("%s: text block is not JSON: %v", name, err)
	}
	if !reflect.DeepEqual(a, b) {
		h.t.Fatalf("%s: structuredContent and text differ:\n%s\n%s", name, structured, text.Text)
	}
	if strings.Contains(text.Text, "\n") || strings.Contains(text.Text, ": ") {
		// compact JSON has no padding (values may legitimately contain ": ", so only check newlines for those)
		if strings.Contains(text.Text, "\n") {
			h.t.Fatalf("%s: text block is not compact", name)
		}
	}
	sch, err := schema.CompileOutput(name)
	if err != nil {
		h.t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(text.Text))
	if err != nil {
		h.t.Fatal(err)
	}
	if err := sch.Validate(doc); err != nil {
		h.t.Fatalf("%s: result violates its output schema: %v\n%s", name, err, text.Text)
	}
	var env envelope
	if err := json.Unmarshal([]byte(text.Text), &env); err != nil {
		h.t.Fatal(err)
	}
	if res.IsError == env.OK {
		h.t.Fatalf("%s: isError=%v but ok=%v", name, res.IsError, env.OK)
	}
	return env
}

func (h *harness) call(name string, args map[string]any) envelope {
	h.t.Helper()
	return h.callAs("A", name, args)
}

func (h *harness) mustOK(name string, args map[string]any) json.RawMessage {
	h.t.Helper()
	env := h.call(name, args)
	if !env.OK {
		h.t.Fatalf("%s failed: %+v", name, env.Error)
	}
	return env.Data
}

func (h *harness) mustFail(env envelope, code string) *errBody {
	h.t.Helper()
	if env.OK || env.Error == nil {
		h.t.Fatalf("want failure %s, got ok", code)
	}
	if env.Error.Code != code {
		h.t.Fatalf("code = %s (%s), want %s", env.Error.Code, env.Error.Message, code)
	}
	return env.Error
}

func (h *harness) start(args map[string]any) (sessionID string, snap map[string]any) {
	h.t.Helper()
	h.nstart++
	a := map[string]any{"requestId": fmt.Sprintf("r-start-%d", h.nstart), "target": "tv"}
	for k, v := range args {
		a[k] = v
	}
	var d struct {
		SessionID    string         `json:"sessionId"`
		Capabilities map[string]any `json:"capabilities"`
		Snapshot     map[string]any `json:"snapshot"`
	}
	if err := json.Unmarshal(h.mustOK("start_session", a), &d); err != nil {
		h.t.Fatal(err)
	}
	if !strings.HasPrefix(d.SessionID, "sess_") || len(d.SessionID) != len("sess_")+16 {
		h.t.Fatalf("session id %q", d.SessionID)
	}
	if d.Capabilities["tree"] == nil {
		h.t.Fatalf("capabilities %v", d.Capabilities)
	}
	return d.SessionID, d.Snapshot
}

func focusedPredicate() map[string]any {
	return map[string]any{"kind": "exists", "selector": map[string]any{"text": map[string]any{"value": "Item 0"}}}
}

func TestToolsListHasElevenToolsWithSchemas(t *testing.T) {
	h := newHarness(t, listScene(3, 0), nil)
	out, _ := json.Marshal(h.srv.mcp.HandleMessage(h.ctx("A"), []byte(`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`)))
	var res struct {
		Result struct {
			Tools []struct {
				Name   string          `json:"name"`
				Input  json.RawMessage `json:"inputSchema"`
				Output json.RawMessage `json:"outputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatal(err)
	}
	want := []string{"start_session", "get_screen", "get_screen_diff", "execute_batch", "press_dpad", "wait_for",
		"assert_state", "get_focused_element", "capture_screenshot", "save_test", "end_session", "get_docs"}
	if len(res.Result.Tools) != 12 {
		t.Fatalf("tools/list returned %d tools: %s", len(res.Result.Tools), out)
	}
	gen, err := schema.Tools()
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]schema.Tool{}
	for _, g := range gen {
		byName[g.Name] = g
	}
	got := map[string]bool{}
	for _, tl := range res.Result.Tools {
		got[tl.Name] = true
		g := byName[tl.Name]
		var a, b, c, d any
		_ = json.Unmarshal(tl.Input, &a)
		_ = json.Unmarshal(g.Input, &b)
		_ = json.Unmarshal(tl.Output, &c)
		_ = json.Unmarshal(g.Output, &d)
		if a == nil || c == nil || !reflect.DeepEqual(a, b) || !reflect.DeepEqual(c, d) {
			t.Errorf("%s: advertised schemas differ from the generated ones", tl.Name)
		}
	}
	for _, name := range want {
		if !got[name] {
			t.Errorf("tool %s missing", name)
		}
	}
	// The client library sees all of them too.
	lt, err := h.c.ListTools(h.ctx("A"), gomcp.ListToolsRequest{})
	if err != nil || len(lt.Tools) != 12 {
		t.Fatalf("client ListTools: %v %d", err, len(lt.Tools))
	}
}

func TestProtocolVersionIsAlways20251125(t *testing.T) {
	h := newHarness(t, listScene(1, 0), nil)
	for _, asked := range []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05", "2026-07-28", "1999-01-01", ""} {
		raw := `{"jsonrpc":"2.0","id":7,"method":"initialize","params":{"protocolVersion":"` + asked + `","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`
		out, _ := json.Marshal(h.srv.mcp.HandleMessage(h.ctx("A"), []byte(raw)))
		var r struct {
			Result struct {
				ProtocolVersion string `json:"protocolVersion"`
			} `json:"result"`
		}
		if err := json.Unmarshal(out, &r); err != nil || r.Result.ProtocolVersion != "2025-11-25" {
			t.Errorf("asked %q: got %s", asked, out)
		}
	}
	// The stateless era is refused.
	for _, raw := range []string{
		`{"jsonrpc":"2.0","id":8,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}}}`,
		`{"jsonrpc":"2.0","id":9,"method":"server/discover"}`,
	} {
		out, _ := json.Marshal(h.srv.mcp.HandleMessage(h.ctx("A"), []byte(raw)))
		if !strings.Contains(string(out), `"error"`) {
			t.Errorf("modern request accepted: %s", out)
		}
	}
}

func TestSessionLifecycleAndReadTools(t *testing.T) {
	h := newHarness(t, listScene(250, 0), nil)
	id, first := h.start(nil)

	if h.op.opts[0].SessionID != id || !h.op.opts[0].Launch || h.op.opts[0].TargetName != "tv" || h.op.opts[0].ReadOnly {
		t.Errorf("opener options %+v", h.op.opts[0])
	}

	// start_session carries the first page only.
	els := first["elements"].([]any)
	if len(els) != 200 || first["complete"] != false || first["nextCursor"] == nil {
		t.Fatalf("first page: %d elements complete=%v cursor=%v", len(els), first["complete"], first["nextCursor"])
	}

	// get_screen with a cursor reads the next page of the retained capture, without a new observation.
	cursor := first["nextCursor"].(string)
	var page2 struct {
		SnapshotID string           `json:"snapshotId"`
		Complete   bool             `json:"complete"`
		NextCursor *string          `json:"nextCursor"`
		Elements   []map[string]any `json:"elements"`
	}
	if err := json.Unmarshal(h.mustOK("get_screen", map[string]any{"sessionId": id, "cursor": cursor}), &page2); err != nil {
		t.Fatal(err)
	}
	if page2.SnapshotID != first["snapshotId"] || len(page2.Elements) == 0 || page2.NextCursor != nil {
		t.Fatalf("second page: %+v", page2)
	}
	if len(els)+len(page2.Elements) < 250 {
		t.Errorf("pages hold %d elements, want at least 250", len(els)+len(page2.Elements))
	}

	// A bad cursor is INVALID_INPUT; maxElements bounds come from the schema.
	h.mustFail(h.call("get_screen", map[string]any{"sessionId": id, "cursor": "nonsense"}), "INVALID_INPUT")
	h.mustFail(h.call("get_screen", map[string]any{"sessionId": id, "maxElements": 201}), "INVALID_INPUT")

	// A fresh get_screen with a small page.
	var small struct {
		SnapshotID string `json:"snapshotId"`
		Elements   []any  `json:"elements"`
		NextCursor any    `json:"nextCursor"`
	}
	if err := json.Unmarshal(h.mustOK("get_screen", map[string]any{"sessionId": id, "maxElements": 10}), &small); err != nil {
		t.Fatal(err)
	}
	if len(small.Elements) != 10 || small.NextCursor == nil || small.SnapshotID == first["snapshotId"] {
		t.Fatalf("small page: %d elements, snapshot %s", len(small.Elements), small.SnapshotID)
	}

	// Focused element.
	var foc struct {
		SnapshotID string         `json:"snapshotId"`
		Element    map[string]any `json:"element"`
	}
	if err := json.Unmarshal(h.mustOK("get_focused_element", map[string]any{"sessionId": id}), &foc); err != nil {
		t.Fatal(err)
	}
	if foc.Element["text"] != "Item 0" {
		t.Fatalf("focused %v", foc.Element)
	}

	// assert_state: satisfied -> Check data; wait_for: satisfied immediately.
	var chk struct {
		Passed bool   `json:"passed"`
		Kind   string `json:"kind"`
	}
	if err := json.Unmarshal(h.mustOK("assert_state", map[string]any{"sessionId": id, "predicate": focusedPredicate()}), &chk); err != nil {
		t.Fatal(err)
	}
	if !chk.Passed || chk.Kind != "exists" {
		t.Fatalf("check %+v", chk)
	}
	var w struct {
		Check    map[string]any `json:"check"`
		Snapshot map[string]any `json:"snapshot"`
	}
	if err := json.Unmarshal(h.mustOK("wait_for", map[string]any{"sessionId": id, "predicate": focusedPredicate(), "timeoutMs": 500, "pollMs": 50}), &w); err != nil {
		t.Fatal(err)
	}
	if w.Check["passed"] != true || w.Snapshot["snapshotId"] == nil {
		t.Fatalf("wait_for %+v", w)
	}

	// end_session: closes the driver; a second call is idempotent for the owner; other tools fail.
	var end struct {
		Closed   bool     `json:"closed"`
		Warnings []string `json:"warnings"`
	}
	if err := json.Unmarshal(h.mustOK("end_session", map[string]any{"sessionId": id}), &end); err != nil {
		t.Fatal(err)
	}
	if !end.Closed || len(end.Warnings) != 0 || h.op.last().closedCount() != 1 {
		t.Fatalf("end_session %+v closed=%d", end, h.op.last().closedCount())
	}
	if err := json.Unmarshal(h.mustOK("end_session", map[string]any{"sessionId": id}), &end); err != nil {
		t.Fatal(err)
	}
	if !end.Closed || len(end.Warnings) != 1 || end.Warnings[0] != "already closed" || h.op.last().closedCount() != 1 {
		t.Fatalf("second end_session %+v", end)
	}
	h.mustFail(h.call("get_screen", map[string]any{"sessionId": id}), "SESSION_NOT_FOUND")
	h.mustFail(h.callAs("B", "end_session", map[string]any{"sessionId": id}), "SESSION_NOT_FOUND")
	h.mustFail(h.call("end_session", map[string]any{"sessionId": "sess_0000000000000000"}), "SESSION_NOT_FOUND")
}

func TestTombstoneExpires(t *testing.T) {
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	h := newHarness(t, listScene(2, 0), func(c *Config) { c.Now = func() time.Time { return now } })
	id, _ := h.start(nil)
	h.mustOK("end_session", map[string]any{"sessionId": id})
	h.mustOK("end_session", map[string]any{"sessionId": id}) // within 10 minutes
	now = now.Add(11 * time.Minute)
	h.mustFail(h.call("end_session", map[string]any{"sessionId": id}), "SESSION_NOT_FOUND")
}

func TestScreenDiffAfterMutation(t *testing.T) {
	h := newHarness(t, listScene(6, 0), nil)
	id, first := h.start(nil)
	base := first["snapshotId"].(string)

	// Pressing a key moves focus and the store is invalidated by the session; press_dpad returns the new screen.
	drv := h.op.last()
	drv.onExecute = func(driver.ResolvedAction) { drv.setScene(listScene(6, 3)) }
	var after map[string]any
	if err := json.Unmarshal(h.mustOK("press_dpad", map[string]any{"sessionId": id, "requestId": "r1", "key": "DOWN", "repeat": 3}), &after); err != nil {
		t.Fatal(err)
	}
	if after["snapshotId"] == base || len(drv.executed) != 1 || drv.executed[0].Kind != "press_key" {
		t.Fatalf("press_dpad: snapshot %v executed %+v", after["snapshotId"], drv.executed)
	}
	if drv.executed[0].Repeat != 3 || drv.executed[0].Key != "DOWN" {
		t.Errorf("action %+v", drv.executed[0])
	}

	var diff struct {
		Reset          bool             `json:"reset"`
		BaseSnapshotID string           `json:"baseSnapshotId"`
		SnapshotID     string           `json:"snapshotId"`
		Updated        []map[string]any `json:"updated"`
		Snapshot       map[string]any   `json:"snapshot"`
	}
	if err := json.Unmarshal(h.mustOK("get_screen_diff", map[string]any{"sessionId": id, "baseSnapshotId": after["snapshotId"].(string)}), &diff); err != nil {
		t.Fatal(err)
	}
	if diff.BaseSnapshotID != after["snapshotId"] && !diff.Reset {
		t.Fatalf("diff %+v", diff)
	}

	// After another mutation the focused element moved: the diff from the previous screen shows it.
	prev := after["snapshotId"].(string)
	drv.setScene(listScene(6, 4))
	var d2 struct {
		Reset      bool             `json:"reset"`
		Updated    []map[string]any `json:"updated"`
		SnapshotID string           `json:"snapshotId"`
	}
	if err := json.Unmarshal(h.mustOK("get_screen_diff", map[string]any{"sessionId": id, "baseSnapshotId": prev}), &d2); err != nil {
		t.Fatal(err)
	}
	if d2.Reset || len(d2.Updated) != 2 {
		t.Fatalf("diff after focus move: %+v", d2)
	}

	// An unknown base is not an error: the result is a reset carrying the current screen.
	var d3 struct {
		Reset    bool           `json:"reset"`
		Snapshot map[string]any `json:"snapshot"`
	}
	if err := json.Unmarshal(h.mustOK("get_screen_diff", map[string]any{"sessionId": id, "baseSnapshotId": "snap_9999"}), &d3); err != nil {
		t.Fatal(err)
	}
	if !d3.Reset || d3.Snapshot == nil {
		t.Fatalf("unknown base: %+v", d3)
	}
}

func TestToolFailures(t *testing.T) {
	h := newHarness(t, listScene(4, -1), nil)
	id, _ := h.start(nil)

	// Unknown fields are INVALID_INPUT with the instance location; outcome not_started.
	e := h.mustFail(h.call("get_screen", map[string]any{"sessionId": id, "bogus": 1}), "INVALID_INPUT")
	if e.Outcome != "not_started" || e.Retryable || !strings.Contains(e.Message, "invalid input at /") {
		t.Errorf("error %+v", e)
	}
	h.mustFail(h.call("start_session", map[string]any{"requestId": "x"}), "INVALID_INPUT") // missing target
	e = h.mustFail(h.call("press_dpad", map[string]any{"sessionId": id, "requestId": "r", "key": "SIDEWAYS"}), "INVALID_INPUT")
	if !strings.Contains(e.Message, "/key") {
		t.Errorf("message %q does not name the location", e.Message)
	}
	big := strings.Repeat("a", 1<<20+10)
	h.mustFail(h.call("get_screen", map[string]any{"sessionId": id, "cursor": big}), "INVALID_INPUT")

	// Wrong owner and unknown ids look identical.
	for _, owner := range []string{"B"} {
		e := h.mustFail(h.callAs(owner, "get_screen", map[string]any{"sessionId": id}), "SESSION_NOT_FOUND")
		u := h.mustFail(h.callAs(owner, "get_screen", map[string]any{"sessionId": "sess_ffffffffffffffff"}), "SESSION_NOT_FOUND")
		if e.Message != u.Message {
			t.Errorf("owner-mismatch answer %q differs from unknown-id answer %q", e.Message, u.Message)
		}
		for _, tool := range []string{"get_screen_diff", "press_dpad", "wait_for", "assert_state", "get_focused_element", "capture_screenshot", "end_session"} {
			args := map[string]any{"sessionId": id, "baseSnapshotId": "snap_0001", "requestId": "r", "key": "UP", "predicate": focusedPredicate()}
			h.mustFail(h.callAs(owner, tool, narrow(tool, args)), "SESSION_NOT_FOUND")
		}
	}
	// B's end_session attempt did not end A's session.
	h.mustOK("get_screen", map[string]any{"sessionId": id})

	// assert_state unsatisfied is a failure with ASSERTION_FAILED, a snapshot id and no text values.
	pred := map[string]any{"kind": "exists", "selector": map[string]any{"text": map[string]any{"value": "No such text"}}}
	e = h.mustFail(h.call("assert_state", map[string]any{"sessionId": id, "predicate": pred}), "ASSERTION_FAILED")
	if e.Outcome != "not_started" || e.SnapshotID == "" || !strings.Contains(e.Message, "exists") || strings.Contains(e.Message, "No such text") {
		t.Errorf("assertion failure %+v", e)
	}

	// wait_for times out with WAIT_TIMEOUT and the last snapshot id.
	e = h.mustFail(h.call("wait_for", map[string]any{"sessionId": id, "predicate": pred, "timeoutMs": 150, "pollMs": 50}), "WAIT_TIMEOUT")
	if e.SnapshotID == "" {
		t.Errorf("wait timeout has no snapshotId: %+v", e)
	}

	// No element has focus.
	e = h.mustFail(h.call("get_focused_element", map[string]any{"sessionId": id}), "ELEMENT_NOT_FOUND")
	if e.SnapshotID == "" {
		t.Errorf("no snapshotId: %+v", e)
	}

	// Two focused elements.
	h.op.last().setScene(func() driver.RawObservation {
		return rawBase(rawRoot(
			rawButton(0, "A", driver.Bounds{0, 0, 500, 100}, true),
			rawButton(1, "B", driver.Bounds{0, 200, 500, 300}, true)))
	})
	e = h.mustFail(h.call("get_focused_element", map[string]any{"sessionId": id}), "DRIVER_ERROR")
	if e.Message != "multiple focused elements"+assertion.ManyFocusedHint {
		t.Errorf("message %q", e.Message)
	}

	// A predicate the evaluator rejects is INVALID_INPUT (schema-valid, semantically wrong).
	bad := map[string]any{"kind": "count", "selector": map[string]any{"role": "button"}, "expected": "many"}
	h.mustFail(h.call("assert_state", map[string]any{"sessionId": id, "predicate": bad}), "INVALID_INPUT")
}

// narrow keeps only the arguments a tool accepts.
func narrow(tool string, all map[string]any) map[string]any {
	keep := map[string][]string{
		"get_screen_diff": {"sessionId", "baseSnapshotId"}, "press_dpad": {"sessionId", "requestId", "key"},
		"wait_for": {"sessionId", "predicate"}, "assert_state": {"sessionId", "predicate"},
		"get_focused_element": {"sessionId"}, "capture_screenshot": {"sessionId"}, "end_session": {"sessionId"},
	}[tool]
	out := map[string]any{}
	for _, k := range keep {
		out[k] = all[k]
	}
	return out
}

func TestStartSessionLimitsAndPolicy(t *testing.T) {
	h := newHarness(t, listScene(2, 0), func(c *Config) { c.Target = "tv" })

	// --target pins the target.
	e := h.mustFail(h.call("start_session", map[string]any{"requestId": "r", "target": "other"}), "POLICY_DENIED")
	if e.Outcome != "not_started" {
		t.Errorf("outcome %s", e.Outcome)
	}
	if len(h.op.opts) != 0 {
		t.Fatal("the opener was called for a denied target")
	}

	var ids []string
	for i := 0; i < MaxSessions; i++ {
		id, _ := h.start(map[string]any{"launch": false})
		ids = append(ids, id)
	}
	if h.op.opts[0].Launch {
		t.Error("launch:false not passed through")
	}
	e = h.mustFail(h.call("start_session", map[string]any{"requestId": "r5", "target": "tv"}), "RESOURCE_LIMIT")
	if e.Outcome != "not_started" || !e.Retryable {
		t.Errorf("limit error %+v", e)
	}
	if len(h.op.opts) != MaxSessions {
		t.Errorf("opener called %d times", len(h.op.opts))
	}
	// Ending one frees a slot.
	h.mustOK("end_session", map[string]any{"sessionId": ids[0]})
	h.start(nil)
}

func TestStartSessionOpenerFailure(t *testing.T) {
	h := newHarness(t, listScene(2, 0), nil)
	h.op.err = errUnreachable
	e := h.mustFail(h.call("start_session", map[string]any{"requestId": "r", "target": "tv"}), "PREREQUISITE_MISSING")
	if e.Outcome != "not_started" {
		t.Errorf("%+v", e)
	}
	// The failed open did not consume a slot.
	h.op.err = nil
	for i := 0; i < MaxSessions; i++ {
		h.start(nil)
	}
}

func TestSaveTestInputIsValidated(t *testing.T) {
	h := newHarness(t, listScene(2, 0), nil)
	id, _ := h.start(nil)
	save := map[string]any{"sessionId": id, "requestId": "r", "path": "t.yaml", "name": "t"}
	h.mustFail(h.call("save_test", save), "INVALID_INPUT") // not a .fahis.yaml path
	h.mustFail(h.call("save_test", map[string]any{"sessionId": id}), "INVALID_INPUT")
}

func TestScreenshotPolicy(t *testing.T) {
	// Default: off -> POLICY_DENIED, and no argument changes that.
	h := newHarness(t, loginScene(0), nil)
	id, _ := h.start(nil)
	e := h.mustFail(h.call("capture_screenshot", map[string]any{"sessionId": id}), "POLICY_DENIED")
	if e.Outcome != "not_started" {
		t.Errorf("%+v", e)
	}
	h.mustFail(h.call("capture_screenshot", map[string]any{"sessionId": id, "policy": "explicit"}), "INVALID_INPUT")
	h.mustFail(h.call("capture_screenshot", map[string]any{"sessionId": id, "masked": false}), "INVALID_INPUT")
	if pngs, _ := filepath.Glob(filepath.Join(h.dir, "artifacts", "sessions", id, "*.png")); len(pngs) != 0 {
		t.Errorf("artifacts exist after a denied capture: %v", pngs)
	}
}

func decodeShot(t *testing.T, path string) image2 {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

type image2 interface {
	At(x, y int) color.Color
}

func isBlack(c color.Color) bool {
	r, g, b, a := c.RGBA()
	return r == 0 && g == 0 && b == 0 && a == 0xffff
}

func TestScreenshotMaskedPaintsSensitiveBoundsOnly(t *testing.T) {
	h := newHarness(t, loginScene(0), func(c *Config) { c.Config.Privacy.Screenshots = "masked" })
	id, _ := h.start(nil)
	var art artifactData
	if err := json.Unmarshal(h.mustOK("capture_screenshot", map[string]any{"sessionId": id}), &art); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(art.ArtifactID, "art_") || len(art.ArtifactID) != 4+16 || art.MimeType != "image/png" {
		t.Fatalf("artifact %+v", art)
	}
	path := filepath.Join(h.dir, "artifacts", "sessions", id, art.ArtifactID+".png")
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("file mode %v", fi.Mode().Perm())
	}
	if di, _ := os.Stat(filepath.Dir(path)); runtime.GOOS != "windows" && di.Mode().Perm() != 0o700 {
		t.Errorf("dir mode %v", di.Mode().Perm())
	}
	b, _ := os.ReadFile(path)
	sum := sha256.Sum256(b)
	if art.SHA256 != hex.EncodeToString(sum[:]) || art.Size != int64(len(b)) {
		t.Errorf("artifact record does not match the file")
	}
	img := decodeShot(t, path)
	// The screenshot is 540x1200 for a 1080x2400 viewport: bounds scale by 0.5.
	// Password field {80,600,1000,700} -> {40,300,500,350}.
	for _, p := range [][2]int{{40, 300}, {499, 349}, {270, 325}} {
		if !isBlack(img.At(p[0], p[1])) {
			t.Errorf("pixel %v inside the sensitive field is not black: %v", p, img.At(p[0], p[1]))
		}
	}
	for _, p := range [][2]int{{39, 300}, {500, 300}, {270, 299}, {270, 350}, {10, 10}, {270, 450}, {270, 1100}} {
		if got := img.At(p[0], p[1]); isBlack(got) {
			t.Errorf("pixel %v outside the sensitive field was painted", p)
		}
	}
}

func TestScreenshotMaskedFailsClosedWhenRegionsMove(t *testing.T) {
	h := newHarness(t, loginScene(0), func(c *Config) { c.Config.Privacy.Screenshots = "masked" })
	id, _ := h.start(nil)
	drv := h.op.last()
	drv.onShot = func() { drv.setScene(loginScene(40)) } // the field moves while the screenshot is taken
	e := h.mustFail(h.call("capture_screenshot", map[string]any{"sessionId": id}), "POLICY_DENIED")
	if !strings.Contains(e.Message, "masking could not be established") {
		t.Errorf("message %q", e.Message)
	}
	pngs, _ := filepath.Glob(filepath.Join(h.dir, "artifacts", "sessions", id, "*.png"))
	if len(pngs) != 0 {
		t.Error("an artifact was stored although masking failed")
	}
}

func TestScreenshotExplicitArtifactResource(t *testing.T) {
	h := newHarness(t, loginScene(0), func(c *Config) { c.Config.Privacy.Screenshots = "explicit" })
	id, _ := h.start(nil)
	var art artifactData
	if err := json.Unmarshal(h.mustOK("capture_screenshot", map[string]any{"sessionId": id}), &art); err != nil {
		t.Fatal(err)
	}
	uri := "fahis://sessions/" + id + "/artifacts/" + art.ArtifactID
	read := func(owner, uri string) (*gomcp.ReadResourceResult, error) {
		return h.c.ReadResource(h.ctx(owner), gomcp.ReadResourceRequest{Params: gomcp.ReadResourceParams{URI: uri}})
	}

	res, err := read("A", uri)
	if err != nil {
		t.Fatal(err)
	}
	blob, ok := res.Contents[0].(gomcp.BlobResourceContents)
	if !ok || blob.MIMEType != "image/png" {
		t.Fatalf("contents %#v", res.Contents[0])
	}
	data, _ := base64.StdEncoding.DecodeString(blob.Blob)
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != art.SHA256 {
		t.Error("resource bytes differ from the artifact")
	}
	// Unmasked: the password region keeps the screenshot colour.
	img, _ := png.Decode(bytes.NewReader(data))
	if isBlack(img.At(270, 325)) {
		t.Error("explicit capture was masked")
	}

	// Another client, an unknown artifact, and a malformed URI are all resource-not-found.
	if _, err := read("B", uri); err == nil {
		t.Error("another client read the artifact")
	}
	if _, err := read("A", "fahis://sessions/"+id+"/artifacts/art_0000000000000000"); err == nil {
		t.Error("unknown artifact was readable")
	}
	if _, err := read("A", "fahis://sessions/"+id+"/artifacts/../../x"); err == nil {
		t.Error("malformed URI was readable")
	}

	// A modified file is refused.
	path := filepath.Join(h.dir, "artifacts", "sessions", id, art.ArtifactID+".png")
	orig, _ := os.ReadFile(path)
	if err := os.WriteFile(path, append(append([]byte(nil), orig...), 0), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := read("A", uri); err == nil {
		t.Error("a tampered artifact was readable")
	}
	_ = os.WriteFile(path, orig, 0o600)
	if _, err := read("A", uri); err != nil {
		t.Fatalf("restored artifact unreadable: %v", err)
	}

	// After end_session the artifact is not readable, even by its owner.
	h.mustOK("end_session", map[string]any{"sessionId": id})
	if _, err := read("A", uri); err == nil {
		t.Error("artifact readable after end_session")
	}
}

func TestResourceTemplateIsListed(t *testing.T) {
	h := newHarness(t, listScene(1, 0), nil)
	res, err := h.c.ListResourceTemplates(h.ctx("A"), gomcp.ListResourceTemplatesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.ResourceTemplates) != 1 || res.ResourceTemplates[0].URITemplate.Raw() != ResourceTemplate {
		t.Fatalf("templates %+v", res.ResourceTemplates)
	}
}

func TestDriverErrorsBecomeFailureEnvelopes(t *testing.T) {
	h := newHarness(t, listScene(2, 0), func(c *Config) { c.Config.Privacy.Screenshots = "explicit" })
	id, _ := h.start(nil)
	drv := h.op.last()
	drv.shotErr = os_ErrDevice
	e := h.mustFail(h.call("capture_screenshot", map[string]any{"sessionId": id}), "DRIVER_ERROR")
	if e.Outcome != "not_started" || strings.Contains(e.Message, "secret") {
		t.Errorf("%+v", e)
	}
}

var os_ErrDevice = &deviceErr{}

type deviceErr struct{}

func (*deviceErr) Error() string { return "adb: secret device text" }

func TestTextAssertionHintAndCloseWarning(t *testing.T) {
	h := newHarness(t, listScene(2, -1), nil)
	id, _ := h.start(nil)
	// A Flutter-like element: the value is in the accessible name, there is no text.
	h.op.last().setScene(func() driver.RawObservation {
		n := rawButton(0, "", driver.Bounds{0, 0, 500, 100}, false)
		n.ResourceID = "title"
		n.AccessibilityLabel = "Secret Value"
		return rawBase(rawRoot(n))
	})
	pred := map[string]any{"kind": "text", "selector": map[string]any{"accessibilityId": "title"}, "expected": "Other"}
	const hint = " (the element has no text; its accessible name is set: use a name selector with exists or visible)"
	e := h.mustFail(h.call("assert_state", map[string]any{"sessionId": id, "predicate": pred}), "ASSERTION_FAILED")
	if !strings.Contains(e.Message, hint) || strings.Contains(e.Message, "Secret Value") {
		t.Errorf("assert_state message %q", e.Message)
	}
	e = h.mustFail(h.call("wait_for", map[string]any{"sessionId": id, "predicate": pred, "timeoutMs": 150, "pollMs": 50}), "WAIT_TIMEOUT")
	if !strings.Contains(e.Message, hint) {
		t.Errorf("wait_for message %q", e.Message)
	}
	batch := h.mustFail(h.call("execute_batch", map[string]any{"sessionId": id, "requestId": "b1",
		"actions": []any{map[string]any{"op": "assert", "predicate": pred}}}), "ASSERTION_FAILED")
	if !strings.Contains(batch.Message, hint) {
		t.Errorf("execute_batch message %q", batch.Message)
	}

	h.op.last().mu.Lock()
	h.op.last().closeErr = errors.New("adb said /secret/path")
	h.op.last().mu.Unlock()
	var end struct {
		Warnings []string `json:"warnings"`
	}
	if err := json.Unmarshal(h.mustOK("end_session", map[string]any{"sessionId": id}), &end); err != nil {
		t.Fatal(err)
	}
	if len(end.Warnings) != 1 || end.Warnings[0] != "the driver reported an error while closing: DRIVER_ERROR" {
		t.Errorf("warnings %v", end.Warnings)
	}
}

func TestScreenshotMaskedFailsClosedWhenContextChanges(t *testing.T) {
	h := newHarness(t, loginScene(0), func(c *Config) { c.Config.Privacy.Screenshots = "masked" })
	id, _ := h.start(nil)
	drv := h.op.last()
	drv.onShot = func() {
		// The same layout in another window: sensitive regions and viewport agree, the screen context does not.
		drv.setScene(func() driver.RawObservation {
			obs := loginScene(0)()
			obs.Window = "OtherActivity"
			return obs
		})
	}
	h.mustFail(h.call("capture_screenshot", map[string]any{"sessionId": id}), "POLICY_DENIED")
	pngs, _ := filepath.Glob(filepath.Join(h.dir, "artifacts", "sessions", id, "*.png"))
	if len(pngs) != 0 {
		t.Error("an artifact was stored although the screen context changed")
	}
}

func TestScreenshotMaskedRejectsOversizedPNG(t *testing.T) {
	h := newHarness(t, loginScene(0), func(c *Config) { c.Config.Privacy.Screenshots = "masked" })
	id, _ := h.start(nil)
	drv := h.op.last()
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], 20000)
	binary.BigEndian.PutUint32(ihdr[4:], 20000)
	ihdr[8], ihdr[9] = 8, 6 // 8-bit RGBA
	chunk := append([]byte("IHDR"), ihdr...)
	hdr := append([]byte("\x89PNG\r\n\x1a\n"), 0, 0, 0, 13)
	hdr = append(hdr, chunk...)
	crc := crc32.ChecksumIEEE(chunk)
	hdr = append(hdr, byte(crc>>24), byte(crc>>16), byte(crc>>8), byte(crc))
	drv.mu.Lock()
	drv.shotPNG = hdr
	drv.mu.Unlock()
	e := h.mustFail(h.call("capture_screenshot", map[string]any{"sessionId": id}), "RESOURCE_LIMIT")
	if !strings.Contains(e.Message, "screenshot dimensions exceed the limit") {
		t.Errorf("message %q", e.Message)
	}
}

// A selector without match uses the project's textMatch (default ar; exact when configured).
func TestSelectorWithoutMatchUsesConfigProfile(t *testing.T) {
	scene := func() driver.RawObservation {
		title := &driver.RawNode{Class: "android.widget.TextView", Package: "dev.pinsay.fahis.demo", Text: "مَرْحَبًا",
			Bounds: driver.Bounds{80, 200, 1000, 300}, Enabled: true, Displayed: bptr(true), Heading: true}
		return rawBase(rawRoot(title))
	}
	pred := map[string]any{"kind": "exists", "selector": map[string]any{"text": map[string]any{"value": "مرحبا"}}}
	h := newHarness(t, scene, nil)
	id, _ := h.start(nil)
	h.mustOK("assert_state", map[string]any{"sessionId": id, "predicate": pred})
	h.mustOK("execute_batch", batchArgs(id, "b1", map[string]any{"op": "assert", "predicate": pred}))

	h = newHarness(t, scene, func(c *Config) { c.Config.TextMatch = "exact" })
	id, _ = h.start(nil)
	h.mustFail(h.call("assert_state", map[string]any{"sessionId": id, "predicate": pred}), "ASSERTION_FAILED")
	// A call that sets match keeps it.
	set := map[string]any{"kind": "exists", "selector": map[string]any{"text": map[string]any{"value": "مرحبا", "match": "ar"}}}
	h.mustOK("assert_state", map[string]any{"sessionId": id, "predicate": set})
}

func TestGetDocs(t *testing.T) {
	h := newHarness(t, nil, func(c *Config) { c.Docs = fahis.Docs })
	var list struct {
		Topics []docs.Topic `json:"topics"`
	}
	if err := json.Unmarshal(h.mustOK("get_docs", map[string]any{}), &list); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, tp := range list.Topics {
		found = found || tp.Name == "yaml-tests"
	}
	if !found {
		t.Fatalf("yaml-tests not listed: %v", list.Topics)
	}
	var one struct{ Topic, Lang, Text string }
	if err := json.Unmarshal(h.mustOK("get_docs", map[string]any{"topic": "yaml-tests"}), &one); err != nil {
		t.Fatal(err)
	}
	if one.Topic != "yaml-tests" || one.Lang != "en" || !strings.HasPrefix(one.Text, "# ") {
		t.Fatalf("topic result: %q %q %.40q", one.Topic, one.Lang, one.Text)
	}
	h.mustFail(h.call("get_docs", map[string]any{"topic": "nope"}), "INVALID_INPUT")
	h.mustFail(h.call("get_docs", map[string]any{"lang": "fr"}), "INVALID_INPUT")
}

func TestAssertFocusedOnLabelInsideFocusedElementHints(t *testing.T) {
	h := newHarness(t, listScene(2, -1), nil)
	id, _ := h.start(nil)
	h.op.last().setScene(func() driver.RawObservation {
		card := rawButton(0, "", driver.Bounds{0, 0, 500, 300}, true)
		card.ResourceID = "card"
		label := rawButton(1, "Secret Value", driver.Bounds{0, 0, 400, 50}, false)
		label.ResourceID = "title"
		card.Children = []*driver.RawNode{label}
		return rawBase(rawRoot(card))
	})
	pred := map[string]any{"kind": "focused", "selector": map[string]any{"accessibilityId": "title"}}
	e := h.mustFail(h.call("assert_state", map[string]any{"sessionId": id, "predicate": pred}), "ASSERTION_FAILED")
	if !strings.Contains(e.Message, assertion.FocusHint) || strings.Contains(e.Message, "Secret Value") {
		t.Errorf("assert_state message %q", e.Message)
	}
}

func TestInvalidInputNamesMissingFields(t *testing.T) {
	h := newHarness(t, listScene(2, -1), nil)
	id, _ := h.start(nil)
	msg := func(tool string, args map[string]any) string {
		return h.mustFail(h.call(tool, args), "INVALID_INPUT").Message
	}
	if got := msg("start_session", map[string]any{"target": "tv"}); got != `invalid input at /: missing required field "requestId"` {
		t.Errorf("start_session: %q", got)
	}
	if got := msg("press_dpad", map[string]any{"sessionId": id}); got != `invalid input at /: missing required fields "requestId", "key"` {
		t.Errorf("press_dpad: %q", got)
	}
	// A name only the caller knows and a wrong type: the caller's names and values stay out of the message.
	for _, tc := range []struct{ tool, raw, want string }{
		{"get_screen", `{"sessionId":"s","bogusField":1}`, `INVALID_INPUT: invalid input at /: 1 unknown field; accepted: "cursor", "maxElements", "requestId", "sessionId"`},
		{"press_dpad", `{"sessionId":"s","requestId":"r","key":"UP","repeat":"x"}`, "INVALID_INPUT: invalid input at /repeat"},
		// A missing field inside a oneOf: the first branch may not be the one meant, so nothing is named.
		{"assert_state", `{"sessionId":"s","predicate":{"kind":"exists","selector":{"text":{}}}}`, "INVALID_INPUT: invalid input at /predicate/selector/text"},
	} {
		if got := validateInput(tc.tool, []byte(tc.raw)); got == nil || got.Error() != tc.want {
			t.Errorf("%s %s: %v, want %q", tc.tool, tc.raw, got, tc.want)
		}
	}
}
