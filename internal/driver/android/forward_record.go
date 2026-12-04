package android

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

// forwardRecord persists the ownership of one adb forward a Fahis process created, so the next session on the
// device can remove it when that process died without cleaning up (SIGKILL, crash). It lives at
// <FAHIS_HOME>/run/forwards/<escaped serial>/<escaped local>.json; PID and ProcStart are the owner's
// session.ProcessIdentity (the lease's liveness check decides whether the owner still runs).
type forwardRecord struct {
	V         int    `json:"v"`
	Serial    string `json:"serial"`
	Local     string `json:"local"`
	Remote    string `json:"remote"`
	PID       int32  `json:"pid"`
	ProcStart int64  `json:"procStart"`
}

const maxForwardRecordBytes = 16 << 10

// forwardRecordDir is the directory of serial's forward records under home.
func forwardRecordDir(home, serial string) (string, error) {
	if home == "" {
		return "", errcode.New(errcode.InvalidInput, "FAHIS_HOME not set for forward records")
	}
	if serial == "" || serial == "." || serial == ".." || len(serial) > 200 {
		return "", errcode.New(errcode.InvalidInput, "device serial unusable for a forward record")
	}
	return filepath.Join(home, "run", "forwards", escapeFileName(serial)), nil
}

func forwardRecordPath(home, serial, local string) (string, error) {
	dir, err := forwardRecordDir(home, serial)
	if err != nil {
		return "", err
	}
	if local == "" || len(local) > 200 {
		return "", errcode.New(errcode.InvalidInput, "local forward spec unusable for a forward record")
	}
	return filepath.Join(dir, escapeFileName(local)+".json"), nil
}

// selfIdentity is this process's identity, computed once.
func (a *ADB) selfIdentity() (session.ProcessIdentity, error) {
	a.selfOnce.Do(func() {
		a.self, a.selfErr = session.CurrentIdentity(int32(os.Getpid()))
	})
	return a.self, a.selfErr
}

// persistForward writes the record of a forward this process just created. No home: nothing is persisted.
func (a *ADB) persistForward(serial, local, remote string) error {
	if a.Home == "" {
		return nil
	}
	self, err := a.selfIdentity()
	if err != nil {
		return errcode.Wrap(errcode.DriverError, "recording the adb forward failed: process identity", err)
	}
	path, err := forwardRecordPath(a.Home, serial, local)
	if err != nil {
		return err
	}
	rec := forwardRecord{V: 1, Serial: serial, Local: local, Remote: remote, PID: self.PID, ProcStart: self.CreatedMs}
	if err := writeJSONAtomic(path, rec, ".forward-*"); err != nil {
		return errcode.Wrap(errcode.DriverError, "recording the adb forward failed", err)
	}
	return nil
}

// dropForwardRecord deletes the record of a forward this process no longer owns.
func (a *ADB) dropForwardRecord(serial, local string) {
	if a.Home == "" {
		return
	}
	if path, err := forwardRecordPath(a.Home, serial, local); err == nil {
		_ = os.Remove(path)
	}
}

// ReclaimDeadForwards removes the adb forwards of serial whose recorded owner process no longer runs, and deletes
// their records. A forward is removed only while "adb forward --list" still shows exactly the recorded mapping
// (same serial, local and remote); a mapping that is gone or now held by someone else is left alone and only the
// record is deleted. Records of a live owner are left alone; records of other serials are never read. A record
// whose forward could not be removed is kept for the next session. The caller holds serial's device lease. It
// returns the local specs it removed. Without a home it does nothing.
func (a *ADB) ReclaimDeadForwards(ctx context.Context, serial string) ([]string, error) {
	if a.Home == "" {
		return nil, nil
	}
	dir, err := forwardRecordDir(a.Home, serial)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, errcode.Wrap(errcode.DriverError, "reading the forward records failed", err)
	}

	a.fwdMu.Lock()
	defer a.fwdMu.Unlock()

	var (
		removed []string
		errs    []error
		listed  map[string]fwdMapping
	)
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() || strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".json") {
			continue
		}
		path := filepath.Join(dir, name)
		rec, err := readForwardRecord(path)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if rec.Serial != serial || name != escapeFileName(rec.Local)+".json" {
			errs = append(errs, errcode.New(errcode.DriverError, "forward record "+name+" does not match its file name"))
			continue
		}
		if (session.ProcessIdentity{PID: rec.PID, CreatedMs: rec.ProcStart}).Alive() {
			continue // a live process still owns it
		}
		if listed == nil {
			if listed, err = a.listForwards(ctx); err != nil {
				return removed, errors.Join(append(errs, err)...)
			}
		}
		if m, ok := listed[rec.Local]; ok && m.serial == serial && m.remote == rec.Remote {
			if _, err := a.runDevice(ctx, serial, []string{"forward", "--remove", rec.Local}, nil); err != nil {
				errs = append(errs, err)
				continue // keep the record: the next session retries
			}
			delete(listed, rec.Local)
			removed = append(removed, rec.Local)
		}
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, errcode.Wrap(errcode.DriverError, "deleting forward record "+name+" failed", err))
		}
	}
	return removed, errors.Join(errs...)
}

// fwdMapping is one line of "adb forward --list": the serial and remote of a local spec.
type fwdMapping struct{ serial, remote string }

// listForwards parses "adb forward --list" into local spec -> mapping.
func (a *ADB) listForwards(ctx context.Context) (map[string]fwdMapping, error) {
	out, err := a.run(ctx, "forward", []string{"forward", "--list"}, nil)
	if err != nil {
		return nil, err
	}
	m := map[string]fwdMapping{}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) == 3 {
			m[f[1]] = fwdMapping{serial: f[0], remote: f[2]}
		}
	}
	return m, nil
}

func readForwardRecord(path string) (forwardRecord, error) {
	name := filepath.Base(path)
	data, err := os.ReadFile(path)
	if err != nil {
		return forwardRecord{}, errcode.Wrap(errcode.DriverError, "reading forward record "+name+" failed", err)
	}
	var rec forwardRecord
	if err := strictjson.Decode(data, &rec, strictjson.Options{MaxBytes: maxForwardRecordBytes}); err != nil {
		return forwardRecord{}, errcode.Wrap(errcode.DriverError, "forward record "+name+" is malformed", err)
	}
	if rec.V != 1 || rec.Serial == "" || rec.Local == "" || rec.Remote == "" || rec.PID <= 0 || rec.ProcStart <= 0 {
		return forwardRecord{}, errcode.New(errcode.DriverError, "forward record "+name+" is malformed")
	}
	return rec, nil
}

// writeJSONAtomic writes v as JSON to path through a temporary file (mode 0600) renamed into place, creating the
// directory with mode 0700.
func writeJSONAtomic(path string, v any, tmpPattern string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, tmpPattern)
	if err != nil {
		return err
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			_ = f.Close()
			_ = os.Remove(tmp)
		}
	}()
	if err := f.Chmod(0o600); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		return err
	}
	if _, err := f.Write(append(data, '\n')); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("rename %s: %w", filepath.Base(tmp), err)
	}
	ok = true
	return nil
}
