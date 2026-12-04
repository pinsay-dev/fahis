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
	wda := "/Applications/Xcode.app/Contents/Developer/usr/bin/xcodebuild test-without-building -project /h/cache/wda/WebDriverAgent.xcodeproj -scheme WebDriverAgentRunner -destination id=" + udid + " -derivedDataPath /h/dd USE_PORT=8100\n"
	cases := []struct {
		name string
		out  string
		err  error
		want bool
		code errcode.Code
	}{
		{"wda for udid", wda, nil, true, ""},
		{"other simulator", "xcodebuild test-without-building -destination id=BBBBBBBB-1111-2222-3333-444444444444\n", nil, false, ""},
		{"build not test", "xcodebuild build-for-testing -destination id=" + udid + "\n", nil, false, ""},
		{"not xcodebuild", "/bin/sleep test-without-building id=" + udid + "\n", nil, false, ""},
		{"process gone", "", errors.New("ps: exit status 1"), false, ""},
		{"ps missing", "", exec.ErrNotFound, false, errcode.DriverError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &psRunner{out: tc.out, err: tc.err}
			got, err := WDAGroupMatches(t.Context(), r, 4242, udid)
			if tc.code != "" {
				if errcode.CodeOf(err) != tc.code {
					t.Fatalf("err = %v, want %s", err, tc.code)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("WDAGroupMatches = %v, %v; want %v", got, err, tc.want)
			}
			if want := []string{"ps", "-o", "command=", "-p", "4242"}; !reflect.DeepEqual(r.args, want) {
				t.Fatalf("ran %v, want %v", r.args, want)
			}
		})
	}
	r := &psRunner{out: wda}
	if got, err := WDAGroupMatches(t.Context(), r, 0, udid); got || err != nil || r.runs != 0 {
		t.Fatalf("pgid 0: %v, %v, runs %d", got, err, r.runs)
	}
}

func TestWDAProcessPGIDPort(t *testing.T) {
	w := &WDAProcess{pgid: 77, port: 8123}
	if w.PGID() != 77 || w.Port() != 8123 {
		t.Fatalf("PGID, Port = %d, %d", w.PGID(), w.Port())
	}
}
