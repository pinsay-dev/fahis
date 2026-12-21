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

// initTable answers like a page that is still the old document once after the reload, then in state, at docURL.
func initTable(state string, syntaxError bool) func(string, json.RawMessage) cdpReply {
	return initTableAt(state, syntaxError, "http://127.0.0.1:8000/app/index.html")
}

func initTableAt(state string, syntaxError bool, docURL string) func(string, json.RawMessage) cdpReply {
	polls := 0
	return func(m string, p json.RawMessage) cdpReply {
		switch {
		case m == "Runtime.compileScript" && syntaxError:
			return cdpReply{result: map[string]any{"exceptionDetails": map[string]any{"lineNumber": 2,
				"exception": map[string]any{"description": "SyntaxError: Unexpected token ';'"}}}}
		case m == "Runtime.evaluate":
			v := ""
			if strings.Contains(string(p), "return document.URL;") {
				v = docURL
			}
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
	if err := ReloadWithInitScript(context.Background(), dialFake(t, f), "targets.tv.initScript", "window.tizen = {};", appPage); err != nil {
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
		"Page.addScriptToEvaluateOnNewDocument", "Runtime.evaluate", "Page.reload", "Runtime.evaluate", "Runtime.evaluate",
		"Runtime.evaluate"}
	if !slices.Equal(got, want) {
		t.Fatalf("calls\n got %v\nwant %v", got, want)
	}
}

func TestReloadWithInitScriptSyntaxErrorLeavesThePage(t *testing.T) {
	f := newFakeCDP(t, initTable("complete", true))
	err := ReloadWithInitScript(context.Background(), dialFake(t, f), "targets.tv.initScript", "x", appPage)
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
	err := ReloadWithInitScript(context.Background(), dialFake(t, f), "targets.tv.initScript", "x", appPage)
	if errcode.CodeOf(err) != errcode.PrerequisiteMissing {
		t.Fatalf("err %v", err)
	}
}

func TestReloadWithInitScriptHonoursContext(t *testing.T) {
	f := newFakeCDP(t, initTable("loading", false))
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if err := ReloadWithInitScript(ctx, dialFake(t, f), "targets.tv.initScript", "x", appPage); err != context.DeadlineExceeded {
		t.Fatalf("err %v", err)
	}
}

var appPage = PageMatcher{Prefix: "http://127.0.0.1:8000/app/"}

// A reload that lands outside the target's page (a redirect, another navigation) never becomes the session's document.
func TestReloadWithInitScriptChecksTheDocument(t *testing.T) {
	f := newFakeCDP(t, initTableAt("complete", false, "http://127.0.0.1:8000/login?next=secret"))
	err := ReloadWithInitScript(context.Background(), dialFake(t, f), "targets.tv.initScript", "x", appPage)
	if errcode.CodeOf(err) != errcode.PreconditionFailed || !strings.Contains(err.Error(), "targets.tv.initScript") ||
		!strings.Contains(err.Error(), appPage.String()) || strings.Contains(err.Error(), "secret") {
		t.Fatalf("err %v", err)
	}
}

// dialogFake opens a dialog of kind when the client calls method, and reports each answer on answered.
func dialogFake(t *testing.T, method, kind string, answer cdpReply, answered chan<- string, base func(string, json.RawMessage) cdpReply) *fakeCDP {
	return newFakeCDP(t, func(m string, p json.RawMessage) cdpReply {
		switch m {
		case "Page.handleJavaScriptDialog":
			answered <- string(p)
			return answer
		case method:
			r := cdpReply{result: map[string]any{}}
			if base != nil {
				r = base(m, p)
			}
			r.event = `{"method":"Page.javascriptDialogOpening","params":{"type":` + kind + `,"message":"?"}}`
			return r
		}
		if base != nil {
			return base(m, p)
		}
		return cdpReply{result: map[string]any{}}
	})
}

func waitAnswer(t *testing.T, answered <-chan string) string {
	t.Helper()
	select {
	case got := <-answered:
		return got
	case <-time.After(10 * time.Second):
		t.Fatal("the dialog was never answered")
		return ""
	}
}

// An open dialog blocks the page: it is dismissed. Leaving the page is refused too: only Fahis's own reload may leave it.
func TestDialogsAreAnswered(t *testing.T) {
	for _, kind := range []string{`"confirm"`, `"beforeunload"`, `7`} {
		answered := make(chan string, 1)
		c := dialFake(t, dialogFake(t, "Test.open", kind, cdpReply{result: map[string]any{}}, answered, nil))
		if err := c.Call(context.Background(), "Test.open", nil, nil); err != nil {
			t.Fatal(err)
		}
		if got := waitAnswer(t, answered); !strings.Contains(got, `"accept":false`) {
			t.Errorf("%s: answered with %q, want a dismissal", kind, got)
		}
	}
}

// The leave-page prompt that Fahis's own reload raises is accepted; one raised after the reload is not.
func TestReloadAcceptsOnlyItsOwnLeavePrompt(t *testing.T) {
	answered := make(chan string, 1)
	f := dialogFake(t, "Page.reload", `"beforeunload"`, cdpReply{result: map[string]any{}}, answered, initTable("complete", false))
	c := dialFake(t, f)
	if err := ReloadWithInitScript(context.Background(), c, "targets.tv.initScript", "x", appPage); err != nil {
		t.Fatal(err)
	}
	if got := waitAnswer(t, answered); !strings.Contains(got, `"accept":true`) {
		t.Fatalf("reload prompt answered with %q", got)
	}
	later := make(chan string, 1)
	c2 := dialFake(t, dialogFake(t, "Test.open", `"beforeunload"`, cdpReply{result: map[string]any{}}, later, initTable("complete", false)))
	if err := ReloadWithInitScript(context.Background(), c2, "targets.tv.initScript", "x", appPage); err != nil {
		t.Fatal(err)
	}
	if err := c2.Call(context.Background(), "Test.open", nil, nil); err != nil {
		t.Fatal(err)
	}
	if got := waitAnswer(t, later); !strings.Contains(got, `"accept":false`) {
		t.Fatalf("a prompt after the reload answered with %q", got)
	}
}

// A dialog that closed on its own is no failure; any other failure to answer ends the connection with its cause.
func TestDialogAnswerFailure(t *testing.T) {
	answer := func(r cdpReply) *Client {
		c := dialFake(t, newFakeCDP(t, func(m string, _ json.RawMessage) cdpReply {
			if m == "Page.handleJavaScriptDialog" {
				return r
			}
			return cdpReply{result: map[string]any{}}
		}))
		c.answerDialog(false) // returns after the answer's reply was handled
		return c
	}
	if err := answer(cdpReply{code: -32000, msg: "No dialog is showing"}).Call(context.Background(), "Test.after", nil, nil); err != nil {
		t.Fatalf("a dialog that closed first broke the client: %v", err)
	}
	err := answer(cdpReply{code: -32602, msg: "Invalid parameters"}).Call(context.Background(), "Test.after", nil, nil)
	if errcode.CodeOf(err) != errcode.DriverError || !strings.Contains(err.Error(), "dialog") {
		t.Fatalf("err %v", err)
	}
}

// Leaving is allowed only until the reloaded document appears: a prompt raised while it loads is refused.
func TestReloadLeaveWindowEndsWithTheNewDocument(t *testing.T) {
	answered := make(chan string, 1)
	polls := 0
	f := newFakeCDP(t, func(m string, p json.RawMessage) cdpReply {
		switch {
		case m == "Page.handleJavaScriptDialog":
			answered <- string(p)
		case m == "Runtime.evaluate" && strings.Contains(string(p), "readyState"):
			polls++
			r := cdpReply{result: map[string]any{"result": map[string]any{"type": "string", "value": []string{"old", "loading", "complete"}[min(polls, 3)-1]}}}
			if polls == 3 {
				r.event = `{"method":"Page.javascriptDialogOpening","params":{"type":"beforeunload","message":"?"}}`
			}
			return r
		case m == "Runtime.evaluate" && strings.Contains(string(p), "return document.URL;"):
			return cdpReply{result: map[string]any{"result": map[string]any{"type": "string", "value": "http://127.0.0.1:8000/app/"}}}
		case m == "Runtime.evaluate":
			return cdpReply{result: map[string]any{"result": map[string]any{"type": "string", "value": ""}}}
		}
		return cdpReply{result: map[string]any{}}
	})
	if err := ReloadWithInitScript(context.Background(), dialFake(t, f), "targets.tv.initScript", "x", appPage); err != nil {
		t.Fatal(err)
	}
	if got := waitAnswer(t, answered); !strings.Contains(got, `"accept":false`) {
		t.Fatalf("a prompt while the new document loads answered with %q", got)
	}
}
