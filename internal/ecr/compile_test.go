package ecr

import (
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

var update = flag.Bool("update", false, "write the golden files")

func fixtures(t *testing.T) []string {
	t.Helper()
	names, err := filepath.Glob(filepath.Join("testdata", "upstream", "*.trace.json"))
	if err != nil || len(names) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	var out []string
	for _, n := range names {
		if strings.TrimSuffix(filepath.Base(n), ".trace.json") != refusalFixture { // refused: no golden
			out = append(out, n)
		}
	}
	return out
}

func decodeFile(t *testing.T, path string) *Trace {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	tr, err := Decode(data, filepath.Base(path))
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

// refusalFixture is the upstream trace Fahis refuses: its step s3 long-presses at an offset.
const refusalFixture = "ecr-anna-renames-an-item-mobile"

var both = Options{Platforms: []string{"android", "ios"}}

func TestCompileGolden(t *testing.T) {
	for _, path := range fixtures(t) {
		base := strings.TrimSuffix(filepath.Base(path), ".trace.json")
		for _, variant := range []struct {
			suffix string
			opts   Options
		}{{"", Options{}}, {".both", both}} {
			t.Run(base+variant.suffix, func(t *testing.T) {
				art, err := Compile(decodeFile(t, path), variant.opts)
				if err != nil {
					t.Fatal(err)
				}
				golden := filepath.Join("testdata", "golden", base+variant.suffix)
				for ext, got := range map[string][]byte{".fahis.yaml": art.YAML, ".fahis.map.json": art.MapJSON} {
					if *update {
						if err := os.MkdirAll(filepath.Dir(golden), 0o755); err != nil {
							t.Fatal(err)
						}
						if err := os.WriteFile(golden+ext, got, 0o644); err != nil {
							t.Fatal(err)
						}
						continue
					}
					want, err := os.ReadFile(golden + ext)
					if err != nil {
						t.Fatalf("%v (write goldens with -update)", err)
					}
					if string(want) != string(got) {
						t.Errorf("%s differs from the golden (write goldens with -update):\n%s", golden+ext, got)
					}
				}
			})
		}
	}
}

func TestCompileDeterministic(t *testing.T) {
	for _, path := range fixtures(t) {
		tr := decodeFile(t, path)
		for _, o := range []Options{{}, both} {
			a, err := Compile(tr, o)
			if err != nil {
				t.Fatal(err)
			}
			b, _ := Compile(decodeFile(t, path), o)
			if string(a.YAML) != string(b.YAML) || string(a.MapJSON) != string(b.MapJSON) {
				t.Errorf("%s: two compiles differ", path)
			}
		}
	}
}

var idLineRE = regexp.MustCompile(`^  - id: "([^"]+)"$`)

func TestSourceMapAndSteps(t *testing.T) {
	for _, path := range fixtures(t) {
		tr := decodeFile(t, path)
		for _, o := range []Options{{}, both} {
			art, err := Compile(tr, o)
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSuffix(string(art.YAML), "\n"), "\n")
			if len(art.Map.SourceMap) != len(tr.Steps) {
				t.Fatalf("%s: %d ranges for %d steps", path, len(art.Map.SourceMap), len(tr.Steps))
			}
			prev := 0
			for i, r := range art.Map.SourceMap {
				if r.StepID != tr.Steps[i].ID {
					t.Errorf("range %d is for %s, want %s", i, r.StepID, tr.Steps[i].ID)
				}
				if r.StartLine <= prev || r.EndLine < r.StartLine || r.EndLine > len(lines) {
					t.Errorf("range %+v out of order or outside the file (prev end %d, %d lines)", r, prev, len(lines))
					continue
				}
				prev = r.EndLine
				if !strings.HasPrefix(lines[r.StartLine-1], "  # ECR step "+r.StepID) {
					t.Errorf("range %+v starts at %q", r, lines[r.StartLine-1])
				}
			}
			inYAML := map[string]bool{}
			for _, l := range lines {
				if m := idLineRE.FindStringSubmatch(l); m != nil {
					inYAML[m[1]] = true
				}
			}
			inMap := map[string]bool{}
			for _, s := range art.Map.Steps {
				inMap[s.FahisStepID] = true
				if !inYAML[s.FahisStepID] {
					t.Errorf("map names %s, which the YAML lacks", s.FahisStepID)
				}
			}
			for id := range inYAML {
				if !inMap[id] {
					t.Errorf("YAML step %s is not in the map", id)
				}
			}
		}
	}
}

func compileFixture(t *testing.T, name string, o Options) *Artifact {
	t.Helper()
	art, err := Compile(decodeFile(t, filepath.Join("testdata", "upstream", name)), o)
	if err != nil {
		t.Fatal(err)
	}
	return art
}

func TestSecretsStayOut(t *testing.T) {
	for _, name := range []string{"mat-tiny-todo-one-tasks.trace.json", "ecr-device-tiny-todo-one-tasks.trace.json"} {
		art := compileFixture(t, name, Options{})
		out := string(art.YAML) + string(art.MapJSON)
		if strings.Contains(out, "only-for-this-test") {
			t.Fatal("a secret value is in the output")
		}
		if n := strings.Count(out, "PASSWORD"); n != 3 {
			t.Errorf("PASSWORD appears %d times, want 3 (name and value under secrets, the name in the fill)\n%s", n, out)
		}
		for _, want := range []string{`  "PASSWORD": "ECR_PARAM_PASSWORD"`, `      secret: "PASSWORD"`} {
			if !strings.Contains(string(art.YAML), want) {
				t.Errorf("missing %q", want)
			}
		}
		if strings.Contains(string(art.YAML), `"${PASSWORD}"`) {
			t.Error("the secret is typed as text")
		}
	}
}

func TestKnownBugComment(t *testing.T) {
	art := compileFixture(t, "mat-tiny-todo-one-tasks.trace.json", Options{})
	yaml := string(art.YAML)
	want := "  # ECR oracle counter-singular\n# Known bug: this check was false when the trace was recorded. It fails until the bug is fixed.\n  - id: \"s11-c2-wait\""
	if !strings.Contains(yaml, want) {
		t.Fatalf("known-bug comment missing before s11-c2-wait:\n%s", yaml)
	}
	if strings.Count(yaml, "Known bug") != 1 {
		t.Error("the known-bug comment is written for an oracle that held")
	}
	var found bool
	for _, s := range art.Map.Steps {
		if s.OracleID == "counter-singular" {
			found = true
			if s.Observed != "failed" {
				t.Errorf("%s observed %q", s.FahisStepID, s.Observed)
			}
		}
	}
	if !found {
		t.Error("counter-singular is not in the map")
	}
}

const arabicTrace = `{
 "schema":"ecr.trace/0","id":"arabic login","adapter":{"id":"mobile-maestro"},"provenance":{"exploredAt":"2026-11-25T14:00:00.000Z"},
 "persona":{"id":"sara","profile":"p","goal":"Log in <fast> & easy","locale":"ar-SA"},
 "steps":[
  {"id":"open","action":{"kind":"launchApp","appId":"com.example.app"}},
  {"id":"tap","action":{"kind":"tapOn","target":{"text":"تسجيل الدخول"}}},
  {"id":"type","action":{"kind":"inputText","text":"مستخدم تجريبي"},
   "checkpoints":[{"id":"hello","check":{"kind":"visible","target":{"text":"مرحبًا"}}}]}
 ]}`

func compileInline(t *testing.T, js string, o Options) (*Artifact, error) {
	t.Helper()
	tr, err := Decode([]byte(js), "inline.trace.json")
	if err != nil {
		t.Fatalf("inline trace does not decode: %v", err)
	}
	return Compile(tr, o)
}

func TestArabic(t *testing.T) {
	art, err := compileInline(t, arabicTrace, Options{})
	if err != nil {
		t.Fatal(err)
	}
	y := string(art.YAML)
	for _, want := range []string{`  match: "ar"`, `value: "تسجيل الدخول"`, `text: "مستخدم تجريبي"`, `value: "مرحبًا"`, `name: "sara: Log in <fast> & easy"`, "# Trace: arabic login", "app:\n  android: \"com.example.app\"\n  ios:"} {
		if !strings.Contains(y, want) {
			t.Errorf("missing %q in\n%s", want, y)
		}
	}
	if strings.Contains(y, `\u`) {
		t.Error("Arabic or markup is escaped")
	}
	if art.Name != "arabic-login" || art.Map.Path != "arabic-login.fahis.yaml" {
		t.Errorf("name %q path %q", art.Name, art.Map.Path)
	}
	art, err = compileInline(t, arabicTrace, Options{Match: "exact"})
	if err != nil || !strings.Contains(string(art.YAML), `  match: "exact"`) {
		t.Fatalf("exact: %v", err)
	}
	if _, err = compileInline(t, arabicTrace, Options{Match: "fuzzy"}); err == nil || !strings.Contains(err.Error(), "match") {
		t.Errorf("a bad match mode is accepted: %v", err)
	}
}

func TestOptions(t *testing.T) {
	art, err := compileInline(t, arabicTrace, Options{Platforms: []string{"ios"}, AppIOS: "com.example.ios", Locale: "ar-SA"})
	if err != nil {
		t.Fatal(err)
	}
	y := string(art.YAML)
	for _, want := range []string{`platforms: ["ios"]`, "app:\n  ios: \"com.example.ios\"\n", `  locale: "ar-SA"`} {
		if !strings.Contains(y, want) {
			t.Errorf("missing %q in\n%s", want, y)
		}
	}
	if strings.Contains(y, "android") {
		t.Error("android is compiled although only ios was asked")
	}
	if _, err = compileInline(t, arabicTrace, Options{Platforms: []string{"tvos"}}); err == nil {
		t.Error("a platform other than android and ios is accepted")
	}
	// the default platform follows persona.context.platform
	art = compileFixture(t, "mat-tiny-todo-one-tasks.trace.json", Options{})
	if !strings.Contains(string(art.YAML), `platforms: ["android"]`) {
		t.Error("default platform is not the trace's")
	}
}

// traceJSON builds a trace of the given steps' JSON, launching com.example.app first.
func traceJSON(steps ...string) string {
	return `{"schema":"ecr.trace/0","id":"t","adapter":{"id":"mobile-maestro"},"provenance":{"exploredAt":"2026-11-25T14:00:00.000Z"},"persona":{"id":"p","profile":"p","goal":"g"},
 "params":[{"name":"USER","secret":false},{"name":"PASSWORD","secret":true}],
 "steps":[{"id":"open","action":{"kind":"launchApp","appId":"com.example.app"}},` + strings.Join(steps, ",") + `]}`
}

func stepJSON(id, action string, checkpoints ...string) string {
	cp := ""
	if len(checkpoints) > 0 {
		cp = `,"checkpoints":[` + strings.Join(checkpoints, ",") + `]`
	}
	return `{"id":"` + id + `","action":` + action + cp + `}`
}

func oracle(id, kind, target string) string {
	return `{"id":"` + id + `","check":{"kind":"` + kind + `","target":` + target + `}}`
}

func tap(target string) string { return `{"kind":"tapOn","target":` + target + `}` }

func TestRefusals(t *testing.T) {
	ok := oracle("ok", "visible", `{"text":"Done"}`)
	cases := []struct {
		name, trace string
		opts        Options
		want        []string
	}{
		{"point", traceJSON(stepJSON("a", tap(`{"point":"50%,40%"}`))), Options{},
			[]string{"inline.trace.json: step a: target.point", "Fahis does not tap coordinates"}},
		{"index", traceJSON(stepJSON("a", tap(`{"text":"Item","index":2}`))), Options{},
			[]string{"step a: target.index 2", "Fahis never picks the n-th of several matches"}},
		{"index in oracle", traceJSON(stepJSON("a", tap(`{"text":"Item"}`), oracle("o", "visible", `{"id":"x","index":1}`))), Options{},
			[]string{"step a: oracle o:", "Fahis never picks the n-th of several matches"}},
		{"at", traceJSON(stepJSON("a", `{"kind":"tapOn","target":{"text":"Field"},"at":"90%,50%"}`)), Options{},
			[]string{"step a: at \"90%,50%\"", "Fahis does not tap at an offset inside an element"}},
		{"longPressOn at", traceJSON(stepJSON("a", `{"kind":"longPressOn","target":{"text":"Field"},"at":"10%,50%"}`), stepJSON("e", `{"kind":"eraseText"}`)), Options{},
			[]string{"step a: at \"10%,50%\"", "Fahis does not tap at an offset inside an element"}},
		{"Escape", traceJSON(stepJSON("a", `{"kind":"pressKey","key":"Escape"}`)), Options{}, []string{"step a:", "has no Fahis key"}},
		{"Power", traceJSON(stepJSON("a", `{"kind":"pressKey","key":"Power"}`)), Options{}, []string{"has no Fahis key"}},
		{"Lock", traceJSON(stepJSON("a", `{"kind":"pressKey","key":"Lock"}`)), Options{}, []string{"has no Fahis key"}},
		{"Volume Up", traceJSON(stepJSON("a", `{"kind":"pressKey","key":"Volume Up"}`)), Options{}, []string{"has no Fahis key"}},
		{"Volume Down", traceJSON(stepJSON("a", `{"kind":"pressKey","key":"Volume Down"}`)), Options{}, []string{"has no Fahis key"}},
		{"Back on ios", traceJSON(stepJSON("a", `{"kind":"pressKey","key":"Back"}`)), both,
			[]string{"has no iOS equivalent; compile with --platform android"}},
		{"unbound inputText", traceJSON(stepJSON("a", `{"kind":"inputText","text":"x"}`)), Options{},
			[]string{"step a:", "needs a tapOn on the field before it"}},
		{"inputText after a swipe", traceJSON(stepJSON("t", tap(`{"text":"F"}`)), stepJSON("s", `{"kind":"swipe","direction":"UP"}`), stepJSON("a", `{"kind":"inputText","text":"x"}`)), Options{},
			[]string{"needs a tapOn on the field before it"}},
		{"unbound eraseText", traceJSON(stepJSON("a", `{"kind":"eraseText"}`)), Options{}, []string{"needs a tapOn on the field before it"}},
		{"secret in a selector", traceJSON(stepJSON("a", tap(`{"text":{"param":"PASSWORD"}}`))), Options{},
			[]string{"step a:", "a secret cannot be matched on screen"}},
		{"secret in a checkpoint", traceJSON(stepJSON("a", tap(`{"text":"F"}`), oracle("o", "visible", `{"text":{"param":"PASSWORD"}}`))), Options{},
			[]string{"step a: oracle o:", "a secret cannot be matched on screen"}},
		{"another app", traceJSON(stepJSON("a", `{"kind":"launchApp","appId":"com.other"}`, ok)), Options{},
			[]string{"step a:", "Fahis replays one app per test"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			art, err := compileInline(t, tc.trace, tc.opts)
			if err == nil {
				t.Fatalf("compiled:\n%s", art.YAML)
			}
			if art != nil {
				t.Error("an artifact comes back with the refusal")
			}
			if e, ok := errcode.As(err); !ok || e.Code != errcode.InvalidInput {
				t.Errorf("code of %v", err)
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("%q lacks %q", err, w)
				}
			}
		})
	}
	// An invariant that matches a secret is refused too.
	js := strings.Replace(traceJSON(stepJSON("a", tap(`{"text":"F"}`))), `"steps"`, `"invariants":[`+oracle("inv", "notVisible", `{"text":{"param":"PASSWORD"}}`)+`],"steps"`, 1)
	if _, err := compileInline(t, js, Options{}); err == nil || !strings.Contains(err.Error(), "invariant inv") || !strings.Contains(err.Error(), "a secret cannot be matched on screen") {
		t.Errorf("invariant: %v", err)
	}
}

func TestCompileRefusesUpstreamLongPressOffset(t *testing.T) {
	art, err := Compile(decodeFile(t, filepath.Join("testdata", "upstream", refusalFixture+".trace.json")), Options{})
	if err == nil {
		t.Fatalf("compiled:\n%s", art.YAML)
	}
	if e, ok := errcode.As(err); !ok || e.Code != errcode.InvalidInput {
		t.Errorf("code of %v", err)
	}
	for _, w := range []string{"step s3", "at ", "Fahis does not tap at an offset inside an element"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("%q lacks %q", err, w)
		}
	}
}

func TestBackOnAndroidIsFine(t *testing.T) {
	art, err := compileInline(t, traceJSON(stepJSON("a", `{"kind":"pressKey","key":"Back"}`, oracle("o", "visible", `{"text":"Done"}`))), Options{Platforms: []string{"android"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(art.YAML), "press_key:\n      key: \"back\"") {
		t.Errorf("\n%s", art.YAML)
	}
}

func TestEraseOffsetAndEditedTextSelector(t *testing.T) {
	refused := []struct {
		name  string
		steps []string
		want  []string
	}{
		{"offset inside the text", []string{
			stepJSON("a", `{"kind":"tapOn","target":{"text":"Field"},"at":"50%,50%"}`),
			stepJSON("b", `{"kind":"eraseText","characters":1}`, oracle("o", "visible", `{"text":"Done"}`)),
		}, []string{"step a", "cursor placed inside the text"}},
		{"text selector after an erase", []string{
			stepJSON("a", tap(`{"text":"abc"}`)),
			stepJSON("b", `{"kind":"eraseText","characters":1}`),
			stepJSON("c", `{"kind":"inputText","text":"x"}`, oracle("o", "visible", `{"text":"Done"}`)),
		}, []string{"step c", "step a finds the field by its text, which an earlier edit changed"}},
		{"text selector after an input", []string{
			stepJSON("a", tap(`{"text":"Name"}`)),
			stepJSON("b", `{"kind":"inputText","text":"x"}`),
			stepJSON("c", `{"kind":"inputText","text":"y"}`, oracle("o", "visible", `{"text":"Done"}`)),
		}, []string{"step c", "finds the field by its text"}},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			art, err := compileInline(t, traceJSON(tc.steps...), Options{})
			if err == nil {
				t.Fatalf("compiled:\n%s", art.YAML)
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("%q lacks %q", err, w)
				}
			}
		})
	}
	if _, err := compileInline(t, traceJSON(
		stepJSON("a", tap(`{"id":"f"}`)),
		stepJSON("b", `{"kind":"eraseText","characters":1}`),
		stepJSON("c", `{"kind":"inputText","text":"x"}`, oracle("o", "visible", `{"text":"Done"}`)),
	), Options{}); err != nil {
		t.Errorf("an id target edited twice: %v", err)
	}
}

func TestDiagnostics(t *testing.T) {
	art, err := compileInline(t, traceJSON(
		stepJSON("f", `{"kind":"tapOn","target":{"text":"Field"},"at":"90%,50%"}`),
		stepJSON("e", `{"kind":"eraseText","characters":3}`),
		stepJSON("w", `{"kind":"swipe","direction":"UP","from":"50%,80%","to":"50%,20%"}`, oracle("o", "visible", `{"text":"Done"}`)),
	), Options{})
	if err != nil {
		t.Fatal(err)
	}
	var codes []string
	for _, d := range art.Map.Diagnostics {
		codes = append(codes, d.StepID+":"+d.Code)
		if d.Message == "" {
			t.Errorf("%+v has no message", d)
		}
	}
	if strings.Join(codes, " ") != "f:tap_offset_dropped_before_erase w:swipe_start_not_kept" {
		t.Errorf("diagnostics %v", codes)
	}
	y := string(art.YAML)
	if strings.Contains(y, "90%") {
		t.Error("the tap offset is written")
	}
	if !strings.Contains(y, "erase_text:") || !strings.Contains(y, "chars: 3") {
		t.Errorf("erase_text missing:\n%s", y)
	}
	// no diagnostics: [] and not null
	art = compileFixture(t, "mat-tiny-todo-one-tasks.trace.json", Options{})
	if !strings.Contains(string(art.MapJSON), `"diagnostics": []`) {
		t.Error("diagnostics are not an empty list")
	}
}

func TestIDTargetSplit(t *testing.T) {
	js := traceJSON(
		stepJSON("a", tap(`{"id":"btn.add"}`)),
		stepJSON("b", `{"kind":"inputText","text":{"param":"USER"}}`),
		stepJSON("c", `{"kind":"scrollUntilVisible","target":{"id":"com.example.app:id/row"}}`),
		stepJSON("d", tap(`{"text":"Go"}`), oracle("seen", "visible", `{"id":"home"}`), oracle("gone", "notVisible", `{"id":"spinner"}`)),
	)
	art, err := compileInline(t, js, both)
	if err != nil {
		t.Fatal(err)
	}
	y := string(art.YAML)
	for _, want := range []string{
		`  - id: "s02-android"`, `  - id: "s02-ios"`,
		"    platforms: [\"android\"]\n    tap:", "    platforms: [\"ios\"]\n    tap:",
		`resourceIdRegex: "(?:[A-Za-z0-9._]+:id/)?btn\\.add"`, `accessibilityId: "btn.add"`,
		`  - id: "s03-android"`, `  - id: "s03-ios"`, // fill bound to the id target
		`resourceId: "com.example.app:id/row"`,
		`  - id: "s04-android"`, `  - id: "s04-ios"`,
		`  - id: "s05"`, // the label tap is not split
		`  - id: "s05-c1-android-wait"`, `  - id: "s05-c1-android"`, `  - id: "s05-c1-ios-wait"`, `  - id: "s05-c1-ios"`,
		`  - id: "s05-c2-android-wait"`, `  - id: "s05-c2-ios"`,
		`text: "${USER}"`, `kind: "absent"`,
	} {
		if !strings.Contains(y, want) {
			t.Errorf("missing %q in\n%s", want, y)
		}
	}
	order := []string{"s05-c1-android-wait", "s05-c1-android\"", "s05-c1-ios-wait", "s05-c1-ios\"", "s05-c2-android-wait"}
	last := -1
	for _, id := range order {
		at := strings.Index(y, `- id: "`+id)
		if at <= last {
			t.Errorf("%s is out of order", id)
		}
		last = at
	}
	// one platform: no split
	art, err = compileInline(t, js, Options{Platforms: []string{"android"}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(art.YAML), "-android") || strings.Contains(string(art.YAML), "accessibilityId") {
		t.Errorf("a single-platform compile is split:\n%s", art.YAML)
	}
	art, err = compileInline(t, js, Options{Platforms: []string{"ios"}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(art.YAML), "resourceId") || !strings.Contains(string(art.YAML), `accessibilityId: "btn.add"`) {
		t.Errorf("ios compile:\n%s", art.YAML)
	}
}

func TestScrollUntilVisibleDirections(t *testing.T) {
	for dir, want := range map[string]string{"UP": "down", "DOWN": "up", "LEFT": "right", "RIGHT": "left", "": "up"} {
		action := `{"kind":"scrollUntilVisible","target":{"text":"Row"}`
		if dir != "" {
			action += `,"direction":"` + dir + `"`
		}
		art, err := compileInline(t, traceJSON(stepJSON("a", action+"}", oracle("o", "visible", `{"text":"Row"}`))), Options{})
		if err != nil {
			t.Fatalf("%q: %v", dir, err)
		}
		if !strings.Contains(string(art.YAML), "swipe:\n      direction: \""+want+"\"\n      until:\n        selector:\n          label:") {
			t.Errorf("direction %q: want swipe %s\n%s", dir, want, art.YAML)
		}
	}
}

func TestSwipeDistance(t *testing.T) {
	for _, tc := range []struct{ dir, from, to, want string }{
		{"UP", "50%,80%", "50%,20%", "0.6"},
		{"UP", "50%,99%", "50%,98%", "0.1"},
		{"DOWN", "50%,10%", "50%,90%", "0.8"},
		{"DOWN", "50%,0%", "50%,100%", "0.9"},
		{"LEFT", "90%,50%", "30%,50%", "0.6"},
		{"RIGHT", "5%,50%", "47%,50%", "0.42"},
	} {
		if got := swipeDistance(tc.dir, tc.from, tc.to); got != tc.want {
			t.Errorf("%s %s→%s: %s, want %s", tc.dir, tc.from, tc.to, got, tc.want)
		}
	}
	art, err := compileInline(t, traceJSON(stepJSON("a", `{"kind":"swipe","direction":"UP","from":"50%,80%","to":"50%,20%"}`, oracle("o", "visible", `{"text":"x"}`))), Options{})
	if err != nil || !strings.Contains(string(art.YAML), "swipe:\n      direction: \"up\"\n      distance: 0.6\n") {
		t.Errorf("swipe step: %v\n%v", err, art)
	}
}

func TestNoOracleIsDraft(t *testing.T) {
	art, err := compileInline(t, traceJSON(stepJSON("a", tap(`{"text":"Go"}`))), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if art.HasOracle || art.Oracles != 0 {
		t.Errorf("HasOracle %v, Oracles %d", art.HasOracle, art.Oracles)
	}
	y := string(art.YAML)
	if !strings.Contains(y, "status: draft\n") || !strings.Contains(y, "# No oracle: Fahis replays only a test that checks something. Add checkpoints to the trace.\nschemaVersion: 1") {
		t.Errorf("\n%s", y)
	}
	art = compileFixture(t, "mat-tiny-todo-one-tasks.trace.json", Options{})
	if !art.HasOracle || art.Oracles != 6 || !strings.Contains(string(art.YAML), "status: validated\n") {
		t.Errorf("HasOracle %v Oracles %d", art.HasOracle, art.Oracles)
	}
}

func TestLiteralDollarBrace(t *testing.T) {
	art, err := compileInline(t, traceJSON(stepJSON("a", tap(`{"text":"Pay ${5}"}`), oracle("o", "visible", `{"text":"x"}`))), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(art.YAML), `value: "Pay $${5}"`) {
		t.Errorf("\n%s", art.YAML)
	}
}

func TestCompileMatchReachesLabelSelector(t *testing.T) {
	art := compileFixture(t, "mat-tiny-todo-one-tasks.trace.json", Options{Match: "nfc"})
	if !strings.Contains(string(art.YAML), "  match: \"nfc\"") {
		t.Fatalf("defaults.match is not nfc:\n%s", art.YAML)
	}
	test, err := testspec.Parse(art.YAML, art.Name+".fahis.yaml")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	var walk func([]testspec.Step)
	walk = func(steps []testspec.Step) {
		for _, s := range steps {
			if tg := s.Action.Target; tg != nil && tg.Selector != nil && tg.Selector.Label != nil {
				n++
				if m := tg.Selector.Label.Match; m != "nfc" {
					t.Errorf("step %s: label match = %q, want nfc", s.ID, m)
				}
			}
			if s.Block != nil {
				walk(s.Block.Steps)
			}
		}
	}
	walk(test.Steps)
	if n == 0 {
		t.Fatal("no label selector found in the compiled test")
	}
}

func TestParamNamesThatAreYAMLKeywords(t *testing.T) {
	js := strings.Replace(traceJSON(stepJSON("t", tap(`{"text":"Done"}`))), `"params":[{"name":"USER","secret":false},{"name":"PASSWORD","secret":true}]`,
		`"params":[{"name":"true","secret":false},{"name":"null","secret":true}]`, 1)
	art, err := compileInline(t, js, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testspec.Parse(art.YAML, "kw.fahis.yaml"); err != nil {
		t.Fatalf("the compiled YAML does not validate: %v\n%s", err, art.YAML)
	}
}
