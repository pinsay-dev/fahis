package doctor

import (
	"context"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// snapshot records every path under dir with its bytes (files), its target (symlinks) or "dir".
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			l, err := os.Readlink(p)
			out[rel] = "link:" + l
			return err
		case d.IsDir():
			out[rel] = "dir"
		default:
			b, err := os.ReadFile(p)
			out[rel] = "file:" + string(b)
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func mustWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustLink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

func sameTree(t *testing.T, dir string, before map[string]string) {
	t.Helper()
	if after := snapshot(t, dir); !maps.Equal(before, after) {
		t.Errorf("external directory changed:\nbefore %v\nafter  %v", before, after)
	}
}

func wantSymlinkDenied(t *testing.T, err error) {
	t.Helper()
	wantCode(t, err, errcode.PolicyDenied)
	if !strings.Contains(err.Error(), "is a symbolic link; Fahis only changes its own SDK directory") {
		t.Errorf("error = %v", err)
	}
}

// fillCache puts the fixture's verified archives in dir/.downloads, as an earlier online run would have.
func fillCache(t *testing.T, dir string, archives ...[]byte) {
	t.Helper()
	for _, a := range archives {
		mustWrite(t, filepath.Join(dir, downloadsDir, sha256hex(a)+".zip"), string(a))
	}
}

func TestSymlinkedSDKRootIsRefused(t *testing.T) {
	skipWindows(t)
	pt, em, im := goodArchives(t)
	for _, offline := range []bool{false, true} {
		name := "online"
		if offline {
			name = "offline"
		}
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, pt, em, im)
			ext := t.TempDir() // another SDK
			mustWrite(t, filepath.Join(ext, "platform-tools", "adb"), "the user's adb")
			fillCache(t, ext, pt, em, im) // offline would otherwise find a valid cache there
			mustLink(t, ext, f.sdk())
			before := snapshot(t, ext)
			o := f.opts()
			o.Offline = offline
			_, err := f.run(o)
			wantSymlinkDenied(t, err)
			// Install re-checks on its own, also when handed a plan.
			plan := &Plan{AVD: f.lock.AndroidSDK.AVD, abi: "x86_64"}
			wantSymlinkDenied(t, Install(context.Background(), o, plan))
			sameTree(t, ext, before)
			if f.count(".zip") != 0 {
				t.Errorf("archives were requested")
			}
			if offline && f.total() != 0 {
				t.Errorf("offline made %d requests", f.total())
			}
		})
	}
}

// The review's reproduction: a symlinked system-images (or a deeper parent) points into another SDK whose image
// must survive byte for byte, and no licence record is written.
func TestSymlinkedImageParentKeepsExternalSDK(t *testing.T) {
	skipWindows(t)
	pt, em, im := goodArchives(t)
	for name, link := range map[string]string{
		"system-images":            "system-images",
		"system-images/android-35": "system-images/android-35",
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, pt, em, im)
			ext := t.TempDir()
			mustWrite(t, filepath.Join(ext, "system-images", "android-35", "google_apis", "x86_64", "system.img"), "the user's image")
			mustWrite(t, filepath.Join(ext, "system-images", "android-35", "google_apis", "x86_64", "sentinel"), "keep me")
			before := snapshot(t, ext)
			mustLink(t, filepath.Join(ext, filepath.FromSlash(link)), filepath.Join(f.sdk(), filepath.FromSlash(link)))
			_, err := f.run(f.opts())
			wantSymlinkDenied(t, err)
			sameTree(t, ext, before)
			f.mustNotExist(licensesFileName, "platform-tools", "avd")
			if f.count(".zip") != 0 {
				t.Errorf("archives were requested before the preflight")
			}
		})
	}
}

func TestSymlinkedDownloadsIsRefused(t *testing.T) {
	skipWindows(t)
	pt, em, im := goodArchives(t)
	for _, offline := range []bool{false, true} {
		f := newFixture(t, pt, em, im)
		ext := t.TempDir()
		mustWrite(t, filepath.Join(ext, "sentinel"), "keep me")
		for _, a := range [][]byte{pt, em, im} { // a valid cache behind the link: offline would otherwise use it
			mustWrite(t, filepath.Join(ext, sha256hex(a)+".zip"), string(a))
		}
		mustLink(t, ext, filepath.Join(f.sdk(), downloadsDir))
		before := snapshot(t, ext)
		o := f.opts()
		o.Offline = offline
		_, err := f.run(o)
		wantSymlinkDenied(t, err)
		sameTree(t, ext, before)
		f.mustNotExist(licensesFileName, "platform-tools")
		if f.count(".zip") != 0 {
			t.Errorf("archives were requested")
		}
	}
}

func TestSymlinkedAVDDirIsRefused(t *testing.T) {
	skipWindows(t)
	pt, em, im := goodArchives(t)
	f := newFixture(t, pt, em, im)
	ext := t.TempDir() // the user's ~/.android/avd
	mustWrite(t, filepath.Join(ext, "fahis-api-35.ini"), "path=/Users/someone/.android/avd/mine.avd\n")
	mustWrite(t, filepath.Join(ext, "Pixel_8.avd", "config.ini"), "AvdId=Pixel_8\n")
	before := snapshot(t, ext)
	mustLink(t, ext, filepath.Join(f.sdk(), "avd"))
	_, err := f.run(f.opts())
	wantSymlinkDenied(t, err)
	sameTree(t, ext, before)
	f.mustNotExist(licensesFileName, "platform-tools")

	// The AVD writer refuses it on its own too.
	wantSymlinkDenied(t, WriteAVD(f.sdk(), testAVD, "x86_64"))
	sameTree(t, ext, before)
}
