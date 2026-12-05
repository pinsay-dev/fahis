package compiler

import (
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

func launchArgsEntries() []Entry {
	n, f := int64(42), true
	s := "hi ${x}"
	return []Entry{{Seq: 1, Kind: KindAction, Op: action.OpLaunch, Outcome: OutcomeConfirmed,
		Action: &action.Action{Op: action.OpLaunch, AppID: "dev.pinsay.fahis.demo", Arguments: map[string]action.LaunchArg{
			"s": {String: &s}, "n": {Int: &n}, "f": {Bool: &f}, "tok": action.SecretArg("TOK_ENV"),
		}}}}
}

func TestCompileLaunchArguments(t *testing.T) {
	out, err := Compile(launchArgsEntries(), Options{Name: "x", Platform: "android", AppID: "dev.pinsay.fahis.demo", AllowedSecretEnv: []string{"TOK_ENV"}})
	if err != nil {
		t.Fatal(err)
	}
	y := string(out.YAML)
	for _, want := range []string{"arguments:", "n: 42", "f: true", `s: "hi $${x}"`, "secret: tok_env", "tok_env: TOK_ENV"} {
		if !strings.Contains(y, want) {
			t.Errorf("missing %q in\n%s", want, y)
		}
	}
	tst, err := testspec.Parse(out.YAML, "x")
	if err != nil {
		t.Fatalf("does not parse: %v\n%s", err, y)
	}
	steps, _, err := tst.Expand("android")
	if err != nil {
		t.Fatal(err)
	}
	if a := steps[0].Action.Arguments; a["tok"].SecretEnv != "TOK_ENV" || a["s"].String == nil || *a["s"].String != "hi ${x}" {
		t.Errorf("round trip: %+v", a)
	}
	out, err = Compile(launchArgsEntries(), Options{Name: "x", Platform: "android", AppID: "dev.pinsay.fahis.demo", AllowedSecretEnv: []string{"OTHER"}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Status != testspec.StatusDraft {
		t.Errorf("status = %s, want draft", out.Status)
	}
}

func TestSanitizeLaunchArguments(t *testing.T) {
	s := "x s3cr3t"
	ent := Entry{Kind: KindAction, Op: action.OpLaunch, Outcome: OutcomeConfirmed,
		Action: &action.Action{Op: action.OpLaunch, Arguments: map[string]action.LaunchArg{"k": {String: &s}}}}
	got, hit := SanitizeEntry(ent, []string{"s3cr3t"})
	if !hit || strings.Contains(*got.Action.Arguments["k"].String, "s3cr3t") || !got.RedactedSecret {
		t.Fatalf("hit=%v entry=%+v", hit, got)
	}
	if s != "x s3cr3t" {
		t.Fatal("input mutated")
	}
}
