package session

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/action"
	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/redact"
	"github.com/pinsay-dev/fahis/internal/selector"
)

func sentObs() driver.RawObservation {
	in := rawButton("com.example:id/field", "", "h2", driver.Bounds{10, 100, 210, 180})
	in.Class = "android.widget.EditText"
	return sampleObs(rawButton("com.example:id/go", "Go", "h1", driver.Bounds{10, 10, 210, 90}), in)
}

func TestOnSentRecordsKeyCommandsAndText(t *testing.T) {
	d := newFakeDriver(sentObs())
	const wait = 12 * time.Millisecond
	d.executeHook = func(context.Context, driver.ResolvedAction) (driver.ActionResult, error) {
		time.Sleep(wait)
		return driver.ActionResult{Outcome: driver.OutcomeConfirmed}, nil
	}
	s := New("sess_sent", d, redact.Policy{}, time.Minute)
	defer s.Close(context.Background())

	var got []Sent
	actedAtCallback := true
	s.OnSent(func(x Sent) {
		if len(got) == 0 {
			actedAtCallback = !s.ActedAt().IsZero()
		}
		got = append(got, x)
	})

	rep := 3
	if _, _, err := s.Do(context.Background(), action.Action{Op: action.OpPressDPad, Key: "RIGHT", Repeat: &rep}, allowExample); err != nil {
		t.Fatalf("press_dpad: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("press_dpad sent %d, want 1: %+v", len(got), got)
	}
	if k := got[0]; k.Op != "press_dpad" || k.Key != "RIGHT" || k.Repeat != 3 || k.At.IsZero() || k.Took < wait || !k.Confirmed {
		t.Fatalf("press_dpad Sent = %+v", k)
	}
	if actedAtCallback {
		t.Fatal("OnSent must run before MarkActed")
	}

	const text = "TYPED-TEXT"
	field := &action.Target{Selector: &selector.Selector{Atom: selector.Atom{ResourceID: "com.example:id/field"}}}
	if _, _, err := s.Do(context.Background(), action.Action{Op: action.OpFill, Target: field, Text: ptrText(text)}, allowExample); err != nil {
		t.Fatalf("fill: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("fill sent %d, want 2", len(got))
	}
	if f := got[1]; f.Op != "fill" || f.Key != "" || f.Repeat != 1 || f.At.IsZero() || f.Took < wait || !f.Confirmed {
		t.Fatalf("fill Sent = %+v", f)
	}

	// A tap is not one of the noted ops.
	goTarget := &action.Target{Selector: &selector.Selector{Atom: selector.Atom{ResourceID: "com.example:id/go"}}}
	if _, _, err := s.Do(context.Background(), action.Action{Op: action.OpTap, Target: goTarget}, allowExample); err != nil {
		t.Fatalf("tap: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("tap sent %d, want 2", len(got))
	}

	if _, _, err := s.Do(context.Background(), action.Action{Op: action.OpEraseText, Target: field}, allowExample); err != nil {
		t.Fatalf("erase_text: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("erase_text sent %d, want 3", len(got))
	}
	if e := got[2]; e.Op != "erase_text" || e.Key != "" || e.Repeat != 1 || !e.Confirmed {
		t.Fatalf("erase_text Sent = %+v", e)
	}
	js, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(js), text) {
		t.Fatalf("Sent JSON holds the text: %s", js)
	}

	s.OnSent(nil)
	if _, _, err := s.Do(context.Background(), action.Action{Op: action.OpPressDPad, Key: "LEFT"}, allowExample); err != nil {
		t.Fatalf("press_dpad after OnSent(nil): %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("OnSent(nil) did not end the notes: %d", len(got))
	}
}

func TestSentTiming(t *testing.T) {
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	end := start.Add(100 * time.Millisecond)
	cases := []struct {
		name string
		at   time.Time
		want time.Time
		took time.Duration
	}{
		{"between", start.Add(40 * time.Millisecond), start.Add(40 * time.Millisecond), 60 * time.Millisecond},
		{"zero", time.Time{}, start, 100 * time.Millisecond},
		{"before the call", start.Add(-time.Hour), start, 100 * time.Millisecond},
		{"after the call", end.Add(time.Hour), start, 100 * time.Millisecond},
		{"at start", start, start, 100 * time.Millisecond},
		{"at end", end, end, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			at, took := sentTiming(start, end, driver.ActionResult{DispatchedAt: c.at})
			if !at.Equal(c.want) || took != c.took {
				t.Fatalf("sentTiming = (%v, %v), want (%v, %v)", at, took, c.want, c.took)
			}
		})
	}
}

func TestOnSentTakesTheDriversSendTime(t *testing.T) {
	d := newFakeDriver(sentObs())
	var sent time.Time
	d.executeHook = func(context.Context, driver.ResolvedAction) (driver.ActionResult, error) {
		sent = time.Now().UTC()
		return driver.ActionResult{Outcome: driver.OutcomeConfirmed, DispatchedAt: sent}, nil
	}
	s := New("sess_sent_time", d, redact.Policy{}, time.Minute)
	defer s.Close(context.Background())

	var got []Sent
	s.OnSent(func(x Sent) { got = append(got, x) })

	if _, _, err := s.Do(context.Background(), action.Action{Op: action.OpPressDPad, Key: "RIGHT"}, allowExample); err != nil {
		t.Fatalf("press_dpad: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("press_dpad sent %d, want 1: %+v", len(got), got)
	}
	if k := got[0]; !k.At.Equal(sent) {
		t.Fatalf("At = %v, want the driver's send time %v", k.At, sent)
	}
}

func ptrText(s string) *string { return &s }

func TestOnSentConfirmsOnlyConfirmedOutcomes(t *testing.T) {
	cases := map[string]struct {
		hook func(context.Context) (driver.ActionResult, error)
		want bool
	}{
		"confirmed": {
			func(context.Context) (driver.ActionResult, error) {
				return driver.ActionResult{Outcome: driver.OutcomeConfirmed}, nil
			}, true,
		},
		"failed outcome": {
			func(context.Context) (driver.ActionResult, error) {
				return driver.ActionResult{Outcome: driver.OutcomeFailed}, nil
			}, false,
		},
		"unknown outcome": {
			func(context.Context) (driver.ActionResult, error) {
				return driver.ActionResult{Outcome: driver.OutcomeUnknown}, nil
			}, false,
		},
		"driver error": {
			func(context.Context) (driver.ActionResult, error) {
				return driver.ActionResult{Outcome: driver.OutcomeFailed}, errors.New("no reply")
			}, false,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			d := newFakeDriver(sentObs())
			d.executeHook = func(_ context.Context, _ driver.ResolvedAction) (driver.ActionResult, error) {
				return tc.hook(context.Background())
			}
			s := New("sess_sent_outcome", d, redact.Policy{}, time.Minute)
			defer s.Close(context.Background())
			var got []Sent
			s.OnSent(func(x Sent) { got = append(got, x) })
			_, _, _ = s.Do(context.Background(), action.Action{Op: action.OpPressDPad, Key: "SELECT"}, allowExample)
			if len(got) != 1 {
				t.Fatalf("sent %d, want 1", len(got))
			}
			if x := got[0]; x.Confirmed != tc.want || x.Op != "press_dpad" || x.Key != "SELECT" || x.Repeat != 1 {
				t.Fatalf("Sent = %+v, want confirmed %v", x, tc.want)
			}
		})
	}
}
