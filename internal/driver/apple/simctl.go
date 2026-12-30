package apple

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// OwnedPrefix marks the simulators Fahis may create, boot, shut down, delete, install on, launch on, terminate on and drive. Every other simulator belongs
// to the user and is only listed.
const OwnedPrefix = "fahis-"

const (
	runtimePrefixIOS  = "com.apple.CoreSimulator.SimRuntime.iOS-"
	runtimePrefixTVOS = "com.apple.CoreSimulator.SimRuntime.tvOS-"
	typePrefix        = "com.apple.CoreSimulator.SimDeviceType."

	defaultStartTimeout = 120 * time.Second
)

var (
	udidRE       = regexp.MustCompile(`^[0-9A-F]{8}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{12}$`)
	bundleIDRE   = regexp.MustCompile(`^[A-Za-z0-9.-]{1,255}$`)
	ownedNameRE  = regexp.MustCompile(`^fahis-[a-z0-9-]{1,40}$`)
	deviceTypeRE = regexp.MustCompile(`^com\.apple\.CoreSimulator\.SimDeviceType\.[A-Za-z0-9._-]{1,200}$`)
	runtimeIDRE  = regexp.MustCompile(`^com\.apple\.CoreSimulator\.SimRuntime\.[A-Za-z0-9._-]{1,200}$`)
)

// Simctl runs "xcrun simctl" through Run (ExecRunner when nil).
type Simctl struct {
	Run Runner
	// onLaunchStarted, when set, is called once the `simctl launch` process itself has started (Apps.LaunchSent).
	onLaunchStarted func()
}

// SimDevice is one simulator from simctl list.
type SimDevice struct {
	UDID, Name, State, RuntimeID string
	Platform                     driver.Platform
	Available                    bool
}

// SimRuntime is one simulator runtime from simctl list.
type SimRuntime struct {
	Identifier, Version, BuildVersion, Name string
	Platform                                driver.Platform
	Available                               bool
}

func (s Simctl) runner() Runner {
	if s.Run == nil {
		return ExecRunner{}
	}
	return s.Run
}

func (s Simctl) simctl(ctx context.Context, args ...string) ([]byte, []byte, error) {
	return s.runner().Run(ctx, "xcrun", append([]string{"simctl"}, args...), nil)
}

// failure turns a simctl error into a driver error carrying the first line of stderr.
func failure(what string, stderr []byte, err error) error {
	if e, ok := errcode.As(err); ok {
		return e
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errcode.Wrap(errcode.ActionTimeout, what+" timed out", err)
	}
	if errors.Is(err, context.Canceled) {
		return errcode.Wrap(errcode.ActionTimeout, what+" was cancelled", err)
	}
	msg := what + " failed"
	if line := firstLine(string(stderr)); line != "" {
		msg += ": " + clip(line, 300)
	}
	return errcode.Wrap(errcode.DriverError, msg, err)
}

func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}

func platformOf(runtimeID string) (driver.Platform, bool) {
	switch {
	case strings.HasPrefix(runtimeID, runtimePrefixIOS):
		return driver.IOS, true
	case strings.HasPrefix(runtimeID, runtimePrefixTVOS):
		return driver.TVOS, true
	}
	return "", false
}

// Devices lists every iOS and tvOS simulator (simctl list -j devices), sorted by runtime, name, UDID.
func (s Simctl) Devices(ctx context.Context) ([]SimDevice, error) {
	out, stderr, err := s.simctl(ctx, "list", "-j", "devices")
	if err != nil {
		return nil, failure("simctl list devices", stderr, err)
	}
	var doc struct {
		Devices map[string][]struct {
			UDID        string `json:"udid"`
			Name        string `json:"name"`
			State       string `json:"state"`
			IsAvailable bool   `json:"isAvailable"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "simctl list devices returned unreadable JSON", err)
	}
	var devs []SimDevice
	for rt, list := range doc.Devices {
		p, ok := platformOf(rt)
		if !ok {
			continue
		}
		for _, d := range list {
			devs = append(devs, SimDevice{UDID: d.UDID, Name: d.Name, State: d.State, RuntimeID: rt, Platform: p, Available: d.IsAvailable})
		}
	}
	sort.Slice(devs, func(i, j int) bool {
		a, b := devs[i], devs[j]
		if a.RuntimeID != b.RuntimeID {
			return a.RuntimeID < b.RuntimeID
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.UDID < b.UDID
	})
	return devs, nil
}

// Runtimes lists the iOS and tvOS simulator runtimes (simctl list -j runtimes), in simctl order.
func (s Simctl) Runtimes(ctx context.Context) ([]SimRuntime, error) {
	out, stderr, err := s.simctl(ctx, "list", "-j", "runtimes")
	if err != nil {
		return nil, failure("simctl list runtimes", stderr, err)
	}
	var doc struct {
		Runtimes []struct {
			Identifier  string `json:"identifier"`
			Version     string `json:"version"`
			BuildNumber string `json:"buildversion"`
			Name        string `json:"name"`
			IsAvailable bool   `json:"isAvailable"`
		} `json:"runtimes"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "simctl list runtimes returned unreadable JSON", err)
	}
	var rts []SimRuntime
	for _, r := range doc.Runtimes {
		p, ok := platformOf(r.Identifier)
		if !ok {
			continue
		}
		rts = append(rts, SimRuntime{Identifier: r.Identifier, Version: r.Version, BuildVersion: r.BuildNumber, Name: r.Name, Platform: p, Available: r.IsAvailable})
	}
	return rts, nil
}

// DeviceTypes lists the device type identifiers (simctl list -j devicetypes).
func (s Simctl) DeviceTypes(ctx context.Context) ([]string, error) {
	out, stderr, err := s.simctl(ctx, "list", "-j", "devicetypes")
	if err != nil {
		return nil, failure("simctl list devicetypes", stderr, err)
	}
	var doc struct {
		DeviceTypes []struct {
			Identifier string `json:"identifier"`
		} `json:"devicetypes"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		return nil, errcode.Wrap(errcode.DriverError, "simctl list devicetypes returned unreadable JSON", err)
	}
	ids := make([]string, 0, len(doc.DeviceTypes))
	for _, t := range doc.DeviceTypes {
		ids = append(ids, t.Identifier)
	}
	return ids, nil
}

func checkUDID(udid string) error {
	if !udidRE.MatchString(udid) {
		return errcode.New(errcode.InvalidInput, "simulator UDID is not valid")
	}
	return nil
}

// owned looks udid up and refuses any simulator whose name lacks OwnedPrefix before anything runs on it.
func (s Simctl) owned(ctx context.Context, udid, verb string) (SimDevice, error) {
	if err := checkUDID(udid); err != nil {
		return SimDevice{}, err
	}
	devs, err := s.Devices(ctx)
	if err != nil {
		return SimDevice{}, err
	}
	for _, d := range devs {
		if d.UDID == udid {
			if !strings.HasPrefix(d.Name, OwnedPrefix) {
				return SimDevice{}, errcode.New(errcode.PolicyDenied,
					fmt.Sprintf("refusing to %s simulator %q: Fahis only manages simulators named %s*", verb, d.Name, OwnedPrefix))
			}
			return d, nil
		}
	}
	return SimDevice{}, errcode.New(errcode.InvalidInput, "simulator "+udid+" does not exist")
}

// Create makes a simulator named name (which must match ^fahis-[a-z0-9-]{1,40}$) and returns its UDID.
func (s Simctl) Create(ctx context.Context, name, deviceType, runtime string) (string, error) {
	switch {
	case !ownedNameRE.MatchString(name):
		return "", errcode.New(errcode.InvalidInput, "simulator name must match ^"+OwnedPrefix+"[a-z0-9-]{1,40}$")
	case !deviceTypeRE.MatchString(deviceType):
		return "", errcode.New(errcode.InvalidInput, "simulator device type is not valid")
	case !runtimeIDRE.MatchString(runtime):
		return "", errcode.New(errcode.InvalidInput, "simulator runtime is not valid")
	}
	out, stderr, err := s.simctl(ctx, "create", name, deviceType, runtime)
	if err != nil {
		return "", failure("simctl create", stderr, err)
	}
	udid := strings.TrimSpace(string(out))
	if !udidRE.MatchString(udid) {
		return "", errcode.New(errcode.DriverError, "simctl create did not print a simulator UDID")
	}
	return udid, nil
}

// Boot boots an owned simulator without opening Simulator.app and waits until it finished booting.
func (s Simctl) Boot(ctx context.Context, udid string) error {
	if _, err := s.owned(ctx, udid, "boot"); err != nil {
		return err
	}
	_, stderr, err := s.simctl(ctx, "boot", udid)
	if err != nil && !strings.Contains(string(stderr), "Unable to boot device in current state: Booted") {
		return failure("simctl boot", stderr, err)
	}
	_, stderr, err = s.simctl(ctx, "bootstatus", udid, "-b")
	if err != nil {
		return failure("simctl bootstatus", stderr, err)
	}
	return nil
}

// Shutdown shuts an owned simulator down; one that is already shut down is fine.
func (s Simctl) Shutdown(ctx context.Context, udid string) error {
	if _, err := s.owned(ctx, udid, "shut down"); err != nil {
		return err
	}
	_, stderr, err := s.simctl(ctx, "shutdown", udid)
	if err != nil && !strings.Contains(string(stderr), "Unable to shutdown device in current state: Shutdown") {
		return failure("simctl shutdown", stderr, err)
	}
	return nil
}

// Delete deletes an owned simulator.
func (s Simctl) Delete(ctx context.Context, udid string) error {
	if _, err := s.owned(ctx, udid, "delete"); err != nil {
		return err
	}
	_, stderr, err := s.simctl(ctx, "delete", udid)
	if err != nil {
		return failure("simctl delete", stderr, err)
	}
	return nil
}

// Install installs the .app bundle at appPath.
func (s Simctl) Install(ctx context.Context, udid, appPath string) error {
	if err := checkUDID(udid); err != nil {
		return err
	}
	if appPath == "" || strings.HasPrefix(appPath, "-") || strings.ContainsRune(appPath, 0) {
		return errcode.New(errcode.InvalidInput, "app path is not valid")
	}
	if _, err := s.owned(ctx, udid, "install on"); err != nil {
		return err
	}
	_, stderr, err := s.simctl(ctx, "install", udid, appPath)
	if err != nil {
		return failure("simctl install", stderr, err)
	}
	return nil
}

// Uninstall uninstalls bundleID, deleting its data container.
func (s Simctl) Uninstall(ctx context.Context, udid, bundleID string) error {
	if err := checkUDID(udid); err != nil {
		return err
	}
	if err := checkBundleID(bundleID); err != nil {
		return err
	}
	if _, err := s.owned(ctx, udid, "uninstall from"); err != nil {
		return err
	}
	_, stderr, err := s.simctl(ctx, "uninstall", udid, bundleID)
	if err != nil {
		return failure("simctl uninstall", stderr, err)
	}
	return nil
}

// AppPath returns the path of bundleID's installed .app bundle on the Mac (simctl get_app_container ... app).
func (s Simctl) AppPath(ctx context.Context, udid, bundleID string) (string, error) {
	if err := checkUDID(udid); err != nil {
		return "", err
	}
	if err := checkBundleID(bundleID); err != nil {
		return "", err
	}
	if _, err := s.owned(ctx, udid, "read an app on"); err != nil {
		return "", err
	}
	stdout, stderr, err := s.simctl(ctx, "get_app_container", udid, bundleID, "app")
	if err != nil {
		return "", failure("simctl get_app_container", stderr, err)
	}
	return strings.TrimSpace(string(stdout)), nil
}

// crashSignalRE matches the simulator's record of a process that its own fault ended; SIGKILL and SIGTERM come from outside.
var crashSignalRE = regexp.MustCompile(`domain:signal\([0-9]+\) code:SIG(ILL|TRAP|ABRT|EMT|FPE|BUS|SEGV|SYS)\(`)

// AppEnded reports whether the simulator's log records, since the time since, that a process of bundleID ended by itself: it
// crashed (a signal of its own fault) or it exited. A stop by the system, by WDA or from outside has another cause and does
// not count.
func (s Simctl) AppEnded(ctx context.Context, udid, bundleID string, since time.Time) (bool, error) {
	if err := checkUDID(udid); err != nil {
		return false, err
	}
	if err := checkBundleID(bundleID); err != nil {
		return false, err
	}
	if _, err := s.owned(ctx, udid, "read the log of"); err != nil {
		return false, err
	}
	stdout, stderr, err := s.simctl(ctx, "spawn", udid, "log", "show", "--style", "ndjson", "--start", since.Format("2006-01-02 15:04:05-0700"),
		"--predicate", `process == "SpringBoard" AND eventMessage BEGINSWITH "[app<`+bundleID+`" AND eventMessage CONTAINS "Process exited: "`)
	if err != nil {
		return false, failure("simctl spawn log show", stderr, err)
	}
	for line := range strings.Lines(string(stdout)) {
		var e struct {
			Timestamp    string `json:"timestamp"`
			EventMessage string `json:"eventMessage"`
		}
		if json.Unmarshal([]byte(line), &e) != nil {
			continue // the last line counts the others
		}
		at, err := time.Parse("2006-01-02 15:04:05.999999-0700", e.Timestamp)
		if err != nil || at.Before(since) {
			continue
		}
		who, how, ok := strings.Cut(e.EventMessage, "Process exited: ")
		if !ok || !(strings.HasPrefix(who, "[app<"+bundleID+">") || strings.HasPrefix(who, "[app<"+bundleID+"(")) {
			continue
		}
		if strings.Contains(how, "| voluntary>") || crashSignalRE.MatchString(how) {
			return true, nil
		}
	}
	return false, nil
}

func checkBundleID(id string) error {
	if !bundleIDRE.MatchString(id) {
		return errcode.New(errcode.InvalidInput, "bundle ID is not valid")
	}
	return nil
}

// Launch launches bundleID; args, when given, are passed to the app's process after a running copy is terminated.
func (s Simctl) Launch(ctx context.Context, udid, bundleID string, args ...string) error {
	if err := checkUDID(udid); err != nil {
		return err
	}
	if err := checkBundleID(bundleID); err != nil {
		return err
	}
	if _, err := s.owned(ctx, udid, "launch on"); err != nil {
		return err
	}
	cmd := []string{"launch"}
	if len(args) > 0 {
		// Arguments only reach a fresh process: a running app is terminated first.
		cmd = append(cmd, "--terminate-running-process")
	}
	cmd = append(cmd, udid, bundleID)
	cmd = append(cmd, args...)
	lctx := ctx
	if s.onLaunchStarted != nil {
		lctx = withStarted(ctx, s.onLaunchStarted)
	}
	_, stderr, err := s.simctl(lctx, cmd...)
	if err != nil {
		if len(args) == 0 {
			return failure("simctl launch", stderr, err)
		}
		return launchArgsFailure(err)
	}
	return nil
}

// launchArgsFailure is the error of a simctl launch that carried arguments: they may hold secrets and simctl may
// echo them, so neither its stderr nor the underlying error text is kept. Coded errors raised before simctl ran
// (invalid input, policy, resource limit) keep their own message, which never holds an argument.
func launchArgsFailure(err error) error {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return errcode.New(errcode.ActionTimeout, "simctl launch timed out")
	case errors.Is(err, context.Canceled):
		return errcode.New(errcode.ActionTimeout, "simctl launch was cancelled")
	}
	if e, ok := errcode.As(err); ok && e.Code != errcode.DriverError {
		return errcode.New(e.Code, e.Message)
	}
	return errcode.New(errcode.DriverError, "simctl launch failed (its output is not shown: launch arguments may hold secrets)")
}

// Terminate terminates bundleID; an app that is not running is fine.
func (s Simctl) Terminate(ctx context.Context, udid, bundleID string) error {
	if err := checkUDID(udid); err != nil {
		return err
	}
	if err := checkBundleID(bundleID); err != nil {
		return err
	}
	if _, err := s.owned(ctx, udid, "terminate on"); err != nil {
		return err
	}
	_, stderr, err := s.simctl(ctx, "terminate", udid, bundleID)
	if err != nil && !strings.Contains(string(stderr), "found nothing to terminate") {
		return failure("simctl terminate", stderr, err)
	}
	return nil
}

// OpenURL opens url on the simulator (simctl openurl). The URL is one argv element; no shell runs.
func (s Simctl) OpenURL(ctx context.Context, udid, url string) error {
	if _, err := s.owned(ctx, udid, "open a link on"); err != nil {
		return err
	}
	_, stderr, err := s.simctl(ctx, "openurl", udid, url)
	if err != nil {
		return failure("simctl openurl", stderr, err)
	}
	return nil
}

// Privacy grants, revokes or resets service for bundleID (simctl privacy); action is "grant", "revoke" or "reset".
func (s Simctl) Privacy(ctx context.Context, udid, action, service, bundleID string) error {
	if action != "grant" && action != "revoke" && action != "reset" {
		return errcode.New(errcode.InvalidInput, "simctl privacy action must be grant, revoke or reset")
	}
	if err := checkBundleID(bundleID); err != nil {
		return err
	}
	if _, err := s.owned(ctx, udid, "change privacy on"); err != nil {
		return err
	}
	_, stderr, err := s.simctl(ctx, "privacy", udid, action, service, bundleID)
	if err != nil {
		return failure("simctl privacy", stderr, err)
	}
	return nil
}

// AddMedia adds the absolute host files to the simulator's photo library (simctl addmedia) in one call.
func (s Simctl) AddMedia(ctx context.Context, udid string, files []string) error {
	if _, err := s.owned(ctx, udid, "add media to"); err != nil {
		return err
	}
	_, stderr, err := s.simctl(ctx, append([]string{"addmedia", udid}, files...)...)
	if err != nil {
		return failure("simctl addmedia", stderr, err)
	}
	return nil
}

// Manager implements driver.DeviceManager for Apple simulators.
type Manager struct {
	Sim Simctl
	Now func() time.Time
}

var _ driver.DeviceManager = (*Manager)(nil)

func (m *Manager) now() time.Time {
	if m.Now == nil {
		return time.Now()
	}
	return m.Now()
}

func toDevice(d SimDevice) driver.Device {
	return driver.Device{ID: driver.DeviceID(d.UDID), Platform: d.Platform, State: d.State, Name: d.Name, Virtual: true}
}

// Discover lists every available iOS and tvOS simulator, owned or not. It changes nothing.
func (m *Manager) Discover(ctx context.Context) ([]driver.Device, error) {
	devs, err := m.Sim.Devices(ctx)
	if err != nil {
		return nil, err
	}
	var out []driver.Device
	for _, d := range devs {
		if d.Available {
			out = append(out, toDevice(d))
		}
	}
	return out, nil
}

// newestRuntime picks the newest available runtime of p: highest version, then the qualified build, then
// the smaller identifier.
func newestRuntime(rts []SimRuntime, p driver.Platform) (SimRuntime, bool) {
	var best SimRuntime
	found := false
	for _, r := range rts {
		if !r.Available || r.Platform != p {
			continue
		}
		if !found || betterRuntime(r, best) {
			best, found = r, true
		}
	}
	return best, found
}

func betterRuntime(a, b SimRuntime) bool {
	if c := compareVersions(a.Version, b.Version); c != 0 {
		return c > 0
	}
	qa, qb := isQualifiedRuntime(a), isQualifiedRuntime(b)
	if qa != qb {
		return qa
	}
	return a.Identifier < b.Identifier
}

// IsQualifiedRuntime reports whether r is a runtime this build lists as qualified.
func IsQualifiedRuntime(r SimRuntime) bool { return isQualifiedRuntime(r) }

func isQualifiedRuntime(r SimRuntime) bool {
	for _, q := range Qualified {
		if q.Status == "qualified" && q.Platform == r.Platform && q.Runtime == r.Version && q.RuntimeBuild == r.BuildVersion {
			return true
		}
	}
	return false
}

// compareVersions compares dotted numeric versions; non-numeric parts count as 0.
func compareVersions(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			fmt.Sscanf(pa[i], "%d", &x)
		}
		if i < len(pb) {
			fmt.Sscanf(pb[i], "%d", &y)
		}
		if x != y {
			if x > y {
				return 1
			}
			return -1
		}
	}
	return 0
}

// firstDeviceType returns the first device type of the platform's family (iPhone or Apple TV).
func firstDeviceType(types []string, p driver.Platform) (string, bool) {
	prefix := typePrefix + "iPhone-"
	if p == driver.TVOS {
		prefix = typePrefix + "Apple-TV"
	}
	for _, t := range types {
		if strings.HasPrefix(t, prefix) {
			return t, true
		}
	}
	return "", false
}

// Start boots the owned simulator o.Name, creating it first when absent.
func (m *Manager) Start(ctx context.Context, o driver.StartOptions) (driver.Device, error) {
	if !strings.HasPrefix(o.Name, OwnedPrefix) {
		return driver.Device{}, errcode.New(errcode.PolicyDenied, "Fahis only starts simulators named "+OwnedPrefix+"*")
	}
	if !ownedNameRE.MatchString(o.Name) {
		return driver.Device{}, errcode.New(errcode.InvalidInput, "simulator name must match ^"+OwnedPrefix+"[a-z0-9-]{1,40}$")
	}
	if o.Platform != driver.IOS && o.Platform != driver.TVOS {
		return driver.Device{}, errcode.New(errcode.InvalidInput, "simulators are iOS or tvOS")
	}
	timeout := o.Timeout
	if timeout <= 0 {
		timeout = defaultStartTimeout
	}
	ctx, cancel := context.WithDeadline(ctx, m.now().Add(timeout))
	defer cancel()

	devs, err := m.Sim.Devices(ctx)
	if err != nil {
		return driver.Device{}, err
	}
	var udid string
	for _, d := range devs {
		if d.Name != o.Name || !d.Available {
			continue
		}
		if d.Platform != o.Platform {
			return driver.Device{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("simulator %q exists for %s, not %s", o.Name, d.Platform, o.Platform))
		}
		udid = d.UDID
		break
	}
	if udid == "" {
		if udid, err = m.create(ctx, o); err != nil {
			return driver.Device{}, err
		}
	}
	if err := m.Sim.Boot(ctx, udid); err != nil {
		return driver.Device{}, err
	}
	if o.Headed {
		if _, stderr, err := m.Sim.runner().Run(ctx, "open", []string{"-a", "Simulator", "--args", "-CurrentDeviceUDID", udid}, nil); err != nil {
			return driver.Device{}, failure("open Simulator", stderr, err)
		}
	}
	devs, err = m.Sim.Devices(ctx)
	if err != nil {
		return driver.Device{}, err
	}
	for _, d := range devs {
		if d.UDID == udid {
			return toDevice(d), nil
		}
	}
	return driver.Device{}, errcode.New(errcode.DriverError, "simulator "+o.Name+" vanished after boot")
}

func (m *Manager) create(ctx context.Context, o driver.StartOptions) (string, error) {
	rts, err := m.Sim.Runtimes(ctx)
	if err != nil {
		return "", err
	}
	rt, ok := newestRuntime(rts, o.Platform)
	if !ok {
		return "", errcode.New(errcode.PreconditionFailed, "no available "+string(o.Platform)+" simulator runtime is installed")
	}
	types, err := m.Sim.DeviceTypes(ctx)
	if err != nil {
		return "", err
	}
	dt, ok := firstDeviceType(types, o.Platform)
	if !ok {
		return "", errcode.New(errcode.PreconditionFailed, "no simulator device type for "+string(o.Platform))
	}
	return m.Sim.Create(ctx, o.Name, dt, rt.Identifier)
}

// Stop shuts an owned simulator down.
func (m *Manager) Stop(ctx context.Context, id driver.DeviceID) error {
	return m.Sim.Shutdown(ctx, string(id))
}

// Acquire resolves t.Device (exact UDID or exact name) to a booted simulator of t.Platform. Leases belong to the
// session package, so SessionID stays empty.
func (m *Manager) Acquire(ctx context.Context, t driver.Target) (driver.Lease, error) {
	if t.Platform != driver.IOS && t.Platform != driver.TVOS {
		return driver.Lease{}, errcode.New(errcode.InvalidInput, "simulators are iOS or tvOS")
	}
	if t.Device == "" {
		return driver.Lease{}, errcode.New(errcode.InvalidInput, "a device UDID or name is required")
	}
	devs, err := m.Sim.Devices(ctx)
	if err != nil {
		return driver.Lease{}, err
	}
	var match []SimDevice
	for _, d := range devs {
		if d.Available && d.Platform == t.Platform && (d.UDID == t.Device || d.Name == t.Device) {
			match = append(match, d)
		}
	}
	switch len(match) {
	case 0:
		return driver.Lease{}, errcode.New(errcode.PreconditionFailed, fmt.Sprintf("no available %s simulator %q", t.Platform, t.Device))
	case 1:
	default:
		return driver.Lease{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("%d simulators are named %q: use the UDID", len(match), t.Device))
	}
	if !strings.HasPrefix(match[0].Name, OwnedPrefix) {
		return driver.Lease{}, errcode.New(errcode.PolicyDenied,
			fmt.Sprintf("refusing to use simulator %q: Fahis only drives simulators named %s*", match[0].Name, OwnedPrefix))
	}
	if match[0].State != "Booted" {
		return driver.Lease{}, errcode.New(errcode.PreconditionFailed, fmt.Sprintf("simulator %q is %s, not Booted", match[0].Name, match[0].State))
	}
	return driver.Lease{Device: toDevice(match[0])}, nil
}
