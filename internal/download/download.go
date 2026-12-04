// Package download fetches external artifacts over HTTPS with host allowlisting,
// bounded size, bounded redirects, and SHA-256 verification (SPEC §5.1, §17.4).
package download

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

const (
	defaultTimeout = 10 * time.Minute
	maxRedirects   = 5
)

// Request configures a verified HTTPS download.
type Request struct {
	URL      string
	SHA256   string        // lowercase hex, required
	MaxBytes int64         // required, > 0
	Timeout  time.Duration // default 10 min
	Dest     string        // final path; parent dir created 0700
	// Root, when set, confines Dest: Dest must lie strictly inside Root, and every directory from Root down to
	// Dest's parent must be a real directory (never a symlink); missing ones are created 0700. When empty, only
	// Dest's parent directory is checked.
	Root string
	// AllowedHosts, when non-nil, replaces the package AllowedHosts for the initial URL and every redirect.
	AllowedHosts []string
}

// AllowedHosts lists the hostnames permitted for downloads and redirects.
var AllowedHosts = []string{
	"github.com",
	"objects.githubusercontent.com",
	"release-assets.githubusercontent.com",
	"dl.google.com",
}

// Fetch downloads r.URL into r.Dest after verifying HTTPS, allowed hosts, redirect count, byte limit, and
// SHA-256 digest. If r.Dest is already a regular file (not a symlink) whose bytes re-verify, Fetch returns nil
// without a network call.
//
// Publication is atomic and race-free without locks: every call writes into its own exclusively created
// temporary file inside the (symlink-checked) cache directory, verifies the size and SHA-256 of that same file,
// and only then renames it onto the final name. A rename replaces a symlink at the final name rather than
// following it, so concurrent callers can only ever publish bytes they verified themselves.
func Fetch(ctx context.Context, c *http.Client, r Request) error {
	if err := validateRequest(r); err != nil {
		return err
	}
	dir, base, err := openCacheDir(r)
	if err != nil {
		return err
	}
	defer dir.Close()

	if matchesExisting(dir, base, r.SHA256, r.MaxBytes) {
		return nil
	}

	parsedURL, err := url.Parse(r.URL)
	if err != nil {
		return errcode.Wrap(errcode.InvalidInput, "invalid download URL", err)
	}
	if err := checkURL(parsedURL, r.AllowedHosts); err != nil {
		return err
	}

	timeout := r.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	client := http.Client{}
	if c != nil {
		client = *c
	}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > maxRedirects {
			return errcode.New(errcode.PolicyDenied, fmt.Sprintf("download exceeded %d redirects", maxRedirects))
		}
		return checkURL(req.URL, r.AllowedHosts)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.URL, nil)
	if err != nil {
		return errcode.Wrap(errcode.InvalidInput, "build download request", err)
	}

	resp, err := client.Do(req)
	if err != nil {
		if _, ok := errcode.As(err); ok {
			return err
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			return errcode.Wrap(errcode.ActionTimeout, "download timed out", err)
		}
		return errcode.Wrap(errcode.DriverError, "download request failed", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return errcode.New(errcode.DriverError, fmt.Sprintf("download HTTP %d", resp.StatusCode))
	}

	tmpName, f, err := createTemp(dir)
	if err != nil {
		return errcode.Wrap(errcode.DriverError, "create temporary download file", err)
	}
	published := false
	defer func() {
		_ = f.Close()
		if !published {
			_ = dir.Remove(tmpName)
		}
	}()

	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, r.MaxBytes+1))
	if copyErr != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(copyErr, context.DeadlineExceeded) {
			return errcode.Wrap(errcode.ActionTimeout, "download timed out", copyErr)
		}
		return errcode.Wrap(errcode.DriverError, "read download body", copyErr)
	}
	if n > r.MaxBytes {
		return errcode.New(errcode.ResourceLimit, fmt.Sprintf("download exceeds %d bytes", r.MaxBytes))
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != r.SHA256 {
		return errcode.New(errcode.PolicyDenied, fmt.Sprintf("checksum mismatch: got %s, want %s", got, r.SHA256))
	}
	if err := f.Sync(); err != nil {
		return errcode.Wrap(errcode.DriverError, "sync temporary download file", err)
	}
	// Verify the bytes that are actually in the file we are about to publish, not only the stream we wrote.
	if ok, err := verifyOpenFile(f, r.SHA256, r.MaxBytes); err != nil {
		return errcode.Wrap(errcode.DriverError, "re-read temporary download file", err)
	} else if !ok {
		return errcode.New(errcode.PolicyDenied, "temporary download file changed before publication")
	}
	if err := f.Close(); err != nil {
		return errcode.Wrap(errcode.DriverError, "close temporary download file", err)
	}
	if err := dir.Rename(tmpName, base); err != nil {
		return errcode.Wrap(errcode.DriverError, "publish verified download", err)
	}
	published = true
	return nil
}

// openCacheDir resolves r.Dest into a directory handle and a base name. Every directory between the root and
// Dest's parent is checked with Lstat to be a real directory (created 0700 when missing); a symlink anywhere in
// that chain is POLICY_DENIED. The returned *os.Root also refuses any later path that escapes it.
func openCacheDir(r Request) (*os.Root, string, error) {
	dest, err := filepath.Abs(r.Dest)
	if err != nil {
		return nil, "", errcode.Wrap(errcode.InvalidInput, "resolve download Dest", err)
	}
	parent, base := filepath.Split(dest)
	parent = filepath.Clean(parent)
	if base == "" || base == "." || base == ".." {
		return nil, "", errcode.New(errcode.InvalidInput, fmt.Sprintf("download Dest %q has no file name", r.Dest))
	}
	root := parent
	if r.Root != "" {
		if root, err = filepath.Abs(r.Root); err != nil {
			return nil, "", errcode.Wrap(errcode.InvalidInput, "resolve download Root", err)
		}
	}
	rel, err := filepath.Rel(root, parent)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return nil, "", errcode.New(errcode.PolicyDenied, fmt.Sprintf("download Dest %q is outside Root %q", r.Dest, r.Root))
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, "", errcode.Wrap(errcode.DriverError, "create download root", err)
	}
	if err := requireRealDir(os.Lstat(root)); err != nil {
		return nil, "", errcode.Wrap(errcode.PolicyDenied, fmt.Sprintf("download root %q", root), err)
	}
	cur, err := os.OpenRoot(root)
	if err != nil {
		return nil, "", errcode.Wrap(errcode.DriverError, "open download root", err)
	}
	if rel != "." {
		for _, comp := range strings.Split(rel, string(filepath.Separator)) {
			if _, err := cur.Lstat(comp); errors.Is(err, fs.ErrNotExist) {
				if err := cur.Mkdir(comp, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
					_ = cur.Close()
					return nil, "", errcode.Wrap(errcode.DriverError, "create download directory", err)
				}
			}
			if err := requireRealDir(cur.Lstat(comp)); err != nil {
				_ = cur.Close()
				return nil, "", errcode.Wrap(errcode.PolicyDenied, fmt.Sprintf("download directory component %q", comp), err)
			}
			next, err := cur.OpenRoot(comp)
			_ = cur.Close()
			if err != nil {
				return nil, "", errcode.Wrap(errcode.DriverError, "open download directory", err)
			}
			cur = next
		}
	}
	return cur, base, nil
}

func requireRealDir(info fs.FileInfo, err error) error {
	if err != nil {
		return err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return errors.New("is a symlink")
	}
	if !info.IsDir() {
		return errors.New("is not a directory")
	}
	return nil
}

// createTemp exclusively creates a uniquely named ".dl-*" file in dir (the os.CreateTemp pattern, confined
// to the directory handle).
func createTemp(dir *os.Root) (string, *os.File, error) {
	for range 16 {
		var b [12]byte
		if _, err := rand.Read(b[:]); err != nil {
			return "", nil, err
		}
		name := ".dl-" + hex.EncodeToString(b[:])
		f, err := dir.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", nil, err
		}
		return name, f, nil
	}
	return "", nil, errors.New("could not create a unique temporary file")
}

// verifyOpenFile re-reads f from the start and reports whether it holds at most maxBytes bytes hashing to wantSHA.
func verifyOpenFile(f *os.File, wantSHA string, maxBytes int64) (bool, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return false, err
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, maxBytes+1))
	if err != nil {
		return false, err
	}
	return n <= maxBytes && hex.EncodeToString(h.Sum(nil)) == wantSHA, nil
}

func validateRequest(r Request) error {
	if strings.TrimSpace(r.URL) == "" {
		return errcode.New(errcode.InvalidInput, "download URL is required")
	}
	if !isLowerHex64(r.SHA256) {
		return errcode.New(errcode.InvalidInput, "download SHA256 must be 64 lowercase hex characters")
	}
	if r.MaxBytes <= 0 {
		return errcode.New(errcode.InvalidInput, "download MaxBytes must be positive")
	}
	if strings.TrimSpace(r.Dest) == "" {
		return errcode.New(errcode.InvalidInput, "download Dest is required")
	}
	return nil
}

func isLowerHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func checkURL(u *url.URL, hosts []string) error {
	if hosts == nil {
		hosts = AllowedHosts
	}
	if u == nil || !strings.EqualFold(u.Scheme, "https") {
		return errcode.New(errcode.PolicyDenied, "download URL must use https")
	}
	host := u.Hostname()
	if host == "" {
		return errcode.New(errcode.PolicyDenied, "download URL host is empty")
	}
	for _, allowed := range hosts {
		if strings.EqualFold(host, allowed) || strings.EqualFold(u.Host, allowed) {
			return nil
		}
	}
	return errcode.New(errcode.PolicyDenied, fmt.Sprintf("download host %q is not allowed", host))
}

// matchesExisting reports a cache hit only when base is a regular file (Lstat: never a symlink), the file
// opened is that same file, and its bytes re-verify.
func matchesExisting(dir *os.Root, base, wantSHA string, maxBytes int64) bool {
	info, err := dir.Lstat(base)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxBytes {
		return false
	}
	f, err := dir.Open(base)
	if err != nil {
		return false
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return false
	}
	ok, err := verifyOpenFile(f, wantSHA, maxBytes)
	return err == nil && ok
}
