package target

import (
	"context"
	"strings"
	"testing"
)

// The app crashed in the previous test: the hub answers "not running, possibly crashed" to every read until the app is
// terminated or launched. The device is fine, so the pooled session is kept, not retired for a new one (minutes on a real phone).
func TestTestingBotIOSCrashedAppKeepsTheSession(t *testing.T) {
	srv, x := tbSetup(t)
	var warns []string
	x.Pool = NewTestingBotPool(func(m string) { warns = append(warns, m) })
	front := iosApp
	iosHub(t, srv, &front)
	c := tbIOSConfig(srv)
	ctx := context.Background()
	a, err := x.Open(ctx, tbOpts(t, c, "sess_r1_1", "a.fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Session.Close(ctx); err != nil {
		t.Fatal(err)
	}
	const refused = `{"value":{"error":"invalid element state","message":"The application under test with bundle id '` + iosApp + `' is not running, possibly crashed","stacktrace":""}}`
	crashed, terminated := true, 0
	exec, rect := srv.Hub["POST /execute/sync"], srv.Hub["GET /window/rect"]
	srv.Hub["GET /window/rect"] = func(b []byte) (int, string) {
		if crashed {
			return 400, refused
		}
		return rect(b)
	}
	srv.Hub["POST /execute/sync"] = func(b []byte) (int, string) {
		switch {
		case strings.Contains(string(b), "mobile: terminateApp") && strings.Contains(string(b), iosApp):
			crashed = false
			terminated++
			return 200, `{"value":false}`
		case strings.Contains(string(b), "mobile: activeAppInfo") && crashed:
			return 400, refused
		}
		return exec(b)
	}
	b, err := x.Open(ctx, tbOpts(t, c, "sess_r1_2", "b.fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Session.Close(context.Background()) })
	if n := count(srv)("POST", "/wd/hub/session"); n != 1 || terminated != 1 || len(warns) != 0 {
		t.Fatalf("sessions created %d, app terminated %d, warnings %v; want 1, 1, none", n, terminated, warns)
	}
}
