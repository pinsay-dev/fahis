package doctor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/i18n"
)

var appleIDs = []string{"apple.xcode_select", "apple.xcodebuild", "apple.simctl_runtimes", "apple.wda_source", "apple.physical_signing"}

func fakeAppleRunner(t *testing.T) *fakeRunner {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "apple", "simctl", "runtimes.json"))
	if err != nil {
		t.Fatal(err)
	}
	r := newFakeRunner()
	r.on("xcode-select -p", []byte("/Applications/Xcode.app/Contents/Developer\n"), nil, nil)
	r.on("xcodebuild -version", []byte("Xcode 27.2\nBuild version 27B52\n"), nil, nil)
	r.on("xcrun simctl list -j runtimes", b, nil, nil)
	return r
}

func appleEnv(r *fakeRunner, goos string) Env {
	l, err := buildinfo.LoadLock(fahis.DriversLock)
	if err != nil {
		panic(err)
	}
	return Env{Lang: i18n.EN, Platforms: []driver.Platform{driver.IOS}, Lock: l, Run: r, GOOS: goos}
}

func assertAppleIDs(t *testing.T, res []Result) {
	t.Helper()
	if len(res) != len(appleIDs) {
		t.Fatalf("got %d results, want %d: %+v", len(res), len(appleIDs), res)
	}
	for i, id := range appleIDs {
		if res[i].ID != id {
			t.Errorf("results[%d].ID = %q, want %q", i, res[i].ID, id)
		}
	}
}

func TestCheckAppleNotRequested(t *testing.T) {
	r := fakeAppleRunner(t)
	env := appleEnv(r, "darwin")
	env.Platforms = nil
	res := checkApple(context.Background(), normalizeEnv(env))
	assertAppleIDs(t, res)
	for _, x := range res {
		if x.Status != NotApplicable || x.Evidence != "ios/tvos not requested" {
			t.Errorf("%s: got %+v", x.ID, x)
		}
	}
	if len(r.calls) != 0 {
		t.Errorf("runner calls = %v, want none", r.calls)
	}
}

func TestCheckAppleLinux(t *testing.T) {
	res := checkApple(context.Background(), normalizeEnv(appleEnv(fakeAppleRunner(t), "linux")))
	assertAppleIDs(t, res)
	for _, x := range res {
		if x.Status != NotApplicable {
			t.Errorf("%s: got %+v", x.ID, x)
		}
	}
}

func TestCheckAppleDarwin(t *testing.T) {
	res := checkApple(context.Background(), normalizeEnv(appleEnv(fakeAppleRunner(t), "darwin")))
	assertAppleIDs(t, res)
	want := []Status{Pass, Pass, Pass, Pass, Warn}
	for i, x := range res {
		if x.Status != want[i] {
			t.Errorf("%s: status %s (%s), want %s", x.ID, x.Status, x.Evidence, want[i])
		}
		if (x.Status == Warn) != (x.Fix != "") {
			t.Errorf("%s: fix %q with status %s", x.ID, x.Fix, x.Status)
		}
	}
}

func TestCheckAppleWDAMissingFromLock(t *testing.T) {
	env := appleEnv(fakeAppleRunner(t), "darwin")
	env.Lock = buildinfo.Lock{SchemaVersion: env.Lock.SchemaVersion}
	res := checkApple(context.Background(), normalizeEnv(env))
	assertAppleIDs(t, res)
	if res[3].Status != Fail || res[3].Fix == "" {
		t.Errorf("wda_source: %+v, want fail with fix", res[3])
	}
}

func TestCheckAppleXcodeSelectFailsArabic(t *testing.T) {
	r := fakeAppleRunner(t)
	r.on("xcode-select -p", nil, []byte("xcode-select: error: no developer tools"), errors.New("exit status 2"))
	env := appleEnv(r, "darwin")
	env.Lang = i18n.AR
	res := checkApple(context.Background(), normalizeEnv(env))
	if res[0].Status != Fail {
		t.Fatalf("got %+v", res[0])
	}
	if want := i18n.T(i18n.AR, "doctor.apple.xcode_select.fix"); res[0].Fix != want || want == "doctor.apple.xcode_select.fix" {
		t.Errorf("fix = %q, want ar text %q", res[0].Fix, want)
	}
}

func TestRunAppleGroupPosition(t *testing.T) {
	r := fakeAppleRunner(t)
	env := baseHealthyEnv(t, r)
	env.Platforms = []driver.Platform{driver.IOS}
	env.GOOS = "linux"
	res := Run(context.Background(), env)
	start := -1
	for i, x := range res {
		if x.ID == "android.ime" {
			start = i + 1
		}
	}
	if start < 0 || start+len(appleIDs) >= len(res) {
		t.Fatalf("bad layout: %d results", len(res))
	}
	for i, id := range appleIDs {
		if res[start+i].ID != id {
			t.Errorf("results[%d].ID = %q, want %q", start+i, res[start+i].ID, id)
		}
	}
	if res[start+len(appleIDs)].ID != "tizen.tools" {
		t.Errorf("after apple group: %q, want tizen.tools", res[start+len(appleIDs)].ID)
	}
}
