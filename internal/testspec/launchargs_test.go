package testspec

import (
	"reflect"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

const launchArgsHead = "schemaVersion: 1\nname: T\nstatus: validated\nplatforms: [android]\napp:\n  android: com.example.app\n" +
	"secrets:\n  tok: FAHIS_T422_TOK\nvariables:\n  who: \"عالم\"\nsteps:\n"

func launchArgsDoc(step string) []byte {
	return []byte(launchArgsHead + "  - id: l\n" + step + t306Assert)
}

func TestLaunchArgumentsParseAndExpand(t *testing.T) {
	doc := launchArgsDoc(`    launch: {appId: $app, arguments: {s: "مرحبا ${who}", n: 42, big: 5000000000, f: false, tok: {secret: tok}}}` + "\n")
	tst, err := Parse(doc, "m")
	if err != nil {
		t.Fatal(err)
	}
	steps, _, err := tst.Expand("android")
	if err != nil {
		t.Fatal(err)
	}
	a := steps[0].Action.Arguments
	if a["s"].String == nil || *a["s"].String != "مرحبا عالم" {
		t.Fatalf("s = %+v", a["s"])
	}
	if a["n"].Int == nil || *a["n"].Int != 42 || a["big"].Int == nil || *a["big"].Int != 5000000000 {
		t.Fatalf("ints = %+v %+v", a["n"], a["big"])
	}
	if a["f"].Bool == nil || *a["f"].Bool {
		t.Fatalf("f = %+v", a["f"])
	}
	if a["tok"].SecretEnv != "FAHIS_T422_TOK" {
		t.Fatalf("tok = %+v", a["tok"])
	}
	again, _, err := tst.Expand("android")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(steps[0].Action.Arguments, again[0].Action.Arguments) {
		t.Fatal("second Expand differs")
	}
	if raw := tst.Steps[0].Action.Arguments["s"]; raw.String == nil || *raw.String != "مرحبا ${who}" {
		t.Fatalf("parsed step was changed by Expand: %+v", raw)
	}
}

func TestLaunchArgumentsRefused(t *testing.T) {
	cases := map[string]struct{ step, want string }{
		"undeclared secret": {"    launch: {appId: $app, arguments: {k: {secret: nope}}}\n", "nope"},
		"empty secret":      {"    launch: {appId: $app, arguments: {k: {secret: \"\"}}}\n", "secret"},
		"secretEnv in yaml": {"    launch: {appId: $app, arguments: {k: {secretEnv: X}}}\n", "secret"},
		"empty arguments":   {"    launch: {appId: $app, arguments: {}}\n", "1 to 32"},
		"fraction":          {"    launch: {appId: $app, arguments: {n: 1.5}}\n", "integer"},
		"on terminate":      {"    terminate: {appId: $app, arguments: {n: 1}}\n", "arguments"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			tst, err := Parse(launchArgsDoc(c.step), "m")
			if err == nil {
				_, _, err = tst.Expand("android")
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
	tst, err := Parse(launchArgsDoc("    launch: {appId: $app, arguments: {k: \"${undeclared}\"}}\n"), "m")
	if err == nil {
		_, _, err = tst.Expand("android")
	}
	if err == nil || errcode.CodeOf(err) != errcode.InvalidInput || !strings.Contains(err.Error(), "undeclared") {
		t.Fatalf("undeclared variable: %v", err)
	}
}

func TestLaunchArgumentsYAMLNumbers(t *testing.T) {
	for _, lit := range []string{"1.0", "1e3", "1.0000000000000001"} {
		_, err := Parse(launchArgsDoc("    launch: {appId: $app, arguments: {n: "+lit+"}}\n"), "m")
		if err == nil || !strings.Contains(err.Error(), "numbers must be integers") {
			t.Fatalf("%s: err = %v", lit, err)
		}
	}
	_, err := Parse(launchArgsDoc("    launch: {appId: $app, arguments: {n: 9223372036854775808}}\n"), "m")
	if err == nil || strings.Contains(err.Error(), "9223372036854775808") {
		t.Fatalf("overflow: err = %v", err)
	}
	if _, err := Parse(launchArgsDoc("    launch: {appId: $app, arguments: {n: 42}}\n"), "m"); err != nil {
		t.Fatalf("42: %v", err)
	}
	if _, err := Parse(launchArgsDoc("    swipe: {direction: up, distance: 0.5}\n"), "m"); err != nil {
		t.Fatalf("swipe distance: %v", err)
	}
}
