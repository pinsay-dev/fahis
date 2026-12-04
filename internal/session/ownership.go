// Package session owns sessions, device leases, serialization and recovery.
package session

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/process"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

var validOwnershipName = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

// ProcessIdentity identifies a process beyond its PID: a reused PID never matches.
type ProcessIdentity struct {
	PID       int32 `json:"pid"`
	CreatedMs int64 `json:"createdMs"` // gopsutil process.CreateTime()
}

// CurrentIdentity returns the process identity for pid, or an error if the process does not exist.
func CurrentIdentity(pid int32) (ProcessIdentity, error) {
	if pid <= 0 {
		return ProcessIdentity{}, errcode.New(errcode.InvalidInput, fmt.Sprintf("invalid pid %d", pid))
	}
	proc, err := process.NewProcess(pid)
	if err != nil {
		return ProcessIdentity{}, fmt.Errorf("process %d: %w", pid, err)
	}
	createdMs, err := proc.CreateTime()
	if err != nil {
		return ProcessIdentity{}, fmt.Errorf("process %d create time: %w", pid, err)
	}
	return ProcessIdentity{
		PID:       pid,
		CreatedMs: createdMs,
	}, nil
}

// Alive reports whether the process still exists and has the same start timestamp.
func (p ProcessIdentity) Alive() bool {
	if p.PID <= 0 || p.CreatedMs <= 0 {
		return false
	}
	cur, err := CurrentIdentity(p.PID)
	if err != nil {
		return false
	}
	return cur.CreatedMs == p.CreatedMs
}

// Ownership records a resource started by Fahis along with the identities of the
// started process and the Fahis process that started it.
type Ownership struct {
	Kind        string          `json:"kind"`                  // "android-emulator"
	Resource    string          `json:"resource"`              // e.g. "emulator-5556" (the serial)
	Name        string          `json:"name"`                  // AVD name
	ConsolePort int             `json:"consolePort,omitempty"` // emulator console port; the serial is emulator-<port>
	Process     ProcessIdentity `json:"process"`               // the emulator process
	Owner       ProcessIdentity `json:"owner"`                 // the fahis process that started it
	SessionID   string          `json:"sessionId,omitempty"`
	StartedAt   time.Time       `json:"startedAt"`
}

// validate checks that a decoded record is complete and describes exactly (kind, resource).
func (o Ownership) validate(kind, resource string) error {
	if o.Kind != kind || o.Resource != resource {
		return fmt.Errorf("record describes %s/%s, not %s/%s", o.Kind, o.Resource, kind, resource)
	}
	if !validOwnershipName.MatchString(o.Name) {
		return fmt.Errorf("record name %q is invalid", o.Name)
	}
	if o.Process.PID <= 0 || o.Process.CreatedMs <= 0 {
		return errors.New("record process identity is incomplete")
	}
	if o.ConsolePort < 0 || o.ConsolePort > 65535 {
		return fmt.Errorf("record console port %d is invalid", o.ConsolePort)
	}
	return nil
}

// OwnershipStore persists ownership records under Dir (typically $FAHIS_HOME/run/owned).
type OwnershipStore struct{ Dir string }

func (s OwnershipStore) recordPath(kind, resource string) (string, error) {
	if strings.TrimSpace(s.Dir) == "" {
		return "", errcode.New(errcode.InvalidInput, "ownership store directory is required")
	}
	if !validOwnershipName.MatchString(kind) {
		return "", errcode.New(errcode.InvalidInput, fmt.Sprintf("invalid ownership kind %q", kind))
	}
	if !validOwnershipName.MatchString(resource) {
		return "", errcode.New(errcode.InvalidInput, fmt.Sprintf("invalid ownership resource %q", resource))
	}
	return filepath.Join(s.Dir, kind+"-"+resource+".json"), nil
}

// Put writes o atomically to <Dir>/<kind>-<resource>.json with mode 0600 in a 0700 directory.
func (s OwnershipStore) Put(o Ownership) error {
	target, err := s.recordPath(o.Kind, o.Resource)
	if err != nil {
		return err
	}
	if err := o.validate(o.Kind, o.Resource); err != nil {
		return errcode.Wrap(errcode.InvalidInput, "invalid ownership record", err)
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return fmt.Errorf("create ownership dir: %w", err)
	}
	data, err := json.MarshalIndent(o, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal ownership record: %w", err)
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(s.Dir, ".tmp-ownership-*")
	if err != nil {
		return fmt.Errorf("create temp ownership file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = os.Remove(tmpPath)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("chmod temp ownership file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("write temp ownership file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("sync temp ownership file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return fmt.Errorf("close temp ownership file: %w", err)
	}
	if err := os.Rename(tmpPath, target); err != nil {
		cleanup()
		return fmt.Errorf("rename ownership file: %w", err)
	}
	return nil
}

// Get reads the ownership record for (kind, resource). It returns ok=false when absent. A record is trusted
// only when Lstat shows a regular file (never a symlink) directly inside Dir, it decodes strictly (no unknown,
// duplicate or case-confusable members, no trailing data), and it names exactly (kind, resource) with a complete
// process identity. Anything else is POLICY_DENIED and the file is left in place.
func (s OwnershipStore) Get(kind, resource string) (Ownership, bool, error) {
	target, err := s.recordPath(kind, resource)
	if err != nil {
		return Ownership{}, false, err
	}
	o, err := readRecord(target, kind, resource)
	if errors.Is(err, os.ErrNotExist) {
		return Ownership{}, false, nil
	}
	if err != nil {
		return Ownership{}, false, err
	}
	return o, true, nil
}

const maxRecordBytes = 64 << 10

func readRecord(path, kind, resource string) (Ownership, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Ownership{}, err
		}
		return Ownership{}, fmt.Errorf("stat ownership record: %w", err)
	}
	if !info.Mode().IsRegular() {
		return Ownership{}, errcode.New(errcode.PolicyDenied, fmt.Sprintf("ownership record %s is not a regular file (mode %v)", filepath.Base(path), info.Mode().Type()))
	}
	f, err := os.Open(path)
	if err != nil {
		return Ownership{}, fmt.Errorf("open ownership record: %w", err)
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return Ownership{}, errcode.New(errcode.PolicyDenied, fmt.Sprintf("ownership record %s changed while opening", filepath.Base(path)))
	}
	data, err := io.ReadAll(io.LimitReader(f, maxRecordBytes+1))
	if err != nil {
		return Ownership{}, fmt.Errorf("read ownership record: %w", err)
	}
	var o Ownership
	if err := strictjson.Decode(data, &o, strictjson.Options{MaxBytes: maxRecordBytes}); err != nil {
		return Ownership{}, errcode.Wrap(errcode.PolicyDenied, fmt.Sprintf("ownership record %s is malformed", filepath.Base(path)), err)
	}
	if err := o.validate(kind, resource); err != nil {
		return Ownership{}, errcode.Wrap(errcode.PolicyDenied, fmt.Sprintf("ownership record %s rejected", filepath.Base(path)), err)
	}
	return o, nil
}

// Delete removes the ownership record for (kind, resource). Missing records are not an error.
func (s OwnershipStore) Delete(kind, resource string) error {
	target, err := s.recordPath(kind, resource)
	if err != nil {
		return err
	}
	if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("delete ownership record: %w", err)
	}
	return nil
}

// List returns all ownership records currently stored in Dir.
func (s OwnershipStore) List() ([]Ownership, error) {
	if strings.TrimSpace(s.Dir) == "" {
		return nil, errcode.New(errcode.InvalidInput, "ownership store directory is required")
	}
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("list ownership dir: %w", err)
	}
	var records []Ownership
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".json") {
			continue // temp files, port claims (*.claim) and claim locks (*.claim.lock)
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return nil, errcode.New(errcode.PolicyDenied, fmt.Sprintf("ownership record %s is a symlink", name))
		}
		kind, resource, ok := splitRecordName(strings.TrimSuffix(name, ".json"))
		if !ok {
			return nil, errcode.New(errcode.PolicyDenied, fmt.Sprintf("unexpected ownership file %s", name))
		}
		o, err := readRecord(filepath.Join(s.Dir, name), kind, resource)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		records = append(records, o)
	}
	return records, nil
}

// knownKinds lists the record kinds whose "<kind>-<resource>" file names List can split unambiguously.
var knownKinds = []string{"android-emulator"}

func splitRecordName(stem string) (kind, resource string, ok bool) {
	for _, k := range knownKinds {
		if r, found := strings.CutPrefix(stem, k+"-"); found && validOwnershipName.MatchString(r) {
			return k, r, true
		}
	}
	return "", "", false
}

// ClaimRecord is the content of a claim file: who holds the reservation.
type ClaimRecord struct {
	Kind     string          `json:"kind"`
	Resource string          `json:"resource"`
	Owner    ProcessIdentity `json:"owner"`
}

// Claim reserves (kind, resource) across Fahis processes with a <Dir>/<kind>-<resource>.claim file holding the
// current process identity. It returns ok=false when another live process holds the claim. A claim whose holder is
// no longer alive (or whose content is unreadable and older than a minute) is stale and is replaced.
//
// The whole check-and-replace (and every release) runs under an OS-held exclusive lock on the stable lock file
// <claim>.lock, which is never renamed or removed: flock(2) LOCK_EX on unix, LockFileEx on Windows, released by the
// OS when its holder dies. So there is never a takeover or recovery step outside the exclusion: at most one caller
// judges and replaces a given claim at a time. Release the claim with the returned function.
func (s OwnershipStore) Claim(kind, resource string) (release func() error, ok bool, err error) {
	target, err := s.recordPath(kind, resource)
	if err != nil {
		return nil, false, err
	}
	claimPath := strings.TrimSuffix(target, ".json") + ".claim"
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return nil, false, fmt.Errorf("create ownership dir: %w", err)
	}
	self, err := CurrentIdentity(int32(os.Getpid()))
	if err != nil {
		return nil, false, err
	}
	data, err := json.Marshal(ClaimRecord{Kind: kind, Resource: resource, Owner: self})
	if err != nil {
		return nil, false, err
	}
	unlock, err := lockClaim(claimPath)
	if err != nil {
		return nil, false, err
	}
	defer unlock()

	for attempt := 0; attempt < 2; attempt++ {
		f, err := os.OpenFile(claimPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			// Identity from the open handle (see replaceStale): a path-based FileInfo on Windows would resolve
			// claimPath at release time and match whatever claim is there then.
			info, serr := f.Stat()
			if err := writeClaimFile(f, data); err != nil || serr != nil {
				_ = os.Remove(claimPath)
				if serr != nil {
					return nil, false, fmt.Errorf("stat claim: %w", serr)
				}
				return nil, false, fmt.Errorf("write claim: %w", err)
			}
			return claimRelease(claimPath, info), true, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, false, fmt.Errorf("create claim: %w", err)
		}
		staleInfo, staleData, stale, gone := readStaleClaim(claimPath)
		if gone {
			continue // removed by something outside the lock: try the exclusive create once more
		}
		if !stale {
			return nil, false, nil
		}
		return s.replaceStale(claimPath, staleInfo, staleData, data)
	}
	return nil, false, nil
}

// replaceStale renames a new claim holding data over the stale claim at claimPath (identified by staleInfo and
// staleData). The caller holds the claim lock; the re-check only guards against writers that ignore the lock.
func (s OwnershipStore) replaceStale(claimPath string, staleInfo os.FileInfo, staleData, data []byte) (func() error, bool, error) {
	tmp, err := os.CreateTemp(s.Dir, ".tmp-claim-*")
	if err != nil {
		return nil, false, fmt.Errorf("create claim: %w", err)
	}
	tmpPath := tmp.Name()
	renamed := false
	defer func() {
		if !renamed {
			_ = os.Remove(tmpPath)
		}
	}()
	// The claim's identity comes from the open handle, before the rename: on Windows a FileInfo from a path loads
	// its file ID lazily from that path, and tmpPath no longer exists once it is renamed over claimPath.
	mine, err := tmp.Stat()
	if err != nil {
		_ = tmp.Close()
		return nil, false, fmt.Errorf("stat claim: %w", err)
	}
	if err := writeClaimFile(tmp, data); err != nil {
		return nil, false, fmt.Errorf("write claim: %w", err)
	}
	cur, err := os.Lstat(claimPath)
	if err != nil || !os.SameFile(staleInfo, cur) {
		return nil, false, nil
	}
	curData, err := readClaimBytes(claimPath)
	if err != nil || !bytes.Equal(curData, staleData) {
		return nil, false, nil
	}
	if err := os.Rename(tmpPath, claimPath); err != nil {
		return nil, false, fmt.Errorf("take over claim: %w", err)
	}
	renamed = true
	return claimRelease(claimPath, mine), true, nil
}

// lockClaim opens (creating it if needed) the stable lock file <claimPath>.lock and takes an exclusive OS lock on
// it, blocking until it is free. The returned function releases the lock and closes the file; the file itself is
// never removed or renamed, so every caller locks the same file. A lock path that is not a regular file is refused.
func lockClaim(claimPath string) (func(), error) {
	lockPath := claimPath + ".lock"
	if info, err := os.Lstat(lockPath); err == nil && !info.Mode().IsRegular() {
		return nil, errcode.New(errcode.PolicyDenied, fmt.Sprintf("claim lock %s is not a regular file (mode %v)", filepath.Base(lockPath), info.Mode().Type()))
	}
	f, err := os.OpenFile(lockPath, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open claim lock: %w", err)
	}
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() {
		_ = f.Close()
		return nil, errcode.New(errcode.PolicyDenied, fmt.Sprintf("claim lock %s is not a regular file", filepath.Base(lockPath)))
	}
	if after, err := os.Lstat(lockPath); err != nil || !os.SameFile(opened, after) {
		_ = f.Close()
		return nil, errcode.New(errcode.PolicyDenied, fmt.Sprintf("claim lock %s changed while opening", filepath.Base(lockPath)))
	}
	if err := lockFile(f); err != nil {
		_ = f.Close()
		return nil, err
	}
	return func() {
		_ = unlockFile(f)
		_ = f.Close()
	}, nil
}

func writeClaimFile(f *os.File, data []byte) error {
	_, werr := f.Write(data)
	serr := f.Sync()
	cerr := f.Close()
	return errors.Join(werr, serr, cerr)
}

func readClaimBytes(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxRecordBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxRecordBytes {
		return nil, errors.New("claim too large")
	}
	return data, nil
}

// claimRelease returns the release function for the claim file described by info: under the claim lock, it
// removes only that file.
func claimRelease(claimPath string, info os.FileInfo) func() error {
	var once sync.Once
	var relErr error
	return func() error {
		once.Do(func() {
			unlock, err := lockClaim(claimPath)
			if err != nil {
				relErr = fmt.Errorf("release claim: %w", err)
				return
			}
			defer unlock()
			cur, err := os.Lstat(claimPath)
			if errors.Is(err, os.ErrNotExist) {
				return
			}
			if err != nil {
				relErr = err
				return
			}
			if !os.SameFile(info, cur) {
				return
			}
			if err := os.Remove(claimPath); err != nil && !errors.Is(err, os.ErrNotExist) {
				relErr = fmt.Errorf("release claim: %w", err)
			}
		})
		return relErr
	}
}

// readStaleClaim reads the claim at path and reports whether it is stale, with the file and the exact bytes the
// decision was made on. gone reports that the claim no longer exists. The returned FileInfo comes from the open
// handle, so its identity is the file that was read even on Windows, where a FileInfo from a path loads its file
// ID lazily from whatever the path names when it is compared.
func readStaleClaim(path string) (info os.FileInfo, data []byte, stale, gone bool) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, false, true
	}
	if err != nil || !info.Mode().IsRegular() {
		return nil, nil, false, false // never take over something we did not create; the reservation simply fails
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, false, true
	}
	if err != nil {
		return nil, nil, false, false
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, nil, false, false
	}
	data, err = io.ReadAll(io.LimitReader(f, maxRecordBytes+1))
	if err != nil || len(data) > maxRecordBytes {
		return nil, nil, false, false
	}
	var c ClaimRecord
	if err := strictjson.Decode(data, &c, strictjson.Options{MaxBytes: maxRecordBytes}); err != nil {
		// A claim is written in one small write; an unreadable one is left over from a crash during that write.
		return opened, data, time.Since(opened.ModTime()) > time.Minute, false
	}
	return opened, data, !c.Owner.Alive(), false
}
