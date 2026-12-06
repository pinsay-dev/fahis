package apple

import (
	"errors"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const (
	schemeBundle   = "dev.pinsay.fahis.demo.nativeios"
	schemeAppPath  = "/sim/Containers/Bundle/Application/X/DemoNativeIOS.app"
	schemeTypesRaw = `[{"CFBundleURLName":"x","CFBundleURLSchemes":["FahisDemo","fahisdemo","bad scheme"]}]`
)

// schemeRunner answers the simctl list, get_app_container and plutil calls of the scheme tests.
func schemeRunner(plutilOut, plutilErr string, failWrite bool) *scriptRunner {
	return &scriptRunner{reply: func(name string, args []string) ([]byte, []byte, error) {
		switch {
		case name == "plutil":
			if plutilErr != "" {
				return nil, []byte(plutilErr), errors.New("exit status 1")
			}
			return []byte(plutilOut), nil, nil
		case name == "xcrun" && len(args) > 1 && args[1] == "list":
			return []byte(ownedDevicesJSON), nil, nil
		case name == "xcrun" && len(args) > 1 && args[1] == "get_app_container":
			return []byte(schemeAppPath + "\n"), nil, nil
		case name == "xcrun" && len(args) > 1 && args[1] == "spawn" && failWrite:
			return nil, []byte("defaults: boom"), errors.New("exit status 1")
		}
		return nil, nil, nil
	}}
}

func TestAppURLSchemes(t *testing.T) {
	r := schemeRunner(schemeTypesRaw, "", false)
	got, err := Simctl{Run: r}.AppURLSchemes(t.Context(), testUDID, schemeBundle)
	if err != nil || len(got) != 1 || got[0] != "fahisdemo" {
		t.Fatalf("schemes = %v, %v", got, err)
	}
	c := r.got()
	if len(c) != 2 || joined(c[0]) != "simctl get_app_container "+testUDID+" "+schemeBundle+" app" ||
		c[1].Name != "plutil" || joined(c[1]) != "-extract CFBundleURLTypes json -o - "+schemeAppPath+"/Info.plist" {
		t.Fatalf("calls = %+v", c)
	}

	r = schemeRunner("", "Could not extract value, error: No value at that key path or invalid key path: CFBundleURLTypes", false)
	if got, err := (Simctl{Run: r}).AppURLSchemes(t.Context(), testUDID, schemeBundle); err != nil || got != nil {
		t.Fatalf("no key: %v, %v", got, err)
	}

	r = schemeRunner("", "", false)
	_, err = Simctl{Run: r}.AppURLSchemes(t.Context(), otherUDID, schemeBundle)
	wantCode(t, err, errcode.PolicyDenied)
	for _, c := range r.got() {
		t.Fatalf("a command ran on a foreign simulator: %s", c)
	}
}

func TestApproveScheme(t *testing.T) {
	r := schemeRunner("", "", false)
	s := Simctl{Run: r}
	if err := s.ApproveScheme(t.Context(), testUDID, "fahisdemo", schemeBundle); err != nil {
		t.Fatal(err)
	}
	c := r.got()
	want := "xcrun simctl spawn " + testUDID + " defaults write com.apple.launchservices.schemeapproval " +
		"com.apple.CoreSimulator.CoreSimulatorBridge-->fahisdemo -string " + schemeBundle
	if len(c) != 1 || c[0].String() != want {
		t.Fatalf("calls = %+v", c)
	}

	r = schemeRunner("", "", false)
	s = Simctl{Run: r}
	for _, bad := range []string{"a b", "-x", strings.Repeat("a", 65), ""} {
		wantCode(t, s.ApproveScheme(t.Context(), testUDID, bad, schemeBundle), errcode.InvalidInput)
	}
	wantCode(t, s.ApproveScheme(t.Context(), otherUDID, "fahisdemo", schemeBundle), errcode.PolicyDenied)
	if got := r.got(); len(got) != 0 {
		t.Fatalf("commands ran: %+v", got)
	}
}

func schemeDriver(t *testing.T, r *scriptRunner) *Driver {
	t.Helper()
	apps := &Apps{Sim: Simctl{Run: r}, Run: r, UDID: testUDID}
	d, _, _ := newTestDriver(t, driver.IOS, apps)
	d.opts.BundleID = schemeBundle
	return d
}

func verbs(r *scriptRunner) []string {
	var out []string
	for _, c := range r.got() {
		if c.Name == "plutil" {
			out = append(out, "plutil")
		} else if c.Name == "xcrun" && len(c.Args) > 3 && c.Args[1] == "spawn" {
			out = append(out, "defaults-write")
		} else {
			out = append(out, c.Args[1])
		}
	}
	return out
}

func TestOpenLinkApprovesOwnScheme(t *testing.T) {
	r := schemeRunner(schemeTypesRaw, "", false)
	d := schemeDriver(t, r)
	res, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindOpenLink, URL: "fahisdemo://parity?a=1"})
	if err != nil || len(res.Warnings) != 0 {
		t.Fatalf("res = %+v, %v", res, err)
	}
	if got, want := strings.Join(verbs(r), ","), "get_app_container,plutil,defaults-write,openurl"; got != want {
		t.Fatalf("calls = %s, want %s", got, want)
	}
	// the key names the scheme and the app under test's own bundle id
	if c := r.got()[2]; c.Args[len(c.Args)-1] != schemeBundle || c.Args[len(c.Args)-3] != schemeApprovalKeyPrefix+"fahisdemo" {
		t.Fatalf("defaults write = %+v", c)
	}

	// the same scheme again: cached, only openurl
	n := len(r.got())
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindOpenLink, URL: "FahisDemo://other"}); err != nil {
		t.Fatal(err)
	}
	if got := verbs(r)[n:]; strings.Join(got, ",") != "openurl" {
		t.Fatalf("second link = %v", got)
	}
}

func TestOpenLinkNeverApprovesForeignScheme(t *testing.T) {
	r := schemeRunner(schemeTypesRaw, "", false)
	d := schemeDriver(t, r)
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindOpenLink, URL: "otherapp://x"}); err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(verbs(r), ","), "get_app_container,plutil,openurl"; got != want {
		t.Fatalf("calls = %s, want %s", got, want)
	}
}

func TestOpenLinkWebLinkNeverApproved(t *testing.T) {
	r := schemeRunner(schemeTypesRaw, "", false)
	d := schemeDriver(t, r)
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindOpenLink, URL: "https://example.com"}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(verbs(r), ","); got != "openurl" {
		t.Fatalf("calls = %s", got)
	}
}

func TestOpenLinkApproveFailureWarns(t *testing.T) {
	r := schemeRunner(schemeTypesRaw, "", true)
	d := schemeDriver(t, r)
	res, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindOpenLink, URL: "fahisdemo://x"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "fahisdemo") {
		t.Fatalf("warnings = %v", res.Warnings)
	}
	if got, want := strings.Join(verbs(r), ","), "get_app_container,plutil,defaults-write,openurl"; got != want {
		t.Fatalf("calls = %s, want %s", got, want)
	}
}
