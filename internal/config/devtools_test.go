package config

import (
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func tizenBase() Config {
	c := Defaults()
	c.AllowedApps = []string{"FahisDemo0.demoweb", "dev.pinsay.fahis.demo"}
	c.Targets = map[string]Target{"tv": {Platform: "tizen", App: "FahisDemo0.demoweb", DevTools: "http://127.0.0.1:9222"}}
	return c
}

func TestTizenDevToolsAccepted(t *testing.T) {
	for _, tc := range []struct{ name, devtools, page string }{
		{"127.0.0.1", "http://127.0.0.1:9222", ""},
		{"localhost slash", "http://localhost:9222/", ""},
		{"ipv6", "http://[::1]:9222", ""},
		{"segment page", "http://127.0.0.1:9222", "demo-web"},
		{"prefix page, remote origin", "http://127.0.0.1:9222", "https://staging.example.com/tv/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := tizenBase()
			c.Targets["tv"] = Target{Platform: "tizen", App: "FahisDemo0.demoweb", DevTools: tc.devtools, Page: tc.page}
			if err := c.Validate(); err != nil {
				t.Fatalf("Validate: %v", err)
			}
		})
	}
	// A TV target (device, no devtools) stays valid, with or without a page matcher.
	c := tizenBase()
	c.Targets["tv"] = Target{Platform: "tizen", App: "FahisDemo0.demoweb", Device: "192.168.1.50:26101", Page: "FahisDemo0"}
	if err := c.Validate(); err != nil {
		t.Fatalf("Validate sdb target: %v", err)
	}
}

func TestTizenDevToolsRejected(t *testing.T) {
	for _, tc := range []struct {
		name   string
		target Target
		code   errcode.Code
		want   string
	}{
		{"non-loopback", Target{Platform: "tizen", App: "FahisDemo0.demoweb", DevTools: "http://192.168.1.10:9222"},
			errcode.PolicyDenied, "targets.tv.devtools: the DevTools endpoint must be loopback"},
		{"both device and devtools", Target{Platform: "tizen", App: "FahisDemo0.demoweb", Device: "emulator-26101", DevTools: "http://127.0.0.1:9222"},
			errcode.InvalidInput, "targets.tv: set device (a TV through sdb) or devtools (a browser), not both"},
		{"neither", Target{Platform: "tizen", App: "FahisDemo0.demoweb"},
			errcode.InvalidInput, "targets.tv: set device (a TV through sdb) or devtools (a browser)"},
		{"devtools on android", Target{Platform: "android", App: "dev.pinsay.fahis.demo", Device: "emulator-5580", DevTools: "http://127.0.0.1:9222"},
			errcode.InvalidInput, "targets.tv: devtools and page are only for tizen targets"},
		{"page on android-tv", Target{Platform: "android-tv", App: "dev.pinsay.fahis.demo", Device: "emulator-5580", Page: "x"},
			errcode.InvalidInput, "targets.tv: devtools and page are only for tizen targets"},
		{"https devtools", Target{Platform: "tizen", App: "FahisDemo0.demoweb", DevTools: "https://127.0.0.1:9222"},
			errcode.InvalidInput, "targets.tv.devtools: must be an http:// URL"},
		{"no port", Target{Platform: "tizen", App: "FahisDemo0.demoweb", DevTools: "http://127.0.0.1"},
			errcode.InvalidInput, "targets.tv.devtools: needs a port"},
		{"path", Target{Platform: "tizen", App: "FahisDemo0.demoweb", DevTools: "http://127.0.0.1:9222/json"},
			errcode.InvalidInput, "targets.tv.devtools: must hold only scheme, host and port"},
		{"query", Target{Platform: "tizen", App: "FahisDemo0.demoweb", DevTools: "http://127.0.0.1:9222?token=secret"},
			errcode.InvalidInput, "targets.tv.devtools: must hold only scheme, host and port"},
		{"devtools bare fragment", Target{Platform: "tizen", App: "FahisDemo0.demoweb", DevTools: "http://127.0.0.1:9222#"},
			errcode.InvalidInput, "targets.tv.devtools: must hold only scheme, host and port"},
		{"devtools fragment with value", Target{Platform: "tizen", App: "FahisDemo0.demoweb", DevTools: "http://127.0.0.1:9222#x"},
			errcode.InvalidInput, "targets.tv.devtools: must hold only scheme, host and port"},
		{"user info", Target{Platform: "tizen", App: "FahisDemo0.demoweb", DevTools: "http://u:secret@127.0.0.1:9222"},
			errcode.InvalidInput, "targets.tv.devtools: must hold only scheme, host and port"},
		{"page with slash", Target{Platform: "tizen", App: "FahisDemo0.demoweb", DevTools: "http://127.0.0.1:9222", Page: "a/b"},
			errcode.InvalidInput, "targets.tv.page: must be a path segment"},
		{"page dot dot", Target{Platform: "tizen", App: "FahisDemo0.demoweb", DevTools: "http://127.0.0.1:9222", Page: ".."},
			errcode.InvalidInput, "targets.tv.page: must be a path segment"},
		{"page prefix with query", Target{Platform: "tizen", App: "FahisDemo0.demoweb", DevTools: "http://127.0.0.1:9222", Page: "http://127.0.0.1:8080/app/?token=secret"},
			errcode.InvalidInput, "targets.tv.page: must be a path segment"},
		{"page prefix bare fragment", Target{Platform: "tizen", App: "FahisDemo0.demoweb", DevTools: "http://127.0.0.1:9222", Page: "http://127.0.0.1:8080/app/#"},
			errcode.InvalidInput, "targets.tv.page: must be a path segment"},
		{"page prefix fragment with value", Target{Platform: "tizen", App: "FahisDemo0.demoweb", DevTools: "http://127.0.0.1:9222", Page: "http://127.0.0.1:8080/app/#x"},
			errcode.InvalidInput, "targets.tv.page: must be a path segment"},
		{"page prefix ftp", Target{Platform: "tizen", App: "FahisDemo0.demoweb", DevTools: "http://127.0.0.1:9222", Page: "ftp://example.com/x/"},
			errcode.InvalidInput, "targets.tv.page: must be a path segment"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := tizenBase()
			c.Targets["tv"] = tc.target
			err := c.Validate()
			if err == nil {
				t.Fatal("Validate accepted the target")
			}
			if got := errcode.CodeOf(err); got != tc.code {
				t.Fatalf("code = %s, want %s (err = %v)", got, tc.code, err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.want)
			}
			if strings.Contains(err.Error(), "secret") {
				t.Fatalf("error repeats the secret: %q", err.Error())
			}
		})
	}
}
