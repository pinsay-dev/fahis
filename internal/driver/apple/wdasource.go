package apple

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const (
	maxSourceDownload = 32 << 20
	maxExtractEntries = 4000
	maxExtractBytes   = 64 << 20
	wdaProject        = "WebDriverAgent.xcodeproj"
)

var versionRE = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+-]{0,63}$`)

// EnsureWDASource returns the extracted WDA project dir under cacheDir/wda/<version>/package, downloading and
// verifying it first when absent. A present dir is trusted only if cacheDir/wda/<version>/.verified holds the SHA-256.
// hc nil uses a client with a 5 minute timeout.
func EnsureWDASource(ctx context.Context, hc *http.Client, src LockedSource, cacheDir string) (string, error) {
	if !versionRE.MatchString(src.Version) || cacheDir == "" {
		return "", errcode.New(errcode.InvalidInput, "WDA source version or cache directory is not valid")
	}
	if src.Size <= 0 || src.Size > maxSourceDownload {
		return "", errcode.New(errcode.InvalidInput, fmt.Sprintf("locked source size must be 1..%d bytes", maxSourceDownload))
	}
	dir := filepath.Join(cacheDir, "wda", src.Version)
	pkg := filepath.Join(dir, "package")
	verified := filepath.Join(dir, ".verified")

	if sourceVerified(dir, src) {
		return pkg, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", errcode.Wrap(errcode.DriverError, "cannot create the WDA cache directory", err)
	}
	tgz, err := download(ctx, hc, src, dir)
	if err != nil {
		return "", err
	}
	defer os.Remove(tgz)

	tmp, err := os.MkdirTemp(dir, "extract-")
	if err != nil {
		return "", errcode.Wrap(errcode.DriverError, "cannot create a temporary extraction directory", err)
	}
	defer os.RemoveAll(tmp)
	f, err := os.Open(tgz)
	if err != nil {
		return "", errcode.Wrap(errcode.DriverError, "cannot reopen the downloaded WDA archive", err)
	}
	defer f.Close()
	if _, err := extractTGZCount(f, tmp); err != nil {
		return "", err
	}
	if st, err := os.Stat(filepath.Join(tmp, "package", wdaProject)); err != nil || !st.IsDir() {
		return "", errcode.New(errcode.DriverError, "the WDA archive has no package/"+wdaProject)
	}
	_ = os.Remove(verified)
	if err := os.RemoveAll(pkg); err != nil {
		return "", errcode.Wrap(errcode.DriverError, "cannot replace the cached WDA source", err)
	}
	if err := os.Rename(filepath.Join(tmp, "package"), pkg); err != nil {
		return "", errcode.Wrap(errcode.DriverError, "cannot move the WDA source into the cache", err)
	}
	vtmp := verified + ".tmp"
	if err := os.WriteFile(vtmp, []byte(src.SHA256+"\n"), 0o644); err != nil {
		return "", errcode.Wrap(errcode.DriverError, "cannot record the WDA source hash", err)
	}
	if err := os.Rename(vtmp, verified); err != nil {
		return "", errcode.Wrap(errcode.DriverError, "cannot record the WDA source hash", err)
	}
	return pkg, nil
}

// sourceVerified reports whether dir (cacheDir/wda/<version>) holds the verified, extracted src.
func sourceVerified(dir string, src LockedSource) bool {
	b, err := os.ReadFile(filepath.Join(dir, ".verified"))
	if err != nil || strings.TrimSpace(string(b)) != src.SHA256 {
		return false
	}
	st, err := os.Stat(filepath.Join(dir, "package", wdaProject))
	return err == nil && st.IsDir()
}

// VerifiedWDASource returns cacheDir/wda/<version>/package when EnsureWDASource already downloaded and verified
// src there (the .verified file holds src.SHA256 and the project exists); otherwise PREREQUISITE_MISSING
// "WebDriverAgent is not built for iOS; run `fahis doctor --fix --platform ios` once". It never downloads.
func VerifiedWDASource(cacheDir string, src LockedSource) (string, error) {
	if versionRE.MatchString(src.Version) && cacheDir != "" {
		dir := filepath.Join(cacheDir, "wda", src.Version)
		if sourceVerified(dir, src) {
			return filepath.Join(dir, "package"), nil
		}
	}
	return "", errcode.New(errcode.PrerequisiteMissing, "WebDriverAgent is not built for iOS; run `fahis doctor --fix --platform ios` once")
}

// WDADerivedData is the derived data directory for p: cacheDir/wda/<version>/dd-ios or dd-tvos.
func WDADerivedData(cacheDir string, src LockedSource, p driver.Platform) string {
	return filepath.Join(cacheDir, "wda", src.Version, "dd-"+string(p))
}

// download fetches src.URL into a temp file in dir, checking the size cap, the exact size and the SHA-256.
func download(ctx context.Context, hc *http.Client, src LockedSource, dir string) (string, error) {
	if hc == nil {
		hc = &http.Client{Timeout: 5 * time.Minute}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.URL, nil)
	if err != nil {
		return "", errcode.New(errcode.InvalidInput, "locked source URL is not valid")
	}
	resp, err := hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", errcode.Wrap(errcode.ActionTimeout, "WDA download was cancelled", ctx.Err())
		}
		return "", errcode.New(errcode.DriverError, "WDA download failed: "+clip(err.Error(), 200))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", errcode.New(errcode.DriverError, fmt.Sprintf("WDA download answered HTTP %d", resp.StatusCode))
	}
	if resp.ContentLength > src.Size {
		return "", errcode.New(errcode.ResourceLimit, "WDA download is larger than the locked size")
	}
	f, err := os.CreateTemp(dir, "download-*.tgz")
	if err != nil {
		return "", errcode.Wrap(errcode.DriverError, "cannot create a temporary download file", err)
	}
	ok := false
	defer func() {
		f.Close()
		if !ok {
			os.Remove(f.Name())
		}
	}()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, src.Size+1))
	if err != nil {
		if ctx.Err() != nil {
			return "", errcode.Wrap(errcode.ActionTimeout, "WDA download was cancelled", ctx.Err())
		}
		return "", errcode.New(errcode.DriverError, "WDA download was interrupted")
	}
	if n > src.Size {
		return "", errcode.New(errcode.ResourceLimit, "WDA download is larger than the locked size")
	}
	if n != src.Size {
		return "", errcode.New(errcode.PolicyDenied, fmt.Sprintf("WDA download is %d bytes, locked size is %d", n, src.Size))
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != src.SHA256 {
		return "", errcode.New(errcode.PolicyDenied, "WDA download does not match the locked SHA-256")
	}
	ok = true
	return f.Name(), nil
}

// extractTGZ extracts a gzip tar into dest with the limits of EnsureWDASource.
func extractTGZ(r io.Reader, dest string) error {
	_, err := extractTGZCount(r, dest)
	return err
}

// extractTGZCount is extractTGZ and also returns how many symlinks, hard links and special entries it skipped.
func extractTGZCount(r io.Reader, dest string) (skipped int, err error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return 0, errcode.Wrap(errcode.DriverError, "WDA archive is not a gzip file", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	entries := 0
	var total int64
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return skipped, nil
		}
		if err != nil {
			return skipped, errcode.Wrap(errcode.DriverError, "WDA archive is damaged", err)
		}
		if entries++; entries > maxExtractEntries {
			return skipped, errcode.New(errcode.ResourceLimit, fmt.Sprintf("WDA archive has more than %d entries", maxExtractEntries))
		}
		if hdr.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		rel, err := safeName(hdr.Name)
		if err != nil {
			return skipped, err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if rel == "" {
				continue
			}
			if err := os.MkdirAll(filepath.Join(dest, filepath.FromSlash(rel)), 0o755); err != nil {
				return skipped, errcode.Wrap(errcode.DriverError, "cannot create a WDA source directory", err)
			}
		case tar.TypeReg:
			if rel == "" {
				return skipped, errcode.New(errcode.PolicyDenied, "WDA archive entry has an empty name")
			}
			if hdr.Size < 0 || hdr.Size > maxExtractBytes-total {
				return skipped, errcode.New(errcode.ResourceLimit, fmt.Sprintf("WDA archive expands beyond %d bytes", maxExtractBytes))
			}
			total += hdr.Size
			mode := os.FileMode(0o644)
			if hdr.Mode&0o111 != 0 {
				mode = 0o755
			}
			if err := writeFile(filepath.Join(dest, filepath.FromSlash(rel)), tr, hdr.Size, mode); err != nil {
				return skipped, err
			}
		default: // symlinks, hard links, devices, fifos
			skipped++
		}
	}
}

// safeName cleans an archive entry name to a slash path inside the destination; "" means the root itself.
func safeName(name string) (string, error) {
	if strings.ContainsRune(name, 0) || strings.HasPrefix(name, "/") || strings.Contains(name, `\`) || filepath.IsAbs(name) {
		return "", errcode.New(errcode.PolicyDenied, "WDA archive entry name is not allowed")
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." {
			return "", errcode.New(errcode.PolicyDenied, "WDA archive entry name is not allowed")
		}
	}
	c := path.Clean(name)
	if c == "." {
		return "", nil
	}
	return c, nil
}

func writeFile(p string, r io.Reader, size int64, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return errcode.Wrap(errcode.DriverError, "cannot create a WDA source directory", err)
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return errcode.Wrap(errcode.DriverError, "cannot create a WDA source file", err)
	}
	n, err := io.Copy(f, io.LimitReader(r, size))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return errcode.Wrap(errcode.DriverError, "WDA archive is damaged", err)
	}
	if n != size {
		return errcode.New(errcode.DriverError, "WDA archive is truncated")
	}
	return os.Chmod(p, mode)
}
