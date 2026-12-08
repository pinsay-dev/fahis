package qatestingbot

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"
)

var arabicLetter = regexp.MustCompile(`[\x{0621}-\x{064A}]`)

// envWithout returns baseEnv without credentials plus the given extra entries.
func envWith(t *testing.T, extra ...string) []string {
	t.Helper()
	return append(baseEnv(t, t.TempDir(), false), extra...)
}

// jsonOut decodes the first JSON document in out (stdout and stderr are combined; JSON is on stdout).
func jsonOut(t *testing.T, out string, v any) {
	t.Helper()
	i := strings.IndexAny(out, "{[")
	if i < 0 {
		t.Fatalf("no JSON in output:\n%s", out)
	}
	dec := json.NewDecoder(strings.NewReader(out[i:]))
	if err := dec.Decode(v); err != nil {
		t.Fatalf("JSON: %v\n%s", err, out)
	}
}

// TestQATestingBotCredentials — SPEC AC3: credentials from the environment only, aliases, fail fast, redaction.
func TestQATestingBotCredentials(t *testing.T) {
	t.Run("testingbot AC3 — missing credentials fail fast with PREREQUISITE_MISSING (exit 3) naming the variables", func(t *testing.T) {
		c := newFakeCloud(t)
		dir := project(t, tbTarget(c, nil), nil, nil, map[string]string{"tests/a.fahis.yaml": loginTest("a", "منى")})
		for _, tc := range []struct {
			env  []string
			want []string
		}{
			{nil, []string{"TESTINGBOT_KEY", "TESTINGBOT_SECRET"}},
			{[]string{"TESTINGBOT_KEY=" + qaKey}, []string{"TESTINGBOT_SECRET"}},
			{[]string{"TB_SECRET=" + qaSecret}, []string{"TESTINGBOT_KEY"}},
		} {
			r := fahisEnv(t, dir, envWith(t, tc.env...), time.Minute, "run", "tests/a.fahis.yaml", "--target", "tb")
			if r.Code != 3 {
				t.Errorf("env %v: exit %d, want 3\n%s", tc.env, r.Code, r.Out)
			}
			for _, w := range tc.want {
				if !strings.Contains(r.Out, w) {
					t.Errorf("env %v: message does not name %s:\n%s", tc.env, w, r.Out)
				}
			}
			noSecrets(t, "missing-credentials output", r.Out)
		}
		if n := len(c.reqs()); n != 0 {
			t.Errorf("%d requests reached TestingBot without credentials:\n%s", n, c.requestLog())
		}
	})

	t.Run("testingbot AC3 — TB_KEY / TB_SECRET aliases work and TESTINGBOT_* wins", func(t *testing.T) {
		c := newFakeCloud(t)
		dir := project(t, tbTarget(c, nil), nil, nil, nil)
		r := fahisEnv(t, dir, envWith(t, "TB_KEY="+qaKey, "TB_SECRET="+qaSecret), time.Minute, "devices", "--testingbot", "--json")
		if r.Code != 0 {
			t.Errorf("TB_* aliases: exit %d\n%s", r.Code, r.Out)
		}
		c.authAlwaysOK(t)
		// TESTINGBOT_KEY (right) beside a wrong TB_KEY: the right one is used.
		c2 := newFakeCloud(t)
		dir = project(t, tbTarget(c2, nil), nil, nil, nil)
		r = fahisEnv(t, dir, envWith(t, "TESTINGBOT_KEY="+qaKey, "TESTINGBOT_SECRET="+qaSecret, "TB_KEY=wrong-key", "TB_SECRET=wrong-secret"),
			time.Minute, "devices", "--testingbot", "--json")
		if r.Code != 0 {
			t.Errorf("TESTINGBOT_* beside TB_*: exit %d\n%s", r.Code, r.Out)
		}
		c2.authAlwaysOK(t)
	})

	t.Run("testingbot AC3 — credentials never appear in output, logs, journal, run.json or reports, even when TestingBot echoes them", func(t *testing.T) {
		c := newFakeCloud(t)
		// A hub error that quotes both credentials back (worst case of a provider error message).
		c.CreateError = 500
		c.CreateErrorBody = `{"status":13,"value":{"error":"session not created","message":"could not start a session for ` + qaKey + `:` + qaSecret + `"}}`
		dir := project(t, tbTarget(c, nil), nil, nil, map[string]string{"tests/a.fahis.yaml": loginTest("a", "منى")})
		home := t.TempDir()
		r := fahisEnv(t, dir, baseEnv(t, home, true), 2*time.Minute, "run", "tests/a.fahis.yaml", "--target", "tb", "--report", "json,junit,html,md")
		if r.Code == 0 {
			t.Errorf("a failed session create passed:\n%s", r.Out)
		}
		noSecrets(t, "fahis run output (provider error echoing credentials)", r.Out, dir, home)
		// A good run: the same scan over everything it wrote.
		c2 := newFakeCloud(t)
		dir = project(t, tbTarget(c2, nil), nil, nil, map[string]string{"tests/a.fahis.yaml": loginTest("a", "منى")})
		home = t.TempDir()
		r = fahisEnv(t, dir, baseEnv(t, home, true), 2*time.Minute, "--json", "run", "tests/a.fahis.yaml", "--target", "tb", "--report", "json,junit,html,md")
		if r.Code != 0 {
			t.Errorf("good run: exit %d\n%s\nrequests:\n%s", r.Code, r.Out, c2.requestLog())
		}
		noSecrets(t, "fahis run output (good run)", r.Out, dir, home)
	})
}

// TestQATestingBotDevices — SPEC AC6: `fahis devices --testingbot`.
func TestQATestingBotDevices(t *testing.T) {
	t.Run("testingbot AC6 — devices --testingbot --json lists the catalog without starting a session", func(t *testing.T) {
		c := newFakeCloud(t)
		dir := project(t, tbTarget(c, nil), nil, nil, nil)
		r := fahis(t, dir, "devices", "--testingbot", "--platform", "android", "--json")
		if r.Code != 0 {
			t.Fatalf("exit %d\n%s", r.Code, r.Out)
		}
		var got struct {
			Provider string `json:"provider"`
			Devices  []struct {
				ID          int    `json:"id"`
				Name        string `json:"name"`
				ModelNumber string `json:"modelNumber"`
				Platform    string `json:"platform"`
				Version     string `json:"version"`
				Resolution  string `json:"resolution"`
				Available   *bool  `json:"available"`
			} `json:"devices"`
		}
		jsonOut(t, r.Out, &got)
		if got.Provider != "testingbot" || len(got.Devices) != 2 {
			t.Fatalf("want provider testingbot and the 2 Android devices, got %+v", got)
		}
		d := got.Devices[0]
		if d.ID != 23 || d.Name != "Galaxy S23" || d.ModelNumber != "SM-S911B" || d.Version != "13.0" || d.Resolution != "1080x2340" || d.Available == nil || !*d.Available {
			t.Errorf("first device %+v", d)
		}
		if got.Devices[1].Available == nil || *got.Devices[1].Available {
			t.Errorf("Pixel 8 is busy in the catalog, shown %+v", got.Devices[1])
		}
		if c.sessionCreates() != 0 || c.count("GET", "/v1/devices") == 0 {
			t.Errorf("want GET /v1/devices and no session; requests:\n%s", c.requestLog())
		}
		c.authAlwaysOK(t)
		noSecrets(t, "devices --json", r.Out)
	})

	t.Run("testingbot AC6 — --available asks for available devices only", func(t *testing.T) {
		c := newFakeCloud(t)
		dir := project(t, tbTarget(c, nil), nil, nil, nil)
		r := fahis(t, dir, "devices", "--testingbot", "--available", "--json")
		if r.Code != 0 || strings.Contains(r.Out, "Pixel 8") || !strings.Contains(r.Out, "Galaxy S23") {
			t.Errorf("exit %d\n%s", r.Code, r.Out)
		}
		if c.count("GET", "/v1/devices/available") != 1 {
			t.Errorf("GET /v1/devices/available not used:\n%s", c.requestLog())
		}
	})

	t.Run("testingbot AC6 — human output in English and Arabic", func(t *testing.T) {
		c := newFakeCloud(t)
		dir := project(t, tbTarget(c, nil), nil, nil, nil)
		en := fahis(t, dir, "devices", "--testingbot")
		ar := fahisEnv(t, dir, append(baseEnv(t, t.TempDir(), true), "FAHIS_LANG=ar"), time.Minute, "devices", "--testingbot")
		for name, r := range map[string]result{"en": en, "ar": ar} {
			if r.Code != 0 || !strings.Contains(r.Out, "Galaxy S23") || !strings.Contains(r.Out, "SM-S911B") || !strings.Contains(r.Out, "23") {
				t.Errorf("%s: exit %d\n%s", name, r.Code, r.Out)
			}
			noSecrets(t, "devices "+name, r.Out)
		}
		if !arabicLetter.MatchString(ar.Out) {
			t.Errorf("FAHIS_LANG=ar output has no Arabic:\n%s", ar.Out)
		}
		if c.sessionCreates() != 0 {
			t.Error("devices started a session")
		}
	})
}

type doctorReport struct {
	Checks []struct {
		ID       string `json:"id"`
		Status   string `json:"status"`
		Summary  string `json:"summary"`
		Evidence string `json:"evidence"`
		Fix      string `json:"fix"`
	} `json:"checks"`
}

func (d doctorReport) byID(id string) (status, text, fix string, ok bool) {
	for _, c := range d.Checks {
		if c.ID == id {
			return c.Status, c.Summary + " " + c.Evidence, c.Fix, true
		}
	}
	return "", "", "", false
}

// TestQATestingBotDoctor — SPEC AC7: read-only TestingBot checks in `fahis doctor`.
func TestQATestingBotDoctor(t *testing.T) {
	doctor := func(t *testing.T, c *fakeCloud, env []string) (doctorReport, result) {
		t.Helper()
		dir := project(t, tbTarget(c, nil), nil, nil, nil)
		r := fahisEnv(t, dir, env, 2*time.Minute, "doctor", "--json")
		var rep doctorReport
		jsonOut(t, r.Out, &rep)
		return rep, r
	}

	t.Run("testingbot AC7 — doctor checks credentials, account and catalog read-only, with no SDK", func(t *testing.T) {
		c := newFakeCloud(t)
		rep, r := doctor(t, c, baseEnv(t, t.TempDir(), true))
		st, text, _, ok := rep.byID("testingbot.credentials")
		if !ok || st != "pass" {
			t.Errorf("testingbot.credentials %q %q\n%s", st, text, r.Out)
		}
		st, text, _, ok = rep.byID("testingbot.account")
		// Free Trial, 1 concurrent mobile session, 3360 s = 56 min left.
		if !ok || st != "pass" || !strings.Contains(text, "1") || !strings.Contains(text, "56") {
			t.Errorf("testingbot.account %q %q (want the concurrency limit 1 and 56 minutes)\n%s", st, text, r.Out)
		}
		if _, _, _, ok := rep.byID("testingbot.devices"); !ok {
			t.Errorf("no testingbot.devices check\n%s", r.Out)
		}
		for _, q := range c.reqs() {
			if q.Method != "GET" {
				t.Errorf("doctor sent %s %s: the TestingBot checks must be read-only", q.Method, q.Path)
			}
		}
		if c.sessionCreates() != 0 {
			t.Error("doctor started a device session")
		}
		noSecrets(t, "doctor --json", r.Out)
	})

	t.Run("testingbot AC7 — missing credentials: actionable fix, the account checks are not run", func(t *testing.T) {
		c := newFakeCloud(t)
		rep, r := doctor(t, c, baseEnv(t, t.TempDir(), false))
		st, _, fix, ok := rep.byID("testingbot.credentials")
		if !ok || st != "fail" || !strings.Contains(fix, "TESTINGBOT_KEY") {
			t.Errorf("testingbot.credentials %q fix %q\n%s", st, fix, r.Out)
		}
		if st, _, _, _ := rep.byID("testingbot.account"); st == "pass" {
			t.Errorf("testingbot.account passed with no credentials")
		}
		if len(c.reqs()) != 0 {
			t.Errorf("requests sent without credentials:\n%s", c.requestLog())
		}
	})

	t.Run("testingbot AC7 — invalid credentials and out of minutes fail with a fix, in English and Arabic", func(t *testing.T) {
		c := newFakeCloud(t)
		c.Secret = "another-secret"
		rep, r := doctor(t, c, baseEnv(t, t.TempDir(), true))
		if st, text, _, _ := rep.byID("testingbot.account"); st != "fail" {
			t.Errorf("rejected credentials: testingbot.account %q %q\n%s", st, text, r.Out)
		}
		c2 := newFakeCloud(t)
		c2.User["out_of_minutes"], c2.User["seconds"] = true, 0
		for _, lang := range []string{"en", "ar"} {
			rep, r := doctor(t, c2, append(baseEnv(t, t.TempDir(), true), "FAHIS_LANG="+lang))
			st, text, fix, _ := rep.byID("testingbot.account")
			if st != "fail" || fix == "" {
				t.Errorf("%s out of minutes: %q %q fix %q\n%s", lang, st, text, fix, r.Out)
			}
			if lang == "ar" && !arabicLetter.MatchString(text+fix) {
				t.Errorf("ar: the TestingBot diagnostic is not in Arabic: %q / %q", text, fix)
			}
		}
	})
}
