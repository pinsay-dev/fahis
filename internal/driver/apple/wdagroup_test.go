package apple

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"reflect"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

type psRunner struct {
	out  string
	err  error
	args []string
	runs int
}

func (r *psRunner) Run(_ context.Context, name string, args []string, _ io.Reader) ([]byte, []byte, error) {
	r.runs++
	r.args = append([]string{name}, args...)
	return []byte(r.out), nil, r.err
}

func TestWDAGroupMatches(t *testing.T) {
	const udid = "AAAAAAAA-1111-2222-3333-444444444444"
	const lstart = "Fri Dec 4 10:00:00 2026"
	const psStart = "Fri Dec  4 10:00:00 2026"
	line := func(pgid, cmd string) string { return "  " + pgid + " " + psStart + "     " + cmd + "\n" }
	wdaCmd := func(project, scheme, dest string) string {
		return "/Applications/Xcode.app/Contents/Developer/usr/bin/xcodebuild test-without-building -project " + project +
			" -scheme " + scheme + " -destination " + dest + " -derivedDataPath /h/dd USE_PORT=8100 USE_IP=127.0.0.1"
	}
	wda := line("4242", wdaCmd("/h/cache/wda/WebDriverAgent.xcodeproj", "WebDriverAgentRunner", "id="+udid))
	cases := []struct {
		name   string
		out    string
		err    error
		lstart string
		want   bool
		code   errcode.Code
	}{
		{"wda for udid", wda, nil, "", true, ""},
		{"wda with its start time", wda, nil, lstart, true, ""},
		{"destination is the last argument", line("4242", "xcodebuild test-without-building -project /h/WebDriverAgent.xcodeproj -scheme WebDriverAgentRunner -destination id="+udid), nil, "", true, ""},
		{"start time differs (reused pid)", wda, nil, "Fri Dec 4 09:59:59 2026", false, ""},
		{"pid is not the group leader", line("1000", wdaCmd("/h/cache/wda/WebDriverAgent.xcodeproj", "WebDriverAgentRunner", "id="+udid)), nil, "", false, ""},
		{"other project", line("4242", wdaCmd("/tmp/OtherApp.xcodeproj", "OtherAppTests", "id="+udid)), nil, "", false, ""},
		{"other project, WDA scheme", line("4242", wdaCmd("/tmp/OtherApp.xcodeproj", "WebDriverAgentRunner", "id="+udid)), nil, "", false, ""},
		{"other scheme", line("4242", wdaCmd("/h/cache/wda/WebDriverAgent.xcodeproj", "IntegrationApp", "id="+udid)), nil, "", false, ""},
		{"tvOS scheme", line("4242", wdaCmd("/h/cache/wda/WebDriverAgent.xcodeproj", "WebDriverAgentRunner_tvOS", "id="+udid)), nil, "", false, ""},
		{"udid is a prefix of a longer argument", line("4242", wdaCmd("/h/cache/wda/WebDriverAgent.xcodeproj", "WebDriverAgentRunner", "id="+udid+"0")), nil, "", false, ""},
		{"udid inside a longer destination", line("4242", wdaCmd("/h/cache/wda/WebDriverAgent.xcodeproj", "WebDriverAgentRunner", "id="+udid+",arch=arm64")), nil, "", false, ""},
		{"other simulator", line("4242", wdaCmd("/h/cache/wda/WebDriverAgent.xcodeproj", "WebDriverAgentRunner", "id=BBBBBBBB-1111-2222-3333-444444444444")), nil, "", false, ""},
		{"build not test", line("4242", "xcodebuild build-for-testing -project /h/WebDriverAgent.xcodeproj -scheme WebDriverAgentRunner -destination id="+udid), nil, "", false, ""},
		{"not xcodebuild", line("4242", "/bin/sleep test-without-building WebDriverAgent.xcodeproj -scheme WebDriverAgentRunner -destination id="+udid), nil, "", false, ""},
		{"process gone", "", errors.New("ps: exit status 1"), "", false, ""},
		{"ps missing", "", exec.ErrNotFound, "", false, errcode.DriverError},
		{"unparsable output", "4242 Fri\n", nil, "", false, errcode.DriverError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &psRunner{out: tc.out, err: tc.err}
			got, err := WDAGroupMatches(t.Context(), r, 4242, udid, tc.lstart)
			if tc.code != "" {
				if errcode.CodeOf(err) != tc.code {
					t.Fatalf("err = %v, want %s", err, tc.code)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("WDAGroupMatches = %v, %v; want %v", got, err, tc.want)
			}
			if want := []string{"ps", "-o", "pgid=,lstart=,command=", "-p", "4242"}; !reflect.DeepEqual(r.args, want) {
				t.Fatalf("ran %v, want %v", r.args, want)
			}
		})
	}
	r := &psRunner{out: wda}
	if got, err := WDAGroupMatches(t.Context(), r, 0, udid, ""); got || err != nil || r.runs != 0 {
		t.Fatalf("pgid 0: %v, %v, runs %d", got, err, r.runs)
	}
}

func TestProcessStart(t *testing.T) {
	r := &psRunner{out: "  4242 Fri Dec  4 10:00:00 2026     xcodebuild test-without-building\n"}
	got, err := ProcessStart(t.Context(), r, 4242)
	if err != nil || got != "Fri Dec 4 10:00:00 2026" {
		t.Fatalf("ProcessStart = %q, %v", got, err)
	}
	if want := []string{"ps", "-o", "pgid=,lstart=,command=", "-p", "4242"}; !reflect.DeepEqual(r.args, want) {
		t.Fatalf("ran %v, want %v", r.args, want)
	}
	if _, err := ProcessStart(t.Context(), &psRunner{err: errors.New("exit status 1")}, 4242); errcode.CodeOf(err) != errcode.DriverError {
		t.Fatalf("gone: err = %v", err)
	}
	if _, err := ProcessStart(t.Context(), &psRunner{}, 0); errcode.CodeOf(err) != errcode.InvalidInput {
		t.Fatalf("pid 0: err = %v", err)
	}
}

func TestWDAProcessPGIDPort(t *testing.T) {
	w := &WDAProcess{pgid: 77, port: 8123}
	if w.PGID() != 77 || w.Port() != 8123 {
		t.Fatalf("PGID, Port = %d, %d", w.PGID(), w.Port())
	}
}
