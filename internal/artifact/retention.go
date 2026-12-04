package artifact

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// Kind classifies an entry.
type Kind string

// Kinds.
const (
	KindSessionArtifact   Kind = "session_artifact"   // <artifacts>/sessions/<id>/art_*.png|mp4
	KindBaselineCandidate Kind = "baseline_candidate" // <runs>/<runId>/candidates/**/*.png
	KindTool              Kind = "tool"               // <home>/cache/** regular files
)

// Entry states.
const (
	EntryKept      = "kept"      // younger than the cutoff
	EntryExpired   = "expired"   // eligible: prune deletes it
	EntryActive    = "active"    // in a session that is active: never pruned
	EntryProtected = "protected" // tool cache or inside the baselines dir: never pruned
)

// Entry is one listed file.
type Entry struct {
	Root    string    `json:"root"` // "artifacts", "runs" or "cache"
	Path    string    `json:"path"` // slash path relative to that root
	Kind    Kind      `json:"kind"`
	State   string    `json:"state"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"` // UTC
}

// Roots are the directories retention manages.
type Roots struct {
	Artifacts string
	Runs      string
	Baselines string
	Cache     string
	Leases    string
}

// Policy is the retention rule.
type Policy struct {
	OlderThan   time.Duration
	Now         func() time.Time
	ActiveGrace time.Duration
}

// DefaultActiveGrace is how long an unclosed journal keeps its session active.
const DefaultActiveGrace = 24 * time.Hour

var (
	sessionFilePattern = regexp.MustCompile(`^art_[0-9a-f]{16}\.(png|mp4)$`)
	journalName        = "journal.jsonl"
)

func (p Policy) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

// ActiveSessions returns the session ids named by readable lease records in dir.
func ActiveSessions(leasesDir string) (map[string]bool, error) {
	out := map[string]bool{}
	ents, err := os.ReadDir(leasesDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return out, nil
		}
		return nil, err
	}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".lock") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(leasesDir, e.Name()))
		if err != nil || len(strings.TrimSpace(string(data))) == 0 {
			continue
		}
		var rec struct {
			SessionID string `json:"sessionId"`
		}
		if json.Unmarshal(data, &rec) != nil || rec.SessionID == "" {
			continue
		}
		out[rec.SessionID] = true
	}
	return out, nil
}

// journalOpen reports whether <root>/<dir> holds a journal without a session_end line modified after cutoff.
func journalOpen(root *os.Root, dir string, after time.Time) bool {
	name := filepath.Join(dir, journalName)
	fi, err := root.Lstat(name)
	if err != nil || !fi.Mode().IsRegular() || !fi.ModTime().After(after) {
		return false
	}
	f, err := root.Open(name)
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for sc.Scan() {
		var line struct {
			Kind string `json:"kind"`
		}
		if json.Unmarshal(sc.Bytes(), &line) == nil && line.Kind == "session_end" {
			return false
		}
	}
	return true
}

func within(dir, p string) bool {
	if dir == "" {
		return false
	}
	r, err := filepath.Rel(dir, p)
	return err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) && !filepath.IsAbs(r)
}

// resolved returns p with symlinks evaluated, or abs(p) when that fails (for example, p does not exist).
func resolved(p string) string {
	if p == "" {
		return ""
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		if a, err := filepath.Abs(r); err == nil {
			return a
		}
		return r
	}
	return abs(p)
}

func abs(p string) string {
	if p == "" {
		return ""
	}
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return p
}

// Scan lists every artifact and tool-cache file with its state, sorted by (Root, Path).
func Scan(r Roots, p Policy) ([]Entry, error) {
	if p.OlderThan <= 0 {
		return nil, errcode.New(errcode.InvalidInput, "retention age must be greater than zero")
	}
	grace := p.ActiveGrace
	if grace == 0 {
		grace = DefaultActiveGrace
	}
	now := p.now()
	cutoff := now.Add(-p.OlderThan)
	baselines := resolved(r.Baselines)
	leases, err := ActiveSessions(r.Leases)
	if err != nil {
		return nil, err
	}
	var out []Entry

	add := func(root, rel string, kind Kind, fi fs.FileInfo, state string) {
		out = append(out, Entry{Root: root, Path: rel, Kind: kind, State: state, Size: fi.Size(), ModTime: fi.ModTime().UTC()})
	}
	ageState := func(fi fs.FileInfo) string {
		if !fi.ModTime().After(cutoff) {
			return EntryExpired
		}
		return EntryKept
	}
	// walk visits the regular files under <base>/<sub> through a handle on base (slash paths relative to base),
	// skipping symlinks and the baselines dir. A component that resolves outside base is refused by the handle,
	// never followed.
	walk := func(base, sub string, visit func(root *os.Root, rel string, fi fs.FileInfo)) error {
		if base == "" {
			return nil
		}
		root, err := os.OpenRoot(base)
		if err != nil {
			return nil
		}
		defer root.Close()
		if fi, err := root.Lstat(filepath.FromSlash(sub)); err != nil || !fi.IsDir() {
			return nil
		}
		return fs.WalkDir(root.FS(), sub, func(rel string, d fs.DirEntry, err error) error {
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				return err
			}
			if within(baselines, filepath.Join(base, filepath.FromSlash(rel))) {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if d.Type()&fs.ModeSymlink != 0 {
				return nil
			}
			if d.IsDir() || !d.Type().IsRegular() {
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				return nil
			}
			visit(root, rel, fi)
			return nil
		})
	}

	// Session artifacts.
	artBase := resolved(r.Artifacts)
	activeCache := map[string]bool{}
	if artBase != "" {
		err := walk(artBase, "sessions", func(root *os.Root, rel string, fi fs.FileInfo) {
			parts := strings.Split(rel, "/")
			if len(parts) != 3 || !sessionFilePattern.MatchString(parts[2]) {
				return
			}
			sid := parts[1]
			active, seen := activeCache[sid]
			if !seen {
				active = leases[sid] || journalOpen(root, filepath.Join("sessions", sid), now.Add(-grace))
				activeCache[sid] = active
			}
			state := ageState(fi)
			if active {
				state = EntryActive
			}
			add("artifacts", rel, KindSessionArtifact, fi, state)
		})
		if err != nil {
			return nil, err
		}
	}

	// Baseline candidates.
	if runs := resolved(r.Runs); runs != "" {
		err := walk(runs, ".", func(_ *os.Root, rel string, fi fs.FileInfo) {
			parts := strings.Split(rel, "/")
			if len(parts) < 3 || parts[1] != "candidates" || !strings.HasSuffix(parts[len(parts)-1], ".png") {
				return
			}
			add("runs", rel, KindBaselineCandidate, fi, ageState(fi))
		})
		if err != nil {
			return nil, err
		}
	}

	// Tool caches.
	if cache := resolved(r.Cache); cache != "" {
		err := walk(cache, ".", func(_ *os.Root, rel string, fi fs.FileInfo) {
			add("cache", rel, KindTool, fi, EntryProtected)
		})
		if err != nil {
			return nil, err
		}
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Root != out[j].Root {
			return out[i].Root < out[j].Root
		}
		return out[i].Path < out[j].Path
	})
	return out, nil
}

// Prune deletes the EntryExpired entries of Scan (unless dryRun), writing a tombstone before each removal.
// It returns the expired entries (deleted, or that would be deleted); on a failure it returns those pruned so far.
// Reading, the tombstone and the removal go through a handle on the managed root with the entry's root-relative
// path, so a directory swapped for a symlink after the scan is refused (and reported), never followed.
func Prune(r Roots, p Policy, dryRun bool) ([]Entry, error) {
	entries, err := Scan(r, p)
	if err != nil {
		return nil, err
	}
	bases := map[string]string{"artifacts": resolved(r.Artifacts), "runs": resolved(r.Runs)}
	roots := map[string]*os.Root{}
	defer func() {
		for _, rt := range roots {
			_ = rt.Close()
		}
	}()
	done := []Entry{}
	for _, e := range entries {
		if e.State != EntryExpired {
			continue
		}
		if dryRun {
			done = append(done, e)
			continue
		}
		rt := roots[e.Root]
		if rt == nil {
			if rt, err = os.OpenRoot(bases[e.Root]); err != nil {
				return done, errcode.Wrap(errcode.DriverError, fmt.Sprintf("cannot open the %s directory", e.Root), err)
			}
			roots[e.Root] = rt
		}
		name := filepath.FromSlash(e.Path)
		data, err := readRegular(rt, name)
		if err != nil {
			return done, errcode.Wrap(errcode.DriverError, fmt.Sprintf("cannot read %s/%s", e.Root, e.Path), err)
		}
		sum := sha256.Sum256(data)
		ts, _ := json.Marshal(Tombstone{Path: e.Path, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(data)),
			ExpiredAt: p.now().UTC(), Reason: "retention"})
		if err := writeTombstone(rt, name+TombstoneSuffix, append(ts, '\n')); err != nil && !errors.Is(err, fs.ErrExist) {
			return done, errcode.Wrap(errcode.DriverError, fmt.Sprintf("cannot write tombstone for %s/%s", e.Root, e.Path), err)
		}
		if err := rt.Remove(name); err != nil {
			return done, errcode.Wrap(errcode.DriverError, fmt.Sprintf("cannot delete %s/%s", e.Root, e.Path), err)
		}
		done = append(done, e)
	}
	return done, nil
}

// readRegular reads name beneath root, which must be a regular file (a symlink is refused).
func readRegular(root *os.Root, name string) ([]byte, error) {
	fi, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", filepath.ToSlash(name))
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// writeTombstone creates name beneath root exclusively (0600) with data; a partial file is removed. An existing
// tombstone fails with an error matching fs.ErrExist.
func writeTombstone(root *os.Root, name string, data []byte) error {
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = root.Remove(name)
	}
	return werr
}
