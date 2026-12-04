package buildinfo_test

import (
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func TestShippedLock(t *testing.T) {
	lock, err := buildinfo.LoadLock(fahis.DriversLock)
	if err != nil {
		t.Fatalf("LoadLock(fahis.DriversLock): %v", err)
	}
	if err := lock.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	for _, name := range []string{"appium-uiautomator2-server", "appium-uiautomator2-server-test"} {
		c, ok := lock.Component(name)
		if !ok {
			t.Fatalf("missing component %q in shipped lock", name)
		}
		if c.Version != "v10.6.6" {
			t.Fatalf("%s version = %q, want v10.6.6", name, c.Version)
		}
	}
	if _, ok := lock.Component("does-not-exist"); ok {
		t.Fatal("expected missing component to return ok=false")
	}
}

func validLock() buildinfo.Lock {
	return buildinfo.Lock{
		SchemaVersion:  1,
		UnicodeVersion: "17.0.0",
		Components: []buildinfo.Component{
			{
				Name:    "demo",
				Version: "v1.2.3",
				URL:     "https://github.com/org/repo/releases/download/v1.2.3/demo.apk",
				SHA256:  strings.Repeat("a", 64),
				Size:    1024,
				Policy:  "redistributable",
				License: "Apache-2.0",
			},
		},
	}
}

func TestLockValidateNegative(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*buildinfo.Lock)
	}{
		{
			name:   "empty name",
			mutate: func(l *buildinfo.Lock) { l.Components[0].Name = "" },
		},
		{
			name:   "empty version",
			mutate: func(l *buildinfo.Lock) { l.Components[0].Version = "" },
		},
		{
			name:   "latest version",
			mutate: func(l *buildinfo.Lock) { l.Components[0].Version = "latest" },
		},
		{
			name:   "caret range",
			mutate: func(l *buildinfo.Lock) { l.Components[0].Version = "^1.2.3" },
		},
		{
			name:   "tilde range",
			mutate: func(l *buildinfo.Lock) { l.Components[0].Version = "~1.2.3" },
		},
		{
			name:   "wildcard star",
			mutate: func(l *buildinfo.Lock) { l.Components[0].Version = "1.*" },
		},
		{
			name:   "range gt",
			mutate: func(l *buildinfo.Lock) { l.Components[0].Version = ">1.0.0" },
		},
		{
			name:   "range lt",
			mutate: func(l *buildinfo.Lock) { l.Components[0].Version = "<2.0.0" },
		},
		{
			name:   "range space",
			mutate: func(l *buildinfo.Lock) { l.Components[0].Version = "1.0.0 2.0.0" },
		},
		{
			name:   "wildcard x",
			mutate: func(l *buildinfo.Lock) { l.Components[0].Version = "1.2.x" },
		},
		{
			name:   "version traversal",
			mutate: func(l *buildinfo.Lock) { l.Components[0].Version = "../../outside" },
		},
		{
			name:   "version dotdot",
			mutate: func(l *buildinfo.Lock) { l.Components[0].Version = ".." },
		},
		{
			name:   "version slash",
			mutate: func(l *buildinfo.Lock) { l.Components[0].Version = "v1/evil" },
		},
		{
			name:   "version backslash",
			mutate: func(l *buildinfo.Lock) { l.Components[0].Version = `v1\evil` },
		},
		{
			name:   "version drive",
			mutate: func(l *buildinfo.Lock) { l.Components[0].Version = "C:evil" },
		},
		{
			name:   "artifact traversal",
			mutate: func(l *buildinfo.Lock) { l.Components[0].Artifact = "../demo.apk" },
		},
		{
			name:   "http url",
			mutate: func(l *buildinfo.Lock) { l.Components[0].URL = "http://github.com/org/repo/a.apk" },
		},
		{
			name:   "short sha256",
			mutate: func(l *buildinfo.Lock) { l.Components[0].SHA256 = "abcd" },
		},
		{
			name:   "uppercase sha256",
			mutate: func(l *buildinfo.Lock) { l.Components[0].SHA256 = strings.Repeat("A", 64) },
		},
		{
			name:   "zero size",
			mutate: func(l *buildinfo.Lock) { l.Components[0].Size = 0 },
		},
		{
			name:   "invalid policy",
			mutate: func(l *buildinfo.Lock) { l.Components[0].Policy = "bundled" },
		},
		{
			name:   "empty license",
			mutate: func(l *buildinfo.Lock) { l.Components[0].License = "" },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			l := validLock()
			tc.mutate(&l)
			err := l.Validate()
			if err == nil {
				t.Fatalf("expected validation error for %s, got nil", tc.name)
			}
			if errcode.CodeOf(err) != errcode.InvalidInput {
				t.Fatalf("code = %v, want %v (err=%v)", errcode.CodeOf(err), errcode.InvalidInput, err)
			}
		})
	}
}

func TestValidPathComponent(t *testing.T) {
	good := []string{"v10.6.6", "appium-uiautomator2-server-v10.6.6.apk", "a", "v1.2.3-rc.1", "COM10", "console"}
	for _, s := range good {
		if err := buildinfo.ValidPathComponent(s); err != nil {
			t.Errorf("ValidPathComponent(%q) = %v, want nil", s, err)
		}
	}
	bad := []string{
		"", ".", "..", "/", "a/b", `a\b`, "../x", `..\x`, "C:", "C:x", "a\x00b", "a\nb", "trail.", "trail ",
		"CON", "con.txt", "NUL", "nul.apk", "PRN", "AUX", "COM1", "lpt9.apk", "a*b", "a?b", "a|b", `a"b`, "a<b",
		strings.Repeat("a", 256),
	}
	for _, s := range bad {
		err := buildinfo.ValidPathComponent(s)
		if err == nil {
			t.Errorf("ValidPathComponent(%q) = nil, want error", s)
			continue
		}
		if errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("ValidPathComponent(%q) code = %v, want INVALID_INPUT", s, errcode.CodeOf(err))
		}
	}
}
