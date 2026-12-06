package android

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/download"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const (
	UIA2ServerPackage = "io.appium.uiautomator2.server"
	UIA2TestPackage   = "io.appium.uiautomator2.server.test"
	UIA2Runner        = "io.appium.uiautomator2.server.test/androidx.test.runner.AndroidJUnitRunner"
	UIA2DevicePort    = 6790

	uia2ServerComponent = "appium-uiautomator2-server"
	uia2TestComponent   = "appium-uiautomator2-server-test"
	uia2ReadyTimeout    = 30 * time.Second
	uia2PollInterval    = 250 * time.Millisecond
)

// UIA2Server provisions, installs, and starts the locked appium-uiautomator2-server on a device.
type UIA2Server struct {
	ADB      *ADB
	Serial   string
	Lock     buildinfo.Lock
	CacheDir string
	HTTP     *http.Client // artifact downloads only (download.Fetch); never used for UIA2 calls

	// Test hooks (zero values use production behaviour).
	transport  http.RoundTripper // UIA2 client transport; the redirect and endpoint rules still apply
	instrument func(serial string, out io.Writer) (done <-chan error, kill func(), err error)
}

// EnsureAPKs downloads and verifies the locked UIA2 server and androidTest APKs into
// CacheDir/uia2/<version>/<artifact>. The lock is re-validated here (callers may build it by hand), so Version
// and Artifact are single safe path components, and every write is confined to CacheDir with no symlinked
// directory on the way (download.Request.Root).
func (s *UIA2Server) EnsureAPKs(ctx context.Context) (server, test string, err error) {
	if strings.TrimSpace(s.CacheDir) == "" {
		return "", "", errcode.New(errcode.InvalidInput, "UIA2 cache directory is required")
	}
	if err := s.Lock.Validate(); err != nil {
		return "", "", err
	}
	var paths [2]string
	for i, name := range []string{uia2ServerComponent, uia2TestComponent} {
		comp, ok := s.Lock.Component(name)
		if !ok {
			return "", "", errcode.New(errcode.InvalidInput, fmt.Sprintf("lock missing component %q", name))
		}
		if err := buildinfo.ValidPathComponent(comp.Version); err != nil {
			return "", "", errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("component %q version", name), err)
		}
		if err := buildinfo.ValidPathComponent(comp.Artifact); err != nil {
			return "", "", errcode.Wrap(errcode.InvalidInput, fmt.Sprintf("component %q artifact", name), err)
		}
		dest := filepath.Join(s.CacheDir, "uia2", comp.Version, comp.Artifact)
		if err := download.Fetch(ctx, s.HTTP, download.Request{
			URL:      comp.URL,
			SHA256:   comp.SHA256,
			MaxBytes: comp.Size,
			Dest:     dest,
			Root:     s.CacheDir,
		}); err != nil {
			return "", "", err
		}
		paths[i] = dest
	}
	return paths[0], paths[1], nil
}

// EnsureInstalled makes sure the installed UIA2 server and test packages are byte-identical to the locked
// artifacts: for each package it reads "pm path" and streams "exec-out cat <path>" through SHA-256 (bounded by
// the lock size). When either package is missing, split, or differs, both verified locked APKs are installed with
// "adb install -r -g" and the check is repeated; a package that still does not match is DRIVER_ERROR.
func (s *UIA2Server) EnsureInstalled(ctx context.Context) error {
	if s.ADB == nil {
		return errcode.New(errcode.InvalidInput, "ADB client is required")
	}
	if strings.TrimSpace(s.Serial) == "" {
		return errcode.New(errcode.InvalidInput, "device serial is required")
	}
	srvComp, ok := s.Lock.Component(uia2ServerComponent)
	if !ok {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("lock missing component %q", uia2ServerComponent))
	}
	testComp, ok := s.Lock.Component(uia2TestComponent)
	if !ok {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("lock missing component %q", uia2TestComponent))
	}

	srvOK, err := s.installedMatches(ctx, UIA2ServerPackage, srvComp)
	if err != nil {
		return err
	}
	testOK, err := s.installedMatches(ctx, UIA2TestPackage, testComp)
	if err != nil {
		return err
	}
	if srvOK && testOK {
		return nil
	}

	serverAPK, testAPK, err := s.EnsureAPKs(ctx)
	if err != nil {
		return err
	}
	if err := s.ADB.Install(ctx, s.Serial, serverAPK, true, true); err != nil {
		return err
	}
	if err := s.ADB.Install(ctx, s.Serial, testAPK, true, true); err != nil {
		return err
	}
	for _, c := range []struct {
		pkg  string
		comp buildinfo.Component
	}{{UIA2ServerPackage, srvComp}, {UIA2TestPackage, testComp}} {
		ok, err := s.installedMatches(ctx, c.pkg, c.comp)
		if err != nil {
			return err
		}
		if !ok {
			return errcode.New(errcode.DriverError, fmt.Sprintf("installed %s does not match the locked %s %s after install", c.pkg, c.comp.Name, c.comp.Version))
		}
	}
	return nil
}

// Installed reports whether both the UIA2 server and test packages are installed byte-identical to the locked
// artifacts. It never installs anything (read-only sessions, SPEC 10.6).
func (s *UIA2Server) Installed(ctx context.Context) (bool, error) {
	if s.ADB == nil {
		return false, errcode.New(errcode.InvalidInput, "ADB client is required")
	}
	if strings.TrimSpace(s.Serial) == "" {
		return false, errcode.New(errcode.InvalidInput, "device serial is required")
	}
	srvComp, ok := s.Lock.Component(uia2ServerComponent)
	if !ok {
		return false, errcode.New(errcode.InvalidInput, fmt.Sprintf("lock missing component %q", uia2ServerComponent))
	}
	testComp, ok := s.Lock.Component(uia2TestComponent)
	if !ok {
		return false, errcode.New(errcode.InvalidInput, fmt.Sprintf("lock missing component %q", uia2TestComponent))
	}
	srvOK, err := s.installedMatches(ctx, UIA2ServerPackage, srvComp)
	if err != nil || !srvOK {
		return false, err
	}
	return s.installedMatches(ctx, UIA2TestPackage, testComp)
}

// installedMatches reports whether pkg is installed as exactly one APK whose bytes have the component's locked
// size and SHA-256. Not installed, split, or unreadable identity is false (reinstall), never an assumed match.
func (s *UIA2Server) installedMatches(ctx context.Context, pkg string, comp buildinfo.Component) (bool, error) {
	out, err := s.ADB.Shell(ctx, s.Serial, "pm", "path", pkg)
	if err != nil {
		if errcode.CodeOf(err) == errcode.ActionTimeout {
			return false, err
		}
		return false, nil // "pm path" exits 1 when the package is not installed
	}
	var paths []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if p, ok := strings.CutPrefix(line, "package:"); ok {
			paths = append(paths, p)
		}
	}
	if len(paths) != 1 || !strings.HasPrefix(paths[0], "/") || strings.ContainsAny(paths[0], "\x00\r\n") {
		return false, nil
	}
	if sum, ok, err := s.deviceSHA256(ctx, paths[0]); err != nil {
		return false, err
	} else if ok {
		return strings.EqualFold(sum, comp.SHA256), nil
	}
	// No usable sha256sum on the device (very old toybox): hash the bytes on the host as before.
	sum, n, err := s.ADB.ExecOutSHA256(ctx, s.Serial, comp.Size, "cat", paths[0])
	if err != nil {
		switch errcode.CodeOf(err) {
		case errcode.ResourceLimit:
			return false, nil
		case errcode.ActionTimeout:
			return false, err
		}
		return false, nil
	}
	return n == comp.Size && sum == comp.SHA256, nil
}

// deviceSHA256 asks the device for the SHA-256 of path ("sha256sum <path>", toybox since Android 6). ok is false
// when the device gives no 64-hex-digit digest (command missing or failing): the caller then hashes the bytes
// itself. Only a timeout is an error.
func (s *UIA2Server) deviceSHA256(ctx context.Context, path string) (sum string, ok bool, err error) {
	out, err := s.ADB.Shell(ctx, s.Serial, "sha256sum", path)
	if err != nil {
		if errcode.CodeOf(err) == errcode.ActionTimeout {
			return "", false, err
		}
		return "", false, nil
	}
	f := strings.Fields(string(out))
	if len(f) == 0 || len(f[0]) != 64 {
		return "", false, nil
	}
	sum = strings.ToLower(f[0])
	if _, derr := hex.DecodeString(sum); derr != nil {
		return "", false, nil
	}
	return sum, true, nil
}

// Start force-stops any existing UIA2 processes, starts instrumentation in the background, has adb allocate a
// loopback port forwarded to UIA2DevicePort ("forward --no-rebind tcp:0"), polls /status until ready, and creates
// a UIA2 session.
//
// The returned stop function deletes the session, removes the owned forward (only while "adb forward --list" still
// shows that exact mapping) and terminates the instrumentation. It runs on its own bounded context, so a cancelled
// caller context cannot prevent cleanup; its argument is accepted for API compatibility and ignored. Failed steps
// stay pending, so calling stop again retries them until the forward is removed. A failed Start cleans up the same
// way and returns the cleanup errors with its own.
func (s *UIA2Server) Start(ctx context.Context) (*UIA2, func(context.Context) error, error) {
	if s.ADB == nil {
		return nil, nil, errcode.New(errcode.InvalidInput, "ADB client is required")
	}
	if strings.TrimSpace(s.Serial) == "" {
		return nil, nil, errcode.New(errcode.InvalidInput, "device serial is required")
	}

	if _, err := s.ADB.Shell(ctx, s.Serial, "am", "force-stop", UIA2ServerPackage); err != nil {
		return nil, nil, err
	}
	if _, err := s.ADB.Shell(ctx, s.Serial, "am", "force-stop", UIA2TestPackage); err != nil {
		return nil, nil, err
	}

	instrument := s.instrument
	if instrument == nil {
		instrument = s.startInstrumentation
	}
	var instrOut syncBuffer
	instrDone, killInstr, err := instrument(s.Serial, &instrOut)
	if err != nil {
		return nil, nil, errcode.Wrap(errcode.DriverError, "start UIA2 instrumentation", err)
	}

	cl := &uia2Cleanup{adb: s.ADB, serial: s.Serial, killInstr: killInstr}

	port, err := s.ADB.ForwardAny(ctx, s.Serial, fmt.Sprintf("tcp:%d", UIA2DevicePort))
	if err != nil {
		return nil, nil, errors.Join(err, cl.run())
	}
	cl.localSpec = fmt.Sprintf("tcp:%d", port)

	client := &UIA2{
		BaseURL:   fmt.Sprintf("http://127.0.0.1:%d/wd/hub", port),
		Transport: s.transport,
	}
	client.DeviceGone = deviceGoneCheck(s.ADB, s.Serial)
	cl.client = client

	if err := waitUIA2Ready(ctx, client, instrDone, &instrOut); err != nil {
		return nil, nil, errors.Join(err, cl.run())
	}

	caps := map[string]any{
		"platformName":          "Android",
		"appium:automationName": "UiAutomator2",
	}
	if err := client.CreateSession(ctx, caps); err != nil {
		return nil, nil, errors.Join(err, cl.run())
	}

	return client, func(context.Context) error { return cl.run() }, nil
}

const uia2CleanupTimeout = 10 * time.Second

// uia2Cleanup tears down what Start set up. Each step is done at most once successfully; failed forward removal
// stays pending so a later call retries it.
type uia2Cleanup struct {
	mu        sync.Mutex
	adb       *ADB
	serial    string
	client    *UIA2
	localSpec string
	killInstr func()

	sessionDone bool
	forwardDone bool
	instrDone   bool
}

func (c *uia2Cleanup) run() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), uia2CleanupTimeout)
	defer cancel()
	var errs []error
	if !c.sessionDone {
		if c.client != nil && c.client.SessionID != "" {
			delCtx, delCancel := context.WithTimeout(ctx, 5*time.Second)
			if err := c.client.DeleteSession(delCtx); err != nil {
				errs = append(errs, err)
			}
			delCancel()
		}
		c.sessionDone = true // best effort: killing the instrumentation ends the session too
	}
	if !c.forwardDone {
		if c.localSpec == "" {
			c.forwardDone = true
		} else {
			err := c.adb.RemoveForward(ctx, c.serial, c.localSpec)
			switch {
			case err == nil:
				c.forwardDone = true
			case errcode.CodeOf(err) == errcode.PolicyDenied:
				c.forwardDone = true // no longer ours (replaced or already released): nothing left to remove
				errs = append(errs, err)
			default:
				errs = append(errs, err)
			}
		}
	}
	if !c.instrDone {
		if c.killInstr != nil {
			c.killInstr()
		}
		c.instrDone = true
	}
	return errors.Join(errs...)
}

// startInstrumentation runs "am instrument -w" for the UIA2 runner in the background.
func (s *UIA2Server) startInstrumentation(serial string, out io.Writer) (<-chan error, func(), error) {
	instrCtx, instrCancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(
		instrCtx,
		s.ADB.Path,
		"-s", serial,
		"shell", "am", "instrument", "-w", "-e", "disableAnalytics", "true", UIA2Runner,
	)
	cmd.Stdout = out
	cmd.Stderr = out
	if err := cmd.Start(); err != nil {
		instrCancel()
		return nil, nil, err
	}
	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()
	kill := func() {
		instrCancel()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	}
	return done, kill, nil
}

// syncBuffer is a bytes.Buffer safe for the instrumentation writer and the readiness reader.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func waitUIA2Ready(ctx context.Context, client *UIA2, instrDone <-chan error, instrOut *syncBuffer) error {
	deadline := time.NewTimer(uia2ReadyTimeout)
	defer deadline.Stop()
	ticker := time.NewTicker(uia2PollInterval)
	defer ticker.Stop()

	var lastErr error
	for {
		pollCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		err := client.Status(pollCtx)
		cancel()
		if err == nil {
			return nil
		}
		lastErr = err

		select {
		case waitErr := <-instrDone:
			detail := strings.TrimSpace(instrOut.String())
			if detail != "" {
				return errcode.Wrap(errcode.DriverError, fmt.Sprintf("UIA2 instrumentation exited early: %s", detail), waitErr)
			}
			return errcode.Wrap(errcode.DriverError, "UIA2 instrumentation exited early", waitErr)
		case <-ctx.Done():
			return errcode.Wrap(errcode.ActionTimeout, "context cancelled while waiting for UIA2", ctx.Err())
		case <-deadline.C:
			return errcode.Wrap(errcode.ActionTimeout, fmt.Sprintf("UIA2 server not ready after %s", uia2ReadyTimeout), lastErr)
		case <-ticker.C:
		}
	}
}

const deviceGoneTimeout = 3 * time.Second

// deviceGoneCheck returns the error that names a device adb no longer reports as connected, or nil while it is.
func deviceGoneCheck(adb *ADB, serial string) func(context.Context, error) error {
	return func(ctx context.Context, cause error) error {
		cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), deviceGoneTimeout)
		defer cancel()
		state, err := adb.GetState(cctx, serial)
		if err == nil && state == "device" {
			return nil
		}
		if err != nil {
			// Only adb saying so means the device is gone; a timeout or an adb server restart says nothing.
			msg := strings.ToLower(err.Error())
			if !strings.Contains(msg, "not found") && !strings.Contains(msg, "offline") {
				return nil
			}
		}
		return errcode.Wrap(errcode.PrerequisiteMissing,
			fmt.Sprintf("device %s is no longer connected (the emulator may have closed or crashed); start it again with `fahis device start <avd>`, then start a new session", serial),
			errors.Join(driver.ErrDeviceGone, err))
	}
}
