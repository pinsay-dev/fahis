package cli

import (
	"fmt"
	"maps"
	"slices"

	"github.com/spf13/cobra"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/android"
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
			resolvedName, target, err := a.selectAndroidTarget(targetName)
			if err != nil {
				return err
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
			if err := a.withDeviceLease(target.Device, func() error {
				return adb.Install(cmd.Context(), target.Device, apkPath, replace, false)
			}); err != nil {
				return err
			}

			if a.jsonOut {
				return writeJSON(a.stdout, map[string]any{
					"ok":          true,
					"target":      resolvedName,
					"device":      target.Device,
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
			resolvedName, target, err := a.selectAndroidTarget(targetName)
			if err != nil {
				return err
			}

			appID := args[0]
			if !slices.Contains(a.loaded.Config.AllowedApps, appID) {
				return errcode.New(errcode.PolicyDenied, fmt.Sprintf("app %q is not in allowedApps", appID))
			}

			adb, err := a.newADB()
			if err != nil {
				return err
			}
			if err := a.withDeviceLease(target.Device, func() error {
				return fahistarget.LaunchApp(cmd.Context(), adb, target.Device, appID)
			}); err != nil {
				return err
			}

			if a.jsonOut {
				return writeJSON(a.stdout, map[string]any{
					"ok":     true,
					"target": resolvedName,
					"device": target.Device,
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
			resolvedName, target, err := a.selectAndroidTarget(targetName)
			if err != nil {
				return err
			}

			appID := args[0]
			if !slices.Contains(a.loaded.Config.AllowedApps, appID) {
				return errcode.New(errcode.PolicyDenied, fmt.Sprintf("app %q is not in allowedApps", appID))
			}

			adb, err := a.newADB()
			if err != nil {
				return err
			}
			if err := a.withDeviceLease(target.Device, func() error {
				_, err := adb.Shell(cmd.Context(), target.Device, "am", "force-stop", appID)
				return err
			}); err != nil {
				return err
			}

			if a.jsonOut {
				return writeJSON(a.stdout, map[string]any{
					"ok":     true,
					"target": resolvedName,
					"device": target.Device,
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

// selectAndroidTarget resolves --target using SPEC §7.2 target selection rules:
// explicit --target names a config entry; without it, exactly one compatible target must exist.
func (a *app) selectAndroidTarget(name string) (string, config.Target, error) {
	targets := a.loaded.Config.Targets
	if name != "" {
		t, ok := targets[name]
		if !ok {
			return "", config.Target{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("unknown target %q", name))
		}
		if t.Worker != "" {
			return "", config.Target{}, errcode.New(errcode.UnavailableFeature, "app commands on worker targets are not available in this version: run them on the worker host")
		}
		switch driver.Platform(t.Platform) {
		case driver.Android, driver.AndroidTV:
			return name, t, nil
		case driver.IOS, driver.TVOS:
			return "", config.Target{}, a.unavailable("platform "+t.Platform, 4)
		case driver.Tizen, driver.WebOS:
			return "", config.Target{}, a.unavailable("platform "+t.Platform, 5)
		default:
			return "", config.Target{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("unsupported target platform %q", t.Platform))
		}
	}

	var compatible []string
	for _, k := range slices.Sorted(maps.Keys(targets)) {
		t := targets[k]
		if t.Platform == string(driver.Android) || t.Platform == string(driver.AndroidTV) {
			compatible = append(compatible, k)
		}
	}

	switch len(compatible) {
	case 0:
		return "", config.Target{}, errcode.New(errcode.InvalidInput, i18n.T(a.lang, "cli.no_target"))
	case 1:
		t := targets[compatible[0]]
		if t.Worker != "" {
			return "", config.Target{}, errcode.New(errcode.UnavailableFeature, "app commands on worker targets are not available in this version: run them on the worker host")
		}
		return compatible[0], t, nil
	default:
		return "", config.Target{}, errcode.New(errcode.InvalidInput, i18n.T(a.lang, "cli.ambiguous_target"))
	}
}
