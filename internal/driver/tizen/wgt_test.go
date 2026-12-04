package tizen

import (
	"archive/zip"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// demoConfig reads the demo's real config.xml, so the test follows its ids.
func demoConfig(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "demo-web", "packaging", "tizen", "config.xml"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// writeWGT writes a zip with config.xml (when non-nil) and extra entries.
func writeWGT(t *testing.T, path string, config []byte, extra map[string][]byte) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	if config != nil {
		w, _ := zw.Create("config.xml")
		_, _ = w.Write(config)
	}
	for n, b := range extra {
		w, _ := zw.Create(n)
		_, _ = w.Write(b)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestReadWGTIdentity(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.wgt")
	writeWGT(t, p, demoConfig(t), map[string][]byte{"index.html": []byte("<html>")})
	id, err := ReadWGTIdentity(p)
	want := WGTIdentity{WidgetID: "https://github.com/pinsay-dev/fahis/demo-web", AppID: "FahisDemo0.demoweb", PackageID: "FahisDemo0"}
	if err != nil || id != want {
		t.Fatalf("id=%+v err=%v", id, err)
	}
}

func TestInstallIdentityMismatchBeforeDeviceCommand(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.wgt")
	writeWGT(t, p, demoConfig(t), nil)
	r := &fakeRunner{}
	err := testCLI(r).Install(context.Background(), testSerial, driver.AppArtifact{Path: p, ID: "OtherApp01.demoweb"})
	wantCode(t, err, errcode.PolicyDenied)
	if len(r.got()) != 0 {
		t.Fatalf("commands ran: %v", r.got())
	}
}

func TestReadWGTIdentityRejects(t *testing.T) {
	dir := t.TempDir()
	cfg := string(demoConfig(t))
	cases := map[string]struct {
		build func(p string)
		code  errcode.Code
	}{
		"dtd": {func(p string) {
			writeWGT(t, p, []byte(`<?xml version="1.0"?><!DOCTYPE widget [<!ENTITY a "b">]>`+cfg[strings.Index(cfg, "<widget"):]), nil)
		}, errcode.InvalidInput},
		"missing config": {func(p string) { writeWGT(t, p, nil, map[string][]byte{"index.html": nil}) }, errcode.InvalidInput},
		"nested config only": {func(p string) {
			writeWGT(t, p, nil, map[string][]byte{"sub/config.xml": []byte(cfg)})
		}, errcode.InvalidInput},
		"too many entries": {func(p string) {
			extra := map[string][]byte{}
			for i := range maxWGTEntries {
				extra[fmt.Sprintf("f%d", i)] = nil
			}
			writeWGT(t, p, []byte(cfg), extra) // 10,001 entries with config.xml
		}, errcode.ResourceLimit},
		"config over 1 MiB": {func(p string) {
			writeWGT(t, p, []byte(cfg+"<!-- "+strings.Repeat("a", maxConfigSize)+" -->"), nil)
		}, errcode.ResourceLimit},
		"no tizen application": {func(p string) {
			writeWGT(t, p, []byte(`<widget xmlns="http://www.w3.org/ns/widgets" id="x"/>`), nil)
		}, errcode.InvalidInput},
		"wrong namespace": {func(p string) {
			writeWGT(t, p, []byte(`<widget xmlns="http://www.w3.org/ns/widgets" xmlns:tizen="http://example.com/ns" id="x"><tizen:application id="FahisDemo0.demoweb" package="FahisDemo0"/></widget>`), nil)
		}, errcode.InvalidInput},
		"not xml":   {func(p string) { writeWGT(t, p, []byte("<widget"), nil) }, errcode.InvalidInput},
		"not a zip": {func(p string) { _ = os.WriteFile(p, []byte("nope"), 0o600) }, errcode.InvalidInput},
	}
	for name, tc := range cases {
		p := filepath.Join(dir, strings.ReplaceAll(name, " ", "_")+".wgt")
		tc.build(p)
		_, err := ReadWGTIdentity(p)
		if errcode.CodeOf(err) != tc.code {
			t.Errorf("%s: got %v (%s), want %s", name, err, errcode.CodeOf(err), tc.code)
		}
	}
	if _, err := ReadWGTIdentity(filepath.Join(dir, "absent.wgt")); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Errorf("absent: %v", err)
	}
}
