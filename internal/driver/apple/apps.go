package apple

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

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

	launchSent atomic.Bool // the last launch issued its launch command (LaunchSent)
}

// LaunchSent reports whether the last launch got as far as starting the `simctl launch` process itself.
func (a *Apps) LaunchSent() bool { return a.launchSent.Load() }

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
	return a.LaunchWithArguments(ctx, id, nil)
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
	a.launchSent.Store(false)
	sim := a.Sim
	sim.onLaunchStarted = func() { a.launchSent.Store(true) }
	return sim.Launch(ctx, a.UDID, string(id), append(localeArgs(a.Locale), args...)...)
}

// OpenURL opens url on the simulator.
func (a *Apps) OpenURL(ctx context.Context, _, url string) error {
	return a.Sim.OpenURL(ctx, a.UDID, url)
}

// Terminate terminates the app; one that is not running is fine.
func (a *Apps) Terminate(ctx context.Context, id driver.AppID) error {
	return a.Sim.Terminate(ctx, a.UDID, string(id))
}

// Reset clears an app's data on a simulator by reinstalling the installed bundle: data container, defaults and
// privacy answers start fresh; keychain items stay, as after a real uninstall (D3). When the uninstall or the reinstall
// fails, the copy is kept and its path is in the error. Once the uninstall starts, the reset runs to its end (up to
// reinstallBudget) even when ctx ends, so the app is never left uninstalled by a step's deadline.
func (a *Apps) Reset(ctx context.Context, id driver.AppID) error {
	bundleID := string(id)
	src, err := a.Sim.AppPath(ctx, a.UDID, bundleID)
	if err != nil {
		if code := errcode.CodeOf(err); code == errcode.InvalidInput || code == errcode.PolicyDenied {
			return err
		}
		msg := err.Error()
		if strings.Contains(msg, "NSPOSIXErrorDomain, code=2") || strings.Contains(msg, "No such file or directory") || strings.Contains(msg, "Unable to locate") {
			return errcode.New(errcode.PreconditionFailed, fmt.Sprintf("app %s is not installed on the simulator", bundleID))
		}
		return errcode.New(errcode.DriverError, "app reset: cannot read the installed app: "+msg)
	}
	if src == "" {
		return errcode.New(errcode.PreconditionFailed, fmt.Sprintf("app %s is not installed on the simulator", bundleID))
	}
	tmp, err := os.MkdirTemp("", "fahis-reset-*")
	if err != nil {
		return errcode.New(errcode.DriverError, "app reset: temp dir: "+err.Error())
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(tmp)
		}
	}()
	copyPath := filepath.Join(tmp, filepath.Base(src))
	var run Runner = ExecRunner{}
	if a.Run != nil {
		run = a.Run
	}
	if _, _, err := run.Run(ctx, "ditto", []string{src, copyPath}, nil); err != nil {
		return errcode.New(errcode.DriverError, "app reset: copy of the installed app failed: "+err.Error())
	}
	// Up to the uninstall, the step's deadline or cancellation is honoured and the app is left as it was. From the
	// uninstall on, they must not stop the reset half-way: that left the app uninstalled for every later run (CI,
	// T37). The uninstall and the reinstall run to their end instead, bounded by reinstallBudget.
	if err := a.Sim.Terminate(ctx, a.UDID, bundleID); err != nil { // Simctl.Terminate: nil when the app is not running
		// Keep the code and the inner cause of a coded error, so its message is not printed twice.
		code, msg, cause := errcode.DriverError, err.Error(), error(nil)
		if e, ok := errcode.As(err); ok {
			code, msg, cause = e.Code, e.Message, e.Cause
		}
		return errcode.Wrap(code, "app reset: terminate failed; the app is still installed with its data: "+msg, cause)
	}
	if err := ctx.Err(); err != nil {
		return errcode.Wrap(errcode.ActionTimeout, "app reset: the step ended before the uninstall; the app is still installed with its data", err)
	}
	sctx, scancel := context.WithTimeout(context.WithoutCancel(ctx), reinstallBudget)
	defer scancel()
	if err := a.Sim.Uninstall(sctx, a.UDID, bundleID); err != nil {
		keep = true
		return errcode.New(errcode.DriverError, fmt.Sprintf("app reset: uninstall failed; a copy of the app is kept at %s (%s): %s", copyPath, reinstallHint(copyPath), err.Error()))
	}
	if err := a.Sim.Install(sctx, a.UDID, copyPath); err != nil {
		keep = true
		return errcode.New(errcode.DriverError, fmt.Sprintf("app reset: reinstall failed, the app is no longer installed; a copy of it is kept at %s (%s): %s", copyPath, reinstallHint(copyPath), err.Error()))
	}
	return nil
}

// reinstallBudget bounds the uninstall and reinstall of Reset, which ignore the caller's deadline.
var reinstallBudget = 3 * time.Minute

// reinstallHint is the command that installs a kept copy again. The path is single-quoted for a POSIX shell (a
// bundle name can hold spaces); --target names the project's iOS target, needed when it has several targets.
func reinstallHint(path string) string {
	return "install it again with `fahis app install --target <ios-target> " + shellQuote(path) + "`"
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
