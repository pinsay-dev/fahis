package apple

import (
	"reflect"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
)

func TestLaunchArgv(t *testing.T) {
	got := launchArgv(map[string]driver.LaunchArg{
		"s":   {Kind: driver.LaunchArgString, Str: "مرحبا"},
		"n":   {Kind: driver.LaunchArgInt, Int: 42},
		"big": {Kind: driver.LaunchArgInt, Int: 5000000000},
		"f":   {Kind: driver.LaunchArgBool, Bool: true},
	})
	want := []string{"-big", "5000000000", "-f", "true", "-n", "42", "-s", "مرحبا"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("argv = %q, want %q", got, want)
	}
}

func TestSimctlLaunchArguments(t *testing.T) {
	const bundle = "dev.pinsay.fahis.demo"
	a, r := newApps("x.y")
	if err := a.LaunchWithArguments(t.Context(), bundle, []string{"-a", "1"}); err != nil {
		t.Fatal(err)
	}
	if err := a.Launch(t.Context(), bundle); err != nil {
		t.Fatal(err)
	}
	c := r.got()
	if len(c) != 2 {
		t.Fatalf("calls = %+v", c)
	}
	if got, want := strings.Join(c[0].Args, " "), "simctl launch --terminate-running-process "+testUDID+" "+bundle+" -a 1"; got != want {
		t.Fatalf("with args: %q, want %q", got, want)
	}
	if got, want := strings.Join(c[1].Args, " "), "simctl launch "+testUDID+" "+bundle; got != want {
		t.Fatalf("without args: %q, want %q", got, want)
	}
}
