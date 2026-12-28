// Package config loads and validates Fahis configuration with SPEC §6 precedence and discovery.
package config

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/pinsay-dev/fahis/internal/arabic"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

// Config mirrors the SPEC §6 fahis.config.json schema.
type Config struct {
	SchemaVersion    int               `json:"schemaVersion"`
	Language         string            `json:"language"`
	Targets          map[string]Target `json:"targets"`
	Workers          map[string]Worker `json:"workers"`
	Timeouts         Timeouts          `json:"timeouts"`
	Resources        Resources         `json:"resources"`
	Privacy          Privacy           `json:"privacy"`
	ArtifactsDir     string            `json:"artifactsDir"`
	BaselinesDir     string            `json:"baselinesDir"`
	AllowedApps      []string          `json:"allowedApps"`
	AllowedSecretEnv []string          `json:"allowedSecretEnv"`
	TextMatch        string            `json:"textMatch,omitempty"`
}

// MatchProfile returns the project's text matching profile; an unset textMatch is arabic.Default.
func (c Config) MatchProfile() arabic.Profile {
	p, err := arabic.ParseProfile(c.TextMatch)
	if err != nil {
		return arabic.Default
	}
	return p
}

// Target configures a named device/app automation target.
type Target struct {
	Platform     string      `json:"platform"`
	Device       string      `json:"device"`
	AVD          string      `json:"avd,omitempty"`
	App          string      `json:"app"`
	Worker       string      `json:"worker,omitempty"`
	Start        bool        `json:"start,omitempty"`
	Apple        *Apple      `json:"apple,omitempty"`
	VendorDevice string      `json:"vendorDevice,omitempty"`
	DevTools     string      `json:"devtools,omitempty"`   // tizen: loopback DevTools endpoint, e.g. http://127.0.0.1:9222
	Page         string      `json:"page,omitempty"`       // tizen: page matcher (path segment or http(s) URL prefix)
	FocusClass   string      `json:"focusClass,omitempty"` // tizen browser targets: the CSS class the app marks its focused element with
	InitScript   string      `json:"initScript,omitempty"` // tizen browser targets: a .js file run before the app's own scripts; relative = against the config file's folder (resolved at load)
	TestingBot   *TestingBot `json:"testingbot,omitempty"`
}

// Apple holds optional Apple signing and WebDriverAgent settings for a target.
type Apple struct {
	TeamID          string `json:"teamId"`
	SigningIdentity string `json:"signingIdentity"`
	WDABundleID     string `json:"wdaBundleId"`
}

// Worker configures a named remote worker endpoint and its TLS material.
type Worker struct {
	URL      string `json:"url"`
	CAFile   string `json:"caFile,omitempty"`
	CertFile string `json:"certFile,omitempty"`
	KeyFile  string `json:"keyFile,omitempty"`
}

// Timeouts holds default operation deadlines in milliseconds.
type Timeouts struct {
	ActionMs int `json:"actionMs"`
	WaitMs   int `json:"waitMs"`
	TestMs   int `json:"testMs"`
}

// Resources configures concurrency and memory admission budgets.
type Resources struct {
	Workers            string `json:"workers"`
	ReserveHostMiB     int    `json:"reserveHostMiB"`
	AndroidEmulatorMiB int    `json:"androidEmulatorMiB"`
	AppleSimulatorMiB  int    `json:"appleSimulatorMiB"`
	ExistingSessionMiB int    `json:"existingSessionMiB"`
}

// Privacy configures redaction, capture, and retention policy.
type Privacy struct {
	SensitiveIDs       []string `json:"sensitiveIds"`
	SensitiveLabels    []string `json:"sensitiveLabels"`
	Screenshots        string   `json:"screenshots"`
	FailureScreenshots string   `json:"failureScreenshots"`
	FailureKeys        string   `json:"failureKeys"`
	FailureConsole     string   `json:"failureConsole"`
	Video              bool     `json:"video"`
	RetentionDays      int      `json:"retentionDays"`
}

// Defaults returns the SPEC §6 default configuration.
func Defaults() Config {
	return Config{
		SchemaVersion: 1,
		Language:      "ar",
		Timeouts: Timeouts{
			ActionMs: 10000,
			WaitMs:   10000,
			TestMs:   120000,
		},
		Resources: Resources{
			Workers:            "auto",
			ReserveHostMiB:     2048,
			AndroidEmulatorMiB: 2560,
			AppleSimulatorMiB:  2048,
			ExistingSessionMiB: 256,
		},
		Privacy: Privacy{
			Screenshots:        "off",
			FailureScreenshots: "masked",
			FailureKeys:        "on",
			FailureConsole:     "off",
			Video:              false,
			RetentionDays:      7,
		},
		ArtifactsDir: ".fahis/artifacts",
		BaselinesDir: ".fahis/baselines",
	}
}

type workersValue string

func (w *workersValue) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return errcode.New(errcode.InvalidInput, "resources.workers: empty value")
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return errcode.Wrap(errcode.InvalidInput, "resources.workers: invalid string", err)
		}
		*w = workersValue(s)
		return nil
	}
	s := string(trimmed)
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return errcode.New(errcode.InvalidInput, `resources.workers: expected "auto" or an integer`)
	}
	*w = workersValue(strconv.FormatInt(n, 10))
	return nil
}

type rawResources struct {
	Workers            workersValue `json:"workers"`
	ReserveHostMiB     int          `json:"reserveHostMiB"`
	AndroidEmulatorMiB int          `json:"androidEmulatorMiB"`
	AppleSimulatorMiB  int          `json:"appleSimulatorMiB"`
	ExistingSessionMiB int          `json:"existingSessionMiB"`
}

// UnmarshalJSON decodes Resources strictly while allowing resources.workers to be "auto" or an integer.
func (r *Resources) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	raw := rawResources{
		Workers:            workersValue(r.Workers),
		ReserveHostMiB:     r.ReserveHostMiB,
		AndroidEmulatorMiB: r.AndroidEmulatorMiB,
		AppleSimulatorMiB:  r.AppleSimulatorMiB,
		ExistingSessionMiB: r.ExistingSessionMiB,
	}
	if err := strictjson.Decode(trimmed, &raw, strictjson.Options{}); err != nil {
		return err
	}
	r.Workers = string(raw.Workers)
	r.ReserveHostMiB = raw.ReserveHostMiB
	r.AndroidEmulatorMiB = raw.AndroidEmulatorMiB
	r.AppleSimulatorMiB = raw.AppleSimulatorMiB
	r.ExistingSessionMiB = raw.ExistingSessionMiB
	return nil
}

// TestingBot runs a target on TestingBot's device cloud. Credentials never live here (TESTINGBOT_KEY / TESTINGBOT_SECRET).
type TestingBot struct {
	AppFile              string `json:"appFile,omitempty"`    // local .apk; relative = against the config file's folder (resolved at load)
	AppURL               string `json:"appUrl,omitempty"`     // tb://<appkey> or https://…
	Device               string `json:"device,omitempty"`     // device name or * pattern ("Pixel 8", "Galaxy S2*")
	Version              string `json:"version,omitempty"`    // OS version or * pattern ("14", "1*")
	DeviceID             int    `json:"deviceId,omitempty"`   // exact id from GET /v1/devices
	RealDevice           *bool  `json:"realDevice,omitempty"` // nil = true
	PhoneOnly            bool   `json:"phoneOnly,omitempty"`
	TabletOnly           bool   `json:"tabletOnly,omitempty"`
	AppiumVersion        string `json:"appiumVersion,omitempty"` // "" = not sent: TestingBot picks one the device supports
	Locale               string `json:"locale,omitempty"`        // BCP-47 "ar-SA" -> appium:language "ar", appium:locale "SA"
	TunnelIdentifier     string `json:"tunnelIdentifier,omitempty"`
	ResigningEnabled     *bool  `json:"resigningEnabled,omitempty"` // iOS only; nil = TestingBot's default (re-sign); false for Enterprise-signed .ipa
	Build                string `json:"build,omitempty"`
	Name                 string `json:"name,omitempty"`
	SessionPerTest       bool   `json:"sessionPerTest,omitempty"`
	AllocationTimeoutSec int    `json:"allocationTimeoutSec,omitempty"` // 0 = 300; 30..3600
	IdleTimeoutSec       int    `json:"idleTimeoutSec,omitempty"`       // 0 = 300; 60..7200
	MaxDurationSec       int    `json:"maxDurationSec,omitempty"`       // 0 = 1800; 300..10800
	CloudVideo           bool   `json:"cloudVideo,omitempty"`           // opt-in TestingBot screen recording
	CloudScreenshots     bool   `json:"cloudScreenshots,omitempty"`     // opt-in TestingBot step screenshots
	CloudLogs            string `json:"cloudLogs,omitempty"`            // "" = "off"; "off" | "strip-parameters" | "full"
	HubURL               string `json:"hubUrl,omitempty"`               // "" = https://hub.testingbot.com/wd/hub
	APIURL               string `json:"apiUrl,omitempty"`               // "" = https://api.testingbot.com/v1
}

// TestingBot defaults (PLAN D1).
const (
	TestingBotDefaultAllocationSec  = 300
	TestingBotDefaultIdleSec        = 300
	TestingBotDefaultMaxDurationSec = 1800
)

// Allocation returns the device allocation timeout.
func (t TestingBot) Allocation() time.Duration {
	return secondsOrDefault(t.AllocationTimeoutSec, TestingBotDefaultAllocationSec)
}

// Idle returns the session idle timeout.
func (t TestingBot) Idle() time.Duration {
	return secondsOrDefault(t.IdleTimeoutSec, TestingBotDefaultIdleSec)
}

// MaxDuration returns the maximum session duration.
func (t TestingBot) MaxDuration() time.Duration {
	return secondsOrDefault(t.MaxDurationSec, TestingBotDefaultMaxDurationSec)
}

func secondsOrDefault(n, def int) time.Duration {
	if n == 0 {
		n = def
	}
	return time.Duration(n) * time.Second
}

// IsRealDevice reports whether a real device is requested (default true).
func (t TestingBot) IsRealDevice() bool {
	return t.RealDevice == nil || *t.RealDevice
}

// LogsMode returns the cloudLogs mode ("" = "off").
func (t TestingBot) LogsMode() string {
	if t.CloudLogs == "" {
		return "off"
	}
	return t.CloudLogs
}

var testingBotCredentialKeys = map[string]bool{
	"key": true, "secret": true, "apikey": true, "apisecret": true, "accesskey": true, "username": true,
	"password": true, "token": true, "user": true, "clientkey": true, "clientsecret": true,
}

type testingBotAlias TestingBot

// UnmarshalJSON decodes strictly and refuses credential-looking members with a dedicated message.
func (t *TestingBot) UnmarshalJSON(data []byte) error {
	var members map[string]json.RawMessage
	if err := json.Unmarshal(data, &members); err != nil {
		return errcode.Wrap(errcode.InvalidInput, "testingbot: must be an object", err)
	}
	for k := range members {
		if testingBotCredentialKeys[strings.ToLower(k)] {
			return errcode.New(errcode.InvalidInput, "testingbot."+k+": credentials are never read from fahis.config.json; set TESTINGBOT_KEY and TESTINGBOT_SECRET in the environment")
		}
	}
	var alias testingBotAlias
	if err := strictjson.Decode(data, &alias, strictjson.Options{}); err != nil {
		return err
	}
	*t = TestingBot(alias)
	return nil
}
