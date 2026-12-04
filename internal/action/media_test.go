package action

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func TestStageMediaCopiesAndCleansUp(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "media"), 0o755); err != nil {
		t.Fatal(err)
	}
	want := []byte("png-bytes")
	for _, f := range []string{"image.png", "media/image.png"} {
		if err := os.WriteFile(filepath.Join(dir, f), append(want, f...), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root, files, err := ConfineMedia(dir, []string{"image.png", "media/image.png"})
	if err != nil {
		t.Fatal(err)
	}
	paths, cleanup, err := StageMedia(context.Background(), root, files)
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 || paths[0] == paths[1] {
		t.Fatalf("paths = %v", paths)
	}
	for i, p := range paths {
		got, err := os.ReadFile(p)
		orig, _ := os.ReadFile(filepath.Join(dir, files[i]))
		if err != nil || !bytes.Equal(got, orig) || filepath.Base(p) != "image.png" || strings.HasPrefix(p, dir) {
			t.Errorf("%s: %v", p, err)
		}
	}
	tmp := filepath.Dir(filepath.Dir(paths[0]))
	cleanup()
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Fatalf("staging folder %s still exists: %v", tmp, err)
	}
}

func TestStageMediaSwapAfterValidation(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.png")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "image.png")
	if err := os.WriteFile(p, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	root, files, err := ConfineMedia(dir, []string{"image.png"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, p); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	before, _ := filepath.Glob(filepath.Join(os.TempDir(), "fahis-media-*"))
	paths, cleanup, err := StageMedia(context.Background(), root, files)
	defer cleanup()
	if errcode.CodeOf(err) != errcode.InvalidInput || len(paths) != 0 {
		t.Fatalf("paths %v, err %v; want INVALID_INPUT and nothing staged", paths, err)
	}
	after, _ := filepath.Glob(filepath.Join(os.TempDir(), "fahis-media-*"))
	if len(after) != len(before) {
		t.Fatalf("a staging folder was left behind: %v -> %v", before, after)
	}
}

func TestStageMediaGrowsPastLimit(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "clip.mp4")
	if err := os.WriteFile(p, []byte("small"), 0o644); err != nil {
		t.Fatal(err)
	}
	root, files, err := ConfineMedia(dir, []string{"clip.mp4"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(p, MaxMediaBytes+1); err != nil {
		t.Fatal(err)
	}
	paths, cleanup, err := StageMedia(context.Background(), root, files)
	defer cleanup()
	if errcode.CodeOf(err) != errcode.InvalidInput || len(paths) != 0 || !strings.Contains(err.Error(), "clip.mp4 is larger than 50 MiB") {
		t.Fatalf("paths %v, err %v", paths, err)
	}
}
