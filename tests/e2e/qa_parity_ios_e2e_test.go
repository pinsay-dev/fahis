//go:build e2e && darwin

package e2e

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/runner"
)

// The native iOS demo registers fahisdemo:// (Info.plist) and handles host "parity": it opens ParityView and shows
// the query in link_params (ContentView.onOpenURL).
const qaIOSDeepLink = "fahisdemo://parity?qa=1"

func qaIOSHead(name string) string {
	return "schemaVersion: 1\nname: " + name + "\nstatus: validated\nplatforms: [ios]\napp:\n  ios: " + iosNativeBundle + "\n" +
		"defaults:\n  actionTimeoutMs: 10000\n  waitTimeoutMs: 10000\n  pollMs: 200\n" +
		"setup:\n  reset: none\n  launch: true\n" +
		"steps:\n" +
		"  - id: login-visible\n    wait:\n      predicate: {kind: visible, selector: {accessibilityId: login}}\n"
}

// TestQAParityIOS — REQUEST items 1, 2, 5 on an iOS simulator named fahis-* (PLAN § B iOS column, T305/T311):
// default ar matching, open_link, press_key home, erase_text, and UNSUPPORTED_CAPABILITY (never a silent pass)
// for back and clear_state.
//
//	FAHIS_IOS_E2E=1 FAHIS_E2E_IOS_SIM=fahis-ios-27-2 go test -tags e2e -count=1 -run TestQAParityIOS -v ./tests/e2e/
func TestQAParityIOS(t *testing.T) {
	env := newIOSEnv(t, iosNativeBundle)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	run := func(t *testing.T, name, body string) *runner.TestResult {
		t.Helper()
		p := filepath.Join(t.TempDir(), name+".fahis.yaml")
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		env.terminate(ctx, t, iosNativeBundle)
		res, err := runner.Run(ctx, []string{p}, runner.Options{
			Config: env.cfg, Opener: env.opener, Targets: []string{iosTargetName}, Timeout: 3 * time.Minute,
			Home: env.home, Lock: env.lock, Log: io.Discard, RunsDir: filepath.Join(env.project, "runs"),
		})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return &res.Tests[0]
	}
	stepOf := func(tr *runner.TestResult, id string) *runner.StepResult {
		a := tr.Attempts[len(tr.Attempts)-1]
		for i := range a.Steps {
			if a.Steps[i].ID == id {
				return &a.Steps[i]
			}
		}
		return nil
	}

	t.Run("parity item1 — ar default on iOS names", func(t *testing.T) {
		tr := run(t, "ar", qaIOSHead("qa ios ar")+
			"  - id: tap-login-empty\n    tap: {target: {selector: {accessibilityId: login}}}\n"+
			"  - id: error-ar\n    assert:\n      predicate:\n        kind: exists\n        selector: {accessibilityId: error, name: {value: \"اسمُ المُستخدِم مطلوبٌ\"}}\n"+
			"  - id: error-contains\n    assert:\n      predicate:\n        kind: exists\n        selector: {accessibilityId: error, name: {contains: \"مطلوب\"}}\n")
		if tr.Result != runner.Passed {
			t.Fatalf("result %s: %+v", tr.Result, tr.Attempts)
		}
	})

	t.Run("parity item2 — open_link, press_key home, erase_text on iOS", func(t *testing.T) {
		tr := run(t, "actions", qaIOSHead("qa ios actions")+
			"  - id: fill\n    fill: {target: {selector: {accessibilityId: user}}, text: \"مستخدم تجريبي\", replace: true}\n"+
			"  - id: erase\n    erase_text: {target: {selector: {accessibilityId: user}}, chars: 6}\n"+
			"  - id: echo\n    assert:\n      predicate:\n        kind: exists\n        selector: {accessibilityId: echo, name: {value: \"مستخدم\"}}\n"+
			"  - id: home\n    press_key: {key: home}\n"+
			"  - id: link\n    open_link: {url: \""+qaIOSDeepLink+"\"}\n"+
			"  - id: back-in-app\n    wait:\n      predicate: {kind: visible, selector: {accessibilityId: link_params}}\n"+
			"  - id: link-arrived\n    assert:\n      predicate: {kind: text, selector: {accessibilityId: link_params}, expected: \"qa=1\"}\n")
		if tr.Result != runner.Passed {
			t.Fatalf("result %s: %+v", tr.Result, tr.Attempts)
		}
	})

	t.Run("parity item5 — unsupported on iOS fails with UNSUPPORTED_CAPABILITY, never passes", func(t *testing.T) {
		for name, step := range map[string]string{
			"back":        "  - id: x\n    press_key: {key: back}\n",
			"clear_state": "  - id: x\n    clear_state: {}\n",
		} {
			tr := run(t, name, qaIOSHead("qa ios "+name)+step+
				"  - id: ok\n    assert:\n      predicate: {kind: visible, selector: {accessibilityId: login}}\n")
			if tr.Result == runner.Passed {
				t.Errorf("%s passed on iOS", name)
				continue
			}
			code := tr.Attempts[len(tr.Attempts)-1].ErrorCode
			if sr := stepOf(tr, "x"); sr != nil && sr.ErrorCode != "" {
				code = sr.ErrorCode
			}
			if !strings.Contains(code, "UNSUPPORTED_CAPABILITY") {
				t.Errorf("%s: code %q, want UNSUPPORTED_CAPABILITY", name, code)
			}
		}
	})
}
