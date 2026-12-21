package webtv

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// initTable answers like a page that is still the old document once after the reload, then in state.
func initTable(state string, syntaxError bool) func(string, json.RawMessage) cdpReply {
	polls := 0
	return func(m string, p json.RawMessage) cdpReply {
		switch {
		case m == "Runtime.compileScript" && syntaxError:
			return cdpReply{result: map[string]any{"exceptionDetails": map[string]any{"lineNumber": 2,
				"exception": map[string]any{"description": "SyntaxError: Unexpected token ';'"}}}}
		case m == "Runtime.evaluate":
			v := ""
			if strings.Contains(string(p), "readyState") {
				v = "old"
				if polls++; polls > 1 {
					v = state
				}
			}
			return cdpReply{result: map[string]any{"result": map[string]any{"type": "string", "value": v}}}
		}
		return cdpReply{result: map[string]any{}}
	}
}

func TestReloadWithInitScriptOrder(t *testing.T) {
	f := newFakeCDP(t, initTable("complete", false))
	if err := ReloadWithInitScript(context.Background(), dialFake(t, f), "targets.tv.initScript", "window.tizen = {};"); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range f.methods() {
		got = append(got, c.Method)
		if c.Method == "Page.addScriptToEvaluateOnNewDocument" && !strings.Contains(string(c.Params), "window.tizen = {};") {
			t.Errorf("script params %s", c.Params)
		}
	}
	want := []string{"Runtime.enable", "Runtime.compileScript", "Runtime.disable", "Page.enable",
		"Page.addScriptToEvaluateOnNewDocument", "Runtime.evaluate", "Page.reload", "Runtime.evaluate", "Runtime.evaluate"}
	if !slices.Equal(got, want) {
		t.Fatalf("calls\n got %v\nwant %v", got, want)
	}
}

func TestReloadWithInitScriptSyntaxErrorLeavesThePage(t *testing.T) {
	f := newFakeCDP(t, initTable("complete", true))
	err := ReloadWithInitScript(context.Background(), dialFake(t, f), "targets.tv.initScript", "x")
	if errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "targets.tv.initScript") || !strings.Contains(err.Error(), "line 3") {
		t.Fatalf("err %v", err)
	}
	for _, c := range f.methods() {
		if strings.HasPrefix(c.Method, "Page.") {
			t.Errorf("%s called after a syntax error", c.Method)
		}
	}
}

func TestReloadWithInitScriptPageGone(t *testing.T) {
	f := newFakeCDP(t, initTable("error", false))
	err := ReloadWithInitScript(context.Background(), dialFake(t, f), "targets.tv.initScript", "x")
	if errcode.CodeOf(err) != errcode.PrerequisiteMissing {
		t.Fatalf("err %v", err)
	}
}

func TestReloadWithInitScriptHonoursContext(t *testing.T) {
	f := newFakeCDP(t, initTable("loading", false))
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if err := ReloadWithInitScript(ctx, dialFake(t, f), "targets.tv.initScript", "x"); err != context.DeadlineExceeded {
		t.Fatalf("err %v", err)
	}
}

// An open dialog blocks the page: it is dismissed, and only leaving the page is accepted.
func TestDialogsAreAnswered(t *testing.T) {
	for kind, accept := range map[string]string{`"confirm"`: `"accept":false`, `"beforeunload"`: `"accept":true`, `7`: `"accept":false`} {
		f := newFakeCDP(t, func(m string, _ json.RawMessage) cdpReply {
			if m == "Test.open" {
				return cdpReply{raw: func(int64) string {
					return `{"method":"Page.javascriptDialogOpening","params":{"type":` + kind + `,"message":"?"}}`
				}}
			}
			return cdpReply{result: map[string]any{}}
		})
		c := dialFake(t, f)
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		_ = c.Call(ctx, "Test.open", nil, nil) // never answered: only the event arrives
		cancel()
		var got string
		for _, call := range f.methods() {
			if call.Method == "Page.handleJavaScriptDialog" {
				got = string(call.Params)
			}
		}
		if !strings.Contains(got, accept) {
			t.Errorf("%s: answered with %q, want %s", kind, got, accept)
		}
	}
}
