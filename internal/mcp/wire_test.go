package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func TestRetryableOnlyWhenNotStarted(t *testing.T) {
	for _, code := range []errcode.Code{errcode.SessionBusy, errcode.ResourceLimit} {
		for _, c := range []struct {
			outcome errcode.Outcome
			want    bool
		}{{errcode.Unknown, false}, {errcode.NotStarted, true}, {"", true}} {
			e := &errcode.Error{Code: code, Message: "m", Outcome: c.outcome}
			var env struct {
				Error errBody `json:"error"`
			}
			text := failResult(toolFailure{err: e}).Content[0]
			b, _ := json.Marshal(text)
			var tc struct{ Text string }
			_ = json.Unmarshal(b, &tc)
			if err := json.Unmarshal([]byte(tc.Text), &env); err != nil {
				t.Fatal(err)
			}
			if env.Error.Retryable != c.want {
				t.Errorf("%s outcome %q: retryable %v, want %v", code, c.outcome, env.Error.Retryable, c.want)
			}
		}
	}
}

// httpCall posts one raw tools/call body and returns the structured envelope.
func httpCall(t *testing.T, e *httpEnv, hdr map[string]string, id int, name, rawArgs string) (ok bool, code string, data map[string]any) {
	t.Helper()
	body := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, id, name, rawArgs)
	resp, b := e.do(t, "POST", e.url, body, hdr)
	if resp.StatusCode != 200 {
		t.Fatalf("%s: HTTP %d %s", name, resp.StatusCode, b)
	}
	var out struct {
		Result struct {
			StructuredContent struct {
				OK    bool           `json:"ok"`
				Data  map[string]any `json:"data"`
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			} `json:"structuredContent"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(b), &out); err != nil {
		t.Fatalf("%s: %v %s", name, err, b)
	}
	s := out.Result.StructuredContent
	return s.OK, s.Error.Code, s.Data
}

func TestStrictJSONBeforeValidationAndDedup(t *testing.T) {
	e := startHTTP(t)
	hdr := map[string]string{"Authorization": "Bearer " + testToken}
	resp, _ := e.do(t, "POST", e.url, initBody, hdr)
	if sid := resp.Header.Get("Mcp-Session-Id"); sid != "" {
		hdr["Mcp-Session-Id"] = sid
	}
	e.do(t, "POST", e.url, `{"jsonrpc":"2.0","method":"notifications/initialized"}`, hdr)

	// start_session
	for i, raw := range []string{
		`{"requestId":"r1","target":"tv","target":"tv"}`,
		`{"requestId":"r1","RequestId":"r2","target":"tv"}`,
	} {
		ok, code, _ := httpCall(t, e, hdr, 10+i, "start_session", raw)
		if ok || code != "INVALID_INPUT" {
			t.Fatalf("start_session %s: ok=%v code=%s", raw, ok, code)
		}
	}
	ok, _, data := httpCall(t, e, hdr, 20, "start_session", `{"requestId":"r1","target":"tv"}`)
	if !ok {
		t.Fatal("valid start_session after strict failures was not run normally")
	}
	sid, _ := data["sessionId"].(string)

	// execute_batch
	assertAct := `{"op":"assert","predicate":{"kind":"exists","selector":{"text":{"value":"Item 0"}}}}`
	for i, raw := range []string{
		fmt.Sprintf(`{"sessionId":%q,"requestId":"b1","actions":[%s],"requestId":"b1"}`, sid, assertAct),
		fmt.Sprintf(`{"sessionId":%q,"requestId":"b1","RequestId":"b2","actions":[%s]}`, sid, assertAct),
	} {
		ok, code, _ := httpCall(t, e, hdr, 30+i, "execute_batch", raw)
		if ok || code != "INVALID_INPUT" {
			t.Fatalf("execute_batch %s: ok=%v code=%s", raw, ok, code)
		}
	}
	ok, code, _ := httpCall(t, e, hdr, 40, "execute_batch", fmt.Sprintf(`{"sessionId":%q,"requestId":"b1","actions":[%s]}`, sid, assertAct))
	if !ok {
		t.Fatalf("valid execute_batch after strict failures: code=%s", code)
	}
	e.srv.dedup.mu.Lock()
	n := len(e.srv.dedup.records)
	e.srv.dedup.mu.Unlock()
	if n != 2 {
		t.Errorf("dedup store holds %d entries, want 2 (only the valid calls)", n)
	}
}

func TestHTTPRequestSizeProtocolHeaderOrigin(t *testing.T) {
	e := startHTTP(t)
	hdr := map[string]string{"Authorization": "Bearer " + testToken}

	big := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"pad":"` + strings.Repeat("a", maxRequestBytes) + `"}}`
	if len(big) <= maxRequestBytes {
		t.Fatal("test body too small")
	}
	resp, b := e.do(t, "POST", e.url, big, hdr)
	if resp.StatusCode != 413 || !strings.Contains(b, `"error"`) {
		t.Errorf("oversize body: %d %s", resp.StatusCode, b)
	}
	exact := initBody[:len(initBody)-2] + `,"pad":"` + `"}}`
	pad := maxRequestBytes - len(exact)
	exact = initBody[:len(initBody)-2] + `,"pad":"` + strings.Repeat("a", pad) + `"}}`
	if len(exact) != maxRequestBytes {
		t.Fatalf("exact body %d", len(exact))
	}
	if resp, b = e.do(t, "POST", e.url, exact, hdr); resp.StatusCode == 413 {
		t.Errorf("body of exactly 1 MiB refused: %s", b)
	}

	for _, v := range []string{"2026-07-28", "2024-11-05"} {
		h := map[string]string{"Authorization": "Bearer " + testToken, "MCP-Protocol-Version": v}
		resp, b := e.do(t, "POST", e.url, initBody, h)
		want := "unsupported MCP-Protocol-Version " + v + "; this server speaks 2025-11-25"
		if resp.StatusCode != 400 || !strings.Contains(b, want) || !strings.Contains(b, "-32600") {
			t.Errorf("header %s: %d %s", v, resp.StatusCode, b)
		}
	}
	if resp, b = e.do(t, "POST", e.url, initBody, hdr); resp.StatusCode != 200 {
		t.Errorf("no header: %d %s", resp.StatusCode, b)
	}
	h := map[string]string{"Authorization": "Bearer " + testToken, "MCP-Protocol-Version": "2025-11-25"}
	if resp, b = e.do(t, "POST", e.url, initBody, h); resp.StatusCode != 200 {
		t.Errorf("pinned header: %d %s", resp.StatusCode, b)
	}

	for _, o := range []string{"http://127.0.0.1/path", "http://user@localhost", "http://localhost?x=1", "http://localhost#f", "http://localhost/"} {
		h := map[string]string{"Authorization": "Bearer " + testToken, "Origin": o}
		resp, _ := e.do(t, "POST", e.url, initBody, h)
		want := 403
		if o == "http://localhost/" {
			want = 200
		}
		if resp.StatusCode != want {
			t.Errorf("origin %q: %d, want %d", o, resp.StatusCode, want)
		}
	}
}

func TestStdioOversizeLineRefusedAndServingContinues(t *testing.T) {
	dir := t.TempDir()
	srv, err := New(Config{Config: testConfig(dir, "off"), Opener: newFakeOpener(listScene(3, 0)), Home: dir})
	if err != nil {
		t.Fatal(err)
	}
	huge := `{"jsonrpc":"2.0","id":9,"method":"tools/list","params":{"pad":"` + strings.Repeat("a", maxRequestBytes) + `"}}`
	in := strings.Join([]string{rpcInit, rpcInited, huge, rpcToolList}, "\n") + "\n"
	var out bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := srv.ServeStdio(ctx, strings.NewReader(in), &out); err != nil && err != io.EOF {
		t.Fatal(err)
	}
	var refused, listed bool
	for _, m := range jsonLines(t, out.String()) {
		if er, ok := m["error"].(map[string]any); ok && er["code"] == float64(-32600) && er["message"] == "request exceeds 1 MiB" {
			refused = true
		}
		if m["id"] == float64(2) && m["result"] != nil {
			listed = true
		}
	}
	if !refused || !listed {
		t.Fatalf("refused=%v listed=%v: %.300s", refused, listed, out.String())
	}
}
