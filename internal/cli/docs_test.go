package cli

import (
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

func TestDocsListAndRead(t *testing.T) {
	isolateEnv(t)
	code, out, errOut := runCLI("docs")
	if code != errcode.ExitOK || !strings.Contains(out, "yaml-tests") || !strings.Contains(out, "\n\nRead one with: fahis docs <topic>\n") {
		t.Fatalf("list: exit %d\n%s\n%s", code, out, errOut)
	}
	code, out, errOut = runCLI("docs", "yaml-tests")
	if code != errcode.ExitOK || !strings.HasPrefix(out, "# ") {
		t.Fatalf("read: exit %d\n%.80s\n%s", code, out, errOut)
	}
	code, _, errOut = runCLI("docs", "no-such-topic")
	if code != errcode.ExitInvalidInput || !strings.Contains(errOut, "unknown docs topic") {
		t.Fatalf("unknown: exit %d\n%s", code, errOut)
	}
}
