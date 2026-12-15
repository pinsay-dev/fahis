package ecr

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

// oracleRef is one oracle as the trace lists it.
type oracleRef struct{ id, observed string }

// traceShape reads what the order check needs from a trace file: step ids, their checkpoints, the invariants.
func traceShape(t *testing.T, p string) (id string, steps []string, checkpoints map[string][]oracleRef, invariants []oracleRef) {
	t.Helper()
	var raw struct {
		ID         string `json:"id"`
		Invariants []struct {
			ID       string `json:"id"`
			Observed string `json:"observed"`
		} `json:"invariants"`
		Steps []struct {
			ID          string `json:"id"`
			Checkpoints []struct {
				ID       string `json:"id"`
				Observed string `json:"observed"`
			} `json:"checkpoints"`
		} `json:"steps"`
	}
	if err := json.Unmarshal(read(t, p), &raw); err != nil {
		t.Fatalf("%s: %v", p, err)
	}
	obs := func(s string) string {
		if s == "" {
			return "held"
		}
		return s
	}
	checkpoints = map[string][]oracleRef{}
	for _, s := range raw.Steps {
		steps = append(steps, s.ID)
		for _, c := range s.Checkpoints {
			checkpoints[s.ID] = append(checkpoints[s.ID], oracleRef{c.ID, obs(c.Observed)})
		}
	}
	for _, i := range raw.Invariants {
		invariants = append(invariants, oracleRef{i.ID, obs(i.Observed)})
	}
	return raw.ID, steps, checkpoints, invariants
}

// lineOf returns the 1-based line of the YAML step `- id: "<id>"` (quoted or not), or 0.
func lineOf(yml []byte, id string) int {
	re := regexp.MustCompile(`^\s*- id: "?` + regexp.QuoteMeta(id) + `"?\s*$`)
	for i, l := range strings.Split(string(yml), "\n") {
		if re.MatchString(l) {
			return i + 1
		}
	}
	return 0
}

// TestQAECRCompile — SPEC AC1–AC3, AC5–AC8 (compile side) and AC12 (docs): `fahis ecr compile` on upstream and
// inline traces, read back as YAML and map files.
func TestQAECRCompile(t *testing.T) {
	t.Run("mobile-agent-testers AC1 — upstream traces compile to Fahis tests that pass fahis validate --strict unedited", func(t *testing.T) {
		apps := []string{"com.example.tinytodo", "com.example.todo"}
		for _, name := range upstreamWithOracles {
			for _, platforms := range [][]string{nil, {"--platform", "android,ios"}} {
				c := compileOK(t, upstream(name), platforms...)
				id, _, _, _ := traceShape(t, upstream(name))
				if got, want := filepath.Base(c.yamlPath), id+".fahis.yaml"; got != want {
					t.Errorf("%s: wrote %s, want %s", name, got, want)
				}
				if c.doc["schemaVersion"] != 1 || c.doc["status"] != "validated" {
					t.Errorf("%s %v: schemaVersion %v status %v, want 1 validated", name, platforms, c.doc["schemaVersion"], c.doc["status"])
				}
				dir := project(t, apps, []string{"ECR_PARAM_PASSWORD", "ECR_PARAM_ACCOUNT_PASSWORD"})
				write(t, dir, "tests/"+filepath.Base(c.yamlPath), c.yaml)
				if r := fahis(t, dir, "validate", "--strict", "tests"); r.code != 0 {
					t.Errorf("%s %v: fahis validate --strict: %s\n%s", name, platforms, r, c.yaml)
				}
			}
		}
	})

	t.Run("mobile-agent-testers AC1 — malformed JSON, another schema, no steps, or a first step that is not launchApp are refused with INVALID_INPUT, exit 2, naming the file", func(t *testing.T) {
		mustRefuse(t, []byte(`{"schema": "ecr.trace/0", "id": "x", "steps": [`), nil, "qa.trace.json")
		other := small()
		b := bytes.Replace(other.json(t), []byte(`"ecr.trace/0"`), []byte(`"ecr.trace/1"`), 1)
		mustRefuse(t, b, nil, "qa.trace.json", "ecr.trace/1")
		empty := small()
		empty.steps = []obj{}
		mustRefuse(t, empty.json(t), nil, "qa.trace.json", "steps")
		first := small()
		first.steps = first.steps[1:]
		mustRefuse(t, first.json(t), nil, "qa.trace.json", "launchApp")
	})

	t.Run("mobile-agent-testers AC2 — the same trace and options compile to identical bytes; no clock or random value in the test", func(t *testing.T) {
		today := time.Now().UTC().Format("2006-01-02")
		reStamp := regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}`)
		reHash := regexp.MustCompile(`(?m)^# Trace hash: (sha256:[0-9a-f]{64})$`)
		for _, name := range upstreamWithOracles {
			for _, platforms := range [][]string{nil, {"--platform", "android,ios"}} {
				a, b := compileOK(t, upstream(name), platforms...), compileOK(t, upstream(name), platforms...)
				if !bytes.Equal(a.yaml, b.yaml) {
					t.Errorf("%s %v: two compiles gave different YAML", name, platforms)
				}
				ma, mb := read(t, strings.TrimSuffix(a.yamlPath, ".yaml")+".map.json"), read(t, strings.TrimSuffix(b.yamlPath, ".yaml")+".map.json")
				if !bytes.Equal(ma, mb) {
					t.Errorf("%s %v: two compiles gave different map files", name, platforms)
				}
				if bytes.Contains(a.yaml, []byte(today)) || reStamp.Match(a.yaml) {
					t.Errorf("%s: the compiled test holds a date or time:\n%s", name, a.yaml)
				}
				h := reHash.FindSubmatch(a.yaml)
				if h == nil || string(h[1]) != a.m.TraceHash {
					t.Errorf("%s: header trace hash %q, map traceHash %q", name, h, a.m.TraceHash)
				}
			}
		}
		// ECR's own hash of its fixture (the one in its compiled .flow.yaml at 96b41f0, PLAN D4).
		c := compileOK(t, upstream("ecr-tiny-todo-first-task.trace.json"))
		if want := "sha256:a1322fcaae9bbb7dd7a0b30604582ba1162bee30a6436440a630b14c915b25d9"; c.m.TraceHash != want {
			t.Errorf("trace hash %s, want ECR's %s", c.m.TraceHash, want)
		}
		// Compiling again into the same folder leaves identical files untouched (PLAN D6).
		dir := t.TempDir()
		trace := upstream("mat-tiny-todo-one-tasks.trace.json")
		if r := fahis(t, dir, "ecr", "compile", trace, "--out", dir); r.code != 0 {
			t.Fatal(r)
		}
		// Every output file gets a fixed time in the past; a rewrite would replace it with the current time.
		past := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
		before := map[string]time.Time{}
		for _, f := range files(t, dir) {
			p := filepath.Join(dir, f)
			if err := os.Chtimes(p, past, past); err != nil {
				t.Fatal(err)
			}
			st, err := os.Stat(p)
			if err != nil {
				t.Fatal(err)
			}
			if !st.ModTime().Equal(past) {
				t.Fatalf("%s: modification time %v after Chtimes, want %v", f, st.ModTime(), past)
			}
			before[f] = st.ModTime()
		}
		if len(before) == 0 {
			t.Fatal("the first compile wrote no file")
		}
		if r := fahis(t, dir, "ecr", "compile", trace, "--out", dir); r.code != 0 {
			t.Fatal(r)
		}
		for f, mt := range before {
			st, err := os.Stat(filepath.Join(dir, f))
			if err != nil {
				t.Fatal(err)
			}
			if !st.ModTime().Equal(mt) {
				t.Errorf("%s was written again with the same bytes (modified %v)", f, st.ModTime())
			}
		}
	})

	t.Run("mobile-agent-testers AC2 — the map file links every ECR step to its own non-overlapping line range and every compiled step to its ECR step", func(t *testing.T) {
		for _, name := range upstreamWithOracles {
			for _, platforms := range [][]string{nil, {"--platform", "android,ios"}} {
				c := compileOK(t, upstream(name), platforms...)
				id, steps, _, _ := traceShape(t, upstream(name))
				if c.m.Schema != "fahis.ecr.map/1" || c.m.Trace != id || c.m.Target != "fahis" || c.m.Path != filepath.Base(c.yamlPath) {
					t.Errorf("%s: map header %q %q %q %q", name, c.m.Schema, c.m.Trace, c.m.Target, c.m.Path)
				}
				lines := strings.Split(strings.TrimSuffix(string(c.yaml), "\n"), "\n")
				if len(c.m.SourceMap) != len(steps) {
					t.Fatalf("%s: %d source ranges for %d ECR steps", name, len(c.m.SourceMap), len(steps))
				}
				rangeOf := map[string][2]int{}
				prevEnd := 0
				for i, r := range c.m.SourceMap {
					if r.StepID != steps[i] {
						t.Errorf("%s: range %d is for %q, want %q (trace order)", name, i, r.StepID, steps[i])
					}
					if r.StartLine <= prevEnd || r.EndLine < r.StartLine || r.EndLine > len(lines) {
						t.Errorf("%s: range %+v overlaps the previous one (ends %d) or leaves the file (%d lines)", name, r, prevEnd, len(lines))
						continue
					}
					prevEnd = r.EndLine
					if l := strings.TrimSpace(lines[r.StartLine-1]); !strings.HasPrefix(l, "# ECR step "+r.StepID) {
						t.Errorf("%s: range of %s starts at line %d %q, want its `# ECR step` comment", name, r.StepID, r.StartLine, l)
					}
					rangeOf[r.StepID] = [2]int{r.StartLine, r.EndLine}
				}
				mapped := map[string]int{}
				for _, s := range c.m.Steps {
					mapped[s.FahisStepID]++
					ln := lineOf(c.yaml, s.FahisStepID)
					rg, ok := rangeOf[s.ECRStepID]
					if ln == 0 || !ok || ln < rg[0] || ln > rg[1] {
						t.Errorf("%s: compiled step %s (line %d) is not inside ECR step %s's range %v", name, s.FahisStepID, ln, s.ECRStepID, rg)
					}
				}
				for _, s := range c.steps {
					id, _ := s["id"].(string)
					if mapped[id] != 1 {
						t.Errorf("%s: compiled step %q is in the map %d times, want once", name, id, mapped[id])
					}
				}
				if len(c.m.Steps) != len(c.steps) {
					t.Errorf("%s: map lists %d steps, the YAML has %d", name, len(c.m.Steps), len(c.steps))
				}
			}
		}
	})

	t.Run("mobile-agent-testers AC3 — actions, checkpoints and invariants come out in trace order, none dropped, none invented", func(t *testing.T) {
		type unit struct{ kind, ecrStep, oracle string }
		for _, name := range upstreamWithOracles {
			c := compileOK(t, upstream(name))
			_, steps, cps, invs := traceShape(t, upstream(name))
			var want []unit
			for _, s := range steps {
				want = append(want, unit{"action", s, ""})
				for _, o := range cps[s] {
					want = append(want, unit{"checkpoint", s, o.id})
				}
				for _, o := range invs {
					want = append(want, unit{"invariant", s, o.id})
				}
			}
			// One ECR unit may compile to several Fahis steps (terminate + launch; wait + assert; per platform):
			// collapse runs of the same unit.
			// Walk the YAML in its own order and look each step up in the map by id.
			var got []unit
			for _, ys := range c.steps {
				id, _ := ys["id"].(string)
				s, ok := c.meta(id)
				if !ok {
					t.Errorf("%s: compiled step %q is not in the map", name, id)
					continue
				}
				u := unit{s.Kind, s.ECRStepID, s.OracleID}
				if len(got) == 0 || got[len(got)-1] != u {
					got = append(got, u)
				}
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s: compiled order\n%v\nwant\n%v", name, got, want)
			}
		}
	})

	t.Run("mobile-agent-testers AC3 — each ECR action maps to its Fahis step; text and input bind to the field tapped before", func(t *testing.T) {
		c := compileOK(t, upstream("mat-tiny-todo-one-tasks.trace.json"))
		ops := func(ecrStep string) []string {
			var out []string
			for _, s := range c.compiledFor(ecrStep, "action") {
				k, _ := op(s)
				out = append(out, k)
			}
			return out
		}
		if got := ops("open"); !reflect.DeepEqual(got, []string{"terminate", "launch"}) {
			t.Errorf("launchApp → %v, want [terminate launch]", got)
		}
		if l := c.compiledFor("open", "action"); len(l) == 2 {
			if _, b := op(l[1]); b["clearState"] != true {
				t.Errorf("launchApp clearState: true → launch %v, want clearState: true", b)
			}
		}
		tap := c.compiledFor("name-field", "action")
		fill := c.compiledFor("name", "action")
		if len(tap) != 1 || len(fill) != 1 {
			t.Fatalf("tapOn → %d steps, inputText → %d, want 1 each", len(tap), len(fill))
		}
		k, tb := op(tap[0])
		if k != "tap" || dig(tb, "target", "selector", "label", "value") != "Name" {
			t.Errorf("tapOn {text: Name} → %s %v, want tap on selector label.value Name", k, tb)
		}
		k, fb := op(fill[0])
		if k != "fill" || !reflect.DeepEqual(fb["target"], tb["target"]) || fb["text"] != "${NAME}" {
			t.Errorf("inputText {param: NAME} → %s %v, want fill on the tapped field's target with text ${NAME}", k, fb)
		}
		if got := ops("keyboard"); !reflect.DeepEqual(got, []string{"hide_keyboard"}) {
			t.Errorf("hideKeyboard → %v, want [hide_keyboard]", got)
		}
		oc := c.compiledFor("continue", "checkpoint")
		if len(oc) != 4 {
			t.Fatalf("two checkpoints → %d steps, want wait+assert each", len(oc))
		}
		for i, wantKind := range []string{"wait", "assert"} {
			k, b := op(oc[i])
			if k != wantKind || dig(b, "predicate", "kind") != "exists" || dig(b, "predicate", "selector", "label", "value") != "4 tasks" ||
				dig(b, "predicate", "selector", "state", "visible") != true {
				t.Errorf("visible {text: 4 tasks} step %d → %s %v, want %s exists label 4 tasks visible", i, k, b, wantKind)
			}
		}
		for _, s := range c.compiledFor("continue", "invariant") {
			if _, b := op(s); dig(b, "predicate", "kind") != "absent" || dig(b, "predicate", "selector", "label", "value") != "Something went wrong" {
				t.Errorf("invariant notVisible → %v, want absent label Something went wrong", b)
			}
		}

		// The rest of the mobile vocabulary, inline (Android only).
		x := tr{platform: "android", steps: []obj{
			step("open", launch("com.example.tinytodo"), visible("home", "Tasks")),
			step("hold", obj{"kind": "longPressOn", "target": obj{"text": "Buy milk"}}),
			step("swipe", obj{"kind": "swipe", "direction": "LEFT"}),
			step("scroll-default", obj{"kind": "scrollUntilVisible", "target": obj{"text": "Done"}}),
			step("scroll-up", obj{"kind": "scrollUntilVisible", "target": obj{"text": "Done"}, "direction": "UP"}),
			step("scroll-down", obj{"kind": "scrollUntilVisible", "target": obj{"text": "Done"}, "direction": "DOWN"}),
			step("scroll-left", obj{"kind": "scrollUntilVisible", "target": obj{"text": "Done"}, "direction": "LEFT"}),
			step("scroll-right", obj{"kind": "scrollUntilVisible", "target": obj{"text": "Done"}, "direction": "RIGHT"}),
			step("field", tapID("title_field")),
			step("erase", obj{"kind": "eraseText", "characters": 3}),
			step("enter", key("Enter")),
			step("backspace", key("Backspace")),
			step("home", key("Home")),
			step("back", key("Back")),
			step("tab", key("Tab")),
			step("kb", obj{"kind": "hideKeyboard"}),
		}}
		p := write(t, t.TempDir(), "vocab.trace.json", x.json(t))
		v := compileOK(t, p)
		check := func(ecrStep, wantOp string, path []string, want any) {
			t.Helper()
			l := v.compiledFor(ecrStep, "action")
			if len(l) != 1 {
				t.Errorf("%s → %d steps, want 1", ecrStep, len(l))
				return
			}
			k, b := op(l[0])
			if k != wantOp || (path != nil && !reflect.DeepEqual(dig(b, path...), want)) {
				t.Errorf("%s → %s %v, want %s with %v = %v", ecrStep, k, b, wantOp, path, want)
			}
		}
		check("hold", "long_press", []string{"target", "selector", "label", "value"}, "Buy milk")
		check("swipe", "swipe", []string{"direction"}, "left")
		for ecrStep, dir := range map[string]string{"scroll-default": "up", "scroll-up": "down", "scroll-down": "up", "scroll-left": "right", "scroll-right": "left"} {
			check(ecrStep, "swipe", []string{"direction"}, dir)
			check(ecrStep, "swipe", []string{"until", "selector", "label", "value"}, "Done")
		}
		check("field", "tap", []string{"target", "selector", "resourceIdRegex"}, `(?:[A-Za-z0-9._]+:id/)?title_field`)
		check("erase", "erase_text", []string{"chars"}, 3)
		if f, e := v.compiledFor("field", "action"), v.compiledFor("erase", "action"); len(f) == 1 && len(e) == 1 {
			_, fb := op(f[0])
			_, eb := op(e[0])
			if !reflect.DeepEqual(fb["target"], eb["target"]) {
				t.Errorf("eraseText target %v, want the tapped field's %v", eb["target"], fb["target"])
			}
		}
		for ecrStep, k := range map[string]string{"enter": "enter", "backspace": "backspace", "home": "home", "back": "back", "tab": "tab"} {
			check(ecrStep, "press_key", []string{"key"}, k)
		}
		check("kb", "hide_keyboard", nil, nil)
	})

	t.Run("mobile-agent-testers AC3 — --platform android,ios with app overrides; an id target compiles once per platform", func(t *testing.T) {
		x := small()
		x.platform = ""
		x.steps = append(x.steps, step("save", tapID("save_button")))
		p := write(t, t.TempDir(), "both.trace.json", x.json(t))
		c := compileOK(t, p, "--platform", "android,ios", "--app-android", "com.example.tinytodo", "--app-ios", "com.example.TinyTodo")
		if got := fmt.Sprint(c.doc["platforms"]); got != "[android ios]" {
			t.Errorf("platforms %s, want [android ios]", got)
		}
		if dig(c.doc, "app", "android") != "com.example.tinytodo" || dig(c.doc, "app", "ios") != "com.example.TinyTodo" {
			t.Errorf("app %v, want the two overrides", c.doc["app"])
		}
		l := c.compiledFor("save", "action")
		if len(l) != 2 {
			t.Fatalf("tapOn {id} for two platforms → %d steps, want 2", len(l))
		}
		if fmt.Sprint(l[0]["platforms"]) != "[android]" || dig(l[0], "tap", "target", "selector", "resourceIdRegex") == nil {
			t.Errorf("first: %v, want platforms [android] with resourceIdRegex", l[0])
		}
		if fmt.Sprint(l[1]["platforms"]) != "[ios]" || dig(l[1], "tap", "target", "selector", "accessibilityId") != "save_button" {
			t.Errorf("second: %v, want platforms [ios] with accessibilityId save_button", l[1])
		}
		// A trace with no platform compiles for both by default.
		d := compileOK(t, p)
		if got := fmt.Sprint(d.doc["platforms"]); got != "[android ios]" {
			t.Errorf("no persona platform: platforms %s, want [android ios]", got)
		}
	})

	t.Run("mobile-agent-testers AC3 — inputText with no field tapped before, and Back on iOS, are refused naming the step", func(t *testing.T) {
		x := small()
		x.steps = []obj{step("open", launch("com.example.tinytodo"), visible("home", "Tasks")), step("typing", input("x"))}
		mustRefuse(t, x.json(t), nil, "typing", "needs a tapOn on the field before it")
		b := small()
		b.platform = ""
		b.steps = append(b.steps, step("go-back", key("Back")))
		mustRefuse(t, b.json(t), nil, "go-back", "has no iOS equivalent")
		p := write(t, t.TempDir(), "back.trace.json", b.json(t))
		compileOK(t, p, "--platform", "android")
	})

	t.Run("mobile-agent-testers AC4 — a check recorded as failed is still asserted, as is, and marked as a known bug", func(t *testing.T) {
		c := compileOK(t, upstream("mat-tiny-todo-one-tasks.trace.json"))
		var failed []string
		for _, s := range c.m.Steps {
			if s.OracleID == "" {
				if s.Observed != "" {
					t.Errorf("action %s carries observed %q", s.FahisStepID, s.Observed)
				}
				continue
			}
			if s.Observed == "failed" {
				failed = append(failed, s.FahisStepID)
				if s.OracleID != "counter-singular" || s.ECRStepID != "search" {
					t.Errorf("observed failed on %s/%s, want search/counter-singular", s.ECRStepID, s.OracleID)
				}
			} else if s.Observed != "held" && s.Observed != "" {
				// the map copies observed as the trace records it; upstream leaves it out on oracles that held
				t.Errorf("%s: observed %q, want held or not recorded", s.FahisStepID, s.Observed)
			}
		}
		if len(failed) != 2 {
			t.Fatalf("counter-singular compiled to %v, want a wait and an assert", failed)
		}
		for i, id := range failed {
			k, b := op(c.stepByID(id))
			if k != []string{"wait", "assert"}[i] || dig(b, "predicate", "kind") != "exists" || dig(b, "predicate", "selector", "label", "value") != "1 task" {
				t.Errorf("%s: %s %v, want the oracle as recorded (exists 1 task), never inverted", id, k, b)
			}
			if s := c.stepByID(id); s["optional"] == true || s["skipIfAbsent"] != nil {
				t.Errorf("%s is optional or skippable", id)
			}
		}
		ln := lineOf(c.yaml, failed[0])
		lines := strings.Split(string(c.yaml), "\n")
		seen := false
		for i := ln - 2; i >= 0 && i > ln-6; i-- {
			if strings.Contains(lines[i], "# Known bug") {
				seen = true
			}
		}
		if !seen {
			t.Errorf("no `# Known bug` comment just before %s", failed[0])
		}
	})

	t.Run("mobile-agent-testers AC5 — non-secret params become variables, secret params only secret references; the value never appears", func(t *testing.T) {
		dir := t.TempDir()
		r := fahis(t, dir, "ecr", "compile", upstream("mat-tiny-todo-one-tasks.trace.json"), "--out", dir)
		if r.code != 0 {
			t.Fatal(r)
		}
		c := readCompiled(t, filepath.Join(dir, "tiny-todo-one-tasks.fahis.yaml"))
		if !reflect.DeepEqual(c.doc["variables"], map[string]any{"NAME": "", "EMAIL": ""}) {
			t.Errorf("variables %v, want NAME and EMAIL, empty", c.doc["variables"])
		}
		if !reflect.DeepEqual(c.doc["secrets"], map[string]any{"PASSWORD": "ECR_PARAM_PASSWORD"}) {
			t.Errorf("secrets %v, want PASSWORD: ECR_PARAM_PASSWORD", c.doc["secrets"])
		}
		pw := c.compiledFor("password", "action")
		if len(pw) != 1 {
			t.Fatalf("inputText {param: PASSWORD} → %d steps", len(pw))
		}
		if k, b := op(pw[0]); k != "fill" || b["secret"] != "PASSWORD" || b["text"] != nil {
			t.Errorf("secret input → %s %v, want fill with secret: PASSWORD and no text", k, b)
		}
		for _, f := range files(t, dir) {
			if bytes.Contains(read(t, filepath.Join(dir, f)), []byte(secretValue)) {
				t.Errorf("%s holds the secret value", f)
			}
		}
		if strings.Contains(r.all(), secretValue) {
			t.Error("compile output holds the secret value")
		}
		// A secret can never be matched on screen.
		x := small()
		x.params = []obj{{"name": "PASSWORD", "secret": true}}
		x.steps = append(x.steps, step("see", tapText("x"), obj{"id": "pw-shown", "check": obj{"kind": "visible", "target": obj{"text": obj{"param": "PASSWORD"}}}}))
		mustRefuse(t, x.json(t), nil, "pw-shown", "a secret cannot be matched on screen")
	})

	t.Run("mobile-agent-testers AC6 — coordinates, the n-th match, offsets and keys Fahis has no equivalent for are refused naming the step and field; nothing is written", func(t *testing.T) {
		base := func(s obj) []byte {
			x := small()
			x.steps = append(x.steps, s)
			return x.json(t)
		}
		mustRefuse(t, base(step("poke", obj{"kind": "tapOn", "target": obj{"point": "50%,40%"}})), nil, "poke", "point", "Fahis does not tap coordinates")
		mustRefuse(t, base(step("second", obj{"kind": "tapOn", "target": obj{"text": "Delete", "index": 1}})), nil, "second", "index", "Fahis never picks the n-th of several matches")
		mustRefuse(t, base(step("corner", obj{"kind": "tapOn", "target": obj{"text": "Delete"}, "at": "90%,50%"})), nil, "corner", "at", "Fahis does not tap at an offset inside an element")
		for _, k := range []string{"Escape", "Power", "Lock", "Volume Up", "Volume Down"} {
			mustRefuse(t, base(step("key", key(k))), []string{"--platform", "android"}, "key", k, "has no Fahis key")
		}
		mustRefuse(t, base(step("check", tapText("x"), obj{"id": "nth-shown", "check": obj{"kind": "visible", "target": obj{"text": "Row", "index": 2}}})), nil, "nth-shown", "index")
		// ECR's own example trace: a long press at an offset inside the element (step s3).
		mustRefuse(t, read(t, upstream("ecr-anna-renames-an-item-mobile.trace.json")), nil, "s3", "at")
	})

	t.Run("mobile-agent-testers AC6 — what Fahis keeps with a change is compiled with a note naming the step: an offset tap before eraseText, a swipe's start point", func(t *testing.T) {
		x := small()
		x.steps = append(x.steps,
			step("field-end", obj{"kind": "tapOn", "target": obj{"id": "title_field"}, "at": "97%,50%"}),
			step("erase", obj{"kind": "eraseText", "characters": 5}),
			step("flick", obj{"kind": "swipe", "direction": "UP", "from": "50%,80%", "to": "50%,20%"}),
		)
		dir := t.TempDir()
		p := write(t, dir, "notes.trace.json", x.json(t))
		r := fahis(t, dir, "ecr", "compile", p, "--out", dir)
		if r.code != 0 {
			t.Fatal(r)
		}
		for _, w := range []string{"note: step field-end:", "note: step flick:"} {
			if !strings.Contains(r.stdout, w) {
				t.Errorf("no %q line:\n%s", w, r)
			}
		}
		c := readCompiled(t, filepath.Join(dir, "qa-trace.fahis.yaml"))
		codes := map[string]string{}
		for _, d := range c.m.Diagnostics {
			codes[d.StepID] = d.Code
		}
		if codes["field-end"] != "tap_offset_dropped_before_erase" || codes["flick"] != "swipe_start_not_kept" {
			t.Errorf("diagnostics %v", c.m.Diagnostics)
		}
		if l := c.compiledFor("flick", "action"); len(l) != 1 || fmt.Sprint(dig(l[0], "swipe", "distance")) != "0.6" {
			t.Errorf("swipe 80%%→20%% → %v, want distance 0.6", l)
		}
	})

	t.Run("mobile-agent-testers AC6 — several traces in one command: each is compiled or refused, the exit is the worst", func(t *testing.T) {
		dir := t.TempDir()
		good := write(t, dir, "good.trace.json", small().json(t))
		bad := small()
		bad.id = "bad"
		bad.steps = append(bad.steps, step("poke", obj{"kind": "tapOn", "target": obj{"point": "1%,1%"}}))
		badP := write(t, dir, "bad.trace.json", bad.json(t))
		out := filepath.Join(dir, "out")
		r := fahis(t, dir, "ecr", "compile", good, badP, "--out", out)
		if r.code != 2 {
			t.Errorf("exit %d, want 2: %s", r.code, r)
		}
		if got := files(t, out); !reflect.DeepEqual(got, []string{"qa-trace.fahis.map.json", "qa-trace.fahis.yaml"}) {
			t.Errorf("wrote %v, want only the good trace's two files", got)
		}
	})

	t.Run("mobile-agent-testers AC7 — an Arabic persona compiles with match ar and the Arabic text byte for byte; --match exact and --locale are kept", func(t *testing.T) {
		x := tr{locale: "ar-SA", platform: "android", steps: []obj{
			step("open", launch("dev.pinsay.fahis.demo.nativeapp"), visible("login-shown", "تسجيل الدخول")),
			step("user-field", tapID("username")),
			step("user", input("مستخدمٌ تجريبيّ")),
			step("go", tapText("دخول"), visible("welcome", "مرحبًا")),
		}}
		p := write(t, t.TempDir(), "ar.trace.json", x.json(t))
		c := compileOK(t, p)
		if dig(c.doc, "defaults", "match") != "ar" {
			t.Errorf("ar-SA persona: defaults.match %v, want ar", dig(c.doc, "defaults", "match"))
		}
		for _, s := range []string{"تسجيل الدخول", "مستخدمٌ تجريبيّ", "دخول", "مرحبًا"} {
			if !bytes.Contains(c.yaml, []byte(s)) {
				t.Errorf("%q is not in the compiled test as written", s)
			}
		}
		if bytes.Contains(c.yaml, []byte(`\u06`)) {
			t.Error("Arabic text is \\u-escaped in the compiled test")
		}
		if dig(c.doc, "setup", "locale") != nil {
			t.Errorf("setup.locale %v without --locale (never inferred)", dig(c.doc, "setup", "locale"))
		}
		if e := compileOK(t, p, "--match", "exact"); dig(e.doc, "defaults", "match") != "exact" {
			t.Errorf("--match exact: %v", dig(e.doc, "defaults", "match"))
		}
		if l := compileOK(t, p, "--locale", "ar-SA"); dig(l.doc, "setup", "locale") != "ar-SA" {
			t.Errorf("--locale ar-SA: setup.locale %v", dig(l.doc, "setup", "locale"))
		}
		x.locale = "ar"
		if a := compileOK(t, write(t, t.TempDir(), "ar2.trace.json", x.json(t))); dig(a.doc, "defaults", "match") != "ar" {
			t.Errorf("locale ar: match %v, want ar", dig(a.doc, "defaults", "match"))
		}
		if en := compileOK(t, upstream("mat-tiny-todo-first-task.trace.json")); dig(en.doc, "defaults", "match") != "exact" {
			t.Errorf("en-GB persona: match %v, want exact", dig(en.doc, "defaults", "match"))
		}
		mustRefuse(t, x.json(t), []string{"--match", "fuzzy"}, "match")
	})

	t.Run("mobile-agent-testers AC8 — no model SDK in the binary; compile works with no keys and no network", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "go", "list", "-deps", "./cmd/fahis")
		cmd.Dir = repoRoot()
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("go list -deps: %v", err)
		}
		reModel := regexp.MustCompile(`(?i)anthropic|openai|genai|generativeai|langchain|cohere|mistral|ollama`)
		for _, p := range strings.Fields(string(out)) {
			if reModel.MatchString(p) {
				t.Errorf("the fahis binary imports %s", p)
			}
		}
		dir := t.TempDir()
		// Any network call would go to a closed port and fail.
		r := fahisIn(t, dir, []string{"HTTP_PROXY=http://127.0.0.1:9", "HTTPS_PROXY=http://127.0.0.1:9", "ALL_PROXY=http://127.0.0.1:9", "NO_PROXY="},
			"ecr", "compile", upstream("mat-tiny-todo-one-tasks.trace.json"), "--out", dir)
		if r.code != 0 {
			t.Errorf("compile with no keys and no network: %s", r)
		}
	})

	t.Run("mobile-agent-testers AC12 — fahis docs ecr-replay in English and Arabic; linked from both indexes and both cli.md; CHANGELOG records the additions", func(t *testing.T) {
		dir := t.TempDir()
		en := fahis(t, dir, "docs", "ecr-replay", "--lang", "en")
		ar := fahis(t, dir, "docs", "ecr-replay", "--lang", "ar")
		for lang, r := range map[string]result{"en": en, "ar": ar} {
			if r.code != 0 || !strings.Contains(r.stdout, "fahis ecr compile") || !strings.Contains(r.stdout, "fahis ecr replay") {
				t.Errorf("fahis docs ecr-replay --lang %s: %s", lang, r)
			}
		}
		if !regexp.MustCompile(`\p{Arabic}{3,}`).MatchString(ar.stdout) || ar.stdout == en.stdout {
			t.Error("the Arabic topic is not Arabic")
		}
		root := repoRoot()
		for _, lang := range []string{"en", "ar"} {
			idx, _ := os.ReadFile(filepath.Join(root, "docs", lang, "index.md"))
			if !bytes.Contains(idx, []byte("ecr-replay.md")) {
				t.Errorf("docs/%s/index.md does not link ecr-replay.md", lang)
			}
			cli, _ := os.ReadFile(filepath.Join(root, "docs", lang, "cli.md"))
			for _, w := range []string{"fahis ecr compile", "fahis ecr replay"} {
				if !bytes.Contains(cli, []byte(w)) {
					t.Errorf("docs/%s/cli.md has no %q", lang, w)
				}
			}
		}
		for _, f := range []string{"CHANGELOG.en.md", "CHANGELOG.md"} {
			b, _ := os.ReadFile(filepath.Join(root, f))
			s := string(b)
			// The additions sit in the newest section above 0.1.8, whatever it is
			// called when the test runs (`## Unreleased` or the release that shipped them).
			i := strings.Index(s, "\n## ")
			j := strings.Index(s, "\n## 0.1.8")
			if i < 0 || j <= i {
				t.Errorf("%s: no section above `## 0.1.8`", f)
				continue
			}
			un := s[i:j]
			for _, w := range []string{"ecr", "label", "hide_keyboard", "clear_state"} {
				if !strings.Contains(strings.ToLower(un), w) {
					t.Errorf("%s: the section(s) above 0.1.8 do not mention %q", f, w)
				}
			}
		}
	})
}
