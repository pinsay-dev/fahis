package config

import (
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

var validPlatforms = map[string]bool{
	"android":    true,
	"android-tv": true,
	"ios":        true,
	"tvos":       true,
	"tizen":      true,
	"webos":      true,
}

var validScreenshots = map[string]bool{
	"off":      true,
	"masked":   true,
	"explicit": true,
}

var envNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Validate checks Config against all SPEC §6 rules.
// Every failure is an *errcode.Error naming the JSON path, with code INVALID_INPUT, except a non-loopback
// targets.*.devtools, which is POLICY_DENIED.
func (c Config) Validate() error {
	if c.SchemaVersion != 1 {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("schemaVersion: must be 1, got %d", c.SchemaVersion))
	}
	if c.Language != "ar" && c.Language != "en" {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("language: must be \"ar\" or \"en\", got %q", c.Language))
	}

	allowedApps := make(map[string]bool, len(c.AllowedApps))
	for _, app := range c.AllowedApps {
		allowedApps[app] = true
	}

	for _, name := range slices.Sorted(maps.Keys(c.Workers)) {
		w := c.Workers[name]
		u, err := url.Parse(w.URL)
		if err != nil || u.Scheme != "https" || u.Host == "" {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("workers.%s.url: must be an https:// URL, got %q", name, w.URL))
		}
	}

	for _, name := range slices.Sorted(maps.Keys(c.Targets)) {
		t := c.Targets[name]
		if !validPlatforms[t.Platform] {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("targets.%s.platform: unsupported platform %q", name, t.Platform))
		}
		if (t.DevTools != "" || t.Page != "") && t.Platform != "tizen" {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("targets.%s: devtools and page are only for tizen targets", name))
		}
		if (t.FocusClass != "" || t.InitScript != "") && (t.Platform != "tizen" || t.DevTools == "") {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("targets.%s: focusClass and initScript are only for tizen targets with devtools", name))
		}
		if t.TestingBot != nil {
			if err := validateTestingBot(name, t); err != nil {
				return err
			}
			if strings.TrimSpace(t.App) == "" {
				return errcode.New(errcode.InvalidInput, fmt.Sprintf("targets.%s.app: must be non-empty", name))
			}
			if !allowedApps[t.App] {
				return errcode.New(errcode.InvalidInput, fmt.Sprintf("targets.%s.app: %q is not in allowedApps", name, t.App))
			}
			continue
		}
		androidPlatform := t.Platform == "android" || t.Platform == "android-tv"
		if t.AVD != "" && !androidPlatform {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("targets.%s.avd is for android targets", name))
		}
		if androidPlatform {
			hasDevice := strings.TrimSpace(t.Device) != ""
			if hasDevice && t.AVD != "" {
				return errcode.New(errcode.InvalidInput, fmt.Sprintf("targets.%s: set device or avd, not both", name))
			}
			if !hasDevice && t.AVD == "" {
				return errcode.New(errcode.InvalidInput, fmt.Sprintf("targets.%s: set device or avd", name))
			}
			if t.AVD != "" && t.Worker != "" {
				return errcode.New(errcode.InvalidInput, fmt.Sprintf("targets.%s.avd: not supported with a worker", name))
			}
		} else if t.Platform == "tizen" {
			hasDevice := strings.TrimSpace(t.Device) != ""
			if hasDevice && t.DevTools != "" {
				return errcode.New(errcode.InvalidInput, fmt.Sprintf("targets.%s: set device (a TV through sdb) or devtools (a browser), not both", name))
			}
			if !hasDevice && t.DevTools == "" {
				return errcode.New(errcode.InvalidInput, fmt.Sprintf("targets.%s: set device (a TV through sdb) or devtools (a browser)", name))
			}
			if t.DevTools != "" {
				if err := CheckDevTools("targets."+name+".devtools", t.DevTools); err != nil {
					return err
				}
				if t.Worker != "" {
					return errcode.New(errcode.InvalidInput, fmt.Sprintf("targets.%s.devtools: not supported with a worker", name))
				}
			}
			if t.Page != "" {
				if err := CheckPage("targets."+name+".page", t.Page); err != nil {
					return err
				}
			}
			if t.FocusClass != "" {
				if err := CheckFocusClass("targets."+name+".focusClass", t.FocusClass); err != nil {
					return err
				}
			}
			if t.InitScript != "" {
				if err := CheckInitScript("targets."+name+".initScript", t.InitScript); err != nil {
					return err
				}
			}
		} else if strings.TrimSpace(t.Device) == "" {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("targets.%s.device: must be non-empty", name))
		}
		if strings.TrimSpace(t.App) == "" {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("targets.%s.app: must be non-empty", name))
		}
		if !allowedApps[t.App] {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("targets.%s.app: %q is not in allowedApps", name, t.App))
		}
		if t.Worker != "" {
			if _, ok := c.Workers[t.Worker]; !ok {
				return errcode.New(errcode.InvalidInput, fmt.Sprintf("targets.%s.worker: unknown worker %q", name, t.Worker))
			}
		}
	}

	if c.Timeouts.ActionMs <= 0 {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("timeouts.actionMs: must be > 0, got %d", c.Timeouts.ActionMs))
	}
	if c.Timeouts.WaitMs <= 0 {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("timeouts.waitMs: must be > 0, got %d", c.Timeouts.WaitMs))
	}
	if c.Timeouts.TestMs <= 0 {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("timeouts.testMs: must be > 0, got %d", c.Timeouts.TestMs))
	}

	if c.Resources.Workers != "auto" {
		n, err := strconv.Atoi(c.Resources.Workers)
		if err != nil || n < 1 || n > 64 || strconv.Itoa(n) != c.Resources.Workers {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("resources.workers: must be \"auto\" or integer 1..64, got %q", c.Resources.Workers))
		}
	}
	if c.Resources.ReserveHostMiB < 0 {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("resources.reserveHostMiB: must be >= 0, got %d", c.Resources.ReserveHostMiB))
	}
	if c.Resources.AndroidEmulatorMiB < 0 {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("resources.androidEmulatorMiB: must be >= 0, got %d", c.Resources.AndroidEmulatorMiB))
	}
	if c.Resources.AppleSimulatorMiB < 0 {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("resources.appleSimulatorMiB: must be >= 0, got %d", c.Resources.AppleSimulatorMiB))
	}
	if c.Resources.ExistingSessionMiB < 0 {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("resources.existingSessionMiB: must be >= 0, got %d", c.Resources.ExistingSessionMiB))
	}

	if !validScreenshots[c.Privacy.Screenshots] {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("privacy.screenshots: must be off, masked, or explicit, got %q", c.Privacy.Screenshots))
	}
	if !validScreenshots[c.Privacy.FailureScreenshots] {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("privacy.failureScreenshots: must be off, masked, or explicit, got %q", c.Privacy.FailureScreenshots))
	}
	if c.Privacy.FailureScreenshots == "explicit" && c.Privacy.Screenshots != "explicit" {
		return errcode.New(errcode.InvalidInput, "privacy.failureScreenshots: explicit needs privacy.screenshots explicit")
	}
	if k := c.Privacy.FailureKeys; k != "on" && k != "off" {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("privacy.failureKeys: must be on or off, got %q", k))
	}
	if v := c.Privacy.FailureConsole; v != "off" && v != "errors" && v != "all" {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("privacy.failureConsole: must be off, errors, or all, got %q", v))
	}
	if c.Privacy.RetentionDays < 1 || c.Privacy.RetentionDays > 365 {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("privacy.retentionDays: must be 1..365, got %d", c.Privacy.RetentionDays))
	}

	for i, name := range c.AllowedSecretEnv {
		if !envNamePattern.MatchString(name) {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("allowedSecretEnv[%d]: invalid env var name %q", i, name))
		}
	}

	if c.TextMatch != "" {
		if _, err := arabic.ParseProfile(c.TextMatch); err != nil {
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("textMatch: unknown match profile %q", c.TextMatch))
		}
	}

	return nil
}

var testingBotLocalePattern = regexp.MustCompile(`^[a-z]{2,3}(-[A-Z]{2})?$`)

const testingBotCredentialsMsg = ": credentials are never read from fahis.config.json; set TESTINGBOT_KEY and TESTINGBOT_SECRET in the environment"

func hasControlChars(s string) bool {
	return strings.ContainsFunc(s, unicode.IsControl)
}

func validateTestingBot(name string, t Target) error {
	p := "targets." + name + ".testingbot"
	bad := func(msg string) error { return errcode.New(errcode.InvalidInput, msg) }
	tb := t.TestingBot
	if t.Platform != "android" && t.Platform != "ios" {
		return bad(p + ": only platforms android and ios are supported on TestingBot")
	}
	unused := []struct {
		field string
		set   bool
	}{
		{"device", t.Device != ""},
		{"avd", t.AVD != ""},
		{"worker", t.Worker != ""},
		{"start", t.Start},
		{"apple", t.Apple != nil},
		{"vendorDevice", t.VendorDevice != ""},
	}
	for _, u := range unused {
		if u.set {
			return bad("targets." + name + "." + u.field + ": not used with testingbot (select the device in testingbot.device / testingbot.deviceId)")
		}
	}
	if (tb.AppFile == "") == (tb.AppURL == "") {
		return bad(p + ": set exactly one of appFile or appUrl")
	}
	if tb.ResigningEnabled != nil && t.Platform != "ios" {
		return bad(p + ".resigningEnabled: only for platform ios")
	}
	if tb.AppFile != "" {
		lower := strings.ToLower(tb.AppFile)
		if t.Platform == "ios" {
			if !strings.HasSuffix(lower, ".ipa") {
				return bad(p + ".appFile: an iOS target needs an .ipa built for iphoneos")
			}
		} else if !strings.HasSuffix(lower, ".apk") {
			return bad(p + ".appFile: must be an .apk file")
		}
	}
	if tb.AppURL != "" {
		if rest, ok := strings.CutPrefix(tb.AppURL, "tb://"); ok {
			if rest == "" || strings.ContainsFunc(rest, unicode.IsSpace) {
				return bad(p + ".appUrl: must be tb://<appkey> or an https:// URL")
			}
		} else {
			u, err := url.Parse(tb.AppURL)
			if err != nil {
				return bad(p + ".appUrl: must be tb://<appkey> or an https:// URL")
			}
			if u.User != nil {
				return bad(p + ".appUrl" + testingBotCredentialsMsg)
			}
			if u.Scheme != "https" || u.Host == "" {
				return bad(p + ".appUrl: must be tb://<appkey> or an https:// URL")
			}
		}
	}
	if tb.DeviceID < 0 {
		return bad(p + ".deviceId: must be a positive id from fahis devices --testingbot")
	}
	if tb.DeviceID > 0 && (tb.Device != "" || tb.Version != "" || tb.PhoneOnly || tb.TabletOnly) {
		return bad(p + ".deviceId: set deviceId alone (it already fixes the device and version)")
	}
	if tb.DeviceID == 0 && tb.Device == "" {
		return bad(p + ".device: set a device name or pattern, or deviceId")
	}
	if tb.PhoneOnly && tb.TabletOnly {
		return bad(p + ": phoneOnly and tabletOnly exclude each other")
	}
	if tb.Locale != "" && !testingBotLocalePattern.MatchString(tb.Locale) {
		return bad(p + ".locale: must look like ar or ar-SA")
	}
	switch tb.CloudLogs {
	case "", "off", "strip-parameters", "full":
	default:
		return bad(p + ".cloudLogs: must be off, strip-parameters or full")
	}
	ranges := []struct {
		field     string
		v, lo, hi int
	}{
		{"allocationTimeoutSec", tb.AllocationTimeoutSec, 30, 3600},
		{"idleTimeoutSec", tb.IdleTimeoutSec, 60, 7200},
		{"maxDurationSec", tb.MaxDurationSec, 300, 10800},
	}
	for _, r := range ranges {
		if r.v != 0 && (r.v < r.lo || r.v > r.hi) {
			return bad(fmt.Sprintf("%s.%s: must be %d..%d seconds", p, r.field, r.lo, r.hi))
		}
	}
	for _, e := range []struct{ field, raw string }{{"hubUrl", tb.HubURL}, {"apiUrl", tb.APIURL}} {
		if e.raw == "" {
			continue
		}
		msg := p + "." + e.field + ": must be https:// (http only for loopback)"
		u, err := url.Parse(e.raw)
		if err != nil {
			return bad(msg)
		}
		if u.User != nil {
			return bad(p + "." + e.field + testingBotCredentialsMsg)
		}
		loopback := u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost" || u.Hostname() == "::1"
		okScheme := (u.Scheme == "https" && u.Host != "") || (u.Scheme == "http" && loopback)
		if !okScheme || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(e.raw, "#") {
			return bad(msg)
		}
	}
	for _, f := range []struct{ field, v string }{
		{"appiumVersion", tb.AppiumVersion}, {"tunnelIdentifier", tb.TunnelIdentifier}, {"build", tb.Build}, {"name", tb.Name},
	} {
		if hasControlChars(f.v) {
			return bad(p + "." + f.field + ": must not contain control characters")
		}
	}
	return nil
}
