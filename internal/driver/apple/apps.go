package apple

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// Apps manages applications on one simulator through simctl.
type Apps struct {
	Sim  Simctl
	Run  Runner // runs plutil; ExecRunner when nil
	UDID string
	// Locale, when set (BCP-47), is added to every launch as -AppleLanguages and -AppleLocale, before any other
	// launch arguments.
	Locale string
}

var (
	_ driver.AppManager = (*Apps)(nil)
	_ AppOps            = (*Apps)(nil)
)

// Install installs the .app directory art.Path after checking that its CFBundleIdentifier equals art.ID.
func (a *Apps) Install(ctx context.Context, art driver.AppArtifact) error {
	if err := checkBundleID(string(art.ID)); err != nil {
		return err
	}
	if err := checkUDID(a.UDID); err != nil {
		return err
	}
	if art.Path == "" || !strings.HasSuffix(strings.TrimRight(art.Path, "/"), ".app") || strings.ContainsRune(art.Path, 0) {
		return errcode.New(errcode.InvalidInput, "app path must be a .app directory")
	}
	abs, err := filepath.Abs(art.Path)
	if err != nil {
		return errcode.New(errcode.InvalidInput, "app path is not valid")
	}
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		return errcode.New(errcode.InvalidInput, "app path must be a .app directory")
	}
	var run Runner = ExecRunner{}
	if a.Run != nil {
		run = a.Run
	}
	out, _, err := run.Run(ctx, "plutil", []string{"-extract", "CFBundleIdentifier", "raw", "-o", "-", filepath.Join(abs, "Info.plist")}, nil)
	if err != nil {
		if e, ok := errcode.As(err); ok {
			return e
		}
		return errcode.New(errcode.DriverError, "could not read the app's CFBundleIdentifier")
	}
	got := strings.TrimSpace(string(out))
	if got == "" {
		return errcode.New(errcode.PolicyDenied, "app has an empty CFBundleIdentifier")
	}
	if got != string(art.ID) {
		return errcode.New(errcode.PolicyDenied, "app bundle identifier does not match the expected app ID")
	}
	return a.Sim.Install(ctx, a.UDID, abs)
}

// Launch launches the app.
func (a *Apps) Launch(ctx context.Context, id driver.AppID) error {
	return a.Sim.Launch(ctx, a.UDID, string(id), localeArgs(a.Locale)...)
}

// localeArgs is the launch arguments that set the app's language: "-AppleLanguages (ar-SA) -AppleLocale ar_SA".
func localeArgs(locale string) []string {
	if locale == "" {
		return nil
	}
	return []string{"-AppleLanguages", "(" + locale + ")", "-AppleLocale", strings.ReplaceAll(locale, "-", "_")}
}

// LaunchWithArguments launches the app with process arguments; a running copy is terminated first.
func (a *Apps) LaunchWithArguments(ctx context.Context, id driver.AppID, args []string) error {
	return a.Sim.Launch(ctx, a.UDID, string(id), append(localeArgs(a.Locale), args...)...)
}

// OpenURL opens url on the simulator.
func (a *Apps) OpenURL(ctx context.Context, _, url string) error {
	return a.Sim.OpenURL(ctx, a.UDID, url)
}

// Terminate terminates the app; one that is not running is fine.
func (a *Apps) Terminate(ctx context.Context, id driver.AppID) error {
	return a.Sim.Terminate(ctx, a.UDID, string(id))
}

// Reset is unsupported: Fahis never labels terminate-and-relaunch as clearing data.
func (a *Apps) Reset(context.Context, driver.AppID) error {
	return errcode.New(errcode.UnsupportedCapability, "app reset is not supported on Apple simulators")
}
