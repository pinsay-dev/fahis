package doctor

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/i18n"
)

func TestCheckHostGatekeeper(t *testing.T) {
	const exe = "/opt/fahis/bin/fahis"
	tests := []struct {
		name    string
		goos    string
		exeErr  error
		quar    bool
		quarErr error
		want    Status
		fix     bool
	}{
		{name: "linux", goos: "linux", want: NotApplicable},
		{name: "darwin quarantined", goos: "darwin", quar: true, want: Warn, fix: true},
		{name: "darwin clean", goos: "darwin", want: Pass},
		{name: "darwin quarantine read error", goos: "darwin", quarErr: errors.New("boom"), want: Warn, fix: true},
		{name: "darwin executable error", goos: "darwin", exeErr: errors.New("no exe"), want: Warn, fix: true},
	}
	for _, tc := range tests {
		for _, lang := range []i18n.Lang{i18n.AR, i18n.EN} {
			t.Run(tc.name+"/"+string(lang), func(t *testing.T) {
				env := Env{
					Lang: lang,
					GOOS: tc.goos,
					executable: func() (string, error) {
						return exe, tc.exeErr
					},
					quarantined: func(string) (bool, error) { return tc.quar, tc.quarErr },
				}
				r := checkHostGatekeeper(context.Background(), env)
				if r.ID != "host.gatekeeper" || r.Status != tc.want {
					t.Fatalf("got %s %s, want host.gatekeeper %s", r.ID, r.Status, tc.want)
				}
				if strings.TrimSpace(r.Summary) == "" {
					t.Fatal("empty summary")
				}
				if tc.fix {
					if !strings.Contains(r.Fix, "xattr -d com.apple.quarantine") {
						t.Fatalf("fix lacks xattr command: %q", r.Fix)
					}
					if tc.exeErr == nil && !strings.Contains(r.Fix, exe) {
						t.Fatalf("fix lacks exe path: %q", r.Fix)
					}
				} else if r.Fix != "" {
					t.Fatalf("unexpected fix %q", r.Fix)
				}
			})
		}
	}
}
