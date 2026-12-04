package runner

import (
	"os"
	"strings"
	"testing"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

var coverNode = node{id: "cover", text: "Loading", bounds: goNode.bounds}

func coveredRun(t *testing.T, scene func(int) []node) (*TestResult, *fakeDriver) {
	t.Helper()
	op := newOpener(scene)
	p := writeTest(t, t.TempDir(), "a.fahis.yaml", "", tapGo+assertTitle)
	b, _ := os.ReadFile(p)
	_ = os.WriteFile(p, []byte(strings.Replace(string(b), "actionTimeoutMs: 300", "actionTimeoutMs: 600", 1)), 0o644)
	tr := runOne(t, testOptions(op), p)
	return tr, op.drivers[0]
}

// T328: a cover that goes away is waited out and the tap passes.
func TestCoveredTargetWaitedOut(t *testing.T) {
	tr, drv := coveredRun(t, func(n int) []node {
		if n <= 2 {
			return []node{titleNode, goNode, coverNode}
		}
		return []node{titleNode, goNode}
	})
	if tr.Result != Passed || drv.executeCount() != 1 {
		t.Fatalf("result=%s executed=%d attempt=%+v", tr.Result, drv.executeCount(), lastAttempt(tr))
	}
}

// T328: a cover that stays fails PRECONDITION_FAILED after actionTimeoutMs and nothing is dispatched.
func TestCoveredTargetStaysCovered(t *testing.T) {
	tr, drv := coveredRun(t, staticScene(titleNode, goNode, coverNode))
	s := stepByID(lastAttempt(tr), "go")
	if tr.Result != Failed || s == nil || s.ErrorCode != string(errcode.PreconditionFailed) || s.Outcome != "not_started" ||
		!strings.Contains(s.Message, "stayed covered by") || !strings.Contains(s.Message, `accessibilityId="cover"`) || drv.executeCount() != 0 {
		t.Fatalf("result=%s step=%+v executed=%d", tr.Result, s, drv.executeCount())
	}
}
