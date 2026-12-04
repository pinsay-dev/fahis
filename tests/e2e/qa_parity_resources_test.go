//go:build e2e && (darwin || linux)

package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// qaADBShim makes an SDK folder that mirrors the real one, with platform-tools/adb replaced by a script that logs
// every invocation to log and then runs the real adb. It returns the folder.
func qaADBShim(t *testing.T, realADB, log string) string {
	t.Helper()
	realTools := filepath.Dir(realADB)
	realSDK := filepath.Dir(realTools)
	shim := t.TempDir()
	entries, err := os.ReadDir(realSDK)
	if err != nil {
		t.Fatal(err)
	}
	for _, en := range entries {
		if en.Name() == "platform-tools" {
			continue
		}
		if err := os.Symlink(filepath.Join(realSDK, en.Name()), filepath.Join(shim, en.Name())); err != nil {
			t.Fatal(err)
		}
	}
	tools := filepath.Join(shim, "platform-tools")
	if err := os.MkdirAll(tools, 0o755); err != nil {
		t.Fatal(err)
	}
	tEntries, err := os.ReadDir(realTools)
	if err != nil {
		t.Fatal(err)
	}
	for _, en := range tEntries {
		if en.Name() == "adb" {
			continue
		}
		if err := os.Symlink(filepath.Join(realTools, en.Name()), filepath.Join(tools, en.Name())); err != nil {
			t.Fatal(err)
		}
	}
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '" + log + "'\nexec '" + realADB + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(tools, "adb"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return shim
}

func qaCount(t *testing.T, log string, subs ...string) (match, total int) {
	t.Helper()
	raw, err := os.ReadFile(log)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if l == "" {
			continue
		}
		total++
		for _, s := range subs {
			if strings.Contains(l, s) {
				match++
				break
			}
		}
	}
	return match, total
}

// qaCPUPerWaitSecond is the most CPU (user+sys, children included) one second of waiting may cost after T301.
// Before T301 (0.1.1) a polling wait spawned 2–4 host adb processes per 200 ms poll.
// T301 measured on emulator-5580, 30 s wait-heavy test: 0.1.1 5.30 s user+sys (≈ 0.17 s per wait second), after T301
// 1.02 s (≈ 0.034 s per second). 0.10 leaves room for a busy host and still fails anything near the 0.1.1 cost.
const qaCPUPerWaitSecond = 0.10

// TestQAParityResources — REQUEST item 3: no host adb process per observation (T301), CPU down on a wait-heavy
// flow, peak RSS ≤ 40 MB (PLAN findings and verification 3). The flow is valid for 0.1.1 too, so a baseline binary
// (FAHIS_QA_BASELINE_BIN, e.g. the benchmark's 0.1.1 build) runs the same file for the before/after ratio.
func TestQAParityResources(t *testing.T) {
	e := newQAParityEnv(t)
	const waitMs = 15000
	// MainActivity's login button never goes away: the wait polls for 15 s, then fails WAIT_TIMEOUT (exit 1).
	f := e.file("tests/poll.fahis.yaml", "schemaVersion: 1\nname: qa poll\nstatus: validated\nplatforms: [android]\napp:\n  android: "+nativeDemoPkg+"\n"+
		"defaults:\n  waitTimeoutMs: 10000\n  pollMs: 200\n  actionTimeoutMs: 10000\n  match: exact\n"+
		"setup:\n  reset: none\n  launch: true\n"+
		"finally:\n  - id: stop\n    terminate: {appId: \"$app\"}\n"+
		"steps:\n"+
		"  - id: ready\n    wait:\n      predicate: {kind: visible, selector: {resourceId: \""+nativeDemoPkg+":id/login\"}}\n"+
		"  - id: poll\n    wait:\n      timeoutMs: 15000\n      predicate: {kind: absent, selector: {resourceId: \""+nativeDemoPkg+":id/login\"}}\n"+
		"  - id: never\n    assert:\n      predicate: {kind: absent, selector: {resourceId: \""+nativeDemoPkg+":id/login\"}}\n")

	measure := func(label, bin string) (*qaUsage, int, int) {
		log := filepath.Join(t.TempDir(), "adb-calls.log")
		shim := qaADBShim(t, e.adb, log)
		e.env = []string{"ANDROID_HOME=" + shim, "ANDROID_SDK_ROOT=" + shim}
		e.bin0 = bin
		defer func() { e.env, e.bin0 = nil, "" }()
		out, code, rec := e.run(nil, f)
		if code != 1 {
			t.Fatalf("%s: exit %d, want 1 (WAIT_TIMEOUT)\n%s", label, code, out)
		}
		if s := qaStep(qaTests(rec)[0], "poll"); qaStr(s, "errorCode") != "WAIT_TIMEOUT" {
			t.Fatalf("%s: poll = %v", label, s)
		}
		perObserve, total := qaCount(t, log, "dumpsys window", "getprop")
		t.Logf("%s: cpu %s, peak RSS %.1f MB, adb processes %d (dumpsys window/getprop: %d)",
			label, e.usage.CPU.Round(10*time.Millisecond), float64(e.usage.PeakRSS)/(1<<20), total, perObserve)
		return e.usage, perObserve, total
	}

	t.Run("parity item3 — no host adb process per observation", func(t *testing.T) {
		_, perObserve, _ := measure("this build", "")
		// a 15 s wait at 200 ms is ~75 observations: before T301 that was 150-300 spawns of these two commands.
		if perObserve > 4 {
			t.Errorf("%d host `adb shell dumpsys window|getprop` processes during a 15 s wait (want ≤ 4: window over the adb wire protocol, locale cached per session)", perObserve)
		}
	})

	t.Run("parity item3 — CPU and peak memory on a wait-heavy flow", func(t *testing.T) {
		u, _, _ := measure("this build", "")
		// PeakRSS is ru_maxrss of the whole process tree (fahis, adb, this test's shim): ≤ 40 MB, or with a baseline
		// no more than 15 % over 0.1.1 measured the same way (J02's "171 MB" was a misread: PLAN findings).
		rssBound := int64(40 << 20)
		if per := u.CPU.Seconds() / (waitMs / 1000.0); per > qaCPUPerWaitSecond {
			t.Errorf("CPU %.3f s per second of waiting, want ≤ %.3f", per, qaCPUPerWaitSecond)
		}
		base := os.Getenv("FAHIS_QA_BASELINE_BIN")
		if base == "" {
			t.Log("FAHIS_QA_BASELINE_BIN not set: no before/after ratio")
			if u.PeakRSS > rssBound {
				t.Errorf("peak RSS %.1f MB, want ≤ 40 MB", float64(u.PeakRSS)/(1<<20))
			}
			return
		}
		if out, err := exec.Command(base, "version").CombinedOutput(); err != nil {
			t.Fatalf("baseline %s: %v\n%s", base, err, out)
		} else {
			t.Logf("baseline: %s", strings.TrimSpace(string(out)))
		}
		// 0.1.1 refuses members it does not know (privacy.failureScreenshots, textMatch): give it its own config
		cfgPath := filepath.Join(e.project, "fahis.config.json")
		orig, err := os.ReadFile(cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(orig, &m); err != nil {
			t.Fatal(err)
		}
		delete(m, "textMatch")
		if p, ok := m["privacy"].(map[string]any); ok {
			delete(p, "failureScreenshots")
		}
		old, _ := json.MarshalIndent(m, "", "  ")
		if err := os.WriteFile(cfgPath, old, 0o644); err != nil {
			t.Fatal(err)
		}
		b, _, _ := measure("baseline", base)
		if err := os.WriteFile(cfgPath, orig, 0o644); err != nil {
			t.Fatal(err)
		}
		if lim := b.PeakRSS * 115 / 100; lim > rssBound {
			rssBound = lim
		}
		if u.PeakRSS > rssBound {
			t.Errorf("peak RSS %.1f MB, want ≤ %.1f MB (baseline %.1f MB)", float64(u.PeakRSS)/(1<<20), float64(rssBound)/(1<<20), float64(b.PeakRSS)/(1<<20))
		}
		if ratio := u.CPU.Seconds() / b.CPU.Seconds(); ratio > 0.6 {
			t.Errorf("CPU %s vs baseline %s (%.0f%%): want ≥ 40 %% less", u.CPU, b.CPU, ratio*100)
		}
	})
}
