// Package imeapk embeds the signed Fahis Unicode IME (SPEC §13.3).
package imeapk

import "embed"

// The folder is embedded, not the file, so that a build without the signed APK still compiles.
//
//go:embed all:apk
var files embed.FS

// Bytes returns the embedded APK, or false when this build has none.
func Bytes() ([]byte, bool) {
	b, err := files.ReadFile("apk/fahis-ime.apk")
	return b, err == nil && len(b) > 0
}
