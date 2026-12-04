//go:build !bench

package android

import "io"

// benchTee is a no-op in the default build; the raw-source tee exists only under -tags bench.
func benchTee(rc io.ReadCloser) io.ReadCloser { return rc }
