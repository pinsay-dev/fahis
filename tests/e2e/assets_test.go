package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func noSource() (string, bool) { return "", false }

func TestIMEAPKPathRelocatedRootNeedsNoSourceTreeOrDevice(t *testing.T) {
	dir := t.TempDir()
	apk := filepath.Join(dir, "fahis-ime.apk")
	if err := os.WriteFile(apk, []byte("apk"), 0o600); err != nil {
		t.Fatal(err)
	}
	// PATH has no adb: nothing here may reach a device.
	t.Setenv("PATH", t.TempDir())
	got, err := IMEAPKPath(func(k string) string {
		if k == AssetsEnv {
			return dir
		}
		return ""
	}, func() (string, bool) {
		t.Fatal("source root consulted although FAHIS_E2E_ASSETS is set")
		return "", false
	})
	if err != nil || got != apk {
		t.Fatalf("IMEAPKPath = %q, %v; want %q", got, err, apk)
	}
}

func TestIMEAPKPathMissingAsset(t *testing.T) {
	env := func(string) string { return t.TempDir() }
	if _, err := IMEAPKPath(env, noSource); err == nil || !strings.Contains(err.Error(), "fahis-ime.apk") {
		t.Fatalf("missing asset not reported: %v", err)
	}
	if _, err := IMEAPKPath(func(string) string { return "" }, noSource); err == nil {
		t.Fatal("no source tree and no assets dir accepted")
	}
}

func TestIMEAPKPathSourceTreeFallback(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "android", "unicode-ime", "build")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "fahis-ime.apk"), []byte("apk"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := IMEAPKPath(func(string) string { return "" }, func() (string, bool) { return root, true })
	if err != nil || filepath.Dir(got) != dir {
		t.Fatalf("IMEAPKPath = %q, %v", got, err)
	}
}
