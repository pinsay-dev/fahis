package apple

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func simctlData(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "apple", "simctl", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

type call struct {
	Name string
	Args []string
}

func (c call) String() string { return c.Name + " " + strings.Join(c.Args, " ") }

// fakeSimctl is a stateful stand-in for xcrun simctl, open and the other host programs the lifecycle uses.
type fakeSimctl struct {
	t        *testing.T
	mu       sync.Mutex
	calls    []call
	devices  map[string][]map[string]any // runtime id -> devices (decoded devices.json)
	runtime  []byte
	types    []byte
	bootErr  string // stderr (with a failing exit) for "simctl boot"
	termErr  string
	fail     map[string]string // "simctl <verb>" -> stderr; the call fails
	nextUDID string
}

func newFakeSimctl(t *testing.T) *fakeSimctl {
	f := &fakeSimctl{t: t, runtime: simctlData(t, "runtimes.json"), types: simctlData(t, "devicetypes.json"), fail: map[string]string{}}
	var doc struct {
		Devices map[string][]map[string]any `json:"devices"`
	}
	if err := json.Unmarshal(simctlData(t, "devices.json"), &doc); err != nil {
		t.Fatal(err)
	}
	f.devices = doc.Devices
	f.nextUDID = "AAAAAAAA-1111-2222-3333-444444444444"
	return f
}

func (f *fakeSimctl) recorded() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		out = append(out, c.String())
	}
	return out
}

func (f *fakeSimctl) setState(udid, state string) {
	for _, list := range f.devices {
		for _, d := range list {
			if d["udid"] == udid {
				d["state"] = state
			}
		}
	}
}

func (f *fakeSimctl) Run(ctx context.Context, name string, args []string, stdin io.Reader) ([]byte, []byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call{name, append([]string(nil), args...)})
	if name == "open" {
		return nil, nil, nil
	}
	if name != "xcrun" || len(args) < 2 || args[0] != "simctl" {
		f.t.Fatalf("unexpected program %s %v", name, args)
	}
	verb := args[1]
	if msg, ok := f.fail["simctl "+verb]; ok {
		return nil, []byte(msg), errors.New("exit status 1")
	}
	switch verb {
	case "list":
		switch args[3] {
		case "devices":
			b, _ := json.Marshal(map[string]any{"devices": f.devices})
			return b, nil, nil
		case "runtimes":
			return f.runtime, nil, nil
		case "devicetypes":
			return f.types, nil, nil
		}
	case "create":
		rt := args[4]
		f.devices[rt] = append(f.devices[rt], map[string]any{"udid": f.nextUDID, "name": args[2], "state": "Shutdown", "isAvailable": true})
		return []byte(f.nextUDID + "\n"), nil, nil
	case "boot":
		if f.bootErr != "" {
			return nil, []byte(f.bootErr), errors.New("exit status 149")
		}
		f.setState(args[2], "Booted")
		return nil, nil, nil
	case "bootstatus", "shutdown", "delete", "install", "launch", "terminate":
		if verb == "shutdown" {
			f.setState(args[2], "Shutdown")
		}
		if verb == "terminate" && f.termErr != "" {
			return nil, []byte(f.termErr), errors.New("exit status 3")
		}
		return nil, nil, nil
	}
	f.t.Fatalf("unexpected simctl call %v", args)
	return nil, nil, nil
}

const (
	ownedUDID = "AAAAAAAA-1111-2222-3333-444444444444"
	otherUDID = "B5BA5142-8940-4A41-9100-FB90BD1C3102"
)

func (f *fakeSimctl) addOwned(state string) {
	rt := "com.apple.CoreSimulator.SimRuntime.iOS-27-2"
	f.devices[rt] = append(f.devices[rt], map[string]any{"udid": ownedUDID, "name": "fahis-ios-27-2", "state": state, "isAvailable": true})
}

func TestDevicesRuntimesDeviceTypes(t *testing.T) {
	f := newFakeSimctl(t)
	s := Simctl{Run: f}
	devs, err := s.Devices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(devs) != 16 {
		t.Fatalf("devices = %d, want 16", len(devs))
	}
	avail := 0
	for _, d := range devs {
		if (d.Platform != driver.IOS && d.Platform != driver.TVOS) || !strings.HasPrefix(d.RuntimeID, "com.apple.CoreSimulator.SimRuntime.") {
			t.Fatalf("bad device %+v", d)
		}
		if d.Available {
			avail++
		}
	}
	if avail != 15 {
		t.Fatalf("available = %d, want 15", avail)
	}
	rts, err := s.Runtimes(context.Background())
	if err != nil || len(rts) != 3 {
		t.Fatalf("runtimes = %v, %v", rts, err)
	}
	if rts[1].Identifier != "com.apple.CoreSimulator.SimRuntime.iOS-27-2" || rts[1].BuildVersion != "24B8117" || rts[1].Version != "27.2" || !rts[1].Available {
		t.Fatalf("runtime %+v", rts[1])
	}
	if rts[2].Platform != driver.TVOS || rts[2].BuildVersion != "24K150" {
		t.Fatalf("tvOS runtime %+v", rts[2])
	}
	types, err := s.DeviceTypes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ty := range types {
		found = found || ty == "com.apple.CoreSimulator.SimDeviceType.iPhone-17"
	}
	if !found {
		t.Fatal("iPhone-17 missing")
	}
}

func TestTvOSSkippedUnknownPlatformsDropped(t *testing.T) {
	f := newFakeSimctl(t)
	f.devices["com.apple.CoreSimulator.SimRuntime.watchOS-11-0"] = []map[string]any{{"udid": "CCCCCCCC-1111-2222-3333-444444444444", "name": "Watch", "state": "Shutdown", "isAvailable": true}}
	f.devices["com.apple.CoreSimulator.SimRuntime.tvOS-27-0"] = []map[string]any{{"udid": "DDDDDDDD-1111-2222-3333-444444444444", "name": "TV", "state": "Shutdown", "isAvailable": true}}
	devs, err := Simctl{Run: f}.Devices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	tv := 0
	for _, d := range devs {
		if strings.Contains(d.Name, "Watch") {
			t.Fatal("watchOS device listed")
		}
		if d.Platform == driver.TVOS {
			tv++
		}
	}
	if tv != 3 { // two Apple TV simulators from the recorded data plus the one added here
		t.Fatalf("tvOS devices = %d", tv)
	}
}

func TestNotOwnedNeverMutated(t *testing.T) {
	f := newFakeSimctl(t)
	s := Simctl{Run: f}
	ctx := context.Background()
	for name, fn := range map[string]func() error{
		"shutdown":  func() error { return s.Shutdown(ctx, otherUDID) },
		"delete":    func() error { return s.Delete(ctx, otherUDID) },
		"boot":      func() error { return s.Boot(ctx, otherUDID) },
		"install":   func() error { return s.Install(ctx, otherUDID, "/tmp/a.app") },
		"launch":    func() error { return s.Launch(ctx, otherUDID, "dev.x.y") },
		"terminate": func() error { return s.Terminate(ctx, otherUDID, "dev.x.y") },
	} {
		wantCode(t, fn(), errcode.PolicyDenied)
		_ = name
	}
	m := &Manager{Sim: s}
	wantCode(t, m.Stop(ctx, otherUDID), errcode.PolicyDenied)
	for _, c := range f.recorded() {
		if !strings.HasPrefix(c, "xcrun simctl list -j devices") {
			t.Fatalf("a mutating command ran: %s", c)
		}
	}
}

func TestInvalidInputsRunNothing(t *testing.T) {
	f := newFakeSimctl(t)
	s := Simctl{Run: f}
	ctx := context.Background()
	wantCode(t, s.Shutdown(ctx, "all"), errcode.InvalidInput)
	wantCode(t, s.Delete(ctx, "unavailable"), errcode.InvalidInput)
	wantCode(t, s.Install(ctx, "booted", "/tmp/a.app"), errcode.InvalidInput)
	wantCode(t, s.Launch(ctx, ownedUDID, "bad id"), errcode.InvalidInput)
	wantCode(t, s.Terminate(ctx, "bad", "a.b"), errcode.InvalidInput)
	wantCode(t, s.Install(ctx, ownedUDID, "-x"), errcode.InvalidInput)
	_, err := s.Create(ctx, "Other", "com.apple.CoreSimulator.SimDeviceType.iPhone-17", "com.apple.CoreSimulator.SimRuntime.iOS-27-2")
	wantCode(t, err, errcode.InvalidInput)
	_, err = s.Create(ctx, "fahis-"+strings.Repeat("a", 41), "com.apple.CoreSimulator.SimDeviceType.iPhone-17", "com.apple.CoreSimulator.SimRuntime.iOS-27-2")
	wantCode(t, err, errcode.InvalidInput)
	_, err = s.Create(ctx, "fahis-a", "iPhone; rm", "com.apple.CoreSimulator.SimRuntime.iOS-27-2")
	wantCode(t, err, errcode.InvalidInput)
	if got := f.recorded(); len(got) != 0 {
		t.Fatalf("commands ran: %v", got)
	}
}

func TestCreateArgs(t *testing.T) {
	f := newFakeSimctl(t)
	udid, err := Simctl{Run: f}.Create(context.Background(), "fahis-ios-27-2",
		"com.apple.CoreSimulator.SimDeviceType.iPhone-17", "com.apple.CoreSimulator.SimRuntime.iOS-27-2")
	if err != nil || udid != ownedUDID {
		t.Fatalf("Create = %q, %v", udid, err)
	}
	want := "xcrun simctl create fahis-ios-27-2 com.apple.CoreSimulator.SimDeviceType.iPhone-17 com.apple.CoreSimulator.SimRuntime.iOS-27-2"
	if got := f.recorded(); len(got) != 1 || got[0] != want {
		t.Fatalf("calls = %v", got)
	}
}

func TestBootAlreadyBootedThenBootstatus(t *testing.T) {
	f := newFakeSimctl(t)
	f.addOwned("Booted")
	f.bootErr = "An error was encountered processing the command (domain=com.apple.CoreSimulator.SimError, code=405):\nUnable to boot device in current state: Booted"
	if err := (Simctl{Run: f}).Boot(context.Background(), ownedUDID); err != nil {
		t.Fatal(err)
	}
	got := f.recorded()
	n := len(got)
	if got[n-2] != "xcrun simctl boot "+ownedUDID || got[n-1] != "xcrun simctl bootstatus "+ownedUDID+" -b" {
		t.Fatalf("calls = %v", got)
	}
	f.bootErr = "Unable to boot device because it cannot be located on disk."
	err := (Simctl{Run: f}).Boot(context.Background(), ownedUDID)
	wantCode(t, err, errcode.DriverError)
	if !strings.Contains(err.Error(), "cannot be located on disk") {
		t.Fatalf("error lacks stderr: %v", err)
	}
}

func TestTerminateNothingToTerminate(t *testing.T) {
	f := newFakeSimctl(t)
	f.addOwned("Booted")
	f.termErr = "An error was encountered processing the command (domain=NSPOSIXErrorDomain, code=3):\nfound nothing to terminate"
	if err := (Simctl{Run: f}).Terminate(context.Background(), ownedUDID, "com.apple.Preferences"); err != nil {
		t.Fatal(err)
	}
	f.termErr = "something else"
	wantCode(t, (Simctl{Run: f}).Terminate(context.Background(), ownedUDID, "com.apple.Preferences"), errcode.DriverError)
}

func TestInstallLaunchArgs(t *testing.T) {
	f := newFakeSimctl(t)
	f.addOwned("Booted")
	s := Simctl{Run: f}
	if err := s.Install(context.Background(), ownedUDID, "/tmp/Demo.app"); err != nil {
		t.Fatal(err)
	}
	if err := s.Launch(context.Background(), ownedUDID, "dev.fahis.demo"); err != nil {
		t.Fatal(err)
	}
	var calls []string
	for _, c := range f.recorded() {
		if !strings.HasPrefix(c, "xcrun simctl list") {
			calls = append(calls, c)
		}
	}
	got := strings.Join(calls, "|")
	want := "xcrun simctl install " + ownedUDID + " /tmp/Demo.app|xcrun simctl launch " + ownedUDID + " dev.fahis.demo"
	if got != want {
		t.Fatalf("calls = %s", got)
	}
}

func TestDiscoverOnlyAvailable(t *testing.T) {
	f := newFakeSimctl(t)
	devs, err := (&Manager{Sim: Simctl{Run: f}}).Discover(context.Background())
	if err != nil || len(devs) != 15 {
		t.Fatalf("Discover = %d, %v", len(devs), err)
	}
	for _, d := range devs {
		if !d.Virtual || (d.Platform != driver.IOS && d.Platform != driver.TVOS) || d.ID == "" || d.Name == "" {
			t.Fatalf("device %+v", d)
		}
	}
	if got := f.recorded(); len(got) != 1 {
		t.Fatalf("Discover ran %v", got)
	}
}

func TestStartCreatesPicksQualifiedRuntimeAndFirstPhone(t *testing.T) {
	f := newFakeSimctl(t)
	m := &Manager{Sim: Simctl{Run: f}}
	dev, err := m.Start(context.Background(), driver.StartOptions{Name: "fahis-ios-27-2", Platform: driver.IOS})
	if err != nil {
		t.Fatal(err)
	}
	if dev.ID != ownedUDID || dev.State != "Booted" || dev.Name != "fahis-ios-27-2" || !dev.Virtual || dev.Platform != driver.IOS {
		t.Fatalf("device %+v", dev)
	}
	got := strings.Join(f.recorded(), "\n")
	create := "xcrun simctl create fahis-ios-27-2 com.apple.CoreSimulator.SimDeviceType.iPhone-18-Pro com.apple.CoreSimulator.SimRuntime.iOS-27-2"
	if !strings.Contains(got, create+"\n") {
		t.Fatalf("create call missing:\n%s", got)
	}
	if strings.Contains(got, "open ") {
		t.Fatal("headless start opened Simulator")
	}
	// A second Start reuses it: no second create.
	if _, err := m.Start(context.Background(), driver.StartOptions{Name: "fahis-ios-27-2", Platform: driver.IOS}); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(strings.Join(f.recorded(), "\n"), "simctl create"); n != 1 {
		t.Fatalf("create ran %d times", n)
	}
}

func TestStartTVOSPicksAppleTVType(t *testing.T) {
	f := newFakeSimctl(t)
	if _, err := (&Manager{Sim: Simctl{Run: f}}).Start(context.Background(), driver.StartOptions{Name: "fahis-tv", Platform: driver.TVOS}); err != nil {
		t.Fatal(err)
	}
	want := "xcrun simctl create fahis-tv com.apple.CoreSimulator.SimDeviceType.Apple-TV-4K-4th-generation-4K com.apple.CoreSimulator.SimRuntime.tvOS-27-2"
	found := false
	for _, c := range f.recorded() {
		found = found || c == want
	}
	if !found {
		t.Fatalf("calls = %v", f.recorded())
	}
}

func TestStartHeadedOpensSimulator(t *testing.T) {
	f := newFakeSimctl(t)
	f.addOwned("Shutdown")
	if _, err := (&Manager{Sim: Simctl{Run: f}}).Start(context.Background(), driver.StartOptions{Name: "fahis-ios-27-2", Platform: driver.IOS, Headed: true}); err != nil {
		t.Fatal(err)
	}
	got := f.recorded()
	if want := "open -a Simulator --args -CurrentDeviceUDID " + ownedUDID; got[len(got)-2] != want {
		t.Fatalf("calls = %v", got)
	}
}

func TestStartRefusals(t *testing.T) {
	f := newFakeSimctl(t)
	m := &Manager{Sim: Simctl{Run: f}}
	_, err := m.Start(context.Background(), driver.StartOptions{Name: "iPhone 17e", Platform: driver.IOS})
	wantCode(t, err, errcode.PolicyDenied)
	_, err = m.Start(context.Background(), driver.StartOptions{Name: "fahis-x", Platform: driver.Android})
	wantCode(t, err, errcode.InvalidInput)
	f.runtime = []byte(`{"runtimes":[]}`)
	_, err = m.Start(context.Background(), driver.StartOptions{Name: "fahis-x", Platform: driver.IOS})
	wantCode(t, err, errcode.PreconditionFailed) // no runtime installed
	for _, c := range f.recorded() {
		if strings.Contains(c, "simctl boot") || strings.Contains(c, "simctl create") {
			t.Fatalf("mutation ran: %s", c)
		}
	}
}

func TestStartTimeoutUsesNow(t *testing.T) {
	f := newFakeSimctl(t)
	f.addOwned("Shutdown")
	past := time.Now().Add(-time.Hour)
	m := &Manager{Sim: Simctl{Run: &deadlineRunner{f}}, Now: func() time.Time { return past }}
	_, err := m.Start(context.Background(), driver.StartOptions{Name: "fahis-ios-27-2", Platform: driver.IOS, Timeout: time.Second})
	wantCode(t, err, errcode.ActionTimeout)
}

// deadlineRunner fails like exec does when the context is done.
type deadlineRunner struct{ f *fakeSimctl }

func (d *deadlineRunner) Run(ctx context.Context, name string, args []string, in io.Reader) ([]byte, []byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", name, err)
	}
	return d.f.Run(ctx, name, args, in)
}

func TestAcquire(t *testing.T) {
	f := newFakeSimctl(t)
	m := &Manager{Sim: Simctl{Run: f}}
	ctx := context.Background()
	_, err := m.Acquire(ctx, driver.Target{Platform: driver.IOS, Device: otherUDID}) // booted, but not a Fahis simulator
	wantCode(t, err, errcode.PolicyDenied)
	l, err := m.Acquire(ctx, driver.Target{Platform: driver.IOS, Device: "Other 2"})
	wantCode(t, err, errcode.PolicyDenied) // not a Fahis simulator: never leased
	_ = l
	_, err = m.Acquire(ctx, driver.Target{Platform: driver.TVOS, Device: otherUDID})
	wantCode(t, err, errcode.PreconditionFailed)
	_, err = m.Acquire(ctx, driver.Target{Platform: driver.IOS})
	wantCode(t, err, errcode.InvalidInput)
	_, err = m.Acquire(ctx, driver.Target{Platform: driver.Android, Device: "x"})
	wantCode(t, err, errcode.InvalidInput)
}

func TestAcquireByNameAndAmbiguity(t *testing.T) {
	f := newFakeSimctl(t)
	f.addOwned("Booted")
	m := &Manager{Sim: Simctl{Run: f}}
	l, err := m.Acquire(context.Background(), driver.Target{Platform: driver.IOS, Device: "fahis-ios-27-2"})
	if err != nil || l.Device.ID != ownedUDID {
		t.Fatalf("Acquire = %+v, %v", l, err)
	}
	f.addOwned("Booted") // same UDID again is still two entries named alike
	_, err = m.Acquire(context.Background(), driver.Target{Platform: driver.IOS, Device: "fahis-ios-27-2"})
	wantCode(t, err, errcode.InvalidInput)
}

func TestNewestRuntimeOrdering(t *testing.T) {
	rts := []SimRuntime{
		{Identifier: "a.iOS-26-4", Version: "26.4", Platform: driver.IOS, Available: true},
		{Identifier: "a.iOS-27-10", Version: "27.10", Platform: driver.IOS, Available: true},
		{Identifier: "a.iOS-27-9", Version: "27.9", Platform: driver.IOS, Available: true},
		{Identifier: "a.iOS-28-0", Version: "28.0", Platform: driver.IOS, Available: false},
	}
	r, ok := newestRuntime(rts, driver.IOS)
	if !ok || r.Identifier != "a.iOS-27-10" {
		t.Fatalf("newest = %+v", r)
	}
	if _, ok := newestRuntime(rts, driver.TVOS); ok {
		t.Fatal("tvOS runtime invented")
	}
}
