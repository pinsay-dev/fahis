package action

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func decodeLaunch(args string) (Action, error) {
	var a Action
	err := json.Unmarshal([]byte(`{"op":"launch","appId":"a.b","arguments":`+args+`}`), &a)
	if err == nil {
		err = a.Normalize()
	}
	return a, err
}

const acceptedArgs = `{"s":"مرحبا","n":42,"big":5000000000,"neg":-7,"f":true,"e":"","tok":{"secretEnv":"TOK"}}`

func TestLaunchArgsAccepted(t *testing.T) {
	a, err := decodeLaunch(acceptedArgs)
	if err != nil {
		t.Fatal(err)
	}
	g := a.Arguments
	if len(g) != 7 {
		t.Fatalf("len = %d", len(g))
	}
	if g["s"].String == nil || *g["s"].String != "مرحبا" {
		t.Errorf("s: %+v", g["s"])
	}
	for k, want := range map[string]int64{"n": 42, "big": 5000000000, "neg": -7} {
		if g[k].Int == nil || *g[k].Int != want {
			t.Errorf("%s: %+v", k, g[k])
		}
	}
	if g["f"].Bool == nil || !*g["f"].Bool {
		t.Errorf("f: %+v", g["f"])
	}
	if g["e"].String == nil || *g["e"].String != "" {
		t.Errorf("e: %+v", g["e"])
	}
	if g["tok"].SecretEnv != "TOK" || g["tok"].String != nil {
		t.Errorf("tok: %+v", g["tok"])
	}
}

func TestLaunchArgsRefused(t *testing.T) {
	many := func(n int) string {
		parts := make([]string, n)
		for i := range parts {
			parts[i] = fmt.Sprintf(`"k%d":1`, i)
		}
		return "{" + strings.Join(parts, ",") + "}"
	}
	for name, in := range map[string]string{
		"null value":          `{"a":null}`,
		"array value":         `{"a":[1]}`,
		"fraction":            `{"a":1.5}`,
		"exponent":            `{"a":1e3}`,
		"out of range":        `{"a":9223372036854775808}`,
		"empty secretEnv":     `{"a":{"secretEnv":""}}`,
		"extra member":        `{"a":{"secretEnv":"A","x":1}}`,
		"other member":        `{"a":{"other":"A"}}`,
		"bad env name":        `{"a":{"secretEnv":"1BAD"}}`,
		"empty object":        `{"a":{}}`,
		"empty arguments":     `{}`,
		"33 entries":          many(33),
		"key -x":              `{"-x":1}`,
		"key with space":      `{"a b":1}`,
		"key 129 bytes":       `{"` + strings.Repeat("k", 129) + `":1}`,
		"string 4097 bytes":   `{"a":"` + strings.Repeat("x", 4097) + `"}`,
		"string with newline": `{"a":"x\ny"}`,
		"string with DEL":     `{"a":"x\u007fy"}`,
	} {
		_, err := decodeLaunch(in)
		if errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("%s: err = %v, want INVALID_INPUT", name, err)
		}
	}
	if _, err := decodeLaunch(many(32)); err != nil {
		t.Errorf("32 entries: %v", err)
	}

	var a Action
	err := json.Unmarshal([]byte(`{"op":"terminate","appId":"a.b","arguments":{"a":1}}`), &a)
	if err == nil {
		err = a.Normalize()
	}
	if errcode.CodeOf(err) != errcode.InvalidInput || err == nil || !strings.Contains(err.Error(), `field "arguments" is not allowed for op "terminate"`) {
		t.Errorf("terminate: %v", err)
	}
}

func TestLaunchArgsMessagesNeverRepeatValue(t *testing.T) {
	for name, val := range map[string]string{
		"newline": "secret-part\\nmore",
		"long":    strings.Repeat("Z", 4097) + "TAIL",
	} {
		_, err := decodeLaunch(`{"a":"` + val + `"}`)
		if err == nil {
			t.Fatalf("%s: accepted", name)
		}
		if strings.Contains(err.Error(), "secret-part") || strings.Contains(err.Error(), "ZZZZ") || strings.Contains(err.Error(), "TAIL") {
			t.Errorf("%s: message repeats the value: %.200s", name, err)
		}
	}
}

func TestLaunchArgsRoundTrip(t *testing.T) {
	a, err := decodeLaunch(acceptedArgs)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	var back Action
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatalf("%s: %v", b, err)
	}
	if err := back.Normalize(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a.Arguments, back.Arguments) {
		t.Errorf("round trip: %s", b)
	}
	if _, err := json.Marshal(LaunchArg{}); err == nil {
		t.Error("empty LaunchArg marshaled")
	}
}

func TestSecretEnvs(t *testing.T) {
	if got := (Action{Op: OpFill, SecretEnv: "A"}).SecretEnvs(); !slices.Equal(got, []string{"A"}) {
		t.Errorf("fill: %v", got)
	}
	l := Action{Op: OpLaunch, Arguments: map[string]LaunchArg{"b": SecretArg("B"), "a": SecretArg("A"), "c": StringArg("x")}}
	if got := l.SecretEnvs(); !slices.Equal(got, []string{"A", "B"}) {
		t.Errorf("launch: %v", got)
	}
	d := Action{Op: OpLaunch, Arguments: map[string]LaunchArg{"a": SecretArg("A"), "b": SecretArg("A"), "c": SecretArg("B")}}
	if got := d.SecretEnvs(); !slices.Equal(got, []string{"A", "B"}) {
		t.Errorf("duplicates: %v", got)
	}
}

func TestResolveLaunchArguments(t *testing.T) {
	store, fresh, _ := resolveFixture(t)
	policy := Policy{AllowedApps: []string{"a.b"}, AllowedSecretEnv: []string{"FAHIS_T420_TOK"}}
	t.Setenv("FAHIS_T420_TOK", "s3cr3t")
	res := func(args map[string]LaunchArg, p Policy) (driver.ResolvedAction, error) {
		a := Action{Op: OpLaunch, AppID: "a.b", Arguments: args}
		return Resolve(a, fresh, store, fresh, p)
	}

	ra, err := res(map[string]LaunchArg{"tok": SecretArg("FAHIS_T420_TOK"), "s": StringArg("x"), "n": IntArg(-3), "f": BoolArg(true)}, policy)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]driver.LaunchArg{
		"tok": {Kind: "string", Str: "s3cr3t", Secret: true},
		"s":   {Kind: "string", Str: "x"},
		"n":   {Kind: "int", Int: -3},
		"f":   {Kind: "bool", Bool: true},
	}
	if !reflect.DeepEqual(ra.Arguments, want) {
		t.Errorf("arguments = %+v", ra.Arguments)
	}

	if _, err := res(map[string]LaunchArg{"t": SecretArg("FAHIS_T420_OTHER")}, policy); errcode.CodeOf(err) != errcode.PolicyDenied {
		t.Errorf("not in policy: %v", err)
	}
	both := Policy{AllowedApps: policy.AllowedApps, AllowedSecretEnv: []string{"FAHIS_T420_UNSET"}}
	if _, err := res(map[string]LaunchArg{"t": SecretArg("FAHIS_T420_UNSET")}, both); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Errorf("unset: %v", err)
	}
	t.Setenv("FAHIS_T420_TOK", "a\nb")
	_, err = res(map[string]LaunchArg{"t": SecretArg("FAHIS_T420_TOK")}, policy)
	if errcode.CodeOf(err) != errcode.InvalidInput || strings.Contains(err.Error(), "a\nb") {
		t.Errorf("newline value: %v", err)
	}
}
