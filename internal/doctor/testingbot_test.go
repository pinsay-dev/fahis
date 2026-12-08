package doctor

import (
	"context"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/i18n"
	"github.com/pinsay-dev/fahis/internal/testingbot"
	"github.com/pinsay-dev/fahis/internal/testingbot/tbtest"
)

func tbDoctor(t *testing.T, srv *tbtest.Server, withCreds bool, targets map[string]config.TestingBot) map[string]Result {
	t.Helper()
	getenv := func(k string) string {
		if withCreds && k == "TESTINGBOT_KEY" {
			return srv.Key
		}
		if withCreds && k == "TESTINGBOT_SECRET" {
			return srv.Secret
		}
		return ""
	}
	res := checkTestingBot(context.Background(), Env{Lang: i18n.EN, Getenv: getenv,
		TestingBot: &TestingBotEnv{APIURL: srv.APIURL(), Targets: targets}})
	out := map[string]Result{}
	for _, r := range res {
		out[r.ID] = r
	}
	if len(out) != 3 {
		t.Fatalf("results: %+v", res)
	}
	return out
}

func TestTestingBotChecksPass(t *testing.T) {
	srv := tbtest.New(t)
	r := tbDoctor(t, srv, true, map[string]config.TestingBot{"cloud": {Device: "Galaxy S23"}})
	for id, res := range r {
		if res.Status != Pass {
			t.Errorf("%s: %+v", id, res)
		}
	}
	if got := r["testingbot.account"].Evidence; got != "plan Free Trial, 1 concurrent mobile session(s), 60 min left" {
		t.Errorf("account evidence %q", got)
	}
	if got := r["testingbot.devices"].Evidence; got != "cloud: 1 match(es), e.g. Galaxy S23 13.0" {
		t.Errorf("devices evidence %q", got)
	}
	for _, req := range srv.Requests {
		if req.Method != "GET" {
			t.Errorf("non-read request %s %s", req.Method, req.Path)
		}
	}
}

func TestTestingBotNoTargetsChecksCatalog(t *testing.T) {
	srv := tbtest.New(t)
	srv.User.Unlimited = true
	r := tbDoctor(t, srv, true, nil)
	if r["testingbot.devices"].Evidence != "catalog reachable (2 android devices)" || r["testingbot.devices"].Status != Pass {
		t.Errorf("%+v", r["testingbot.devices"])
	}
	if !strings.HasSuffix(r["testingbot.account"].Evidence, "unlimited minutes") {
		t.Errorf("%+v", r["testingbot.account"])
	}
}

func TestTestingBotMissingCredentials(t *testing.T) {
	srv := tbtest.New(t)
	r := tbDoctor(t, srv, false, nil)
	c := r["testingbot.credentials"]
	if c.Status != Fail || !strings.Contains(c.Summary, "TestingBot credentials are not set") || !strings.Contains(c.Fix, "export TESTINGBOT_KEY=") {
		t.Errorf("%+v", c)
	}
	if r["testingbot.account"].Status != NotApplicable || r["testingbot.devices"].Status != NotApplicable {
		t.Errorf("%+v", r)
	}
	if len(srv.Requests) != 0 {
		t.Errorf("requests: %+v", srv.Requests)
	}
}

func TestTestingBotAccountStates(t *testing.T) {
	srv := tbtest.New(t)
	srv.User.OutOfMinutes = true
	r := tbDoctor(t, srv, true, nil)
	if a := r["testingbot.account"]; a.Status != Fail || a.Summary != "the TestingBot account has no minutes left" {
		t.Errorf("%+v", a)
	}

	srv = tbtest.New(t)
	srv.User.Seconds = 300
	if a := tbDoctor(t, srv, true, nil)["testingbot.account"]; a.Status != Warn {
		t.Errorf("%+v", a)
	}

	srv = tbtest.New(t)
	res := checkTestingBot(context.Background(), Env{Lang: i18n.EN, Getenv: func(k string) string { return "wrong" },
		TestingBot: &TestingBotEnv{APIURL: srv.APIURL()}})
	if len(res) != 3 || res[1].Status != Fail || !strings.Contains(res[1].Summary, "rejected the credentials") {
		t.Errorf("a rejected credential must fail: %+v", res)
	}
}

func TestTestingBotUnmatchedTarget(t *testing.T) {
	srv := tbtest.New(t)
	r := tbDoctor(t, srv, true, map[string]config.TestingBot{"cloud": {Device: "Nokia 3310"}})
	d := r["testingbot.devices"]
	if d.Status != Fail || !strings.Contains(d.Summary, "no TestingBot android device matches") {
		t.Errorf("%+v", d)
	}
}

func TestTestingBotNilEnvListsNothing(t *testing.T) {
	for _, r := range Run(context.Background(), Env{Lang: i18n.EN, Getenv: func(string) string { return "" }}) {
		if strings.HasPrefix(r.ID, "testingbot.") {
			t.Errorf("unexpected %s", r.ID)
		}
	}
}

func TestTestingBotDevicesUseTheTargetsPlatform(t *testing.T) {
	srv := tbtest.New(t)
	srv.Devices = append(srv.Devices, testingbot.Device{ID: 77, Name: "iPhone 17 Pro", ModelNumber: "A3101", PlatformName: "iOS", Version: "26.5", Available: true})
	getenv := func(k string) string {
		return map[string]string{"TESTINGBOT_KEY": srv.Key, "TESTINGBOT_SECRET": srv.Secret}[k]
	}
	run := func(device string) Result {
		for _, r := range checkTestingBot(context.Background(), Env{Lang: i18n.EN, Getenv: getenv, TestingBot: &TestingBotEnv{
			APIURL: srv.APIURL(), Targets: map[string]config.TestingBot{"phone": {Device: device}}, Platforms: map[string]string{"phone": "ios"}}}) {
			if r.ID == "testingbot.devices" {
				return r
			}
		}
		t.Fatal("no devices check")
		return Result{}
	}
	if r := run("iPhone 17 Pro"); r.Status != Pass || r.Evidence != "phone: 1 match(es), e.g. iPhone 17 Pro 26.5" {
		t.Errorf("%+v", r)
	}
	if r := run("Galaxy S23"); r.Status != Fail || !strings.Contains(r.Summary, "no TestingBot ios device matches") {
		t.Errorf("%+v", r)
	}
}
