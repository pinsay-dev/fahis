package android

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
)

type fakeFwd struct{ serial, remote string }

// fakeDevice is a stateful stand-in for adb: forwards (with --no-rebind and tcp:0), pm path, exec-out cat,
// install, uninstall and dumpsys. It honours context cancellation like a real process would.
type fakeDevice struct {
	mu           sync.Mutex
	calls        [][]string
	forwards     map[string]fakeFwd // local spec -> mapping
	nextPort     int
	installed    map[string][]byte // package -> APK bytes
	failRemove   int               // fail this many "forward --remove" calls
	ignoreInst   bool              // "install" succeeds but changes nothing
	installs     []string          // host APK paths installed
	dumpsys      map[string]string // package -> dumpsys output (for the pre-fix version check)
	blockReplace map[string]string // package -> install error while that package is installed (e.g. INSTALL_FAILED_VERSION_DOWNGRADE: …)
	uninstallOut string            // when set, "uninstall" prints this with exit 0 and changes nothing (adb's stdout Failure)
	uninstallErr error             // when set, "uninstall" returns it (stdout empty) and changes nothing
	uninstalls   []string          // packages uninstalled, in order
	state        string            // "get-state" answer; "" = device, "offline" prints it, "gone" fails like a missing device
	sha256Mode   string            // "" = real digest; "fail", "garbage" or "timeout" for "shell sha256sum"
}

func newFakeDevice() *fakeDevice {
	return &fakeDevice{forwards: map[string]fakeFwd{}, nextPort: 40000, installed: map[string][]byte{}, dumpsys: map[string]string{}, blockReplace: map[string]string{}}
}

func (d *fakeDevice) snapshot() [][]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([][]string(nil), d.calls...)
}

func (d *fakeDevice) countCalls(pred func([]string) bool) int {
	n := 0
	for _, c := range d.snapshot() {
		if pred(c) {
			n++
		}
	}
	return n
}

func (d *fakeDevice) forward(local string) (fakeFwd, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	f, ok := d.forwards[local]
	return f, ok
}

func (d *fakeDevice) Run(ctx context.Context, _ string, args []string, _ io.Reader) ([]byte, []byte, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls = append(d.calls, append([]string(nil), args...))
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	fail := func(msg string) ([]byte, []byte, error) {
		return nil, []byte("adb: error: " + msg), errors.New("exit status 1")
	}
	if len(args) == 2 && args[0] == "forward" && args[1] == "--list" {
		var b strings.Builder
		for local, f := range d.forwards {
			fmt.Fprintf(&b, "%s %s %s\n", f.serial, local, f.remote)
		}
		return []byte(b.String()), nil, nil
	}
	if len(args) < 3 || args[0] != "-s" {
		return fail("unexpected call " + strings.Join(args, " "))
	}
	serial, rest := args[1], args[2:]
	switch {
	case rest[0] == "get-state" && len(rest) == 1:
		if d.state == "gone" {
			return fail("device '" + serial + "' not found")
		}
		if d.state == "timeout" {
			return fail("context deadline exceeded")
		}
		if d.state != "" {
			return []byte(d.state + "\n"), nil, nil
		}
		return []byte("device\n"), nil, nil
	case rest[0] == "forward" && len(rest) == 4 && rest[1] == "--no-rebind":
		local, remote := rest[2], rest[3]
		if local == "tcp:0" {
			for {
				d.nextPort++
				local = fmt.Sprintf("tcp:%d", d.nextPort)
				if _, taken := d.forwards[local]; !taken {
					break
				}
			}
			d.forwards[local] = fakeFwd{serial, remote}
			return []byte(strings.TrimPrefix(local, "tcp:") + "\n"), nil, nil
		}
		if _, taken := d.forwards[local]; taken {
			return fail("cannot rebind existing socket")
		}
		d.forwards[local] = fakeFwd{serial, remote}
		return nil, nil, nil
	case rest[0] == "forward" && len(rest) == 3 && rest[1] != "--remove":
		// Plain "forward LOCAL REMOTE" silently rebinds, like real adb.
		d.forwards[rest[1]] = fakeFwd{serial, rest[2]}
		return nil, nil, nil
	case rest[0] == "forward" && len(rest) == 3 && rest[1] == "--remove":
		if d.failRemove > 0 {
			d.failRemove--
			return fail("transient failure")
		}
		if _, ok := d.forwards[rest[2]]; !ok {
			return fail(fmt.Sprintf("listener '%s' not found", rest[2]))
		}
		delete(d.forwards, rest[2])
		return nil, nil, nil
	case rest[0] == "shell" && len(rest) == 2 && strings.HasPrefix(rest[1], "pm path "):
		pkg := strings.TrimPrefix(rest[1], "pm path ")
		if _, ok := d.installed[pkg]; !ok {
			return nil, nil, errors.New("exit status 1")
		}
		return []byte("package:/data/app/~~x==/" + pkg + "-y==/base.apk\n"), nil, nil
	case rest[0] == "shell" && len(rest) == 2 && strings.HasPrefix(rest[1], "sha256sum '/data/app/"):
		switch d.sha256Mode {
		case "fail":
			return fail("sha256sum: not found")
		case "garbage":
			return []byte("sha256sum: unknown option\n"), nil, nil
		case "timeout":
			return nil, nil, context.DeadlineExceeded
		}
		p := strings.Trim(strings.TrimPrefix(rest[1], "sha256sum "), "'")
		for pkg, b := range d.installed {
			if strings.Contains(p, "/"+pkg+"-y==/") {
				sum := sha256.Sum256(b)
				return []byte(hex.EncodeToString(sum[:]) + "  " + p + "\n"), nil, nil
			}
		}
		return fail("No such file")
	case rest[0] == "shell" && len(rest) == 2 && strings.HasPrefix(rest[1], "dumpsys package "):
		pkg := strings.TrimPrefix(rest[1], "dumpsys package ")
		if _, ok := d.installed[pkg]; !ok {
			return []byte(""), nil, nil // like a device after the uninstall: no version to read
		}
		return []byte(d.dumpsys[pkg]), nil, nil
	case rest[0] == "shell":
		return nil, nil, nil // am force-stop etc.
	case rest[0] == "exec-out" && len(rest) == 2 && strings.HasPrefix(rest[1], "cat '/data/app/"):
		p := strings.Trim(strings.TrimPrefix(rest[1], "cat "), "'")
		for pkg, b := range d.installed {
			if strings.Contains(p, "/"+pkg+"-y==/") {
				return b, nil, nil
			}
		}
		return fail("No such file")
	case rest[0] == "uninstall" && len(rest) == 2:
		if d.uninstallErr != nil {
			return nil, []byte("adb: error: uninstall"), d.uninstallErr
		}
		if d.uninstallOut != "" {
			return []byte(d.uninstallOut), nil, nil
		}
		pkg := rest[1]
		if _, ok := d.installed[pkg]; !ok {
			return fail("Failure [DELETE_FAILED_INTERNAL_ERROR]")
		}
		delete(d.installed, pkg)
		d.uninstalls = append(d.uninstalls, pkg)
		return []byte("Success\n"), nil, nil
	case rest[0] == "install":
		apk := rest[len(rest)-1]
		d.installs = append(d.installs, apk)
		pkg := UIA2ServerPackage
		if strings.Contains(apk, "androidTest") {
			pkg = UIA2TestPackage
		}
		if msg, ok := d.blockReplace[pkg]; ok {
			if _, present := d.installed[pkg]; present {
				return fail("failed to install " + apk + ": Failure [" + msg + "]")
			}
		}
		if d.ignoreInst {
			return []byte("Success\n"), nil, nil
		}
		b, err := os.ReadFile(apk)
		if err != nil {
			return fail(err.Error())
		}
		d.installed[pkg] = b
		return []byte("Success\n"), nil, nil
	}
	return fail("unexpected call " + strings.Join(args, " "))
}
