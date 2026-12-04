package doctor

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// extractLimits bound one archive extraction (SPEC §16.2 "bounded safe extraction").
type extractLimits struct {
	MaxEntries int
	MaxTotal   int64 // total uncompressed bytes
	MaxEntry   int64 // one entry's uncompressed bytes

	afterEntry func(index int) // test seam, called before entry index is handled
}

// The android-34 TV image unpacks to 8.7 GB (system.img alone 8.6 GB), so the bounds sit above that.
var defaultExtractLimits = extractLimits{MaxEntries: 200_000, MaxTotal: 12 << 30, MaxEntry: 10 << 30}

const maxSymlinkTarget = 4096

type zipSymlink struct{ name, target string }

// extractZip unpacks the zip read from r (size bytes) into the existing empty directory dst and returns the name of the archive's
// single top-level directory. It rejects absolute names, ".." segments, backslashes, NUL bytes, duplicate names,
// entries outside the single top directory, symlinks that could resolve outside it, and anything over lim. The
// declared sizes are checked first and the real bytes are counted while copying, so a lying header cannot exceed
// the caps. Symlinks are created last, after every file, so no later write can pass through one.
// Every write goes through dst, so nothing lands outside it.
func extractZip(ctx context.Context, r io.ReaderAt, size int64, dst *os.Root, lim extractLimits) (string, error) {
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return "", errcode.Wrap(errcode.PolicyDenied, "archive is not a readable zip", err)
	}
	if len(zr.File) > lim.MaxEntries {
		return "", errcode.New(errcode.ResourceLimit, fmt.Sprintf("archive has more than %d entries", lim.MaxEntries))
	}

	var (
		top      string
		declared uint64
		seen     = make(map[string]bool, len(zr.File))
		links    = map[string]bool{}
	)
	for _, f := range zr.File {
		name, isDir, err := cleanEntryName(f.Name)
		if err != nil {
			return "", err
		}
		first, _, _ := strings.Cut(name, "/")
		if top == "" {
			top = first
		} else if first != top {
			return "", errcode.New(errcode.PolicyDenied, "archive has more than one top-level entry")
		}
		if !strings.Contains(name, "/") && !isDir {
			return "", errcode.New(errcode.PolicyDenied, "archive has a file outside its top-level directory")
		}
		if seen[name] {
			return "", errcode.New(errcode.PolicyDenied, fmt.Sprintf("archive has a duplicate entry %q", name))
		}
		seen[name] = true
		if f.Mode()&fs.ModeSymlink != 0 {
			links[name] = true
		}
		if f.UncompressedSize64 > uint64(lim.MaxEntry) {
			return "", errcode.New(errcode.ResourceLimit, fmt.Sprintf("archive entry %q exceeds %d bytes", name, lim.MaxEntry))
		}
		declared += f.UncompressedSize64
		if declared > uint64(lim.MaxTotal) {
			return "", errcode.New(errcode.ResourceLimit, fmt.Sprintf("archive exceeds %d uncompressed bytes", lim.MaxTotal))
		}
	}
	if top == "" {
		return "", errcode.New(errcode.PolicyDenied, "archive is empty")
	}
	for name := range seen {
		// No entry may live below a symlink entry.
		for p := path.Dir(name); p != "." && p != "/"; p = path.Dir(p) {
			if links[p] {
				return "", errcode.New(errcode.PolicyDenied, fmt.Sprintf("archive entry %q lies below the symlink %q", name, p))
			}
		}
	}

	var (
		total   int64
		pending []zipSymlink
	)
	for i, f := range zr.File {
		if lim.afterEntry != nil {
			lim.afterEntry(i)
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		name, isDir, _ := cleanEntryName(f.Name)
		target := filepath.FromSlash(name)
		switch {
		case f.Mode()&fs.ModeSymlink != 0:
			link, err := readLinkTarget(f)
			if err != nil {
				return "", err
			}
			if err := checkLinkTarget(name, link, links); err != nil {
				return "", err
			}
			pending = append(pending, zipSymlink{name: name, target: link})
		case isDir || f.Mode().IsDir():
			if err := dst.MkdirAll(target, 0o755); err != nil {
				return "", errcode.Wrap(errcode.DriverError, "create directory from archive", err)
			}
		case f.Mode().IsRegular():
			n, err := extractFile(ctx, dst, f, target, lim.MaxEntry, lim.MaxTotal-total)
			total += n
			if err != nil {
				return "", err
			}
		default:
			return "", errcode.New(errcode.PolicyDenied, fmt.Sprintf("archive entry %q is not a file, directory or symlink", name))
		}
	}
	for _, l := range pending {
		if err := dst.MkdirAll(filepath.Dir(filepath.FromSlash(l.name)), 0o755); err != nil {
			return "", errcode.Wrap(errcode.DriverError, "create directory from archive", err)
		}
		if err := dst.Symlink(filepath.FromSlash(l.target), filepath.FromSlash(l.name)); err != nil {
			return "", errcode.Wrap(errcode.DriverError, "create symlink from archive", err)
		}
	}
	return top, nil
}

// cleanEntryName validates one zip entry name and returns it without a trailing slash.
func cleanEntryName(raw string) (name string, isDir bool, err error) {
	bad := func(why string) error {
		return errcode.New(errcode.PolicyDenied, fmt.Sprintf("unsafe archive entry name %q: %s", raw, why))
	}
	if raw == "" {
		return "", false, bad("empty")
	}
	if strings.ContainsRune(raw, 0) {
		return "", false, bad("contains NUL")
	}
	if strings.ContainsRune(raw, '\\') {
		return "", false, bad("contains a backslash")
	}
	if strings.HasPrefix(raw, "/") {
		return "", false, bad("absolute")
	}
	if len(raw) >= 2 && raw[1] == ':' && (raw[0]|0x20 >= 'a' && raw[0]|0x20 <= 'z') {
		return "", false, bad("drive letter")
	}
	isDir = strings.HasSuffix(raw, "/")
	trimmed := strings.TrimSuffix(raw, "/")
	for _, seg := range strings.Split(trimmed, "/") {
		switch seg {
		case "", ".", "..":
			return "", false, bad("empty, dot or parent segment")
		}
	}
	return trimmed, isDir, nil
}

func readLinkTarget(f *zip.File) (string, error) {
	if f.UncompressedSize64 > maxSymlinkTarget {
		return "", errcode.New(errcode.PolicyDenied, fmt.Sprintf("symlink %q has an oversized target", f.Name))
	}
	rc, err := f.Open()
	if err != nil {
		return "", errcode.Wrap(errcode.PolicyDenied, "read symlink entry", err)
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, maxSymlinkTarget+1))
	if err != nil || len(b) > maxSymlinkTarget {
		return "", errcode.New(errcode.PolicyDenied, fmt.Sprintf("symlink %q has an unreadable or oversized target", f.Name))
	}
	return string(b), nil
}

// checkLinkTarget accepts a symlink only when its target is relative, resolves lexically inside the archive's top
// directory, and passes through no other symlink of the archive (so lexical and physical resolution agree).
func checkLinkTarget(name, target string, links map[string]bool) error {
	bad := func(why string) error {
		return errcode.New(errcode.PolicyDenied, fmt.Sprintf("archive symlink %q -> %q: %s", name, target, why))
	}
	if target == "" || strings.ContainsRune(target, 0) || strings.ContainsRune(target, '\\') {
		return bad("invalid target")
	}
	if strings.HasPrefix(target, "/") || (len(target) >= 2 && target[1] == ':') {
		return bad("absolute target")
	}
	// Walk the target one segment at a time: ".." must not climb out of the top directory, and no segment but
	// the last may be another symlink (so "link/.." cannot mean something else on disk than it does lexically).
	cur := strings.Split(path.Dir(name), "/")
	viaLink := false
	for _, seg := range strings.Split(target, "/") {
		if viaLink {
			return bad("target passes through another symlink")
		}
		switch seg {
		case "", ".":
		case "..":
			if len(cur) <= 1 {
				return bad("target escapes the package directory")
			}
			cur = cur[:len(cur)-1]
		default:
			cur = append(cur, seg)
			viaLink = links[strings.Join(cur, "/")]
		}
	}
	return nil
}

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// extractFile copies one entry, counting real bytes and stopping at entryCap or totalLeft.
func extractFile(ctx context.Context, dst *os.Root, f *zip.File, target string, entryCap, totalLeft int64) (int64, error) {
	if err := dst.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return 0, errcode.Wrap(errcode.DriverError, "create directory from archive", err)
	}
	perm := os.FileMode(0o644)
	if f.Mode()&0o111 != 0 {
		perm = 0o755
	}
	rc, err := f.Open()
	if err != nil {
		return 0, errcode.Wrap(errcode.PolicyDenied, "open archive entry", err)
	}
	defer rc.Close()
	out, err := dst.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return 0, errcode.Wrap(errcode.DriverError, "create file from archive", err)
	}
	limit := min(entryCap, totalLeft)
	n, err := io.Copy(out, io.LimitReader(ctxReader{ctx, rc}, limit+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if n > limit {
		return n, errcode.New(errcode.ResourceLimit, fmt.Sprintf("archive entry %q exceeds its size limit", f.Name))
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return n, err
		}
		return n, errcode.Wrap(errcode.PolicyDenied, fmt.Sprintf("archive entry %q is corrupt", f.Name), err)
	}
	// os.OpenFile applies the umask; make the executable bit exact.
	if err := dst.Chmod(target, perm); err != nil {
		return n, errcode.Wrap(errcode.DriverError, "set file mode", err)
	}
	return n, nil
}
