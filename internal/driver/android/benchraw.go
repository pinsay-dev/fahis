//go:build bench

package android

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// teeReadCloser copies everything read from rc into file.
type teeReadCloser struct {
	io.Reader
	rc   io.ReadCloser
	file *os.File
}

func (t *teeReadCloser) Close() error {
	err := t.rc.Close()
	_ = t.file.Close()
	return err
}

// benchTee writes the raw UIA2 source bytes to FAHIS_BENCH_RAW_DIR when it is set (benchmark builds only).
func benchTee(rc io.ReadCloser) io.ReadCloser {
	dir := os.Getenv("FAHIS_BENCH_RAW_DIR")
	if dir == "" {
		return rc
	}
	name := filepath.Join(dir, fmt.Sprintf("raw-%020d.xml", time.Now().UnixNano()))
	f, err := os.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return rc
	}
	return &teeReadCloser{Reader: io.TeeReader(rc, f), rc: rc, file: f}
}
