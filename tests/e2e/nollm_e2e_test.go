//go:build e2e

package e2e

import (
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// nollmDeadPort is the discard port: nothing listens on it, so every proxied connection is refused at once.
const nollmDeadPort = "9"

// nollmEnv returns the environment of a replay that has no LLM endpoint: every proxy variable points at a closed
// port, loopback bypasses the proxy (adb and the device forwards), and no API key or provider variable is set.
func nollmEnv(environ []string, home string) []string {
	dead := "http://127.0.0.1:" + nollmDeadPort
	var env []string
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		upper := strings.ToUpper(name)
		switch {
		case strings.HasSuffix(upper, "_API_KEY"),
			strings.HasPrefix(upper, "OPENAI"),
			strings.HasPrefix(upper, "ANTHROPIC"),
			upper == "HTTP_PROXY", upper == "HTTPS_PROXY", upper == "ALL_PROXY", upper == "NO_PROXY",
			upper == "FAHIS_HOME":
			continue
		}
		env = append(env, kv)
	}
	return append(env,
		"HTTP_PROXY="+dead, "HTTPS_PROXY="+dead, "ALL_PROXY="+dead,
		"http_proxy="+dead, "https_proxy="+dead, "all_proxy="+dead,
		"NO_PROXY=127.0.0.1,localhost", "no_proxy=127.0.0.1,localhost",
		"FAHIS_HOME="+home)
}

// TestNoLLMEnvDropsKeys checks the environment filter without a device.
func TestNoLLMEnvDropsKeys(t *testing.T) {
	env := nollmEnv([]string{
		"PATH=/bin", "OPENAI_BASE_URL=https://x", "OPENAI_API_KEY=k", "ANTHROPIC_AUTH_TOKEN=t",
		"GEMINI_API_KEY=k", "HTTP_PROXY=http://real:3128", "https_proxy=http://real:3128", "HOME=/h",
	}, "/fahis-home")
	joined := "\n" + strings.Join(env, "\n") + "\n"
	for _, gone := range []string{"OPENAI", "ANTHROPIC", "GEMINI", "real:3128"} {
		if strings.Contains(joined, gone) {
			t.Fatalf("environment still holds %q:\n%s", gone, joined)
		}
	}
	for _, want := range []string{"\nPATH=/bin\n", "\nHOME=/h\n", "\nHTTP_PROXY=http://127.0.0.1:9\n", "\nNO_PROXY=127.0.0.1,localhost\n", "\nFAHIS_HOME=/fahis-home\n"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("environment lacks %q:\n%s", strings.TrimSpace(want), joined)
		}
	}
}

// TestReplayWithoutLLM replays the Flutter demo flow with `fahis run` in a process that has no API key and whose
// proxies point at a closed port: replay is deterministic and needs no LLM endpoint (SPEC 20.4, 22 Phase 6).
func TestReplayWithoutLLM(t *testing.T) {
	e := newRecoveryEnv(t)

	if conn, err := net.DialTimeout("tcp", "127.0.0.1:"+nollmDeadPort, time.Second); err == nil {
		_ = conn.Close()
		t.Fatalf("127.0.0.1:%s accepts connections; the no-LLM check needs a closed port", nollmDeadPort)
	}

	flow := filepath.Join(repoRoot(t), "tests", "bench", "flows", "flutter.fahis.yaml")
	if _, err := os.Stat(flow); err != nil {
		t.Fatalf("flow: %v", err)
	}
	out := t.TempDir()
	cmd := exec.CommandContext(e.ctx, e.bin, "run", flow, "--config", e.cfgPath, "--target", "demo", "--report", "json", "--output", out)
	cmd.Env = nollmEnv(os.Environ(), e.home)
	combined, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("fahis run without an LLM endpoint: %v\n%s", err, combined)
	}

	files, _ := filepath.Glob(filepath.Join(out, "*", "run.json"))
	if len(files) != 1 {
		t.Fatalf("expected one run.json under %s, found %v\n%s", out, files, combined)
	}
	raw, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	var run struct {
		Tests []struct {
			Result string `json:"result"`
		} `json:"tests"`
	}
	if err := json.Unmarshal(raw, &run); err != nil {
		t.Fatalf("run.json: %v", err)
	}
	if len(run.Tests) != 1 || run.Tests[0].Result != "passed" {
		t.Fatalf("run.json tests = %+v, want one passed test\n%s", run.Tests, combined)
	}
}
