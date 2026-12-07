//go:build fixturecapture

package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/driver/android"
	"github.com/pinsay-dev/fahis/internal/testsupport/avdguard"
)

const dummyPassword = "Dummy-Passw0rd"

type captureStep struct {
	name     string
	pkg      string
	activity string
	taps     []string
	typeID   string
	typeText string
	waitID   string
	settle   time.Duration
}

var steps = []captureStep{
	{
		name:     "native_login_ar",
		pkg:      "dev.pinsay.fahis.demo.nativeapp",
		activity: ".MainActivity",
		waitID:   "dev.pinsay.fahis.demo.nativeapp:id/password",
		typeID:   "dev.pinsay.fahis.demo.nativeapp:id/password",
		typeText: dummyPassword,
		settle:   500 * time.Millisecond,
	},
	{
		name:     "native_login_en",
		pkg:      "dev.pinsay.fahis.demo.nativeapp",
		activity: ".MainActivity",
		taps:     []string{"dev.pinsay.fahis.demo.nativeapp:id/lang_toggle"},
		waitID:   "dev.pinsay.fahis.demo.nativeapp:id/password",
		typeID:   "dev.pinsay.fahis.demo.nativeapp:id/password",
		typeText: dummyPassword,
		settle:   500 * time.Millisecond,
	},
	{
		name:     "native_list_ar",
		pkg:      "dev.pinsay.fahis.demo.nativeapp",
		activity: ".MainActivity",
		taps:     []string{"dev.pinsay.fahis.demo.nativeapp:id/open_list"},
		waitID:   "dev.pinsay.fahis.demo.nativeapp:id/items",
		settle:   500 * time.Millisecond,
	},
	{
		name:     "native_webview_ar",
		pkg:      "dev.pinsay.fahis.demo.nativeapp",
		activity: ".MainActivity",
		taps:     []string{"dev.pinsay.fahis.demo.nativeapp:id/open_web"},
		waitID:   "dev.pinsay.fahis.demo.nativeapp:id/web",
		settle:   2 * time.Second,
	},
	{
		name:     "flutter_home_ar",
		pkg:      "dev.pinsay.fahis.demo",
		activity: ".MainActivity",
		waitID:   "nav-login",
		settle:   500 * time.Millisecond,
	},
	{
		name:     "flutter_login_ar",
		pkg:      "dev.pinsay.fahis.demo",
		activity: ".MainActivity",
		taps:     []string{"nav-login"},
		waitID:   "password",
		settle:   500 * time.Millisecond,
	},
	{
		name:     "flutter_login_en",
		pkg:      "dev.pinsay.fahis.demo",
		activity: ".MainActivity",
		taps:     []string{"lang-toggle", "nav-login"},
		waitID:   "password",
		settle:   500 * time.Millisecond,
	},
	{
		name:     "flutter_unicode_ar",
		pkg:      "dev.pinsay.fahis.demo",
		activity: ".MainActivity",
		taps:     []string{"nav-unicode"},
		waitID:   "unicode-input",
		settle:   500 * time.Millisecond,
	},
	{
		name:     "flutter_cards_ar",
		pkg:      "dev.pinsay.fahis.demo",
		activity: ".MainActivity",
		taps:     []string{"nav-cards"},
		waitID:   "card-1",
		settle:   500 * time.Millisecond,
	},
	{
		name:     "flutter_list_ar",
		pkg:      "dev.pinsay.fahis.demo",
		activity: ".MainActivity",
		taps:     []string{"nav-list"},
		waitID:   "long-list",
		settle:   500 * time.Millisecond,
	},
	{
		name:     "flutter_settings_changed_ids",
		pkg:      "dev.pinsay.fahis.demo",
		activity: ".MainActivity",
		taps:     []string{"nav-settings", "toggle-ids"},
		waitID:   "toggle-ids",
		settle:   500 * time.Millisecond,
	},
}

func main() {
	serial := flag.String("serial", os.Getenv("FAHIS_E2E_SERIAL"), "ADB device serial (e.g. emulator-5580)")
	outDir := flag.String("out", "testdata/android/real", "Output directory for captured XML files")
	flag.Parse()

	if strings.TrimSpace(*serial) == "" {
		*serial = "emulator-5580"
	}

	if err := run(*serial, *outDir); err != nil {
		fmt.Fprintf(os.Stderr, "fixturecapture: %v\n", err)
		os.Exit(1)
	}
}

func run(serial, outDir string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("UserHomeDir: %w", err)
	}
	adbPath, err := android.FindADB(os.Getenv, runtime.GOOS, home)
	if err != nil {
		return fmt.Errorf("FindADB: %w", err)
	}
	gctx, gcancel := context.WithTimeout(context.Background(), 20*time.Second)
	err = avdguard.Require(gctx, avdguard.ExecRun(adbPath), serial, "")
	gcancel()
	if err != nil {
		return err
	}
	lock, err := buildinfo.LoadLock(fahis.DriversLock)
	if err != nil {
		return fmt.Errorf("LoadLock: %w", err)
	}

	cacheDir, err := os.MkdirTemp("", "fahis-fixturecapture-*")
	if err != nil {
		return fmt.Errorf("MkdirTemp: %w", err)
	}
	defer os.RemoveAll(cacheDir)

	adb := android.NewADB(adbPath, nil)
	srv := &android.UIA2Server{
		ADB:      adb,
		Serial:   serial,
		Lock:     lock,
		CacheDir: cacheDir,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	if _, _, err := srv.EnsureAPKs(ctx); err != nil {
		return fmt.Errorf("EnsureAPKs: %w", err)
	}
	if _, err := srv.EnsureInstalled(ctx); err != nil {
		return fmt.Errorf("EnsureInstalled: %w", err)
	}

	uia2, stop, err := srv.Start(ctx)
	if err != nil {
		return fmt.Errorf("Start: %w", err)
	}
	defer func() {
		_ = stop(context.Background())
	}()

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return fmt.Errorf("MkdirAll(%s): %w", outDir, err)
	}

	for _, st := range steps {
		fmt.Printf("capturing %s...\n", st.name)
		if err := captureOne(ctx, adb, serial, uia2, outDir, st); err != nil {
			return fmt.Errorf("step %s: %w", st.name, err)
		}
	}
	fmt.Printf("captured %d fixtures to %s\n", len(steps), outDir)
	return nil
}

func captureOne(ctx context.Context, adb *android.ADB, serial string, uia2 *android.UIA2, outDir string, st captureStep) error {
	if _, err := adb.Shell(ctx, serial, "am", "force-stop", st.pkg); err != nil {
		return fmt.Errorf("force-stop %s: %w", st.pkg, err)
	}
	if _, err := adb.Shell(ctx, serial, "am", "start", "-W", "-n", st.pkg+"/"+st.activity); err != nil {
		return fmt.Errorf("start %s/%s: %w", st.pkg, st.activity, err)
	}

	for _, tapID := range st.taps {
		elemID, err := waitForElement(ctx, uia2, tapID, 15*time.Second)
		if err != nil {
			return fmt.Errorf("wait for tap target %q: %w", tapID, err)
		}
		if err := uia2.Click(ctx, elemID); err != nil {
			return fmt.Errorf("click %q: %w", tapID, err)
		}
		time.Sleep(400 * time.Millisecond)
	}

	if st.waitID != "" {
		if _, err := waitForElement(ctx, uia2, st.waitID, 15*time.Second); err != nil {
			return fmt.Errorf("wait for %q: %w", st.waitID, err)
		}
	}

	if st.typeID != "" {
		elemID, err := waitForElement(ctx, uia2, st.typeID, 15*time.Second)
		if err != nil {
			return fmt.Errorf("wait for type target %q: %w", st.typeID, err)
		}
		if err := uia2.Click(ctx, elemID); err != nil {
			return fmt.Errorf("focus %q: %w", st.typeID, err)
		}
		if err := uia2.SetText(ctx, elemID, st.typeText, true); err != nil {
			return fmt.Errorf("set text on %q: %w", st.typeID, err)
		}
	}

	if st.settle > 0 {
		time.Sleep(st.settle)
	}

	rc, err := uia2.Source(ctx)
	if err != nil {
		return fmt.Errorf("Source: %w", err)
	}
	data, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		return fmt.Errorf("ReadAll(Source): %w", err)
	}

	xmlStr := string(data)
	if !strings.HasPrefix(strings.TrimSpace(xmlStr), "<?xml") {
		return fmt.Errorf("unexpected non-XML source (len=%d)", len(data))
	}
	if strings.Contains(xmlStr, dummyPassword) {
		idx := strings.Index(xmlStr, dummyPassword)
		start := idx - 120
		if start < 0 {
			start = 0
		}
		end := idx + len(dummyPassword) + 120
		if end > len(xmlStr) {
			end = len(xmlStr)
		}
		snippet := strings.ReplaceAll(xmlStr[start:end], dummyPassword, "<LEAKED>")
		return fmt.Errorf("captured XML leaked dummy password %q near: %s", dummyPassword, snippet)
	}

	outPath := filepath.Join(outDir, st.name+".xml")
	if err := os.WriteFile(outPath, data, 0o644); err != nil {
		return fmt.Errorf("WriteFile(%s): %w", outPath, err)
	}
	return nil
}

func waitForElement(ctx context.Context, uia2 *android.UIA2, resourceID string, timeout time.Duration) (string, error) {
	using := "id"
	value := resourceID
	if !strings.Contains(resourceID, ":") {
		using = "xpath"
		value = fmt.Sprintf(`//*[@resource-id=%q]`, resourceID)
	}
	deadline := time.Now().Add(timeout)
	for {
		ids, err := uia2.FindElements(ctx, using, value)
		if err == nil && len(ids) > 0 {
			return ids[0], nil
		}
		if time.Now().After(deadline) {
			if err != nil {
				return "", fmt.Errorf("element %q not found within %s (last err: %w)", resourceID, timeout, err)
			}
			return "", fmt.Errorf("element %q not found within %s", resourceID, timeout)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}
