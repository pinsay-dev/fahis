package runner

import (
	"context"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/target"
)

// cloudDeviceOpener opens a fake session as one on a cloud device (cloud) or a local one.
type cloudDeviceOpener struct {
	target.Opener
	cloud bool
}

func (o cloudDeviceOpener) Open(ctx context.Context, opt target.Options) (*target.Opened, error) {
	op, err := o.Opener.Open(ctx, opt)
	if err == nil && o.cloud {
		op.Cloud = &target.CloudInfo{Provider: "testingbot", SessionID: "sid1"}
	}
	return op, err
}

// A fill on a TestingBot phone is about 30 calls to the hub, each a network round trip: one that works took over 15 s
// (10 of 24 on a Galaxy S25 at 440 ms a call) and failed ACTION_TIMEOUT although the text was in the field. On a cloud
// device the action gets cloudActionBudget more; it is still sent once, and one that never answers still fails.
func TestCloudActionGetsTimeForItsRoundTrips(t *testing.T) {
	run := func(t *testing.T, cloud bool, step string, took time.Duration) (StepResult, int) {
		sent := 0
		o := testOptions(cloudDeviceOpener{Opener: &fakeOpener{newDrv: func(int) *fakeDriver {
			return &fakeDriver{scene: staticScene(titleNode, goNode), executeCtx: func(ctx context.Context, _ driver.ResolvedAction) (driver.ActionResult, error) {
				sent++
				select {
				case <-time.After(took):
					return driver.ActionResult{Outcome: driver.OutcomeConfirmed}, nil
				case <-ctx.Done():
					return driver.ActionResult{}, ctx.Err()
				}
			}}
		}}, cloud: cloud})
		o.Timeout = 10 * time.Minute
		p := writeTest(t, t.TempDir(), "a.fahis.yaml", "", step+assertTitle)
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(strings.Replace(string(b), "actionTimeoutMs: 300", "actionTimeoutMs: 10000", 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		res, err := Run(t.Context(), []string{p}, o)
		if err != nil {
			t.Fatal(err)
		}
		return *stepByID(lastAttempt(&res.Tests[0]), "s"), sent
	}
	const tap, launch = "  - id: s\n    tap: {target: {selector: {accessibilityId: go}}}\n", "  - id: s\n    launch: {appId: \"$app\"}\n"
	const unknown = "; the action may or may not have happened"
	for name, tc := range map[string]struct {
		cloud bool
		step  string
		took  time.Duration
		want  string // "" = passed
	}{
		"cloud, 40 s":        {true, tap, 40 * time.Second, ""},
		"cloud, no answer":   {true, tap, time.Hour, "the driver did not answer within 45 s (actionTimeoutMs + 5 s + 30 s for a cloud device)" + unknown},
		"cloud launch, 40 s": {true, launch, 40 * time.Second, "the driver did not answer within 15 s (actionTimeoutMs + 5 s)" + unknown},
		"local, 40 s":        {false, tap, 40 * time.Second, "the driver did not answer within 15 s (actionTimeoutMs + 5 s)" + unknown},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, sent := run(t, tc.cloud, tc.step, tc.took)
				if sent != 1 {
					t.Fatalf("the action was sent %d times", sent)
				}
				if tc.want == "" && s.Status != StepPassed || tc.want != "" && (s.ErrorCode != string(errcode.ActionTimeout) || s.Outcome != string(errcode.Unknown) || s.Message != tc.want) {
					t.Fatalf("step = %+v", s)
				}
			})
		})
	}
}
