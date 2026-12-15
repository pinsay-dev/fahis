package qatestingbot

import (
	"regexp"
	"strings"
	"testing"
)

// iosSection returns the evidence file's "## iOS run …" section (up to the next level-2 heading), or "".
func iosSection(ev string) string {
	i := regexp.MustCompile(`(?m)^## iOS run\b`).FindStringIndex(ev)
	if i == nil {
		return ""
	}
	rest := ev[i[0]:]
	if j := regexp.MustCompile(`(?m)^## `).FindAllStringIndex(rest, 2); len(j) == 2 {
		return rest[:j[1][0]]
	}
	return rest
}

// matrixPlatform returns the first cell (the platform) of a support-matrix row.
func matrixPlatform(row string) string {
	return strings.TrimSpace(strings.SplitN(strings.TrimPrefix(row, "|"), "|", 2)[0])
}

func isIPhoneRow(platform string) bool {
	return strings.Contains(platform, "iOS") && (strings.Contains(platform, "physical") || strings.Contains(platform, "فعلي"))
}

// matrixLevel returns the third cell (the level) of a support-matrix row.
func matrixLevel(row string) string {
	cells := strings.Split(strings.Trim(row, "|"), "|")
	if len(cells) < 3 {
		return ""
	}
	return strings.TrimSpace(cells[2])
}

// unqualified reports whether a row's level (not its notes, which may say other models are untested) is unqualified.
func unqualified(row string) bool {
	lv := matrixLevel(row)
	return lv == "" || strings.Contains(lv, "unqualified") || strings.Contains(lv, "غير مُختبَر")
}

// TestQATestingBotIOS — SPEC AC21, AC22 (Phase B, iOS real devices on TestingBot; spec changed 2026-12-15: qualified
// on an iPhone 16 / iOS 26.5). The matrix may qualify the TestingBot iPhone row only with an iOS run recorded in the
// evidence file, and local USB iPhones stay unqualified on hardware either way.
func TestQATestingBotIOS(t *testing.T) {
	type rows struct{ tb, usb string }
	matrix := map[string]rows{}
	qualified := false
	for _, rel := range []string{"docs/en/support-matrix.md", "docs/ar/support-matrix.md"} {
		var r rows
		for _, row := range tableRows(readRepo(t, rel)) {
			p := matrixPlatform(row)
			if !isIPhoneRow(p) {
				continue
			}
			if strings.Contains(p, "TestingBot") {
				r.tb = row
			} else {
				r.usb = row
			}
		}
		matrix[rel] = r
		if r.tb != "" && !unqualified(r.tb) {
			qualified = true
		}
	}

	t.Run("testingbot AC22 — local USB iPhones stay unqualified on hardware in both languages", func(t *testing.T) {
		for rel, r := range matrix {
			if r.usb == "" {
				t.Errorf("%s: no physical iPhone row outside TestingBot (local USB)", rel)
				continue
			}
			if !unqualified(r.usb) {
				t.Errorf("%s: the local physical iPhone row must stay unqualified on hardware: %q", rel, r.usb)
			}
			if qualified && rel == "docs/en/support-matrix.md" && !strings.Contains(matrixPlatform(r.usb), "local USB") {
				t.Errorf("%s: with a qualified TestingBot iPhone row the other row is named \"iOS (physical iPhone, local USB)\": %q", rel, r.usb)
			}
		}
	})

	if !qualified {
		t.Log("no support-matrix row qualifies iPhones on TestingBot: AC21/AC22 qualification checks skipped (AC19 covers claims)")
		return
	}

	t.Run("testingbot AC22 — the TestingBot iPhone row is qualified on TestingBot real devices in both languages and links the evidence", func(t *testing.T) {
		for rel, r := range matrix {
			if r.tb == "" {
				t.Errorf("%s: the other language qualifies iPhones on TestingBot; this one has no TestingBot iPhone row", rel)
				continue
			}
			if unqualified(r.tb) {
				t.Errorf("%s: the TestingBot iPhone row is unqualified while the other language qualifies it: %q", rel, r.tb)
			}
			if !strings.Contains(r.tb, "testingbot-real-devices.md") {
				t.Errorf("%s: the TestingBot iPhone row does not link %s: %q", rel, evidence, r.tb)
			}
			if rel == "docs/en/support-matrix.md" {
				if matrixPlatform(r.tb) != "iOS (physical iPhone, TestingBot cloud)" {
					t.Errorf("%s: the row's platform is %q, want %q", rel, matrixPlatform(r.tb), "iOS (physical iPhone, TestingBot cloud)")
				}
				if matrixLevel(r.tb) != levelTB {
					t.Errorf("%s: the TestingBot iPhone row's level is not %q: %q", rel, levelTB, r.tb)
				}
			}
		}
	})

	t.Run("testingbot AC21 — the evidence records the iOS run: iPhone model, iOS version, session, commit, command and the checked behaviours", func(t *testing.T) {
		if !exists(evidence) {
			t.Fatalf("the matrix qualifies iPhones on TestingBot but %s does not exist", evidence)
		}
		ios := iosSection(readRepo(t, evidence))
		if ios == "" {
			t.Fatalf("the matrix qualifies iPhones on TestingBot but %s has no \"## iOS run …\" section", evidence)
		}
		checks := []struct{ what, re string }{
			{"a run date", `20\d\d-\d\d-\d\d`},
			{"the Fahis commit", `\bon [0-9a-f]{7,40}\b`},
			{"the physical iPhone model", `iPhone \d+|iPhone (Air|SE|Pro)`},
			{"the iOS version", `iOS \d+(\.\d+)?`},
			{"a TestingBot session id", "(?i)session `[0-9a-f-]{12,}`"},
			{"the exact command", "fahis run"},
			{"the iOS demo app", `examples/demo-native-ios`},
			{"how the .ipa was signed (TestingBot re-signing or a signed build)", `(?i)re-?sign|resigningEnabled|signed`},
			{"Fahis's result line", `(?i)\d+ passed, 0 failed`},
			{"Arabic text input", `(?i)arabic`},
			{"a swipe", `(?i)swipe`},
			{"a wait (delayed element) or assertion", `(?i)delayed|wait|assert`},
			{"a seeded negative / false-pass check", `(?i)negative|false.pass|designed failure|seeded`},
			{"the redaction check (secret sweep)", `(?i)redact|secret sweep`},
			{"the verdict sync", `(?i)TestingBot verdict|test\[success\]`},
			{"TestingBot minutes used", `(?i)minute`},
		}
		for _, c := range checks {
			if !regexp.MustCompile(c.re).MatchString(ios) {
				t.Errorf("%s § iOS run does not record %s", evidence, c.what)
			}
		}
		if regexp.MustCompile(`(?i)\b[1-9]\d* failed\b`).MatchString(firstResultLine(ios)) {
			t.Errorf("%s § iOS run: the recorded result has failures: %q", evidence, firstResultLine(ios))
		}
		if regexp.MustCompile(`(?i)(TESTINGBOT_(KEY|SECRET)|TB_(KEY|SECRET))\s*=\s*[^\s$<]\S{5,}`).MatchString(ios) ||
			regexp.MustCompile(`(?i)authorization:\s*basic\s+\S+`).MatchString(ios) {
			t.Errorf("%s § iOS run holds a credential value", evidence)
		}
	})
}

// firstResultLine returns the first "Fahis: …" result line of an evidence section.
func firstResultLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "Fahis:") {
			return l
		}
	}
	return ""
}
