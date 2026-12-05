package config

import (
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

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
// Every failure is an *errcode.Error with code INVALID_INPUT naming the JSON path.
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
