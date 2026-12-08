package doctor

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"time"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/i18n"
	"github.com/pinsay-dev/fahis/internal/testingbot"
)

const (
	testingBotTimeout   = 30 * time.Second
	testingBotLowSecond = 600
)

// TestingBotEnv enables the TestingBot checks; Env.TestingBot nil means they are not applicable and not listed.
type TestingBotEnv struct {
	APIURL  string                       // "" -> default
	Targets map[string]config.TestingBot // targets to check against the catalog (may be empty)
	// Platforms is each target's platform ("android" or "ios"); a target not listed is android.
	Platforms map[string]string
	HTTP      *http.Client // nil -> default; tests inject
}

// checkTestingBot runs the read-only TestingBot checks (GET /v1/user, GET /v1/devices). It starts no session.
func checkTestingBot(ctx context.Context, env Env) []Result {
	if env.TestingBot == nil {
		return nil
	}
	tbe := env.TestingBot
	lang := env.Lang

	creds, err := testingbot.LoadCredentials(env.Getenv)
	if err != nil {
		msg := err.Error()
		if e, ok := errcode.As(err); ok {
			msg = e.Message
		}
		skip := func(id string) Result {
			return Result{ID: id, Status: NotApplicable, Summary: i18n.T(lang, "doctor.testingbot.skipped"), Evidence: "TestingBot credentials are missing"}
		}
		return []Result{
			{
				ID: "testingbot.credentials", Status: Fail, Summary: msg, Evidence: msg,
				Fix: i18n.T(lang, "doctor.testingbot.credentials.fix"),
			},
			skip("testingbot.account"),
			skip("testingbot.devices"),
		}
	}
	api := &testingbot.API{BaseURL: tbe.APIURL, Creds: creds, HTTP: tbe.HTTP}
	return []Result{
		{ID: "testingbot.credentials", Status: Pass, Summary: i18n.T(lang, "doctor.testingbot.credentials.summary")},
		testingBotAccount(ctx, lang, api),
		testingBotDevices(ctx, lang, api, tbe.Targets, tbe.Platforms),
	}
}

func apiMessage(err error) string {
	if e, ok := errcode.As(err); ok {
		return e.Message
	}
	return err.Error()
}

func testingBotAccount(ctx context.Context, lang i18n.Lang, api *testingbot.API) Result {
	const id = "testingbot.account"
	u, err := api.User(ctx)
	if err != nil {
		msg := apiMessage(err)
		return Result{ID: id, Status: Fail, Summary: msg, Evidence: msg, Fix: i18n.T(lang, "doctor.testingbot.account.fix")}
	}
	if u.OutOfMinutes {
		return Result{
			ID: id, Status: Fail, Summary: i18n.T(lang, "doctor.testingbot.account.out_of_minutes"),
			Evidence: fmt.Sprintf("plan %s, %d concurrent mobile session(s), 0 min left", u.Plan, u.MaxConcurrentMobile),
			Fix:      i18n.T(lang, "doctor.testingbot.account.fix"),
		}
	}
	left := "unlimited minutes"
	if !u.Unlimited {
		left = fmt.Sprintf("%d min left", u.Seconds/60)
	}
	evidence := fmt.Sprintf("plan %s, %d concurrent mobile session(s), %s", u.Plan, u.MaxConcurrentMobile, left)
	if !u.Unlimited && u.Seconds < testingBotLowSecond {
		return Result{ID: id, Status: Warn, Summary: i18n.T(lang, "doctor.testingbot.account.low"), Evidence: evidence, Fix: i18n.T(lang, "doctor.testingbot.account.fix")}
	}
	return Result{ID: id, Status: Pass, Summary: i18n.T(lang, "doctor.testingbot.account.summary"), Evidence: evidence}
}

func testingBotDevices(ctx context.Context, lang i18n.Lang, api *testingbot.API, targets map[string]config.TestingBot, platforms map[string]string) Result {
	const id = "testingbot.devices"
	if len(targets) == 0 {
		devs, err := api.Devices(ctx, "android", false)
		if err != nil {
			msg := apiMessage(err)
			return Result{ID: id, Status: Fail, Summary: msg, Evidence: msg}
		}
		return Result{
			ID: id, Status: Pass, Summary: i18n.T(lang, "doctor.testingbot.devices.catalog"),
			Evidence: fmt.Sprintf("catalog reachable (%d android devices)", len(devs)),
		}
	}
	names := make([]string, 0, len(targets))
	for n := range targets {
		names = append(names, n)
	}
	sort.Strings(names)
	evidence := ""
	for _, n := range names {
		platform := "android"
		if platforms[n] == "ios" {
			platform = "ios"
		}
		sel, err := testingbot.Resolve(ctx, api, platform, targets[n])
		if err != nil {
			msg := apiMessage(err)
			return Result{ID: id, Status: Fail, Summary: msg, Evidence: n + ": " + msg, Fix: i18n.T(lang, "doctor.testingbot.devices.fix")}
		}
		if evidence != "" {
			evidence += "; "
		}
		evidence += fmt.Sprintf("%s: %d match(es), e.g. %s %s", n, sel.Matches, sel.Device.Name, sel.Device.Version)
	}
	return Result{ID: id, Status: Pass, Summary: i18n.T(lang, "doctor.testingbot.devices.summary"), Evidence: evidence}
}
