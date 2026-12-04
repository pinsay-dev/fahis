package webos

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const outputCap = 1 << 20

var (
	deviceRE  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	appIDRE   = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{0,127}$`)
	versionRE = regexp.MustCompile(`(\d+\.\d+\.\d+)`)
)

// Tool names. Each is probed on its own; there is no umbrella "ares" executable in the contract.
const (
	toolInstall     = "ares-install"
	toolLaunch      = "ares-launch"
	toolInspect     = "ares-inspect"
	toolSetupDevice = "ares-setup-device"
	toolDevice      = "ares-device"
)

// CLI runs the vendor tools. Zero fields use ExecRunner, exec.LookPath and a 30 s inspector wait.
type CLI struct {
	Run      Runner
	LookPath func(string) (string, error)
	// InspectTimeout bounds the wait for the inspector URL line. Zero means 30 s.
	InspectTimeout time.Duration
}

// ToolVersions are the parsed versions of the vendor tools.
type ToolVersions struct{ Install, Launch, Inspect, SetupDevice, Device string }

// Qualified reports whether every tool is at ExpectedCLIVersion.
func (v ToolVersions) Qualified() bool {
	for _, s := range []string{v.Install, v.Launch, v.Inspect, v.SetupDevice, v.Device} {
		if s != ExpectedCLIVersion {
			return false
		}
	}
	return true
}

func (c CLI) runner() Runner {
	if c.Run == nil {
		return ExecRunner{}
	}
	return c.Run
}

func (c CLI) lookPath(name string) (string, error) {
	look := c.LookPath
	if look == nil {
		look = exec.LookPath
	}
	bin, err := look(name)
	if err != nil {
		return "", errcode.New(errcode.UnavailableFeature, name+" was not found on PATH; install LG's webOS TV CLI (@webos-tools/cli)")
	}
	return bin, nil
}

// tool runs the named vendor tool (found on PATH) and returns stdout and stderr, both capped.
func (c CLI) tool(ctx context.Context, name string, args ...string) (string, string, error) {
	bin, err := c.lookPath(name)
	if err != nil {
		return "", "", err
	}
	prog, prefix, err := resolveLauncher(bin, runtime.GOOS, os.Stat)
	if err != nil {
		return "", "", err
	}
	stdout, stderr, err := c.runner().Run(ctx, prog, append(prefix, args...), nil)
	if len(stdout) > outputCap || len(stderr) > outputCap {
		return "", "", errcode.New(errcode.ResourceLimit, name+" output exceeds 1 MiB")
	}
	if err != nil {
		if errcode.CodeOf(err) == errcode.ResourceLimit {
			return "", "", errcode.New(errcode.ResourceLimit, name+" output exceeds 1 MiB")
		}
		if ctx.Err() != nil {
			return "", "", ctx.Err()
		}
		return "", "", errcode.Wrap(errcode.DriverError, fmt.Sprintf("%s failed: %s", name, snippet(stderr, stdout)), err)
	}
	return string(stdout), string(stderr), nil
}

// snippet returns at most 200 bytes of the first non-empty output, on one line.
func snippet(outs ...[]byte) string {
	for _, o := range outs {
		s := strings.Join(strings.Fields(string(bytes.ToValidUTF8(o, nil))), " ")
		if s != "" {
			if len(s) > 200 {
				s = s[:200]
			}
			return s
		}
	}
	return "no output"
}

func (c CLI) version(ctx context.Context, name string) (string, error) {
	out, errOut, err := c.tool(ctx, name, "--version")
	if err != nil {
		return "", err
	}
	m := versionRE.FindStringSubmatch(out + "\n" + errOut)
	if m == nil {
		return "", errcode.New(errcode.DriverError, name+" version output has no version number: "+snippet([]byte(out), []byte(errOut)))
	}
	return m[1], nil
}

// Versions probes the five tools one by one. A missing tool is UnavailableFeature naming it. A version other
// than ExpectedCLIVersion is returned as is (ToolVersions.Qualified is then false); it is not an error.
func (c CLI) Versions(ctx context.Context) (ToolVersions, error) {
	var v ToolVersions
	for _, p := range []struct {
		name string
		dst  *string
	}{
		{toolInstall, &v.Install},
		{toolLaunch, &v.Launch},
		{toolInspect, &v.Inspect},
		{toolSetupDevice, &v.SetupDevice},
		{toolDevice, &v.Device},
	} {
		s, err := c.version(ctx, p.name)
		if err != nil {
			return v, err
		}
		*p.dst = s
	}
	return v, nil
}

// Devices lists the TVs configured in ares-setup-device. The table has a header line starting with "name",
// a dashed line, then one row per device: "<name> [(default)]  <user@host:port>  <connection>  <profile>".
func (c CLI) Devices(ctx context.Context) ([]driver.Device, error) {
	out, _, err := c.tool(ctx, toolSetupDevice, "--list")
	if err != nil {
		return nil, err
	}
	devs := []driver.Device{}
	inRows := false
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(strings.TrimRight(line, "\r"))
		if !inRows {
			if strings.HasPrefix(line, "---") {
				inRows = true
			}
			continue
		}
		f := strings.Fields(line)
		if len(f) == 0 || !deviceRE.MatchString(f[0]) {
			continue
		}
		devs = append(devs, driver.Device{ID: driver.DeviceID(f[0]), Platform: driver.WebOS, State: "configured", Name: f[0]})
	}
	return devs, nil
}

func checkDevice(device string) error {
	if !deviceRE.MatchString(device) {
		return errcode.New(errcode.InvalidInput, "invalid webOS device name")
	}
	return nil
}

func checkAppID(id driver.AppID) error {
	if !appIDRE.MatchString(string(id)) {
		return errcode.New(errcode.InvalidInput, "invalid webOS app id")
	}
	return nil
}

// Install checks the .ipk identity first (a mismatch is PolicyDenied, before any device command), then installs it.
func (c CLI) Install(ctx context.Context, device string, art driver.AppArtifact) error {
	if err := checkDevice(device); err != nil {
		return err
	}
	if err := checkAppID(art.ID); err != nil {
		return err
	}
	if !strings.EqualFold(filepath.Ext(art.Path), ".ipk") {
		return errcode.New(errcode.InvalidInput, "artifact must be an .ipk")
	}
	id, err := ReadIPKIdentity(art.Path)
	if err != nil {
		return err
	}
	if id.Package != string(art.ID) {
		return errcode.New(errcode.PolicyDenied, "ipk package id does not match the requested app id")
	}
	abs, err := filepath.Abs(art.Path)
	if err != nil {
		return errcode.Wrap(errcode.InvalidInput, "invalid ipk path", err)
	}
	_, _, err = c.tool(ctx, toolInstall, "-d", device, abs)
	return err
}

// Launch starts the app.
func (c CLI) Launch(ctx context.Context, device string, id driver.AppID) error {
	if err := checkDevice(device); err != nil {
		return err
	}
	if err := checkAppID(id); err != nil {
		return err
	}
	_, _, err := c.tool(ctx, toolLaunch, "-d", device, string(id))
	return err
}

// Close stops the app.
func (c CLI) Close(ctx context.Context, device string, id driver.AppID) error {
	if err := checkDevice(device); err != nil {
		return err
	}
	if err := checkAppID(id); err != nil {
		return err
	}
	_, _, err := c.tool(ctx, toolLaunch, "-d", device, "--close", string(id))
	return err
}

// Apps is the AppManager for one TV.
type Apps struct {
	CLI    CLI
	Device string
}

var _ driver.AppManager = Apps{}

// Install installs the artifact after its identity check.
func (a Apps) Install(ctx context.Context, art driver.AppArtifact) error {
	return a.CLI.Install(ctx, a.Device, art)
}

// Launch starts the app.
func (a Apps) Launch(ctx context.Context, id driver.AppID) error {
	return a.CLI.Launch(ctx, a.Device, id)
}

// Terminate stops the app.
func (a Apps) Terminate(ctx context.Context, id driver.AppID) error {
	return a.CLI.Close(ctx, a.Device, id)
}

// Reset is not available: the vendor tools have no data-clear command.
func (a Apps) Reset(context.Context, driver.AppID) error {
	return errcode.New(errcode.UnsupportedCapability, "webOS TV has no app reset command")
}
