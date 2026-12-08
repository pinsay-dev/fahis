package qatestingbot

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

const levelTB = "qualified on TestingBot real devices"

func readRepo(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot(), filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	return string(b)
}

func exists(rel string) bool {
	_, err := os.Stat(filepath.Join(repoRoot(), filepath.FromSlash(rel)))
	return err == nil
}

// tableRows returns the markdown table rows of s (lines starting with "|"), header and rule excluded.
func tableRows(s string) []string {
	var rows []string
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "|") && !strings.HasPrefix(l, "|---") && !strings.Contains(l, "| Platform |") && !strings.Contains(l, "| المنصة |") {
			rows = append(rows, l)
		}
	}
	return rows
}

const evidence = "qualification/testingbot-real-devices.md"

// TestQATestingBotQualification — SPEC AC17, AC18, AC19, AC25 (evidence side): the honesty rule.
func TestQATestingBotQualification(t *testing.T) {
	t.Run("testingbot AC19 — no TestingBot qualification claim without real-device evidence", func(t *testing.T) {
		claims := false
		for _, rel := range []string{"docs/en/support-matrix.md", "docs/ar/support-matrix.md", "qualification/README.md"} {
			for _, row := range tableRows(readRepo(t, rel)) {
				if strings.Contains(row, "TestingBot") && !strings.Contains(row, "unqualified") && !strings.Contains(row, "غير مُختبَر") {
					claims = true
				}
			}
		}
		if !claims {
			return
		}
		if !exists(evidence) {
			t.Fatalf("a support-matrix row claims TestingBot qualification but %s does not exist", evidence)
		}
		ev := readRepo(t, evidence)
		if !regexp.MustCompile(`(?i)session`).MatchString(ev) || !regexp.MustCompile(`(?i)pass`).MatchString(ev) {
			t.Errorf("%s has no session ids or pass lines behind the claim", evidence)
		}
	})

	t.Run("testingbot AC17 — real-device evidence file with device, commit, sessions, commands, results and scenario list", func(t *testing.T) {
		if !exists(evidence) {
			t.Fatalf("%s does not exist yet (T10, the lead's live qualification)", evidence)
		}
		ev := readRepo(t, evidence)
		checks := []struct{ what, re string }{
			{"a run date", `20\d\d-\d\d-\d\d`},
			{"the Fahis commit", `\b[0-9a-f]{7,40}\b`},
			{"the physical device model number", `(SM-[A-Z0-9]+|GKWS6|G[A-Z0-9]{4}|Pixel|Galaxy)`},
			{"the Android version", `Android \d+`},
			{"TestingBot session ids", `(?i)session`},
			{"the exact commands", "fahis run"},
			{"the demo contract suite", `(?i)demo-native-android|dev\.pinsay\.fahis\.demo`},
			{"Arabic matching", `(?i)arabic|\bar\b`},
			{"the seeded negative / false-pass checks", `(?i)negative|false.pass`},
			{"the redaction check (secret sweep)", `(?i)redact|secret sweep`},
			{"the masked failure screenshot", `(?i)mask`},
			{"the verdict sync", `(?i)verdict|test\[success\]`},
			{"AntennaPod scenarios", `AntennaPod`},
			{"excluded scenarios with a reason (or none)", `(?i)exclud`},
			{"TestingBot minutes used (AC25)", `(?i)minute`},
		}
		for _, c := range checks {
			if !regexp.MustCompile(c.re).MatchString(ev) {
				t.Errorf("%s does not record %s", evidence, c.what)
			}
		}
		// AC25: no credential in the evidence.
		if regexp.MustCompile(`(?i)(TESTINGBOT_(KEY|SECRET)|TB_(KEY|SECRET))\s*=\s*[^\s$<]\S{5,}`).MatchString(ev) ||
			regexp.MustCompile(`(?i)authorization:\s*basic\s+\S+`).MatchString(ev) {
			t.Errorf("%s holds a credential value", evidence)
		}
	})

	t.Run("testingbot AC18 — the matrix defines the level, qualifies the TestingBot Android row only, keeps local USB unqualified", func(t *testing.T) {
		en := readRepo(t, "docs/en/support-matrix.md")
		if !strings.Contains(en, levelTB) {
			t.Fatalf("docs/en/support-matrix.md does not define %q", levelTB)
		}
		if !strings.Contains(en, "does not qualify local USB hardware") {
			t.Errorf("the level's definition must say it does not qualify local USB hardware")
		}
		for _, rel := range []string{"docs/en/support-matrix.md", "docs/ar/support-matrix.md"} {
			var tbRow, usbRow string
			for _, row := range tableRows(readRepo(t, rel)) {
				// Decide by the first cell (the platform): other cells may mention TestingBot (the local USB row says
				// "TestingBot evidence does not cover local USB phones").
				platform := strings.TrimSpace(strings.SplitN(strings.TrimPrefix(row, "|"), "|", 2)[0])
				if strings.Contains(platform, "Android") && !strings.Contains(platform, "TV") && strings.Contains(platform, "TestingBot") {
					tbRow = row
				}
				if strings.Contains(platform, "Android") && !strings.Contains(platform, "TV") && (strings.Contains(platform, "physical") || strings.Contains(platform, "فعلي")) && !strings.Contains(platform, "TestingBot") {
					usbRow = row
				}
			}
			if tbRow == "" || !strings.Contains(tbRow, "testingbot-real-devices.md") {
				t.Errorf("%s: no Android TestingBot row linking %s: %q", rel, evidence, tbRow)
			}
			if rel == "docs/en/support-matrix.md" && !strings.Contains(tbRow, levelTB) {
				t.Errorf("%s: the TestingBot row is not %q: %q", rel, levelTB, tbRow)
			}
			if usbRow == "" || !(strings.Contains(usbRow, "unqualified on hardware") || strings.Contains(usbRow, "غير مُختبَر على العتاد الفعلي")) {
				t.Errorf("%s: local physical Android must stay unqualified on hardware: %q", rel, usbRow)
			}
		}
		if !strings.Contains(readRepo(t, "qualification/README.md"), "testingbot-real-devices.md") {
			t.Error("qualification/README.md does not list the TestingBot evidence")
		}
	})
}

// TestQATestingBotDocs — SPEC AC23, AC24: bilingual guide, CLI docs topic, schema and the docs that record it.
func TestQATestingBotDocs(t *testing.T) {
	t.Run("testingbot AC23 — EN and AR guides cover the whole integration and are linked from the index", func(t *testing.T) {
		topics := []struct{ what, re string }{
			{"credentials env", `TESTINGBOT_KEY`},
			{"aliases", `TB_KEY`},
			{"free trial", `testingbot\.com/users/sign_up`},
			{"Open Source plan", `testingbot\.com/open-source`},
			{"a config example", `"testingbot"\s*:`},
			{"device selection", `deviceId`},
			{"app upload", `tb://`},
			{"privacy defaults", `screenrecorder`},
			{"opt-ins", `cloudVideo`},
			{"doctor", `fahis doctor`},
			{"devices", `fahis devices --testingbot`},
			{"MCP", `fahis mcp`},
			{"GitHub Actions example", `(?i)github actions|runs-on:`},
			{"iOS status", `iOS`},
		}
		for _, lang := range []string{"en", "ar"} {
			rel := "docs/" + lang + "/testingbot.md"
			if !exists(rel) {
				t.Errorf("%s does not exist", rel)
				continue
			}
			doc := readRepo(t, rel)
			for _, tp := range topics {
				if !regexp.MustCompile(tp.re).MatchString(doc) {
					t.Errorf("%s does not cover %s", rel, tp.what)
				}
			}
			if lang == "ar" && len(arabicLetter.FindAllString(doc, -1)) < 500 {
				t.Errorf("%s is not written in Arabic", rel)
			}
			if !strings.Contains(readRepo(t, "docs/"+lang+"/index.md"), "testingbot.md") {
				t.Errorf("docs/%s/index.md does not link testingbot.md", lang)
			}
		}
		// The troubleshooting part: the guide names each failure the user can meet.
		en := readRepo(t, "docs/en/testingbot.md")
		for _, f := range []string{"(?i)troubleshoot", "(?i)busy|concurrency", "(?i)minutes", "(?i)no .*device.* matches|no matching device"} {
			if !regexp.MustCompile(f).MatchString(en) {
				t.Errorf("docs/en/testingbot.md troubleshooting lacks %s", f)
			}
		}
	})

	t.Run("testingbot AC23 — fahis docs testingbot prints the guide in English and Arabic", func(t *testing.T) {
		dir := t.TempDir()
		en := fahisEnv(t, dir, baseEnv(t, t.TempDir(), false), time.Minute, "docs", "testingbot")
		ar := fahisEnv(t, dir, append(baseEnv(t, t.TempDir(), false), "FAHIS_LANG=ar"), time.Minute, "docs", "testingbot")
		if en.Code != 0 || !strings.Contains(en.Out, "TESTINGBOT_KEY") {
			t.Errorf("en: exit %d\n%.400s", en.Code, en.Out)
		}
		if ar.Code != 0 || !strings.Contains(ar.Out, "TESTINGBOT_KEY") || !arabicLetter.MatchString(ar.Out) {
			t.Errorf("ar: exit %d\n%.400s", ar.Code, ar.Out)
		}
	})

	t.Run("testingbot AC24 — the schema validates the testingbot object strictly", func(t *testing.T) {
		var schema map[string]any
		if err := json.Unmarshal([]byte(readRepo(t, "schemas/config.v1.schema.json")), &schema); err != nil {
			t.Fatal(err)
		}
		defs, _ := schema["$defs"].(map[string]any)
		target, _ := defs["target"].(map[string]any)
		props, _ := target["properties"].(map[string]any)
		ref := asJSON(props["testingbot"])
		if ref == "null" {
			t.Fatal("$defs.target.properties has no testingbot")
		}
		var def map[string]any
		for name, d := range defs {
			if strings.Contains(ref, "/"+name+`"`) {
				def, _ = d.(map[string]any)
			}
		}
		if def == nil {
			def, _ = props["testingbot"].(map[string]any)
		}
		if def["additionalProperties"] != false {
			t.Errorf("the testingbot schema allows unknown members: %s", asJSON(def))
		}
		tbProps, _ := def["properties"].(map[string]any)
		for _, f := range []string{"appFile", "appUrl", "device", "version", "deviceId", "phoneOnly", "tabletOnly", "appiumVersion", "locale", "tunnelIdentifier", "build", "name", "sessionPerTest", "cloudVideo", "cloudScreenshots", "cloudLogs", "hubUrl", "apiUrl"} {
			if _, ok := tbProps[f]; !ok {
				t.Errorf("schema testingbot has no %s", f)
			}
		}
		for _, f := range []string{"key", "secret", "apiKey", "apiSecret"} {
			if _, ok := tbProps[f]; ok {
				t.Errorf("schema testingbot accepts a credential member %s", f)
			}
		}
	})

	t.Run("testingbot AC24 — configuration, CLI, privacy, README and CHANGELOG record the addition in both languages", func(t *testing.T) {
		for _, rel := range []string{
			"docs/en/configuration.md", "docs/ar/configuration.md", "docs/en/cli.md", "docs/ar/cli.md",
			"docs/en/privacy.md", "docs/ar/privacy.md", "README.md", "README.en.md", "CHANGELOG.md", "CHANGELOG.en.md",
		} {
			if !strings.Contains(readRepo(t, rel), "TestingBot") && !strings.Contains(readRepo(t, rel), "testingbot") {
				t.Errorf("%s does not mention TestingBot", rel)
			}
		}
		if !strings.Contains(readRepo(t, "docs/en/cli.md"), "--testingbot") || !strings.Contains(readRepo(t, "docs/ar/cli.md"), "--testingbot") {
			t.Error("cli.md (en/ar) does not document --testingbot")
		}
		for _, rel := range []string{"docs/en/privacy.md", "docs/ar/privacy.md"} {
			if !strings.Contains(readRepo(t, rel), "cloudVideo") {
				t.Errorf("%s does not document the cloud recording opt-ins", rel)
			}
		}
	})
}
