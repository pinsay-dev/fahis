// Package artifact stores binary artifacts under confined roots and applies retention (SPEC §17.3, §17.5).
package artifact

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/safefs"
)

// IDPrefix starts every artifact id.
const IDPrefix = "art_"

var idPattern = regexp.MustCompile(`^art_[0-9a-f]{16}$`)

// NewID returns "art_" + 16 lowercase hex chars from crypto/rand (8 bytes). Opaque, never a bearer credential.
func NewID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return IDPrefix + hex.EncodeToString(b[:]), nil
}

// ValidID reports whether id matches ^art_[0-9a-f]{16}$.
func ValidID(id string) bool { return idPattern.MatchString(id) }

// Stored describes one written artifact.
type Stored struct {
	ID       string
	Path     string // absolute path of the written file
	MimeType string
	SHA256   string // lowercase hex of the bytes written
	Size     int64
}

func errStore() error { return errcode.New(errcode.DriverError, "artifact could not be stored") }

// Put writes data to <root>/<relDir>/<NewID()>.<ext> with exclusive creation, mode 0600, creating root and relDir
// (and parents) with 0700. relDir is slash-separated; every write goes through a handle on root, so a symlinked or
// swapped directory below root cannot redirect it (refused as DRIVER_ERROR "artifact could not be stored"). ext is
// "png" or "mp4" (anything else is INVALID_INPUT). On any write or close error the partial file is removed.
func Put(root, relDir, ext, mimeType string, data []byte) (Stored, error) {
	if ext != "png" && ext != "mp4" {
		return Stored{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("unsupported artifact extension %q", ext))
	}
	id, err := NewID()
	if err != nil {
		return Stored{}, err
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return Stored{}, errStore()
	}
	r, err := safefs.Open(absRoot)
	if err != nil {
		return Stored{}, errcode.New(errcode.DriverError, "artifact directory could not be created")
	}
	defer r.Close()
	rel := path.Join(relDir, id+"."+ext)
	if err := writeExclusiveIn(r, rel, data); err != nil {
		return Stored{}, errStore()
	}
	sum := sha256.Sum256(data)
	return Stored{ID: id, Path: r.Path(rel), MimeType: mimeType, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(data))}, nil
}

// Confine joins root and a slash-separated relative path and returns the absolute result. It rejects (INVALID_INPUT,
// message naming rel) an unsafe rel or a result that resolves outside root through a symlink.
func Confine(root, rel string) (string, error) {
	bad := func(why string) error {
		return errcode.New(errcode.InvalidInput, fmt.Sprintf("artifact path %q is not allowed: %s", rel, why))
	}
	switch {
	case rel == "":
		return "", bad("empty")
	case len(rel) > 256:
		return "", bad("too long")
	case filepath.IsAbs(rel) || strings.HasPrefix(rel, "/"):
		return "", bad("absolute")
	case filepath.VolumeName(rel) != "":
		return "", bad("volume name")
	case strings.ContainsRune(rel, '\\'):
		return "", bad("backslash")
	case strings.ContainsRune(rel, 0):
		return "", bad("NUL")
	}
	for _, seg := range strings.Split(rel, "/") {
		switch seg {
		case "":
			return "", bad("empty segment")
		case ".", "..":
			return "", bad("dot segment")
		}
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", bad("root")
	}
	full := filepath.Join(absRoot, filepath.FromSlash(rel))
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", bad("root does not resolve")
	}
	// Resolve the longest existing prefix of full.
	prefix := full
	for {
		if _, err := os.Lstat(prefix); err == nil {
			break
		}
		parent := filepath.Dir(prefix)
		if parent == prefix {
			return "", bad("no existing prefix")
		}
		prefix = parent
	}
	realPrefix, err := filepath.EvalSymlinks(prefix)
	if err != nil {
		return "", bad("does not resolve")
	}
	r, err := filepath.Rel(realRoot, realPrefix)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) || filepath.IsAbs(r) {
		return "", bad("outside root")
	}
	return full, nil
}

// WriteFileExclusive writes data to path (0600, O_EXCL; parent dirs created 0700).
func WriteFileExclusive(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return err
	}
	return nil
}

// writeExclusiveIn writes data to rel beneath r (0600, exclusive creation; parent dirs created 0700); a partial
// file is removed.
func writeExclusiveIn(r *safefs.Root, rel string, data []byte) error {
	if err := r.MkdirAll(path.Dir(rel), 0o700); err != nil {
		return err
	}
	f, err := r.CreateExcl(rel, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = r.Remove(rel)
		return err
	}
	if err := f.Close(); err != nil {
		_ = r.Remove(rel)
		return err
	}
	return nil
}

// Tombstone replaces a pruned binary: written next to it as <file>.expired.json (0600) so reports can say "expired".
type Tombstone struct {
	Path      string    `json:"path"` // slash path relative to the root it was pruned from
	SHA256    string    `json:"sha256"`
	Size      int64     `json:"size"`
	ExpiredAt time.Time `json:"expiredAt"` // UTC
	Reason    string    `json:"reason"`    // always "retention"
}

// TombstoneSuffix is appended to a pruned file's name.
const TombstoneSuffix = ".expired.json"

// State is where an artifact stands.
type State string

// States.
const (
	StatePresent State = "present"
	StateExpired State = "expired" // file absent, tombstone present
	StateMissing State = "missing" // neither
)

// StateOf reports the state of root/rel (rel checked with Confine; an invalid rel is StateMissing).
func StateOf(root, rel string) State {
	p, err := Confine(root, rel)
	if err != nil {
		return StateMissing
	}
	if fi, err := os.Lstat(p); err == nil && fi.Mode().IsRegular() {
		return StatePresent
	}
	if fi, err := os.Lstat(p + TombstoneSuffix); err == nil && fi.Mode().IsRegular() {
		return StateExpired
	}
	return StateMissing
}
