package testingbot_test

import (
	"context"
	"testing"

	"github.com/pinsay-dev/fahis/internal/testingbot"
	"github.com/pinsay-dev/fahis/internal/testingbot/tbtest"
)

func TestAppState(t *testing.T) {
	s := tbtest.New(t)
	s.Hub = map[string]func([]byte) (int, string){
		"POST /execute/sync": func([]byte) (int, string) { return 200, `{"value":1}` },
	}
	state, err := testingbot.AppState(newHub(t, s))(context.Background(), demoPkg)
	if err != nil || state != 1 {
		t.Fatalf("state=%d err=%v", state, err)
	}
	bodies := executeBodies(s)
	if want := `{"script":"mobile: queryAppState","args":[{"appId":"` + demoPkg + `"}]}`; len(bodies) != 1 || !sameJSON(t, bodies[0], want) {
		t.Fatalf("bodies = %q, want [%s]", bodies, want)
	}
}

func TestAppStateHubError(t *testing.T) {
	s := tbtest.New(t)
	s.Hub = map[string]func([]byte) (int, string){
		"POST /execute/sync": func([]byte) (int, string) {
			return 500, `{"value":{"error":"unknown error","message":"boom"}}`
		},
	}
	if state, err := testingbot.AppState(newHub(t, s))(context.Background(), demoPkg); err == nil {
		t.Fatalf("state=%d, want an error", state)
	}
}
