//go:build darwin

package doctor

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"
)

func TestHasQuarantineDarwin(t *testing.T) {
	dir := t.TempDir()
	flagged := filepath.Join(dir, "flagged")
	fresh := filepath.Join(dir, "fresh")
	link := filepath.Join(dir, "link")
	for _, f := range []string{flagged, fresh} {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := unix.Setxattr(flagged, "com.apple.quarantine", []byte("0081;00000000;Safari;"), 0); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(flagged, link); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path string
		want bool
	}{{flagged, true}, {link, true}, {fresh, false}} {
		got, err := hasQuarantine(tc.path)
		if err != nil || got != tc.want {
			t.Fatalf("hasQuarantine(%s) = %v, %v; want %v", tc.path, got, err, tc.want)
		}
	}
}
