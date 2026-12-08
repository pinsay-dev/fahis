package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/android"
	"github.com/pinsay-dev/fahis/internal/driver/apple"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/i18n"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/testingbot"
)

type devicesReport struct {
	Devices []driver.Device `json:"devices"`
	Notes   []string        `json:"notes,omitempty"`
}

func (a *app) newDevicesCmd() *cobra.Command {
	var (
		rawPlatforms []string
		worker       string
		all          bool
		tbCloud      bool
		tbAvailable  bool
	)

	cmd := &cobra.Command{
		Use:   "devices",
		Short: "Discover connected devices and emulators",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if tbAvailable && !tbCloud {
				return errcode.New(errcode.InvalidInput, "--available applies only with --testingbot")
			}
			if tbCloud {
				if cmd.Flags().Changed("worker") || worker != "" {
					return errcode.New(errcode.InvalidInput, "--testingbot and --worker exclude each other")
				}
				return a.testingBotDevices(cmd.Context(), rawPlatforms, tbAvailable)
			}
			platforms, err := parsePlatforms(rawPlatforms)
			if err != nil {
				return err
			}
			if cmd.Flags().Changed("worker") || worker != "" {
				return a.workerDevices(cmd.Context(), worker, platforms)
			}

			wantAndroid := len(platforms) == 0 ||
				slices.Contains(platforms, driver.Android) ||
				slices.Contains(platforms, driver.AndroidTV)

			wantIOS := len(platforms) == 0 || slices.Contains(platforms, driver.IOS)

			var notes []string
			for _, p := range platforms {
				switch p {
				case driver.IOS:
					if a.deps.goos != "darwin" {
						notes = append(notes, i18n.T(a.lang, "cli.ios_needs_macos"))
					}
				case driver.TVOS:
					notes = append(notes, i18n.T(a.lang, "cli.unavailable_feature", "devices --platform "+string(p)))
				case driver.Tizen, driver.WebOS:
					notes = append(notes, i18n.T(a.lang, "cli.unavailable_feature", "devices --platform "+string(p)))
				}
			}

			found := make([]driver.Device, 0)
			if wantAndroid {
				devs, err := a.androidDevices(cmd.Context())
				if err != nil {
					if len(platforms) > 0 || a.deps.goos != "darwin" {
						return err
					}
					_, _ = fmt.Fprintln(a.stderr, "warning: Android devices not listed: "+err.Error())
				}
				for _, d := range devs {
					if !all && d.State != "device" {
						continue
					}
					found = append(found, d)
				}
			}

			if wantIOS && a.deps.goos == "darwin" {
				mgr := &apple.Manager{Sim: apple.Simctl{Run: a.appleRun()}}
				devs, err := mgr.Discover(cmd.Context())
				if err != nil {
					if len(platforms) > 0 {
						return err
					}
					_, _ = fmt.Fprintln(a.stderr, "warning: iOS simulators could not be listed: "+err.Error())
				}
				for _, d := range devs {
					if d.Platform != driver.IOS || (!all && d.State != "Booted") {
						continue
					}
					found = append(found, d)
				}
			}

			if a.jsonOut {
				return writeJSON(a.stdout, devicesReport{
					Devices: found,
					Notes:   notes,
				})
			}

			for _, d := range found {
				kind := "physical"
				if d.Virtual {
					kind = "virtual"
				}
				extra := d.Model
				if extra == "" {
					extra = d.Name
				}
				if extra != "" {
					_, _ = fmt.Fprintf(a.stdout, "%s\t%s\t%s\t%s\t%s\n", d.ID, d.Platform, d.State, kind, extra)
				} else {
					_, _ = fmt.Fprintf(a.stdout, "%s\t%s\t%s\t%s\n", d.ID, d.Platform, d.State, kind)
				}
			}
			for _, note := range notes {
				_, _ = fmt.Fprintln(a.stdout, note)
			}
			return nil
		},
	}

	f := cmd.Flags()
	f.StringArrayVar(&rawPlatforms, "platform", nil, "Filter by platform (repeatable)")
	f.StringVar(&worker, "worker", "", "Remote worker name")
	f.BoolVar(&all, "all", false, "Include offline and unauthorized devices")
	f.BoolVar(&tbCloud, "testingbot", false, "List the TestingBot real-device catalog")
	f.BoolVar(&tbAvailable, "available", false, "With --testingbot: list only devices free now")
	return cmd
}

type testingBotDevice struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	ModelNumber string `json:"modelNumber"`
	Platform    string `json:"platform"`
	Version     string `json:"version"`
	Resolution  string `json:"resolution"`
	Available   bool   `json:"available"`
}

type testingBotDevicesReport struct {
	Provider string             `json:"provider"`
	Devices  []testingBotDevice `json:"devices"`
}

// testingBotDevices lists the TestingBot catalog (GET /v1/devices[/available]); it needs no SDK and starts no session.
func (a *app) testingBotDevices(ctx context.Context, rawPlatforms []string, available bool) error {
	platform := "android"
	switch {
	case len(rawPlatforms) > 1:
		return errcode.New(errcode.InvalidInput, "--testingbot takes one --platform: android or ios")
	case len(rawPlatforms) == 1:
		switch rawPlatforms[0] {
		case "android", "ios":
			platform = rawPlatforms[0]
		default:
			return errcode.New(errcode.InvalidInput, fmt.Sprintf("unsupported platform %q for --testingbot (android or ios)", rawPlatforms[0]))
		}
	}
	creds, err := testingbot.LoadCredentials(a.deps.getenv)
	if err != nil {
		return err
	}
	api := &testingbot.API{BaseURL: a.firstTestingBotAPIURL(), Creds: creds}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	devs, err := api.Devices(ctx, platform, available)
	if err != nil {
		return err
	}
	rep := testingBotDevicesReport{Provider: "testingbot", Devices: make([]testingBotDevice, 0, len(devs))}
	for _, d := range devs {
		rep.Devices = append(rep.Devices, testingBotDevice{
			ID: d.ID, Name: d.Name, ModelNumber: d.ModelNumber, Platform: strings.ToLower(d.PlatformName),
			Version: d.Version, Resolution: d.Resolution, Available: d.Available,
		})
	}
	if a.jsonOut {
		return writeJSON(a.stdout, rep)
	}
	_, _ = fmt.Fprintln(a.stdout, i18n.T(a.lang, "devices.testingbot.header", platform, len(rep.Devices)))
	for _, d := range rep.Devices {
		state := i18n.T(a.lang, "devices.testingbot.busy")
		if d.Available {
			state = i18n.T(a.lang, "devices.testingbot.available")
		}
		line := fmt.Sprintf("%d  %s  %s  %s %s", d.ID, d.Name, d.ModelNumber, d.Platform, d.Version)
		if d.Resolution != "" {
			line += "  " + d.Resolution
		}
		_, _ = fmt.Fprintf(a.stdout, "%s  %s\n", line, state)
	}
	return nil
}

// firstTestingBotAPIURL is the apiUrl of the first TestingBot target (by name) in the loaded config, or "" for the default.
func (a *app) firstTestingBotAPIURL() string {
	for _, name := range sortedTargetNames(a.loaded.Config) {
		if tb := a.loaded.Config.Targets[name].TestingBot; tb != nil {
			return tb.APIURL
		}
	}
	return ""
}

func sortedTargetNames(c config.Config) []string {
	names := make([]string, 0, len(c.Targets))
	for n := range c.Targets {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

func (a *app) newDeviceCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "device",
		Short: "Manage virtual device lifecycle",
	}
	cmd.AddCommand(
		a.newDeviceStartCmd(),
		a.newDeviceStopCmd(),
	)
	return cmd
}

func (a *app) newDeviceStartCmd() *cobra.Command {
	var (
		platform string
		headed   bool
		timeout  time.Duration
		worker   string
	)

	cmd := &cobra.Command{
		Use:   "start NAME",
		Short: "Start a virtual device",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("worker") || worker != "" {
				return errcode.New(errcode.UnavailableFeature, "device start --worker is not available in this version: run fahis device start on the worker host")
			}
			if strings.TrimSpace(platform) == "" {
				return errcode.New(errcode.InvalidInput, "required flag --platform not set")
			}

			p := driver.Platform(platform)
			switch p {
			case driver.Android, driver.AndroidTV:
			case driver.IOS:
				return a.startIOSSimulator(cmd.Context(), args[0], headed, timeout)
			case driver.TVOS:
				return a.unavailable("device start --platform "+platform, 4)
			case driver.Tizen, driver.WebOS:
				return a.unavailable("device start --platform "+platform, 5)
			default:
				return errcode.New(errcode.InvalidInput, fmt.Sprintf("unsupported platform %q", platform))
			}

			sdkRoot, managed, err := a.discoverAndroidSDKRoot()
			if err != nil {
				return err
			}
			adb, err := a.newADB()
			if err != nil {
				return err
			}

			emu := &android.Emulator{
				SDKRoot: sdkRoot,
				ADB:     adb,
				Store:   session.OwnershipStore{Dir: filepath.Join(a.loaded.Home, "run", "owned")},
				Managed: managed,
			}

			dev, err := emu.StartAVD(cmd.Context(), args[0], headed, timeout)
			if err != nil {
				return err
			}
			if p == driver.AndroidTV {
				dev.Platform = driver.AndroidTV
			}

			if a.jsonOut {
				return writeJSON(a.stdout, dev)
			}
			_, _ = fmt.Fprintf(a.stdout, "%s\t%s\t%s\t%s\n", dev.ID, dev.Platform, dev.State, dev.Name)
			return nil
		},
	}

	f := cmd.Flags()
	f.StringVar(&platform, "platform", "", "Target platform: android, android-tv, ios, tvos (required)")
	f.BoolVar(&headed, "headed", false, "Run the virtual device with a visible window")
	f.DurationVar(&timeout, "timeout", 120*time.Second, "Maximum time to wait for boot")
	f.StringVar(&worker, "worker", "", "Remote worker name")
	return cmd
}

func (a *app) startIOSSimulator(ctx context.Context, name string, headed bool, timeout time.Duration) error {
	if a.deps.goos != "darwin" {
		return errcode.New(errcode.UnsupportedCapability, i18n.T(a.lang, "cli.ios_needs_macos"))
	}
	mgr := &apple.Manager{Sim: apple.Simctl{Run: a.appleRun()}}
	dev, err := mgr.Start(ctx, driver.StartOptions{Name: name, Platform: driver.IOS, Headed: headed, Timeout: timeout})
	if err != nil {
		return err
	}
	if a.jsonOut {
		return writeJSON(a.stdout, dev)
	}
	_, _ = fmt.Fprintf(a.stdout, "%s\t%s\t%s\t%s\n", dev.ID, dev.Platform, dev.State, dev.Name)
	return nil
}

func (a *app) newDeviceStopCmd() *cobra.Command {
	var (
		worker   string
		force    bool
		platform string
	)

	cmd := &cobra.Command{
		Use:   "stop ID",
		Short: "Stop a running virtual device",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("worker") || worker != "" {
				return errcode.New(errcode.UnavailableFeature, "device stop --worker is not available in this version: run fahis device stop on the worker host")
			}
			if platform != "" {
				switch driver.Platform(platform) {
				case driver.Android, driver.AndroidTV, driver.IOS, driver.TVOS, driver.Tizen, driver.WebOS:
				default:
					return errcode.New(errcode.InvalidInput, fmt.Sprintf("unsupported platform %q", platform))
				}
			}

			adb, err := a.newADB()
			if err != nil {
				return err
			}

			emu := &android.Emulator{
				ADB:   adb,
				Store: session.OwnershipStore{Dir: filepath.Join(a.loaded.Home, "run", "owned")},
			}
			if err := a.withDeviceLease(args[0], func() error {
				return emu.StopDevice(cmd.Context(), args[0], force)
			}); err != nil {
				return err
			}

			if a.jsonOut {
				return writeJSON(a.stdout, map[string]any{
					"ok": true,
					"id": args[0],
				})
			}
			_, _ = fmt.Fprintln(a.stdout, i18n.T(a.lang, "cli.done"))
			return nil
		},
	}

	f := cmd.Flags()
	f.StringVar(&platform, "platform", "", "Target platform: android, android-tv, ios, tvos")
	f.StringVar(&worker, "worker", "", "Remote worker name")
	f.BoolVar(&force, "force", false, "Force-stop an emulator not started by Fahis")
	return cmd
}

func (a *app) androidDevices(ctx context.Context) ([]driver.Device, error) {
	adb, err := a.newADB()
	if err != nil {
		return nil, err
	}
	return adb.Devices(ctx)
}

func (a *app) newADB() (*android.ADB, error) {
	userHome, _ := os.UserHomeDir()
	path, err := android.FindADB(a.deps.getenv, a.deps.goos, userHome)
	if err != nil {
		return nil, err
	}
	return android.NewADB(path, a.deps.runner), nil
}

func (a *app) discoverAndroidSDKRoot() (string, bool, error) {
	if a.loaded.Home != "" {
		managedPath := filepath.Join(a.loaded.Home, "android-sdk")
		if info, err := os.Stat(managedPath); err == nil && info.IsDir() {
			return managedPath, true, nil
		}
	}

	var candidates []string
	if v := a.deps.getenv("FAHIS_HOME"); v != "" {
		candidates = append(candidates, filepath.Join(v, "android-sdk"))
	}
	if v := a.deps.getenv("ANDROID_HOME"); v != "" {
		candidates = append(candidates, v)
	}
	if v := a.deps.getenv("ANDROID_SDK_ROOT"); v != "" {
		candidates = append(candidates, v)
	}
	userHome, _ := os.UserHomeDir()
	switch a.deps.goos {
	case "darwin":
		if userHome != "" {
			candidates = append(candidates, filepath.Join(userHome, "Library", "Android", "sdk"))
		}
	case "linux":
		if userHome != "" {
			candidates = append(candidates, filepath.Join(userHome, "Android", "Sdk"))
		}
	case "windows":
		if v := a.deps.getenv("LOCALAPPDATA"); v != "" {
			candidates = append(candidates, filepath.Join(v, "Android", "Sdk"))
		}
	}

	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && info.IsDir() {
			managed := a.loaded.Home != "" && filepath.Clean(c) == filepath.Clean(filepath.Join(a.loaded.Home, "android-sdk"))
			return c, managed, nil
		}
	}
	return "", false, errcode.New(errcode.UnsupportedCapability, "android SDK not found")
}
