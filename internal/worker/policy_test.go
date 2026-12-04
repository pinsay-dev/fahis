package worker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func validPolicy() Policy {
	return Policy{
		SchemaVersion:    1,
		Clients:          []PolicyClient{{CommonName: "ci-linux"}},
		Devices:          []PolicyDevice{{ID: "emulator-5580", Platform: "android"}},
		AllowedApps:      []string{"dev.pinsay.fahis.demo"},
		AllowedSecretEnv: []string{"FAHIS_DEMO_PASSWORD"},
		Operations:       []string{"get_screen", "execute_batch"},
	}
}

const goodPolicyJSON = `{
  "schemaVersion": 1,
  "clients": [{"commonName": "ci-linux"}, {"commonName": "ci-windows", "sha256": "` + "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" + `"}],
  "devices": [{"id": "emulator-5580", "platform": "android"}, {"id": "SIM-UUID", "platform": "ios"}],
  "allowedApps": ["dev.pinsay.fahis.demo"],
  "allowedSecretEnv": ["FAHIS_DEMO_PASSWORD"],
  "operations": ["get_screen", "execute_batch", "wait_for"],
  "sensitiveIds": ["password"]
}`

func TestParsePolicyDefaults(t *testing.T) {
	p, err := ParsePolicy([]byte(goodPolicyJSON))
	if err != nil {
		t.Fatal(err)
	}
	if p.MaxSessions != 1 || p.MaxArtifactBytes != DefaultMaxArtifactBytes || p.MaxDeadlineMs != DefaultMaxDeadlineMs || p.Screenshots != "off" {
		t.Fatalf("defaults not filled: %+v", p)
	}
	if !p.AllowsDevice("SIM-UUID", "ios") || p.AllowsDevice("SIM-UUID", "android") || p.AllowsDevice("emulator-5554", "android") {
		t.Fatal("AllowsDevice wrong")
	}
	if !p.AllowsApp("dev.pinsay.fahis.demo") || p.AllowsApp("com.other") || p.AllowsApp("") {
		t.Fatal("AllowsApp wrong")
	}
	if !p.AllowsOperation("wait_for") || p.AllowsOperation("assert_state") || p.AllowsOperation("save_test") {
		t.Fatal("AllowsOperation wrong")
	}
	if !p.AllowsSecretEnv("FAHIS_DEMO_PASSWORD") || p.AllowsSecretEnv("HOME") || p.AllowsSecretEnv("") {
		t.Fatal("AllowsSecretEnv wrong")
	}
}

func TestPolicyRejects(t *testing.T) {
	cases := map[string]func(*Policy){
		"schemaVersion":            func(p *Policy) { p.SchemaVersion = 2 },
		"no clients":               func(p *Policy) { p.Clients = nil },
		"empty commonName":         func(p *Policy) { p.Clients[0].CommonName = "" },
		"long commonName":          func(p *Policy) { p.Clients[0].CommonName = strings.Repeat("a", 65) },
		"duplicate client":         func(p *Policy) { p.Clients = append(p.Clients, p.Clients[0]) },
		"bad pin":                  func(p *Policy) { p.Clients[0].SHA256 = "ABC" },
		"no devices":               func(p *Policy) { p.Devices = nil },
		"empty device id":          func(p *Policy) { p.Devices[0].ID = "" },
		"bad platform":             func(p *Policy) { p.Devices[0].Platform = "tizen" },
		"duplicate device":         func(p *Policy) { p.Devices = append(p.Devices, p.Devices[0]) },
		"no apps":                  func(p *Policy) { p.AllowedApps = nil },
		"empty app":                func(p *Policy) { p.AllowedApps = []string{""} },
		"bad secret name":          func(p *Policy) { p.AllowedSecretEnv = []string{"A-B"} },
		"no operations":            func(p *Policy) { p.Operations = nil },
		"start_session operation":  func(p *Policy) { p.Operations = []string{"start_session"} },
		"save_test operation":      func(p *Policy) { p.Operations = []string{"save_test"} },
		"maxSessions too high":     func(p *Policy) { p.MaxSessions = 5 },
		"maxSessions negative":     func(p *Policy) { p.MaxSessions = -1 },
		"maxArtifactBytes too big": func(p *Policy) { p.MaxArtifactBytes = 3 << 30 },
		"maxDeadlineMs too low":    func(p *Policy) { p.MaxDeadlineMs = 10 },
		"maxDeadlineMs too high":   func(p *Policy) { p.MaxDeadlineMs = 3600001 },
		"screenshots value":        func(p *Policy) { p.Screenshots = "on" },
		"video":                    func(p *Policy) { p.Video = true },
		"empty sensitive id":       func(p *Policy) { p.SensitiveIDs = []string{""} },
		"empty sensitive label":    func(p *Policy) { p.SensitiveLabels = []string{""} },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			p := validPolicy()
			mutate(&p)
			if err := p.Validate(); errcode.CodeOf(err) != errcode.InvalidInput {
				t.Fatalf("Validate = %v, want INVALID_INPUT", err)
			}
		})
	}
	p := validPolicy()
	if err := p.Validate(); err != nil {
		t.Fatalf("valid policy rejected: %v", err)
	}
}

func TestParsePolicyStrict(t *testing.T) {
	for name, doc := range map[string]string{
		"unknown member":   strings.Replace(goodPolicyJSON, `"schemaVersion": 1,`, `"schemaVersion": 1, "mode": "open",`, 1),
		"duplicate member": strings.Replace(goodPolicyJSON, `"schemaVersion": 1,`, `"schemaVersion": 1, "schemaVersion": 1,`, 1),
		"case confusable":  strings.Replace(goodPolicyJSON, `"allowedApps"`, `"AllowedApps"`, 1),
		"not json":         `{`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ParsePolicy([]byte(doc)); errcode.CodeOf(err) != errcode.InvalidInput {
				t.Fatalf("ParsePolicy = %v, want INVALID_INPUT", err)
			}
		})
	}
}

func TestLoadPolicyBounded(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "policy.json")
	if err := os.WriteFile(good, []byte(goodPolicyJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPolicy(good); err != nil {
		t.Fatal(err)
	}
	big := filepath.Join(dir, "big.json")
	if err := os.WriteFile(big, []byte(strings.Repeat(" ", maxPolicyBytes+1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPolicy(big); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("oversized policy: %v", err)
	}
	if _, err := LoadPolicy(filepath.Join(dir, "missing.json")); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("missing policy: %v", err)
	}
}

func TestParsePolicyExplicitZero(t *testing.T) {
	for _, member := range []string{"maxSessions", "maxArtifactBytes", "maxDeadlineMs"} {
		doc := strings.Replace(goodPolicyJSON, `"schemaVersion": 1,`, `"schemaVersion": 1, "`+member+`": 0,`, 1)
		if _, err := ParsePolicy([]byte(doc)); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Fatalf("%s: 0: ParsePolicy = %v, want INVALID_INPUT", member, err)
		}
	}
	p, err := ParsePolicy([]byte(goodPolicyJSON))
	if err != nil || p.MaxSessions != 1 {
		t.Fatalf("omitted maxSessions: %+v %v", p, err)
	}
}
