package testingbot

import (
	"strings"
	"time"

	"github.com/pinsay-dev/fahis/internal/config"
)

// CapsInput is everything the capability map depends on.
type CapsInput struct {
	Platform string // "android" | "ios"
	TB       config.TestingBot
	Sel      Selection
	AppURL   string // tb://… or https://…
	Name     string // session name (D7)
	Build    string // build (D7)
	NoLaunch bool   // install the app, do not start it
}

// Caps returns the W3C firstMatch capability map for POST /session (PLAN D1, D8). It never contains credentials.
func Caps(in CapsInput) map[string]any {
	ios := in.Platform == "ios"
	caps := map[string]any{
		"platformName":          "Android",
		"appium:automationName": "UiAutomator2",
		"appium:app":            in.AppURL,
	}
	if ios {
		caps["platformName"] = "iOS"
		caps["appium:automationName"] = "XCUITest"
	}
	if in.NoLaunch {
		caps["appium:autoLaunch"] = false
	}
	// Always the resolved catalog device's exact name and version (Resolve prefers a free one): TestingBot does not
	// read '*' patterns, and a request it cannot match waits with no answer.
	if in.Sel.Device.Name != "" {
		caps["appium:deviceName"] = in.Sel.Device.Name
		if in.Sel.Device.Version != "" {
			caps["appium:platformVersion"] = in.Sel.Device.Version
		}
	} else {
		caps["appium:deviceName"] = in.TB.Device
		if in.TB.Version != "" {
			caps["appium:platformVersion"] = in.TB.Version
		}
	}
	// iOS: language/locale are simulator-only in XCUITest; the locale goes into launch arguments instead.
	if l := in.TB.Locale; l != "" && !ios {
		lang, region, _ := strings.Cut(l, "-")
		caps["appium:language"] = lang
		if region != "" {
			caps["appium:locale"] = region
		}
	}
	// A session whose logs TestingBot records for the user keeps the whole device log.
	if !ios && recordLogs(in.TB.LogsMode()) == false {
		caps["appium:logcatFilterSpecs"] = logcatFilter
	}
	tbo := map[string]any{
		"realDevice":     in.TB.IsRealDevice(),
		"public":         false,
		"screenrecorder": in.TB.CloudVideo,
		"screenshot":     in.TB.CloudScreenshots,
		"recordLogs":     recordLogs(in.TB.LogsMode()),
		"idletimeout":    int(in.TB.Idle() / time.Second),
		"maxduration":    int(in.TB.MaxDuration() / time.Second),
		"name":           in.Name,
		"build":          in.Build,
	}
	if in.TB.AppiumVersion != "" {
		tbo["appiumVersion"] = in.TB.AppiumVersion
	}
	if in.TB.PhoneOnly {
		tbo["phoneOnly"] = true
	}
	if in.TB.TabletOnly {
		tbo["tabletOnly"] = true
	}
	if in.TB.TunnelIdentifier != "" {
		tbo["tunnelIdentifier"] = in.TB.TunnelIdentifier
	}
	if ios && in.TB.ResigningEnabled != nil {
		tbo["resigningEnabled"] = *in.TB.ResigningEnabled
	}
	caps["tb:options"] = tbo
	return caps
}

func recordLogs(mode string) any {
	switch mode {
	case "strip-parameters":
		return "strip-parameters"
	case "full":
		return true
	}
	return false
}

// PrivacyWarnings returns one warning per cloud opt-in (video, screenshots, logs), PLAN D8.
func PrivacyWarnings(tb config.TestingBot) []string {
	const f = "TestingBot cloud %s is on: what TestingBot records is outside Fahis's redaction"
	var w []string
	add := func(what string) { w = append(w, strings.Replace(f, "%s", what, 1)) }
	if tb.CloudVideo {
		add("video")
	}
	if tb.CloudScreenshots {
		add("screenshots")
	}
	if m := tb.LogsMode(); m == "strip-parameters" || m == "full" {
		add("logs")
	}
	return w
}

// BuildName returns the D7 build: tb.Build > TESTINGBOT_BUILD > CI variables > "fahis <yyyy-mm-dd>" (now in UTC).
func BuildName(tb config.TestingBot, getenv func(string) string, now time.Time) string {
	if tb.Build != "" {
		return tb.Build
	}
	if v := getenv("TESTINGBOT_BUILD"); v != "" {
		return v
	}
	pair := func(a, b string) string {
		x, y := getenv(a), getenv(b)
		if x == "" || y == "" {
			return ""
		}
		return x + " #" + y
	}
	var ci string
	switch {
	case getenv("GITHUB_ACTIONS") == "true":
		ci = pair("GITHUB_REPOSITORY", "GITHUB_RUN_NUMBER")
	}
	if ci == "" && getenv("GITLAB_CI") != "" {
		ci = pair("CI_PROJECT_PATH", "CI_PIPELINE_ID")
	}
	if ci == "" && getenv("CIRCLECI") == "true" {
		ci = pair("CIRCLE_PROJECT_REPONAME", "CIRCLE_BUILD_NUM")
	}
	if ci == "" && getenv("JENKINS_URL") != "" {
		ci = pair("JOB_NAME", "BUILD_NUMBER")
	}
	if ci != "" {
		return ci
	}
	return "fahis " + now.UTC().Format("2006-01-02")
}
