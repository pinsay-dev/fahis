// Package security holds qa's black-box acceptance tests for SPEC §22 Phase 1 that need no device.
//
// Each test is titled after the criterion it proves: "fahis AC<n> — <criterion>" (see the work folder's
// QA-PLAN.md). Run: go test ./tests/security -v
package security_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	fahis "github.com/pinsay-dev/fahis"
	"github.com/pinsay-dev/fahis/internal/buildinfo"
)

var (
	hex64      = regexp.MustCompile(`^[0-9a-f]{64}$`)
	floatingRe = regexp.MustCompile(`(?i)^(latest|stable|main|master|head|\*|x)$|[\^~*<>]|\.x$|\s`)
	policies   = map[string]bool{"redistributable": true, "download_by_user": true, "host_installed_only": true}
)

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// TestQAPhase1AC8 proves "No unresolved shipped dependency pins" (SPEC §22 Phase 1, §5.1).
func TestQAPhase1AC8(t *testing.T) {
	t.Run("fahis AC8 — embedded drivers.lock.json equals the committed file and validates", func(t *testing.T) {
		disk, err := os.ReadFile(filepath.Join(repoRoot(t), "drivers.lock.json"))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(disk, fahis.DriversLock) {
			t.Fatal("the binary embeds a drivers.lock.json that differs from the committed file")
		}
		lock, err := buildinfo.LoadLock(fahis.DriversLock)
		if err != nil {
			t.Fatalf("LoadLock: %v", err)
		}
		if err := lock.Validate(); err != nil {
			t.Fatalf("Validate: %v", err)
		}
	})

	t.Run("fahis AC8 — every shipped lock entry is exact: version, https URL, sha256, size, licence, policy", func(t *testing.T) {
		// Read as plain JSON, independent of buildinfo's structs, so a field the struct silently drops still counts.
		var doc struct {
			SchemaVersion  int              `json:"schemaVersion"`
			UnicodeVersion string           `json:"unicodeVersion"`
			Components     []map[string]any `json:"components"`
		}
		if err := json.Unmarshal(fahis.DriversLock, &doc); err != nil {
			t.Fatal(err)
		}
		if doc.SchemaVersion != 1 {
			t.Errorf("schemaVersion = %d, want 1", doc.SchemaVersion)
		}
		if !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(doc.UnicodeVersion) {
			t.Errorf("unicodeVersion %q is not an exact X.Y.Z", doc.UnicodeVersion)
		}
		if len(doc.Components) == 0 {
			t.Fatal("drivers.lock.json lists no components; Phase 1 ships UIA2")
		}
		names := map[string]bool{}
		for i, c := range doc.Components {
			str := func(k string) string { s, _ := c[k].(string); return s }
			name := str("name")
			if name == "" {
				t.Errorf("component %d has no name", i)
				continue
			}
			if names[name] {
				t.Errorf("%s: listed twice", name)
			}
			names[name] = true
			version := str("version")
			if version == "" || floatingRe.MatchString(version) {
				t.Errorf("%s: version %q is empty or floating", name, version)
			}
			policy := str("policy")
			if !policies[policy] {
				t.Errorf("%s: policy %q is not one of redistributable, download_by_user, host_installed_only", name, policy)
			}
			if str("license") == "" {
				t.Errorf("%s: no licence", name)
			}
			if policy == "host_installed_only" {
				continue // probed on the host, not acquired: no URL or digest to pin
			}
			url := str("url")
			if !strings.HasPrefix(url, "https://") {
				t.Errorf("%s: url %q is not https", name, url)
			}
			if !strings.Contains(url, version) {
				t.Errorf("%s: url %q does not name the pinned version %q (floating download)", name, url, version)
			}
			for _, bad := range []string{"/latest", "/main/", "/master/", "/HEAD/"} {
				if strings.Contains(url, bad) {
					t.Errorf("%s: url %q points at a moving target (%s)", name, url, bad)
				}
			}
			if !hex64.MatchString(str("sha256")) {
				t.Errorf("%s: sha256 %q is not 64 lowercase hex", name, str("sha256"))
			}
			if size, _ := c["size"].(float64); size <= 0 {
				t.Errorf("%s: size %v is not a positive byte count", name, c["size"])
			}
			if strings.HasSuffix(str("artifact"), ".apk") && !hex64.MatchString(str("signingCertSha256")) {
				t.Errorf("%s: APK without a signingCertSha256 digest", name)
			}
		}
		for _, want := range []string{"appium-uiautomator2-server", "appium-uiautomator2-server-test"} {
			if !names[want] {
				t.Errorf("shipped Phase 1 component %q missing from drivers.lock.json", want)
			}
		}
	})

	t.Run("fahis AC8 — go.mod has no replace and every required module version is in go.sum", func(t *testing.T) {
		root := repoRoot(t)
		mod, err := os.ReadFile(filepath.Join(root, "go.mod"))
		if err != nil {
			t.Fatal(err)
		}
		sum, err := os.ReadFile(filepath.Join(root, "go.sum"))
		if err != nil {
			t.Fatal(err)
		}
		inBlock := false
		var reqs [][2]string
		sc := bufio.NewScanner(bytes.NewReader(mod))
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if i := strings.Index(line, "//"); i >= 0 {
				line = strings.TrimSpace(line[:i])
			}
			switch {
			case line == "":
			case strings.HasPrefix(line, "replace"), strings.HasPrefix(line, "exclude"):
				t.Errorf("go.mod contains %q: shipped modules must come from their pinned versions", line)
			case line == "require (":
				inBlock = true
			case inBlock && line == ")":
				inBlock = false
			case inBlock || strings.HasPrefix(line, "require "):
				f := strings.Fields(strings.TrimPrefix(line, "require "))
				if len(f) >= 2 {
					reqs = append(reqs, [2]string{f[0], f[1]})
				}
			}
		}
		if len(reqs) == 0 {
			t.Fatal("go.mod requires no module; parse error?")
		}
		for _, r := range reqs {
			if !strings.Contains(string(sum), r[0]+" "+r[1]+"/go.mod h1:") {
				t.Errorf("%s %s has no go.sum hash", r[0], r[1])
			}
		}
	})

	t.Run("fahis AC8 — the Go toolchain is pinned to an exact release", func(t *testing.T) {
		// SPEC §5.1: "Go toolchain ... pinned during Phase 1 bootstrap". `go 1.27` alone is a language version, not
		// a release; an exact pin is `go 1.27.N` or a `toolchain go1.27.N` line.
		mod, err := os.ReadFile(filepath.Join(repoRoot(t), "go.mod"))
		if err != nil {
			t.Fatal(err)
		}
		exact := regexp.MustCompile(`(?m)^(go \d+\.\d+\.\d+|toolchain go\d+\.\d+\.\d+)\s*$`)
		if !exact.Match(mod) {
			t.Fatal("go.mod pins no exact Go release (want `go 1.27.N` or `toolchain go1.27.N`)")
		}
	})
}
