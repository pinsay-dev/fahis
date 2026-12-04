package buildinfo_test

import (
	"testing"

	"github.com/pinsay-dev/fahis/internal/buildinfo"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func hostComponent() buildinfo.Component {
	return buildinfo.Component{
		Name:            "demo-cli",
		Version:         "1.2.3",
		Source:          "https://example.com/demo",
		License:         "Apache-2.0",
		Policy:          "host_installed_only",
		HostCompat:      []string{"darwin"},
		AdapterRevision: 1,
		Qualification:   buildinfo.Qualification{Status: "unqualified", Evidence: "test"},
		HostProbe:       &buildinfo.HostProbe{Executables: []string{"demo"}, Args: []string{"--version"}, Accepted: "1.2.3"},
	}
}

func hostLock(c buildinfo.Component) buildinfo.Lock {
	return buildinfo.Lock{SchemaVersion: 1, UnicodeVersion: "17.0.0", Components: []buildinfo.Component{c}}
}

func TestHostInstalledComponent(t *testing.T) {
	if err := hostLock(hostComponent()).Validate(); err != nil {
		t.Fatalf("valid host_installed_only component: %v", err)
	}
	c := hostComponent()
	c.HostProbe.Accepted = ""
	if err := hostLock(c).Validate(); err != nil {
		t.Fatalf("empty accepted: %v", err)
	}
	cases := map[string]func(*buildinfo.Component){
		"url":             func(c *buildinfo.Component) { c.URL = "https://example.com/x" },
		"sha256":          func(c *buildinfo.Component) { c.SHA256 = "00" },
		"size":            func(c *buildinfo.Component) { c.Size = 1 },
		"artifact":        func(c *buildinfo.Component) { c.Artifact = "x.tgz" },
		"http source":     func(c *buildinfo.Component) { c.Source = "http://example.com/demo" },
		"no hostProbe":    func(c *buildinfo.Component) { c.HostProbe = nil },
		"no executables":  func(c *buildinfo.Component) { c.HostProbe.Executables = nil },
		"exe extension":   func(c *buildinfo.Component) { c.HostProbe.Executables = []string{"sdb.exe"} },
		"executable path": func(c *buildinfo.Component) { c.HostProbe.Executables = []string{"a/b"} },
		"no args":         func(c *buildinfo.Component) { c.HostProbe.Args = nil },
		"range accepted":  func(c *buildinfo.Component) { c.HostProbe.Accepted = "^3.2" },
		"hostProbe on redistributable": func(c *buildinfo.Component) {
			*c = buildinfo.Component{
				Name: "demo", Version: "1.0.0", Artifact: "demo.bin", Source: "https://example.com", URL: "https://example.com/demo.bin",
				SHA256: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef", Size: 1, License: "MIT",
				Policy: "redistributable", HostProbe: &buildinfo.HostProbe{Executables: []string{"demo"}, Args: []string{"--version"}},
			}
		},
	}
	for name, mut := range cases {
		t.Run(name, func(t *testing.T) {
			c := hostComponent()
			c.HostProbe = &buildinfo.HostProbe{Executables: []string{"demo"}, Args: []string{"--version"}, Accepted: "1.2.3"}
			mut(&c)
			err := hostLock(c).Validate()
			if err == nil {
				t.Fatal("want error")
			}
			if errcode.CodeOf(err) != errcode.InvalidInput {
				t.Fatalf("code = %v, want InvalidInput (%v)", errcode.CodeOf(err), err)
			}
		})
	}
}
