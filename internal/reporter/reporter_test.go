package reporter

import (
	"bytes"
	"encoding/xml"
	"flag"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/orchestrator"
	"github.com/pinsay-dev/fahis/internal/runner"
)

var update = flag.Bool("update", false, "rewrite the golden files")

var t0 = time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

func step(id, op, status string) runner.StepResult {
	return runner.StepResult{ID: id, Op: op, Status: status, DurationMs: 120}
}

func failedStep(id, code, msg string) runner.StepResult {
	return runner.StepResult{ID: id, Op: "assert", Status: runner.StepFailed, ErrorCode: code, Message: msg, DurationMs: 300}
}

func attempt(n int, res runner.Result, code string, steps ...runner.StepResult) runner.Attempt {
	return runner.Attempt{Number: n, Result: res, ErrorCode: code, Steps: steps, Started: t0.Add(time.Duration(n) * time.Second), DurationMs: 1500}
}

func test(path, name string, res runner.Result, atts ...runner.Attempt) runner.TestResult {
	return runner.TestResult{
		Path: path, Name: name, SHA256: strings.Repeat("ab", 32), Target: "pixel", Platform: "android", AppID: "com.example.app",
		Result: res, Attempts: atts, RequiredAssertionsExecuted: 2, Capabilities: []string{"tap", "fill", "assert"},
		Device: &runner.Device{Serial: "emulator-5554", OS: "Android 16", Model: "Pixel 8"},
	}
}

func run(tests ...runner.TestResult) *runner.RunResult {
	return &runner.RunResult{
		RunID: "run_20261203T100000Z_abcd", Started: t0, DurationMs: 9000, FahisVersion: "0.2.0", Tests: tests,
		Privacy: runner.Privacy{Screenshots: "off"},
	}
}

func passedT() runner.TestResult {
	return test("tests/login.fahis.yaml", "login", runner.Passed, attempt(1, runner.Passed, "", step("s1", "tap", runner.StepPassed), step("a1", "assert", runner.StepPassed)))
}

func failedT() runner.TestResult {
	tr := test("tests/checkout.fahis.yaml", "checkout", runner.Failed,
		attempt(1, runner.Failed, "ASSERTION_FAILED", step("s1", "tap", runner.StepPassed), failedStep("a1", "ASSERTION_FAILED", "title is not visible")))
	tr.ExitCode = 1
	return tr
}

func flakyT() runner.TestResult {
	return test("tests/search.fahis.yaml", "search", runner.Flaky,
		attempt(1, runner.Failed, "STALE_REFERENCE", failedStep("a1", "STALE_REFERENCE", "the element changed")),
		attempt(2, runner.Passed, "", step("a1", "assert", runner.StepPassed)))
}

func infraT() runner.TestResult {
	tr := test("tests/profile.fahis.yaml", "profile", runner.InfrastructureError,
		attempt(1, runner.InfrastructureError, "DRIVER_ERROR", runner.StepResult{ID: "setup", Op: "open", Status: runner.StepFailed, ErrorCode: "DRIVER_ERROR", Message: "device went offline"}))
	tr.ExitCode = 3
	return tr
}

func skippedT() runner.TestResult {
	tr := test("tests/gesture.fahis.yaml", "gesture", runner.Skipped, attempt(1, runner.Skipped, "", step("s1", "tap", runner.StepPassed), runner.StepResult{ID: "s2", Op: "swipe", Status: runner.StepSkipped}))
	tr.RequiredAssertionsExecuted = 0
	return tr
}

var cases = map[string]*runner.RunResult{
	"passed":           run(passedT()),
	"failed":           run(failedT()),
	"flaky":            run(flakyT()),
	"infra":            run(infraT()),
	"skipped_optional": run(skippedT()),
	"mixed":            run(passedT(), failedT(), flakyT(), infraT(), skippedT()),
}

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	p := filepath.Join("..", "..", "testdata", "golden", "reporter", name)
	if *update {
		if err := os.WriteFile(p, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s differs from the golden (run with -update to refresh):\n%s", name, got)
	}
}

func TestGoldens(t *testing.T) {
	for name, r := range cases {
		rec := BuildRecord(r)
		j, err := Render(rec, "json", RenderOptions{})
		if err != nil {
			t.Fatal(err)
		}
		golden(t, name+".json", j)
		x, err := Render(rec, "junit", RenderOptions{})
		if err != nil {
			t.Fatal(err)
		}
		golden(t, name+".xml", x)
	}
}

func TestJSONRoundTrip(t *testing.T) {
	for name, r := range cases {
		j, _ := Render(BuildRecord(r), "json", RenderOptions{})
		rec, err := ParseRecord(bytes.NewReader(j))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		again, _ := rec.MarshalCanonical()
		if !bytes.Equal(j, again) {
			t.Fatalf("%s: re-rendering changed the record", name)
		}
	}
}

func parseJUnit(t *testing.T, r *runner.RunResult) junitSuites {
	t.Helper()
	x, err := Render(BuildRecord(r), "junit", RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var s junitSuites
	if err := xml.Unmarshal(x, &s); err != nil {
		t.Fatalf("junit does not parse: %v\n%s", err, x)
	}
	return s
}

func TestJUnitKindsAndOrder(t *testing.T) {
	s := parseJUnit(t, cases["mixed"])
	if s.Tests != 5 || s.Failures != 2 || s.Errors != 1 || s.Skipped != 1 {
		t.Fatalf("totals: %+v", s)
	}
	var names []string
	for _, c := range s.Suites[0].Cases {
		names = append(names, c.Name)
	}
	if strings.Join(names, ",") != "login,checkout,search,profile,gesture" {
		t.Fatalf("order: %v", names)
	}
	byName := map[string]junitCase{}
	for _, c := range s.Suites[0].Cases {
		byName[c.Name] = c
	}
	if c := byName["login"]; c.Failure != nil || c.Error != nil || c.Skipped != nil || c.ClassName != "tests.login" {
		t.Fatalf("login: %+v", c)
	}
	if f := byName["checkout"].Failure; f == nil || f.Type != "ASSERTION_FAILED" || !strings.Contains(f.Message, "a1") {
		t.Fatalf("checkout: %+v", byName["checkout"])
	}
	fl := byName["search"]
	if fl.Failure == nil || fl.Failure.Type != "FLAKY" {
		t.Fatalf("flaky must be unsuccessful: %+v", fl)
	}
	props := map[string]string{}
	for _, p := range fl.Properties.Items {
		props[p.Name] = p.Value
	}
	if props["fahis.result"] != "flaky" || props["fahis.attempts"] != "2" {
		t.Fatalf("flaky properties: %v", props)
	}
	if e := byName["profile"].Error; e == nil || e.Type != "DRIVER_ERROR" {
		t.Fatalf("infra: %+v", byName["profile"])
	}
	sk := byName["gesture"]
	if sk.Skipped == nil || sk.Skipped.Message != "optional step unsupported" {
		t.Fatalf("skipped: %+v", sk)
	}
	found := false
	for _, p := range sk.Properties.Items {
		found = found || (p.Name == "fahis.requiredAssertionsExecuted" && p.Value == "0")
	}
	if !found {
		t.Fatal("a skipped test must carry fahis.requiredAssertionsExecuted")
	}
}

func TestFlakyNeverAPass(t *testing.T) {
	s := parseJUnit(t, cases["flaky"])
	if s.Failures != 1 || s.Suites[0].Cases[0].Failure == nil {
		t.Fatalf("flaky counted as a pass: %+v", s)
	}
	rec := BuildRecord(cases["flaky"])
	if rec.Summary.Passed != 0 || rec.Summary.Flaky != 1 {
		t.Fatalf("summary: %+v", rec.Summary)
	}
}

func TestJUnitEscapesAndSuitesPerTarget(t *testing.T) {
	a := failedT()
	a.Attempts[0].Steps[1].Message = `bad <tag> & "quote"`
	b := passedT()
	b.Target = "tv"
	s := parseJUnit(t, run(a, b))
	if len(s.Suites) != 2 || s.Suites[0].Name != "pixel" || s.Suites[1].Name != "tv" {
		t.Fatalf("suites: %+v", s.Suites)
	}
	if !strings.Contains(s.Suites[0].Cases[0].Failure.Message, `<tag> & "quote"`) {
		t.Fatalf("escaping round trip: %q", s.Suites[0].Cases[0].Failure.Message)
	}
}

func TestSecretsAreRedacted(t *testing.T) {
	r := run(failedT())
	r.SecretValues = []string{"hunter2-secret"}
	r.Tests[0].Attempts[0].Steps[1].Message = "typed hunter2-secret into the field"
	r.Tests[0].CleanupError = "left hunter2-secret behind"
	for _, f := range []string{"json", "junit"} {
		out, _ := Render(BuildRecord(r), f, RenderOptions{})
		if bytes.Contains(out, []byte("hunter2-secret")) {
			t.Fatalf("%s holds the secret:\n%s", f, out)
		}
		if !bytes.Contains(out, []byte("[REDACTED]")) {
			t.Fatalf("%s lacks [REDACTED]", f)
		}
	}
}

func TestWriteIsImmutableAndPrivate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run_x")
	files, err := Write(dir, cases["mixed"], []string{"json", "junit"}, RenderOptions{})
	if err != nil || len(files) != 2 {
		t.Fatalf("write: %v %v", files, err)
	}
	for _, f := range files {
		st, err := os.Stat(f)
		if err != nil || (runtime.GOOS != "windows" && st.Mode().Perm() != 0o600) {
			t.Fatalf("%s: %v %v", f, st, err)
		}
	}
	if st, _ := os.Stat(dir); runtime.GOOS != "windows" && st.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %v", st.Mode())
	}
	before, _ := os.ReadFile(files[0])
	_, err = Write(dir, cases["failed"], []string{"json"}, RenderOptions{})
	if e, ok := errcode.As(err); !ok || e.Code != errcode.InvalidInput {
		t.Fatalf("second write: %v", err)
	}
	after, _ := os.ReadFile(files[0])
	if !bytes.Equal(before, after) {
		t.Fatal("an existing record was changed")
	}
}

func TestWriteFormats(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "r")
	if _, err := Write(dir, cases["passed"], []string{"json", "pdf"}, RenderOptions{}); err == nil {
		t.Fatal("unknown format accepted")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("nothing may be written when a format is refused")
	}
}

func TestRecordCarriesRepairReference(t *testing.T) {
	res := &runner.RunResult{RunID: "run_r", Tests: []runner.TestResult{
		{Path: "a.fahis.yaml", Result: runner.Failed, Repair: &runner.RepairRef{Status: "available", StepID: "s", StateFile: "healing/0.json"}},
		{Path: "b.fahis.yaml", Result: runner.Failed},
	}}
	rec := BuildRecord(res)
	if rec.Tests[0].Repair != (Repair{Status: "available", StepID: "s", StateFile: "healing/0.json"}) || rec.Tests[1].Repair != (Repair{Status: "none"}) {
		t.Fatalf("repair: %+v %+v", rec.Tests[0].Repair, rec.Tests[1].Repair)
	}
	data, err := rec.MarshalCanonical()
	if err != nil || !strings.Contains(string(data), `"stateFile": "healing/0.json"`) || strings.Count(string(data), `"status": "none"`) != 1 {
		t.Fatalf("%v %s", err, data)
	}
	if _, err := ParseRecord(bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
}

func TestRecordKeepsScheduling(t *testing.T) {
	r := run(passedT())
	r.Scheduling = &orchestrator.Summary{
		Workers: "auto", Slots: 2,
		Telemetry: orchestrator.Telemetry{Known: true, MemTotalMiB: 16000, MemAvailableMiB: 8000, LogicalCPUs: 8, Sources: []string{"proc"}},
		Decisions: []orchestrator.Decision{
			{Seq: 1, Action: "plan", Reason: "start", BudgetMiB: 4000, Slots: 2, Sources: []string{"proc"}},
			{Seq: 2, Unit: "tests/login.fahis.yaml", Action: "admitted", Reason: "fits", ReserveMiB: 500, BudgetMiB: 4000, ActiveMiB: 500, Active: 1, Slots: 2, Sources: []string{"proc"}},
		},
	}
	b, err := BuildRecord(r).MarshalCanonical()
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseRecord(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Scheduling, r.Scheduling) {
		t.Fatalf("scheduling lost: %+v", got.Scheduling)
	}
	nb, err := BuildRecord(run(passedT())).MarshalCanonical()
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(nb, []byte(`"scheduling"`)) {
		t.Fatal("nil scheduling must be omitted")
	}
}

func TestParseRecordStrict(t *testing.T) {
	j, _ := Render(BuildRecord(cases[firstCase()]), "json", RenderOptions{})
	if _, err := ParseRecord(bytes.NewReader(j)); err != nil {
		t.Fatalf("golden record: %v", err)
	}
	body := string(j)
	for name, in := range map[string]string{
		"duplicate key":      strings.Replace(body, "{\n", "{\n  \"runId\": \"x\",\n", 1),
		"case-confusable":    strings.Replace(body, "{\n", "{\n  \"Summary\": {},\n", 1),
		"unknown field":      strings.Replace(body, "{\n", "{\n  \"bogus\": 1,\n", 1),
		"trailing token":     body + "{}",
		"other schemaVerson": strings.Replace(body, `"schemaVersion": 1`, `"schemaVersion": 2`, 1),
	} {
		_, err := ParseRecord(strings.NewReader(in))
		if errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("%s: err = %v, want INVALID_INPUT", name, err)
		}
	}
}

type zeroReader struct{ n int64 }

func (z *zeroReader) Read(p []byte) (int, error) {
	if z.n <= 0 {
		return 0, io.EOF
	}
	if int64(len(p)) > z.n {
		p = p[:z.n]
	}
	for i := range p {
		p[i] = ' '
	}
	z.n -= int64(len(p))
	return len(p), nil
}

func TestParseRecordTooLarge(t *testing.T) {
	_, err := ParseRecord(&zeroReader{n: 65 << 20})
	if errcode.CodeOf(err) != errcode.ResourceLimit {
		t.Fatalf("err = %v, want RESOURCE_LIMIT", err)
	}
}

func firstCase() string {
	for name := range cases {
		return name
	}
	return ""
}
