package buildinfo_test

import (
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
)

func TestShippedAndroidSDKLock(t *testing.T) {
	lock, err := buildinfo.LoadLock(fahis.DriversLock)
	if err != nil {
		t.Fatal(err)
	}
	sdk := lock.AndroidSDK
	if sdk == nil {
		t.Fatal("shipped lock has no androidSdk entry")
	}
	if sdk.AVD.Name != "fahis-api-35" || len(sdk.Packages) != 5 || len(sdk.Licenses) != 2 {
		t.Fatalf("unexpected androidSdk entry: %+v", sdk.AVD)
	}
	if sdk.TVAVD == nil || sdk.TVAVD.Name != "fahis-tv-34" || sdk.TVAVD.Tag != "android-tv" || sdk.TVSystemImageRepositoryURL == "" {
		t.Fatalf("unexpected TV entry: %+v", sdk.TVAVD)
	}
	var resolved, unresolved int
	for _, p := range sdk.Packages {
		for _, a := range p.Archives {
			if a.Qualified() {
				resolved++
			} else {
				unresolved++
			}
		}
	}
	if resolved != 10 || unresolved != 0 {
		t.Errorf("resolved=%d unresolved=%d: every shipped Android SDK archive is downloaded and hashed (P6-7)", resolved, unresolved)
	}
}

func TestAndroidSDKValidate(t *testing.T) {
	good := func() *buildinfo.AndroidSDK {
		lock, err := buildinfo.LoadLock(fahis.DriversLock)
		if err != nil {
			t.Fatal(err)
		}
		return lock.AndroidSDK
	}
	for name, mutate := range map[string]func(s *buildinfo.AndroidSDK){
		"foreign manifest host": func(s *buildinfo.AndroidSDK) { s.RepositoryURL = "https://example.com/repository2-3.xml" },
		"http archive":          func(s *buildinfo.AndroidSDK) { s.Packages[0].Archives[0].URL = "http://dl.google.com/x.zip" },
		"bad sha256":            func(s *buildinfo.AndroidSDK) { s.Packages[0].Archives[0].SHA256 = "XYZ" },
		"missing sha1":          func(s *buildinfo.AndroidSDK) { s.Packages[0].Archives[0].SHA1 = "" },
		"unlocked licence":      func(s *buildinfo.AndroidSDK) { delete(s.Licenses, "android-sdk-license") },
		"non-fahis AVD":         func(s *buildinfo.AndroidSDK) { s.AVD.Name = "Pixel_8" },
		"missing namespace":     func(s *buildinfo.AndroidSDK) { s.Namespaces.SysImg = "" },
		"foreign TV manifest":   func(s *buildinfo.AndroidSDK) { s.TVSystemImageRepositoryURL = "https://example.com/tv.xml" },
		"TV URL without TV AVD": func(s *buildinfo.AndroidSDK) { s.TVAVD = nil },
		"non-fahis TV AVD":      func(s *buildinfo.AndroidSDK) { s.TVAVD.Name = "Pixel_8" },
	} {
		s := good()
		mutate(s)
		if err := s.Validate(); err == nil {
			t.Errorf("%s: Validate accepted it", name)
		}
	}
	s := good()
	s.Packages[0].Archives[0].SHA256 = ""
	if err := s.Validate(); err != nil {
		t.Errorf("an unresolved archive (empty sha256) must be valid: %v", err)
	}
	if s.Packages[0].Archives[0].Qualified() || !strings.HasPrefix(s.AVD.Name, "fahis-") {
		t.Error("an archive with an empty sha256 must not be qualified")
	}
}
