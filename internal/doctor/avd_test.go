package doctor

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

var testAVD = buildinfo.AVDSpec{Name: "fahis-api-35", APILevel: 35, Tag: "google_apis", Device: "fahis-phone", RAMMb: 2048,
	DataPartitionMb: 6144, LCDWidth: 1080, LCDHeight: 2400, LCDDensity: 420, WriterVersion: 1}

func TestWriteAVDGolden(t *testing.T) {
	sdk := t.TempDir()
	if err := WriteAVD(sdk, testAVD, "arm64-v8a"); err != nil {
		t.Fatal(err)
	}
	for file, golden := range map[string]string{
		"avd/fahis-api-35.ini":            "avd-fahis-api-35.ini.golden",
		"avd/fahis-api-35.avd/config.ini": "avd-fahis-api-35.config.ini.golden",
	} {
		got, err := os.ReadFile(filepath.Join(sdk, filepath.FromSlash(file)))
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(filepath.Join("..", "..", "testdata", "doctor", golden))
		if err != nil {
			t.Fatal(err)
		}
		if normalizeAVD(string(got), sdk) != string(want) {
			t.Errorf("%s differs from %s:\n%s", file, golden, got)
		}
	}
	// Rewriting its own AVD is fine.
	if err := WriteAVD(sdk, testAVD, "arm64-v8a"); err != nil {
		t.Errorf("rewrite: %v", err)
	}
}

func TestWriteAVDRefusals(t *testing.T) {
	sdk := t.TempDir()
	for _, name := range []string{"Pixel_8", "fahis-../evil", "fahis-a/b"} {
		spec := testAVD
		spec.Name = name
		wantCode(t, WriteAVD(sdk, spec, "arm64-v8a"), errcode.PolicyDenied)
	}
	if _, err := os.Stat(filepath.Join(sdk, "avd")); err == nil {
		t.Error("a refused AVD created the avd directory")
	}
	// A fahis-* AVD that Fahis did not write is a user AVD.
	dir := filepath.Join(sdk, "avd", "fahis-api-35.avd")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.ini"), []byte("AvdId=fahis-api-35\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wantCode(t, WriteAVD(sdk, testAVD, "arm64-v8a"), errcode.PolicyDenied)
	wantCode(t, WriteAVD(t.TempDir(), testAVD, "mips"), errcode.UnsupportedCapability)
}

var testTVAVD = buildinfo.AVDSpec{Name: "fahis-tv-34", APILevel: 34, Tag: "android-tv", Device: "fahis-tv", RAMMb: 2048,
	DataPartitionMb: 4096, LCDWidth: 1920, LCDHeight: 1080, LCDDensity: 320, WriterVersion: 1}

func TestWriteTVAVDGolden(t *testing.T) {
	sdk := t.TempDir()
	if err := WriteAVD(sdk, testTVAVD, "arm64-v8a"); err != nil {
		t.Fatal(err)
	}
	for file, golden := range map[string]string{
		"avd/fahis-tv-34.ini":            "avd-fahis-tv-34.ini.golden",
		"avd/fahis-tv-34.avd/config.ini": "avd-fahis-tv-34.config.ini.golden",
	} {
		got, err := os.ReadFile(filepath.Join(sdk, filepath.FromSlash(file)))
		if err != nil {
			t.Fatal(err)
		}
		want, err := os.ReadFile(filepath.Join("..", "..", "testdata", "doctor", golden))
		if err != nil {
			t.Fatal(err)
		}
		if normalizeAVD(string(got), sdk) != string(want) {
			t.Errorf("%s differs from %s:\n%s", file, golden, got)
		}
	}
	// The phone config never carries the TV keys.
	phone, err := avdConfig(testAVD, "arm64-v8a")
	if err != nil || strings.Contains(phone, "hw.dPad") || strings.Contains(phone, "tag.display") {
		t.Errorf("phone config has TV keys: %s %v", phone, err)
	}
}

// normalizeAVD replaces the SDK root with a placeholder; on Windows the ini holds native backslash paths, which the
// goldens write with slashes.
func normalizeAVD(got, sdk string) string {
	got = strings.ReplaceAll(got, sdk, "{{SDK}}")
	if runtime.GOOS == "windows" {
		got = strings.ReplaceAll(got, `\`, "/")
	}
	return got
}

// An existing index that points elsewhere, with no AVD folder beside it, is the user's AVD: nothing changes.
func TestWriteAVDRefusesForeignIndex(t *testing.T) {
	for name, body := range map[string]string{
		"points elsewhere": "avd.ini.encoding=UTF-8\npath=/some/user/avd\ntarget=android-35\n",
		"points to ours":   "", // filled below: the managed path, but the folder is missing
	} {
		t.Run(name, func(t *testing.T) {
			sdk := t.TempDir()
			ini := filepath.Join(sdk, "avd", "fahis-api-35.ini")
			if body == "" {
				body = "path=" + filepath.Join(sdk, "avd", "fahis-api-35.avd") + "\n"
			}
			mustWrite(t, ini, body)
			before := snapshot(t, sdk)
			err := WriteAVD(sdk, testAVD, "arm64-v8a")
			wantCode(t, err, errcode.PolicyDenied)
			if !strings.Contains(err.Error(), "AVD fahis-api-35 already exists and is not managed by Fahis") {
				t.Errorf("error = %v", err)
			}
			sameTree(t, sdk, before)
		})
	}
	// An index that points to a Fahis-written folder elsewhere is not ours either.
	sdk, other := t.TempDir(), t.TempDir()
	if err := WriteAVD(other, testAVD, "arm64-v8a"); err != nil {
		t.Fatal(err)
	}
	if err := WriteAVD(sdk, testAVD, "arm64-v8a"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(other, "avd", "fahis-api-35.ini"))
	mustWrite(t, filepath.Join(sdk, "avd", "fahis-api-35.ini"), string(b))
	before := snapshot(t, sdk)
	wantCode(t, WriteAVD(sdk, testAVD, "arm64-v8a"), errcode.PolicyDenied)
	sameTree(t, sdk, before)
}

func TestWriteAVDRefusesSymlinkedIndexAndFolder(t *testing.T) {
	skipWindows(t)
	for _, which := range []string{"fahis-api-35.ini", "fahis-api-35.avd"} {
		t.Run(which, func(t *testing.T) {
			sdk, ext := t.TempDir(), t.TempDir()
			// A Fahis-looking target outside, so only the link itself is wrong.
			if err := WriteAVD(ext, testAVD, "arm64-v8a"); err != nil {
				t.Fatal(err)
			}
			before := snapshot(t, ext)
			mustLink(t, filepath.Join(ext, "avd", which), filepath.Join(sdk, "avd", which))
			wantSymlinkDenied(t, WriteAVD(sdk, testAVD, "arm64-v8a"))
			sameTree(t, ext, before)
		})
	}
}
