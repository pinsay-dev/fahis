package android

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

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

func TestLaunchArgumentsMasksEveryValue(t *testing.T) {
	cases := map[string]struct{ a, secret, out, want string }{
		"short value inside secret": {"s3", "s3cr3t", "Error: bad s3cr3t and s3", "am start: Error: bad <argument> and <argument>"},
		"shared prefix":             {"s3cr", "s3cr3t", "Error: bad s3cr3t and s3cr", "am start: Error: bad <argument> and <argument>"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			d, _ := newT304Driver(launchArgsHandler(launchResolveOK, c.out+"\n"))
			a := driver.ResolvedAction{Kind: driver.KindLaunch, TargetApp: t304App, Arguments: map[string]driver.LaunchArg{
				"a":     {Kind: driver.LaunchArgString, Str: c.a},
				"token": {Kind: driver.LaunchArgString, Str: c.secret, Secret: true},
			}}
			_, err := d.Execute(context.Background(), a)
			e, ok := errcode.As(err)
			if !ok {
				t.Fatalf("err = %v", err)
			}
			if e.Message != c.want {
				t.Fatalf("message = %q, want %q", e.Message, c.want)
			}
			for _, bad := range []string{"s3cr3t", "cr3t", "3t"} {
				if strings.Contains(err.Error(), bad) {
					t.Fatalf("error %q holds %q", err, bad)
				}
			}
		})
	}
}

func TestMaskValues(t *testing.T) {
	cases := []struct {
		name, s string
		values  []string
		want    string
	}{
		{"no values", "Error: x", nil, "Error: x"},
		{"value absent", "Error: x", []string{"zz"}, "Error: x"},
		{"adjacent", "abab", []string{"ab"}, "<argument>"},
		{"overlapping", "aaaa", []string{"aaa"}, "<argument>"},
		{"overlap of two values", "xabcdy", []string{"abc", "bcd"}, "x<argument>y"},
		{"twice", "a-k-k-b", []string{"k"}, "a-<argument>-<argument>-b"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := maskValues(c.s, c.values); got != c.want {
				t.Fatalf("maskValues(%q, %q) = %q, want %q", c.s, c.values, got, c.want)
			}
		})
	}
}

func TestClipLineKeepsRunes(t *testing.T) {
	s := strings.Repeat("ع", 200) // 400 bytes
	for n := 295; n <= 301; n++ {
		if got := clipLine(s, n); !utf8.ValidString(got) {
			t.Fatalf("clipLine(_, %d) is not valid UTF-8", n)
		}
	}
}
