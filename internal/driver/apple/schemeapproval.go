package apple

import (
	"context"
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// schemeApprovalDomain and schemeApprovalKeyPrefix are the simulator preference CoreSimulatorBridge reads before it
// asks "Open in <app>?" for a `simctl openurl` link; a key naming the scheme and the app's bundle id skips the prompt.
const (
	schemeApprovalDomain    = "com.apple.launchservices.schemeapproval"
	schemeApprovalKeyPrefix = "com.apple.CoreSimulator.CoreSimulatorBridge-->"
)

// linkSchemeRE is a URL scheme as RFC 3986 allows it, lower-cased, at most 64 bytes.
var linkSchemeRE = regexp.MustCompile(`^[a-z][a-z0-9+.-]{0,63}$`)

// AppURLSchemes returns the URL schemes bundleID declares in its Info.plist (CFBundleURLTypes), lower-cased,
// valid, de-duplicated, in order.
func (s Simctl) AppURLSchemes(ctx context.Context, udid, bundleID string) ([]string, error) {
	if err := checkUDID(udid); err != nil {
		return nil, err
	}
	if err := checkBundleID(bundleID); err != nil {
		return nil, err
	}
	if _, err := s.owned(ctx, udid, "read an app on"); err != nil {
		return nil, err
	}
	stdout, stderr, err := s.simctl(ctx, "get_app_container", udid, bundleID, "app")
	if err != nil {
		return nil, failure("simctl get_app_container", stderr, err)
	}
	app := strings.TrimSpace(string(stdout))
	if app == "" {
		return nil, errcode.New(errcode.DriverError, "could not find the app's bundle")
	}
	// The bundle path is the Mac's (simctl's output), whatever OS the test runs on: join with "/".
	out, stderr, err := s.runner().Run(ctx, "plutil",
		[]string{"-extract", "CFBundleURLTypes", "json", "-o", "-", path.Join(app, "Info.plist")}, nil)
	if err != nil {
		if strings.Contains(string(stderr), "No value at that key path") {
			return nil, nil
		}
		return nil, failure("plutil", stderr, err)
	}
	if len(strings.TrimSpace(string(out))) == 0 {
		return nil, nil
	}
	var types []struct {
		CFBundleURLSchemes []string
	}
	if err := json.Unmarshal(out, &types); err != nil {
		return nil, errcode.New(errcode.DriverError, "could not read the app's URL schemes")
	}
	var schemes []string
	for _, t := range types {
		for _, sc := range t.CFBundleURLSchemes {
			sc = strings.ToLower(sc)
			if linkSchemeRE.MatchString(sc) && !slices.Contains(schemes, sc) {
				schemes = append(schemes, sc)
			}
		}
	}
	return schemes, nil
}

// ApproveScheme tells the simulator that scheme links open bundleID without asking "Open in <app>?".
func (s Simctl) ApproveScheme(ctx context.Context, udid, scheme, bundleID string) error {
	if err := checkUDID(udid); err != nil {
		return err
	}
	if err := checkBundleID(bundleID); err != nil {
		return err
	}
	if !linkSchemeRE.MatchString(scheme) {
		return errcode.New(errcode.InvalidInput, "link scheme is not valid")
	}
	if _, err := s.owned(ctx, udid, "approve a link scheme on"); err != nil {
		return err
	}
	_, stderr, err := s.simctl(ctx, "spawn", udid, "defaults", "write", schemeApprovalDomain,
		schemeApprovalKeyPrefix+scheme, "-string", bundleID)
	if err != nil {
		return failure("simctl spawn defaults write", stderr, err)
	}
	return nil
}
