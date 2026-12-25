package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func envFrom(m map[string]string) func(string) string {
	return func(k string) string {
		return m[k]
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestLoadFullExample(t *testing.T) {
	fullPath, err := filepath.Abs(filepath.Join("..", "..", "testdata", "config", "full.json"))
	if err != nil {
		t.Fatalf("abs path: %v", err)
	}
	homeDir := t.TempDir()

	loaded, err := Load(Options{
		ExplicitPath: fullPath,
		Env:          envFrom(map[string]string{"FAHIS_HOME": homeDir}),
	})
	if err != nil {
		t.Fatalf("Load(full.json) failed: %v", err)
	}

	cfg := loaded.Config
	if cfg.SchemaVersion != 1 {
		t.Fatalf("schemaVersion = %d, want 1", cfg.SchemaVersion)
	}
	if cfg.Language != "ar" {
		t.Fatalf("language = %q, want ar", cfg.Language)
	}
	if len(cfg.Targets) != 2 {
		t.Fatalf("targets len = %d, want 2", len(cfg.Targets))
	}
	if cfg.Targets["iphone-ci"].Worker != "mac-ci" {
		t.Fatalf("iphone-ci worker = %q, want mac-ci", cfg.Targets["iphone-ci"].Worker)
	}
	if cfg.Resources.Workers != "auto" {
		t.Fatalf("resources.workers = %q, want auto", cfg.Resources.Workers)
	}
	baseDir := filepath.Dir(fullPath)
	wantArtifacts := filepath.Join(baseDir, ".fahis", "artifacts")
	if cfg.ArtifactsDir != wantArtifacts {
		t.Fatalf("artifactsDir = %q, want %q", cfg.ArtifactsDir, wantArtifacts)
	}
	wantCA := filepath.Join(baseDir, ".fahis", "certs", "ca.pem")
	if cfg.Workers["mac-ci"].CAFile != wantCA {
		t.Fatalf("caFile = %q, want %q", cfg.Workers["mac-ci"].CAFile, wantCA)
	}
}

func TestStrictJSONRejection(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{
			name: "unknown field",
			body: `{"schemaVersion": 1, "unknownField": true}`,
		},
		{
			name: "duplicate key",
			body: `{"schemaVersion": 1, "language": "ar", "language": "en"}`,
		},
		{
			name: "case-confusable key",
			body: `{"schemaVersion": 1, "Language": "en"}`,
		},
		{
			name: "nested unknown field in resources",
			body: `{"schemaVersion": 1, "resources": {"bogus": 1}}`,
		},
		{
			name: "nested case-confusable key in resources",
			body: `{"schemaVersion": 1, "resources": {"Workers": 2}}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			cfgPath := filepath.Join(dir, "fahis.config.json")
			writeFile(t, cfgPath, tc.body)

			_, err := Load(Options{
				ExplicitPath: cfgPath,
				Env:          envFrom(map[string]string{"FAHIS_HOME": t.TempDir()}),
			})
			if err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			if got := errcode.CodeOf(err); got != errcode.InvalidInput {
				t.Fatalf("error code = %q, want %q (err=%v)", got, errcode.InvalidInput, err)
			}
		})
	}
}

func TestPrecedenceAndMerging(t *testing.T) {
	homeDir := t.TempDir()
	projDir := t.TempDir()

	writeFile(t, filepath.Join(homeDir, "config.json"), `{
		"language": "en",
		"timeouts": {"actionMs": 5000},
		"workers": {
			"w-home": {"url": "https://home.example:7443", "caFile": "home-ca.pem"}
		},
		"allowedApps": ["app.home"],
		"targets": {
			"t-home": {"platform": "android", "device": "dev1", "app": "app.proj"}
		}
	}`)
	writeFile(t, filepath.Join(projDir, "fahis.config.json"), `{
		"language": "ar",
		"timeouts": {"waitMs": 15000},
		"workers": {
			"w-proj": {"url": "https://proj.example:7443", "caFile": "proj-ca.pem"}
		},
		"allowedApps": ["app.proj"],
		"targets": {
			"t-proj": {"platform": "ios", "device": "sim1", "app": "app.proj", "worker": "w-proj"}
		}
	}`)

	env := envFrom(map[string]string{
		"FAHIS_HOME": homeDir,
		"FAHIS_LANG": "en",
	})

	// Flag ar beats env en, project ar, home en.
	loaded, err := Load(Options{
		WorkDir: projDir,
		Env:     env,
		Flags:   Overrides{Language: "ar"},
	})
	if err != nil {
		t.Fatalf("Load with flag failed: %v", err)
	}
	if loaded.Config.Language != "ar" {
		t.Fatalf("language with flag = %q, want ar", loaded.Config.Language)
	}

	// Verify object merge (timeouts), map merge (workers, targets), array replace (allowedApps).
	if loaded.Config.Timeouts.ActionMs != 5000 || loaded.Config.Timeouts.WaitMs != 15000 || loaded.Config.Timeouts.TestMs != 120000 {
		t.Fatalf("timeouts = %+v, want {5000 15000 120000}", loaded.Config.Timeouts)
	}
	if len(loaded.Config.Workers) != 2 {
		t.Fatalf("workers len = %d, want 2", len(loaded.Config.Workers))
	}
	if len(loaded.Config.Targets) != 2 {
		t.Fatalf("targets len = %d, want 2", len(loaded.Config.Targets))
	}
	if len(loaded.Config.AllowedApps) != 1 || loaded.Config.AllowedApps[0] != "app.proj" {
		t.Fatalf("allowedApps = %v, want [app.proj]", loaded.Config.AllowedApps)
	}

	// Drop the flag -> env FAHIS_LANG=en wins over project ar.
	loaded, err = Load(Options{
		WorkDir: projDir,
		Env:     env,
	})
	if err != nil {
		t.Fatalf("Load without flag failed: %v", err)
	}
	if loaded.Config.Language != "en" {
		t.Fatalf("language without flag = %q, want en", loaded.Config.Language)
	}

	// Drop env -> project ar wins over home en.
	loaded, err = Load(Options{
		WorkDir: projDir,
		Env:     envFrom(map[string]string{"FAHIS_HOME": homeDir}),
	})
	if err != nil {
		t.Fatalf("Load without env failed: %v", err)
	}
	if loaded.Config.Language != "ar" {
		t.Fatalf("language without env = %q, want ar", loaded.Config.Language)
	}
}

func TestDiscoveryStopsAtGit(t *testing.T) {
	root := t.TempDir()
	// Config above repo root should NOT be discovered.
	writeFile(t, filepath.Join(root, "fahis.config.json"), `{"language": "en"}`)

	repo := filepath.Join(root, "repo")
	// .git as a file (worktree style) or directory both stop discovery.
	writeFile(t, filepath.Join(repo, ".git"), "gitdir: /tmp/fake\n")
	nested := filepath.Join(repo, "a", "b")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatalf("mkdir nested: %v", err)
	}

	loaded, err := Load(Options{
		WorkDir: nested,
		Env:     envFrom(map[string]string{"FAHIS_HOME": t.TempDir()}),
	})
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if loaded.ProjectPath != "" {
		t.Fatalf("ProjectPath = %q, want empty (discovery should stop at .git)", loaded.ProjectPath)
	}
	if loaded.Config.Language != "ar" {
		t.Fatalf("language = %q, want default ar", loaded.Config.Language)
	}

	// Config in the same directory as .git IS discovered.
	repoCfg := filepath.Join(repo, "fahis.config.json")
	writeFile(t, repoCfg, `{"language": "en"}`)
	loaded, err = Load(Options{
		WorkDir: nested,
		Env:     envFrom(map[string]string{"FAHIS_HOME": t.TempDir()}),
	})
	if err != nil {
		t.Fatalf("Load with repo config failed: %v", err)
	}
	if loaded.ProjectPath != repoCfg {
		t.Fatalf("ProjectPath = %q, want %q", loaded.ProjectPath, repoCfg)
	}
	if loaded.Config.Language != "en" {
		t.Fatalf("language = %q, want en", loaded.Config.Language)
	}
}

func TestExplicitPathDisablesDiscovery(t *testing.T) {
	workDir := t.TempDir()
	writeFile(t, filepath.Join(workDir, "fahis.config.json"), `{"language": "ar"}`)

	otherDir := t.TempDir()
	explicitPath := filepath.Join(otherDir, "custom.json")
	writeFile(t, explicitPath, `{"language": "en"}`)

	loaded, err := Load(Options{
		ExplicitPath: explicitPath,
		WorkDir:      workDir,
		Env:          envFrom(map[string]string{"FAHIS_HOME": t.TempDir()}),
	})
	if err != nil {
		t.Fatalf("Load explicit failed: %v", err)
	}
	if loaded.ProjectPath != explicitPath {
		t.Fatalf("ProjectPath = %q, want %q", loaded.ProjectPath, explicitPath)
	}
	if loaded.Config.Language != "en" {
		t.Fatalf("language = %q, want en", loaded.Config.Language)
	}

	// FAHIS_CONFIG acts like ExplicitPath when ExplicitPath is empty.
	loaded, err = Load(Options{
		WorkDir: workDir,
		Env: envFrom(map[string]string{
			"FAHIS_HOME":   t.TempDir(),
			"FAHIS_CONFIG": explicitPath,
		}),
	})
	if err != nil {
		t.Fatalf("Load FAHIS_CONFIG failed: %v", err)
	}
	if loaded.ProjectPath != explicitPath {
		t.Fatalf("ProjectPath = %q, want %q", loaded.ProjectPath, explicitPath)
	}
	if loaded.Config.Language != "en" {
		t.Fatalf("language = %q, want en", loaded.Config.Language)
	}
}

func TestRelativePathResolution(t *testing.T) {
	homeDir := t.TempDir()
	projDir := t.TempDir()
	absCert := filepath.Join(t.TempDir(), "abs-cert.pem")

	writeFile(t, filepath.Join(homeDir, "config.json"), `{
		"artifactsDir": "home-artifacts",
		"baselinesDir": "home-baselines",
		"workers": {
			"w-home": {
				"url": "https://home.example:7443",
				"caFile": "certs/ca.pem",
				"certFile": "`+filepath.ToSlash(absCert)+`",
				"keyFile": "certs/key.pem"
			}
		}
	}`)
	writeFile(t, filepath.Join(projDir, "fahis.config.json"), `{
		"baselinesDir": "proj-baselines",
		"workers": {
			"w-proj": {
				"url": "https://proj.example:7443",
				"caFile": ".fahis/ca.pem"
			}
		}
	}`)

	loaded, err := Load(Options{
		WorkDir: projDir,
		Env:     envFrom(map[string]string{"FAHIS_HOME": homeDir}),
	})
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	if want := filepath.Join(homeDir, "home-artifacts"); loaded.Config.ArtifactsDir != want {
		t.Fatalf("artifactsDir = %q, want %q", loaded.Config.ArtifactsDir, want)
	}
	if want := filepath.Join(projDir, "proj-baselines"); loaded.Config.BaselinesDir != want {
		t.Fatalf("baselinesDir = %q, want %q", loaded.Config.BaselinesDir, want)
	}
	wHome := loaded.Config.Workers["w-home"]
	if want := filepath.Join(homeDir, "certs", "ca.pem"); wHome.CAFile != want {
		t.Fatalf("w-home caFile = %q, want %q", wHome.CAFile, want)
	}
	if wHome.CertFile != filepath.ToSlash(absCert) {
		t.Fatalf("w-home certFile = %q, want %q", wHome.CertFile, filepath.ToSlash(absCert))
	}
	if want := filepath.Join(homeDir, "certs", "key.pem"); wHome.KeyFile != want {
		t.Fatalf("w-home keyFile = %q, want %q", wHome.KeyFile, want)
	}
	wProj := loaded.Config.Workers["w-proj"]
	if want := filepath.Join(projDir, ".fahis", "ca.pem"); wProj.CAFile != want {
		t.Fatalf("w-proj caFile = %q, want %q", wProj.CAFile, want)
	}
}

func TestResourcesWorkersInteger(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "fahis.config.json")
	writeFile(t, cfgPath, `{"resources": {"workers": 4}}`)

	loaded, err := Load(Options{
		ExplicitPath: cfgPath,
		Env:          envFrom(map[string]string{"FAHIS_HOME": t.TempDir()}),
	})
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if loaded.Config.Resources.Workers != "4" {
		t.Fatalf("resources.workers = %q, want \"4\"", loaded.Config.Resources.Workers)
	}
}

func TestValidateRules(t *testing.T) {
	base := func() Config {
		c := Defaults()
		c.AllowedApps = []string{"dev.pinsay.fahis.demo"}
		c.AllowedSecretEnv = []string{"FAHIS_SECRET_1"}
		c.Workers = map[string]Worker{
			"mac": {URL: "https://mac.example:7443"},
		}
		c.Targets = map[string]Target{
			"dev": {
				Platform: "android",
				Device:   "emulator-5554",
				App:      "dev.pinsay.fahis.demo",
				Worker:   "mac",
			},
		}
		return c
	}

	if err := base().Validate(); err != nil {
		t.Fatalf("valid base config failed: %v", err)
	}

	cases := []struct {
		name     string
		mutate   func(*Config)
		wantPath string
	}{
		{
			name:     "schemaVersion",
			mutate:   func(c *Config) { c.SchemaVersion = 2 },
			wantPath: "schemaVersion",
		},
		{
			name:     "language",
			mutate:   func(c *Config) { c.Language = "fr" },
			wantPath: "language",
		},
		{
			name: "target platform",
			mutate: func(c *Config) {
				t := c.Targets["dev"]
				t.Platform = "windows"
				c.Targets["dev"] = t
			},
			wantPath: "targets.dev.platform",
		},
		{
			name: "target device empty",
			mutate: func(c *Config) {
				t := c.Targets["dev"]
				t.Device = ""
				c.Targets["dev"] = t
			},
			wantPath: "targets.dev: set device or avd",
		},
		{
			name: "target device and avd",
			mutate: func(c *Config) {
				t := c.Targets["dev"]
				t.AVD = "Pixel_8"
				c.Targets["dev"] = t
			},
			wantPath: "targets.dev: set device or avd, not both",
		},
		{
			name: "target avd on ios",
			mutate: func(c *Config) {
				t := c.Targets["dev"]
				t.Platform, t.Device, t.AVD = "ios", "", "Pixel_8"
				c.Targets["dev"] = t
			},
			wantPath: "targets.dev.avd is for android targets",
		},
		{
			name: "target avd with worker",
			mutate: func(c *Config) {
				c.Workers = map[string]Worker{"w": {URL: "https://w.example"}}
				t := c.Targets["dev"]
				t.Device, t.AVD, t.Worker = "", "Pixel_8", "w"
				c.Targets["dev"] = t
			},
			wantPath: "targets.dev.avd: not supported with a worker",
		},
		{
			name: "target app empty",
			mutate: func(c *Config) {
				t := c.Targets["dev"]
				t.App = ""
				c.Targets["dev"] = t
			},
			wantPath: "targets.dev.app",
		},
		{
			name: "target app not in allowedApps",
			mutate: func(c *Config) {
				t := c.Targets["dev"]
				t.App = "com.other.app"
				c.Targets["dev"] = t
			},
			wantPath: "targets.dev.app",
		},
		{
			name: "target worker unknown",
			mutate: func(c *Config) {
				t := c.Targets["dev"]
				t.Worker = "missing"
				c.Targets["dev"] = t
			},
			wantPath: "targets.dev.worker",
		},
		{
			name: "worker url not https",
			mutate: func(c *Config) {
				w := c.Workers["mac"]
				w.URL = "http://mac.example:7443"
				c.Workers["mac"] = w
			},
			wantPath: "workers.mac.url",
		},
		{
			name:     "timeouts.actionMs",
			mutate:   func(c *Config) { c.Timeouts.ActionMs = 0 },
			wantPath: "timeouts.actionMs",
		},
		{
			name:     "timeouts.waitMs",
			mutate:   func(c *Config) { c.Timeouts.WaitMs = -1 },
			wantPath: "timeouts.waitMs",
		},
		{
			name:     "timeouts.testMs",
			mutate:   func(c *Config) { c.Timeouts.TestMs = 0 },
			wantPath: "timeouts.testMs",
		},
		{
			name:     "resources.workers out of range low",
			mutate:   func(c *Config) { c.Resources.Workers = "0" },
			wantPath: "resources.workers",
		},
		{
			name:     "resources.workers out of range high",
			mutate:   func(c *Config) { c.Resources.Workers = "65" },
			wantPath: "resources.workers",
		},
		{
			name:     "resources.workers invalid string",
			mutate:   func(c *Config) { c.Resources.Workers = "many" },
			wantPath: "resources.workers",
		},
		{
			name:     "resources.reserveHostMiB negative",
			mutate:   func(c *Config) { c.Resources.ReserveHostMiB = -1 },
			wantPath: "resources.reserveHostMiB",
		},
		{
			name:     "resources.androidEmulatorMiB negative",
			mutate:   func(c *Config) { c.Resources.AndroidEmulatorMiB = -1 },
			wantPath: "resources.androidEmulatorMiB",
		},
		{
			name:     "resources.appleSimulatorMiB negative",
			mutate:   func(c *Config) { c.Resources.AppleSimulatorMiB = -1 },
			wantPath: "resources.appleSimulatorMiB",
		},
		{
			name:     "resources.existingSessionMiB negative",
			mutate:   func(c *Config) { c.Resources.ExistingSessionMiB = -1 },
			wantPath: "resources.existingSessionMiB",
		},
		{
			name:     "privacy.screenshots invalid",
			mutate:   func(c *Config) { c.Privacy.Screenshots = "all" },
			wantPath: "privacy.screenshots",
		},
		{
			name:     "privacy.retentionDays too low",
			mutate:   func(c *Config) { c.Privacy.RetentionDays = 0 },
			wantPath: "privacy.retentionDays",
		},
		{
			name:     "privacy.retentionDays too high",
			mutate:   func(c *Config) { c.Privacy.RetentionDays = 366 },
			wantPath: "privacy.retentionDays",
		},
		{
			name:     "allowedSecretEnv invalid",
			mutate:   func(c *Config) { c.AllowedSecretEnv = []string{"1BAD_NAME"} },
			wantPath: "allowedSecretEnv[0]",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := base()
			tc.mutate(&cfg)
			err := cfg.Validate()
			if err == nil {
				t.Fatalf("expected validation error for %s, got nil", tc.name)
			}
			if got := errcode.CodeOf(err); got != errcode.InvalidInput {
				t.Fatalf("code = %q, want %q (err=%v)", got, errcode.InvalidInput, err)
			}
			if !strings.Contains(err.Error(), tc.wantPath) {
				t.Fatalf("error %q does not name path %q", err.Error(), tc.wantPath)
			}
		})
	}
}

func TestTextMatchValidation(t *testing.T) {
	c := Defaults()
	if c.MatchProfile() != "ar" {
		t.Fatalf("default profile = %q", c.MatchProfile())
	}
	c.TextMatch = "ar-search"
	if err := c.Validate(); err != nil || c.MatchProfile() != "ar-search" {
		t.Fatalf("ar-search: %v %q", err, c.MatchProfile())
	}
	c.TextMatch = "foo"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "textMatch") {
		t.Fatalf("foo: %v", err)
	}
}

func TestFailureScreenshotsPolicy(t *testing.T) {
	c := Defaults()
	if c.Privacy.FailureScreenshots != "masked" {
		t.Fatalf("default = %q, want masked", c.Privacy.FailureScreenshots)
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("default config invalid: %v", err)
	}
	c.Privacy.FailureScreenshots = "off"
	if err := c.Validate(); err != nil {
		t.Fatalf("off must be valid: %v", err)
	}
	c.Privacy.FailureScreenshots = "explicit"
	err := c.Validate()
	if err == nil || errcode.CodeOf(err) != errcode.InvalidInput ||
		!strings.Contains(err.Error(), "privacy.failureScreenshots: explicit needs privacy.screenshots explicit") {
		t.Fatalf("explicit without screenshots explicit: %v", err)
	}
	c.Privacy.Screenshots = "explicit"
	if err := c.Validate(); err != nil {
		t.Fatalf("explicit with screenshots explicit must be valid: %v", err)
	}
	c.Privacy.FailureScreenshots = "bogus"
	if err := c.Validate(); err == nil {
		t.Fatal("bogus value accepted")
	}
}

func TestFailureKeysPolicy(t *testing.T) {
	load := func(t *testing.T, content string) (Config, error) {
		t.Helper()
		path := filepath.Join(t.TempDir(), "fahis.config.json")
		writeFile(t, path, content)
		loaded, err := Load(Options{
			ExplicitPath: path,
			Env:          envFrom(map[string]string{"FAHIS_HOME": t.TempDir()}),
		})
		return loaded.Config, err
	}

	c, err := load(t, `{"language":"en"}`)
	if err != nil {
		t.Fatalf("load without failureKeys: %v", err)
	}
	if c.Privacy.FailureKeys != "on" {
		t.Fatalf("default failureKeys = %q, want on", c.Privacy.FailureKeys)
	}

	c, err = load(t, `{"privacy":{"failureKeys":"off"}}`)
	if err != nil {
		t.Fatalf("load failureKeys off: %v", err)
	}
	if c.Privacy.FailureKeys != "off" {
		t.Fatalf("failureKeys = %q, want off", c.Privacy.FailureKeys)
	}

	for _, tc := range []struct {
		name    string
		value   string
		wantMsg string
	}{
		{"yes", `"yes"`, "privacy.failureKeys"},
		{"empty", `""`, "privacy.failureKeys"},
		{"true", `true`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := load(t, `{"privacy":{"failureKeys":`+tc.value+`}}`)
			if err == nil {
				t.Fatal("expected validation error, got nil")
			}
			if got := errcode.CodeOf(err); got != errcode.InvalidInput {
				t.Fatalf("code = %q, want %q (err=%v)", got, errcode.InvalidInput, err)
			}
			if tc.wantMsg != "" && !strings.Contains(err.Error(), tc.wantMsg) {
				t.Fatalf("error %q does not name %q", err.Error(), tc.wantMsg)
			}
		})
	}
}

func TestFailureConsolePolicy(t *testing.T) {
	load := func(t *testing.T, content string) (Config, error) {
		t.Helper()
		path := filepath.Join(t.TempDir(), "fahis.config.json")
		writeFile(t, path, content)
		loaded, err := Load(Options{
			ExplicitPath: path,
			Env:          envFrom(map[string]string{"FAHIS_HOME": t.TempDir()}),
		})
		return loaded.Config, err
	}

	c, err := load(t, `{"language":"en"}`)
	if err != nil {
		t.Fatalf("load without failureConsole: %v", err)
	}
	if c.Privacy.FailureConsole != "off" {
		t.Fatalf("default failureConsole = %q, want off", c.Privacy.FailureConsole)
	}

	for _, value := range []string{"off", "errors", "all"} {
		c, err = load(t, `{"privacy":{"failureConsole":"`+value+`"}}`)
		if err != nil {
			t.Fatalf("load failureConsole %s: %v", value, err)
		}
		if c.Privacy.FailureConsole != value {
			t.Fatalf("failureConsole = %q, want %q", c.Privacy.FailureConsole, value)
		}
	}

	for _, tc := range []struct {
		name    string
		value   string
		wantMsg string
	}{
		{"on", `"on"`, "privacy.failureConsole"},
		{"empty", `""`, "privacy.failureConsole"},
		{"true", `true`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := load(t, `{"privacy":{"failureConsole":`+tc.value+`}}`)
			if err == nil {
				t.Fatal("expected validation error, got nil")
			}
			if got := errcode.CodeOf(err); got != errcode.InvalidInput {
				t.Fatalf("code = %q, want %q (err=%v)", got, errcode.InvalidInput, err)
			}
			if tc.wantMsg != "" && !strings.Contains(err.Error(), tc.wantMsg) {
				t.Fatalf("error %q does not name %q", err.Error(), tc.wantMsg)
			}
		})
	}
}
