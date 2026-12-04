package runner

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/selector"
	"github.com/pinsay-dev/fahis/internal/session"
	"github.com/pinsay-dev/fahis/internal/snapshot"
	"github.com/pinsay-dev/fahis/internal/target"
	"github.com/pinsay-dev/fahis/internal/testspec"
)

type slowReadObserver struct {
	target.Stepper
	read func(context.Context) (*snapshot.Snapshot, error)
}

func (o slowReadObserver) Observe(ctx context.Context) (*snapshot.Snapshot, error) {
	return o.read(ctx)
}
func (o slowReadObserver) ObserveWith(ctx context.Context, _ driver.ObserveOptions) (*snapshot.Snapshot, error) {
	return o.read(ctx)
}

type slowReadSeeded struct {
	slowReadObserver
	seed *snapshot.Snapshot
}

func (o slowReadSeeded) Latest() (*snapshot.Snapshot, bool) { return o.seed, true }

func TestAwaitActionableSlowReadAfterDeadlineIsTimeout(t *testing.T) {
	for _, seeded := range []bool{true, false} {
		t.Run(map[bool]string{true: "seeded", false: "unseeded"}[seeded], func(t *testing.T) {
			s := session.New("boundary", &fakeDriver{scene: staticScene(goNode)}, redact.Policy{}, 0)
			defer s.Close(context.Background())
			first, err := s.Observe(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			count := 0
			o := slowReadObserver{read: func(ctx context.Context) (*snapshot.Snapshot, error) {
				count++
				if seeded || count > 1 {
					select {
					case <-time.After(250 * time.Millisecond):
					case <-ctx.Done():
						return nil, ctx.Err()
					}
				}
				snap := *first
				snap.CapturedAt = time.Now().UTC()
				return &snap, nil
			}}
			var stepper target.Stepper = o
			if seeded {
				stepper = slowReadSeeded{slowReadObserver: o, seed: first}
			}
			e := &executor{sess: stepper, t: &testspec.Test{Defaults: testspec.Defaults{ActionTimeoutMs: 20, PollMs: 200}}}
			start := time.Now()
			err = e.awaitActionable(context.Background(), selector.Selector{Atom: selector.Atom{ResourceID: "go"}}, "tap")
			if errcode.CodeOf(err) != errcode.ActionTimeout {
				t.Fatalf("accepted after %s with actionTimeoutMs=20 and pollMs=200: err=%v", time.Since(start), err)
			}
		})
	}
}

func TestSlowReadAfterActionDeadlineDispatchesNothing(t *testing.T) {
	for _, seeded := range []bool{true, false} {
		t.Run(map[bool]string{true: "seeded", false: "unseeded"}[seeded], func(t *testing.T) {
			op := newOpener(func(n int) []node {
				if n == 2 {
					time.Sleep(250 * time.Millisecond)
				}
				return []node{titleNode, goNode}
			})
			steps := tapGo + assertTitle
			if seeded {
				steps = assertTitle + tapGo
			}
			path := writeTest(t, t.TempDir(), "a.fahis.yaml", "", steps)
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			body := strings.Replace(string(b), "pollMs: 50", "pollMs: 200", 1)
			body = strings.Replace(body, "actionTimeoutMs: 300", "actionTimeoutMs: 20", 1)
			if err := os.WriteFile(path, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			tr := runOne(t, testOptions(op), path)
			step := stepByID(lastAttempt(tr), "go")
			if op.driverAt(0).executeCount() != 0 || step == nil || step.ErrorCode != string(errcode.ActionTimeout) {
				t.Fatalf("dispatch count=%d result=%s tap=%+v", op.driverAt(0).executeCount(), tr.Result, step)
			}
		})
	}
}
