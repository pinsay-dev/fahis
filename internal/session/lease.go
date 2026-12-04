package session

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

// LeaseRecord is the JSON payload persisted inside a device lease lock file.
type LeaseRecord struct {
	SessionID  string          `json:"sessionId"`
	Owner      ProcessIdentity `json:"owner"`
	Device     string          `json:"device"`
	AcquiredAt time.Time       `json:"acquiredAt"`
}

// DefaultLeaseDir returns $FAHIS_HOME/run/leases (defaulting FAHIS_HOME to ~/.fahis).
func DefaultLeaseDir() (string, error) {
	home := strings.TrimSpace(os.Getenv("FAHIS_HOME"))
	if home == "" {
		userHome, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve user home dir: %w", err)
		}
		home = filepath.Join(userHome, ".fahis")
	}
	return LeaseDir(home), nil
}

// LeaseDir returns the lease directory under a resolved FAHIS_HOME: <home>/run/leases (DefaultLeaseDir's layout).
func LeaseDir(home string) string {
	return filepath.Join(home, "run", "leases")
}

// LeaseStore coordinates exclusive device leases across processes using OS file locks and JSON records.
type LeaseStore struct {
	Dir string
}

// Lease is an active cross-process exclusive lease on one device.
type Lease struct {
	Record    LeaseRecord
	Path      string
	Recovered bool // true when a dead owner's stale lease record was recovered on acquire

	mu       sync.Mutex
	file     *os.File
	fileInfo os.FileInfo
	released bool
}

// Acquire obtains an exclusive OS lock and writes a JSON lease record at <Dir>/<device>.lock.
// It fails with SESSION_BUSY when held by a live owner. A record whose owner is dead is recovered on acquire.
func (s LeaseStore) Acquire(device, sessionID string) (*Lease, error) {
	if strings.TrimSpace(s.Dir) == "" {
		return nil, errcode.New(errcode.InvalidInput, "lease store directory is required")
	}
	if !validOwnershipName.MatchString(device) {
		return nil, errcode.New(errcode.InvalidInput, fmt.Sprintf("invalid device name %q", device))
	}
	if strings.TrimSpace(sessionID) == "" {
		return nil, errcode.New(errcode.InvalidInput, "session id is required")
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return nil, fmt.Errorf("create lease dir: %w", err)
	}
	self, err := CurrentIdentity(int32(os.Getpid()))
	if err != nil {
		return nil, err
	}

	lockPath := filepath.Join(s.Dir, device+".lock")
	for attempt := 0; attempt < 3; attempt++ {
		if info, err := os.Lstat(lockPath); err == nil {
			if !info.Mode().IsRegular() {
				return nil, errcode.New(errcode.PolicyDenied, fmt.Sprintf("lease file %s is not a regular file", filepath.Base(lockPath)))
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("stat lease file: %w", err)
		}

		f, err := os.OpenFile(lockPath, os.O_RDWR|os.O_CREATE, 0o600)
		if err != nil {
			return nil, fmt.Errorf("open lease file: %w", err)
		}

		locked, err := tryLockFile(f)
		if err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("lock lease file: %w", err)
		}
		if !locked {
			_ = f.Close()
			return nil, errcode.New(errcode.SessionBusy, fmt.Sprintf("device %q is leased by another session", device))
		}

		opened, statErr := f.Stat()
		cur, lstatErr := os.Lstat(lockPath)
		if statErr != nil || lstatErr != nil || !os.SameFile(opened, cur) {
			_ = unlockFile(f)
			_ = f.Close()
			continue // lock file was unlinked between open and flock; retry
		}

		existing, err := readLockedFile(f)
		if err != nil {
			_ = unlockFile(f)
			_ = f.Close()
			return nil, fmt.Errorf("read lease file: %w", err)
		}

		recovered := false
		if len(bytes.TrimSpace(existing)) > 0 {
			var prev LeaseRecord
			if decErr := strictjson.Decode(existing, &prev, strictjson.Options{MaxBytes: maxRecordBytes}); decErr == nil && prev.Owner.Alive() {
				_ = unlockFile(f)
				_ = f.Close()
				return nil, errcode.New(errcode.SessionBusy, fmt.Sprintf("device %q is leased by live session %q", device, prev.SessionID))
			}
			// Dead owner or truncated crash record: recover it by replacing under the held OS lock.
			recovered = true
		}

		rec := LeaseRecord{
			SessionID:  sessionID,
			Owner:      self,
			Device:     device,
			AcquiredAt: time.Now().UTC(),
		}
		data, err := json.MarshalIndent(rec, "", "  ")
		if err != nil {
			_ = unlockFile(f)
			_ = f.Close()
			return nil, fmt.Errorf("marshal lease record: %w", err)
		}
		data = append(data, '\n')

		if err := writeLockedFile(f, data); err != nil {
			_ = unlockFile(f)
			_ = f.Close()
			return nil, fmt.Errorf("write lease record: %w", err)
		}

		return &Lease{
			Record:    rec,
			Path:      lockPath,
			Recovered: recovered,
			file:      f,
			fileInfo:  opened,
		}, nil
	}

	return nil, errcode.New(errcode.SessionBusy, fmt.Sprintf("device %q lease contention", device))
}

// Held reports whether l is an acquired lease that has not been released.
func (l *Lease) Held() bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return !l.released && l.file != nil
}

// Release frees the lease record while the OS lock is still held (releaseLockedFile: unix removes the lease file if
// it is still ours; Windows, which refuses to delete an open file, empties it and keeps it), then releases the OS
// lock and closes the file descriptor. Acquire treats a lease file with an empty record as free.
func (l *Lease) Release() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.released {
		return nil
	}
	l.released = true

	var errs []error
	if err := releaseLockedFile(l); err != nil {
		errs = append(errs, err)
	}
	if l.file != nil {
		if err := unlockFile(l.file); err != nil {
			errs = append(errs, fmt.Errorf("unlock lease file: %w", err))
		}
		if err := l.file.Close(); err != nil {
			errs = append(errs, fmt.Errorf("close lease file: %w", err))
		}
		l.file = nil
	}
	return errors.Join(errs...)
}

func readLockedFile(f *os.File) ([]byte, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(f, maxRecordBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxRecordBytes {
		return nil, errors.New("lease record too large")
	}
	return data, nil
}

// emptyLockedFile truncates the locked lease file to an empty record and syncs it, so the next Acquire that locks
// it finds it free. The caller holds the OS lock on f.
func emptyLockedFile(f *os.File) error {
	if err := f.Truncate(0); err != nil {
		return err
	}
	return f.Sync()
}

func writeLockedFile(f *os.File, data []byte) error {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := f.Truncate(0); err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		return err
	}
	return f.Sync()
}
