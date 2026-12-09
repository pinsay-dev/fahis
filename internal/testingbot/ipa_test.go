package testingbot_test

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/testingbot"
	"github.com/pinsay-dev/fahis/internal/testingbot/tbtest"
)

const xmlPlist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleName</key><string>Demo</string>
<key>UIDeviceFamily</key><array><integer>1</integer></array>
<key>CFBundleIdentifier</key>
<string>%s</string>
</dict></plist>`

func writeIPA(t *testing.T, files map[string]string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "app.ipa")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range files {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	return p
}

func TestReadIPABundleID(t *testing.T) {
	p := writeIPA(t, map[string]string{"Payload/Demo.app/Info.plist": strings.Replace(xmlPlist, "%s", testPkg, 1), "Payload/Demo.app/Demo": "x"})
	id, known, err := testingbot.ReadIPABundleID(p)
	if err != nil || !known || id != testPkg {
		t.Fatalf("got %q %v %v", id, known, err)
	}
	p = writeIPA(t, map[string]string{"Payload/Demo.app/Info.plist": "bplist00\x00\x01"})
	id, known, err = testingbot.ReadIPABundleID(p)
	if err != nil || known || id != "" {
		t.Fatalf("binary: got %q %v %v", id, known, err)
	}
}

func TestReadIPABundleIDErrors(t *testing.T) {
	const want = "not an iphoneos .ipa (no Payload/<name>.app/Info.plist)"
	plist := strings.Replace(xmlPlist, "%s", testPkg, 1)
	for name, files := range map[string]map[string]string{
		"no payload": {"Other/Info.plist": plist},
		"nested":     {"Payload/A.app/Frameworks/B.app/Info.plist": plist},
		"two apps":   {"Payload/A.app/Info.plist": plist, "Payload/B.app/Info.plist": plist},
	} {
		_, _, err := testingbot.ReadIPABundleID(writeIPA(t, files))
		if err == nil || err.Error() != want {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
	_, _, err := testingbot.ReadIPABundleID(writeIPA(t, map[string]string{"Payload/A.app/Info.plist": strings.Repeat("a", 2<<20)}))
	if err == nil || !strings.Contains(err.Error(), "1 MiB") {
		t.Fatalf("big: %v", err)
	}
}

func TestAppsIPA(t *testing.T) {
	s := tbtest.New(t)
	a := &testingbot.Apps{API: newAPI(s)}
	good := writeIPA(t, map[string]string{"Payload/Demo.app/Info.plist": strings.Replace(xmlPlist, "%s", testPkg, 1)})
	u, err := a.Resolve(context.Background(), config.TestingBot{AppFile: good}, testPkg)
	if err != nil || u != "tb://tbtest1" || len(s.Uploads) != 1 {
		t.Fatalf("Resolve = %q, %v", u, err)
	}
	bad := writeIPA(t, map[string]string{"Payload/Demo.app/Info.plist": strings.Replace(xmlPlist, "%s", "com.other", 1)})
	_, err = a.Resolve(context.Background(), config.TestingBot{AppFile: bad}, testPkg)
	e := wantCode(t, err, errcode.PolicyDenied)
	if e.Message != "testingbot.appFile "+bad+" is bundle com.other, not the target app "+testPkg {
		t.Fatalf("message = %q", e.Message)
	}
	bin := writeIPA(t, map[string]string{"Payload/Demo.app/Info.plist": "bplist00"})
	if _, err = a.Resolve(context.Background(), config.TestingBot{AppFile: bin}, testPkg); err != nil || len(s.Uploads) != 2 {
		t.Fatalf("binary plist: %v uploads %d", err, len(s.Uploads))
	}
	none := writeIPA(t, map[string]string{"x": "y"})
	_, err = a.Resolve(context.Background(), config.TestingBot{AppFile: none}, testPkg)
	e = wantCode(t, err, errcode.InvalidInput)
	if !strings.HasPrefix(e.Message, "testingbot.appFile "+none+" is not a readable .ipa: not an iphoneos .ipa") {
		t.Fatalf("message = %q", e.Message)
	}
}

func TestResolveIOSCatalog(t *testing.T) {
	s := tbtest.New(t)
	s.Devices = append(s.Devices,
		testingbot.Device{ID: 81, Name: "iPhone 17 Pro", PlatformName: "iOS", Version: "26.5", Available: true},
		testingbot.Device{ID: 82, Name: "iPhone 16", PlatformName: "iOS", Version: "18.2", Available: true},
	)
	sel, err := testingbot.Resolve(context.Background(), newAPI(s), "ios", config.TestingBot{Device: "iPhone*"})
	if err != nil || sel.Matches != 2 || sel.Device.ID != 81 {
		t.Fatalf("Resolve = %+v, %v", sel, err)
	}
	_, err = testingbot.Resolve(context.Background(), newAPI(s), "ios", config.TestingBot{DeviceID: 46})
	e := wantCode(t, err, errcode.InvalidInput)
	if e.Message != "TestingBot device 46 is Android, not ios" {
		t.Fatalf("message = %q", e.Message)
	}
}

func TestIsDeviceBusy(t *testing.T) {
	busy := errcode.New(errcode.DriverError, "testingbot hub HTTP 400: TestingBot was unable to fulfill your request, most likely the device is currently in use…")
	if !testingbot.IsDeviceBusy(busy) {
		t.Fatal("busy not detected")
	}
	for _, e := range []error{
		nil,
		errcode.New(errcode.DriverError, "testingbot hub HTTP 500: unable to fulfill your request"),
		errcode.New(errcode.DriverError, "testingbot hub HTTP 400: bad caps"),
		os.ErrNotExist,
	} {
		if testingbot.IsDeviceBusy(e) {
			t.Fatalf("false positive: %v", e)
		}
	}
}

func TestCapsIOS(t *testing.T) {
	caps := testingbot.Caps(testingbot.CapsInput{
		Platform: "ios",
		TB:       config.TestingBot{Device: "iPhone*", Locale: "ar-SA"},
		AppURL:   "tb://abc", Name: "n", Build: "b",
	})
	if caps["platformName"] != "iOS" || caps["appium:automationName"] != "XCUITest" || caps["appium:deviceName"] != "iPhone*" {
		t.Fatalf("caps = %#v", caps)
	}
	if _, ok := caps["appium:language"]; ok {
		t.Fatal("language set on iOS")
	}
	if _, ok := caps["appium:locale"]; ok {
		t.Fatal("locale set on iOS")
	}
}
