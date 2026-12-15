package cli

import (
	"testing"

	"github.com/pinsay-dev/fahis/internal/ecr"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// T36: on Windows os.Getenv("ECR_PARAM_WORD") also answers for a trace parameter named "word", so the guard must
// match the names without regard to case there, and exactly elsewhere.
func TestSecretEnvGuardMatchesNamesAsTheHost(t *testing.T) {
	allowed := []string{"ECR_PARAM_WORD"}
	for _, c := range []struct {
		name     string
		goos     string
		param    string
		fromFile bool
		denied   bool
	}{
		{"windows ignores case", "windows", "word", false, true},
		{"linux is exact", "linux", "word", false, false},
		{"a --params value is ordinary", "windows", "word", true, false},
		{"exact name on linux", "linux", "WORD", false, true},
		{"exact name on darwin", "darwin", "WORD", false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			params := []ecr.Param{{Name: c.param}}
			err := secretEnvGuard(c.goos, params, map[string]bool{c.param: c.fromFile}, allowed)
			if c.denied {
				if errcode.CodeOf(err) != errcode.PolicyDenied {
					t.Fatalf("err = %v, want POLICY_DENIED", err)
				}
			} else if err != nil {
				t.Fatalf("err = %v, want nil", err)
			}
		})
	}
	if err := secretEnvGuard("windows", []ecr.Param{{Name: "word", Secret: true}}, map[string]bool{}, allowed); err != nil {
		t.Fatalf("a secret parameter: %v", err)
	}
}
