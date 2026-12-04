package apple

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

type tarEntry struct {
	name     string
	typeflag byte
	body     string
	mode     int64
	link     string
}

func makeTGZ(t *testing.T, entries []tarEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Typeflag: e.typeflag, Mode: e.mode, Linkname: e.link}
		if e.typeflag == tar.TypeReg {
			h.Size = int64(len(e.body))
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if e.typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func goodEntries() []tarEntry {
	return []tarEntry{
		{name: "package/", typeflag: tar.TypeDir, mode: 0o755},
		{name: "package/WebDriverAgent.xcodeproj/", typeflag: tar.TypeDir, mode: 0o755},
		{name: "package/WebDriverAgent.xcodeproj/project.pbxproj", typeflag: tar.TypeReg, body: "// pbx", mode: 0o666},
		{name: "package/Scripts/run.sh", typeflag: tar.TypeReg, body: "#!/bin/sh\n", mode: 0o700},
	}
}

func lockFor(b []byte, url string) LockedSource {
	sum := sha256.Sum256(b)
	return LockedSource{Name: "wda", Version: "1.2.3", URL: url, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(b))}
}

func serve(t *testing.T, body []byte, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits != nil {
			hits.Add(1)
		}
		w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestEnsureWDASourceGoodPathAndCache(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the local Apple driver (xcodebuild, simctl, WDA) runs only on macOS; Windows controllers reach iOS through a worker (SPEC 14)")
	}
	tgz := makeTGZ(t, goodEntries())
	var hits atomic.Int32
	srv := serve(t, tgz, &hits)
	src := lockFor(tgz, srv.URL)
	cache := t.TempDir()

	dir, err := EnsureWDASource(t.Context(), srv.Client(), src, cache)
	if err != nil {
		t.Fatal(err)
	}
	if dir != filepath.Join(cache, "wda", "1.2.3", "package") {
		t.Fatalf("dir = %s", dir)
	}
	st, err := os.Stat(filepath.Join(dir, "Scripts", "run.sh"))
	if err != nil || st.Mode().Perm() != 0o755 {
		t.Fatalf("run.sh = %v, %v", st, err)
	}
	st, err = os.Stat(filepath.Join(dir, "WebDriverAgent.xcodeproj", "project.pbxproj"))
	if err != nil || st.Mode().Perm() != 0o644 {
		t.Fatalf("pbxproj = %v, %v", st, err)
	}
	v, _ := os.ReadFile(filepath.Join(cache, "wda", "1.2.3", ".verified"))
	if strings.TrimSpace(string(v)) != src.SHA256 {
		t.Fatalf(".verified = %q", v)
	}
	// No temp leftovers beside package and .verified.
	ents, _ := os.ReadDir(filepath.Join(cache, "wda", "1.2.3"))
	if len(ents) != 2 {
		t.Fatalf("leftovers: %v", ents)
	}
	if hits.Load() != 1 {
		t.Fatalf("hits = %d", hits.Load())
	}
	// Second call trusts .verified and makes no request.
	srv.Close()
	dir2, err := EnsureWDASource(t.Context(), srv.Client(), src, cache)
	if err != nil || dir2 != dir || hits.Load() != 1 {
		t.Fatalf("cached call = %s, %v, hits %d", dir2, err, hits.Load())
	}
}

func TestEnsureWDASourceUnverifiedDirIsReplaced(t *testing.T) {
	tgz := makeTGZ(t, goodEntries())
	var hits atomic.Int32
	srv := serve(t, tgz, &hits)
	src := lockFor(tgz, srv.URL)
	cache := t.TempDir()
	stale := filepath.Join(cache, "wda", "1.2.3", "package")
	if err := os.MkdirAll(filepath.Join(stale, "WebDriverAgent.xcodeproj"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(stale, "planted"), []byte("x"), 0o644)
	if _, err := EnsureWDASource(t.Context(), srv.Client(), src, cache); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 1 {
		t.Fatal("an unverified directory was trusted")
	}
	if _, err := os.Stat(filepath.Join(stale, "planted")); err == nil {
		t.Fatal("stale file survived")
	}
}

func TestEnsureWDASourceWrongHash(t *testing.T) {
	tgz := makeTGZ(t, goodEntries())
	srv := serve(t, tgz, nil)
	src := lockFor(tgz, srv.URL)
	src.SHA256 = strings.Repeat("0", 64)
	cache := t.TempDir()
	_, err := EnsureWDASource(t.Context(), srv.Client(), src, cache)
	wantCode(t, err, errcode.PolicyDenied)
	if _, err := os.Stat(filepath.Join(cache, "wda", "1.2.3", "package")); err == nil {
		t.Fatal("unverified archive was extracted")
	}
}

func TestEnsureWDASourceOversizeAndShort(t *testing.T) {
	tgz := makeTGZ(t, goodEntries())
	srv := serve(t, append(append([]byte{}, tgz...), 0), nil)
	src := lockFor(tgz, srv.URL)
	_, err := EnsureWDASource(t.Context(), srv.Client(), src, t.TempDir())
	wantCode(t, err, errcode.ResourceLimit)

	srv2 := serve(t, tgz[:len(tgz)-1], nil)
	src2 := lockFor(tgz, srv2.URL)
	_, err = EnsureWDASource(t.Context(), srv2.Client(), src2, t.TempDir())
	wantCode(t, err, errcode.PolicyDenied)

	src3 := lockFor(tgz, srv.URL)
	src3.Size = maxSourceDownload + 1
	_, err = EnsureWDASource(t.Context(), srv.Client(), src3, t.TempDir())
	wantCode(t, err, errcode.InvalidInput)
}

func TestEnsureWDASourceHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	_, err := EnsureWDASource(t.Context(), srv.Client(), LockedSource{Name: "w", Version: "1", URL: srv.URL, Size: 10, SHA256: "ab"}, t.TempDir())
	wantCode(t, err, errcode.DriverError)
}

func TestEnsureWDASourceMissingProject(t *testing.T) {
	tgz := makeTGZ(t, []tarEntry{{name: "package/README.md", typeflag: tar.TypeReg, body: "x", mode: 0o644}})
	srv := serve(t, tgz, nil)
	cache := t.TempDir()
	_, err := EnsureWDASource(t.Context(), srv.Client(), lockFor(tgz, srv.URL), cache)
	wantCode(t, err, errcode.DriverError)
	if _, err := os.Stat(filepath.Join(cache, "wda", "1.2.3", "package")); err == nil {
		t.Fatal("package without a project was cached")
	}
}

func TestEnsureWDASourceBadVersion(t *testing.T) {
	_, err := EnsureWDASource(t.Context(), nil, LockedSource{Version: "../x", Size: 1}, t.TempDir())
	wantCode(t, err, errcode.InvalidInput)
}

func TestExtractRejectsEscapes(t *testing.T) {
	for _, name := range []string{"../evil", "package/../../evil", "/etc/evil", `package\..\evil`} {
		dest := t.TempDir()
		tgz := makeTGZ(t, []tarEntry{{name: name, typeflag: tar.TypeReg, body: "x", mode: 0o644}})
		wantCode(t, extractTGZ(bytes.NewReader(tgz), dest), errcode.PolicyDenied)
		if _, err := os.Stat(filepath.Join(filepath.Dir(dest), "evil")); err == nil {
			t.Fatalf("%q escaped", name)
		}
	}
}

func TestSafeNameNUL(t *testing.T) {
	_, err := safeName("package/a\x00b")
	wantCode(t, err, errcode.PolicyDenied)
	if n, err := safeName("./package//x/"); err != nil || n != "package/x" {
		t.Fatalf("safeName = %q, %v", n, err)
	}
}

func TestExtractSkipsLinksAndCounts(t *testing.T) {
	dest := t.TempDir()
	tgz := makeTGZ(t, []tarEntry{
		{name: "package/a.txt", typeflag: tar.TypeReg, body: "a", mode: 0o644},
		{name: "package/link", typeflag: tar.TypeSymlink, link: "/etc/passwd"},
		{name: "package/hard", typeflag: tar.TypeLink, link: "package/a.txt"},
		{name: "package/dev", typeflag: tar.TypeChar},
	})
	n, err := extractTGZCount(bytes.NewReader(tgz), dest)
	if err != nil || n != 3 {
		t.Fatalf("skipped = %d, err %v", n, err)
	}
	if _, err := os.Lstat(filepath.Join(dest, "package", "link")); err == nil {
		t.Fatal("symlink was created")
	}
	if _, err := os.Lstat(filepath.Join(dest, "package", "hard")); err == nil {
		t.Fatal("hard link was created")
	}
	if b, _ := os.ReadFile(filepath.Join(dest, "package", "a.txt")); string(b) != "a" {
		t.Fatal("regular file missing")
	}
}

func TestExtractLimits(t *testing.T) {
	var many []tarEntry
	for i := 0; i <= maxExtractEntries; i++ {
		many = append(many, tarEntry{name: "package/d" + strings.Repeat("x", i%7) + "/", typeflag: tar.TypeDir, mode: 0o755})
	}
	wantCode(t, extractTGZ(bytes.NewReader(makeTGZ(t, many)), t.TempDir()), errcode.ResourceLimit)

	big := strings.Repeat("a", 1<<20)
	var files []tarEntry
	for i := 0; i < 65; i++ {
		files = append(files, tarEntry{name: "package/f" + strings.Repeat("y", i), typeflag: tar.TypeReg, body: big, mode: 0o644})
	}
	wantCode(t, extractTGZ(bytes.NewReader(makeTGZ(t, files)), t.TempDir()), errcode.ResourceLimit)
}

func TestExtractTruncatedAndNotGzip(t *testing.T) {
	tgz := makeTGZ(t, goodEntries())
	wantCode(t, extractTGZ(bytes.NewReader(tgz[:len(tgz)/2]), t.TempDir()), errcode.DriverError)
	wantCode(t, extractTGZ(strings.NewReader("not gzip"), t.TempDir()), errcode.DriverError)
}

func TestEnsureWDASourceTruncatedGzipWithMatchingHash(t *testing.T) {
	tgz := makeTGZ(t, goodEntries())
	cut := tgz[:len(tgz)/2]
	srv := serve(t, cut, nil)
	cache := t.TempDir()
	_, err := EnsureWDASource(t.Context(), srv.Client(), lockFor(cut, srv.URL), cache)
	wantCode(t, err, errcode.DriverError)
	if _, err := os.Stat(filepath.Join(cache, "wda", "1.2.3", ".verified")); err == nil {
		t.Fatal(".verified written for a broken archive")
	}
}

func TestLockedWDASourcePinned(t *testing.T) {
	if len(WDASource.SHA256) != 64 || WDASource.Size <= 0 || WDASource.Size > maxSourceDownload || WDASource.Version != "16.16.0" {
		t.Fatalf("WDASource = %+v", WDASource)
	}
	if !strings.HasSuffix(WDASource.URL, "appium-webdriveragent-16.16.0.tgz") {
		t.Fatalf("URL = %s", WDASource.URL)
	}
}

// rawTGZ writes the headers only (no bodies), so a header may claim any size.
func rawTGZ(t *testing.T, hdrs ...*tar.Header) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, h := range hdrs {
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg && h.Size > 0 && h.Size < 1024 {
			if _, err := tw.Write(bytes.Repeat([]byte("a"), int(h.Size))); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExtractSizeOverflowIsLimit(t *testing.T) {
	tgz := rawTGZ(t,
		&tar.Header{Name: "package/a.txt", Typeflag: tar.TypeReg, Mode: 0o644, Size: 10},
		&tar.Header{Name: "package/huge", Typeflag: tar.TypeReg, Mode: 0o644, Size: math.MaxInt64})
	dest := t.TempDir()
	wantCode(t, extractTGZ(bytes.NewReader(tgz), dest), errcode.ResourceLimit)
	if _, err := os.Stat(filepath.Join(dest, "package", "huge")); err == nil {
		t.Fatal("the oversized entry was written")
	}
}

func TestExtractCountsGlobalHeaders(t *testing.T) {
	var hdrs []*tar.Header
	for i := 0; i <= maxExtractEntries; i++ {
		hdrs = append(hdrs, &tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": "x"}})
	}
	hdrs = append(hdrs, &tar.Header{Name: "package/late.txt", Typeflag: tar.TypeReg, Mode: 0o644, Size: 1})
	dest := t.TempDir()
	wantCode(t, extractTGZ(bytes.NewReader(rawTGZ(t, hdrs...)), dest), errcode.ResourceLimit)
	if _, err := os.Stat(filepath.Join(dest, "package", "late.txt")); err == nil {
		t.Fatal("an entry past the limit was written")
	}
}
