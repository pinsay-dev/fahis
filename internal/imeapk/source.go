package imeapk

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
)

// SourceHash returns the SHA-256 of what the keyboard APK is built from; root is android/unicode-ime. The signing
// script stores it beside the APK, so a change of the source without a new signed APK is caught. It hashes a list of
// "<SHA-256 of the file> <quoted path>" lines. CRLF counts as LF in text files and dot files are ignored: a Windows
// checkout and a stray .DS_Store give the same hash.
func SourceHash(root fs.FS) (string, error) {
	var files []string
	for _, top := range []string{"AndroidManifest.xml", "build.sh", "res", "src"} {
		err := fs.WalkDir(root, top, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() && !strings.HasPrefix(path.Base(p), ".") {
				files = append(files, p)
			}
			return nil
		})
		if err != nil {
			return "", err
		}
	}
	sort.Strings(files)
	h := sha256.New()
	for _, p := range files {
		b, err := fs.ReadFile(root, p)
		if err != nil {
			return "", err
		}
		switch path.Ext(p) {
		case ".java", ".sh", ".xml":
			b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
		}
		fmt.Fprintf(h, "%x %q\n", sha256.Sum256(b), p)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
