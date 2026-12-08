package testingbot_test

import (
	"context"
	"os"
	"sync"
	"testing"

	"github.com/pinsay-dev/fahis/internal/config"
	"github.com/pinsay-dev/fahis/internal/driver/android/apktest"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/testingbot"
	"github.com/pinsay-dev/fahis/internal/testingbot/tbtest"
)

const testPkg = "dev.pinsay.fahis.demo.nativeapp"

func TestAppsURLPassthrough(t *testing.T) {
	s := tbtest.New(t)
	a := &testingbot.Apps{API: newAPI(s)}
	u, err := a.Resolve(context.Background(), config.TestingBot{AppURL: "tb://given"}, testPkg)
	if err != nil || u != "tb://given" || len(s.Requests) != 0 {
		t.Fatalf("Resolve = %q, %v, requests %d", u, err, len(s.Requests))
	}
}

func TestAppsUploadOnce(t *testing.T) {
	s := tbtest.New(t)
	path := apktest.WriteAPK(t, apktest.BuildAXML(testPkg, "1.0", 1, false))
	a := &testingbot.Apps{API: newAPI(s)}
	var wg sync.WaitGroup
	urls := make([]string, 2)
	for i := range urls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			u, err := a.Resolve(context.Background(), config.TestingBot{AppFile: path}, testPkg)
			if err != nil {
				t.Error(err)
			}
			urls[i] = u
		}()
	}
	wg.Wait()
	if len(s.Uploads) != 1 || urls[0] != "tb://tbtest1" || urls[1] != urls[0] {
		t.Fatalf("uploads = %d, urls = %v", len(s.Uploads), urls)
	}
	u, err := a.Resolve(context.Background(), config.TestingBot{AppFile: path}, testPkg)
	if err != nil || u != urls[0] || len(s.Uploads) != 1 {
		t.Fatalf("third Resolve = %q, %v, uploads %d", u, err, len(s.Uploads))
	}
}

func TestAppsWrongPackage(t *testing.T) {
	s := tbtest.New(t)
	path := apktest.WriteAPK(t, apktest.BuildAXML("com.other", "1.0", 1, false))
	a := &testingbot.Apps{API: newAPI(s)}
	_, err := a.Resolve(context.Background(), config.TestingBot{AppFile: path}, testPkg)
	e := wantCode(t, err, errcode.PolicyDenied)
	want := "testingbot.appFile " + path + " is package com.other, not the target app " + testPkg
	if e.Message != want || len(s.Uploads) != 0 {
		t.Fatalf("message = %q, uploads %d", e.Message, len(s.Uploads))
	}
}

func TestAppsMissingAndUnreadable(t *testing.T) {
	s := tbtest.New(t)
	a := &testingbot.Apps{API: newAPI(s)}
	missing := t.TempDir() + "/nope.apk"
	_, err := a.Resolve(context.Background(), config.TestingBot{AppFile: missing}, testPkg)
	e := wantCode(t, err, errcode.PrerequisiteMissing)
	if e.Message != "testingbot.appFile "+missing+" not found" {
		t.Fatalf("message = %q", e.Message)
	}
	_, err = a.Resolve(context.Background(), config.TestingBot{AppFile: t.TempDir()}, testPkg)
	wantCode(t, err, errcode.PrerequisiteMissing)
	bad := t.TempDir() + "/bad.apk"
	if err := writeFile(bad, "not a zip"); err != nil {
		t.Fatal(err)
	}
	_, err = a.Resolve(context.Background(), config.TestingBot{AppFile: bad}, testPkg)
	wantCode(t, err, errcode.InvalidInput)
}

func writeFile(path, s string) error { return os.WriteFile(path, []byte(s), 0o600) }
