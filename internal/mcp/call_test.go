package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func callEnv(t *testing.T, s *Server, client, tool, args string) (envelope, json.RawMessage, bool) {
	t.Helper()
	raw, isErr := s.CallTool(context.Background(), client, tool, json.RawMessage(args))
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("envelope %s: %v", raw, err)
	}
	return env, raw, isErr
}

func TestCallTool(t *testing.T) {
	dir := t.TempDir()
	op := newFakeOpener(listScene(3, -1))
	srv, err := New(Config{Config: testConfig(dir, "off"), Opener: op, Home: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	start := `{"requestId":"r1","target":"tv","launch":false}`
	env, raw1, isErr := callEnv(t, srv, "c1", "start_session", start)
	if !env.OK || isErr {
		t.Fatalf("start: %s", raw1)
	}
	var data struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(env.Data, &data); err != nil || data.SessionID == "" {
		t.Fatalf("session id: %s", raw1)
	}
	get := `{"sessionId":"` + data.SessionID + `"}`

	if env, raw, isErr := callEnv(t, srv, "c1", "get_screen", get); !env.OK || isErr {
		t.Fatalf("get_screen as c1: %s", raw)
	}
	if env, raw, isErr := callEnv(t, srv, "c2", "get_screen", get); env.OK || !isErr || env.Error.Code != "SESSION_NOT_FOUND" {
		t.Fatalf("get_screen as c2: %s", raw)
	}

	_, raw2, _ := callEnv(t, srv, "c1", "start_session", start)
	if string(raw1) != string(raw2) {
		t.Fatalf("same requestId and payload gave different envelopes:\n%s\n%s", raw1, raw2)
	}
	if len(op.opts) != 1 {
		t.Fatalf("opener called %d times, want 1", len(op.opts))
	}
	env, raw, _ := callEnv(t, srv, "c1", "start_session", `{"requestId":"r1","target":"tv","launch":false,"headed":true}`)
	if env.OK || env.Error.Code != "REQUEST_ID_CONFLICT" {
		t.Fatalf("different payload: %s", raw)
	}

	env, raw, isErr = callEnv(t, srv, "c1", "no_such_tool", `{}`)
	if env.OK || !isErr || env.Error.Code != "INVALID_INPUT" {
		t.Fatalf("unknown tool: %s", raw)
	}
	env, raw, _ = callEnv(t, srv, "c1", "get_screen", `[1]`)
	if env.OK || env.Error.Code != "INVALID_INPUT" {
		t.Fatalf("non-object args: %s", raw)
	}
	if _, _, err := srv.Artifact("c2", data.SessionID, "nope"); err == nil {
		t.Fatal("artifact of another client's session must fail")
	}
}

func TestCallToolRejectsMalformedArguments(t *testing.T) {
	dir := t.TempDir()
	srv, err := New(Config{Config: testConfig(dir, "off"), Opener: newFakeOpener(listScene(3, -1)), Home: dir})
	if err != nil {
		t.Fatal(err)
	}
	for name, args := range map[string]string{
		"duplicate key":        `{"requestId":"a","requestId":"b","target":"tv"}`,
		"nested duplicate key": `{"requestId":"a","target":"tv","extra":{"k":1,"k":2}}`,
		"trailing data":        `{"requestId":"a","target":"tv"} {}`,
		"stray brace":          `{"requestId":"a","target":"tv"}}`,
	} {
		env, raw, isErr := callEnv(t, srv, "c1", "start_session", args)
		if env.OK || !isErr || !bytes.Contains(raw, []byte("INVALID_INPUT")) {
			t.Fatalf("%s: %s", name, raw)
		}
	}
}

func TestMaxSessionsConfig(t *testing.T) {
	dir := t.TempDir()
	srv, err := New(Config{Config: testConfig(dir, "off"), Opener: newFakeOpener(listScene(3, -1)), Home: dir, MaxSessions: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	if env, raw, _ := callEnv(t, srv, "c1", "start_session", `{"requestId":"a","target":"tv","launch":false}`); !env.OK {
		t.Fatalf("first: %s", raw)
	}
	env, raw, _ := callEnv(t, srv, "c1", "start_session", `{"requestId":"b","target":"tv","launch":false}`)
	if env.OK || !bytes.Contains(raw, []byte("at most 1 concurrent sessions")) {
		t.Fatalf("second: %s", raw)
	}
}

func TestStartSessionLocale(t *testing.T) {
	dir := t.TempDir()
	op := newFakeOpener(listScene(3, -1))
	srv, err := New(Config{Config: testConfig(dir, "off"), Opener: op, Home: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	env, raw, _ := callEnv(t, srv, "c1", "start_session", `{"requestId":"r1","target":"tv","locale":"ar-SA"}`)
	if !env.OK {
		t.Fatalf("start: %s", raw)
	}
	if want := []string{"locale:ar-SA", "launch"}; !slices.Equal(op.events, want) {
		t.Fatalf("events = %v, want %v", op.events, want)
	}
	if op.opts[0].Launch {
		t.Fatal("the app must not launch before the locale is set")
	}
	if env, raw, _ := callEnv(t, srv, "c1", "start_session", `{"requestId":"r2","target":"tv","locale":"not a locale"}`); env.OK {
		t.Fatalf("a bad locale must be refused: %s", raw)
	}
}

func TestStartSessionBusyNamesSessionsToEnd(t *testing.T) {
	dir := t.TempDir()
	op := newFakeOpener(listScene(3, -1))
	srv, err := New(Config{Config: testConfig(dir, "off"), Opener: op, Home: dir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	env, raw, _ := callEnv(t, srv, "c1", "start_session", `{"requestId":"a","target":"tv","launch":false}`)
	if !env.OK {
		t.Fatalf("first: %s", raw)
	}
	id := srv.reg.ids("c1")[0]
	op.err = errcode.New(errcode.SessionBusy, `device "emulator-5554" is leased by another session`)
	env, raw, _ = callEnv(t, srv, "c1", "start_session", `{"requestId":"b","target":"tv","launch":false}`)
	if env.OK || !bytes.Contains(raw, []byte("SESSION_BUSY")) || !bytes.Contains(raw, []byte("call end_session with one of: "+id)) {
		t.Fatalf("second: %s", raw)
	}
	// Another client's session ids are not named.
	env, raw, _ = callEnv(t, srv, "c2", "start_session", `{"requestId":"c","target":"tv","launch":false}`)
	if env.OK || bytes.Contains(raw, []byte(id)) {
		t.Fatalf("other client: %s", raw)
	}
}
