package android

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/strictjson"
)

// imeRecord is the IME state of one device user before Fahis activated its IME (SPEC §13.3: recorded and
// restored on close, cancellation and recovery).
type imeRecord struct {
	V               int      `json:"v"`
	Serial          string   `json:"serial"`
	UserID          int      `json:"userId"`
	PreviousDefault string   `json:"previousDefault"`
	PreviousEnabled []string `json:"previousEnabled"`
	RecordedAt      string   `json:"recordedAt"`
}

// imeRecordName names the record of one device user: the serial escaped into a file name portable to every host
// OS ([A-Za-z0-9._-] are kept and every other byte becomes %XX), then "-u<userId>"
// ("192.168.1.5:5555", user 10 -> "192.168.1.5%3A5555-u10.json"). Two users of one device never share a record.
func imeRecordName(serial string, userID int) (string, error) {
	if serial == "" || serial == "." || serial == ".." || len(serial) > 200 {
		return "", errcode.New(errcode.InvalidInput, "device serial unusable for an IME recovery record")
	}
	if userID < 0 {
		return "", errcode.New(errcode.InvalidInput, "Android user ID unusable for an IME recovery record")
	}
	return escapeFileName(serial) + "-u" + strconv.Itoa(userID) + ".json", nil
}

// escapeFileName escapes s into a file name portable to every host OS: [A-Za-z0-9._-] are kept and every other
// byte becomes %XX.
func escapeFileName(s string) string {
	b := make([]byte, 0, len(s)+16)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-' {
			b = append(b, c)
		} else {
			b = append(b, fmt.Sprintf("%%%02X", c)...)
		}
	}
	return string(b)
}

func imeRecordPath(dir, serial string, userID int) (string, error) {
	if dir == "" {
		return "", errcode.New(errcode.InvalidInput, "IME recovery directory not set")
	}
	name, err := imeRecordName(serial, userID)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, name), nil
}

// readIMERecord returns an error wrapping os.ErrNotExist when there is no record.
func readIMERecord(path string) (imeRecord, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return imeRecord{}, err
		}
		return imeRecord{}, errcode.Wrap(errcode.DriverError, "reading the IME recovery record failed", err)
	}
	var rec imeRecord
	if err := strictjson.Decode(data, &rec, strictjson.Options{MaxBytes: 64 << 10}); err != nil {
		return imeRecord{}, errcode.Wrap(errcode.DriverError, "IME recovery record "+filepath.Base(path)+" is malformed", err)
	}
	if rec.V != 1 || rec.Serial == "" || rec.UserID < 0 {
		return imeRecord{}, errcode.New(errcode.DriverError, "IME recovery record "+filepath.Base(path)+" is malformed")
	}
	return rec, nil
}

// writeIMERecord creates the record atomically with mode 0600 in a 0700 directory.
func writeIMERecord(path string, rec imeRecord) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return errcode.Wrap(errcode.DriverError, "creating the IME recovery directory failed", err)
	}
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return errcode.Wrap(errcode.DriverError, "encoding the IME recovery record failed", err)
	}
	f, err := os.CreateTemp(dir, ".ime-record-*")
	if err != nil {
		return errcode.Wrap(errcode.DriverError, "writing the IME recovery record failed", err)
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
		return errcode.Wrap(errcode.DriverError, "restricting the IME recovery record failed", err)
	}
	if _, err := f.Write(append(data, '\n')); err != nil {
		return errcode.Wrap(errcode.DriverError, "writing the IME recovery record failed", err)
	}
	if err := f.Sync(); err != nil {
		return errcode.Wrap(errcode.DriverError, "writing the IME recovery record failed", err)
	}
	if err := f.Close(); err != nil {
		return errcode.Wrap(errcode.DriverError, "writing the IME recovery record failed", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return errcode.Wrap(errcode.DriverError, "writing the IME recovery record failed", err)
	}
	ok = true
	return nil
}
