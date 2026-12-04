package apple

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// HostCheck is one doctor check result. Status is "pass", "warn", "fail" or "not_applicable".
type HostCheck struct{ ID, Status, Evidence string }

var (
	xcodeVersionRE = regexp.MustCompile(`(?m)^Xcode (\S+)\s*$`)
	xcodeBuildRE   = regexp.MustCompile(`(?m)^Build version (\S+)\s*$`)
)

var hostCheckIDs = []string{"apple.xcode_select", "apple.xcodebuild", "apple.simctl_runtimes", "apple.wda_source", "apple.physical_signing"}

// ProbeHost runs the read-only Apple host checks of SPEC §16.1. It never boots, installs or changes anything.
// goos other than "darwin" marks every check not_applicable.
func ProbeHost(ctx context.Context, run Runner, goos string) []HostCheck {
	if goos != "darwin" {
		out := make([]HostCheck, len(hostCheckIDs))
		for i, id := range hostCheckIDs {
			out[i] = HostCheck{ID: id, Status: "not_applicable", Evidence: "Apple automation needs macOS; this host is " + goos}
		}
		return out
	}
	if run == nil {
		run = ExecRunner{}
	}
	return []HostCheck{
		probeXcodeSelect(ctx, run),
		probeXcodebuild(ctx, run),
		probeRuntimes(ctx, run),
		{ID: "apple.wda_source", Status: "pass", Evidence: fmt.Sprintf("%s %s pinned, sha256 %s", WDASource.Name, WDASource.Version, WDASource.SHA256[:12])},
		{ID: "apple.physical_signing", Status: "warn", Evidence: "physical devices unqualified"},
	}
}

func probeXcodeSelect(ctx context.Context, run Runner) HostCheck {
	out, stderr, err := run.Run(ctx, "xcode-select", []string{"-p"}, nil)
	if err != nil {
		return HostCheck{ID: "apple.xcode_select", Status: "fail", Evidence: probeFailure("xcode-select -p", stderr, err)}
	}
	p := strings.TrimSpace(string(out))
	if p == "" {
		return HostCheck{ID: "apple.xcode_select", Status: "fail", Evidence: "xcode-select -p printed no path"}
	}
	return HostCheck{ID: "apple.xcode_select", Status: "pass", Evidence: "developer directory " + clip(p, 200)}
}

func probeXcodebuild(ctx context.Context, run Runner) HostCheck {
	const id = "apple.xcodebuild"
	out, stderr, err := run.Run(ctx, "xcodebuild", []string{"-version"}, nil)
	if err != nil {
		return HostCheck{ID: id, Status: "fail", Evidence: probeFailure("xcodebuild -version", stderr, err)}
	}
	v, b := xcodeVersionRE.FindStringSubmatch(string(out)), xcodeBuildRE.FindStringSubmatch(string(out))
	if v == nil || b == nil {
		return HostCheck{ID: id, Status: "fail", Evidence: "xcodebuild -version output was not recognised"}
	}
	for _, q := range Qualified {
		if q.Status == "qualified" && q.Xcode == v[1] && q.XcodeBuild == b[1] {
			return HostCheck{ID: id, Status: "pass", Evidence: fmt.Sprintf("Xcode %s build %s is qualified", v[1], b[1])}
		}
	}
	return HostCheck{ID: id, Status: "warn", Evidence: fmt.Sprintf("Xcode %s build %s is not qualified; Fahis may still work", v[1], b[1])}
}

func probeRuntimes(ctx context.Context, run Runner) HostCheck {
	const id = "apple.simctl_runtimes"
	rts, err := Simctl{Run: run}.Runtimes(ctx)
	if err != nil {
		return HostCheck{ID: id, Status: "fail", Evidence: clip(err.Error(), 300)}
	}
	var names []string
	qualified := false
	for _, r := range rts {
		if !r.Available {
			continue
		}
		names = append(names, fmt.Sprintf("%s %s (%s)", r.Platform, r.Version, r.BuildVersion))
		if isQualifiedRuntime(r) {
			qualified = true
		}
	}
	switch {
	case len(names) == 0:
		return HostCheck{ID: id, Status: "fail", Evidence: "no iOS or tvOS simulator runtime is installed"}
	case !qualified:
		return HostCheck{ID: id, Status: "warn", Evidence: "no qualified runtime; installed: " + strings.Join(names, ", ")}
	}
	return HostCheck{ID: id, Status: "pass", Evidence: "installed: " + strings.Join(names, ", ")}
}

func probeFailure(what string, stderr []byte, err error) string {
	msg := what + " failed"
	if l := firstLine(string(stderr)); l != "" {
		msg += ": " + clip(l, 200)
	} else {
		msg += ": " + clip(err.Error(), 200)
	}
	return msg
}
