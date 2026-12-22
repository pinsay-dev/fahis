package apple

import (
	"context"
	"net/http/httptrace"
	"strings"
	"sync/atomic"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// RemoteApps manages the app under test on a TestingBot iPhone through Appium mobile: scripts (PLAN § Phase B).
type RemoteApps struct {
	C      *Client // a remote client (NewRemoteClient)
	AppURL string  // the session's app (tb://… or https://…), for Reset
	Locale string  // BCP-47; added to every launch like Apps.localeArgs

	launchSent atomic.Bool // the last launch issued mobile: launchApp (LaunchSent)
}

// LaunchSent reports whether the last launch got as far as sending the launch command itself: a terminate before it
// that did not answer means it was not.
func (r *RemoteApps) LaunchSent() bool { return r.launchSent.Load() }

var _ AppOps = (*RemoteApps)(nil)

// Launch launches the app.
func (r *RemoteApps) Launch(ctx context.Context, id driver.AppID) error {
	return r.LaunchWithArguments(ctx, id, nil)
}

// LaunchWithArguments terminates a running copy, then launches the app with the locale arguments and args.
func (r *RemoteApps) LaunchWithArguments(ctx context.Context, id driver.AppID, args []string) error {
	r.launchSent.Store(false)
	if err := checkBundleID(string(id)); err != nil {
		return err
	}
	if err := r.C.Execute(ctx, "mobile: terminateApp", map[string]any{"bundleId": string(id)}, nil); err != nil && !notRunning(err) {
		return err
	}
	argv := append(localeArgs(r.Locale), args...)
	if argv == nil {
		argv = []string{}
	}
	// The mark is set once the request is written to the connection, not before: a dial or TLS handshake that did not
	// finish before the deadline sent nothing.
	traced := httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteRequest: func(i httptrace.WroteRequestInfo) {
		if i.Err == nil {
			r.launchSent.Store(true)
		}
	}})
	return r.C.Execute(traced, "mobile: launchApp", map[string]any{"bundleId": string(id), "arguments": argv}, nil)
}

// notRunning reports whether a terminate failed only because the app was not running.
func notRunning(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "not running")
}

// Terminate terminates the app.
func (r *RemoteApps) Terminate(ctx context.Context, id driver.AppID) error {
	if err := checkBundleID(string(id)); err != nil {
		return err
	}
	return r.C.Execute(ctx, "mobile: terminateApp", map[string]any{"bundleId": string(id)}, nil)
}

// OpenURL opens url through the app under test's deep-link handler.
func (r *RemoteApps) OpenURL(ctx context.Context, bundleID, url string) error {
	return r.C.Execute(ctx, "mobile: deepLink", map[string]any{"url": url, "bundleId": bundleID}, nil)
}

// Reset removes the app, installs it again from AppURL, then launches and terminates it once; the app is left installed and not running.
func (r *RemoteApps) Reset(ctx context.Context, id driver.AppID) error {
	if r.AppURL == "" {
		return errcode.New(errcode.UnsupportedCapability, "app reset needs the session's app URL")
	}
	if err := checkBundleID(string(id)); err != nil {
		return err
	}
	if err := r.C.Execute(ctx, "mobile: removeApp", map[string]any{"bundleId": string(id)}, nil); err != nil {
		return err
	}
	if err := r.C.Execute(ctx, "mobile: installApp", map[string]any{"app": r.AppURL}, nil); err != nil {
		return err
	}
	var state int
	if err := r.C.Execute(ctx, "mobile: queryAppState", map[string]any{"bundleId": string(id)}, &state); err != nil {
		return err
	}
	if state != 1 {
		return errcode.New(errcode.DriverError, "app reset did not leave the app installed")
	}
	// The hub's XCUITest session answers 400 "not running" to every call after a reinstall until the app is launched
	// (T21 probe): launch it once with the locale arguments, then terminate it, so the session is usable and the app is
	// left installed and not running, as on a fresh install.
	if err := r.LaunchWithArguments(ctx, id, nil); err != nil {
		return err
	}
	return r.Terminate(ctx, id)
}
