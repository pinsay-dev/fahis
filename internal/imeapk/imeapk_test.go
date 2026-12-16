package imeapk

import (
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

func TestSignedAPKMatchesSource(t *testing.T) {
	if _, ok := Bytes(); !ok {
		t.Skip("no signed APK in this checkout; scripts/release-readiness.sh refuses a release without it")
	}
	want, err := os.ReadFile("apk/SOURCE.sha256")
	if err != nil {
		t.Fatalf("an APK without its SOURCE.sha256 (a debug build copied here?): %v", err)
	}
	got, err := SourceHash(os.DirFS("../../android/unicode-ime"))
	if err != nil {
		t.Fatal(err)
	}
	if got != strings.TrimSpace(string(want)) {
		t.Fatalf("android/unicode-ime changed after the APK was signed; run android/unicode-ime/sign-release.sh (source %s, APK built from %s)", got, want)
	}
}

func TestSourceHash(t *testing.T) {
	source := func(change func(fstest.MapFS)) string {
		m := fstest.MapFS{
			"AndroidManifest.xml": {Data: []byte("<manifest/>\n")},
			"build.sh":            {Data: []byte("#!/bin/sh\n")},
			"res/xml/method.xml":  {Data: []byte("<input-method/>\n")},
			"src/a/A.java":        {Data: []byte("class A {}\n")},
		}
		if change != nil {
			change(m)
		}
		h, err := SourceHash(m)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	base := source(nil)
	for name, tc := range map[string]struct {
		change func(fstest.MapFS)
		same   bool
	}{
		"one byte":     {func(m fstest.MapFS) { m["src/a/A.java"].Data = []byte("class B {}\n") }, false},
		"renamed file": {func(m fstest.MapFS) { m["src/a/B.java"] = m["src/a/A.java"]; delete(m, "src/a/A.java") }, false},
		"added file":   {func(m fstest.MapFS) { m["res/xml/new.xml"] = &fstest.MapFile{Data: []byte("x")} }, false},
		"CRLF":         {func(m fstest.MapFS) { m["src/a/A.java"].Data = []byte("class A {}\r\n") }, true},
		"other folder": {func(m fstest.MapFS) { m["build/fahis-ime.apk"] = &fstest.MapFile{Data: []byte("x")} }, true},
		"dot file":     {func(m fstest.MapFS) { m["src/.DS_Store"] = &fstest.MapFile{Data: []byte("x")} }, true},
		"lone CR":      {func(m fstest.MapFS) { m["src/a/A.java"].Data = []byte("class A {\r}\n") }, false},
	} {
		if got := source(tc.change); (got == base) != tc.same {
			t.Errorf("%s: same hash = %v, want %v", name, got == base, tc.same)
		}
	}
	// A file whose bytes look like a second file is not the same source as two files.
	one := source(func(m fstest.MapFS) { m["res/raw/a.bin"] = &fstest.MapFile{Data: []byte("X\x00res/raw/b.bin\x00Y")} })
	two := source(func(m fstest.MapFS) {
		m["res/raw/a.bin"] = &fstest.MapFile{Data: []byte("X")}
		m["res/raw/b.bin"] = &fstest.MapFile{Data: []byte("Y")}
	})
	if one == two {
		t.Error("one file and two files give the same hash")
	}
	// Text rules do not apply to a binary resource.
	if source(func(m fstest.MapFS) { m["res/raw/a.bin"] = &fstest.MapFile{Data: []byte("\r\n")} }) ==
		source(func(m fstest.MapFS) { m["res/raw/a.bin"] = &fstest.MapFile{Data: []byte("\n")} }) {
		t.Error("CRLF in a binary resource was normalized")
	}
	if _, err := SourceHash(fstest.MapFS{"build.sh": {Data: []byte("x")}}); err == nil {
		t.Error("an incomplete source folder must be an error")
	}
}
