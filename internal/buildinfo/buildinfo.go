// Package buildinfo reports the Fahis version and build identity.
package buildinfo

import (
	"fmt"
	"runtime"
	"runtime/debug"
)

// Set at link time by GoReleaser: -X github.com/pinsay-dev/fahis/internal/buildinfo.Version=...
var (
	Version = "0.0.0-dev"
	Commit  = ""
	Date    = ""
)

// Info is the machine-readable build identity.
type Info struct {
	Version   string `json:"version"`
	Commit    string `json:"commit,omitempty"`
	Date      string `json:"date,omitempty"`
	GoVersion string `json:"goVersion"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
}

// Get returns the current build identity.
func Get() Info {
	commit := Commit
	if commit == "" {
		if bi, ok := debug.ReadBuildInfo(); ok {
			for _, s := range bi.Settings {
				if s.Key == "vcs.revision" {
					commit = s.Value
				}
			}
		}
	}
	return Info{Version: Version, Commit: commit, Date: Date, GoVersion: runtime.Version(), OS: runtime.GOOS, Arch: runtime.GOARCH}
}

// String returns a one-line human-readable version.
func String() string {
	i := Get()
	return fmt.Sprintf("fahis %s (%s/%s, %s)", i.Version, i.OS, i.Arch, i.GoVersion)
}
