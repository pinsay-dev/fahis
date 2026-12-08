package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/testingbot"
	"github.com/pinsay-dev/fahis/internal/testingbot/tbtest"
)

const tbApp = "dev.pinsay.fahis.demo.nativeapp"

func tbEnv(srv *tbtest.Server) func(string) string {
	return func(k string) string {
		switch k {
		case "TESTINGBOT_KEY":
			return srv.Key
		case "TESTINGBOT_SECRET":
			return srv.Secret
		}
		return ""
	}
}

func tbCLIConfig(t *testing.T, srv *tbtest.Server) string {
	t.Helper()
	return writeConfig(t, fmt.Sprintf(`{"schemaVersion": 1, "language": "en", "allowedApps": [%q],
		"targets": {"cloud": {"platform": "android", "app": %q, "testingbot": {"appUrl": "tb://app", "device": "Galaxy S23", "hubUrl": %q, "apiUrl": %q}}}}`,
		tbApp, tbApp, srv.HubURL(), srv.APIURL()))
}

func countReq(srv *tbtest.Server, method, path string) int {
	n := 0
	for _, r := range srv.Requests {
		if r.Method == method && r.Path == path {
			n++
		}
	}
	return n
}

func TestDevicesTestingBotJSON(t *testing.T) {
	isolateEnv(t)
	srv := tbtest.New(t)
	cfg := tbCLIConfig(t, srv)
	var stdout, stderr bytes.Buffer
	code := execute(context.Background(), []string{"--config", cfg, "--json", "devices", "--testingbot"}, &stdout, &stderr, deps{getenv: tbEnv(srv)})
	if code != 0 {
		t.Fatalf("exit=%d stderr=%s", code, stderr.String())
	}
	var got struct {
		Provider string
		Devices  []map[string]any
	}
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("%v: %s", err, stdout.String())
	}
	if got.Provider != "testingbot" || len(got.Devices) != 2 || got.Devices[1]["name"] != "Pixel 8" ||
		got.Devices[1]["modelNumber"] != "GKWS6" || got.Devices[1]["platform"] != "android" ||
		got.Devices[1]["version"] != "17.0" || got.Devices[1]["available"] != false || got.Devices[1]["id"] != float64(46) {
		t.Fatalf("shape: %s", stdout.String())
	}
	if countReq(srv, "GET", "/v1/devices") != 1 {
		t.Fatalf("requests: %+v", srv.Requests)
	}
}

func TestDevicesTestingBotAvailableAndText(t *testing.T) {
	isolateEnv(t)
	srv := tbtest.New(t)
	cfg := tbCLIConfig(t, srv)
	var stdout, stderr bytes.Buffer
	code := execute(context.Background(), []string{"--config", cfg, "devices", "--testingbot", "--available"}, &stdout, &stderr, deps{getenv: tbEnv(srv)})
	if code != 0 {
		t.Fatalf("exit=%d stderr=%s", code, stderr.String())
	}
	if countReq(srv, "GET", "/v1/devices/available") != 1 {
		t.Fatalf("requests: %+v", srv.Requests)
	}
	out := stdout.String()
	if !strings.Contains(out, "TestingBot android devices (1)") || !strings.Contains(out, "23  Galaxy S23  SM-S911B  android 13.0  available") {
		t.Fatalf("output: %q", out)
	}
}

func TestDevicesTestingBotErrors(t *testing.T) {
	isolateEnv(t)
	srv := tbtest.New(t)
	for _, tc := range []struct {
		args []string
		env  func(string) string
		want int
		msg  string
	}{
		{[]string{"devices", "--testingbot"}, func(string) string { return "" }, errcode.ExitPrerequisite, "TestingBot credentials are not set"},
		{[]string{"devices", "--available"}, tbEnv(srv), errcode.ExitInvalidInput, "--available applies only with --testingbot"},
		{[]string{"devices", "--testingbot", "--worker", "w"}, tbEnv(srv), errcode.ExitInvalidInput, "--testingbot and --worker exclude each other"},
		{[]string{"devices", "--testingbot", "--platform", "tvos"}, tbEnv(srv), errcode.ExitInvalidInput, "unsupported platform"},
	} {
		var stdout, stderr bytes.Buffer
		code := execute(context.Background(), tc.args, &stdout, &stderr, deps{getenv: tc.env})
		if code != tc.want || !strings.Contains(stderr.String()+stdout.String(), tc.msg) {
			t.Errorf("%v: exit=%d want %d, stderr=%q", tc.args, code, tc.want, stderr.String())
		}
	}
}

func TestTestingBotSecretsAreRedactedFromErrors(t *testing.T) {
	isolateEnv(t)
	const secret = "tb-secret-value-9f3"
	env := func(k string) string {
		if k == "TESTINGBOT_SECRET" {
			return secret
		}
		return ""
	}
	cfg := writeConfig(t, `{"schemaVersion": 1, "language": "en"}`)
	var stdout, stderr bytes.Buffer
	// a bad platform value echoing the secret is printed through the redacting stderr writer
	code := execute(context.Background(), []string{"--config", cfg, "devices", "--testingbot", "--platform", "x" + secret}, &stdout, &stderr, deps{getenv: env})
	if code == 0 {
		t.Fatal("want an error")
	}
	if strings.Contains(stderr.String()+stdout.String(), secret) || !strings.Contains(stderr.String(), "[REDACTED]") {
		t.Fatalf("secret leaked or not redacted: %q", stderr.String())
	}
}

func TestRunOnTestingBotOpensReportsAndDeletes(t *testing.T) {
	isolateEnv(t)
	srv := tbtest.New(t)
	cfg := tbCLIConfig(t, srv)
	dir := t.TempDir()
	body := "schemaVersion: 1\nname: t\nplatforms: [android]\napp:\n  android: " + tbApp + "\nstatus: validated\nsteps:\n  - id: a\n    assert:\n      predicate: {kind: exists, selector: {accessibilityId: x}}\n"
	file := writeCLIFile(t, dir, "one.fahis.yaml", body)
	var stdout, stderr bytes.Buffer
	code := execute(context.Background(), []string{"--config", cfg, "run", file, "--output", filepath.Join(dir, "runs")}, &stdout, &stderr, deps{getenv: tbEnv(srv)})
	if code == errcode.ExitInvalidInput {
		t.Fatalf("exit=%d stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	sid := "/wd/hub/session/tbtest-session-1"
	if n := countReq(srv, "POST", "/wd/hub/session"); n != 1 {
		t.Errorf("sessions opened = %d", n)
	}
	if n := countReq(srv, "PUT", "/v1/tests/tbtest-session-1"); n != 1 {
		t.Errorf("verdicts = %d", n)
	}
	if n := countReq(srv, "DELETE", sid); n != 1 {
		t.Errorf("deletes = %d", n)
	}
	last := srv.Requests[len(srv.Requests)-1]
	if last.Method != "DELETE" {
		t.Errorf("the session is deleted last, got %s %s", last.Method, last.Path)
	}
}

func TestDevicesTestingBotIOS(t *testing.T) {
	isolateEnv(t)
	srv := tbtest.New(t)
	srv.Devices = append(srv.Devices, testingbot.Device{ID: 77, Name: "iPhone 17 Pro", ModelNumber: "A3101", PlatformName: "iOS", Version: "26.5", Resolution: "1206x2622", Available: true})
	cfg := tbCLIConfig(t, srv)
	var stdout, stderr bytes.Buffer
	code := execute(context.Background(), []string{"--config", cfg, "devices", "--testingbot", "--platform", "ios"}, &stdout, &stderr, deps{getenv: tbEnv(srv)})
	if code != 0 {
		t.Fatalf("exit=%d stderr=%s", code, stderr.String())
	}
	out := stdout.String()
	if !strings.Contains(out, "TestingBot ios devices (1)") || !strings.Contains(out, "77  iPhone 17 Pro  A3101  ios 26.5  1206x2622  available") || strings.Contains(out, "Galaxy") {
		t.Fatalf("output: %q", out)
	}
}
