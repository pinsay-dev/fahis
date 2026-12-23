package target

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/driver/android"
)

// cacheFakeHelperAPKs puts fake UIA2 helper APKs in o's cache and returns o's lock with their digests and sizes, so
// EnsureAPKs needs no network.
func cacheFakeHelperAPKs(t *testing.T, o Options) buildinfo.Lock {
	t.Helper()
	lock := o.Lock
	comps := append(lock.Components[:0:0], lock.Components...)
	for i, c := range comps {
		if c.Name != "appium-uiautomator2-server" && c.Name != "appium-uiautomator2-server-test" {
			continue
		}
		body := []byte("fake-" + c.Name)
		sum := sha256.Sum256(body)
		comps[i].SHA256, comps[i].Size = hex.EncodeToString(sum[:]), int64(len(body))
		dir := filepath.Join(o.Home, "cache", "uia2", c.Version)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, c.Artifact), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	lock.Components = comps
	return lock
}

// A server helper of another version on the device: Open uninstalls it (version read first), installs the pinned
// one, and the driver's note is in Opened.Warnings.
func TestOpenReportsReplacedHelperInWarnings(t *testing.T) {
	r := devRunnerFor(t)
	a, o := devOpener(t, r)
	// devRunner (r.lock) answers sha256sum with the fake APKs' digests once they are installed.
	o.Lock = cacheFakeHelperAPKs(t, o)
	r.lock = o.Lock

	var mu sync.Mutex
	serverInstalled := false
	r.hook = func(cmd string) (bool, []byte, error) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case cmd == "shell sha256sum "+devSrvPath && !serverInstalled:
			return true, []byte(strings.Repeat("0", 64) + "  " + devSrvPath + "\n"), nil
		case cmd == "shell dumpsys package "+android.UIA2ServerPackage:
			return true, []byte("Packages:\n  Package [io.appium.uiautomator2.server] (abc):\n    versionCode=285 minSdk=21 targetSdk=34\n    versionName=10.7.6\n"), nil
		case cmd == "uninstall "+android.UIA2ServerPackage:
			return true, []byte("Success\n"), nil
		case strings.HasPrefix(cmd, "install -r ") && strings.Contains(cmd, "appium-uiautomator2-server-v"):
			serverInstalled = true
		}
		return false, nil, nil
	}
	opened, err := a.Open(context.Background(), o)
	if err != nil {
		t.Fatalf("Open: %v\ncalls: %q", err, r.snapshot())
	}
	defer func() { _ = opened.Session.Close(context.Background()) }()
	found := false
	for _, w := range opened.Warnings {
		if strings.Contains(w, "replaced the automation helper io.appium.uiautomator2.server 10.7.6 (versionCode 285)") {
			found = true
		}
	}
	if !found {
		t.Fatalf("Opened.Warnings = %q, want the replaced-helper note", opened.Warnings)
	}
	requireOrder(t, r, "UIA2 replace", "shell dumpsys package "+android.UIA2ServerPackage, "uninstall "+android.UIA2ServerPackage, "install -r -g ", "appium-uiautomator2-server-v")
}
