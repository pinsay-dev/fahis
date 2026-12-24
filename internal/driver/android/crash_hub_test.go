package android

import (
	"context"
	"errors"
	"testing"

	"github.com/pinsay-dev/fahis/internal/driver"
)

// hubDriver is a Driver whose pidof cannot tell (a phone behind a hub) and whose AppState is a fake that counts its
// calls and answers the scripted state or error.
func hubDriver(state *int, stateErr *error, calls *int) *Driver {
	d := New(Config{Platform: driver.Android, AppID: "com.x"})
	d.pidOf = func(context.Context, string) (string, bool) { return "", false }
	d.cfg.AppState = func(context.Context, string) (int, error) {
		*calls++
		return *state, *stateErr
	}
	return d
}

func TestHubCrash_EndedAfterSeenInFront(t *testing.T) {
	ctx := context.Background()
	state, err, calls := 1, error(nil), 0
	d := hubDriver(&state, &err, &calls)
	if got, _, _ := d.checkCrash(ctx, "com.x"); got != "" {
		t.Fatalf("in front: %q", got)
	}
	got, changed, _ := d.checkCrash(ctx, "com.android.launcher")
	if got != HubEndedDetail || changed {
		t.Fatalf("after leaving: %q, changed %v", got, changed)
	}
	n := calls
	if again, ch, _ := d.checkCrash(ctx, "com.other"); again != HubEndedDetail || ch {
		t.Fatalf("latched: %q, changed %v", again, ch)
	}
	if calls != n {
		t.Fatalf("AppState asked again after the latch: %d -> %d", n, calls)
	}
}

func TestHubCrash_NotSeenInFrontYet(t *testing.T) {
	state, err, calls := 1, error(nil), 0
	d := hubDriver(&state, &err, &calls)
	if got, _, _ := d.checkCrash(context.Background(), "com.android.launcher"); got != "" || calls != 0 {
		t.Fatalf("got %q, calls %d", got, calls)
	}
}

func TestHubCrash_BackgroundIsNoCrash(t *testing.T) {
	ctx := context.Background()
	state, err, calls := 3, error(nil), 0
	d := hubDriver(&state, &err, &calls)
	d.checkCrash(ctx, "com.x")
	if got, _, _ := d.checkCrash(ctx, "com.other"); got != "" {
		t.Fatalf("state 3: %q", got)
	}
	state = 4
	if got, _, _ := d.checkCrash(ctx, "com.other"); got != "" {
		t.Fatalf("state 4: %q", got)
	}
}

func TestHubCrash_AppInFrontAsksNothing(t *testing.T) {
	ctx := context.Background()
	state, err, calls := 1, error(nil), 0
	d := hubDriver(&state, &err, &calls)
	for i := 0; i < 3; i++ {
		if got, _, _ := d.checkCrash(ctx, "com.x"); got != "" {
			t.Fatalf("call %d: %q", i, got)
		}
	}
	if calls != 0 {
		t.Fatalf("AppState called %d times", calls)
	}
}

func TestHubCrash_StateErrorIsNoCrash(t *testing.T) {
	ctx := context.Background()
	state, err, calls := 1, errors.New("hub down"), 0
	d := hubDriver(&state, &err, &calls)
	d.checkCrash(ctx, "com.x")
	if got, _, _ := d.checkCrash(ctx, "com.other"); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestHubCrash_ResetForgets(t *testing.T) {
	ctx := context.Background()
	state, err, calls := 1, error(nil), 0
	d := hubDriver(&state, &err, &calls)
	d.checkCrash(ctx, "com.x")
	d.resetPID() // the driver itself stopped the app
	if got, _, _ := d.checkCrash(ctx, "com.other"); got != "" {
		t.Fatalf("after reset: %q", got)
	}
	d.checkCrash(ctx, "com.x")
	if got, _, _ := d.checkCrash(ctx, "com.other"); got != HubEndedDetail {
		t.Fatalf("latch: %q", got)
	}
	d.resetPID()
	if got, _, _ := d.checkCrash(ctx, "com.other"); got != "" {
		t.Fatalf("latch after reset: %q", got)
	}
}

func TestHubCrash_UnknownFocus(t *testing.T) {
	ctx := context.Background()
	state, err, calls := 1, error(nil), 0
	d := hubDriver(&state, &err, &calls)
	d.checkCrash(ctx, "com.x")
	if got, _, _ := d.checkCrash(ctx, ""); got != "" || calls != 0 {
		t.Fatalf("got %q, calls %d", got, calls)
	}
}

func TestHubCrash_NoStateReader(t *testing.T) {
	ctx := context.Background()
	state, err, calls := 1, error(nil), 0
	d := hubDriver(&state, &err, &calls)
	d.cfg.AppState = nil
	d.checkCrash(ctx, "com.x")
	if got, _, _ := d.checkCrash(ctx, "com.other"); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestHubCrash_PidofWins(t *testing.T) {
	ctx := context.Background()
	state, err, calls := 1, error(nil), 0
	d := hubDriver(&state, &err, &calls)
	d.pidOf = func(context.Context, string) (string, bool) { return "123", true }
	d.checkCrash(ctx, "com.x")
	d.checkCrash(ctx, "com.other")
	if calls != 0 {
		t.Fatalf("AppState called %d times", calls)
	}
}

// An AppState that cannot answer leaves the crash state unread: AppCrash empty says nothing, and the next read decides.
func TestHubCrash_StateUnread(t *testing.T) {
	ctx := context.Background()
	state, err, calls := 1, error(nil), 0
	d := hubDriver(&state, &err, &calls)
	if got, _, unread := d.checkCrash(ctx, "com.x"); got != "" || unread {
		t.Fatalf("in front: %q, unread %v", got, unread)
	}
	err = errors.New("hub busy")
	if got, _, unread := d.checkCrash(ctx, "com.other"); got != "" || !unread {
		t.Fatalf("state unread: %q, unread %v", got, unread)
	}
	err = nil
	if got, _, unread := d.checkCrash(ctx, "com.other"); got != HubEndedDetail || unread {
		t.Fatalf("state 1: %q, unread %v", got, unread)
	}
}

func TestHubCrash_StateReadIsNotUnread(t *testing.T) {
	ctx := context.Background()
	state, err, calls := 3, error(nil), 0
	d := hubDriver(&state, &err, &calls)
	d.checkCrash(ctx, "com.x")
	if got, _, unread := d.checkCrash(ctx, "com.other"); got != "" || unread {
		t.Fatalf("state 3: %q, unread %v", got, unread)
	}
}
