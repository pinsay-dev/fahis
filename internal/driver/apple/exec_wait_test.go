//go:build !windows

package apple

import (
	"context"
	"testing"
	"time"
)

func runWithHook(ctx context.Context, name string, args ...string) (started bool, err error) {
	ctx = withStarted(ctx, func() { started = true })
	_, _, err = ExecRunner{}.Run(ctx, name, args, nil)
	return started, err
}

func TestExecRunnerStartedHook(t *testing.T) {
	t.Run("cancelled before start", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if started, err := runWithHook(ctx, "sleep", "5"); started || err == nil {
			t.Fatalf("started=%v err=%v, want no hook and an error", started, err)
		}
	})
	t.Run("fails after start", func(t *testing.T) {
		if started, err := runWithHook(t.Context(), "/bin/sh", "-c", "exit 3"); !started || err == nil {
			t.Fatalf("started=%v err=%v, want the hook and an error", started, err)
		}
	})
	t.Run("stopped by the deadline", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		defer cancel()
		if started, err := runWithHook(ctx, "sleep", "5"); !started || err == nil {
			t.Fatalf("started=%v err=%v, want the hook and an error", started, err)
		}
	})
}

func TestExecRunnerDoesNotWaitForDescendantPipes(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	start := time.Now()
	ExecRunner{}.Run(ctx, "sh", []string{"-c", "(sleep 6) & echo x"}, nil)
	if d := time.Since(start); d > 4*time.Second {
		t.Fatalf("Run took %v, want under 4s", d)
	}
}
