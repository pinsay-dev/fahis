package android

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func makeCachedUIA2Lock(t *testing.T, cacheDir string) buildinfo.Lock {
	t.Helper()
	srvBytes := []byte("fake-uia2-server-apk")
	testBytes := []byte("fake-uia2-test-apk")
	srvSum := sha256.Sum256(srvBytes)
	testSum := sha256.Sum256(testBytes)

	dir := filepath.Join(cacheDir, "uia2", "v10.6.6")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "appium-uiautomator2-server-v10.6.6.apk"), srvBytes, 0o600); err != nil {
		t.Fatalf("WriteFile server: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "appium-uiautomator2-server-debug-androidTest.apk"), testBytes, 0o600); err != nil {
		t.Fatalf("WriteFile test: %v", err)
	}

	return buildinfo.Lock{
		SchemaVersion:  1,
		UnicodeVersion: "17.0.0",
		Components: []buildinfo.Component{
			{
				Name:     "appium-uiautomator2-server",
				Version:  "v10.6.6",
				Artifact: "appium-uiautomator2-server-v10.6.6.apk",
				URL:      "https://github.com/appium/appium-uiautomator2-server/releases/download/v10.6.6/appium-uiautomator2-server-v10.6.6.apk",
				SHA256:   hex.EncodeToString(srvSum[:]),
				Size:     int64(len(srvBytes)),
				License:  "Apache-2.0",
				Policy:   "redistributable",
			},
			{
				Name:     "appium-uiautomator2-server-test",
				Version:  "v10.6.6",
				Artifact: "appium-uiautomator2-server-debug-androidTest.apk",
				URL:      "https://github.com/appium/appium-uiautomator2-server/releases/download/v10.6.6/appium-uiautomator2-server-debug-androidTest.apk",
				SHA256:   hex.EncodeToString(testSum[:]),
				Size:     int64(len(testBytes)),
				License:  "Apache-2.0",
				Policy:   "redistributable",
			},
		},
	}
}

var (
	fakeServerAPK = []byte("fake-uia2-server-apk")
	fakeTestAPK   = []byte("fake-uia2-test-apk")
)

func newInstallServer(t *testing.T, dev *fakeDevice) *UIA2Server {
	t.Helper()
	cacheDir := t.TempDir()
	return &UIA2Server{
		ADB:      NewADB("adb", dev),
		Serial:   "emulator-5556",
		Lock:     makeCachedUIA2Lock(t, cacheDir),
		CacheDir: cacheDir,
		HTTP:     apkServingClient(fakeAPKBodies),
	}
}

func isInstall(c []string) bool { return len(c) >= 3 && c[2] == "install" }

func isExecOut(c []string) bool { return len(c) >= 3 && c[2] == "exec-out" }

func isUninstall(c []string) bool { return len(c) >= 3 && c[2] == "uninstall" }

const newerServerDumpsys = "Packages:\n  Package [io.appium.uiautomator2.server] (abc):\n    versionCode=285 minSdk=21 targetSdk=34\n    versionName=10.7.6\n"

// firstIndex is the index of the first call matching pred, or -1.
func firstIndex(calls [][]string, pred func([]string) bool) int {
	for i, c := range calls {
		if pred(c) {
			return i
		}
	}
	return -1
}

func TestEnsureInstalledSkipsWhenBytesMatch(t *testing.T) {
	dev := newFakeDevice()
	dev.sha256Mode = "fail" // no usable sha256sum: the bytes are streamed and hashed on the host
	dev.installed[UIA2ServerPackage] = fakeServerAPK
	dev.installed[UIA2TestPackage] = fakeTestAPK
	srv := newInstallServer(t, dev)
	notes, err := srv.EnsureInstalled(context.Background())
	if err != nil {
		t.Fatalf("EnsureInstalled: %v", err)
	}
	if len(notes) != 0 {
		t.Fatalf("notes = %q, want none", notes)
	}
	if len(dev.uninstalls) != 0 {
		t.Fatalf("uninstalls = %v, want none", dev.uninstalls)
	}
	if n := dev.countCalls(isInstall); n != 0 {
		t.Fatalf("installs = %d, want 0: %v", n, dev.snapshot())
	}
	want := []string{"-s", "emulator-5556", "exec-out", "cat '/data/app/~~x==/io.appium.uiautomator2.server-y==/base.apk'"}
	found := false
	for _, c := range dev.snapshot() {
		found = found || reflect.DeepEqual(c, want)
	}
	if !found {
		t.Fatalf("expected exec-out cat of the pm path, calls %v", dev.snapshot())
	}
}

func TestUIA2InstalledMatchesDeviceHash(t *testing.T) {
	dev := newFakeDevice()
	dev.installed[UIA2ServerPackage] = fakeServerAPK
	dev.installed[UIA2TestPackage] = fakeTestAPK
	ok, err := newInstallServer(t, dev).Installed(context.Background())
	if err != nil || !ok {
		t.Fatalf("Installed = %v, %v; want true, nil", ok, err)
	}
	if n := dev.countCalls(isExecOut); n != 0 {
		t.Fatalf("exec-out calls = %d, want 0: %v", n, dev.snapshot())
	}
}

func TestUIA2InstalledMatchesDeviceHashMismatch(t *testing.T) {
	dev := newFakeDevice()
	dev.installed[UIA2ServerPackage] = []byte("some-other-server-apk")
	dev.installed[UIA2TestPackage] = fakeTestAPK
	ok, err := newInstallServer(t, dev).Installed(context.Background())
	if err != nil || ok {
		t.Fatalf("Installed = %v, %v; want false, nil", ok, err)
	}
	if n := dev.countCalls(isExecOut); n != 0 {
		t.Fatalf("exec-out calls = %d, want 0: %v", n, dev.snapshot())
	}
}

func TestUIA2InstalledMatchesFallsBackToStream(t *testing.T) {
	for _, mode := range []string{"fail", "garbage"} {
		t.Run(mode, func(t *testing.T) {
			dev := newFakeDevice()
			dev.sha256Mode = mode
			dev.installed[UIA2ServerPackage] = fakeServerAPK
			dev.installed[UIA2TestPackage] = fakeTestAPK
			ok, err := newInstallServer(t, dev).Installed(context.Background())
			if err != nil || !ok {
				t.Fatalf("Installed = %v, %v; want true, nil", ok, err)
			}
			if n := dev.countCalls(isExecOut); n != 2 {
				t.Fatalf("exec-out calls = %d, want 2: %v", n, dev.snapshot())
			}
		})
	}
}

func TestUIA2InstalledMatchesDeviceHashTimeout(t *testing.T) {
	dev := newFakeDevice()
	dev.sha256Mode = "timeout"
	dev.installed[UIA2ServerPackage] = fakeServerAPK
	dev.installed[UIA2TestPackage] = fakeTestAPK
	_, err := newInstallServer(t, dev).Installed(context.Background())
	if errcode.CodeOf(err) != errcode.ActionTimeout {
		t.Fatalf("code = %v, want ACTION_TIMEOUT (err=%v)", errcode.CodeOf(err), err)
	}
	if n := dev.countCalls(isExecOut); n != 0 {
		t.Fatalf("exec-out calls = %d, want 0", n)
	}
}

func TestEnsureInstalledInstallsBothWhenMissing(t *testing.T) {
	dev := newFakeDevice()
	srv := newInstallServer(t, dev)
	notes, err := srv.EnsureInstalled(context.Background())
	if err != nil {
		t.Fatalf("EnsureInstalled: %v", err)
	}
	if len(notes) != 0 {
		t.Fatalf("notes = %q, want none", notes)
	}
	if len(dev.uninstalls) != 0 {
		t.Fatalf("uninstalls = %v, want none", dev.uninstalls)
	}
	if len(dev.installs) != 2 {
		t.Fatalf("install calls = %d, want 2: %v", len(dev.installs), dev.installs)
	}
	if !strings.HasSuffix(dev.installs[0], "appium-uiautomator2-server-v10.6.6.apk") || !strings.HasSuffix(dev.installs[1], "appium-uiautomator2-server-debug-androidTest.apk") {
		t.Fatalf("install order = %v, want server then test", dev.installs)
	}
	for _, c := range dev.snapshot() {
		if isInstall(c) && !argsHave(c, "install", "-r", "-g") {
			t.Fatalf("install argv %q, want install -r -g", c)
		}
	}
}

// Finding 9: an old or different test APK reports no versionName; presence alone must not count as the locked one.
func TestEnsureInstalledReplacesWrongUnversionedTestAPK(t *testing.T) {
	dev := newFakeDevice()
	dev.installed[UIA2ServerPackage] = fakeServerAPK
	dev.installed[UIA2TestPackage] = []byte("some-other-test-apk-release")
	dev.dumpsys[UIA2ServerPackage] = "Packages:\n  Package [io.appium.uiautomator2.server] (abc):\n    versionName=10.6.6\n"
	dev.dumpsys[UIA2TestPackage] = "Packages:\n  Package [io.appium.uiautomator2.server.test] (def):\n    versionName=null\n"
	srv := newInstallServer(t, dev)
	if _, err := srv.EnsureInstalled(context.Background()); err != nil {
		t.Fatalf("EnsureInstalled: %v", err)
	}
	if string(dev.installed[UIA2TestPackage]) != string(fakeTestAPK) {
		t.Fatalf("test APK not replaced by the locked artifact: %q", dev.installed[UIA2TestPackage])
	}
}

// Finding 9: different bytes (e.g. another signer) advertising the locked versionName are replaced.
func TestEnsureInstalledReplacesWrongBytesWithMatchingVersion(t *testing.T) {
	dev := newFakeDevice()
	dev.installed[UIA2ServerPackage] = []byte("rebuilt-server-signed-by-someone-else")
	dev.installed[UIA2TestPackage] = fakeTestAPK
	dev.dumpsys[UIA2ServerPackage] = "Packages:\n  Package [io.appium.uiautomator2.server] (abc):\n    versionName=10.6.6\n"
	dev.dumpsys[UIA2TestPackage] = "Packages:\n  Package [io.appium.uiautomator2.server.test] (def):\n    versionName=null\n"
	srv := newInstallServer(t, dev)
	if _, err := srv.EnsureInstalled(context.Background()); err != nil {
		t.Fatalf("EnsureInstalled: %v", err)
	}
	if string(dev.installed[UIA2ServerPackage]) != string(fakeServerAPK) {
		t.Fatalf("server APK not replaced by the locked artifact: %q", dev.installed[UIA2ServerPackage])
	}
}

// Finding 9: when the reinstall does not take effect, EnsureInstalled fails instead of trusting the device.
func TestEnsureInstalledFailsWhenStillMismatched(t *testing.T) {
	dev := newFakeDevice()
	dev.ignoreInst = true
	dev.installed[UIA2ServerPackage] = []byte("wrong")
	dev.installed[UIA2TestPackage] = fakeTestAPK
	srv := newInstallServer(t, dev)
	_, err := srv.EnsureInstalled(context.Background())
	if errcode.CodeOf(err) != errcode.DriverError {
		t.Fatalf("code = %v, want DRIVER_ERROR (err=%v)", errcode.CodeOf(err), err)
	}
}

// The TV round's case: a newer helper (v10.7.6, versionCode 285) is installed and "adb install -r" cannot replace
// it (INSTALL_FAILED_VERSION_DOWNGRADE). EnsureInstalled uninstalls it, test package first, then installs the pinned
// one and says what it replaced.
func TestEnsureInstalledReplacesNewerHelper(t *testing.T) {
	dev := newFakeDevice()
	dev.installed[UIA2ServerPackage] = []byte("some-other-server-apk")
	dev.installed[UIA2TestPackage] = []byte("some-other-test-apk")
	dev.dumpsys[UIA2ServerPackage] = newerServerDumpsys
	dev.blockReplace[UIA2ServerPackage] = "INSTALL_FAILED_VERSION_DOWNGRADE: Update version code 278 is older than current 285"
	dev.blockReplace[UIA2TestPackage] = "INSTALL_FAILED_VERSION_DOWNGRADE: Update version code 278 is older than current 285"
	srv := newInstallServer(t, dev)
	notes, err := srv.EnsureInstalled(context.Background())
	if err != nil {
		t.Fatalf("EnsureInstalled: %v", err)
	}
	if string(dev.installed[UIA2ServerPackage]) != string(fakeServerAPK) || string(dev.installed[UIA2TestPackage]) != string(fakeTestAPK) {
		t.Fatalf("installed helper = %q, %q; want the locked artifacts", dev.installed[UIA2ServerPackage], dev.installed[UIA2TestPackage])
	}
	if want := []string{UIA2TestPackage, UIA2ServerPackage}; !reflect.DeepEqual(dev.uninstalls, want) {
		t.Fatalf("uninstalls = %v, want %v", dev.uninstalls, want)
	}
	calls := dev.snapshot()
	firstInstall := firstIndex(calls, isInstall)
	lastUninstall := -1
	for i, c := range calls {
		if isUninstall(c) {
			lastUninstall = i
		}
	}
	if firstInstall < 0 || lastUninstall < 0 || lastUninstall >= firstInstall {
		t.Fatalf("last uninstall at %d, first install at %d; want every uninstall first, calls %v", lastUninstall, firstInstall, calls)
	}
	if len(notes) != 2 {
		t.Fatalf("notes = %q, want 2", notes)
	}
	if !strings.Contains(notes[1], "io.appium.uiautomator2.server 10.7.6 (versionCode 285)") || !strings.Contains(notes[1], "the pinned v10.6.6") {
		t.Fatalf("notes[1] = %q, want the server's installed version and the pinned one", notes[1])
	}
	if !strings.Contains(notes[0], "io.appium.uiautomator2.server.test") {
		t.Fatalf("notes[0] = %q, want the test package", notes[0])
	}
}

// A helper signed by another key cannot be updated in place (INSTALL_FAILED_UPDATE_INCOMPATIBLE): it is uninstalled
// first; the matching test package is left alone.
func TestEnsureInstalledReplacesOtherSignerHelper(t *testing.T) {
	dev := newFakeDevice()
	dev.installed[UIA2ServerPackage] = []byte("some-other-server-apk")
	dev.installed[UIA2TestPackage] = fakeTestAPK
	dev.blockReplace[UIA2ServerPackage] = "INSTALL_FAILED_UPDATE_INCOMPATIBLE: Package io.appium.uiautomator2.server signatures do not match"
	srv := newInstallServer(t, dev)
	notes, err := srv.EnsureInstalled(context.Background())
	if err != nil {
		t.Fatalf("EnsureInstalled: %v", err)
	}
	if want := []string{UIA2ServerPackage}; !reflect.DeepEqual(dev.uninstalls, want) {
		t.Fatalf("uninstalls = %v, want %v", dev.uninstalls, want)
	}
	if len(notes) != 1 {
		t.Fatalf("notes = %q, want one", notes)
	}
	if string(dev.installed[UIA2ServerPackage]) != string(fakeServerAPK) {
		t.Fatalf("server APK not replaced by the locked artifact: %q", dev.installed[UIA2ServerPackage])
	}
}

// An older helper is replaced the same way, and its note carries the older version.
func TestEnsureInstalledReplacesOlderHelper(t *testing.T) {
	dev := newFakeDevice()
	dev.installed[UIA2ServerPackage] = []byte("some-older-server-apk")
	dev.installed[UIA2TestPackage] = []byte("some-older-test-apk")
	dev.dumpsys[UIA2ServerPackage] = "Packages:\n  Package [io.appium.uiautomator2.server] (abc):\n    versionCode=270 minSdk=21 targetSdk=34\n    versionName=10.5.0\n"
	srv := newInstallServer(t, dev)
	notes, err := srv.EnsureInstalled(context.Background())
	if err != nil {
		t.Fatalf("EnsureInstalled: %v", err)
	}
	if len(dev.uninstalls) != 2 {
		t.Fatalf("uninstalls = %v, want 2", dev.uninstalls)
	}
	if len(notes) != 2 || !strings.Contains(notes[1], "10.5.0 (versionCode 270)") {
		t.Fatalf("notes = %q, want notes[1] with 10.5.0 (versionCode 270)", notes)
	}
}

// Only the two helper packages are ever uninstalled, and only on the session's serial.
func TestEnsureInstalledUninstallOnlyHelperPackagesOnSerial(t *testing.T) {
	dev := newFakeDevice()
	dev.installed[UIA2ServerPackage] = []byte("some-other-server-apk")
	dev.installed[UIA2TestPackage] = []byte("some-other-test-apk")
	dev.dumpsys[UIA2ServerPackage] = newerServerDumpsys
	dev.blockReplace[UIA2ServerPackage] = "INSTALL_FAILED_VERSION_DOWNGRADE: Update version code 278 is older than current 285"
	dev.blockReplace[UIA2TestPackage] = "INSTALL_FAILED_VERSION_DOWNGRADE: Update version code 278 is older than current 285"
	srv := newInstallServer(t, dev)
	if _, err := srv.EnsureInstalled(context.Background()); err != nil {
		t.Fatalf("EnsureInstalled: %v", err)
	}
	want := [][]string{
		{"-s", "emulator-5556", "uninstall", UIA2TestPackage},
		{"-s", "emulator-5556", "uninstall", UIA2ServerPackage},
	}
	var uninstalls [][]string
	for _, c := range dev.snapshot() {
		if isUninstall(c) {
			uninstalls = append(uninstalls, c)
		}
	}
	if len(uninstalls) != 2 {
		t.Fatalf("uninstall calls = %d, want 2: %v", len(uninstalls), uninstalls)
	}
	for _, c := range uninstalls {
		if !reflect.DeepEqual(c, want[0]) && !reflect.DeepEqual(c, want[1]) {
			t.Fatalf("uninstall argv %q, want %q or %q", c, want[0], want[1])
		}
	}
}

// An uninstall that fails is DRIVER_ERROR naming the package, and nothing is installed after it.
func TestEnsureInstalledUninstallFailureStopsBeforeInstall(t *testing.T) {
	dev := newFakeDevice()
	dev.installed[UIA2ServerPackage] = []byte("some-other-server-apk")
	dev.installed[UIA2TestPackage] = fakeTestAPK
	dev.uninstallOut = "Failure [DELETE_FAILED_INTERNAL_ERROR]\n"
	srv := newInstallServer(t, dev)
	_, err := srv.EnsureInstalled(context.Background())
	if errcode.CodeOf(err) != errcode.DriverError {
		t.Fatalf("code = %v, want DRIVER_ERROR (err=%v)", errcode.CodeOf(err), err)
	}
	if err == nil || !strings.Contains(err.Error(), "io.appium.uiautomator2.server") {
		t.Fatalf("err = %v, want it to name the package", err)
	}
	if len(dev.installs) != 0 {
		t.Fatalf("install calls = %d, want 0: %v", len(dev.installs), dev.installs)
	}
}

// An uninstall that runs into the deadline keeps ACTION_TIMEOUT (D4) and installs nothing.
func TestEnsureInstalledUninstallTimeoutStaysActionTimeout(t *testing.T) {
	dev := newFakeDevice()
	dev.installed[UIA2ServerPackage] = []byte("some-other-server-apk")
	dev.installed[UIA2TestPackage] = fakeTestAPK
	dev.uninstallErr = context.DeadlineExceeded
	srv := newInstallServer(t, dev)
	_, err := srv.EnsureInstalled(context.Background())
	if errcode.CodeOf(err) != errcode.ActionTimeout {
		t.Fatalf("code = %v, want ACTION_TIMEOUT (err=%v)", errcode.CodeOf(err), err)
	}
	if len(dev.installs) != 0 {
		t.Fatalf("install calls = %d, want 0: %v", len(dev.installs), dev.installs)
	}
}

// An uninstall that exits non-zero (the package vanished, or a system copy) is DRIVER_ERROR naming the package
// and the system-image hint, and installs nothing.
func TestEnsureInstalledUninstallNonZeroExitStopsBeforeInstall(t *testing.T) {
	dev := newFakeDevice()
	dev.installed[UIA2ServerPackage] = []byte("some-other-server-apk")
	dev.installed[UIA2TestPackage] = fakeTestAPK
	dev.dumpsys[UIA2ServerPackage] = newerServerDumpsys
	dev.uninstallErr = errors.New("exit status 1")
	srv := newInstallServer(t, dev)
	_, err := srv.EnsureInstalled(context.Background())
	if errcode.CodeOf(err) != errcode.DriverError {
		t.Fatalf("code = %v, want DRIVER_ERROR (err=%v)", errcode.CodeOf(err), err)
	}
	for _, want := range []string{"io.appium.uiautomator2.server 10.7.6 (versionCode 285)", "system image"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("err = %v, want it to contain %q", err, want)
		}
	}
	if len(dev.installs) != 0 {
		t.Fatalf("install calls = %d, want 0: %v", len(dev.installs), dev.installs)
	}
}

// The locked APKs are downloaded and verified before anything on the device changes.
func TestEnsureInstalledDownloadFailureLeavesDevice(t *testing.T) {
	dev := newFakeDevice()
	dev.installed[UIA2ServerPackage] = []byte("some-other-server-apk")
	dev.installed[UIA2TestPackage] = []byte("some-other-test-apk")
	srv := newInstallServer(t, dev)
	if err := os.RemoveAll(filepath.Join(srv.CacheDir, "uia2")); err != nil {
		t.Fatalf("RemoveAll: %v", err)
	}
	srv.HTTP = apkServingClient(map[string][]byte{}) // every URL 404
	if _, err := srv.EnsureInstalled(context.Background()); err == nil {
		t.Fatal("EnsureInstalled succeeded without the locked APKs")
	}
	if n := dev.countCalls(isUninstall); n != 0 {
		t.Fatalf("uninstall calls = %d, want 0: %v", n, dev.snapshot())
	}
	if len(dev.installs) != 0 {
		t.Fatalf("install calls = %d, want 0: %v", len(dev.installs), dev.installs)
	}
}

// Read-only sessions never install or uninstall (SPEC 10.6).
func TestUIA2InstalledNeverUninstalls(t *testing.T) {
	dev := newFakeDevice()
	dev.installed[UIA2ServerPackage] = []byte("some-other-server-apk")
	dev.installed[UIA2TestPackage] = fakeTestAPK
	ok, err := newInstallServer(t, dev).Installed(context.Background())
	if err != nil || ok {
		t.Fatalf("Installed = %v, %v; want false, nil", ok, err)
	}
	if n := dev.countCalls(isUninstall); n != 0 {
		t.Fatalf("uninstall calls = %d, want 0: %v", n, dev.snapshot())
	}
	if n := dev.countCalls(isInstall); n != 0 {
		t.Fatalf("install calls = %d, want 0: %v", n, dev.snapshot())
	}
}

// The note's version wording from "dumpsys package"; anything odd counts as missing, never an error.
func TestInstalledVersionWording(t *testing.T) {
	tests := []struct {
		name    string
		dumpsys string
		want    string
	}{
		{name: "both", dumpsys: newerServerDumpsys, want: "10.7.6 (versionCode 285)"},
		{name: "name only", dumpsys: "Packages:\n    versionName=10.7.6\n", want: "10.7.6"},
		{name: "code only", dumpsys: "Packages:\n    versionCode=285 minSdk=21\n", want: "versionCode 285"},
		{name: "null name", dumpsys: "Packages:\n    versionName=null\n", want: "unknown version"},
		{name: "odd name", dumpsys: "Packages:\n    versionName=1.0;rm\n", want: "unknown version"},
		{name: "empty", dumpsys: "", want: "unknown version"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dev := newFakeDevice()
			dev.installed[UIA2ServerPackage] = []byte("some-other-server-apk")
			dev.dumpsys[UIA2ServerPackage] = tc.dumpsys
			srv := newInstallServer(t, dev)
			if got := srv.installedVersion(context.Background(), UIA2ServerPackage); got != tc.want {
				t.Fatalf("installedVersion = %q, want %q", got, tc.want)
			}
		})
	}
}

type apkRoundTrip func(*http.Request) (*http.Response, error)

func (f apkRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// apkServingClient serves the fake APK bytes for any URL whose path ends in an artifact name, without sockets.
func apkServingClient(bodies map[string][]byte) *http.Client {
	return &http.Client{Transport: apkRoundTrip(func(r *http.Request) (*http.Response, error) {
		for name, b := range bodies {
			if strings.HasSuffix(r.URL.Path, "/"+name) {
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(b)), Header: http.Header{}, Request: r}, nil
			}
		}
		return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}, Request: r}, nil
	})}
}

var fakeAPKBodies = map[string][]byte{
	"appium-uiautomator2-server-v10.6.6.apk":           []byte("fake-uia2-server-apk"),
	"appium-uiautomator2-server-debug-androidTest.apk": []byte("fake-uia2-test-apk"),
}

// Finding 3: a hand-built lock whose version climbs out of CacheDir is refused, and nothing is written outside.
func TestEnsureAPKsRejectsVersionTraversal(t *testing.T) {
	tmp := t.TempDir()
	cacheDir := filepath.Join(tmp, "a", "b", "cache")
	lock := makeCachedUIA2Lock(t, filepath.Join(tmp, "seed"))
	for i := range lock.Components {
		lock.Components[i].Version = "../../outside"
	}
	srv := &UIA2Server{Lock: lock, CacheDir: cacheDir, HTTP: apkServingClient(fakeAPKBodies)}
	_, _, err := srv.EnsureAPKs(context.Background())
	if errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("code = %v, want INVALID_INPUT (err=%v)", errcode.CodeOf(err), err)
	}
	if _, err := os.Stat(filepath.Join(tmp, "a", "outside")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("artifacts escaped CacheDir: stat err = %v", err)
	}
}

// Finding 3: a symlinked directory inside CacheDir is refused, and nothing is written through it.
func TestEnsureAPKsRejectsParentSymlink(t *testing.T) {
	tmp := t.TempDir()
	cacheDir := filepath.Join(tmp, "cache")
	outside := filepath.Join(tmp, "outside")
	for _, d := range []string{cacheDir, outside} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(cacheDir, "uia2")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	srv := &UIA2Server{Lock: makeCachedUIA2Lock(t, filepath.Join(tmp, "seed")), CacheDir: cacheDir, HTTP: apkServingClient(fakeAPKBodies)}
	_, _, err := srv.EnsureAPKs(context.Background())
	if errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Fatalf("code = %v, want POLICY_DENIED (err=%v)", errcode.CodeOf(err), err)
	}
	entries, _ := os.ReadDir(outside)
	if len(entries) != 0 {
		t.Fatalf("wrote %d entries through the symlinked directory", len(entries))
	}
}

func TestEnsureAPKsDownloadsIntoCache(t *testing.T) {
	tmp := t.TempDir()
	cacheDir := filepath.Join(tmp, "cache")
	srv := &UIA2Server{Lock: makeCachedUIA2Lock(t, filepath.Join(tmp, "seed")), CacheDir: cacheDir, HTTP: apkServingClient(fakeAPKBodies)}
	server, test, err := srv.EnsureAPKs(context.Background())
	if err != nil {
		t.Fatalf("EnsureAPKs: %v", err)
	}
	for _, p := range []string{server, test} {
		if !strings.HasPrefix(p, filepath.Join(cacheDir, "uia2", "v10.6.6")+string(filepath.Separator)) {
			t.Fatalf("artifact %s outside the versioned cache dir", p)
		}
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("stat %s: %v", p, err)
		}
	}
}
