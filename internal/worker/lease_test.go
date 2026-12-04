package worker

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLeaseUnit(t *testing.T) {
	clk := newFakeClock()
	l := newLeases(clk)
	l.add("s1", "alice")
	if _, err := l.renew("s1", "bob"); err == nil {
		t.Fatal("another owner renewed the lease")
	}
	if _, err := l.begin("nope", "alice", func() {}); err == nil {
		t.Fatal("begin on an unknown lease")
	}
	cancelled := false
	tok, err := l.begin("s1", "alice", func() { cancelled = true })
	if err != nil {
		t.Fatal(err)
	}
	clk.Advance(LeaseTTL - time.Millisecond)
	if got := l.expire(); len(got) != 0 {
		t.Fatalf("expired early: %d", len(got))
	}
	clk.Advance(time.Millisecond)
	got := l.expire()
	if len(got) != 1 || !cancelled {
		t.Fatalf("expire = %d cancelled = %v", len(got), cancelled)
	}
	if _, err := l.renew("s1", "alice"); err == nil {
		t.Fatal("renewed an expired lease")
	}
	if _, err := l.begin("s1", "alice", func() {}); err == nil {
		t.Fatal("began a command on an expired lease")
	}
	if again := l.expire(); len(again) != 0 {
		t.Fatal("a lease expired twice")
	}
	l.end("s1", tok)
	l.remove("s1")
	if l.count() != 0 {
		t.Fatal("lease not removed")
	}
}

func TestLeaseExpiry(t *testing.T) {
	e := newEnv(t, nil)
	c := e.client("ctl-a")
	id := e.create(c)
	if st, env := e.command(c, id, "capture_screenshot", map[string]any{}); st != 200 || !env.OK {
		t.Fatalf("screenshot: %d %+v", st, env.Error)
	}
	dir := filepath.Join(e.home, "worker", "artifacts", "sessions", id)
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("artifact folder missing before expiry: %v", err)
	}
	d := e.op.last()

	e.clock.Advance(59 * time.Second)
	e.srv.Sweep()
	if d.closedCount() != 0 {
		t.Fatal("session closed at 59 s")
	}
	st, env := e.do(c, "POST", "/v1/sessions/"+id+"/heartbeat", nil)
	if st != 200 || !env.OK {
		t.Fatalf("heartbeat: %d %+v", st, env.Error)
	}
	var hb Heartbeat
	_ = jsonUnmarshal(env.Data, &hb)
	if hb.ExpiresInMs != 60000 {
		t.Fatalf("expiresInMs = %d", hb.ExpiresInMs)
	}

	e.clock.Advance(60 * time.Second)
	e.srv.Sweep()
	if d.closedCount() != 1 {
		t.Fatalf("driver closed %d times after expiry", d.closedCount())
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("artifact folder still there: %v", err)
	}
	st, env = e.command(c, id, "get_screen", map[string]any{})
	wantDenied(t, "command after expiry", st, env, 404, "SESSION_NOT_FOUND")
	st, env = e.do(c, "POST", "/v1/sessions/"+id+"/heartbeat", nil)
	wantDenied(t, "heartbeat after expiry", st, env, 404, "SESSION_NOT_FOUND")

	// Sweeping again does nothing, and the owner's DELETE is still idempotent.
	e.srv.Sweep()
	if d.closedCount() != 1 {
		t.Fatal("closed twice")
	}
	st, env = e.do(c, "DELETE", "/v1/sessions/"+id, nil)
	if st != 200 || !env.OK {
		t.Fatalf("delete after expiry: %d %+v", st, env.Error)
	}
	if e.srv.leases.count() != 0 {
		t.Fatal("lease left behind")
	}
}

func TestLeaseExpiryCancelsInFlight(t *testing.T) {
	e := newEnv(t, nil)
	e.op.block = true
	c := e.client("ctl-a")
	id := e.create(c)
	d := e.op.last()

	type result struct {
		status int
		env    Envelope
	}
	res := make(chan result, 1)
	go func() {
		st, env := e.command(c, id, "execute_batch", map[string]any{"actions": []any{
			map[string]any{"op": "tap", "target": map[string]any{"selector": map[string]any{"resourceId": "app:id/next"}}},
		}})
		res <- result{st, env}
	}()
	select {
	case <-d.started:
	case <-time.After(10 * time.Second):
		t.Fatal("Execute never started")
	}

	e.clock.Advance(LeaseTTL)
	e.srv.Sweep()
	select {
	case <-res:
	case <-time.After(10 * time.Second):
		t.Fatal("the in-flight command was not cancelled by lease expiry")
	}
	d.mu.Lock()
	errs := append([]error(nil), d.execErrs...)
	d.mu.Unlock()
	if len(errs) != 1 || errs[0] == nil {
		t.Fatalf("Execute did not see a cancelled context: %v", errs)
	}
	if d.closedCount() != 1 {
		t.Fatalf("driver closed %d times", d.closedCount())
	}
}
