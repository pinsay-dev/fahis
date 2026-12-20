package webtv

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func pg(url string) Target {
	return Target{ID: url, Type: "page", URL: url, WebSocketDebuggerURL: "ws://127.0.0.1:1/devtools/page/x"}
}

func TestSelectAppPage(t *testing.T) {
	const seg = "FahisDemo0"
	app := pg("file:///opt/usr/globalapps/FahisDemo0/res/wgt/index.html")
	cases := []struct {
		name string
		ts   []Target
		want string
		code errcode.Code
	}{
		{"unrelated first, app second", []Target{pg("file:///other/res/wgt/index.html"), app}, app.ID, ""},
		{"none", []Target{pg("file:///other/res/wgt/index.html")}, "", errcode.PrerequisiteMissing},
		{"two matches", []Target{app, pg("file:///x/FahisDemo0/y.html")}, "", errcode.AmbiguousSelector},
		{"substring only", []Target{pg("file:///x/xFahisDemo0x/y.html")}, "", errcode.PrerequisiteMissing},
		{"non-page ignored", []Target{{Type: "service_worker", URL: app.URL, WebSocketDebuggerURL: app.WebSocketDebuggerURL}}, "", errcode.PrerequisiteMissing},
		{"segment must be followed by slash", []Target{pg("file:///x/FahisDemo0")}, "", errcode.PrerequisiteMissing},
		{"non-loopback ws", []Target{{Type: "page", URL: app.URL, WebSocketDebuggerURL: "ws://evil.example/x"}}, "", errcode.PolicyDenied},
	}
	for _, tc := range cases {
		got, err := SelectAppPage(tc.ts, seg)
		if tc.code != "" {
			if errcode.CodeOf(err) != tc.code {
				t.Errorf("%s: err %v", tc.name, err)
			}
			continue
		}
		if err != nil || got.ID != tc.want {
			t.Errorf("%s: got %v err %v", tc.name, got.ID, err)
		}
	}
	if _, err := SelectAppPage(nil, ""); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Errorf("empty segment: %v", err)
	}
}

func TestPageTargets(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/json/list" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode([]Target{pg("file:///a/"), pg("file:///b/")})
	}))
	defer srv.Close()
	ts, err := PageTargets(context.Background(), srv.URL)
	if err != nil || len(ts) != 2 {
		t.Fatalf("ts=%v err=%v", ts, err)
	}
	if _, err := PageTargets(context.Background(), "http://example.com"); errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Errorf("non-loopback: %v", err)
	}
	if _, err := PageTargets(context.Background(), "https://127.0.0.1"); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Errorf("scheme: %v", err)
	}
}

func TestSelectPagePrefixAndRedaction(t *testing.T) {
	ws := "ws://127.0.0.1:9222/devtools/page/"
	remote := Target{ID: "r", Type: "page", URL: "https://staging.example.com/tv/index.html?token=secret#frag", WebSocketDebuggerURL: ws + "r"}
	other := Target{ID: "o", Type: "page", URL: "https://staging.example.com/other/?token=secret", WebSocketDebuggerURL: ws + "o"}
	got, err := SelectPage([]Target{other, remote}, PageMatcher{Prefix: "https://staging.example.com/tv/"}, "")
	if err != nil || got.ID != "r" {
		t.Fatalf("prefix on a remote origin with a loopback WebSocket: %+v %v", got, err)
	}
	// The query is not part of what a prefix sees.
	if _, err := SelectPage([]Target{remote}, PageMatcher{Prefix: "https://staging.example.com/tv/index.html?token"}, ""); errcode.CodeOf(err) != errcode.PrerequisiteMissing {
		t.Fatalf("prefix matched the query: %v", err)
	}
	_, err = SelectPage([]Target{other}, PageMatcher{Prefix: "https://staging.example.com/tv/"}, "set targets.tv.page")
	if errcode.CodeOf(err) != errcode.PrerequisiteMissing {
		t.Fatalf("none: %v", err)
	}
	msg := err.Error()
	if strings.Contains(msg, "secret") || strings.Contains(msg, "frag") || !strings.Contains(msg, "https://staging.example.com/other/") || !strings.HasSuffix(msg, "; set targets.tv.page") {
		t.Fatalf("message: %q", msg)
	}
	if _, err := SelectPage(nil, PageMatcher{Segment: "a", Prefix: "http://x/"}, ""); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("two matchers: %v", err)
	}
}

func TestReadVersionEndpointDown(t *testing.T) {
	_, err := ReadVersion(context.Background(), "http://127.0.0.1:1")
	if errcode.CodeOf(err) != errcode.PrerequisiteMissing || !strings.Contains(err.Error(), "--remote-debugging-port=1") {
		t.Fatalf("got %v", err)
	}
	var ue *url.Error
	if !errors.As(err, &ue) || errors.Unwrap(err) == nil {
		t.Fatalf("the transport error is not kept as the cause: %v", err)
	}
	if _, err := ReadVersion(context.Background(), "http://10.0.0.1:9222"); errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("non-loopback: %v", err)
	}
}

func TestPageMatcherMatches(t *testing.T) {
	m := PageMatcher{Prefix: "HTTP://LOCALHOST:8080/app/"}
	if !m.Matches("http://localhost:8080/app/index.html?x=1#f") {
		t.Fatal("scheme and host must compare case-insensitively")
	}
	if (PageMatcher{Prefix: "http://localhost:8080/App/"}).Matches("http://localhost:8080/app/index.html") {
		t.Fatal("the path must stay case sensitive")
	}
	if !(PageMatcher{}).Matches("https://anything.example/x") {
		t.Fatal("the zero matcher matches every document")
	}
}
