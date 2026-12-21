package target

import (
	"context"
	"strings"
	"testing"
)

// The app crashed in the previous test: the hub answers "not running, possibly crashed" to every read until the app is
// terminated or launched. The device is fine, so the pooled session is kept, not retired for a new one (minutes on a real phone).
func TestTestingBotIOSCrashedAppKeepsTheSession(t *testing.T) {
	created, terminated, warns := openAfterCrash(t, true)
	if created != 1 || terminated != 1 || len(warns) != 0 {
		t.Fatalf("sessions created %d, app terminated %d, warnings %v; want 1, 1, none", created, terminated, warns)
	}
}

// A session that still refuses after the terminate (an app reinstalled and never launched) is retired, not handed on.
func TestTestingBotIOSRefusingSessionIsRetired(t *testing.T) {
	created, terminated, warns := openAfterCrash(t, false)
	if created != 2 || terminated != 1 || len(warns) != 1 || !strings.Contains(warns[0], "no longer answers") {
		t.Fatalf("sessions created %d, app terminated %d, warnings %v; want 2, 1, one", created, terminated, warns)
	}
}

// openAfterCrash opens a pooled session twice; before the second Open the app crashed. cleared: terminating the app ends
// the hub's refusal; otherwise only a new session does.
func openAfterCrash(t *testing.T, cleared bool) (created, terminated int, warns []string) {
	t.Helper()
	srv, x := tbSetup(t)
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
	crashed := true
	refuses := func() bool { return crashed && count(srv)("DELETE", "/wd/hub/session/tbtest-session-1") == 0 }
	exec, rect := srv.Hub["POST /execute/sync"], srv.Hub["GET /window/rect"]
	srv.Hub["GET /window/rect"] = func(b []byte) (int, string) {
		if refuses() {
			return 400, refused
		}
		return rect(b)
	}
	srv.Hub["POST /execute/sync"] = func(b []byte) (int, string) {
		switch {
		case strings.Contains(string(b), "mobile: terminateApp") && strings.Contains(string(b), iosApp):
			crashed = !cleared
			terminated++
			return 200, `{"value":false}`
		case strings.Contains(string(b), "mobile: activeAppInfo") && refuses():
			return 400, refused
		}
		return exec(b)
	}
	b, err := x.Open(ctx, tbOpts(t, c, "sess_r1_2", "b.fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Session.Close(context.Background()) })
	return count(srv)("POST", "/wd/hub/session"), terminated, warns
}
