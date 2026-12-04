package testspec

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

const t306Head = "schemaVersion: 1\nname: T\nstatus: validated\nplatforms: [android, ios]\napp:\n  android: com.example.app\n  ios: com.example.app\n"
const t306Assert = "  - id: z\n    assert:\n      predicate: {kind: exists, selector: {accessibilityId: x}}\n"

func t306Flow(name string, params, steps string) string {
	return "schemaVersion: 1\nkind: flow\nname: " + name + "\n" + params + "steps:\n" + steps
}

// t306Parse writes files (path -> content) under a temp dir and parses main.fahis.yaml (root "" = its folder).
func t306Parse(t *testing.T, main string, files map[string]string) (*Test, error) {
	t.Helper()
	dir := t.TempDir()
	files["main.fahis.yaml"] = main
	for name, c := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return ParseFile(filepath.Join(dir, "main.fahis.yaml"), "")
}

func t306Bad(t *testing.T, main string, files map[string]string, want string) {
	t.Helper()
	_, err := t306Parse(t, main, files)
	if err == nil || errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v, want INVALID_INPUT containing %q", err, want)
	}
}

func t306Ok(t *testing.T, main string, files map[string]string) *Test {
	t.Helper()
	test, err := t306Parse(t, main, files)
	if err != nil {
		t.Fatal(err)
	}
	return test
}

// Rule 1: exactly one of an action key, run_flow, repeat, copy_text; none in finally; ids.
func TestT306StepKinds(t *testing.T) {
	tap := "tap: {target: {selector: {accessibilityId: a}}}"
	cases := map[string]struct{ steps, want string }{
		"two kinds":         {"  - id: a\n    " + tap + "\n    repeat: {times: 1, steps: [{id: b, " + tap + "}]}\n", "exactly one action field"},
		"run_flow and copy": {"  - id: a\n    run_flow: {steps: [{id: b, " + tap + "}]}\n    copy_text: {target: {selector: {accessibilityId: a}}, from: text, into: c}\n", "exactly one action field"},
		"id with slash":     {"  - id: \"a/b\"\n    " + tap + "\n", "step id"},
		"id with bracket":   {"  - id: \"a[1]\"\n    " + tap + "\n", "step id"},
		"id with bracket 2": {"  - id: \"a]\"\n    " + tap + "\n", "step id"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t306Bad(t, t306Head+"captures: [c]\nsteps:\n"+c.steps+t306Assert, map[string]string{}, c.want)
		})
	}
	t.Run("finally", func(t *testing.T) {
		for _, f := range []string{
			"  - id: f\n    repeat: {times: 1, steps: [{id: b, terminate: {}}]}\n",
			"  - id: f\n    run_flow: {steps: [{id: b, terminate: {}}]}\n",
			"  - id: f\n    copy_text: {target: {selector: {accessibilityId: a}}, from: text, into: c}\n",
		} {
			t306Bad(t, t306Head+"captures: [c]\nsteps:\n"+t306Assert+"finally:\n"+f, map[string]string{}, "finally step")
		}
	})
	t.Run("sibling ids only", func(t *testing.T) {
		// The same id in two different lists is fine; in one list it is not.
		inner := func(id string) string {
			return "  - id: blk\n    repeat: {times: 2, steps: [{id: " + id + ", " + tap + "}]}\n"
		}
		t306Ok(t, t306Head+"steps:\n  - id: s\n    "+tap+"\n"+strings.Replace(inner("s"), "blk", "blk1", 1)+strings.Replace(inner("s"), "blk", "blk2", 1)+t306Assert, map[string]string{})
		t306Bad(t, t306Head+"steps:\n  - id: blk\n    repeat: {times: 2, steps: [{id: s, "+tap+"}, {id: s, "+tap+"}]}\n"+t306Assert, map[string]string{}, "duplicate step id")
	})
}

// Rule 2: run_flow shape.
func TestT306RunFlowShape(t *testing.T) {
	step := "{id: b, tap: {target: {selector: {accessibilityId: a}}}}"
	flow := t306Flow("F", "params:\n  need: {}\n  opt: {default: d}\n", "  - id: x\n    tap: {target: {selector: {accessibilityId: a}}}\n")
	files := func() map[string]string { return map[string]string{"f.fahis-flow.yaml": flow} }
	cases := map[string]struct{ rf, want string }{
		"neither":         {"{}", "exactly one of file or steps"},
		"both":            {"{file: f.fahis-flow.yaml, steps: [" + step + "]}", "exactly one of file or steps"},
		"params inline":   {"{steps: [" + step + "], params: {a: b}}", "only allowed with file"},
		"missing param":   {"{file: f.fahis-flow.yaml}", "needs param \"need\""},
		"unknown param":   {"{file: f.fahis-flow.yaml, params: {need: a, nope: b}}", "no param \"nope\""},
		"when two":        {"{steps: [" + step + "], when: {platform: [ios], visible: {resourceId: r}}}", "exactly one of"},
		"when none":       {"{steps: [" + step + "], when: {}}", "exactly one of"},
		"when platform":   {"{steps: [" + step + "], when: {platform: [tvos]}}", "not declared"},
		"empty steps":     {"{steps: []}", "must not be empty"},
		"bad suffix":      {"{file: f.yaml, params: {need: a}}", ".fahis-flow.yaml"},
		"test as flow":    {"{file: other.fahis.yaml}", ".fahis-flow.yaml"},
		"absolute":        {"{file: /etc/x.fahis-flow.yaml}", "relative"},
		"missing file":    {"{file: nope.fahis-flow.yaml}", "cannot open"},
		"escapes the dir": {"{file: ../x.fahis-flow.yaml}", "outside the project folder"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t306Bad(t, t306Head+"steps:\n  - id: r\n    run_flow: "+c.rf+"\n"+t306Assert, files(), c.want)
		})
	}
	t.Run("from bytes", func(t *testing.T) {
		_, err := Parse([]byte(t306Head+"steps:\n  - id: r\n    run_flow: {file: f.fahis-flow.yaml}\n"+t306Assert), "x")
		if err == nil || errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "run_flow.file needs a test file path") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("defaults and passed params", func(t *testing.T) {
		test := t306Ok(t, t306Head+"steps:\n  - id: r\n    run_flow: {file: f.fahis-flow.yaml, params: {need: n}}\n"+t306Assert, files())
		b := test.Steps[0].Block
		if b.FlowFile != "f.fahis-flow.yaml" || b.FlowName != "F" || len(b.Steps) != 1 {
			t.Fatalf("block = %+v", b)
		}
	})
}

// Rule 3: flow file paths, suffix, cycles, file count, depth.
func TestT306FlowFiles(t *testing.T) {
	tap := "  - id: x\n    tap: {target: {selector: {accessibilityId: a}}}\n"
	call := func(file string) string { return "  - id: c\n    run_flow: {file: " + file + "}\n" }
	t.Run("relative to the calling file and nested", func(t *testing.T) {
		test := t306Ok(t, t306Head+"steps:\n"+call("sub/a.fahis-flow.yaml")+t306Assert, map[string]string{
			"sub/a.fahis-flow.yaml":        t306Flow("A", "", call("deeper/b.fahis-flow.yaml")),
			"sub/deeper/b.fahis-flow.yaml": t306Flow("B", "", call("../c.fahis-flow.yml")),
			"sub/c.fahis-flow.yml":         t306Flow("C", "", tap),
		})
		c := test.Steps[0].Block.Steps[0].Block.Steps[0].Block
		if c.FlowFile != "sub/c.fahis-flow.yml" || c.Steps[0].ID != "x" {
			t.Fatalf("inner flow = %+v", c)
		}
	})
	t.Run("cycle", func(t *testing.T) {
		t306Bad(t, t306Head+"steps:\n"+call("a.fahis-flow.yaml")+t306Assert, map[string]string{
			"a.fahis-flow.yaml": t306Flow("A", "", call("b.fahis-flow.yaml")),
			"b.fahis-flow.yaml": t306Flow("B", "", call("a.fahis-flow.yaml")),
		}, "a.fahis-flow.yaml -> b.fahis-flow.yaml -> a.fahis-flow.yaml")
	})
	t.Run("self cycle", func(t *testing.T) {
		t306Bad(t, t306Head+"steps:\n"+call("a.fahis-flow.yaml")+t306Assert, map[string]string{
			"a.fahis-flow.yaml": t306Flow("A", "", call("a.fahis-flow.yaml")),
		}, "cycle")
	})
	t.Run("same flow twice is not a cycle", func(t *testing.T) {
		t306Ok(t, t306Head+"steps:\n"+call("a.fahis-flow.yaml")+strings.Replace(call("a.fahis-flow.yaml"), "id: c", "id: d", 1)+t306Assert, map[string]string{
			"a.fahis-flow.yaml": t306Flow("A", "", tap),
		})
	})
	t.Run("symlink escape", func(t *testing.T) {
		outside := t.TempDir()
		if err := os.WriteFile(filepath.Join(outside, "evil.fahis-flow.yaml"), []byte(t306Flow("E", "", tap)), 0o644); err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
			t.Skip("symlinks unavailable")
		}
		main := filepath.Join(dir, "main.fahis.yaml")
		if err := os.WriteFile(main, []byte(t306Head+"steps:\n"+call("link/evil.fahis-flow.yaml")+t306Assert), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := ParseFile(main, "")
		if err == nil || errcode.CodeOf(err) != errcode.InvalidInput {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("root wider than the test folder", func(t *testing.T) {
		dir := t.TempDir()
		for name, c := range map[string]string{"shared/s.fahis-flow.yaml": t306Flow("S", "", tap),
			"tests/main.fahis.yaml": t306Head + "steps:\n" + call("../shared/s.fahis-flow.yaml") + t306Assert} {
			p := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		main := filepath.Join(dir, "tests", "main.fahis.yaml")
		if _, err := ParseFile(main, ""); err == nil {
			t.Fatal("default root (the test's folder) must refuse ../shared")
		}
		test, err := ParseFile(main, dir)
		if err != nil || test.Root != dir {
			t.Fatalf("root %s: %v", dir, err)
		}
	})
	t.Run("too many files", func(t *testing.T) {
		files := map[string]string{}
		var calls strings.Builder
		for i := 0; i <= MaxFlowFiles; i++ {
			files[fmt.Sprintf("f%d.fahis-flow.yaml", i)] = t306Flow("F", "", tap)
			fmt.Fprintf(&calls, "  - id: c%d\n    run_flow: {file: f%d.fahis-flow.yaml}\n", i, i)
		}
		t306Bad(t, t306Head+"steps:\n"+calls.String()+t306Assert, files, "more than 100 flow files")
	})
	t.Run("flow file strictness", func(t *testing.T) {
		for name, body := range map[string]string{
			"kind":     "schemaVersion: 1\nkind: test\nname: F\nsteps:\n" + tap,
			"version":  "schemaVersion: 2\nkind: flow\nname: F\nsteps:\n" + tap,
			"name":     "schemaVersion: 1\nkind: flow\nsteps:\n" + tap,
			"unknown":  t306Flow("F", "", tap) + "extra: 1\n",
			"alias":    "schemaVersion: 1\nkind: flow\nname: &a F\nsteps:\n" + tap,
			"nosteps":  "schemaVersion: 1\nkind: flow\nname: F\n",
			"dupkey":   t306Flow("F", "", tap) + "name: G\n",
			"badparam": t306Flow("F", "params:\n  \"a b\": {}\n", tap),
		} {
			t.Run(name, func(t *testing.T) {
				t306Bad(t, t306Head+"steps:\n"+call("f.fahis-flow.yaml")+t306Assert, map[string]string{"f.fahis-flow.yaml": body}, "f.fahis-flow.yaml")
			})
		}
	})
	t.Run("nesting depth", func(t *testing.T) {
		nest := func(n int) string {
			s := "{id: leaf, tap: {target: {selector: {accessibilityId: a}}}}"
			for i := 0; i < n; i++ {
				s = fmt.Sprintf("{id: b%d, repeat: {times: 1, steps: [%s]}}", i, s)
			}
			return "  - " + strings.TrimPrefix(strings.TrimSuffix(s, ""), "") + "\n"
		}
		t306Ok(t, t306Head+"steps:\n"+nest(MaxBlockDepth)+t306Assert, map[string]string{})
		t306Bad(t, t306Head+"steps:\n"+nest(MaxBlockDepth+1)+t306Assert, map[string]string{}, "nest deeper than 8")
	})
}

// Rule 4: scopes.
func TestT306Scopes(t *testing.T) {
	vars := "variables:\n  v: V\n  user: U\ncaptures: [cap]\n"
	flow := t306Flow("F", "params:\n  p: {}\n", "  - id: x\n    fill:\n      target: {selector: {accessibilityId: f}}\n      text: \"${p}-${v}-${cap}\"\n")
	run := func(t *testing.T, rf string) (*Test, error) {
		return t306Parse(t, t306Head+vars+"steps:\n  - id: c\n    run_flow: "+rf+"\n"+t306Assert, map[string]string{"f.fahis-flow.yaml": flow})
	}
	t.Run("param, variable, capture", func(t *testing.T) {
		test, err := run(t, "{file: f.fahis-flow.yaml, params: {p: \"${user}\"}}")
		if err != nil {
			t.Fatal(err)
		}
		steps, _, err := test.Expand(driver.Android)
		if err != nil {
			t.Fatal(err)
		}
		x := steps[0].Block.Steps[0]
		if got := *x.Action.Text; got != "U-V-${cap}" || !x.Captures {
			t.Fatalf("text = %q captures = %v", got, x.Captures)
		}
	})
	t.Run("inserted param text is not re-scanned", func(t *testing.T) {
		test := t306Ok(t, t306Head+vars+"steps:\n  - id: c\n    run_flow: {file: g.fahis-flow.yaml, params: {p: \"$${v}\"}}\n"+t306Assert,
			map[string]string{"g.fahis-flow.yaml": t306Flow("G", "params:\n  p: {}\n", "  - id: x\n    fill: {target: {selector: {accessibilityId: f}}, text: \"${p}\"}\n")})
		steps, _, err := test.Expand(driver.Android)
		if err != nil {
			t.Fatal(err)
		}
		if got := *steps[0].Block.Steps[0].Action.Text; got != "${v}" {
			t.Fatalf("text = %q, want the literal ${v}", got)
		}
	})
	t.Run("params of nested calls use the caller's scope", func(t *testing.T) {
		test := t306Ok(t, t306Head+"variables: {v: V}\nsteps:\n  - id: c\n    run_flow: {file: a.fahis-flow.yaml, params: {p: \"${v}1\"}}\n"+t306Assert, map[string]string{
			"a.fahis-flow.yaml": t306Flow("A", "params:\n  p: {}\n", "  - id: n\n    run_flow: {file: b.fahis-flow.yaml, params: {q: \"[${p}]\"}}\n"),
			"b.fahis-flow.yaml": t306Flow("B", "params:\n  q: {}\n", "  - id: x\n    fill: {target: {selector: {accessibilityId: f}}, text: \"${q}\"}\n"),
		})
		steps, _, _ := test.Expand(driver.Android)
		if got := *steps[0].Block.Steps[0].Block.Steps[0].Action.Text; got != "[V1]" {
			t.Fatalf("text = %q", got)
		}
	})
	t.Run("param named like a variable", func(t *testing.T) {
		flow := t306Flow("F", "params:\n  v: {}\n", "  - id: x\n    tap: {target: {selector: {accessibilityId: a}}}\n")
		t306Bad(t, t306Head+vars+"steps:\n  - id: c\n    run_flow: {file: f.fahis-flow.yaml, params: {v: a}}\n"+t306Assert, map[string]string{"f.fahis-flow.yaml": flow}, "name of a variable")
	})
	t.Run("param named like a capture", func(t *testing.T) {
		flow := t306Flow("F", "params:\n  cap: {}\n", "  - id: x\n    tap: {target: {selector: {accessibilityId: a}}}\n")
		t306Bad(t, t306Head+vars+"steps:\n  - id: c\n    run_flow: {file: f.fahis-flow.yaml, params: {cap: a}}\n"+t306Assert, map[string]string{"f.fahis-flow.yaml": flow}, "name of a capture")
	})
	t.Run("capture in a param value", func(t *testing.T) {
		t306Bad(t, t306Head+vars+"steps:\n  - id: c\n    run_flow: {file: f.fahis-flow.yaml, params: {p: \"${cap}\"}}\n"+t306Assert, map[string]string{"f.fahis-flow.yaml": flow}, "params cannot use captures")
	})
	t.Run("a flow does not see the caller's params implicitly", func(t *testing.T) {
		t306Bad(t, t306Head+"steps:\n  - id: c\n    run_flow: {file: g.fahis-flow.yaml, params: {p: a}}\n"+t306Assert, map[string]string{
			"g.fahis-flow.yaml": t306Flow("G", "params:\n  p: {}\n", "  - id: x\n    run_flow: {file: h.fahis-flow.yaml}\n"),
			"h.fahis-flow.yaml": t306Flow("H", "", "  - id: y\n    fill: {target: {selector: {accessibilityId: f}}, text: \"${p}\"}\n"),
		}, "variable ${p} is not declared")
	})
}

// Rule 5: captures.
func TestT306Captures(t *testing.T) {
	tap := "  - id: a\n    tap: {target: {selector: {accessibilityId: a}}}\n"
	t.Run("declaration", func(t *testing.T) {
		for name, c := range map[string]struct{ decl, want string }{
			"duplicate":       {"captures: [a, a]\n", "duplicate capture"},
			"pattern":         {"captures: [\"1a\"]\n", "invalid capture name"},
			"variable":        {"variables: {a: x}\ncaptures: [a]\n", "also a variable"},
			"secret":          {"secrets: {a: A_ENV}\ncaptures: [a]\n", "also a secret"},
			"copy undeclared": {"captures: [b]\n", "not declared in captures"},
		} {
			t.Run(name, func(t *testing.T) {
				extra := ""
				if name == "copy undeclared" {
					extra = "  - id: cp\n    copy_text: {target: {selector: {accessibilityId: a}}, from: text, into: a}\n"
				}
				t306Bad(t, t306Head+c.decl+"steps:\n"+tap+extra+t306Assert, map[string]string{}, c.want)
			})
		}
	})
	t.Run("copy_text shape", func(t *testing.T) {
		for name, c := range map[string]struct{ body, want string }{
			"from":      {"{target: {selector: {accessibilityId: a}}, from: value, into: c}", "from must be text or name"},
			"no target": {"{from: text, into: c}", "requires a target"},
			"ref":       {"{target: {ref: e1}, from: text, into: c}", "ref is not allowed"},
		} {
			t.Run(name, func(t *testing.T) {
				t306Bad(t, t306Head+"captures: [c]\nsteps:\n  - id: cp\n    copy_text: "+c.body+"\n"+t306Assert, map[string]string{}, c.want)
			})
		}
	})
	t.Run("kept in place and marked", func(t *testing.T) {
		test := t306Ok(t, t306Head+"variables: {v: V}\ncaptures: [c]\nsteps:\n"+
			"  - id: fill\n    fill: {target: {selector: {text: {value: \"${c} ${v}\"}}}, text: \"x-${c}\"}\n"+
			"  - id: plain\n    tap: {target: {selector: {accessibilityId: \"${v}\"}}}\n"+
			"  - id: rx\n    assert: {predicate: {kind: text, selector: {resourceId: \"r${c}\"}, regex: \"a${c}b|${v}\"}}\n"+t306Assert, map[string]string{})
		steps, _, err := test.Expand(driver.Android)
		if err != nil {
			t.Fatal(err)
		}
		if !steps[0].Captures || *steps[0].Action.Text != "x-${c}" || steps[0].Action.Target.Selector.Text.Value != "${c} V" {
			t.Fatalf("fill = %+v", steps[0])
		}
		if steps[1].Captures || steps[3].Captures {
			t.Fatal("steps without captures must not be marked")
		}
		if !steps[2].Captures || *steps[2].Action.Predicate.Regex != "a${c}b|V" {
			t.Fatalf("assert = %+v", steps[2].Action.Predicate)
		}
	})
	t.Run("escape in a capture string", func(t *testing.T) {
		t306Bad(t, t306Head+"captures: [c]\nsteps:\n  - id: f\n    fill: {target: {selector: {accessibilityId: a}}, text: \"${c} $${lit}\"}\n"+t306Assert, map[string]string{}, "cannot contain $${")
		// An escape in a string without a capture is the usual literal.
		test := t306Ok(t, t306Head+"captures: [c]\nsteps:\n  - id: f\n    fill: {target: {selector: {accessibilityId: a}}, text: \"$${lit}\"}\n"+t306Assert, map[string]string{})
		steps, _, _ := test.Expand(driver.Android)
		if *steps[0].Action.Text != "${lit}" || steps[0].Captures {
			t.Fatalf("step = %+v", steps[0])
		}
	})
	t.Run("a variable holding ${ in a capture string", func(t *testing.T) {
		t306Bad(t, t306Head+"variables: {v: \"$${x}\"}\ncaptures: [c]\nsteps:\n  - id: f\n    fill: {target: {selector: {accessibilityId: a}}, text: \"${c}${v}\"}\n"+t306Assert, map[string]string{}, "cannot contain")
	})
	t.Run("undeclared still fails", func(t *testing.T) {
		t306Bad(t, t306Head+"captures: [c]\nsteps:\n  - id: f\n    fill: {target: {selector: {accessibilityId: a}}, text: \"${nope}\"}\n"+t306Assert, map[string]string{}, "variable ${nope} is not declared")
	})
	t.Run("not allowed outside text fields", func(t *testing.T) {
		for name, st := range map[string]string{
			"appId":     "  - id: x\n    clear_state: {appId: \"${c}\"}\n",
			"url":       "  - id: x\n    open_link: {url: \"https://x/${c}\"}\n",
			"files":     "  - id: x\n    add_media: {files: [\"${c}.png\"]}\n",
			"except":    "  - id: x\n    assert: {predicate: {kind: digits, expected: latin, except: [{value: \"${c}\"}]}}\n",
			"launch id": "  - id: x\n    launch: {appId: \"${c}\"}\n",
		} {
			t.Run(name, func(t *testing.T) {
				t306Bad(t, t306Head+"captures: [c]\nsteps:\n"+st+t306Assert, map[string]string{}, "cannot be used here")
			})
		}
	})
}

// Rule 6: skipIfAbsent and absentTimeoutMs.
func TestT306SkipIfAbsent(t *testing.T) {
	sel := "{selector: {accessibilityId: a}}"
	okSteps := map[string]string{
		"tap":        "tap: {target: " + sel + "}",
		"long_press": "long_press: {target: " + sel + "}",
		"fill":       "fill: {target: " + sel + ", text: x}",
		"erase_text": "erase_text: {target: " + sel + "}",
		"swipe":      "swipe: {target: " + sel + ", direction: up}",
		"wait":       "wait: {predicate: {kind: exists, selector: {accessibilityId: a}}}",
		"copy_text":  "copy_text: {target: " + sel + ", from: name, into: c}",
	}
	for name, body := range okSteps {
		t.Run("allowed "+name, func(t *testing.T) {
			timeout := "    absentTimeoutMs: 500\n"
			if name == "wait" {
				timeout = ""
			}
			test := t306Ok(t, t306Head+"captures: [c]\nsteps:\n  - id: s\n    "+body+"\n    skipIfAbsent: true\n"+timeout+t306Assert, map[string]string{})
			if s := test.Steps[0]; !s.SkipIfAbsent || (name != "wait" && s.AbsentTimeoutMs != 500) {
				t.Fatalf("step = %+v", s)
			}
		})
	}
	bad := map[string]struct{ body, extra, want string }{
		"assert":          {"assert: {predicate: {kind: exists, selector: {accessibilityId: a}}}", "", "skipIfAbsent is not allowed"},
		"navigate":        {"navigate: {direction: back}", "", "skipIfAbsent is not allowed"},
		"swipe no target": {"swipe: {direction: up}", "", "skipIfAbsent is not allowed"},
		"run_flow":        {"run_flow: {steps: [{id: b, tap: {target: " + sel + "}}]}", "", "skipIfAbsent is not allowed"},
		"repeat":          {"repeat: {times: 1, steps: [{id: b, tap: {target: " + sel + "}}]}", "", "skipIfAbsent is not allowed"},
		"timeout on wait": {"wait: {predicate: {kind: exists, selector: {accessibilityId: a}}}", "    absentTimeoutMs: 10\n", "not allowed on wait"},
		"timeout high":    {"tap: {target: " + sel + "}", "    absentTimeoutMs: 120001\n", "outside 0..120000"},
		"timeout low":     {"tap: {target: " + sel + "}", "    absentTimeoutMs: -1\n", "outside 0..120000"},
	}
	for name, c := range bad {
		t.Run("refused "+name, func(t *testing.T) {
			t306Bad(t, t306Head+"steps:\n  - id: s\n    "+c.body+"\n    skipIfAbsent: true\n"+c.extra+t306Assert, map[string]string{}, c.want)
		})
	}
	t.Run("timeout without skipIfAbsent", func(t *testing.T) {
		t306Bad(t, t306Head+"steps:\n  - id: s\n    tap: {target: "+sel+"}\n    absentTimeoutMs: 100\n"+t306Assert, map[string]string{}, "needs skipIfAbsent")
	})
	t.Run("timeout bounds", func(t *testing.T) {
		for _, v := range []int{0, 120000} {
			t306Ok(t, fmt.Sprintf("%ssteps:\n  - id: s\n    tap: {target: %s}\n    skipIfAbsent: true\n    absentTimeoutMs: %d\n%s", t306Head, sel, v, t306Assert), map[string]string{})
		}
	})
}

// Rule 7: repeat.
func TestT306Repeat(t *testing.T) {
	kid := "steps: [{id: k, tap: {target: {selector: {accessibilityId: a}}}}]"
	for name, c := range map[string]struct{ body, want string }{
		"no times":    {"{" + kid + "}", "repeat.times is required"},
		"zero":        {"{times: 0, " + kid + "}", "1..100"},
		"too many":    {"{times: 101, " + kid + "}", "1..100"},
		"no steps":    {"{times: 2}", "repeat.steps is required"},
		"empty steps": {"{times: 2, steps: []}", "repeat.steps is required"},
		"bad while":   {"{times: 2, while: {kind: text, selector: {resourceId: r}}, " + kid + "}", "exactly one of expected, contains, regex"},
		"bad kind":    {"{times: 2, while: {kind: nope}, " + kid + "}", "unknown predicate kind"},
	} {
		t.Run(name, func(t *testing.T) {
			t306Bad(t, t306Head+"steps:\n  - id: r\n    repeat: "+c.body+"\n"+t306Assert, map[string]string{}, c.want)
		})
	}
	for _, n := range []int{1, 100} {
		test := t306Ok(t, fmt.Sprintf("%ssteps:\n  - id: r\n    repeat: {times: %d, %s}\n%s", t306Head, n, kid, t306Assert), map[string]string{})
		if b := test.Steps[0].Block; b.Kind != BlockRepeat || b.Times != n || b.While != nil {
			t.Fatalf("block = %+v", b)
		}
	}
	t.Run("while is normalized with inherited match", func(t *testing.T) {
		test := t306Ok(t, t306Head+"defaults: {match: ar}\nvariables: {v: hello}\nsteps:\n  - id: r\n    repeat: {times: 2, while: {kind: text, selector: {resourceId: r}, expected: \"${v}\"}, "+kid+"}\n"+t306Assert, map[string]string{})
		steps, _, err := test.Expand(driver.Android)
		if err != nil {
			t.Fatal(err)
		}
		w := steps[0].Block.While
		if w == nil || *w.Expected.Str != "hello" || w.Match != "ar" {
			t.Fatalf("while = %+v", w)
		}
	})
	t.Run("project match reaches blocks", func(t *testing.T) {
		test := t306Ok(t, t306Head+"steps:\n  - id: r\n    run_flow:\n      when: {visible: {text: {value: hi}}}\n      steps:\n        - id: k\n          tap: {target: {selector: {text: {value: yo}}}}\n"+
			"  - id: w\n    repeat: {times: 2, while: {kind: absent, selector: {text: {value: bye}}}, "+kid+"}\n"+t306Assert, map[string]string{})
		test.ApplyProjectMatch("ar")
		steps, _, err := test.Expand(driver.Android)
		if err != nil {
			t.Fatal(err)
		}
		if m := steps[0].Block.When.Visible.Text.Match; m != "ar" {
			t.Fatalf("when match = %q", m)
		}
		if m := steps[0].Block.Steps[0].Action.Target.Selector.Text.Match; m != "ar" {
			t.Fatalf("child match = %q", m)
		}
		if m := steps[1].Block.While.Selector.Text.Match; m != "ar" {
			t.Fatalf("while match = %q", m)
		}
	})
}

// Rule 8: Expand.
func TestT306Expand(t *testing.T) {
	tap := "tap: {target: {selector: {accessibilityId: a}}}"
	t.Run("child platforms apply inside blocks", func(t *testing.T) {
		test := t306Ok(t, t306Head+"steps:\n  - id: r\n    repeat:\n      times: 2\n      steps:\n        - {id: a, platforms: [android], "+tap+"}\n        - {id: i, platforms: [ios], "+tap+"}\n"+t306Assert, map[string]string{})
		for p, want := range map[driver.Platform]string{driver.Android: "a", driver.IOS: "i"} {
			steps, _, err := test.Expand(p)
			if err != nil || len(steps[0].Block.Steps) != 1 || steps[0].Block.Steps[0].ID != want {
				t.Fatalf("%s: %+v %v", p, steps, err)
			}
		}
	})
	t.Run("when platform drops the block", func(t *testing.T) {
		test := t306Ok(t, t306Head+"steps:\n  - id: r\n    run_flow:\n      when: {platform: [android]}\n      steps: [{id: a, "+tap+"}]\n"+t306Assert, map[string]string{})
		a, _, _ := test.Expand(driver.Android)
		i, _, _ := test.Expand(driver.IOS)
		if len(a) != 2 || a[0].Block == nil || a[0].Block.When != nil || len(i) != 1 || i[0].ID != "z" {
			t.Fatalf("android %d ios %d", len(a), len(i))
		}
	})
	t.Run("a block's own platforms filter drops it", func(t *testing.T) {
		test := t306Ok(t, t306Head+"steps:\n  - id: r\n    platforms: [ios]\n    repeat: {times: 2, steps: [{id: a, "+tap+"}]}\n"+t306Assert, map[string]string{})
		if a, _, _ := test.Expand(driver.Android); len(a) != 1 {
			t.Fatalf("steps = %d", len(a))
		}
	})
	t.Run("when selectors get variables", func(t *testing.T) {
		test := t306Ok(t, t306Head+"variables: {city: jeddah}\nsteps:\n  - id: r\n    run_flow:\n      when: {absent: {resourceId: \"city-${city}\"}}\n      steps: [{id: a, "+tap+"}]\n"+t306Assert, map[string]string{})
		steps, _, _ := test.Expand(driver.Android)
		if w := steps[0].Block.When; w.Visible != nil || w.Absent.ResourceID != "city-jeddah" {
			t.Fatalf("when = %+v", w)
		}
	})
	t.Run("expansion does not modify the test", func(t *testing.T) {
		test := t306Ok(t, t306Head+"variables: {v: V}\nsteps:\n  - id: r\n    repeat: {times: 2, steps: [{id: f, fill: {target: {selector: {accessibilityId: a}}, text: \"${v}\"}}]}\n"+t306Assert, map[string]string{})
		if _, _, err := test.Expand(driver.Android); err != nil {
			t.Fatal(err)
		}
		if got := *test.Steps[0].Block.Steps[0].Action.Text; got != "${v}" {
			t.Fatalf("IR text = %q", got)
		}
	})
	t.Run("a --var change reaches flow params", func(t *testing.T) {
		test := t306Ok(t, t306Head+"variables: {u: old}\nsteps:\n  - id: c\n    run_flow: {file: f.fahis-flow.yaml, params: {p: \"${u}\"}}\n"+t306Assert, map[string]string{
			"f.fahis-flow.yaml": t306Flow("F", "params:\n  p: {}\n", "  - id: x\n    fill: {target: {selector: {accessibilityId: a}}, text: \"${p}\"}\n"),
		})
		test.Variables = map[string]string{"u": "new"}
		steps, _, _ := test.Expand(driver.Android)
		if got := *steps[0].Block.Steps[0].Action.Text; got != "new" {
			t.Fatalf("text = %q", got)
		}
	})
}

// Rule 9: the step limit counts every list of every call site.
func TestT306StepLimit(t *testing.T) {
	var flowSteps strings.Builder
	for i := 0; i < 300; i++ {
		fmt.Fprintf(&flowSteps, "  - id: s%d\n    tap: {target: {selector: {accessibilityId: a}}}\n", i)
	}
	flow := t306Flow("F", "", flowSteps.String())
	call := func(n int) string {
		var b strings.Builder
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, "  - id: c%d\n    run_flow: {file: f.fahis-flow.yaml}\n", i)
		}
		return b.String()
	}
	// 6 calls * (300 + the block step) = 1806 steps, plus the assert: fine; 7 calls = 2107: over.
	t306Ok(t, t306Head+"steps:\n"+call(6)+t306Assert, map[string]string{"f.fahis-flow.yaml": flow})
	t306Bad(t, t306Head+"steps:\n"+call(7)+t306Assert, map[string]string{"f.fahis-flow.yaml": flow}, "more than 2000 steps")
}

// Rule 10: static assertion coverage.
func TestT306AssertionCoverage(t *testing.T) {
	assert := "assert: {predicate: {kind: exists, selector: {accessibilityId: x}}}"
	draft := strings.Replace(t306Head, "validated", "draft", 1)
	cases := map[string]struct {
		steps string
		ok    bool
	}{
		"top level":            {"  - {id: z, " + assert + "}\n", true},
		"unconditional flow":   {"  - id: r\n    run_flow: {steps: [{id: z, " + assert + "}]}\n", true},
		"nested unconditional": {"  - id: r\n    run_flow: {steps: [{id: q, run_flow: {steps: [{id: z, " + assert + "}]}}]}\n", true},
		"when visible":         {"  - id: r\n    run_flow: {when: {visible: {resourceId: r}}, steps: [{id: z, " + assert + "}]}\n", false},
		"when platform":        {"  - id: r\n    run_flow: {when: {platform: [android, ios]}, steps: [{id: z, " + assert + "}]}\n", false},
		"repeat":               {"  - id: r\n    repeat: {times: 2, steps: [{id: z, " + assert + "}]}\n", false},
		"flow inside repeat":   {"  - id: r\n    repeat: {times: 2, steps: [{id: q, run_flow: {steps: [{id: z, " + assert + "}]}}]}\n", false},
		"optional assert":      {"  - id: r\n    run_flow: {steps: [{id: z, optional: true, " + assert + "}]}\n", false},
		"child platform":       {"  - id: r\n    run_flow: {steps: [{id: z, platforms: [android], " + assert + "}]}\n  - {id: y, platforms: [ios], " + assert + "}\n", true},
		"child platform gap":   {"  - id: r\n    run_flow: {steps: [{id: z, platforms: [android], " + assert + "}]}\n", false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			test, err := t306Parse(t, draft+"steps:\n"+c.steps, map[string]string{})
			if err != nil {
				t.Fatal(err)
			}
			if got := len(test.Validate(true)) == 0; got != c.ok {
				t.Fatalf("valid = %v, want %v (%v)", got, c.ok, test.Validate(true))
			}
		})
	}
}

// Rule 12: fingerprints.
func TestT306Fingerprints(t *testing.T) {
	fp := "fingerprints:\n  %s:\n    order: 0\n    bounds: [0, 0, 1, 1]\n"
	tap := "tap: {target: {selector: {accessibilityId: a}}}"
	steps := "steps:\n  - id: blk\n    run_flow: {steps: [{id: k, " + tap + "}]}\n  - id: cp\n    copy_text: {target: {selector: {accessibilityId: a}}, from: text, into: c}\n  - id: t\n    " + tap + "\n" + t306Assert
	t306Bad(t, t306Head+"captures: [c]\n"+steps+fmt.Sprintf(fp, "blk"), map[string]string{}, "top-level non-block")
	t306Bad(t, t306Head+"captures: [c]\n"+steps+fmt.Sprintf(fp, "k"), map[string]string{}, "not a step id")
	t306Ok(t, t306Head+"captures: [c]\n"+steps+fmt.Sprintf(fp, "t"), map[string]string{})
}

// The combined positive example.
func TestT306Combined(t *testing.T) {
	test, err := ParseFile("testdata/flows/combined.fahis.yaml", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(test.Captures) != 1 || test.Captures[0] != "workOutfit" || test.Root == "" {
		t.Fatalf("captures %v root %q", test.Captures, test.Root)
	}
	steps, _, err := test.Expand(driver.Android)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, len(steps))
	for i, s := range steps {
		ids[i] = s.ID
	}
	if got := strings.Join(ids, ","); got != "login,android-only,open-closet,cancel-if-shown,remember-work-outfit,different-outfit,home-visible" {
		t.Fatalf("android steps = %s", got)
	}
	login := steps[0].Block
	if login.FlowFile != "flows/login.fahis-flow.yaml" || login.FlowName != "Login" || login.When == nil || login.When.Visible.ResourceID != "login-button" {
		t.Fatalf("login = %+v", login)
	}
	if got := *login.Steps[0].Action.Text; got != "sara/secret1" {
		t.Fatalf("login text = %q", got)
	}
	if rep := steps[2].Block; rep.Kind != BlockRepeat || rep.Times != 5 || rep.While == nil || string(rep.While.Kind) != "absent" || len(rep.Steps) != 1 {
		t.Fatalf("repeat = %+v", rep)
	}
	if s := steps[3]; !s.SkipIfAbsent || s.AbsentTimeoutMs != 1500 {
		t.Fatalf("skipIfAbsent step = %+v", s)
	}
	if c := steps[4].CopyText; c == nil || c.From != "text" || c.Into != "workOutfit" || c.Target.Selector.ResourceID != "piece-top" {
		t.Fatalf("copy_text = %+v", steps[4])
	}
	as := steps[5]
	if !as.Captures || !as.Action.Predicate.Negate || *as.Action.Predicate.Expected.Str != "${workOutfit}" {
		t.Fatalf("assert = %+v", as)
	}
	ios, _, err := test.Expand(driver.IOS)
	if err != nil || len(ios) != 6 || ios[1].ID != "open-closet" {
		t.Fatalf("ios steps: %d %v", len(ios), err)
	}
}
