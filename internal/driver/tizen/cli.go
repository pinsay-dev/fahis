package tizen

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	pathpkg "path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"unicode"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const outputCap = 1 << 20

var (
	serialRE  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,63}$`)
	appIDRE   = regexp.MustCompile(`^[A-Za-z0-9]{10}\.[A-Za-z0-9_]{1,52}$`)
	versionRE = regexp.MustCompile(`(\d+\.\d+\.\d+)`)
	portRE    = regexp.MustCompile(`port:\s*(\d{1,5})\b`)
)

// CLI runs the vendor tools. Zero fields use ExecRunner and exec.LookPath.
type CLI struct {
	Run      Runner
	LookPath func(string) (string, error)
}

// ToolVersions are the parsed versions of the vendor tools.
type ToolVersions struct{ SDB, TizenCLI string }

func (c CLI) runner() Runner {
	if c.Run == nil {
		return ExecRunner{}
	}
	return c.Run
}

// tool runs the named vendor tool (found on PATH) and returns stdout and stderr, both capped.
func (c CLI) tool(ctx context.Context, name string, args ...string) (string, string, error) {
	look := c.LookPath
	if look == nil {
		look = exec.LookPath
	}
	bin, err := look(name)
	if err != nil {
		return "", "", errcode.New(errcode.UnavailableFeature, name+" was not found on PATH; install the Samsung Tizen tools")
	}
	if err := checkLauncher(bin, runtime.GOOS); err != nil {
		return "", "", err
	}
	stdout, stderr, err := c.runner().Run(ctx, bin, args, nil)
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
		return "", "", errcode.Wrap(errcode.DriverError, fmt.Sprintf("%s %s failed: %s", name, args[0], snippet(stderr, stdout)), err)
	}
	return string(stdout), string(stderr), nil
}

// checkLauncher refuses a vendor launcher the executor cannot start on goos. On Windows CreateProcess runs
// only executables: every launcher must resolve to an .exe and a batch launcher for tizen is not qualified.
func checkLauncher(path, goos string) error {
	if goos != "windows" {
		return nil
	}
	path = strings.ReplaceAll(path, `\`, "/") // the check is a pure function: split on either separator
	ext := strings.ToLower(pathpkg.Ext(path))
	if ext == ".bat" || ext == ".cmd" {
		return errcode.New(errcode.UnsupportedCapability, "tizen batch launcher is not qualified on Windows")
	}
	if ext != ".exe" {
		return errcode.New(errcode.UnsupportedCapability, strings.TrimSuffix(pathpkg.Base(path), pathpkg.Ext(path))+" must resolve to an .exe on Windows")
	}
	return nil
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

func version(name, out string) (string, error) {
	m := versionRE.FindStringSubmatch(out)
	if m == nil {
		return "", errcode.New(errcode.DriverError, name+" version output has no version number: "+snippet([]byte(out)))
	}
	return m[1], nil
}

// Versions probes both tools. A missing tool is UnavailableFeature naming it.
func (c CLI) Versions(ctx context.Context) (ToolVersions, error) {
	var v ToolVersions
	out, errOut, err := c.tool(ctx, "sdb", "version")
	if err != nil {
		return v, err
	}
	if v.SDB, err = version("sdb", out+"\n"+errOut); err != nil {
		return v, err
	}
	out, errOut, err = c.tool(ctx, "tizen", "version")
	if err != nil {
		return v, err
	}
	if v.TizenCLI, err = version("tizen", out+"\n"+errOut); err != nil {
		return v, err
	}
	return v, nil
}

// Devices lists the TVs sdb sees. Lines are "<serial>\t<state>\t<name>" after the header.
func (c CLI) Devices(ctx context.Context) ([]driver.Device, error) {
	out, _, err := c.tool(ctx, "sdb", "devices")
	if err != nil {
		return nil, err
	}
	devs := []driver.Device{}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" || strings.HasPrefix(line, "*") || strings.HasPrefix(line, "List of devices") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) < 2 || !serialRE.MatchString(strings.TrimSpace(f[0])) {
			continue
		}
		d := driver.Device{
			ID:       driver.DeviceID(strings.TrimSpace(f[0])),
			Platform: driver.Tizen,
			State:    strings.TrimSpace(f[1]),
			Virtual:  strings.HasPrefix(f[0], "emulator-"),
		}
		if len(f) > 2 {
			d.Name = strings.TrimSpace(f[2])
		}
		devs = append(devs, d)
	}
	return devs, nil
}

func checkSerial(serial string) error {
	if !serialRE.MatchString(serial) {
		return errcode.New(errcode.InvalidInput, "invalid device serial")
	}
	return nil
}

// packageOf validates an app id and returns its package id (the part before the dot).
func packageOf(id driver.AppID) (string, error) {
	if !appIDRE.MatchString(string(id)) {
		return "", errcode.New(errcode.InvalidInput, "invalid Tizen app id; expected <10 characters>.<name>")
	}
	pkg, _, _ := strings.Cut(string(id), ".")
	return pkg, nil
}

func checkPort(p int, what string) error {
	if p < 1 || p > 65535 {
		return errcode.New(errcode.InvalidInput, what+" port must be 1-65535")
	}
	return nil
}

// Install checks the .wgt identity first (a mismatch is PolicyDenied, before any device command), then
// installs it. Samsung's documented shape needs the package directory after "--": the name alone is not enough.
func (c CLI) Install(ctx context.Context, serial string, art driver.AppArtifact) error {
	if err := checkSerial(serial); err != nil {
		return err
	}
	pkg, err := packageOf(art.ID)
	if err != nil {
		return err
	}
	if !strings.EqualFold(filepath.Ext(art.Path), ".wgt") {
		return errcode.New(errcode.InvalidInput, "artifact must be a .wgt")
	}
	id, err := ReadWGTIdentity(art.Path)
	if err != nil {
		return err
	}
	if id.AppID != string(art.ID) {
		return errcode.New(errcode.PolicyDenied, "wgt application id does not match the requested app id")
	}
	if id.PackageID != pkg {
		return errcode.New(errcode.PolicyDenied, "wgt package id does not match the requested app id")
	}
	abs, err := filepath.Abs(art.Path)
	if err != nil {
		return errcode.Wrap(errcode.InvalidInput, "invalid wgt path", err)
	}
	base := filepath.Base(abs)
	if strings.HasPrefix(base, "-") || strings.ContainsFunc(base, unicode.IsControl) {
		return errcode.New(errcode.InvalidInput, "wgt file name may not start with '-' or contain control characters")
	}
	_, _, err = c.tool(ctx, "tizen", "install", "-n", base, "-s", serial, "--", filepath.Dir(abs))
	return err
}

// Launch starts the app.
func (c CLI) Launch(ctx context.Context, serial string, id driver.AppID) error {
	if err := checkSerial(serial); err != nil {
		return err
	}
	if _, err := packageOf(id); err != nil {
		return err
	}
	_, _, err := c.tool(ctx, "sdb", "-s", serial, "shell", "0", "execute", string(id))
	return err
}

// DebugLaunch starts the app in debug mode and returns the TV-side debug port.
func (c CLI) DebugLaunch(ctx context.Context, serial string, id driver.AppID) (int, error) {
	if err := checkSerial(serial); err != nil {
		return 0, err
	}
	if _, err := packageOf(id); err != nil {
		return 0, err
	}
	out, errOut, err := c.tool(ctx, "sdb", "-s", serial, "shell", "0", "debug", string(id))
	if err != nil {
		return 0, err
	}
	m := portRE.FindStringSubmatch(out + "\n" + errOut)
	if m == nil {
		return 0, errcode.New(errcode.DriverError, "debug launch reported no port: "+snippet([]byte(out), []byte(errOut)))
	}
	p, _ := strconv.Atoi(m[1])
	if p < 1 || p > 65535 {
		return 0, errcode.New(errcode.DriverError, "debug launch reported an invalid port: "+snippet([]byte(out), []byte(errOut)))
	}
	return p, nil
}

// Terminate stops the app by its package id.
func (c CLI) Terminate(ctx context.Context, serial string, id driver.AppID) error {
	if err := checkSerial(serial); err != nil {
		return err
	}
	pkg, err := packageOf(id)
	if err != nil {
		return err
	}
	_, _, err = c.tool(ctx, "sdb", "-s", serial, "shell", "0", "kill", pkg)
	return err
}

// Forward maps a host TCP port to a TV TCP port.
func (c CLI) Forward(ctx context.Context, serial string, local, remote int) error {
	if err := checkSerial(serial); err != nil {
		return err
	}
	if err := checkPort(local, "local"); err != nil {
		return err
	}
	if err := checkPort(remote, "remote"); err != nil {
		return err
	}
	_, _, err := c.tool(ctx, "sdb", "-s", serial, "forward", "tcp:"+strconv.Itoa(local), "tcp:"+strconv.Itoa(remote))
	return err
}

// RemoveForward removes a host port mapping.
func (c CLI) RemoveForward(ctx context.Context, serial string, local int) error {
	if err := checkSerial(serial); err != nil {
		return err
	}
	if err := checkPort(local, "local"); err != nil {
		return err
	}
	_, _, err := c.tool(ctx, "sdb", "-s", serial, "forward", "--remove", "tcp:"+strconv.Itoa(local))
	return err
}

// Apps is the AppManager for one TV.
type Apps struct {
	CLI    CLI
	Serial string
}

var _ driver.AppManager = Apps{}

// Install installs the artifact after its identity check.
func (a Apps) Install(ctx context.Context, art driver.AppArtifact) error {
	return a.CLI.Install(ctx, a.Serial, art)
}

// Launch starts the app.
func (a Apps) Launch(ctx context.Context, id driver.AppID) error {
	return a.CLI.Launch(ctx, a.Serial, id)
}

// Terminate stops the app.
func (a Apps) Terminate(ctx context.Context, id driver.AppID) error {
	return a.CLI.Terminate(ctx, a.Serial, id)
}

// Reset is not available: the vendor tools have no data-clear command.
func (a Apps) Reset(context.Context, driver.AppID) error {
	return errcode.New(errcode.UnsupportedCapability, "Tizen TV has no app reset command")
}
