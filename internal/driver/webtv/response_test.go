package webtv

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"math"
	"net"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pinsay-dev/fahis/internal/driver"
	"github.com/pinsay-dev/fahis/internal/errcode"
)

// ---- SlowCPU, against the table fake ----

// cpuTable models a page that runs the fixed script in n/2000 ms, slowed by factor(rate) while throttled.
func cpuTable(factor func(rate int) float64, onSlow func()) func(string, json.RawMessage) cdpReply {
	var mu sync.Mutex
	rate := 1
	return func(m string, p json.RawMessage) cdpReply {
		mu.Lock()
		defer mu.Unlock()
		switch m {
		case "Emulation.setCPUThrottlingRate":
			var in struct{ Rate int }
			_ = json.Unmarshal(p, &in)
			rate = in.Rate
			return cdpReply{result: map[string]any{}}
		case "Runtime.evaluate":
			var in struct{ Expression string }
			_ = json.Unmarshal(p, &in)
			i := strings.LastIndex(in.Expression, ")({")
			var args struct{ N int }
			_ = json.Unmarshal([]byte(strings.TrimSuffix(in.Expression[i+2:], ")")), &args)
			ms := float64(args.N) / 2000
			if rate > 1 {
				ms *= factor(rate)
				if onSlow != nil {
					onSlow()
				}
			}
			return cdpReply{result: map[string]any{"result": map[string]any{"type": "string", "value": json.Number(trimFloat(ms)).String()}}}
		}
		return cdpReply{code: -32601, msg: "unknown"}
	}
}

func trimFloat(v float64) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func slowDriver(t *testing.T, table func(string, json.RawMessage) cdpReply) (*Driver, *fakeCDP) {
	t.Helper()
	f := newFakeCDP(t, table)
	return &Driver{client: dialFake(t, f), opts: Options{Platform: driver.Tizen}}, f
}

func throttleRates(f *fakeCDP) []int {
	var out []int
	for _, c := range f.methods() {
		if c.Method == "Emulation.setCPUThrottlingRate" {
			var in struct{ Rate int }
			_ = json.Unmarshal(c.Params, &in)
			out = append(out, in.Rate)
		}
	}
	return out
}

func TestSlowCPURateOneSendsNothing(t *testing.T) {
	d, f := slowDriver(t, cpuTable(func(int) float64 { return 1 }, nil))
	m, restore, err := d.SlowCPU(context.Background(), 1)
	if err != nil || m != 1 || restore() != nil || restore() != nil {
		t.Fatalf("%v %v", m, err)
	}
	if n := len(f.methods()); n != 0 {
		t.Fatalf("%d commands sent", n)
	}
}

func TestSlowCPUMeasuresTheRatio(t *testing.T) {
	d, f := slowDriver(t, cpuTable(func(int) float64 { return 2.3 }, nil))
	m, restore, err := d.SlowCPU(context.Background(), 4)
	if err != nil || math.Abs(m-2.3) > 1e-9 {
		t.Fatalf("measured %v, err %v", m, err)
	}
	if got := throttleRates(f); len(got) != 1 || got[0] != 4 {
		t.Fatalf("rates %v", got)
	}
	if err := restore(); err != nil {
		t.Fatal(err)
	}
	if err := restore(); err != nil {
		t.Fatal(err)
	}
	if got := throttleRates(f); len(got) != 2 || got[1] != 1 {
		t.Fatalf("rates after restore (twice) %v", got)
	}
}

func TestSlowCPUCalibrates(t *testing.T) {
	// 100000 rounds take 50 ms here: the count must come down to land in 18 to 24 ms.
	d, f := slowDriver(t, cpuTable(func(int) float64 { return 3 }, nil))
	if _, _, err := d.SlowCPU(context.Background(), 3); err != nil {
		t.Fatal(err)
	}
	var ns []int
	for _, c := range f.methods() {
		if c.Method == "Runtime.evaluate" {
			var in struct{ Expression string }
			_ = json.Unmarshal(c.Params, &in)
			i := strings.LastIndex(in.Expression, ")({")
			var a struct{ N int }
			_ = json.Unmarshal([]byte(strings.TrimSuffix(in.Expression[i+2:], ")")), &a)
			ns = append(ns, a.N)
		}
	}
	if len(ns) < 2 || ns[0] != 100000 || ns[1] != 40000 || ns[len(ns)-1] != 40000 {
		t.Fatalf("counts %v", ns)
	}
}

func TestSlowCPURefusesAPageThatIsNotSlowed(t *testing.T) {
	d, f := slowDriver(t, cpuTable(func(int) float64 { return 1.0 }, nil))
	_, _, err := d.SlowCPU(context.Background(), 4)
	if errcode.CodeOf(err) != errcode.UnsupportedCapability || !strings.Contains(err.Error(), "this browser accepts cpuSlowdown 4 but does not slow the page (measured 1.00x)") {
		t.Fatalf("got %v", err)
	}
	got := throttleRates(f)
	want := []int{4, 1, 4, 1}
	if len(got) != len(want) {
		t.Fatalf("rates %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("rates %v, want %v", got, want)
		}
	}
}

func TestSlowCPUSecondTryCanPass(t *testing.T) {
	calls := 0
	d, _ := slowDriver(t, cpuTable(func(int) float64 {
		calls++
		if calls <= 5 {
			return 1.1
		}
		return 2
	}, nil))
	m, _, err := d.SlowCPU(context.Background(), 2)
	if err != nil || math.Abs(m-2) > 1e-9 {
		t.Fatalf("%v %v", m, err)
	}
}

func TestSlowCPURestoresAfterACancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d, f := slowDriver(t, cpuTable(func(int) float64 { return 2 }, cancel))
	_, restore, err := d.SlowCPU(ctx, 4)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
	got := throttleRates(f)
	if len(got) < 2 || got[len(got)-1] != 1 {
		t.Fatalf("rates %v: rate 1 must be last", got)
	}
	if err := restore(); err != nil {
		t.Fatal(err)
	}
	if after := throttleRates(f); len(after) != len(got) {
		t.Fatalf("restore after the failed call sent again: %v", after)
	}
}

// A browser that never slowed the page has nothing to take back.
func TestSlowCPUMissingCommandRestoresNothing(t *testing.T) {
	d, _ := slowDriver(t, func(m string, p json.RawMessage) cdpReply {
		if m == "Emulation.setCPUThrottlingRate" {
			return cdpReply{code: -32601, msg: "not found"}
		}
		return cpuTable(func(int) float64 { return 2 }, nil)(m, p)
	})
	if _, restore, err := d.SlowCPU(context.Background(), 4); err == nil || restore() != nil {
		t.Fatalf("%v", err)
	}
}

func TestSlowCPUMissingCommand(t *testing.T) {
	d, f := slowDriver(t, func(m string, p json.RawMessage) cdpReply {
		if m == "Emulation.setCPUThrottlingRate" {
			return cdpReply{code: -32601, msg: "not found"}
		}
		return cpuTable(func(int) float64 { return 2 }, nil)(m, p)
	})
	_, _, err := d.SlowCPU(context.Background(), 4)
	if errcode.CodeOf(err) != errcode.UnsupportedCapability || !strings.Contains(err.Error(), "this browser does not support Emulation.setCPUThrottlingRate") {
		t.Fatalf("got %v", err)
	}
	if got := throttleRates(f); len(got) != 1 {
		t.Fatalf("rates %v", got)
	}
}

// ---- MeasureRound, against a fake page ----

type respConfig struct {
	missing       map[string]bool
	rejected      map[string]bool // answered with another protocol error
	selfEvery     time.Duration   // the page changes by itself this often
	selfAfterKeys int             // ... starting after this many key presses (0 = from the start)
	answer        func(key string, n int) (time.Duration, bool)
	late          func(key string, n int) time.Duration // one more change this long after the key
	blockKey      bool                                  // the key never reaches the page's window
	gone          bool                                  // the key replaces the page
	noDraw        bool                                  // the trace shows no drawn frame
	noComplete    bool                                  // the trace never completes
	watchErr      string                                // the watcher's error at arm
	onKeyDown     func(key string, n int)
	onWatch       func(op string, n int) // before the watcher runs op for the nth time; the page is busy until it returns
}

type respCall struct {
	Method string
	Params string
	At     time.Time
}

type keyDown struct {
	Key string
	At  time.Time
}

// respFake is a page that answers keys after the delays its config gives: the trace holds a key at 12 ms and a frame
// committed at 14 to 15 ms; the page's clock says the key arrived at 10 ms (so the time of a press is 4 ms, 3 ms
// without the wait).
type respFake struct {
	cfg  respConfig
	srv  *httptest.Server
	conn net.Conn
	wmu  sync.Mutex
	stop chan struct{}

	mu       sync.Mutex
	calls    []respCall
	keys     []keyDown
	presses  map[string]int
	casting  bool
	armed    bool
	phase    string
	self     bool
	changed  bool
	keyed    bool
	clock    bool
	ckeyed   bool
	goneNow  bool
	tracing  bool
	pressed  bool
	watchOps map[string]int
	selfOn   bool
	lastAt   time.Time // the last change
	selfOnce sync.Once
}

func shortWaits(t *testing.T) {
	t.Helper()
	old := [8]time.Duration{quietFor, quietWithin, calmFor, calmWithin, responseWithin, readEvery, castSettle, traceWithin}
	quietFor, quietWithin, calmFor, calmWithin = 40*time.Millisecond, 400*time.Millisecond, 150*time.Millisecond, 600*time.Millisecond
	responseWithin, readEvery, castSettle, traceWithin = 100*time.Millisecond, 5*time.Millisecond, 5*time.Millisecond, 10*time.Second // the trace: waited for, not slept
	t.Cleanup(func() {
		quietFor, quietWithin, calmFor, calmWithin, responseWithin, readEvery, castSettle, traceWithin = old[0], old[1], old[2], old[3], old[4], old[5], old[6], old[7]
	})
}

func always(d time.Duration) func(string, int) (time.Duration, bool) {
	return func(string, int) (time.Duration, bool) { return d, true }
}

func newRespFake(t *testing.T, cfg respConfig) *respFake {
	t.Helper()
	p := &respFake{cfg: cfg, presses: map[string]int{}, watchOps: map[string]int{}, stop: make(chan struct{})}
	srv := newWSServer(t, false, func(c net.Conn, br *bufio.Reader) {
		p.conn = c
		if cfg.selfEvery > 0 && cfg.selfAfterKeys == 0 {
			p.startSelf()
		}
		for {
			_, b, err := readClient(br)
			if err != nil {
				return
			}
			var req struct {
				ID     int64           `json:"id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			if json.Unmarshal(b, &req) != nil {
				return
			}
			var out []byte
			fail := func(code int, message string) {
				p.record(req.Method, req.Params)
				out, _ = json.Marshal(map[string]any{"id": req.ID, "error": map[string]any{"code": code, "message": message}})
			}
			switch {
			case cfg.missing[req.Method]:
				fail(-32601, "'"+req.Method+"' wasn't found")
			case cfg.rejected[req.Method]:
				fail(-32000, "refused")
			default:
				res := p.handle(req.Method, req.Params)
				raw, _ := json.Marshal(res)
				out, _ = json.Marshal(map[string]any{"id": req.ID, "result": json.RawMessage(raw)})
			}
			p.write(out)
		}
	})
	p.srv = srv
	t.Cleanup(func() { close(p.stop) })
	return p
}

func (p *respFake) driver(t *testing.T) *Driver {
	t.Helper()
	c, err := Dial(context.Background(), wsURLOf(p.srv))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return &Driver{client: c, opts: Options{Platform: driver.Tizen}}
}

func (p *respFake) write(b []byte) {
	p.wmu.Lock()
	defer p.wmu.Unlock()
	_, _ = p.conn.Write(frame(1, true, b))
}

func (p *respFake) send(method string, params any) {
	b, _ := json.Marshal(map[string]any{"method": method, "params": params})
	p.write(b)
}

func (p *respFake) record(method string, params json.RawMessage) {
	p.mu.Lock()
	p.calls = append(p.calls, respCall{method, string(params), time.Now()})
	p.mu.Unlock()
}

func (p *respFake) startSelf() {
	p.selfOnce.Do(func() {
		p.mu.Lock()
		p.selfOn, p.lastAt = true, time.Now()
		p.mu.Unlock()
		go func() {
			tk := time.NewTicker(p.cfg.selfEvery)
			defer tk.Stop()
			for {
				select {
				case <-p.stop:
					return
				case <-tk.C:
					p.change()
				}
			}
		}()
	})
}

// change is the page changing: a frame when screencast runs, and what the watcher makes of it.
func (p *respFake) change() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.changeLocked()
}

// catchUp makes the change that a page changing by itself owes by now. The ticker alone can come late on a busy machine,
// and the page would then really be at rest. Called before every command, so no answer is about such a rest.
func (p *respFake) catchUp() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.selfOn && time.Since(p.lastAt) >= p.cfg.selfEvery {
		p.changeLocked()
	}
}

// changeLocked sends the frame with p.mu held: no answer given after a change overtakes its frame.
func (p *respFake) changeLocked() {
	p.lastAt = time.Now()
	if p.armed && p.cfg.watchErr == "" {
		if p.phase == "key" {
			p.changed = true
		} else {
			p.self = true
		}
	}
	if p.casting {
		p.send("Page.screencastFrame", map[string]any{"data": "", "sessionId": 1, "metadata": map[string]any{}})
	}
}

// scriptArgs is the argument object of a script call, "" for any other call.
func (c respCall) scriptArgs() string {
	var in struct{ Expression string }
	if c.Method != "Runtime.evaluate" || json.Unmarshal([]byte(c.Params), &in) != nil {
		return ""
	}
	return in.Expression[strings.LastIndex(in.Expression, ")({")+2:]
}

func (c respCall) isOp(op string) bool { return strings.Contains(c.scriptArgs(), `"op":"`+op+`"`) }

func scriptOp(expr string) string {
	i := strings.LastIndex(expr, ")({")
	var a struct{ Op string }
	_ = json.Unmarshal([]byte(strings.TrimSuffix(expr[i+2:], ")")), &a)
	return a.Op
}

func (p *respFake) handle(method string, params json.RawMessage) any {
	p.record(method, params)
	p.catchUp()
	switch method {
	case "Page.startScreencast":
		p.mu.Lock()
		p.casting = true
		p.mu.Unlock()
	case "Page.stopScreencast":
		p.mu.Lock()
		p.casting = false
		p.mu.Unlock()
	case "Tracing.start":
		p.mu.Lock()
		p.tracing, p.pressed = true, false
		p.mu.Unlock()
	case "Tracing.end":
		p.mu.Lock()
		pressed := p.pressed
		p.mu.Unlock()
		time.AfterFunc(2*time.Millisecond, func() {
			events := []map[string]any{{"name": "TimeStamp", "ts": 1000, "dur": 0, "args": map[string]any{"data": map[string]any{"message": "fahis-anchor"}}}}
			if pressed {
				events = append(events,
					map[string]any{"name": "EventDispatch", "ts": 12000, "dur": 100, "args": map[string]any{"data": map[string]any{"type": "keydown"}}},
					map[string]any{"name": "Commit", "ts": 14000, "dur": 1000, "args": map[string]any{}})
				if !p.cfg.noDraw {
					events = append(events, map[string]any{"name": "DrawFrame", "ts": 15500, "dur": 0, "args": map[string]any{}})
				}
			}
			p.send("Tracing.dataCollected", map[string]any{"value": events})
			if !p.cfg.noComplete {
				p.send("Tracing.tracingComplete", map[string]any{})
			}
		})
	case "Input.dispatchKeyEvent":
		var in struct{ Type, Key string }
		_ = json.Unmarshal(params, &in)
		if in.Type == "keyDown" {
			p.keyDown(map[string]string{"ArrowRight": "RIGHT", "ArrowLeft": "LEFT"}[in.Key])
		}
	case "Runtime.evaluate":
		var in struct{ Expression string }
		_ = json.Unmarshal(params, &in)
		if p.cfg.onWatch != nil && strings.Contains(in.Expression, "__fahisWatch") {
			op := scriptOp(in.Expression)
			p.mu.Lock()
			p.watchOps[op]++
			n := p.watchOps[op]
			p.mu.Unlock()
			p.cfg.onWatch(op, n)
		}
		return map[string]any{"result": map[string]any{"type": "string", "value": p.script(in.Expression)}}
	}
	return map[string]any{}
}

func (p *respFake) keyDown(key string) {
	p.mu.Lock()
	p.presses[key]++
	n := p.presses[key]
	p.keys = append(p.keys, keyDown{key, time.Now()})
	p.pressed = true
	if !p.cfg.blockKey {
		if p.armed && p.phase == "ready" {
			p.phase, p.keyed = "key", true
		}
		if p.clock {
			p.ckeyed = true
		}
	}
	if p.cfg.gone {
		p.goneNow = true
	}
	total := len(p.keys)
	p.mu.Unlock()
	if p.cfg.onKeyDown != nil {
		p.cfg.onKeyDown(key, n)
	}
	if p.cfg.selfEvery > 0 && total >= p.cfg.selfAfterKeys {
		p.startSelf()
	}
	if p.cfg.answer != nil {
		if d, ok := p.cfg.answer(key, n); ok {
			time.AfterFunc(d, p.change)
		}
	}
	if p.cfg.late != nil {
		if d := p.cfg.late(key, n); d > 0 {
			time.AfterFunc(d, p.change)
		}
	}
}

func (p *respFake) script(expr string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	op := scriptOp(expr)
	gone := `{"state":"gone","keyed":false,"keyAt":0}`
	switch {
	case strings.Contains(expr, "__fahisWatch"):
		st := func() string {
			b, _ := json.Marshal(map[string]any{"state": "ok", "self": p.self, "changed": p.changed, "sinceAnchor": 10, "keyed": p.keyed, "keyAt": 10, "error": p.cfg.watchErr})
			return string(b)
		}
		switch op {
		case "arm":
			p.armed, p.phase, p.self, p.changed, p.keyed = true, "quiet", false, false, false
			return st()
		case "ready":
			if !p.armed || p.goneNow {
				return gone
			}
			p.phase = "ready"
			return st()
		case "read":
			if !p.armed || p.goneNow {
				return gone
			}
			return st()
		}
		p.armed = false
		return gone
	case strings.Contains(expr, "__fahisKey"):
		switch op {
		case "ready":
			p.clock, p.ckeyed = true, false
			return `{"state":"ok","keyed":false,"keyAt":0}`
		case "read":
			if !p.clock || p.goneNow {
				return gone
			}
			b, _ := json.Marshal(map[string]any{"state": "ok", "keyed": p.ckeyed, "keyAt": 10})
			return string(b)
		}
		p.clock = false
		return gone
	}
	return "{}"
}

func (p *respFake) methods() []respCall {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]respCall(nil), p.calls...)
}

func (p *respFake) count(method string) int {
	n := 0
	for _, c := range p.methods() {
		if c.Method == method {
			n++
		}
	}
	return n
}

func (p *respFake) keyList() []keyDown {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]keyDown(nil), p.keys...)
}

func keyNames(k []keyDown) []string {
	var out []string
	for _, x := range k {
		out = append(out, x.Key)
	}
	return out
}

// handleRound is the options of a round on the whole page, or on an element with a counted handle.
func roundOpts(element bool, presses int, calls *int) RoundOptions {
	o := RoundOptions{Keys: []string{"RIGHT", "LEFT"}, Presses: presses}
	if element {
		o.Element = func(context.Context) (string, error) {
			if calls != nil {
				*calls++
			}
			return "0/1", nil
		}
	}
	return o
}

func approx(v float64, want float64) bool { return math.Abs(v-want) < 1e-9 }

func run(t *testing.T, cfg respConfig, element bool, presses int) (*respFake, []KeyTimes, error) {
	t.Helper()
	shortWaits(t)
	if cfg.noComplete {
		traceWithin = 300 * time.Millisecond
	}
	p := newRespFake(t, cfg)
	d := p.driver(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	got, err := d.MeasureRound(ctx, roundOpts(element, presses, nil))
	return p, got, err
}

func TestMeasureRoundTimes(t *testing.T) {
	for _, element := range []bool{false, true} {
		calls := 0
		shortWaits(t)
		p := newRespFake(t, respConfig{answer: always(10 * time.Millisecond)})
		d := p.driver(t)
		got, err := d.MeasureRound(context.Background(), roundOpts(element, 3, &calls))
		if err != nil {
			t.Fatalf("element %v: %v", element, err)
		}
		if len(got) != 2 || got[0].Key != "RIGHT" || got[1].Key != "LEFT" {
			t.Fatalf("element %v: %+v", element, got)
		}
		for _, k := range got {
			if len(k.Ms) != 3 || k.NoResponse != 0 {
				t.Fatalf("element %v: %+v (the unrecorded first press must be left out)", element, k)
			}
			for _, ms := range k.Ms {
				if !approx(ms, 4) { // 3 ms from the key's dispatch, and 1 ms it waited
					t.Errorf("element %v: %v ms, want 4 (the waiting time is part of it)", element, ms)
				}
			}
		}
		want := []string{"RIGHT", "LEFT", "RIGHT", "LEFT", "RIGHT", "LEFT", "RIGHT", "LEFT"}
		if names := keyNames(p.keyList()); strings.Join(names, ",") != strings.Join(want, ",") {
			t.Errorf("element %v: keys %v, want %v", element, names, want)
		}
		if p.count("Page.enable") != 1 || p.count("Page.disable") != 0 {
			t.Errorf("element %v: Page.enable %d, Page.disable %d", element, p.count("Page.enable"), p.count("Page.disable"))
		}
		if p.count("Tracing.start") != 8 || p.count("Tracing.end") != 8 {
			t.Errorf("element %v: %d traces started, %d ended", element, p.count("Tracing.start"), p.count("Tracing.end"))
		}
		for _, c := range p.methods() {
			if c.Method != "Tracing.start" {
				continue
			}
			var in struct{ TransferMode, Categories string }
			if err := json.Unmarshal([]byte(c.Params), &in); err != nil || in.TransferMode != "ReportEvents" ||
				in.Categories != "devtools.timeline,devtools.timeline.frame,disabled-by-default-devtools.timeline,disabled-by-default-devtools.timeline.frame" {
				t.Errorf("Tracing.start %s", c.Params)
			}
		}
		if element {
			if calls != 8 {
				t.Errorf("the element was asked for %d times, want 8", calls)
			}
			if p.count("Page.startScreencast") != 0 {
				t.Error("an element round started a screencast")
			}
			armed := false
			for _, c := range p.methods() {
				a := c.scriptArgs()
				armed = armed || (c.isOp("arm") && strings.Contains(a, `"handle":"0/1"`) && strings.Contains(a, `"maxNodes":500`))
			}
			if !armed {
				t.Error("the watcher was never armed with the handle")
			}
		} else {
			var start string
			for _, c := range p.methods() {
				if c.Method == "Page.startScreencast" {
					start = c.Params
				}
			}
			for _, w := range []string{`"format":"jpeg"`, `"quality":1`, `"maxWidth":64`, `"maxHeight":36`} {
				if !strings.Contains(start, w) {
					t.Errorf("startScreencast %s lacks %s", start, w)
				}
			}
			if p.count("Page.stopScreencast") != 1 || p.count("Page.screencastFrameAck") == 0 {
				t.Errorf("stop %d, acks %d", p.count("Page.stopScreencast"), p.count("Page.screencastFrameAck"))
			}
		}
		last := p.methods()
		if e := last[len(last)-1]; !e.isOp("stop") && e.Method != "Page.stopScreencast" {
			t.Errorf("element %v: the round did not end with a stop: %s", element, e.Method)
		}
	}
}

func TestMeasureRoundPageThatNeverRests(t *testing.T) {
	for _, c := range []struct {
		name    string
		element bool
		every   time.Duration
		want    string
	}{
		{"whole page, faster than the quiet time", false, 20 * time.Millisecond, `name the element that should change with "in"`},
		{"element, faster than the quiet time", true, 20 * time.Millisecond, `the element in "in" changes by itself; name one that changes only after the key`},
		// G1: calmFor/3, slower than the quiet time, still refused before any key is sent.
		{"whole page, calmFor/3", false, 50 * time.Millisecond, `name the element that should change with "in"`},
		{"element, calmFor/3", true, 50 * time.Millisecond, `the element in "in" changes by itself; name one that changes only after the key`},
	} {
		p, _, err := run(t, respConfig{selfEvery: c.every, answer: always(10 * time.Millisecond)}, c.element, 3)
		if errcode.CodeOf(err) != errcode.PreconditionFailed || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
		if n := len(p.keyList()); n != 0 {
			t.Errorf("%s: %d keys were sent", c.name, n)
		}
	}
}

func TestMeasureRoundPageThatStopsResting(t *testing.T) {
	for _, element := range []bool{false, true} {
		p, _, err := run(t, respConfig{selfEvery: 20 * time.Millisecond, selfAfterKeys: 2, answer: always(10 * time.Millisecond)}, element, 3)
		if errcode.CodeOf(err) != errcode.PreconditionFailed || !strings.Contains(err.Error(), "by itself") {
			t.Errorf("element %v: %v", element, err)
		}
		if n := len(p.keyList()); n != 2 {
			t.Errorf("element %v: %d keys, want the 2 warm-up presses", element, n)
		}
	}
}

// A watcher that is armed again takes the page as it finds it, so a change while it is being armed is seen by nobody: the
// wait for a page at rest begins when it is armed, not when Fahis asked for it.
func TestMeasureRoundChangeWhileTheWatcherIsArmedAgain(t *testing.T) {
	shortWaits(t)
	calmWithin = 10 * time.Second
	var p *respFake
	var changed time.Time
	p = newRespFake(t, respConfig{answer: always(10 * time.Millisecond), onWatch: func(op string, n int) {
		switch {
		case op == "read" && n == 1:
			p.change() // so the watcher is armed again
		case op == "arm" && n == 2:
			time.Sleep(calmFor + 50*time.Millisecond)
			p.change()
			changed = time.Now()
		}
	}})
	if _, err := p.driver(t).MeasureRound(context.Background(), roundOpts(true, 1, nil)); err != nil {
		t.Fatal(err)
	}
	if rest := p.keyList()[0].At.Sub(changed); changed.IsZero() || rest < calmFor {
		t.Errorf("the first key came %v after a change of the page, want at least %v", rest, calmFor)
	}
}

func gapsAtLeast(t *testing.T, p *respFake, i int, min time.Duration, why string) {
	t.Helper()
	k := p.keyList()
	if i >= len(k) {
		t.Fatalf("%s: only %d keys", why, len(k))
	}
	if gap := k[i].At.Sub(k[i-1].At); gap < min {
		t.Errorf("%s: press %d came %v after the one before, want at least %v", why, i, gap, min)
	}
}

func TestMeasureRoundDeadKeyEndsTheRound(t *testing.T) {
	for _, element := range []bool{false, true} {
		p, got, err := run(t, respConfig{answer: func(key string, n int) (time.Duration, bool) { return 10 * time.Millisecond, key == "RIGHT" }}, element, 5)
		if err != nil {
			t.Fatalf("element %v: %v", element, err)
		}
		if got[0].NoResponse != 0 || len(got[0].Ms) != 2 || got[1].NoResponse != 3 || len(got[1].Ms) != 0 {
			t.Errorf("element %v: %+v", element, got)
		}
		if n := len(p.keyList()); n != 6 { // R L R L R L: the third dead LEFT ends it
			t.Errorf("element %v: %d keys", element, n)
		}
		// After a press without a response the next press waits for the calm time as well (G2).
		gapsAtLeast(t, p, 2, responseWithin+calmFor-10*time.Millisecond, "after the dead warm-up press")
		gapsAtLeast(t, p, 4, responseWithin+calmFor-10*time.Millisecond, "after a dead press")
	}
}

func TestMeasureRoundDeadWarmUpPressCounts(t *testing.T) {
	for _, element := range []bool{false, true} {
		p, got, err := run(t, respConfig{answer: func(key string, n int) (time.Duration, bool) {
			return 10 * time.Millisecond, !(key == "LEFT" && n == 1)
		}}, element, 2)
		if err != nil {
			t.Fatalf("element %v: %v", element, err)
		}
		if got[1].NoResponse != 1 || len(got[1].Ms) != 2 || got[0].NoResponse != 0 || len(got[0].Ms) != 2 {
			t.Errorf("element %v: %+v", element, got)
		}
		// The press after it is RIGHT's: another key, still calm.
		gapsAtLeast(t, p, 2, responseWithin+calmFor-10*time.Millisecond, "after the dead warm-up press")
	}
}

func TestMeasureRoundLateChangeAnswersNoOtherPress(t *testing.T) {
	late := 180 * time.Millisecond // after responseWithin, inside the calm wait of the next press
	for _, element := range []bool{false, true} {
		cfg := respConfig{
			answer: func(key string, n int) (time.Duration, bool) {
				return 10 * time.Millisecond, !(key == "LEFT" && n == 1)
			},
			late: func(key string, n int) time.Duration {
				if key == "LEFT" && n == 1 {
					return late
				}
				return 0
			},
		}
		p, got, err := run(t, cfg, element, 1)
		if err != nil {
			t.Fatalf("element %v: %v", element, err)
		}
		if got[1].NoResponse != 1 || len(got[1].Ms) != 1 || len(got[0].Ms) != 1 {
			t.Errorf("element %v: %+v", element, got)
		}
		gapsAtLeast(t, p, 2, late+calmFor-10*time.Millisecond, "after the late change")
	}
}

func TestMeasureRoundFrameWithoutAnAnswerIsNoResponse(t *testing.T) {
	p, got, err := run(t, respConfig{answer: always(10 * time.Millisecond), noDraw: true}, false, 5)
	if err != nil || got[0].NoResponse != 3 || len(got[0].Ms) != 0 || got[1].NoResponse != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	if n := len(p.keyList()); n != 5 {
		t.Errorf("%d keys", n)
	}
}

func TestMeasureRoundWatcherErrors(t *testing.T) {
	for _, c := range []struct {
		err  string
		code errcode.Code
		text string
	}{
		{"missing", errcode.StaleReference, ""},
		{"blocked:canvas", errcode.UnsupportedCapability, `a change inside <canvas> cannot be tied to one element; leave out "in" or name an element without it`},
		{"big", errcode.PreconditionFailed, `the element in "in" holds more than 500 elements; name a smaller one`},
	} {
		p, _, err := run(t, respConfig{watchErr: c.err, answer: always(time.Millisecond)}, true, 3)
		if errcode.CodeOf(err) != c.code || !strings.Contains(err.Error(), c.text) {
			t.Errorf("%s: %v", c.err, err)
		}
		if n := len(p.keyList()); n != 0 {
			t.Errorf("%s: %d keys sent", c.err, n)
		}
		calls := p.methods()
		if !calls[len(calls)-1].isOp("stop") {
			t.Errorf("%s: the watcher was not stopped: last call %s", c.err, calls[len(calls)-1].Method)
		}
	}
}

func TestMeasureRoundMissingCommands(t *testing.T) {
	for _, c := range []struct {
		method  string
		element bool
	}{
		{"Page.enable", false}, {"Page.startScreencast", false}, {"Tracing.start", false}, {"Tracing.start", true}, {"Tracing.end", false},
		{"Input.dispatchKeyEvent", false}, {"Input.dispatchKeyEvent", true},
	} {
		p, _, err := run(t, respConfig{missing: map[string]bool{c.method: true}, answer: always(time.Millisecond)}, c.element, 3)
		if errcode.CodeOf(err) != errcode.UnsupportedCapability || !strings.Contains(err.Error(), "this browser does not support "+c.method) {
			t.Errorf("%s: %v", c.method, err)
		}
		if c.method == "Page.startScreencast" || c.method == "Tracing.start" || c.method == "Tracing.end" {
			if !c.element && c.method != "Page.startScreencast" && p.count("Page.stopScreencast") != 1 {
				t.Errorf("%s: the screencast was not stopped", c.method)
			}
		}
	}
}

func TestMeasureRoundKeyThatNeverReachesTheWindow(t *testing.T) {
	for _, element := range []bool{false, true} {
		for _, answers := range []bool{false, true} {
			cfg := respConfig{blockKey: true}
			if answers {
				cfg.answer = always(10 * time.Millisecond)
			}
			p, _, err := run(t, cfg, element, 3)
			if errcode.CodeOf(err) != errcode.PreconditionFailed || !strings.Contains(err.Error(), "did not reach the page's own window") {
				t.Errorf("element %v answers %v: %v", element, answers, err)
			}
			if p.count("Tracing.start") != p.count("Tracing.end") {
				t.Errorf("element %v answers %v: a trace was left running", element, answers)
			}
		}
	}
}

func TestMeasureRoundKeyThatOpensAnotherPage(t *testing.T) {
	for _, element := range []bool{false, true} {
		p, _, err := run(t, respConfig{gone: true, answer: always(10 * time.Millisecond)}, element, 3)
		if errcode.CodeOf(err) != errcode.PreconditionFailed || !strings.Contains(err.Error(), "the key opened another page; its time cannot be measured") {
			t.Errorf("element %v: %v", element, err)
		}
		if p.count("Tracing.start") != p.count("Tracing.end") {
			t.Errorf("element %v: a trace was left running", element)
		}
	}
}

func TestMeasureRoundCancelledMidPress(t *testing.T) {
	for _, element := range []bool{false, true} {
		shortWaits(t)
		ctx, cancel := context.WithCancel(context.Background())
		p := newRespFake(t, respConfig{answer: always(10 * time.Millisecond), onKeyDown: func(string, int) { cancel() }})
		d := p.driver(t)
		_, err := d.MeasureRound(ctx, roundOpts(element, 3, nil))
		cancel()
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("element %v: %v", element, err)
		}
		calls := p.methods()
		lastStart, lastEnd, stopCast, stopScript := -1, -1, -1, -1
		for i, c := range calls {
			switch {
			case c.Method == "Tracing.start":
				lastStart = i
			case c.Method == "Tracing.end":
				lastEnd = i
			case c.Method == "Page.stopScreencast":
				stopCast = i
			case c.isOp("stop"):
				stopScript = i
			}
		}
		if lastEnd < lastStart || stopScript < lastStart || (!element && stopCast < 0) {
			t.Errorf("element %v: start %d end %d stopScript %d stopCast %d", element, lastStart, lastEnd, stopScript, stopCast)
		}
	}
}

// A cancel can land between two commands: a stop that was not sent is not done, so the cleanup must send it.
func TestMeasureRoundCleanupSendsWhatTheCancelStopped(t *testing.T) {
	for _, armed := range []string{"watch", "clock"} {
		p := newRespFake(t, respConfig{})
		r := &roundRun{d: p.driver(t), tracing: true, armed: armed}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := r.endTrace(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("%s: %v", armed, err)
		}
		if err := r.stopScript(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("%s: %v", armed, err)
		}
		if n := len(p.methods()); n != 0 {
			t.Fatalf("%s: %d commands were sent with a cancelled context", armed, n)
		}
		if err := r.cleanupPress(ctx, nil); err != nil {
			t.Fatalf("%s: %v", armed, err)
		}
		stops := 0
		for _, c := range p.methods() {
			if c.isOp("stop") {
				stops++
			}
		}
		if p.count("Tracing.end") != 1 || stops != 1 {
			t.Errorf("%s: Tracing.end sent %d times and the script stopped %d times, want 1 and 1", armed, p.count("Tracing.end"), stops)
		}
		if err := r.cleanupPress(ctx, nil); err != nil || p.count("Tracing.end") != 1 {
			t.Errorf("%s: a second cleanup: %v, Tracing.end sent %d times", armed, err, p.count("Tracing.end"))
		}
	}
}

func TestMeasureRoundTraceThatNeverCompletes(t *testing.T) {
	_, _, err := run(t, respConfig{answer: always(10 * time.Millisecond), noComplete: true}, false, 3)
	if errcode.CodeOf(err) != errcode.DriverError || !strings.Contains(err.Error(), "trace") {
		t.Fatalf("got %v", err)
	}
}

// The time of a press is read from the trace; one over the limit of a response is none, however fast the page was asked.
func TestMeasureRoundAnswerAfterTheCutoffIsNone(t *testing.T) {
	for _, element := range []bool{false, true} {
		shortWaits(t)
		responseWithin = 3500 * time.Microsecond // the fake's trace always says 4 ms
		p := newRespFake(t, respConfig{answer: always(0)})
		res, err := p.driver(t).MeasureRound(context.Background(), roundOpts(element, 3, nil))
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range res {
			if len(k.Ms) != 0 {
				t.Errorf("element %v: %s has times %v", element, k.Key, k.Ms)
			}
		}
	}
}

// What Fahis started and could not stop is an error, not a result.
func TestMeasureRoundCleanupFailureIsAnError(t *testing.T) {
	p, res, err := run(t, respConfig{missing: map[string]bool{"Page.stopScreencast": true}, answer: always(time.Millisecond)}, false, 3)
	if errcode.CodeOf(err) != errcode.DriverError || !strings.Contains(err.Error(), "Page.stopScreencast") || res == nil || p.count("Page.stopScreencast") != 1 {
		t.Errorf("screencast: %v %v", res, err)
	}
	// The measurement failed first: its code stays, and what is left on is named too.
	_, _, err = run(t, respConfig{rejected: map[string]bool{"Tracing.start": true, "Page.stopScreencast": true}, answer: always(time.Millisecond)}, false, 3)
	if err == nil || strings.Count(err.Error(), "Tracing.start") != 1 || strings.Count(err.Error(), "Page.stopScreencast failed") != 1 {
		t.Errorf("both: %v", err)
	}
	// The trace that failed the press fails its clean-up as well: said once.
	_, _, err = run(t, respConfig{rejected: map[string]bool{"Tracing.end": true}, answer: always(time.Millisecond)}, false, 3)
	if err == nil || strings.Count(err.Error(), "Tracing.end") != 1 {
		t.Errorf("once: %v", err)
	}
	for _, armed := range []string{"watch", "clock"} {
		p := newRespFake(t, respConfig{missing: map[string]bool{"Runtime.evaluate": true}})
		r := &roundRun{d: p.driver(t), armed: armed}
		if err := r.cleanupPress(context.Background(), nil); err == nil {
			t.Errorf("%s: a script that was not stopped is no error", armed)
		}
	}
}

// The runner has to know whether the page has seen a key, also when the round failed.
func TestMeasureRoundErrorSaysWhetherAKeyWasPressed(t *testing.T) {
	for method, pressed := range map[string]bool{"Tracing.start": false, "Input.dispatchKeyEvent": false, "Tracing.end": true} {
		_, res, err := run(t, respConfig{missing: map[string]bool{method: true}, answer: always(time.Millisecond)}, false, 3)
		if err == nil || (res != nil) != pressed {
			t.Errorf("%s: %v %v, want a result only after a key", method, res, err)
		}
	}
	_, res, err := run(t, respConfig{rejected: map[string]bool{"Input.dispatchKeyEvent": true}, answer: always(time.Millisecond)}, false, 3)
	if err == nil || res != nil {
		t.Errorf("a key the browser rejects: %v %v", res, err)
	}
}

func TestMeasureRoundNeedsKeysAndPresses(t *testing.T) {
	d := &Driver{}
	for _, o := range []RoundOptions{{}, {Keys: []string{"RIGHT"}}, {Presses: 3}} {
		if _, err := d.MeasureRound(context.Background(), o); errcode.CodeOf(err) != errcode.InvalidInput {
			t.Errorf("%+v: %v", o, err)
		}
	}
}
