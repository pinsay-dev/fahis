package android

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

func launchArgsAction() driver.ResolvedAction {
	return driver.ResolvedAction{Kind: driver.KindLaunch, TargetApp: t304App, Arguments: map[string]driver.LaunchArg{
		"s":   {Kind: driver.LaunchArgString, Str: "مرحبا عالم"},
		"n":   {Kind: driver.LaunchArgInt, Int: 42},
		"big": {Kind: driver.LaunchArgInt, Int: 5000000000},
		"f":   {Kind: driver.LaunchArgBool, Bool: true},
		"tok": {Kind: driver.LaunchArgString, Str: "s3cr3t", Secret: true},
	}}
}

func launchArgsHandler(resolve, start string) func([]string) ([]byte, []byte, error) {
	return func(args []string) ([]byte, []byte, error) {
		joined := strings.Join(args, " ")
		switch {
		case strings.Contains(joined, "resolve-activity"):
			return []byte(resolve), nil, nil
		case strings.Contains(joined, "am start"):
			return []byte(start), nil, nil
		}
		return nil, nil, nil
	}
}

const launchResolveOK = "priority=0 preferredOrder=0 match=0x108000 specificIndex=-1 isDefault=false\n" + t304App + "/.MainActivity\n"

func TestLaunchArgumentsIntentExtras(t *testing.T) {
	d, r := newT304Driver(launchArgsHandler(launchResolveOK, "Status: ok\nLaunchState: COLD\n"))
	res, err := d.Execute(context.Background(), launchArgsAction())
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != driver.OutcomeConfirmed {
		t.Fatalf("outcome = %s", res.Outcome)
	}
	var got []string
	for _, c := range shellArgs(r.allCalls()) {
		if len(c) == 2 && c[0] == "shell" && (strings.HasPrefix(c[1], "cmd package") || strings.HasPrefix(c[1], "am ") || strings.HasPrefix(c[1], "monkey")) {
			got = append(got, c[1])
		}
	}
	want := []string{
		"cmd package resolve-activity --brief -a android.intent.action.MAIN -c android.intent.category.LAUNCHER " + t304App,
		"am start -W -S -n " + t304App + "/.MainActivity -a android.intent.action.MAIN -c android.intent.category.LAUNCHER" +
			" --el big 5000000000 --ez f true --ei n 42 --es s " + QuoteRemote("مرحبا عالم") + " --es tok s3cr3t",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("calls = %q\nwant    %q", got, want)
	}
}

func TestLaunchArgumentsNoneKeepsMonkey(t *testing.T) {
	d, r := newT304Driver(nil)
	if _, err := d.Execute(context.Background(), driver.ResolvedAction{Kind: driver.KindLaunch, TargetApp: t304App}); err != nil {
		t.Fatal(err)
	}
	want := []string{"monkey -p " + t304App + " -c android.intent.category.LAUNCHER 1"}
	if got := pmCalls(r.allCalls()); !reflect.DeepEqual(got, want) {
		t.Fatalf("calls = %q, want %q", got, want)
	}
}

func TestLaunchArgumentsFailures(t *testing.T) {
	cases := map[string]struct {
		resolve, start string
		wantStart      bool
		notIn, in      string
	}{
		"no activity":      {resolve: "No activity found\n"},
		"other package":    {resolve: "other.app/.Main\n"},
		"class missing":    {resolve: launchResolveOK, start: "Error: Activity class {x} does not exist.\n", wantStart: true},
		"value not echoed": {resolve: launchResolveOK, start: "Error: bad s3cr3t\n", wantStart: true, notIn: "s3cr3t", in: "<argument>"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			d, r := newT304Driver(launchArgsHandler(c.resolve, c.start))
			res, err := d.Execute(context.Background(), launchArgsAction())
			if errcode.CodeOf(err) != errcode.DriverError {
				t.Fatalf("err = %v, want DRIVER_ERROR", err)
			}
			if res.Outcome != driver.OutcomeFailed {
				t.Fatalf("outcome = %s, want failed", res.Outcome)
			}
			started := false
			for _, call := range shellArgs(r.allCalls()) {
				if strings.Contains(strings.Join(call, " "), "am start") {
					started = true
				}
			}
			if started != c.wantStart {
				t.Fatalf("am start ran = %v, want %v", started, c.wantStart)
			}
			if c.notIn != "" && strings.Contains(err.Error(), c.notIn) {
				t.Fatalf("error %q repeats %q", err, c.notIn)
			}
			if c.in != "" && !strings.Contains(err.Error(), c.in) {
				t.Fatalf("error %q lacks %q", err, c.in)
			}
		})
	}
}
