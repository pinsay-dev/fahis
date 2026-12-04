//go:build !windows

package apple

import (
	"context"
	"testing"
	"time"
)

func TestExecRunnerDoesNotWaitForDescendantPipes(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	start := time.Now()
	ExecRunner{}.Run(ctx, "sh", []string{"-c", "(sleep 6) & echo x"}, nil)
	if d := time.Since(start); d > 4*time.Second {
		t.Fatalf("Run took %v, want under 4s", d)
	}
}
