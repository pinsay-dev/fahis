// Package config loads and validates Fahis configuration with SPEC §6 precedence and discovery.
package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"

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
	Platform     string `json:"platform"`
	Device       string `json:"device"`
	AVD          string `json:"avd,omitempty"`
	App          string `json:"app"`
	Worker       string `json:"worker,omitempty"`
	Start        bool   `json:"start,omitempty"`
	Apple        *Apple `json:"apple,omitempty"`
	VendorDevice string `json:"vendorDevice,omitempty"`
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
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("resources.workers: expected \"auto\" or integer, got %s", s))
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
