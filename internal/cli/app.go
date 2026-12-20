package cli

import (
	"context"
	"fmt"
	"slices"

	"github.com/spf13/cobra"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/android"
	"github.com/pinsay-dev/fahis/internal/driver/apple"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/i18n"
	fahistarget "github.com/pinsay-dev/fahis/internal/target"
)

func (a *app) newAppCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "app",
		Short: "Install, launch, and stop applications on a target device",
	}
	cmd.AddCommand(
		a.newAppInstallCmd(),
		a.newAppLaunchCmd(),
		a.newAppStopCmd(),
	)
	return cmd
}

func (a *app) newAppInstallCmd() *cobra.Command {
	var (
		targetName string
		replace    bool
	)

	cmd := &cobra.Command{
		Use:   "install PATH",
		Short: "Inspect and install an application package on a target",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			resolvedName, target, err := a.selectAppTarget(targetName)
			if err != nil {
				return err
			}

			if driver.Platform(target.Platform) == driver.IOS {
				return a.iosInstall(cmd.Context(), resolvedName, target, args[0])
			}

			apkPath := args[0]
			info, err := android.ReadAPKInfo(apkPath)
			if err != nil {
				return err
			}

			if info.Package != target.App || !slices.Contains(a.loaded.Config.AllowedApps, info.Package) {
				return errcode.New(errcode.PolicyDenied, fmt.Sprintf("apk package %q is not permitted for target %q (expected %q)", info.Package, resolvedName, target.App))
			}

			adb, err := a.newADB()
			if err != nil {
				return err
			}
			serial, err := fahistarget.AndroidSerial(cmd.Context(), adb, target)
			if err != nil {
				return err
			}
			if err := a.withDeviceLease(serial, func() error {
				return adb.Install(cmd.Context(), serial, apkPath, replace, false)
			}); err != nil {
				return err
			}

			if a.jsonOut {
				return writeJSON(a.stdout, map[string]any{
					"ok":          true,
					"target":      resolvedName,
					"device":      serial,
					"package":     info.Package,
					"versionName": info.VersionName,
					"versionCode": info.VersionCode,
				})
			}
			_, _ = fmt.Fprintln(a.stdout, i18n.T(a.lang, "cli.done"))
			return nil
		},
	}

	f := cmd.Flags()
	f.StringVar(&targetName, "target", "", "Configured target name")
	f.BoolVar(&replace, "replace", false, "Replace existing application (-r)")
	return cmd
}

func (a *app) newAppLaunchCmd() *cobra.Command {
	var targetName string

	cmd := &cobra.Command{
		Use:   "launch APP_ID",
		Short: "Launch an allowed application on a target",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			resolvedName, target, err := a.selectAppTarget(targetName)
			if err != nil {
				return err
			}

			appID := args[0]
			if !slices.Contains(a.loaded.Config.AllowedApps, appID) && !(driver.Platform(target.Platform) == driver.IOS && appID == target.App) {
				return errcode.New(errcode.PolicyDenied, fmt.Sprintf("app %q is not in allowedApps", appID))
			}
			if driver.Platform(target.Platform) == driver.IOS {
				return a.iosAppAction(cmd.Context(), resolvedName, target, appID, true)
			}

			adb, err := a.newADB()
			if err != nil {
				return err
			}
			serial, err := fahistarget.AndroidSerial(cmd.Context(), adb, target)
			if err != nil {
				return err
			}
			if err := a.withDeviceLease(serial, func() error {
				return fahistarget.LaunchApp(cmd.Context(), adb, serial, appID)
			}); err != nil {
				return err
			}

			if a.jsonOut {
				return writeJSON(a.stdout, map[string]any{
					"ok":     true,
					"target": resolvedName,
					"device": serial,
					"appId":  appID,
				})
			}
			_, _ = fmt.Fprintln(a.stdout, i18n.T(a.lang, "cli.done"))
			return nil
		},
	}

	cmd.Flags().StringVar(&targetName, "target", "", "Configured target name")
	return cmd
}

func (a *app) newAppStopCmd() *cobra.Command {
	var targetName string

	cmd := &cobra.Command{
		Use:   "stop APP_ID",
		Short: "Stop an allowed application on a target",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			resolvedName, target, err := a.selectAppTarget(targetName)
			if err != nil {
				return err
			}

			appID := args[0]
			if !slices.Contains(a.loaded.Config.AllowedApps, appID) && !(driver.Platform(target.Platform) == driver.IOS && appID == target.App) {
				return errcode.New(errcode.PolicyDenied, fmt.Sprintf("app %q is not in allowedApps", appID))
			}
			if driver.Platform(target.Platform) == driver.IOS {
				return a.iosAppAction(cmd.Context(), resolvedName, target, appID, false)
			}

			adb, err := a.newADB()
			if err != nil {
				return err
			}
			serial, err := fahistarget.AndroidSerial(cmd.Context(), adb, target)
			if err != nil {
				return err
			}
			if err := a.withDeviceLease(serial, func() error {
				_, err := adb.Shell(cmd.Context(), serial, "am", "force-stop", appID)
				return err
			}); err != nil {
				return err
			}

			if a.jsonOut {
				return writeJSON(a.stdout, map[string]any{
					"ok":     true,
					"target": resolvedName,
					"device": serial,
					"appId":  appID,
				})
			}
			_, _ = fmt.Fprintln(a.stdout, i18n.T(a.lang, "cli.done"))
			return nil
		},
	}

	cmd.Flags().StringVar(&targetName, "target", "", "Configured target name")
	return cmd
}

// selectAppTarget resolves --target: an explicit name must be a configured target; without it the one selectable
// (android, android-tv, ios or tizen) target is used. tvos, tizen and webos targets are refused (a tizen browser
// target with UNSUPPORTED_CAPABILITY).
func (a *app) selectAppTarget(name string) (string, config.Target, error) {
	targets := a.loaded.Config.Targets
	if name == "" {
		if len(targets) == 0 {
			return "", config.Target{}, errcode.New(errcode.InvalidInput, i18n.T(a.lang, "cli.no_target"))
		}
		n, err := fahistarget.DefaultTarget(a.loaded.Config, "pass --target")
		if err != nil {
			return "", config.Target{}, err
		}
		name = n
	}
	t, ok := targets[name]
	if !ok {
		return "", config.Target{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("unknown target %q", name))
	}
	if t.Worker != "" {
		return "", config.Target{}, errcode.New(errcode.UnavailableFeature, "app commands on worker targets are not available in this version: run them on the worker host")
	}
	switch driver.Platform(t.Platform) {
	case driver.Android, driver.AndroidTV, driver.IOS:
		return name, t, nil
	case driver.TVOS:
		return "", config.Target{}, a.unavailable("platform "+t.Platform, 4)
	case driver.Tizen, driver.WebOS:
		if t.DevTools != "" {
			return "", config.Target{}, errcode.New(errcode.UnsupportedCapability, fmt.Sprintf("target %s is a browser DevTools target: fahis app install, launch and stop apply only to TV targets through sdb; open the app's page in the browser yourself", name))
		}
		return "", config.Target{}, a.unavailable("platform "+t.Platform, 5)
	default:
		return "", config.Target{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("unsupported target platform %q", t.Platform))
	}
}

// iosApps resolves the target's booted fahis-* simulator and returns its app manager and UDID.
func (a *app) iosApps(ctx context.Context, t config.Target) (*apple.Apps, error) {
	if a.deps.goos != "darwin" {
		return nil, errcode.New(errcode.UnsupportedCapability, i18n.T(a.lang, "cli.ios_needs_macos"))
	}
	sim := apple.Simctl{Run: a.appleRun()}
	dev, err := fahistarget.ResolveSimulator(ctx, sim, t.Device, true)
	if err != nil {
		return nil, err
	}
	return &apple.Apps{Sim: sim, Run: a.appleRun(), UDID: dev.UDID}, nil
}

func (a *app) iosInstall(ctx context.Context, name string, t config.Target, path string) error {
	apps, err := a.iosApps(ctx, t)
	if err != nil {
		return err
	}
	if err := a.withDeviceLease(apps.UDID, func() error {
		return apps.Install(ctx, driver.AppArtifact{Path: path, ID: driver.AppID(t.App)})
	}); err != nil {
		return err
	}
	if a.jsonOut {
		return writeJSON(a.stdout, map[string]any{
			"ok":      true,
			"target":  name,
			"device":  apps.UDID,
			"package": t.App,
		})
	}
	_, _ = fmt.Fprintln(a.stdout, i18n.T(a.lang, "cli.done"))
	return nil
}

func (a *app) iosAppAction(ctx context.Context, name string, t config.Target, appID string, launch bool) error {
	apps, err := a.iosApps(ctx, t)
	if err != nil {
		return err
	}
	if err := a.withDeviceLease(apps.UDID, func() error {
		if launch {
			return apps.Launch(ctx, driver.AppID(appID))
		}
		return apps.Terminate(ctx, driver.AppID(appID))
	}); err != nil {
		return err
	}
	if a.jsonOut {
		return writeJSON(a.stdout, map[string]any{
			"ok":     true,
			"target": name,
			"device": apps.UDID,
			"appId":  appID,
		})
	}
	_, _ = fmt.Fprintln(a.stdout, i18n.T(a.lang, "cli.done"))
	return nil
}
