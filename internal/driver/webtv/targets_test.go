package webtv

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
		{"none", []Target{pg("file:///other/res/wgt/index.html")}, "", errcode.ElementNotFound},
		{"two matches", []Target{app, pg("file:///x/FahisDemo0/y.html")}, "", errcode.AmbiguousSelector},
		{"substring only", []Target{pg("file:///x/xFahisDemo0x/y.html")}, "", errcode.ElementNotFound},
		{"non-page ignored", []Target{{Type: "service_worker", URL: app.URL, WebSocketDebuggerURL: app.WebSocketDebuggerURL}}, "", errcode.ElementNotFound},
		{"segment must be followed by slash", []Target{pg("file:///x/FahisDemo0")}, "", errcode.ElementNotFound},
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
