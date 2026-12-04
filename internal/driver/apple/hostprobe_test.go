package apple

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

// hostRunner answers the probe's commands from recorded outputs.
type hostRunner struct {
	selectOut, selectErr string
	xcodeOut, xcodeErr   string
	runtimes             []byte
	runtimesErr          bool
	calls                []string
}

func (h *hostRunner) Run(_ context.Context, name string, args []string, _ io.Reader) ([]byte, []byte, error) {
	h.calls = append(h.calls, name+" "+strings.Join(args, " "))
	switch name {
	case "xcode-select":
		if h.selectErr != "" {
			return nil, []byte(h.selectErr), errors.New("exit status 2")
		}
		return []byte(h.selectOut), nil, nil
	case "xcodebuild":
		if h.xcodeErr != "" {
			return nil, []byte(h.xcodeErr), errors.New("exit status 1")
		}
		return []byte(h.xcodeOut), nil, nil
	case "xcrun":
		if h.runtimesErr {
			return nil, []byte("xcrun: error: unable to find utility \"simctl\""), errors.New("exit status 72")
		}
		return h.runtimes, nil, nil
	}
	return nil, nil, errors.New("unexpected " + name)
}

func goodHost(t *testing.T) *hostRunner {
	return &hostRunner{
		selectOut: "/Applications/Xcode.app/Contents/Developer\n",
		xcodeOut:  "Xcode 27.2\nBuild version 27B52\n",
		runtimes:  simctlData(t, "runtimes.json"),
	}
}

func byID(cs []HostCheck) map[string]HostCheck {
	m := map[string]HostCheck{}
	for _, c := range cs {
		m[c.ID] = c
	}
	return m
}

func TestProbeHostQualified(t *testing.T) {
	h := goodHost(t)
	cs := ProbeHost(t.Context(), h, "darwin")
	if len(cs) != 5 {
		t.Fatalf("checks = %v", cs)
	}
	m := byID(cs)
	for id, want := range map[string]string{
		"apple.xcode_select": "pass", "apple.xcodebuild": "pass", "apple.simctl_runtimes": "pass",
		"apple.wda_source": "pass", "apple.physical_signing": "warn",
	} {
		if m[id].Status != want {
			t.Errorf("%s = %s (%s), want %s", id, m[id].Status, m[id].Evidence, want)
		}
	}
	if !strings.Contains(m["apple.wda_source"].Evidence, "16.16.0") || !strings.Contains(m["apple.wda_source"].Evidence, WDASource.SHA256[:12]) {
		t.Errorf("wda evidence = %s", m["apple.wda_source"].Evidence)
	}
	if !strings.Contains(m["apple.simctl_runtimes"].Evidence, "tvos 27.2 (24K150)") {
		t.Errorf("runtimes evidence = %s", m["apple.simctl_runtimes"].Evidence)
	}
	want := []string{"xcode-select -p", "xcodebuild -version", "xcrun simctl list -j runtimes"}
	if strings.Join(h.calls, "|") != strings.Join(want, "|") {
		t.Errorf("calls = %v", h.calls)
	}
}

func TestProbeHostNotDarwin(t *testing.T) {
	h := goodHost(t)
	cs := ProbeHost(t.Context(), h, "linux")
	if len(cs) != 5 || len(h.calls) != 0 {
		t.Fatalf("checks %v calls %v", cs, h.calls)
	}
	for _, c := range cs {
		if c.Status != "not_applicable" {
			t.Fatalf("%+v", c)
		}
	}
}

func TestProbeHostUnqualifiedXcode(t *testing.T) {
	h := goodHost(t)
	h.xcodeOut = "Xcode 26.1\nBuild version 17B55\n"
	h.runtimes = []byte(`{"runtimes":[{"identifier":"com.apple.CoreSimulator.SimRuntime.iOS-26-1","version":"26.1","buildversion":"23B80","platform":"iOS","isAvailable":true,"name":"iOS 26.1"}]}`)
	m := byID(ProbeHost(t.Context(), h, "darwin"))
	if m["apple.xcodebuild"].Status != "warn" || !strings.Contains(m["apple.xcodebuild"].Evidence, "26.1") {
		t.Errorf("xcodebuild = %+v", m["apple.xcodebuild"])
	}
	if m["apple.simctl_runtimes"].Status != "warn" {
		t.Errorf("runtimes = %+v", m["apple.simctl_runtimes"])
	}
}

func TestProbeHostFailures(t *testing.T) {
	h := &hostRunner{
		selectErr: "xcode-select: error: unable to get active developer directory",
		xcodeErr:  "xcode-select: error: tool 'xcodebuild' requires Xcode",
		runtimes:  []byte(`{"runtimes":[{"identifier":"com.apple.CoreSimulator.SimRuntime.iOS-27-2","version":"27.2","buildversion":"24B8117","platform":"iOS","isAvailable":false,"name":"iOS 27.2"}]}`),
	}
	m := byID(ProbeHost(t.Context(), h, "darwin"))
	for _, id := range []string{"apple.xcode_select", "apple.xcodebuild", "apple.simctl_runtimes"} {
		if m[id].Status != "fail" || m[id].Evidence == "" {
			t.Errorf("%s = %+v", id, m[id])
		}
	}
	if !strings.Contains(m["apple.xcode_select"].Evidence, "unable to get active developer directory") {
		t.Errorf("evidence = %s", m["apple.xcode_select"].Evidence)
	}
	h.runtimesErr = true
	m = byID(ProbeHost(t.Context(), h, "darwin"))
	if m["apple.simctl_runtimes"].Status != "fail" {
		t.Errorf("runtimes = %+v", m["apple.simctl_runtimes"])
	}
	h.xcodeOut, h.xcodeErr = "garbage", ""
	if m = byID(ProbeHost(t.Context(), h, "darwin")); m["apple.xcodebuild"].Status != "fail" {
		t.Errorf("xcodebuild = %+v", m["apple.xcodebuild"])
	}
}

func TestProbeHostTvOSOnly(t *testing.T) {
	h := goodHost(t)
	h.runtimes = []byte(`{"runtimes":[{"identifier":"com.apple.CoreSimulator.SimRuntime.tvOS-27-2","version":"27.2","buildversion":"24K150","platform":"tvOS","isAvailable":true,"name":"tvOS 27.2"}]}`)
	m := byID(ProbeHost(t.Context(), h, "darwin"))
	if c := m["apple.simctl_runtimes"]; c.Status != "pass" || !strings.Contains(c.Evidence, "tvos 27.2 (24K150)") {
		t.Fatalf("tvOS-only host = %+v", c)
	}
	h.runtimes = []byte(`{"runtimes":[{"identifier":"com.apple.CoreSimulator.SimRuntime.tvOS-27-2","version":"27.2","buildversion":"24K999","platform":"tvOS","isAvailable":true,"name":"tvOS 27.2"}]}`)
	if c := byID(ProbeHost(t.Context(), h, "darwin"))["apple.simctl_runtimes"]; c.Status != "warn" {
		t.Fatalf("other tvOS build = %+v", c)
	}
}
