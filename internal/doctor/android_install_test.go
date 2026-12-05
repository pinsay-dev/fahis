package doctor

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1" //nolint:gosec
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/download"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/i18n"
)

const (
	licSDK = "Terms & Conditions of the SDK <fixture>\n\n1. Exact text, no trimming.\n"
	licImg = "ARM translation terms.\n"
)

type zipEntry struct {
	name string
	body string
	mode fs.FileMode // 0 = 0644 file; fs.ModeSymlink for a link; ModeDir for dirs
}

func makeZip(t *testing.T, entries []zipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		mode := e.mode
		if mode == 0 {
			mode = 0o644
		}
		h.SetMode(mode)
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if mode&fs.ModeDir == 0 {
			_, _ = w.Write([]byte(e.body))
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func goodArchives(t *testing.T) (pt, em, im []byte) {
	pt = makeZip(t, []zipEntry{
		{name: "platform-tools/", mode: fs.ModeDir | 0o755},
		{name: "platform-tools/adb", body: "#!/bin/sh\necho Android Debug Bridge version 1.0.41\n", mode: 0o755},
		{name: "platform-tools/source.properties", body: "Pkg.Revision=37.0.3\n"},
	})
	em = makeZip(t, []zipEntry{
		{name: "emulator/", mode: fs.ModeDir | 0o755},
		{name: "emulator/emulator", body: "#!/bin/sh\necho Android emulator version 37.3.10.0\n", mode: 0o755},
		{name: "emulator/lib/link", body: "target.so", mode: fs.ModeSymlink | 0o777},
		{name: "emulator/lib/target.so", body: "x"},
	})
	im = makeZip(t, []zipEntry{
		{name: "x86_64/system.img", body: "img"},
		{name: "x86_64/source.properties", body: "Pkg.Revision=9\n"},
	})
	return
}

type fixture struct {
	t        *testing.T
	srv      *httptest.Server
	home     string
	base     string
	mu       sync.Mutex
	requests map[string]int
	archives map[string][]byte // url path -> bytes
	repoXML  string
	sysXML   string
	tvXML    string
	lock     buildinfo.Lock
	redirect string // when set, every request is redirected here
}

func sha1hex(b []byte) string { s := sha1.Sum(b); return hex.EncodeToString(s[:]) } //nolint:gosec

func sha256hex(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func readRepoFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "doctor", "android-repo", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func xmlText(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

// newFixture starts a local TLS server serving the fixture manifests and the given archives (platform-tools,
// emulator, image) and builds the matching lock for linux/amd64.
func newFixture(t *testing.T, pt, em, im []byte) *fixture {
	t.Helper()
	f := &fixture{t: t, home: t.TempDir(), requests: map[string]int{}, archives: map[string][]byte{
		"/android/repository/platform-tools_r37.0.3-linux.zip":      pt,
		"/android/repository/emulator-linux_x64-1.zip":              em,
		"/android/repository/sys-img/google_apis/x86_64-35_r09.zip": im,
	}}
	f.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requests[r.URL.Path]++
		repo, sys, redirect := f.repoXML, f.sysXML, f.redirect
		f.mu.Unlock()
		if redirect != "" {
			http.Redirect(w, r, redirect, http.StatusFound)
			return
		}
		switch r.URL.Path {
		case "/android/repository/repository2-3.xml":
			_, _ = w.Write([]byte(repo))
		case "/android/repository/sys-img/google_apis/sys-img2-3.xml":
			_, _ = w.Write([]byte(sys))
		case "/android/repository/sys-img/android-tv/sys-img2-3.xml":
			f.mu.Lock()
			tv := f.tvXML
			f.mu.Unlock()
			_, _ = w.Write([]byte(tv))
		default:
			if b, ok := f.archives[r.URL.Path]; ok {
				_, _ = w.Write(b)
				return
			}
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	u, _ := url.Parse(f.srv.URL)
	orig := download.AllowedHosts
	download.AllowedHosts = append(append([]string(nil), orig...), u.Host)
	t.Cleanup(func() { download.AllowedHosts = orig })
	origSDK := sdkHosts
	sdkHosts = append(append([]string(nil), origSDK...), u.Host)
	t.Cleanup(func() { sdkHosts = origSDK })
	f.base = f.srv.URL + "/android/repository/"

	f.repoXML = strings.NewReplacer(
		"{{LICENSE_SDK}}", xmlText(licSDK),
		"{{PT_SIZE}}", itoa(len(pt)), "{{PT_SHA1}}", sha1hex(pt),
		"{{EM_SIZE}}", itoa(len(em)), "{{EM_SHA1}}", sha1hex(em),
	).Replace(readRepoFixture(t, "repository2-3.xml"))
	f.sysXML = strings.NewReplacer(
		"{{LICENSE_IMG}}", xmlText(licImg), "{{IM_SIZE}}", itoa(len(im)), "{{IM_SHA1}}", sha1hex(im),
	).Replace(readRepoFixture(t, "sys-img2-3.xml"))

	f.lock = buildinfo.Lock{SchemaVersion: 1, AndroidSDK: &buildinfo.AndroidSDK{
		RepositoryURL:            f.base + "repository2-3.xml",
		SystemImageRepositoryURL: f.base + "sys-img/google_apis/sys-img2-3.xml",
		Namespaces: buildinfo.SDKNamespaces{
			Repository: "http://schemas.android.com/sdk/android/repo/repository2/03",
			SysImg:     "http://schemas.android.com/sdk/android/repo/sys-img2/03",
		},
		Packages: []buildinfo.SDKPackage{
			{Path: "platform-tools", Revision: "37.0.3", License: "android-sdk-license", Archives: []buildinfo.SDKArchive{
				{HostOS: "linux", URL: f.base + "platform-tools_r37.0.3-linux.zip", Size: int64(len(pt)), SHA1: sha1hex(pt), SHA256: sha256hex(pt)}}},
			{Path: "emulator", Revision: "37.3.10", License: "android-sdk-license", Archives: []buildinfo.SDKArchive{
				{HostOS: "linux", HostArch: "x64", URL: f.base + "emulator-linux_x64-1.zip", Size: int64(len(em)), SHA1: sha1hex(em), SHA256: sha256hex(em)}}},
			{Path: "system-images;android-35;google_apis;x86_64", Revision: "9.0.0", License: "android-sdk-arm-dbt-license", Archives: []buildinfo.SDKArchive{
				{URL: f.base + "sys-img/google_apis/x86_64-35_r09.zip", Size: int64(len(im)), SHA1: sha1hex(im), SHA256: sha256hex(im)}}},
		},
		Licenses: map[string]string{
			"android-sdk-license":         LicenseHash(licSDK),
			"android-sdk-arm-dbt-license": LicenseHash(licImg),
		},
		AVD: buildinfo.AVDSpec{Name: "fahis-api-35", APILevel: 35, Tag: "google_apis", Device: "fahis-phone", RAMMb: 2048,
			DataPartitionMb: 6144, LCDWidth: 1080, LCDHeight: 2400, LCDDensity: 420, WriterVersion: 1},
	}}
	return f
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func (f *fixture) opts() InstallOptions {
	return InstallOptions{
		Home: f.home, Yes: true, Client: f.srv.Client(), GOOS: "linux", GOARCH: "amd64", Lock: f.lock,
		Now: func() time.Time { return time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC) },
		Accept: map[string]string{
			"android-sdk-license":         LicenseHash(licSDK),
			"android-sdk-arm-dbt-license": LicenseHash(licImg),
		},
	}
}

func (f *fixture) count(substr string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for p, c := range f.requests {
		if strings.Contains(p, substr) {
			n += c
		}
	}
	return n
}

func (f *fixture) total() int { return f.count("") }

func (f *fixture) run(o InstallOptions) (*Plan, error) {
	f.t.Helper()
	ctx := context.Background()
	plan, err := BuildPlan(ctx, o)
	if err != nil {
		return nil, err
	}
	return plan, Install(ctx, o, plan)
}

func skipWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture archives hold shell scripts")
	}
}

func wantCode(t *testing.T, err error, code errcode.Code) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected %s error, got nil", code)
	}
	if e, ok := errcode.As(err); !ok || e.Code != code {
		t.Fatalf("error = %v, want code %s", err, code)
	}
}

func (f *fixture) sdk() string { return filepath.Join(f.home, "android-sdk") }

func (f *fixture) mustNotExist(rel ...string) {
	f.t.Helper()
	for _, r := range rel {
		if _, err := os.Lstat(filepath.Join(f.sdk(), filepath.FromSlash(r))); err == nil {
			f.t.Errorf("%s exists, want absent", r)
		}
	}
}

func TestPlanPrintGolden(t *testing.T) {
	pt, em, im := goodArchives(t)
	f := newFixture(t, pt, em, im)
	plan, err := BuildPlan(context.Background(), f.opts())
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	plan.Print(&buf, i18n.EN)
	got := strings.NewReplacer(f.base, "{{BASE}}", f.home, "{{HOME}}").Replace(buf.String())
	if runtime.GOOS == "windows" {
		got = strings.ReplaceAll(got, `\`, "/") // the golden uses slashes; the plan prints native paths
	}
	// Archive sizes and digests depend on the generated zip bytes.
	got = sizeLine.ReplaceAllString(got, "size: {{N}} bytes, sha1 {{SHA1}}, sha256 {{SHA256}}")
	got = diskLine.ReplaceAllString(got, "Disk estimate: {{DISK}} bytes")
	wantB, err := os.ReadFile(filepath.Join("..", "..", "testdata", "doctor", "android-plan.en.golden"))
	if err != nil {
		t.Fatal(err)
	}
	if got != string(wantB) {
		t.Fatalf("plan output differs from testdata/doctor/android-plan.en.golden:\n%s", got)
	}
	// No unpackedSize in the fixture lock: the 8x fallback, plus the AVD data partition.
	if want := 9*int64(len(pt)+len(em)+len(im)) + 6144<<20; plan.DiskBytes != want {
		t.Errorf("DiskBytes = %d, want %d", plan.DiskBytes, want)
	}
}

func TestYesWithoutLicenseFailsNamingTheFlag(t *testing.T) {
	skipWindows(t)
	pt, em, im := goodArchives(t)
	f := newFixture(t, pt, em, im)
	o := f.opts()
	o.Accept = nil
	_, err := f.run(o)
	wantCode(t, err, errcode.PolicyDenied)
	if !strings.Contains(err.Error(), "--accept-license android-sdk-arm-dbt-license="+LicenseHash(licImg)) {
		t.Errorf("error does not name the flag and hash: %v", err)
	}
	f.mustNotExist("platform-tools", "emulator", licensesFileName)
	if f.count(".zip") != 0 {
		t.Errorf("archives were requested before the licences were accepted")
	}
}

func TestWrongLicenseHashFails(t *testing.T) {
	skipWindows(t)
	pt, em, im := goodArchives(t)
	f := newFixture(t, pt, em, im)
	o := f.opts()
	o.Accept["android-sdk-license"] = strings.Repeat("0", 64)
	_, err := f.run(o)
	wantCode(t, err, errcode.PolicyDenied)
	f.mustNotExist("platform-tools", licensesFileName)
}

func TestInstallRecordsLicensesAndSecondRunSkips(t *testing.T) {
	skipWindows(t)
	pt, em, im := goodArchives(t)
	f := newFixture(t, pt, em, im)
	if _, err := f.run(f.opts()); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"platform-tools/adb", "platform-tools/package.xml", "platform-tools/" + markerName,
		"emulator/emulator", "emulator/package.xml", "system-images/android-35/google_apis/x86_64/system.img",
		"system-images/android-35/google_apis/x86_64/" + markerName, "avd/fahis-api-35.ini", "avd/fahis-api-35.avd/config.ini"} {
		if _, err := os.Stat(filepath.Join(f.sdk(), filepath.FromSlash(p))); err != nil {
			t.Errorf("missing %s: %v", p, err)
		}
	}
	if fi, _ := os.Stat(filepath.Join(f.sdk(), "platform-tools", "adb")); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o755 {
		t.Errorf("adb mode = %v", fi.Mode().Perm())
	}
	if l, err := os.Readlink(filepath.Join(f.sdk(), "emulator", "lib", "link")); err != nil || l != "target.so" {
		t.Errorf("symlink = %q, %v", l, err)
	}
	lp := filepath.Join(f.sdk(), licensesFileName)
	if fi, err := os.Stat(lp); err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Fatalf("licenses.json: %v %v", fi, err)
	}
	b, _ := os.ReadFile(lp)
	var recs []LicenseRecord
	if err := json.Unmarshal(b, &recs); err != nil || len(recs) != 2 {
		t.Fatalf("records = %s (%v)", b, err)
	}
	r := recs[1] // sorted by id
	if r.ID != "android-sdk-license" || r.SHA256 != LicenseHash(licSDK) || r.Mode != "flag" ||
		r.AcceptedAt != "2026-12-03T10:00:00Z" || r.Source != f.base+"repository2-3.xml" {
		t.Errorf("record = %+v", r)
	}
	px, _ := os.ReadFile(filepath.Join(f.sdk(), "platform-tools", "package.xml"))
	if !strings.Contains(string(px), `<localPackage path="platform-tools" obsolete="false">`) || !strings.Contains(string(px), "<major>37</major>") {
		t.Errorf("package.xml = %s", px)
	}

	before := f.count(".zip")
	if before != 3 {
		t.Fatalf("first run fetched %d archives, want 3", before)
	}
	o := f.opts()
	o.Accept = nil // earlier acceptances count
	if _, err := f.run(o); err != nil {
		t.Fatal(err)
	}
	if f.count(".zip") != before {
		t.Errorf("second run downloaded archives again")
	}
}

func TestChangedLicenseTextNeedsNewAcceptance(t *testing.T) {
	skipWindows(t)
	pt, em, im := goodArchives(t)
	f := newFixture(t, pt, em, im)
	if _, err := f.run(f.opts()); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.repoXML = strings.Replace(f.repoXML, "Exact text", "Changed text", 1)
	f.mu.Unlock()
	o := f.opts()
	o.Accept = nil
	plan, err := BuildPlan(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	var printed bytes.Buffer
	plan.Print(&printed, i18n.EN)
	if !strings.Contains(printed.String(), "warning: the upstream text of android-sdk-license differs") {
		t.Errorf("plan lacks the changed-licence warning:\n%s", printed.String())
	}
	// Remove a package so Install has work; the old record must not cover the new text.
	if err := os.RemoveAll(filepath.Join(f.sdk(), "emulator")); err != nil {
		t.Fatal(err)
	}
	wantCode(t, Install(context.Background(), o, plan), errcode.PolicyDenied)
	newHash := LicenseHash(strings.Replace(licSDK, "Exact text", "Changed text", 1))
	o.Accept = map[string]string{"android-sdk-license": newHash}
	if err := Install(context.Background(), o, plan); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(f.sdk(), licensesFileName))
	if !strings.Contains(string(b), newHash) || !strings.Contains(string(b), LicenseHash(licSDK)) {
		t.Errorf("records lack the new acceptance: %s", b)
	}
}

func TestOffline(t *testing.T) {
	skipWindows(t)
	pt, em, im := goodArchives(t)
	f := newFixture(t, pt, em, im)
	o := f.opts()
	o.Offline = true
	if _, err := f.run(o); err == nil || !strings.Contains(err.Error(), "offline and") {
		t.Fatalf("offline without cache: %v", err)
	} else {
		wantCode(t, err, errcode.PrerequisiteMissing)
	}
	if f.total() != 0 {
		t.Fatalf("offline made %d requests", f.total())
	}
	if _, err := f.run(f.opts()); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"platform-tools", "emulator", "system-images", "avd"} {
		if err := os.RemoveAll(filepath.Join(f.sdk(), d)); err != nil {
			t.Fatal(err)
		}
	}
	n := f.total()
	if _, err := f.run(o); err != nil {
		t.Fatalf("offline with cache: %v", err)
	}
	if f.total() != n {
		t.Errorf("offline run made %d requests", f.total()-n)
	}
	if _, err := os.Stat(filepath.Join(f.sdk(), "platform-tools", markerName)); err != nil {
		t.Errorf("offline install lacks its marker: %v", err)
	}
}

func TestManifestRejections(t *testing.T) {
	skipWindows(t)
	pt, em, im := goodArchives(t)
	cases := []struct {
		name   string
		mutate func(f *fixture)
		want   string
	}{
		{"dtd", func(f *fixture) {
			f.repoXML = strings.Replace(f.repoXML, "<sdk:sdk-repository", "<!DOCTYPE x [<!ENTITY e \"v\">]>\n<sdk:sdk-repository", 1)
		}, "DTD"},
		{"namespace", func(f *fixture) {
			f.repoXML = strings.ReplaceAll(f.repoXML, "repository2/03", "repository2/99")
		}, "schema changed"},
		{"locked revision missing", func(f *fixture) {
			f.repoXML = strings.Replace(f.repoXML, "<minor>3</minor>\n      <micro>10</micro>", "<minor>4</minor>\n      <micro>0</micro>", 1)
		}, "is missing upstream"},
		{"sha1 differs from lock", func(f *fixture) {
			f.repoXML = strings.Replace(f.repoXML, sha1hex(pt), strings.Repeat("a", 40), 1)
		}, "sha1 mismatch"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, pt, em, im)
			tc.mutate(f)
			_, err := f.run(f.opts())
			wantCode(t, err, errcode.PrerequisiteMissing)
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want %q", err, tc.want)
			}
			f.mustNotExist("platform-tools", "emulator", "avd")
			if f.count(".zip") != 0 {
				t.Errorf("archives requested despite the manifest failure")
			}
		})
	}
}

func TestDownloadedBytesWithWrongSHA1AreRefused(t *testing.T) {
	skipWindows(t)
	pt, em, im := goodArchives(t)
	f := newFixture(t, pt, em, im)
	bad := strings.Repeat("b", 40)
	f.repoXML = strings.Replace(f.repoXML, sha1hex(pt), bad, 1)
	f.lock.AndroidSDK.Packages[0].Archives[0].SHA1 = bad // manifest and lock agree; the bytes do not
	_, err := f.run(f.opts())
	wantCode(t, err, errcode.PrerequisiteMissing)
	if !strings.Contains(err.Error(), "sha1") {
		t.Errorf("error = %v", err)
	}
	f.mustNotExist("platform-tools", "emulator", "avd")
}

func TestUnsafeArchivesFailAndLeaveNothing(t *testing.T) {
	skipWindows(t)
	_, em, im := goodArchives(t)
	good := zipEntry{name: "platform-tools/adb", body: "#!/bin/sh\n", mode: 0o755}
	cases := map[string][]byte{
		"traversal":        makeZip(t, []zipEntry{good, {name: "platform-tools/../x", body: "x"}}),
		"absolute":         makeZip(t, []zipEntry{good, {name: "/x", body: "x"}}),
		"backslash":        makeZip(t, []zipEntry{good, {name: `platform-tools\x`, body: "x"}}),
		"symlink absolute": makeZip(t, []zipEntry{good, {name: "platform-tools/p", body: "/etc/passwd", mode: fs.ModeSymlink | 0o777}}),
		"symlink escapes":  makeZip(t, []zipEntry{good, {name: "platform-tools/a", body: "../../x", mode: fs.ModeSymlink | 0o777}}),
		"symlink via link": makeZip(t, []zipEntry{good, {name: "platform-tools/l", body: ".", mode: fs.ModeSymlink | 0o777}, {name: "platform-tools/m", body: "l/..", mode: fs.ModeSymlink | 0o777}}),
		"write below link": makeZip(t, []zipEntry{good, {name: "platform-tools/l", body: ".", mode: fs.ModeSymlink | 0o777}, {name: "platform-tools/l/f", body: "x"}}),
		"duplicate":        makeZip(t, []zipEntry{good, good}),
		"two top dirs":     makeZip(t, []zipEntry{good, {name: "other/x", body: "x"}}),
		"file outside top": makeZip(t, []zipEntry{{name: "adb", body: "x"}}),
	}
	for name, archive := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, archive, em, im)
			o := f.opts()
			o.limits = &extractLimits{MaxEntries: 100, MaxTotal: 1 << 20, MaxEntry: 1 << 20}
			_, err := f.run(o)
			if err == nil {
				t.Fatal("install succeeded")
			}
			f.mustNotExist("platform-tools", "emulator", "avd", "../x")
			if _, err := os.Stat(filepath.Join(f.home, "x")); err == nil {
				t.Error("a file escaped the package directory")
			}
			if entries, _ := os.ReadDir(filepath.Join(f.sdk(), ".staging")); len(entries) != 0 {
				t.Errorf("staging not cleaned: %v", entries)
			}
		})
	}
}

// Valid archives over each extraction limit fail with RESOURCE_LIMIT and leave nothing behind.
func TestExtractionLimitsAreResourceLimit(t *testing.T) {
	skipWindows(t)
	_, em, im := goodArchives(t)
	lim := extractLimits{MaxEntries: 4, MaxTotal: 1000, MaxEntry: 600}
	adb := zipEntry{name: "platform-tools/adb", body: "#!/bin/sh\n", mode: 0o755}
	body := func(n int) string { return strings.Repeat("x", n) }
	cases := map[string][]byte{
		"over MaxEntries": makeZip(t, []zipEntry{adb, {name: "platform-tools/a", body: "a"}, {name: "platform-tools/b", body: "b"},
			{name: "platform-tools/c", body: "c"}, {name: "platform-tools/d", body: "d"}}),
		"over MaxTotal": makeZip(t, []zipEntry{adb, {name: "platform-tools/a", body: body(500)}, {name: "platform-tools/b", body: body(500)}}),
		"over MaxEntry": makeZip(t, []zipEntry{adb, {name: "platform-tools/a", body: body(601)}}),
	}
	for name, archive := range cases {
		t.Run(name, func(t *testing.T) {
			// The archive is well formed: archive/zip reads every entry in full.
			zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
			if err != nil {
				t.Fatal(err)
			}
			for _, zf := range zr.File {
				rc, err := zf.Open()
				if err != nil {
					t.Fatal(err)
				}
				if _, err := io.Copy(io.Discard, rc); err != nil {
					t.Fatalf("%s: %v", zf.Name, err)
				}
				_ = rc.Close()
			}
			f := newFixture(t, archive, em, im)
			o := f.opts()
			o.limits = &lim
			_, err = f.run(o)
			wantCode(t, err, errcode.ResourceLimit)
			f.mustNotExist("platform-tools", "emulator", "avd")
			if entries, _ := os.ReadDir(filepath.Join(f.sdk(), stagingDir)); len(entries) != 0 {
				t.Errorf("staging not cleaned: %v", entries)
			}
		})
	}
}

func TestInterruptedInstallLeavesNoMarkerAndRerunSucceeds(t *testing.T) {
	skipWindows(t)
	pt, em, im := goodArchives(t)
	f := newFixture(t, pt, em, im)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	o := f.opts()
	o.limits = &extractLimits{MaxEntries: 100, MaxTotal: 1 << 20, MaxEntry: 1 << 20, afterEntry: func(i int) {
		if i == 1 {
			cancel()
		}
	}}
	plan, err := BuildPlan(ctx, o)
	if err != nil {
		t.Fatal(err)
	}
	if err := Install(ctx, o, plan); err == nil {
		t.Fatal("interrupted install reported success")
	}
	f.mustNotExist("platform-tools", "emulator", "avd")
	if _, err := f.run(f.opts()); err != nil {
		t.Fatalf("rerun: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.sdk(), "platform-tools", markerName)); err != nil {
		t.Errorf("rerun lacks the marker: %v", err)
	}
}

func TestIncompleteInstallWithoutMarkerIsRedone(t *testing.T) {
	skipWindows(t)
	pt, em, im := goodArchives(t)
	f := newFixture(t, pt, em, im)
	stale := filepath.Join(f.sdk(), "platform-tools")
	if err := os.MkdirAll(stale, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stale, "junk"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := f.run(f.opts()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(stale, "junk")); err == nil {
		t.Error("stale files of the unmarked install were kept")
	}
}

func TestExternalSDKRootIsRefused(t *testing.T) {
	pt, em, im := goodArchives(t)
	f := newFixture(t, pt, em, im)
	o := f.opts()
	o.SDKRoot = t.TempDir()
	_, err := BuildPlan(context.Background(), o)
	wantCode(t, err, errcode.PrerequisiteMissing)
	if !strings.Contains(err.Error(), "externally managed SDK") {
		t.Errorf("error = %v", err)
	}
	o.SDKRoot = f.sdk() // the managed root itself is fine
	if _, err := BuildPlan(context.Background(), o); err != nil {
		t.Errorf("managed root refused: %v", err)
	}
}

func TestPlanWithoutYesNeedsConfirmation(t *testing.T) {
	skipWindows(t)
	pt, em, im := goodArchives(t)
	f := newFixture(t, pt, em, im)
	o := f.opts()
	o.Yes = false
	_, err := f.run(o)
	wantCode(t, err, errcode.PrerequisiteMissing)
	if !strings.Contains(err.Error(), "re-run with --yes") {
		t.Errorf("error = %v", err)
	}
	f.mustNotExist("platform-tools")
}

func TestInteractiveAcceptanceShowsFullText(t *testing.T) {
	skipWindows(t)
	pt, em, im := goodArchives(t)
	f := newFixture(t, pt, em, im)
	o := f.opts()
	o.Yes, o.Accept, o.Interactive = false, nil, true
	var out bytes.Buffer
	o.Out = &out
	o.In = strings.NewReader("y\nyes\nyes\n")
	if _, err := f.run(o); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), licSDK) || !strings.Contains(out.String(), licImg) {
		t.Errorf("full licence texts were not printed:\n%s", out.String())
	}
	b, _ := os.ReadFile(filepath.Join(f.sdk(), licensesFileName))
	if !strings.Contains(string(b), `"mode": "interactive"`) {
		t.Errorf("records = %s", b)
	}
}

func TestInteractiveRefusalDeniesLicense(t *testing.T) {
	skipWindows(t)
	pt, em, im := goodArchives(t)
	f := newFixture(t, pt, em, im)
	o := f.opts()
	o.Yes, o.Accept, o.Interactive = false, nil, true
	o.Out = &bytes.Buffer{}
	o.In = strings.NewReader("y\nno\n")
	_, err := f.run(o)
	wantCode(t, err, errcode.PolicyDenied)
	f.mustNotExist("platform-tools")
}

func TestUnqualifiedArchiveIsRefused(t *testing.T) {
	pt, em, im := goodArchives(t)
	f := newFixture(t, pt, em, im)
	f.lock.AndroidSDK.Packages[0].Archives[0].SHA256 = ""
	_, err := BuildPlan(context.Background(), f.opts())
	wantCode(t, err, errcode.PrerequisiteMissing)
	if !strings.Contains(err.Error(), "archive not qualified for linux/x64") {
		t.Errorf("error = %v", err)
	}
}

func TestPlanWritesLicenseTexts(t *testing.T) {
	pt, em, im := goodArchives(t)
	f := newFixture(t, pt, em, im)
	plan, err := BuildPlan(context.Background(), f.opts())
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	plan.Print(&buf, i18n.EN)
	for _, l := range plan.Licenses {
		if l.Text == "" {
			t.Fatalf("licence %s has no text", l.ID)
		}
		path := filepath.Join(f.home, "licenses", l.ID+".txt")
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != l.Text {
			t.Errorf("%s holds %q, want the manifest text %q", path, b, l.Text)
		}
		if !strings.Contains(buf.String(), "    text: "+path+"\n") {
			t.Errorf("plan lacks the text line for %s:\n%s", l.ID, buf.String())
		}
		if runtime.GOOS != "windows" {
			if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
				t.Errorf("%s mode = %v, want 0600", path, fi.Mode().Perm())
			}
		}
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(filepath.Join(f.home, "licenses")); fi.Mode().Perm() != 0o700 {
			t.Errorf("licenses dir mode = %v, want 0700", fi.Mode().Perm())
		}
	}
}

func TestPlanLicenseWithoutTextOrSafeID(t *testing.T) {
	home := t.TempDir()
	p := &Plan{Location: filepath.Join(home, "android-sdk"), Licenses: []PlannedLicense{
		{ID: "offline", SHA256: "x"},
		{ID: "../evil", SHA256: "x", Text: "t"},
	}}
	var buf bytes.Buffer
	p.Print(&buf, i18n.EN)
	if n := strings.Count(buf.String(), "text: not available offline; see https://developer.android.com/studio/terms"); n != 2 {
		t.Errorf("notext lines = %d, want 2:\n%s", n, buf.String())
	}
	if _, err := os.Stat(filepath.Join(home, "licenses", "..", "evil.txt")); err == nil {
		t.Error("an unsafe licence id was written")
	}
}

func TestEmulatorAvailableAndFixRefusal(t *testing.T) {
	pt, em, im := goodArchives(t)
	f := newFixture(t, pt, em, im)
	if !EmulatorAvailable(f.lock, "linux", "amd64") {
		t.Error("linux/amd64 should have an emulator")
	}
	if EmulatorAvailable(f.lock, "windows", "arm64") {
		t.Error("windows/arm64 has no locked emulator archive")
	}
	o := f.opts()
	o.GOOS, o.GOARCH = "windows", "arm64"
	_, err := BuildPlan(context.Background(), o)
	wantCode(t, err, errcode.PrerequisiteMissing)
	want := i18n.T(i18n.EN, "doctor.fix.noemulator", "windows", "arm64")
	if !strings.Contains(err.Error(), want) {
		t.Errorf("error = %v, want %q", err, want)
	}
}

var sizeLine = regexp.MustCompile(`size: \d+ bytes, sha1 [0-9a-f]{40}, sha256 [0-9a-f]{64}`)

var diskLine = regexp.MustCompile(`Disk estimate: \d+ bytes`)

// withTV adds the android-tv manifest, the TV image archive and the fahis-tv-34 AVD to the fixture.
func (f *fixture) withTV(t *testing.T) []byte {
	t.Helper()
	tv := makeZip(t, []zipEntry{
		{name: "x86_64/system.img", body: "tv-img"},
		{name: "x86_64/source.properties", body: "Pkg.Revision=3\n"},
	})
	f.mu.Lock()
	f.archives["/android/repository/sys-img/android-tv/x86_64-34_r03.zip"] = tv
	f.tvXML = strings.NewReplacer("{{LICENSE_SDK}}", xmlText(licSDK), "{{TV_SIZE}}", itoa(len(tv)), "{{TV_SHA1}}", sha1hex(tv)).
		Replace(readRepoFixture(t, "sys-img2-3-tv.xml"))
	f.mu.Unlock()
	sdk := f.lock.AndroidSDK
	sdk.TVSystemImageRepositoryURL = f.base + "sys-img/android-tv/sys-img2-3.xml"
	sdk.Packages = append(sdk.Packages, buildinfo.SDKPackage{Path: "system-images;android-34;android-tv;x86_64", Revision: "3.0.0",
		License: "android-sdk-license", Archives: []buildinfo.SDKArchive{
			{URL: f.base + "sys-img/android-tv/x86_64-34_r03.zip", Size: int64(len(tv)), SHA1: sha1hex(tv), SHA256: sha256hex(tv)}}})
	sdk.TVAVD = &buildinfo.AVDSpec{Name: "fahis-tv-34", APILevel: 34, Tag: "android-tv", Device: "fahis-tv", RAMMb: 2048,
		DataPartitionMb: 4096, LCDWidth: 1920, LCDHeight: 1080, LCDDensity: 320, WriterVersion: 1}
	return tv
}

func TestTVPlanAndInstall(t *testing.T) {
	skipWindows(t)
	pt, em, im := goodArchives(t)
	f := newFixture(t, pt, em, im)
	tv := f.withTV(t)

	o := f.opts()
	o.AVD, o.Image = "fahis-tv-34", "system-images;android-34;android-tv;x86_64"
	plan, err := f.run(o)
	if err != nil {
		t.Fatal(err)
	}
	if plan.AVD.Name != "fahis-tv-34" || len(plan.Packages) != 3 || plan.Packages[2].Path != "system-images;android-34;android-tv;x86_64" {
		t.Fatalf("plan = %+v", plan)
	}
	if want := 9*int64(len(pt)+len(em)+len(tv)) + 4096<<20; plan.DiskBytes != want {
		t.Errorf("DiskBytes = %d, want %d", plan.DiskBytes, want)
	}
	if f.count("android-tv/sys-img2-3.xml") == 0 || f.count("google_apis/sys-img2-3.xml") != 0 {
		t.Errorf("the TV plan must read only the TV image manifest: %v", f.requests)
	}
	// The TV image uses android-sdk-license only: the arm translation licence is not needed.
	if len(plan.Licenses) != 1 || plan.Licenses[0].ID != "android-sdk-license" {
		t.Errorf("licenses = %+v", plan.Licenses)
	}
	for _, p := range []string{"system-images/android-34/android-tv/x86_64/system.img", "system-images/android-34/android-tv/x86_64/" + markerName,
		"system-images/android-34/android-tv/x86_64/package.xml", "avd/fahis-tv-34.ini", "avd/fahis-tv-34.avd/config.ini"} {
		if _, err := os.Stat(filepath.Join(f.sdk(), filepath.FromSlash(p))); err != nil {
			t.Errorf("missing %s: %v", p, err)
		}
	}
	px, _ := os.ReadFile(filepath.Join(f.sdk(), "system-images", "android-34", "android-tv", "x86_64", "package.xml"))
	if !strings.Contains(string(px), "<id>android-tv</id>") || !strings.Contains(string(px), "<display>Android TV</display>") {
		t.Errorf("package.xml = %s", px)
	}
	f.mustNotExist("system-images/android-35", "avd/fahis-api-35.ini")
}

func TestImageAndAVDSelectionErrors(t *testing.T) {
	pt, em, im := goodArchives(t)
	f := newFixture(t, pt, em, im)
	f.withTV(t)
	for name, tc := range map[string]struct{ avd, image, want string }{
		"unknown AVD":           {"custom-avd", "", "locked: fahis-api-35, fahis-tv-34"},
		"owner AVD":             {"Pixel_8", "", "not a locked AVD"},
		"unknown image":         {"", "system-images;android-99;google_apis;x86_64", "not a locked package"},
		"image of another AVD":  {"fahis-tv-34", "system-images;android-35;google_apis;x86_64", "not the image of AVD fahis-tv-34"},
		"tv image on phone AVD": {"fahis-api-35", "system-images;android-34;android-tv;x86_64", "not the image of AVD fahis-api-35"},
	} {
		o := f.opts()
		o.AVD, o.Image = tc.avd, tc.image
		before := f.total()
		_, err := f.run(o)
		wantCode(t, err, errcode.InvalidInput)
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
		if f.total() != before {
			t.Errorf("%s: a rejected selection made network requests", name)
		}
	}
}

func TestDefaultAVDWithPhoneImageStillWorks(t *testing.T) {
	skipWindows(t)
	pt, em, im := goodArchives(t)
	f := newFixture(t, pt, em, im)
	f.withTV(t)
	o := f.opts()
	o.AVD, o.Image = "fahis-api-35", "system-images;android-35;google_apis;x86_64"
	plan, err := f.run(o)
	if err != nil || plan.AVD.Name != "fahis-api-35" || plan.Packages[2].Path != "system-images;android-35;google_apis;x86_64" {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
}

func TestDiskEstimateUsesUnpackedSizeWhenLocked(t *testing.T) {
	skipWindows(t)
	pt, em, im := goodArchives(t)
	f := newFixture(t, pt, em, im)
	f.lock.AndroidSDK.Packages[2].Archives[0].UnpackedSize = 5000000
	plan, err := BuildPlan(context.Background(), f.opts())
	if err != nil {
		t.Fatal(err)
	}
	// platform-tools and emulator have no unpackedSize (8x); the image has 5000000.
	want := int64(len(pt))*9 + int64(len(em))*9 + int64(len(im)) + 5000000 + 6144<<20
	if plan.DiskBytes != want {
		t.Errorf("DiskBytes = %d, want %d", plan.DiskBytes, want)
	}
}

func TestExplicitImageOfOtherABIIsInvalidBeforeAnyRequest(t *testing.T) {
	skipWindows(t)
	pt, em, im := goodArchives(t)
	f := newFixture(t, pt, em, im)
	f.lock.AndroidSDK.Packages = append(f.lock.AndroidSDK.Packages, buildinfo.SDKPackage{
		Path: "system-images;android-35;google_apis;arm64-v8a", Revision: "9.0.0", License: "android-sdk-arm-dbt-license",
		Archives: []buildinfo.SDKArchive{{URL: f.base + "sys-img/google_apis/arm64-v8a-35_r09.zip", Size: 1}}})
	o := f.opts()
	o.Image = "system-images;android-35;google_apis;arm64-v8a"
	_, err := BuildPlan(context.Background(), o)
	wantCode(t, err, errcode.InvalidInput)
	if !strings.Contains(err.Error(), "is for arm64-v8a; this host runs x86_64 images") {
		t.Errorf("error = %v", err)
	}
	if n := f.total(); n != 0 {
		t.Errorf("%d HTTP requests before the image was rejected", n)
	}
}

func TestExplicitHostABIImageWithoutSHA256IsPrerequisiteMissing(t *testing.T) {
	skipWindows(t)
	pt, em, im := goodArchives(t)
	f := newFixture(t, pt, em, im)
	f.lock.AndroidSDK.Packages[2].Archives[0].SHA256 = ""
	o := f.opts()
	o.Image = "system-images;android-35;google_apis;x86_64"
	_, err := BuildPlan(context.Background(), o)
	wantCode(t, err, errcode.PrerequisiteMissing)
}

// otherHost is a second TLS server that the download package would allow but the SDK policy must not.
func otherHost(t *testing.T) (*httptest.Server, *int) {
	t.Helper()
	var mu sync.Mutex
	n := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		n++
		mu.Unlock()
		_, _ = w.Write([]byte("x"))
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	orig := download.AllowedHosts
	download.AllowedHosts = append(append([]string(nil), orig...), u.Host)
	t.Cleanup(func() { download.AllowedHosts = orig })
	return srv, &n
}

func TestManifestRedirectOffTheOfficialHostIsDenied(t *testing.T) {
	skipWindows(t)
	pt, em, im := goodArchives(t)
	f := newFixture(t, pt, em, im)
	other, hits := otherHost(t)
	f.mu.Lock()
	f.redirect = other.URL + "/x.xml"
	f.mu.Unlock()
	_, err := BuildPlan(context.Background(), f.opts())
	wantCode(t, err, errcode.PolicyDenied)
	if *hits != 0 {
		t.Errorf("the redirect target received %d requests", *hits)
	}
}

func TestArchiveRedirectOffTheOfficialHostIsDenied(t *testing.T) {
	skipWindows(t)
	pt, em, im := goodArchives(t)
	f := newFixture(t, pt, em, im)
	plan, err := BuildPlan(context.Background(), f.opts())
	if err != nil {
		t.Fatal(err)
	}
	other, hits := otherHost(t)
	f.mu.Lock()
	f.redirect = other.URL + "/x.zip"
	f.mu.Unlock()
	wantCode(t, Install(context.Background(), f.opts(), plan), errcode.PolicyDenied)
	if *hits != 0 {
		t.Errorf("the redirect target received %d requests", *hits)
	}
}

// cancelAfterBody serves a fabricated 200 response whose body cancels the context on its first read, so the
// cancellation lands while the manifest parser is mid-document.
type cancelAfterBody struct {
	body   []byte
	cancel context.CancelFunc
}

func (c cancelAfterBody) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{}, Request: req,
		Body: io.NopCloser(&cancelOnRead{r: bytes.NewReader(c.body), cancel: c.cancel}),
	}, nil
}

type cancelOnRead struct {
	r      io.Reader
	cancel context.CancelFunc
}

func (c *cancelOnRead) Read(p []byte) (int, error) {
	c.cancel()
	return c.r.Read(p)
}

func TestManifestParsingHonoursCancellation(t *testing.T) {
	skipWindows(t)
	pt, em, im := goodArchives(t)
	f := newFixture(t, pt, em, im)
	// A large but valid manifest: unknown elements are ignored, so only the token count grows.
	big := strings.Replace(f.repoXML, "</sdk:sdk-repository>", strings.Repeat("<pad/>", 20000)+"</sdk:sdk-repository>", 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	o := f.opts()
	o.Client = &http.Client{Transport: cancelAfterBody{body: []byte(big), cancel: cancel}}
	_, _, err := o.fetchManifest(ctx, f.base+"repository2-3.xml", "http://schemas.android.com/sdk/android/repo/repository2/03")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want one wrapping context.Canceled", err)
	}
}

func TestOpenManagedCreatesHome0700(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX modes")
	}
	home := filepath.Join(t.TempDir(), "newhome")
	root, err := InstallOptions{Home: home}.openManaged()
	if err != nil {
		t.Fatalf("openManaged: %v", err)
	}
	defer root.Close()
	fi, err := os.Stat(home)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o700 {
		t.Fatalf("home mode = %o, want 700", fi.Mode().Perm())
	}
}
