package apple

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const resetSrc = "/Users/x/Library/Developer/CoreSimulator/Devices/D/data/Containers/Bundle/Application/A/Demo.app"

// resetApps is newApps whose get_app_container answers resetSrc and whose ditto creates the copy, so the test can
// see that the temp dir is removed afterwards. fail names a simctl verb (or "ditto"/"get_app_container") to fail.
func resetApps(fail string) (*Apps, *scriptRunner, *string) {
	var copyPath string
	r := &scriptRunner{}
	r.reply = func(name string, args []string) ([]byte, []byte, error) {
		switch {
		case name == "xcrun" && len(args) > 1 && args[1] == "list":
			return []byte(ownedDevicesJSON), nil, nil
		case name == "ditto":
			copyPath = args[1]
			if fail == "ditto" {
				return nil, nil, errors.New("exit 1")
			}
			_ = os.WriteFile(copyPath, []byte("x"), 0o644)
		case name == "xcrun" && len(args) > 1:
			if args[1] == "get_app_container" {
				if fail == "get_app_container" {
					return nil, []byte("An error was encountered processing the command (domain=NSPOSIXErrorDomain, code=2)"), errors.New("exit 2")
				}
				if fail == "shutting_down" {
					return nil, []byte("Unable to boot device in current state: Shutting Down"), errors.New("exit 1")
				}
				return []byte(resetSrc + "\n"), nil, nil
			}
			if args[1] == fail {
				return nil, []byte("boom"), errors.New("exit 1")
			}
		}
		return nil, nil, nil
	}
	return &Apps{Sim: Simctl{Run: r}, Run: r, UDID: testUDID}, r, &copyPath
}

func TestAppsResetReinstallsInOrder(t *testing.T) {
	a, r, copyPath := resetApps("")
	if err := a.Reset(t.Context(), "dev.pinsay.fahis.demo"); err != nil {
		t.Fatal(err)
	}
	c := r.got()
	var verbs []string
	for _, x := range c {
		if x.Name == "ditto" {
			verbs = append(verbs, "ditto")
		} else {
			verbs = append(verbs, x.Args[1])
		}
	}
	if got := strings.Join(verbs, ","); got != "get_app_container,ditto,terminate,uninstall,install" {
		t.Fatalf("calls = %s", got)
	}
	if c[1].Args[0] != resetSrc || c[1].Args[1] != *copyPath || filepath.Base(*copyPath) != "Demo.app" {
		t.Errorf("ditto = %+v", c[1])
	}
	if c[3].Args[3] != "dev.pinsay.fahis.demo" || c[4].Args[3] != *copyPath {
		t.Errorf("uninstall/install = %+v %+v", c[3], c[4])
	}
	if _, err := os.Stat(filepath.Dir(*copyPath)); !os.IsNotExist(err) {
		t.Errorf("temp dir not removed: %v", err)
	}
}

func TestAppsResetUninstallFailureKeepsTheCopy(t *testing.T) {
	a, _, copyPath := resetApps("uninstall")
	err := a.Reset(t.Context(), "dev.pinsay.fahis.demo")
	if err == nil {
		t.Fatal("want an error")
	}
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(*copyPath)) })
	if !strings.Contains(err.Error(), *copyPath) || !strings.Contains(err.Error(), "--target <ios-target>") {
		t.Errorf("error lacks the copy path or --target: %v", err)
	}
	if _, serr := os.Stat(*copyPath); serr != nil {
		t.Errorf("the copy was not kept: %v", serr)
	}
}

func TestReinstallHintQuotes(t *testing.T) {
	if got := reinstallHint("/tmp/a b/It's.app"); !strings.Contains(got, `'/tmp/a b/It'\''s.app'`) {
		t.Errorf("hint = %s", got)
	}
}

func TestAppsResetNotInstalled(t *testing.T) {
	a, r, _ := resetApps("get_app_container")
	err := a.Reset(t.Context(), "dev.pinsay.fahis.demo")
	if errcode.CodeOf(err) != errcode.PreconditionFailed {
		t.Fatalf("err = %v", err)
	}
	for _, c := range r.got() {
		if len(c.Args) > 1 && c.Args[1] == "uninstall" {
			t.Fatal("uninstall ran")
		}
	}
}

func TestAppsResetReadFailureIsDriverError(t *testing.T) {
	a, _, _ := resetApps("shutting_down")
	err := a.Reset(t.Context(), "dev.pinsay.fahis.demo")
	if errcode.CodeOf(err) != errcode.DriverError || !strings.Contains(err.Error(), "cannot read the installed app") {
		t.Fatalf("err = %v", err)
	}
}

func TestAppsResetInstallFailure(t *testing.T) {
	a, _, copyPath := resetApps("install")
	err := a.Reset(t.Context(), "dev.pinsay.fahis.demo")
	if errcode.CodeOf(err) != errcode.DriverError || !strings.Contains(err.Error(), "no longer installed") {
		t.Fatalf("err = %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(*copyPath)) })
	if !strings.Contains(err.Error(), *copyPath) {
		t.Errorf("error does not name the kept copy %s: %v", *copyPath, err)
	}
	if !strings.Contains(err.Error(), "--target <ios-target>") || !strings.Contains(err.Error(), "'"+*copyPath+"'") {
		t.Errorf("error lacks --target or the quoted path: %v", err)
	}
	if _, serr := os.Stat(*copyPath); serr != nil {
		t.Errorf("the copy was not kept: %v", serr)
	}
}

func TestCapabilityAppResetPerPlatform(t *testing.T) {
	apps, _ := newApps("x.y")
	d, _, _ := newTestDriver(t, driver.IOS, apps)
	caps, _ := d.Capabilities(t.Context())
	if caps.Get(driver.CapAppReset).Status != driver.StatusSupported {
		t.Error("iOS simulator app_reset must be supported")
	}
	tv, _, _ := newTestDriver(t, driver.TVOS, apps)
	caps, _ = tv.Capabilities(t.Context())
	if caps.Get(driver.CapAppReset).Status != driver.StatusUnsupported {
		t.Error("tvOS app_reset must stay unsupported")
	}
}

func TestLaunchClearStateResetsBeforeLaunch(t *testing.T) {
	apps, r, _ := resetApps("")
	d, _, _ := newTestDriver(t, driver.IOS, apps)
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindLaunch, ClearState: true}); err != nil {
		t.Fatal(err)
	}
	var verbs []string
	for _, x := range r.got() {
		if x.Name == "ditto" {
			verbs = append(verbs, "ditto")
		} else {
			verbs = append(verbs, x.Args[1])
		}
	}
	if got := strings.Join(verbs, ","); got != "get_app_container,ditto,terminate,uninstall,install,launch" {
		t.Fatalf("calls = %s", got)
	}
	r.mu.Lock()
	r.calls = nil
	r.mu.Unlock()
	if _, err := d.Execute(t.Context(), driver.ResolvedAction{Kind: driver.KindClearState}); err != nil {
		t.Fatal(err)
	}
	if got := r.got(); got[len(got)-1].Args[1] != "install" {
		t.Errorf("clear_state calls = %+v", got)
	}
}

// ctxRunner records, per simctl verb, whether the context it got had already ended.
type ctxRunner struct {
	*scriptRunner
	onVerb func(verb string)
	ended  map[string]bool
}

func (r *ctxRunner) Run(ctx context.Context, name string, args []string, in io.Reader) ([]byte, []byte, error) {
	if name == "xcrun" && len(args) > 1 && args[1] != "list" {
		r.ended[args[1]] = ctx.Err() != nil
		if r.onVerb != nil {
			r.onVerb(args[1])
		}
	}
	return r.scriptRunner.Run(ctx, name, args, in)
}

// T37: a step deadline that ends during the uninstall must not stop the reinstall: on CI that left the app
// uninstalled, and every later run failed "not installed on the simulator".
func TestAppsResetFinishesWhenTheStepContextEnds(t *testing.T) {
	a, sr, copyPath := resetApps("")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := &ctxRunner{scriptRunner: sr, ended: map[string]bool{}}
	r.onVerb = func(verb string) {
		if verb == "uninstall" {
			cancel() // the step's deadline passes while simctl uninstalls
		}
	}
	a.Sim, a.Run = Simctl{Run: r}, r
	if err := a.Reset(ctx, "dev.pinsay.fahis.demo"); err != nil {
		t.Fatalf("reset with the step context ended during the uninstall: %v", err)
	}
	if r.ended["uninstall"] || r.ended["install"] {
		t.Fatalf("uninstall/install ran on an ended context: %v", r.ended)
	}
	var installed bool
	for _, c := range sr.got() {
		if c.Name == "xcrun" && len(c.Args) > 1 && c.Args[1] == "install" {
			installed = true
		}
	}
	if !installed {
		t.Fatal("the app was not installed again")
	}
	if _, err := os.Stat(*copyPath); !os.IsNotExist(err) {
		t.Fatalf("the copy was not removed after a successful reset: %v", err)
	}
}

// T38: a step that ends while the app is being terminated stops the reset before the uninstall; the app is unchanged.
func TestAppsResetStopsWhenTheStepEndsBeforeTheUninstall(t *testing.T) {
	a, sr, copyPath := resetApps("")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := &ctxRunner{scriptRunner: sr, ended: map[string]bool{}}
	r.onVerb = func(verb string) {
		if verb == "terminate" {
			cancel() // the step's deadline passes while simctl terminates
		}
	}
	a.Sim, a.Run = Simctl{Run: r}, r
	err := a.Reset(ctx, "dev.pinsay.fahis.demo")
	if errcode.CodeOf(err) != errcode.ActionTimeout || !strings.Contains(err.Error(), "still installed with its data") {
		t.Fatalf("err = %v, want ACTION_TIMEOUT saying the app is still installed", err)
	}
	for _, c := range sr.got() {
		if c.Name == "xcrun" && len(c.Args) > 1 && (c.Args[1] == "uninstall" || c.Args[1] == "install") {
			t.Fatalf("%s ran after the step ended before the uninstall", c.Args[1])
		}
	}
	if _, serr := os.Stat(filepath.Dir(*copyPath)); !os.IsNotExist(serr) {
		t.Errorf("temp dir not removed: %v", serr)
	}
}

// T38: a failed terminate is returned and the app is not uninstalled.
func TestAppsResetTerminateFailure(t *testing.T) {
	a, r, copyPath := resetApps("terminate")
	err := a.Reset(t.Context(), "dev.pinsay.fahis.demo")
	if errcode.CodeOf(err) != errcode.DriverError || !strings.Contains(err.Error(), "terminate") || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v, want DRIVER_ERROR naming terminate", err)
	}
	if strings.Count(err.Error(), "boom") != 1 {
		t.Errorf("the terminate message is repeated: %v", err)
	}
	for _, c := range r.got() {
		if c.Name == "xcrun" && len(c.Args) > 1 && c.Args[1] == "uninstall" {
			t.Fatal("uninstall ran after a failed terminate")
		}
	}
	if _, serr := os.Stat(filepath.Dir(*copyPath)); !os.IsNotExist(serr) {
		t.Errorf("temp dir not removed: %v", serr)
	}
}
