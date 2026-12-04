package reporter

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/assertion"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/i18n"
	"github.com/pinsay-dev/fahis/internal/runner"
)

func codeStep(id, op, status, code string) runner.StepResult {
	return runner.StepResult{ID: id, Op: op, Status: status, ErrorCode: code, Message: code + " happened", DurationMs: 50}
}

func mixedAllT() []runner.TestResult {
	sel := test("tests/cart.fahis.yaml", "cart", runner.Failed,
		attempt(1, runner.Failed, "ELEMENT_NOT_FOUND", codeStep("s1", "tap", runner.StepFailed, "ELEMENT_NOT_FOUND")))
	cap := test("tests/share.fahis.yaml", "share", runner.Failed,
		attempt(1, runner.Failed, "UNSUPPORTED_CAPABILITY", codeStep("s1", "pinch", runner.StepFailed, "UNSUPPORTED_CAPABILITY")))
	rep := test("tests/menu.fahis.yaml", "menu", runner.Failed,
		attempt(1, runner.Failed, "AMBIGUOUS_SELECTOR", codeStep("s1", "tap", runner.StepFailed, "AMBIGUOUS_SELECTOR")))
	base := test("tests/home.fahis.yaml", "home", runner.Failed,
		attempt(1, runner.Failed, "BASELINE_NOT_FOUND", codeStep("v1", "assert", runner.StepFailed, "BASELINE_NOT_FOUND")))
	return []runner.TestResult{passedT(), failedT(), flakyT(), infraT(), skippedT(), sel, cap, rep, base}
}

func mixedAllRecord() *Record {
	rec := BuildRecord(run(mixedAllT()...))
	rec.Tests[7].Repair.Status = "proposed"
	return rec
}

func xssRecord() *Record {
	tr := test("javascript:alert(1)", "<script>alert(1)</script>", runner.Failed,
		attempt(1, runner.Failed, "ASSERTION_FAILED", failedStep("a1", "ASSERTION_FAILED", `"><img src=x onerror=alert(1)>`)))
	tr.Attempts[0].Steps[0].Check = &assertion.Check{Reason: "mismatch", Observed: "abc\u202edef"}
	rec := BuildRecord(run(tr))
	return rec
}

func TestHTMLGoldens(t *testing.T) {
	for _, c := range []struct {
		name string
		rec  *Record
		lang i18n.Lang
	}{
		{"mixed.ar.html", mixedAllRecord(), i18n.AR},
		{"mixed.en.html", mixedAllRecord(), i18n.EN},
		{"xss.en.html", xssRecord(), i18n.EN},
	} {
		got, err := Render(c.rec, "html", RenderOptions{Lang: c.lang})
		if err != nil {
			t.Fatal(err)
		}
		again, _ := Render(c.rec, "html", RenderOptions{Lang: c.lang})
		if !bytes.Equal(got, again) {
			t.Fatalf("%s: not deterministic", c.name)
		}
		golden(t, c.name, got)
	}
}

func TestHTMLXSS(t *testing.T) {
	out, _ := RenderHTML(xssRecord(), RenderOptions{Lang: i18n.EN})
	s := string(out)
	for _, bad := range []string{"<script", "<img"} {
		if strings.Contains(s, bad) {
			t.Fatalf("unescaped %q in output", bad)
		}
	}
	if regexp.MustCompile(`<[^>]*onerror=`).MatchString(s) {
		t.Fatal("onerror attribute in a tag")
	}
	if !strings.Contains(s, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Fatal("app text is not shown escaped")
	}
}

func TestHTMLLanguageAndDirection(t *testing.T) {
	ar, _ := RenderHTML(mixedAllRecord(), RenderOptions{})
	if !strings.Contains(string(ar), `<html lang="ar" dir="rtl">`) {
		t.Fatal("default must be ar rtl")
	}
	en, _ := RenderHTML(mixedAllRecord(), RenderOptions{Lang: i18n.EN})
	if !strings.Contains(string(en), `<html lang="en" dir="ltr">`) {
		t.Fatal("en must be ltr")
	}
	if !strings.HasPrefix(string(en)[strings.Index(string(en), "<head>"):], "<head>\n<meta charset=\"utf-8\">") {
		t.Fatal("charset must be first in head")
	}
	if !strings.Contains(string(en), `<meta name="referrer" content="no-referrer">`) {
		t.Fatal("referrer meta missing")
	}
}

func TestHTMLTextTablesMatch(t *testing.T) {
	ar, en := htmlText[i18n.AR], htmlText[i18n.EN]
	for k, v := range ar {
		if v == "" || en[k] == "" {
			t.Fatalf("empty value for %q", k)
		}
		if _, ok := en[k]; !ok {
			t.Fatalf("key %q missing in en", k)
		}
	}
	for k := range en {
		if _, ok := ar[k]; !ok {
			t.Fatalf("key %q missing in ar", k)
		}
	}
}

func TestHTMLOrderAndFlakyLabel(t *testing.T) {
	out, _ := RenderHTML(mixedAllRecord(), RenderOptions{Lang: i18n.EN})
	s := string(out)
	last := -1
	for _, n := range []string{"login", "checkout", "search", "profile", "gesture", "cart", "share", "menu", "home"} {
		i := strings.Index(s, "<h2><bdi>"+n+"</bdi>")
		if i < last || i < 0 {
			t.Fatalf("test %s out of order or missing", n)
		}
		last = i
	}
	if !strings.Contains(s, `<span class="badge flaky">flaky (passed on retry)</span>`) {
		t.Fatal("flaky label")
	}
	ar, _ := RenderHTML(mixedAllRecord(), RenderOptions{})
	if !strings.Contains(string(ar), "متقلب (نجح عند الإعادة)") {
		t.Fatal("arabic flaky label")
	}
	flaky := BuildRecord(run(flakyT()))
	o, _ := RenderHTML(flaky, RenderOptions{Lang: i18n.EN})
	if strings.Contains(string(o), `<h2><bdi>search</bdi> <span class="badge passed"`) {
		t.Fatal("flaky rendered as passed")
	}
}

func TestCategorize(t *testing.T) {
	mk := func(res runner.Result, op, status, code string) Test {
		return Test{Result: res, Attempts: []Attempt{{Steps: []Step{{Op: op, Status: status, ErrorCode: code}}}}}
	}
	rows := []struct {
		name string
		t    Test
		want []Category
	}{
		{"assertion failed", mk(runner.Failed, "tap", "failed", "ASSERTION_FAILED"), []Category{CatAssertionFailure}},
		{"wait timeout on wait", mk(runner.Failed, "wait", "failed", "WAIT_TIMEOUT"), []Category{CatAssertionFailure}},
		{"wait timeout on assert", mk(runner.Failed, "assert", "failed", "WAIT_TIMEOUT"), []Category{CatAssertionFailure}},
		{"not found", mk(runner.Failed, "tap", "failed", "ELEMENT_NOT_FOUND"), []Category{CatSelectorFailure}},
		{"ambiguous", mk(runner.Failed, "tap", "failed", "AMBIGUOUS_SELECTOR"), []Category{CatSelectorFailure}},
		{"stale", mk(runner.Failed, "tap", "failed", "STALE_REFERENCE"), []Category{CatSelectorFailure}},
		{"wait timeout on tap", mk(runner.Failed, "tap", "failed", "WAIT_TIMEOUT"), []Category{CatSelectorFailure}},
		{"action timeout on tap", mk(runner.Failed, "tap", "failed", "ACTION_TIMEOUT"), []Category{CatSelectorFailure}},
		{"capability", mk(runner.Failed, "pinch", "failed", "UNSUPPORTED_CAPABILITY"), []Category{CatCapabilityOmission}},
		{"capability on skipped step is not an omission", mk(runner.Passed, "pinch", "skipped", "UNSUPPORTED_CAPABILITY"), []Category{CatOptionalSkip}},
		{"infra", mk(runner.InfrastructureError, "open", "failed", "DRIVER_ERROR"), []Category{CatInfrastructure}},
		{"skipped step", mk(runner.Passed, "swipe", "skipped", ""), []Category{CatOptionalSkip}},
		{"skipped test", Test{Result: runner.Skipped}, []Category{CatOptionalSkip}},
		{"flaky", Test{Result: runner.Flaky}, []Category{CatFlakyPass}},
		{"repair proposed", Test{Repair: Repair{Status: "proposed"}}, []Category{CatUnappliedRepair}},
		{"repair none", Test{Repair: Repair{Status: "none"}}, nil},
		{"baseline", mk(runner.Failed, "assert", "failed", "BASELINE_NOT_FOUND"), []Category{CatBaselineCandidate}},
		{"passed", mk(runner.Passed, "tap", "passed", ""), nil},
		{"dedup and order", Test{Result: runner.Flaky, Repair: Repair{Status: "proposed"}, Attempts: []Attempt{
			{Steps: []Step{{Op: "tap", Status: "failed", ErrorCode: "STALE_REFERENCE"}, {Op: "tap", Status: "failed", ErrorCode: "ELEMENT_NOT_FOUND"}}},
			{Steps: []Step{{Op: "assert", Status: "failed", ErrorCode: "ASSERTION_FAILED"}}}}},
			[]Category{CatAssertionFailure, CatSelectorFailure, CatFlakyPass, CatUnappliedRepair}},
	}
	for _, r := range rows {
		if got := Categorize(r.t); fmt.Sprint(got) != fmt.Sprint(r.want) {
			t.Errorf("%s: got %v want %v", r.name, got, r.want)
		}
	}
}

func TestHTMLCSSLogicalProperties(t *testing.T) {
	bad := regexp.MustCompile(`(?i)(\bleft\b|\bright\b|margin-left|margin-right|padding-left|padding-right|border-left|border-right|@import|url\()`)
	if m := bad.FindString(reportCSS); m != "" {
		t.Fatalf("CSS contains %q", m)
	}
	if !strings.Contains(reportCSS, `system-ui, "Noto Naskh Arabic", "Geeza Pro", "Segoe UI", Tahoma, sans-serif`) {
		t.Fatal("font stack")
	}
}

func TestHTMLCSPAndNoActiveContent(t *testing.T) {
	out, _ := RenderHTML(mixedAllRecord(), RenderOptions{Lang: i18n.EN})
	s := string(out)
	a, b := strings.Index(s, "<style>")+len("<style>"), strings.Index(s, "</style>")
	sum := sha256.Sum256([]byte(s[a:b]))
	want := `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'sha256-` +
		base64.StdEncoding.EncodeToString(sum[:]) + `'; img-src data:; base-uri 'none'; form-action 'none'">`
	if !strings.Contains(s, want) {
		t.Fatalf("CSP hash does not match the style bytes; want %s", want)
	}
	if strings.Contains(s, "<script") || regexp.MustCompile(` on[a-z]+=`).MatchString(s) ||
		strings.Contains(s, "http://") || strings.Contains(s, "https://") || strings.Contains(s, "src=") {
		t.Fatal("active content or external URL in output")
	}
}

var pngBytes = append([]byte("\x89PNG\r\n\x1a\n"), []byte("fake-body")...)

func imageRecord(privacy string, data []byte) *Record {
	tr := passedT()
	sum := sha256.Sum256(pngBytes)
	tr.Artifacts = []runner.Artifact{{ArtifactID: "art_1", MimeType: "image/png", SHA256: fmt.Sprintf("%x", sum), Size: int64(len(data))},
		{ArtifactID: "vid_1", MimeType: "video/mp4", SHA256: "00", Size: 5}}
	r := run(tr)
	r.Privacy = runner.Privacy{Screenshots: privacy, Video: true}
	return BuildRecord(r)
}

func TestHTMLImages(t *testing.T) {
	load := func(b []byte, err error) RenderOptions {
		return RenderOptions{Lang: i18n.EN, LoadArtifact: func(runner.Artifact) ([]byte, error) { return b, err }}
	}
	imgs := func(rec *Record, o RenderOptions) string {
		out, _ := RenderHTML(rec, o)
		return string(out)
	}
	if s := imgs(imageRecord("off", pngBytes), load(pngBytes, nil)); strings.Contains(s, "<img") || !strings.Contains(s, "image not shown (privacy policy)") {
		t.Fatal("privacy off must not embed")
	}
	s := imgs(imageRecord("explicit", pngBytes), load(pngBytes, nil))
	if strings.Count(s, "<img") != 1 || !strings.Contains(s, `src="data:image/png;base64,`) || !strings.Contains(s, `alt="art_1"`) {
		t.Fatalf("good png: %s", s)
	}
	if !strings.Contains(s, "vid_1") || strings.Contains(s, "<video") {
		t.Fatal("video must be listed only")
	}
	bad := append([]byte("notapng!"), []byte("fake-body")...)
	for name, o := range map[string]RenderOptions{
		"bad signature": load(bad, nil),
		"sha mismatch":  load(append(append([]byte{}, pngBytes...), 'x'), nil),
		"loader error":  load(nil, errors.New("gone")),
		"no loader":     {Lang: i18n.EN},
	} {
		if s := imgs(imageRecord("masked", pngBytes), o); strings.Contains(s, "<img") || !strings.Contains(s, "art_1") {
			t.Fatalf("%s: must be listed without an image", name)
		}
	}
	if s := imgs(imageRecord("masked", pngBytes), load(nil, errors.New("x"))); !strings.Contains(s, "artifact unavailable or expired") {
		t.Fatal("load error note")
	}
}

func TestHTMLWrite(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run_h")
	files, err := Write(dir, cases["mixed"], []string{"json", "html"}, RenderOptions{Lang: i18n.EN})
	if err != nil || len(files) != 2 {
		t.Fatalf("write: %v %v", files, err)
	}
	p := filepath.Join(dir, HTMLFile)
	st, err := os.Stat(p)
	if err != nil || (runtime.GOOS != "windows" && st.Mode().Perm() != 0o600) {
		t.Fatalf("%v %v", st, err)
	}
	_, err = Write(dir, cases["mixed"], []string{"html"}, RenderOptions{})
	if e, ok := errcode.As(err); !ok || e.Code != errcode.InvalidInput {
		t.Fatalf("existing report must be refused: %v", err)
	}
}

func TestCategorizeBaselineCandidateArtifact(t *testing.T) {
	tr := passedT()
	tr.Artifacts = []runner.Artifact{{ArtifactID: "art_c", MimeType: "image/png", Kind: "baseline_candidate"}}
	got := Categorize(BuildRecord(run(tr)).Tests[0])
	if len(got) != 1 || got[0] != CatBaselineCandidate {
		t.Fatalf("categories: %v", got)
	}
}

func TestHTMLExpiredArtifact(t *testing.T) {
	rec := imageRecord("masked", pngBytes)
	rec.Tests[0].Artifacts[0].Expired = true
	called := false
	out, err := RenderHTML(rec, RenderOptions{Lang: i18n.EN, LoadArtifact: func(runner.Artifact) ([]byte, error) { called = true; return pngBytes, nil }})
	s := string(out)
	if err != nil || called || strings.Contains(s, "data:image") || !strings.Contains(s, "artifact expired and was pruned (retention policy)") {
		t.Fatalf("expired: called=%v err=%v", called, err)
	}
}

func TestRunDirLoader(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ok.png"), pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(dir), "x.png"), pngBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "ok.png"), filepath.Join(dir, "link.png")); err != nil {
		t.Skip("symlinks unavailable")
	}
	render := func(path, privacy string) string {
		rec := imageRecord(privacy, pngBytes)
		rec.Tests[0].Artifacts[0].Path = path
		out, err := RenderHTML(rec, RenderOptions{Lang: i18n.EN, LoadArtifact: RunDirLoader(dir)})
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	if s := render("ok.png", "masked"); !strings.Contains(s, "data:image/png;base64,") {
		t.Fatal("valid png must be inline")
	}
	for _, p := range []string{"../x.png", "link.png", "missing.png", ""} {
		if s := render(p, "masked"); strings.Contains(s, "data:image") || !strings.Contains(s, "artifact unavailable or expired") {
			t.Fatalf("%q must be unavailable", p)
		}
	}
	if s := render("ok.png", "off"); strings.Contains(s, "data:image") || !strings.Contains(s, "image not shown (privacy policy)") {
		t.Fatal("privacy off must hide the image")
	}
}

func TestHTMLUnknownPrivacyHidesImage(t *testing.T) {
	o := RenderOptions{Lang: i18n.EN, LoadArtifact: func(runner.Artifact) ([]byte, error) { return pngBytes, nil }}
	out, _ := RenderHTML(imageRecord("bogus", pngBytes), o)
	if s := string(out); strings.Contains(s, "data:image") || !strings.Contains(s, "image not shown (privacy policy)") {
		t.Fatal("unknown privacy value must not embed")
	}
	out, _ = RenderHTML(imageRecord("explicit", pngBytes), o)
	if !strings.Contains(string(out), "data:image/png;base64,") {
		t.Fatal("explicit must embed")
	}
}

func TestHTMLExpiredNonImage(t *testing.T) {
	rec := imageRecord("masked", pngBytes)
	rec.Tests[0].Artifacts[1].Expired = true
	out, _ := RenderHTML(rec, RenderOptions{Lang: i18n.EN})
	if s := string(out); strings.Count(s, "artifact expired and was pruned (retention policy)") != 1 {
		t.Fatal("expired video must show the expired note")
	}
}

func TestHTMLGoldenTitlePlain(t *testing.T) {
	files, _ := filepath.Glob("../../testdata/golden/reporter/*.html")
	if len(files) == 0 {
		t.Fatal("no html goldens")
	}
	re := regexp.MustCompile(`(?s)<title>.*?</title>`)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if ti := re.FindString(string(b)); ti == "" || strings.Contains(ti, "&lt;") {
			t.Fatalf("%s: bad title %q", f, ti)
		}
	}
}
