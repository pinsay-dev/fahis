package mcp

import (
	"encoding/json"
	"strings"
	"testing"
)

// walkKeys collects every object key in a decoded JSON value.
func walkKeys(v any, out *[]string) {
	switch x := v.(type) {
	case map[string]any:
		for k, c := range x {
			*out = append(*out, k)
			walkKeys(c, out)
		}
	case []any:
		for _, c := range x {
			walkKeys(c, out)
		}
	}
}

// Video is a CLI-only setting (privacy.video, SPEC §17.3): no MCP tool input can turn it on.
func TestNoToolInputCanEnableVideo(t *testing.T) {
	h := newHarness(t, listScene(3, 0), nil)
	out, _ := json.Marshal(h.srv.mcp.HandleMessage(h.ctx("A"), []byte(`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`)))
	var res struct {
		Result struct {
			Tools []struct {
				Name  string          `json:"name"`
				Input json.RawMessage `json:"inputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Result.Tools) == 0 {
		t.Fatal("no tools listed")
	}
	for _, tl := range res.Result.Tools {
		var v any
		if err := json.Unmarshal(tl.Input, &v); err != nil {
			t.Fatal(err)
		}
		var keys []string
		walkKeys(v, &keys)
		for _, k := range keys {
			if strings.Contains(strings.ToLower(k), "video") || strings.Contains(strings.ToLower(k), "record") {
				t.Errorf("tool %s input schema has %q", tl.Name, k)
			}
		}
	}

	// An extra video argument never reaches the opener's privacy config.
	_ = h.call("start_session", map[string]any{"requestId": "v1", "target": "tv", "video": true})
	for _, o := range h.op.opts {
		if o.Config.Privacy.Video {
			t.Fatal("start_session enabled video")
		}
	}
}
