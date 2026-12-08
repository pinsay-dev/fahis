package target

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/testingbot/tbtest"
)

func tbConfig(srv *tbtest.Server, mod func(*config.TestingBot)) config.Config {
	tb := &config.TestingBot{AppURL: "tb://app", Device: "Galaxy S23", HubURL: srv.HubURL(), APIURL: srv.APIURL()}
	if mod != nil {
		mod(tb)
	}
	t := config.Target{Platform: "android", App: demoApp, TestingBot: tb}
	c := cfg(map[string]config.Target{"cloud": t}, demoApp)
	c.Timeouts.TestMs = 120000
	return c
}

func tbSetup(t *testing.T) (*tbtest.Server, *TestingBot) {
	t.Helper()
	srv := tbtest.New(t)
	t.Setenv("TESTINGBOT_KEY", srv.Key)
	t.Setenv("TESTINGBOT_SECRET", srv.Secret)
	return srv, &TestingBot{}
}

func tbOpts(t *testing.T, c config.Config, id, test string) Options {
	return Options{Config: c, TargetName: "cloud", SessionID: id, Home: t.TempDir(), TestName: test}
}

func count(srv *tbtest.Server) func(method, path string) int {
	return func(method, path string) int {
		n := 0
		for _, r := range srv.Requests {
			if r.Method == method && r.Path == path {
				n++
			}
		}
		return n
	}
}

func TestTestingBotHappyPath(t *testing.T) {
	srv, x := tbSetup(t)
	c := tbConfig(srv, nil)
	got, err := x.Open(context.Background(), tbOpts(t, c, "s1", ""))
	if err != nil {
		t.Fatal(err)
	}
	ci := got.Cloud
	if ci == nil || ci.Provider != "testingbot" || ci.SessionID != "tbtest-session-1" || ci.DeviceName != "Galaxy S23" ||
		ci.OSVersion != "Android 13" || ci.Model != "SM-S911B" || ci.DashboardURL != "https://testingbot.com/members/tests/56214036" {
		t.Fatalf("cloud: %+v", ci)
	}
	if got.Capabilities[driver.CapVideo].Status != driver.Unsupported("").Status {
		t.Fatalf("video cap: %+v", got.Capabilities[driver.CapVideo])
	}
	var create []byte
	for _, r := range srv.Requests {
		if !r.Auth {
			t.Fatalf("request without valid auth: %+v", r)
		}
		if r.Method == "POST" && r.Path == "/wd/hub/session" {
			create = r.Body
		}
	}
	raw := string(create)
	for _, want := range []string{`"public":false`, `"screenrecorder":false`, `"recordLogs":false`} {
		if !strings.Contains(raw, want) {
			t.Errorf("create body lacks %s: %s", want, raw)
		}
	}
	if strings.Contains(raw, srv.Key) || strings.Contains(raw, srv.Secret) {
		t.Errorf("credentials in create body: %s", raw)
	}
	var probe map[string]any
	if json.Unmarshal(create, &probe) != nil {
		t.Fatal("create body is not JSON")
	}
	if err := got.ClearData(context.Background()); err != nil {
		t.Fatalf("clear data: %v", err)
	}
	if err := got.Session.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestTestingBotMissingEnv(t *testing.T) {
	srv := tbtest.New(t)
	t.Setenv("TESTINGBOT_KEY", "")
	t.Setenv("TESTINGBOT_SECRET", "")
	t.Setenv("TB_KEY", "")
	t.Setenv("TB_SECRET", "")
	_, err := (&TestingBot{}).Open(context.Background(), tbOpts(t, tbConfig(srv, nil), "s1", ""))
	wantCode(t, err, errcode.PrerequisiteMissing)
	if !strings.Contains(err.Error(), "TESTINGBOT_KEY") || !strings.Contains(err.Error(), "TESTINGBOT_SECRET") {
		t.Fatalf("message: %v", err)
	}
	if len(srv.Requests) != 0 {
		t.Fatalf("requests: %+v", srv.Requests)
	}
}

func TestTestingBotOutOfMinutes(t *testing.T) {
	srv, x := tbSetup(t)
	srv.User.OutOfMinutes = true
	_, err := x.Open(context.Background(), tbOpts(t, tbConfig(srv, nil), "s1", ""))
	wantCode(t, err, errcode.PrerequisiteMissing)
	if count(srv)("POST", "/wd/hub/session") != 0 {
		t.Fatal("created a session")
	}
}

func TestTestingBotNoDeviceMatch(t *testing.T) {
	srv, x := tbSetup(t)
	_, err := x.Open(context.Background(), tbOpts(t, tbConfig(srv, func(tb *config.TestingBot) { tb.Device = "Nokia 3310" }), "s1", ""))
	wantCode(t, err, errcode.InvalidInput)
	if count(srv)("POST", "/wd/hub/session") != 0 {
		t.Fatal("created a session")
	}
}

func TestTestingBotAllocationTimeout(t *testing.T) {
	srv, x := tbSetup(t)
	srv.CreateDelay = 2 * time.Second
	x.allocOverride = 200 * time.Millisecond
	_, err := x.Open(context.Background(), tbOpts(t, tbConfig(srv, nil), "s1", ""))
	wantCode(t, err, errcode.ResourceLimit)
	if !strings.Contains(err.Error(), "concurrency limit (1)") {
		t.Fatalf("message: %v", err)
	}
}

func TestTestingBotPoolReusesSession(t *testing.T) {
	srv, x := tbSetup(t)
	var warns []string
	x.Pool = NewTestingBotPool(func(m string) { warns = append(warns, m) })
	c := tbConfig(srv, nil)
	ctx := context.Background()
	a, err := x.Open(ctx, tbOpts(t, c, "sess_r1_1", "a.fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := x.Open(ctx, tbOpts(t, c, "sess_r1_2", "b.fahis.yaml")); errcode.CodeOf(err) != errcode.SessionBusy {
		t.Fatalf("second open while busy: %v", err)
	}
	a.Report(ctx, CloudOutcome{TestName: "a.fahis.yaml", Passed: true})
	if err := a.Session.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if n := count(srv)("DELETE", "/wd/hub/session/tbtest-session-1"); n != 0 {
		t.Fatalf("close deleted a pooled session (%d)", n)
	}
	b, err := x.Open(ctx, tbOpts(t, c, "sess_r1_2", "b.fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if n := count(srv)("POST", "/wd/hub/session"); n != 1 {
		t.Fatalf("creates: %d", n)
	}
	b.Report(ctx, CloudOutcome{TestName: "b.fahis.yaml", Passed: false})
	if err := b.Session.Close(ctx); err != nil {
		t.Fatal(err)
	}
	x.Pool.Shutdown(ctx)
	if len(warns) != 0 {
		t.Fatalf("warnings: %v", warns)
	}
	if len(srv.Updates) != 1 {
		t.Fatalf("updates: %v", srv.Updates)
	}
	u := srv.Updates[0]
	if u.Get("test[success]") != "0" || u.Get("test[status_message]") != "1 passed, 1 failed; first failure: b.fahis.yaml" || u.Get("test[name]") != "fahis run r1" {
		t.Fatalf("verdict: %v", u)
	}
	if n := count(srv)("DELETE", "/wd/hub/session/tbtest-session-1"); n != 1 {
		t.Fatalf("deletes: %d", n)
	}
}

func TestTestingBotSessionPerTest(t *testing.T) {
	srv, x := tbSetup(t)
	x.Pool = NewTestingBotPool(nil)
	c := tbConfig(srv, func(tb *config.TestingBot) { tb.SessionPerTest = true })
	ctx := context.Background()
	for i, test := range []string{"a.fahis.yaml", "b.fahis.yaml"} {
		o, err := x.Open(ctx, tbOpts(t, c, "sess_r1_"+string(rune('1'+i)), test))
		if err != nil {
			t.Fatal(err)
		}
		o.Report(ctx, CloudOutcome{TestName: test, Passed: true})
		if err := o.Session.Close(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(srv)("POST", "/wd/hub/session"); n != 2 {
		t.Fatalf("creates: %d", n)
	}
	if len(srv.Updates) != 2 || srv.Updates[0].Get("test[name]") != "a.fahis.yaml" || srv.Updates[1].Get("test[name]") != "b.fahis.yaml" || srv.Updates[0].Get("test[success]") != "1" {
		t.Fatalf("updates: %v", srv.Updates)
	}
	if n := count(srv)("DELETE", "/wd/hub/session/tbtest-session-1"); n != 2 {
		t.Fatalf("deletes: %d", n)
	}
}

func TestTestingBotMCPVerdict(t *testing.T) {
	srv, x := tbSetup(t)
	o, err := x.Open(context.Background(), tbOpts(t, tbConfig(srv, nil), "mcp-1", ""))
	if err != nil {
		t.Fatal(err)
	}
	if err := o.Session.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(srv.Updates) != 1 {
		t.Fatalf("updates: %v", srv.Updates)
	}
	u := srv.Updates[0]
	if _, has := map[string][]string(url.Values(u))["test[success]"]; has || u.Get("test[name]") != "fahis mcp mcp-1" {
		t.Fatalf("verdict: %v", u)
	}
	if count(srv)("DELETE", "/wd/hub/session/tbtest-session-1") != 1 {
		t.Fatal("session not deleted")
	}
}

func TestTestingBotRedactsSecrets(t *testing.T) {
	srv, x := tbSetup(t)
	srv.Hub["POST /execute/sync"] = func(body []byte) (int, string) {
		if strings.Contains(string(body), "activateApp") {
			return 500, `{"status":13,"value":{"error":"unknown error","message":"boom ` + srv.Secret + `"}}`
		}
		return 200, `{"value":null}`
	}
	o := tbOpts(t, tbConfig(srv, nil), "s1", "")
	o.Launch = true
	_, err := x.Open(context.Background(), o)
	if err == nil || strings.Contains(err.Error(), srv.Secret) {
		t.Fatalf("error: %v", err)
	}

	srv.Hub["POST /execute/sync"] = nil
	delete(srv.Hub, "POST /execute/sync")
	got, err := x.Open(context.Background(), tbOpts(t, tbConfig(srv, nil), "s2", ""))
	if err != nil {
		t.Fatal(err)
	}
	p := got.Session.RedactPolicy()
	if s := redact.Text("k "+srv.Key+" s "+srv.Secret, p); strings.Contains(s, srv.Key) || strings.Contains(s, srv.Secret) {
		t.Fatalf("policy keeps credentials: %q", s)
	}
}

func TestTestingBotRefusals(t *testing.T) {
	srv, x := tbSetup(t)
	c := tbConfig(srv, nil)
	o := tbOpts(t, c, "s1", "")
	o.ReadOnly = true
	_, err := x.Open(context.Background(), o)
	wantCode(t, err, errcode.UnsupportedCapability)
	c.AllowedApps = nil
	_, err = x.Open(context.Background(), tbOpts(t, c, "s1", ""))
	wantCode(t, err, errcode.PolicyDenied)
	c2 := cfg(map[string]config.Target{"cloud": androidTarget()}, demoApp)
	_, err = x.Open(context.Background(), tbOpts(t, c2, "s1", ""))
	wantCode(t, err, errcode.InvalidInput)
}

func TestRunID(t *testing.T) {
	for in, want := range map[string]string{"sess_abc_3": "abc", "sess_a_b_2": "a_b", "mcp-1": "mcp-1", "sess_x": "sess_x"} {
		if got := runID(in); got != want {
			t.Errorf("runID(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTestingBotDroppedSessionStillGetsItsVerdict(t *testing.T) {
	srv, x := tbSetup(t)
	x.Pool = NewTestingBotPool(nil)
	c := tbConfig(srv, nil)
	ctx := context.Background()
	a, err := x.Open(ctx, tbOpts(t, c, "sess_r1_1", "a.fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	a.Report(ctx, CloudOutcome{TestName: "a.fahis.yaml", Passed: true})
	if err := a.Session.Close(ctx); err != nil {
		t.Fatal(err)
	}
	srv.Hub["GET /appium/device/current_package"] = func([]byte) (int, string) {
		return 404, `{"message":"Session tbtest-session-1 ended (idleTimeout 120 s)"}`
	}
	srv.SessionID = "tbtest-session-2"
	b, err := x.Open(ctx, tbOpts(t, c, "sess_r1_2", "b.fahis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if b.Cloud.SessionID != "tbtest-session-2" || count(srv)("POST", "/wd/hub/session") != 2 {
		t.Fatalf("no new session: %+v", b.Cloud)
	}
	if count(srv)("PUT", "/v1/tests/tbtest-session-1") != 1 || len(srv.Updates) != 1 || srv.Updates[0].Get("test[success]") != "1" {
		t.Fatalf("verdict: %v", srv.Updates)
	}
	if count(srv)("DELETE", "/wd/hub/session/tbtest-session-1") != 0 {
		t.Fatal("deleted the ended session")
	}
}
