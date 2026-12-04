package android

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/errcode"
)

// fakeUIA2Transport answers /status, POST /session and DELETE /session/{id} without sockets. When blockStatus is
// set, /status blocks until the request context ends.
type fakeUIA2Transport struct {
	blockStatus bool
	statusCalls atomic.Int32
}

func (f *fakeUIA2Transport) RoundTrip(r *http.Request) (*http.Response, error) {
	respond := func(body string) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: r}, nil
	}
	switch {
	case strings.HasSuffix(r.URL.Path, "/status"):
		f.statusCalls.Add(1)
		if f.blockStatus {
			<-r.Context().Done()
			return nil, r.Context().Err()
		}
		return respond(`{"sessionId":"None","value":{"ready":true,"message":"UiAutomator2 Server is ready"}}`)
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/session"):
		return respond(`{"sessionId":"sid-1","value":{"sessionId":"sid-1","capabilities":{}}}`)
	case r.Method == http.MethodDelete:
		return respond(`{"sessionId":"sid-1","value":null}`)
	}
	return &http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader(`{"value":{"error":"unknown command","message":"x"}}`)), Header: http.Header{}, Request: r}, nil
}

// fakeInstrumentation stands in for "am instrument -w": it runs until killed.
func fakeInstrumentation(killed *atomic.Int32) func(string, io.Writer) (<-chan error, func(), error) {
	return func(string, io.Writer) (<-chan error, func(), error) {
		done := make(chan error, 1)
		return done, func() {
			if killed.Add(1) == 1 {
				done <- nil
			}
		}, nil
	}
}

func startTestServer(t *testing.T, dev *fakeDevice, tr http.RoundTripper, killed *atomic.Int32) *UIA2Server {
	t.Helper()
	return &UIA2Server{
		ADB:        NewADB("adb", dev),
		Serial:     "emulator-5556",
		transport:  tr,
		instrument: fakeInstrumentation(killed),
	}
}

func TestUIA2StartUsesAdbAllocatedPort(t *testing.T) {
	dev := newFakeDevice()
	var killed atomic.Int32
	srv := startTestServer(t, dev, &fakeUIA2Transport{}, &killed)
	client, stop, err := srv.Start(context.Background())
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if !argsHave(dev.snapshot()[2], "forward", "--no-rebind", "tcp:0", "tcp:6790") {
		t.Fatalf("forward argv = %q, want --no-rebind tcp:0 tcp:6790", dev.snapshot()[2])
	}
	if len(dev.forwards) != 1 {
		t.Fatalf("forwards = %v", dev.forwards)
	}
	for local := range dev.forwards {
		if want := "http://127.0.0.1:" + strings.TrimPrefix(local, "tcp:") + "/wd/hub"; client.BaseURL != want {
			t.Fatalf("BaseURL = %s, want %s", client.BaseURL, want)
		}
	}
	if err := stop(context.Background()); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if len(dev.forwards) != 0 || killed.Load() != 1 {
		t.Fatalf("after stop: forwards=%v killed=%d", dev.forwards, killed.Load())
	}
}

// Finding 11: stop called with an already-cancelled context still removes the forward.
func TestUIA2StopWithCancelledContextStillCleansUp(t *testing.T) {
	dev := newFakeDevice()
	var killed atomic.Int32
	srv := startTestServer(t, dev, &fakeUIA2Transport{}, &killed)
	_, stop, err := srv.Start(context.Background())
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := stop(ctx); err != nil {
		t.Fatalf("stop(cancelled ctx): %v", err)
	}
	if len(dev.forwards) != 0 {
		t.Fatalf("forward left behind after stop with a cancelled context: %v", dev.forwards)
	}
}

// Finding 11: a failed forward removal stays pending; the next stop retries it and succeeds.
func TestUIA2StopRetriesFailedForwardRemoval(t *testing.T) {
	dev := newFakeDevice()
	var killed atomic.Int32
	srv := startTestServer(t, dev, &fakeUIA2Transport{}, &killed)
	_, stop, err := srv.Start(context.Background())
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	dev.mu.Lock()
	dev.failRemove = 1
	dev.mu.Unlock()
	if err := stop(context.Background()); err == nil {
		t.Fatal("first stop: want the removal error")
	}
	if len(dev.forwards) != 1 {
		t.Fatalf("forward should still exist after a failed removal: %v", dev.forwards)
	}
	if err := stop(context.Background()); err != nil {
		t.Fatalf("second stop: %v", err)
	}
	if len(dev.forwards) != 0 {
		t.Fatalf("forward left after retry: %v", dev.forwards)
	}
	if killed.Load() != 1 {
		t.Fatalf("instrumentation killed %d times, want 1", killed.Load())
	}
	if err := stop(context.Background()); err != nil {
		t.Fatalf("third stop: %v", err)
	}
}

// Finding 11: cancelling the caller's context during Start still removes the forward and stops instrumentation.
func TestUIA2StartCancelledCleansUp(t *testing.T) {
	dev := newFakeDevice()
	var killed atomic.Int32
	tr := &fakeUIA2Transport{blockStatus: true}
	srv := startTestServer(t, dev, tr, &killed)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for tr.statusCalls.Load() == 0 {
			time.Sleep(time.Millisecond)
		}
		cancel()
	}()
	_, _, err := srv.Start(ctx)
	if err == nil {
		t.Fatal("Start succeeded after cancellation")
	}
	if errcode.CodeOf(err) != errcode.ActionTimeout {
		t.Fatalf("code = %v, want ACTION_TIMEOUT (err=%v)", errcode.CodeOf(err), err)
	}
	if len(dev.forwards) != 0 {
		t.Fatalf("forward left after cancelled Start: %v", dev.forwards)
	}
	if killed.Load() != 1 {
		t.Fatalf("instrumentation killed %d times, want 1", killed.Load())
	}
}

// Finding 11: when cleanup after a failed Start fails, the cleanup error is returned, not dropped.
func TestUIA2StartFailureReportsCleanupError(t *testing.T) {
	dev := newFakeDevice()
	dev.failRemove = 1
	var killed atomic.Int32
	tr := &fakeUIA2Transport{blockStatus: true}
	srv := startTestServer(t, dev, tr, &killed)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, _, err := srv.Start(ctx)
	if err == nil || !strings.Contains(err.Error(), "transient failure") {
		t.Fatalf("Start error = %v, want it to include the forward removal failure", err)
	}
}
