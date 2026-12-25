package session

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/selector"
)

func seenContains(values []string, s string) bool {
	for _, v := range values {
		if v == s {
			return true
		}
	}
	return false
}

func passwordField(id, text string, b driver.Bounds) *driver.RawNode {
	n := rawField(id, text, "h-"+id, b)
	n.Password = true
	return n
}

func seenScreen() driver.RawObservation {
	return sampleObs(
		passwordField("com.example:id/secret", "element-sensitive-text", driver.Bounds{10, 10, 510, 90}),
		rawLabel("com.example:id/plain", "ordinary-text", driver.Bounds{10, 110, 510, 190}),
		rawField("com.example:id/field", "", "h-field", driver.Bounds{10, 210, 510, 290}),
	)
}

func fillWithText(text string) action.Action {
	return action.Action{Op: action.OpFill, Target: &action.Target{
		Selector: &selector.Selector{Atom: selector.Atom{ResourceID: "com.example:id/field"}},
	}, Text: &text}
}

func TestSeenValuesTypedAndSensitive(t *testing.T) {
	d := newFakeDriver(seenScreen())
	s := New("sess_seen", d, redact.Policy{SecretValues: []string{"configured-secret"}}, time.Minute)
	defer s.Close(context.Background())

	store := &SeenStore{}
	s.KeepSeen(store)
	if _, err := s.Observe(context.Background()); err != nil {
		t.Fatalf("observe: %v", err)
	}
	if _, _, err := s.Do(context.Background(), fillWithText("typed-text"), allowExample); err != nil {
		t.Fatalf("fill: %v", err)
	}
	s.KeepSeen(store)

	values, complete := s.SeenValues()
	if !complete {
		t.Fatalf("complete = false, values = %q", values)
	}
	if len(values) == 0 || values[0] != "configured-secret" {
		t.Fatalf("values do not start with RedactPolicy secrets: %q", values)
	}
	if !seenContains(values, "typed-text") || !seenContains(values, "element-sensitive-text") {
		t.Fatalf("typed or sensitive text missing: %q", values)
	}
	if seenContains(values, "ordinary-text") {
		t.Fatalf("non-sensitive element text returned: %q", values)
	}
}

func TestSeenValuesWithoutKeepSeen(t *testing.T) {
	d := newFakeDriver(seenScreen())
	s := New("sess_seen_off", d, redact.Policy{}, time.Minute)
	defer s.Close(context.Background())

	if _, err := s.Observe(context.Background()); err != nil {
		t.Fatalf("observe: %v", err)
	}
	if _, _, err := s.Do(context.Background(), fillWithText("typed-text"), allowExample); err != nil {
		t.Fatalf("fill: %v", err)
	}

	values, complete := s.SeenValues()
	if !complete {
		t.Fatalf("complete = false without KeepSeen, values = %q", values)
	}
	if len(values) != 0 {
		t.Fatalf("nothing must be remembered without KeepSeen: %q", values)
	}

	s.KeepSeen(&SeenStore{})
	if _, _, err := s.Do(context.Background(), fillWithText("later-text"), allowExample); err != nil {
		t.Fatalf("fill after KeepSeen: %v", err)
	}
	values, complete = s.SeenValues()
	if !complete || seenContains(values, "typed-text") || !seenContains(values, "later-text") {
		t.Fatalf("only what is typed after KeepSeen is remembered: complete %v, values %q", complete, values)
	}
}

func manySensitiveItems(n int) driver.RawObservation {
	children := make([]*driver.RawNode, n)
	for i := range children {
		children[i] = passwordField("com.example:id/secret", fmt.Sprintf("sensitive-value-%05d", i), driver.Bounds{0, 0, 100, 10})
	}
	return sampleObs(children...)
}

func TestSeenValuesIncompleteOverLimits(t *testing.T) {
	t.Run("more than 5000 values", func(t *testing.T) {
		d := newFakeDriver(manySensitiveItems(5001))
		s := New("sess_seen_limit", d, redact.Policy{}, time.Minute)
		defer s.Close(context.Background())

		s.KeepSeen(&SeenStore{})
		if _, err := s.Observe(context.Background()); err != nil {
			t.Fatalf("observe: %v", err)
		}
		values, complete := s.SeenValues()
		if complete {
			t.Fatalf("complete = true with %d values", len(values))
		}
		if len(values) != 5000 {
			t.Fatalf("kept %d values, want 5000", len(values))
		}

		d.setObservation(sampleObs(passwordField("com.example:id/secret", "after-refusal", driver.Bounds{0, 0, 100, 10})))
		if _, err := s.Observe(context.Background()); err != nil {
			t.Fatalf("observe after refusal: %v", err)
		}
		values, complete = s.SeenValues()
		if complete || len(values) != 5000 || seenContains(values, "after-refusal") {
			t.Fatalf("a value was stored after a refusal: complete %v, %d values, after-refusal %v",
				complete, len(values), seenContains(values, "after-refusal"))
		}
	})

	t.Run("more than 1 MiB", func(t *testing.T) {
		d := newFakeDriver(seenScreen())
		s := New("sess_seen_bytes", d, redact.Policy{}, time.Minute)
		defer s.Close(context.Background())

		s.KeepSeen(&SeenStore{})
		for i := 0; i < 17; i++ {
			text := strings.Repeat(string(rune('a'+i)), 65536)
			if _, _, err := s.Do(context.Background(), fillWithText(text), allowExample); err != nil {
				t.Fatalf("fill %d: %v", i, err)
			}
		}
		values, complete := s.SeenValues()
		if complete {
			t.Fatalf("complete = true with %d values over 1 MiB", len(values))
		}
	})
}

func TestSeenValuesIncompleteAfterUnredactableObservation(t *testing.T) {
	children := make([]*driver.RawNode, 50000)
	for i := range children {
		children[i] = rawLabel("com.example:id/n", "", driver.Bounds{0, 0, 10, 10})
	}
	d := newFakeDriver(sampleObs(children...))
	s := New("sess_seen_bad", d, redact.Policy{}, time.Minute)
	defer s.Close(context.Background())

	s.KeepSeen(&SeenStore{})
	if _, err := s.Observe(context.Background()); err == nil {
		t.Fatal("observation with more nodes than the distiller takes succeeded")
	}
	values, complete := s.SeenValues()
	if complete {
		t.Fatalf("complete = true after an observation that could not be redacted, values = %q", values)
	}
}

func TestSeenValuesFailedFillText(t *testing.T) {
	d := newFakeDriver(seenScreen())
	d.executeHook = func(context.Context, driver.ResolvedAction) (driver.ActionResult, error) {
		return driver.ActionResult{Outcome: driver.OutcomeFailed}, errors.New("transport failed")
	}
	s := New("sess_seen_fail", d, redact.Policy{}, time.Minute)
	defer s.Close(context.Background())

	s.KeepSeen(&SeenStore{})
	if _, _, err := s.Do(context.Background(), fillWithText("failed-fill-text"), allowExample); err == nil {
		t.Fatal("failed fill returned a nil error")
	}
	values, complete := s.SeenValues()
	if !complete {
		t.Fatalf("complete = false after a failed fill, values = %q", values)
	}
	if !seenContains(values, "failed-fill-text") {
		t.Fatalf("failed fill text not remembered: %q", values)
	}
}

// The sessions of one run share a store: a later one masks what an earlier one typed.
func TestSeenValuesSharedByTheSessionsOfARun(t *testing.T) {
	store := &SeenStore{}
	first := New("sess_seen_first", newFakeDriver(seenScreen()), redact.Policy{}, time.Minute)
	first.KeepSeen(store)
	if _, _, err := first.Do(context.Background(), fillWithText("typed-before"), allowExample); err != nil {
		t.Fatalf("fill: %v", err)
	}
	first.Close(context.Background())
	second := New("sess_seen_second", newFakeDriver(seenScreen()), redact.Policy{}, time.Minute)
	defer second.Close(context.Background())
	second.KeepSeen(store)
	if values, complete := second.SeenValues(); !complete || !seenContains(values, "typed-before") {
		t.Fatalf("complete %v, %d values, want the text of the first session", complete, len(values))
	}
}
