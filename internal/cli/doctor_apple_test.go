package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/cobra"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/doctor"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/driver/apple"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/i18n"
)

const (
	docUDID1 = "AAAAAAAA-1111-2222-3333-444444444444"
	docUDID2 = "BBBBBBBB-1111-2222-3333-444444444444"
	docRT    = "com.apple.CoreSimulator.SimRuntime.iOS-27-2"
)

type docSim struct{ name, udid, state string }

type docRunner struct {
	mu    sync.Mutex
	sims  []docSim
	calls []string
}

func (r *docRunner) Run(_ context.Context, name string, args []string, _ io.Reader) ([]byte, []byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	if name == "xcrun" && len(args) >= 4 && args[0] == "simctl" && args[1] == "list" && args[3] == "devices" {
		var list []map[string]any
		for _, s := range r.sims {
			list = append(list, map[string]any{"udid": s.udid, "name": s.name, "state": s.state, "isAvailable": true})
		}
		b, _ := json.Marshal(map[string]any{"devices": map[string][]map[string]any{docRT: list}})
		return b, nil, nil
	}
	if name == "xcodebuild" {
		return nil, nil, nil
	}
	return nil, []byte("unexpected command"), io.ErrUnexpectedEOF
}

func (r *docRunner) xcodebuilds() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, c := range r.calls {
		if strings.HasPrefix(c, "xcodebuild ") {
			out = append(out, c)
		}
	}
	return out
}

func docApp(t *testing.T, goos string, run *docRunner, targets map[string]config.Target) (*app, *bytes.Buffer, string) {
	t.Helper()
	home := t.TempDir()
	var out bytes.Buffer
	a := &app{
		stdout: &out, stderr: &out, lang: i18n.EN,
		deps:   deps{goos: goos, appleRunner: run},
		loaded: config.Loaded{Home: home, Config: config.Config{Targets: targets}},
	}
	return a, &out, home
}

// docSource pre-creates the verified WDA source (so nothing is downloaded) and, when built, the xctestrun file.
func docSource(t *testing.T, home string, built bool) {
	t.Helper()
	dir := filepath.Join(home, "cache", "wda", apple.WDASource.Version)
	if err := os.MkdirAll(filepath.Join(dir, "package", "WebDriverAgent.xcodeproj"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".verified"), []byte(apple.WDASource.SHA256+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if built {
		p := filepath.Join(dir, "dd-ios", "Build", "Products")
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "WebDriverAgentRunner_iphonesimulator27.2-arm64.xctestrun"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func wantCode(t *testing.T, err error, code errcode.Code) {
	t.Helper()
	if err == nil || errcode.CodeOf(err) != code {
		t.Fatalf("err = %v, want code %s", err, code)
	}
}

func TestPrepareAppleDestinationByFlag(t *testing.T) {
	run := &docRunner{sims: []docSim{{"fahis-a", docUDID1, "Shutdown"}, {"fahis-b", docUDID2, "Booted"}}}
	a, out, home := docApp(t, "darwin", run, nil)
	docSource(t, home, false)
	if err := a.prepareApple(context.Background(), out, "fahis-a", false); err != nil {
		t.Fatal(err)
	}
	bs := run.xcodebuilds()
	if len(bs) != 1 || !strings.Contains(bs[0], "build-for-testing") || !strings.Contains(bs[0], "-destination id="+docUDID1) {
		t.Fatalf("xcodebuild calls = %v", bs)
	}
	for _, w := range []string{"WebDriverAgent " + apple.WDASource.Version + " source: ", "Building WebDriverAgent for fahis-a (" + docUDID1 + ")", "WebDriverAgent is ready for iOS simulators ("} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("output lacks %q: %s", w, out.String())
		}
	}
}

func TestPrepareAppleDestinationByConfig(t *testing.T) {
	run := &docRunner{sims: []docSim{{"fahis-a", docUDID1, "Booted"}, {"fahis-b", docUDID2, "Booted"}}}
	a, out, home := docApp(t, "darwin", run, map[string]config.Target{
		"ios": {Platform: "ios", Device: "fahis-b", App: "x"},
		"and": {Platform: "android", Device: "emulator-5554", App: "x"},
	})
	docSource(t, home, false)
	if err := a.prepareApple(context.Background(), out, "", false); err != nil {
		t.Fatal(err)
	}
	if bs := run.xcodebuilds(); len(bs) != 1 || !strings.Contains(bs[0], "id="+docUDID2) {
		t.Fatalf("xcodebuild calls = %v", bs)
	}
}

func TestPrepareAppleDestinationOnlyBootedFahisSim(t *testing.T) {
	run := &docRunner{sims: []docSim{{"fahis-a", docUDID1, "Shutdown"}, {"fahis-b", docUDID2, "Booted"}, {"iPhone 17e", "CCCCCCCC-1111-2222-3333-444444444444", "Booted"}}}
	a, out, home := docApp(t, "darwin", run, nil)
	docSource(t, home, false)
	if err := a.prepareApple(context.Background(), out, "", false); err != nil {
		t.Fatal(err)
	}
	if bs := run.xcodebuilds(); len(bs) != 1 || !strings.Contains(bs[0], "id="+docUDID2) {
		t.Fatalf("xcodebuild calls = %v", bs)
	}
}

func TestPrepareAppleDestinationNoneOrSeveral(t *testing.T) {
	run := &docRunner{sims: []docSim{{"fahis-a", docUDID1, "Shutdown"}, {"iPhone 17e", docUDID2, "Booted"}}}
	a, out, home := docApp(t, "darwin", run, nil)
	docSource(t, home, false)
	err := a.prepareApple(context.Background(), out, "", false)
	wantCode(t, err, errcode.InvalidInput)
	if !strings.Contains(err.Error(), "pass --device with a fahis-* iOS simulator") {
		t.Errorf("message = %v", err)
	}

	run = &docRunner{sims: []docSim{{"fahis-b", docUDID1, "Booted"}, {"fahis-a", docUDID2, "Booted"}}}
	a, out, home = docApp(t, "darwin", run, nil)
	docSource(t, home, false)
	err = a.prepareApple(context.Background(), out, "", false)
	wantCode(t, err, errcode.InvalidInput)
	if !strings.Contains(err.Error(), "fahis-a, fahis-b") {
		t.Errorf("message lacks the candidates: %v", err)
	}
	if len(run.xcodebuilds()) != 0 {
		t.Errorf("xcodebuild ran: %v", run.xcodebuilds())
	}
}

func TestPrepareAppleAlreadyBuilt(t *testing.T) {
	run := &docRunner{sims: []docSim{{"fahis-a", docUDID1, "Booted"}}}
	a, out, home := docApp(t, "darwin", run, nil)
	docSource(t, home, true)
	if err := a.prepareApple(context.Background(), out, "fahis-a", false); err != nil {
		t.Fatal(err)
	}
	if len(run.xcodebuilds()) != 0 {
		t.Errorf("xcodebuild ran: %v", run.xcodebuilds())
	}
	if !strings.Contains(out.String(), "WebDriverAgent is ready for iOS simulators (") || strings.Contains(out.String(), "Building") {
		t.Errorf("output = %s", out.String())
	}
}

func TestPrepareAppleNotDarwin(t *testing.T) {
	run := &docRunner{}
	a, out, _ := docApp(t, "linux", run, nil)
	wantCode(t, a.prepareApple(context.Background(), out, "fahis-a", false), errcode.UnsupportedCapability)
	if len(run.calls) != 0 {
		t.Errorf("calls = %v", run.calls)
	}
}

func TestPrepareAppleOfflineWithoutSource(t *testing.T) {
	run := &docRunner{sims: []docSim{{"fahis-a", docUDID1, "Booted"}}}
	a, out, _ := docApp(t, "darwin", run, nil)
	err := a.prepareApple(context.Background(), out, "fahis-a", true)
	wantCode(t, err, errcode.PrerequisiteMissing)
	if !strings.Contains(err.Error(), "run without --offline") {
		t.Errorf("message = %v", err)
	}
}

func TestDoctorFixTVOSNothingAutomatic(t *testing.T) {
	run := &docRunner{}
	a, out, _ := docApp(t, "darwin", run, nil)
	if err := a.runDoctorFix(&cobra.Command{}, []driver.Platform{driver.TVOS}, doctor.InstallOptions{}, nil, ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "nothing automatic for tvos") || len(run.calls) != 0 {
		t.Errorf("output = %q calls = %v", out.String(), run.calls)
	}
}

func TestDoctorFixAppleMessagesExistInBothLanguages(t *testing.T) {
	for _, l := range []i18n.Lang{i18n.AR, i18n.EN} {
		for _, k := range []string{"doctor.fix.apple.source", "doctor.fix.apple.build", "doctor.fix.apple.ready"} {
			if got := i18n.T(l, k, "a", "b"); got == "" || got == k {
				t.Errorf("%s/%s missing", l, k)
			}
		}
	}
}

func TestAppleRunDefaultsToExecRunner(t *testing.T) {
	a := &app{}
	if _, ok := a.appleRun().(apple.ExecRunner); !ok {
		t.Fatalf("appleRun() = %T, want apple.ExecRunner", a.appleRun())
	}
	r := &docRunner{}
	a.deps.appleRunner = r
	if a.appleRun() != apple.Runner(r) {
		t.Fatal("injected appleRunner is not used")
	}
}
