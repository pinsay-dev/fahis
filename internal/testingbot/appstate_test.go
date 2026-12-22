package testingbot_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver/android"
	"github.com/pinsay-dev/fahis/internal/testingbot"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// memHub is a hub with a fixed session whose every request is answered with status and body; bodies lists what was sent.
func memHub(status int, body string, bodies *[]string) *android.UIA2 {
	return &android.UIA2{BaseURL: "https://hub.test/wd/hub", SessionID: "abc", Remote: &android.RemoteHub{Authorization: "Basic x"},
		Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			b, err := io.ReadAll(r.Body)
			if err != nil {
				return nil, fmt.Errorf("read request body: %w", err)
			}
			*bodies = append(*bodies, string(b))
			return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}},
				Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
		})}
}

func TestAppState(t *testing.T) {
	var bodies []string
	state, err := testingbot.AppState(memHub(200, `{"value":1}`, &bodies))(context.Background(), demoPkg)
	if err != nil || state != 1 {
		t.Fatalf("state=%d err=%v", state, err)
	}
	if want := `{"script":"mobile: queryAppState","args":[{"appId":"` + demoPkg + `"}]}`; len(bodies) != 1 || !sameJSON(t, bodies[0], want) {
		t.Fatalf("bodies = %q, want [%s]", bodies, want)
	}
}

func TestAppStateHubError(t *testing.T) {
	var bodies []string
	hub := memHub(500, `{"value":{"error":"unknown error","message":"boom"}}`, &bodies)
	if state, err := testingbot.AppState(hub)(context.Background(), demoPkg); err == nil {
		t.Fatalf("state=%d, want an error", state)
	}
}
