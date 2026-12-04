package errcode

import (
	"errors"
	"fmt"
	"testing"
)

func TestCatalogComplete(t *testing.T) {
	for _, c := range All() {
		if _, ok := catalog[c]; !ok {
			t.Errorf("%s missing from catalog", c)
		}
	}
	if len(All()) != len(catalog) {
		t.Fatalf("All() has %d codes, catalog %d", len(All()), len(catalog))
	}
}

func TestSpecTable(t *testing.T) {
	cases := []struct {
		c    Code
		r    bool
		exit int
	}{
		{InvalidInput, false, 2}, {PolicyDenied, false, 5}, {UnsupportedCapability, false, 3},
		{SessionNotFound, false, 4}, {SessionBusy, true, 4}, {StaleReference, false, 1},
		{ElementNotFound, false, 1}, {AmbiguousSelector, false, 1}, {PreconditionFailed, false, 1},
		{AssertionFailed, false, 1}, {WaitTimeout, false, 1}, {ActionTimeout, false, 4},
		{UncertainOutcome, false, 4}, {InputVerificationUnavailable, false, 1}, {BaselineNotFound, false, 1},
		{RequestIDConflict, false, 2}, {ResourceLimit, true, 4}, {DriverError, false, 4}, {WorkerError, false, 4},
		{UnavailableFeature, false, 3}, {PrerequisiteMissing, false, 3},
	}
	for _, tc := range cases {
		if Retryable(tc.c) != tc.r || ExitCode(tc.c) != tc.exit {
			t.Errorf("%s: retryable=%v exit=%d, want %v %d", tc.c, Retryable(tc.c), ExitCode(tc.c), tc.r, tc.exit)
		}
	}
}

func TestWrapAndAs(t *testing.T) {
	base := errors.New("boom")
	err := fmt.Errorf("ctx: %w", Wrap(DriverError, "adb failed", base))
	e, ok := As(err)
	if !ok || e.Code != DriverError || !errors.Is(err, base) {
		t.Fatalf("As/Is failed: %v", err)
	}
	if New(UncertainOutcome, "x").Outcome != Unknown || New(InvalidInput, "x").Outcome != NotStarted {
		t.Fatal("default outcomes wrong")
	}
	if CodeOf(nil) != "" || CodeOf(base) != DriverError || CodeOf(err) != DriverError {
		t.Fatal("CodeOf wrong")
	}
}

func TestAggregate(t *testing.T) {
	cases := []struct {
		in   []int
		want int
	}{
		{nil, 0}, {[]int{0, 0}, 0}, {[]int{1, 3}, 3}, {[]int{1, 4, 3}, 4}, {[]int{4, 2}, 2},
		{[]int{2, 5}, 5}, {[]int{5, 130, 1}, 130},
	}
	for _, tc := range cases {
		if got := Aggregate(tc.in); got != tc.want {
			t.Errorf("Aggregate(%v)=%d want %d", tc.in, got, tc.want)
		}
	}
}
