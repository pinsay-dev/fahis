package orchestrator

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/pinsay-dev/fahis/internal/config"
)

type hostJSON struct {
	Ok                bool   `json:"ok"`
	MemTotalBytes     uint64 `json:"memTotalBytes"`
	MemAvailableBytes uint64 `json:"memAvailableBytes"`
	LogicalCPUs       int    `json:"logicalCpus"`
}

type fixture struct {
	Name        string            `json:"name"`
	GOOS        string            `json:"goos"`
	Host        []*hostJSON       `json:"host"`
	CgroupFiles map[string]string `json:"cgroupFiles"`
	Resources   config.Resources  `json:"resources"`
	Units       []struct {
		Unit   string `json:"unit"`
		Device string `json:"device"`
		Kind   Kind   `json:"kind"`
	} `json:"units"`
	Releases []string `json:"releases"`
	Want     struct {
		Known           bool     `json:"known"`
		MemAvailableMiB int64    `json:"memAvailableMiB"`
		LogicalCPUs     int      `json:"logicalCpus"`
		Slots           int      `json:"slots"`
		AdmissionOrder  []string `json:"admissionOrder"`
		Refused         []string `json:"refused"`
		Actions         []string `json:"actions"`
		Sources         []string `json:"sources"`
	} `json:"want"`
}

// seqSource returns the fixture's samples in order (the last one repeats).
type seqSource struct {
	mu sync.Mutex
	i  int
	s  []Telemetry
}

func (q *seqSource) Sample(context.Context) Telemetry {
	q.mu.Lock()
	defer q.mu.Unlock()
	t := q.s[min(q.i, len(q.s)-1)]
	q.i++
	return t
}

func loadFixtures(t *testing.T) []fixture {
	t.Helper()
	files, err := filepath.Glob("../../testdata/telemetry/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no telemetry fixtures: %v", err)
	}
	var out []fixture
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.DisallowUnknownFields()
		var fx fixture
		if err := dec.Decode(&fx); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		out = append(out, fx)
	}
	return out
}

func (fx fixture) samples() []Telemetry {
	fsys := fstest.MapFS{}
	for p, c := range fx.CgroupFiles {
		fsys[p] = &fstest.MapFile{Data: []byte(c)}
	}
	var out []Telemetry
	for _, h := range fx.Host {
		hs := HostSample{}
		if h != nil {
			hs = HostSample{Ok: h.Ok, MemTotalBytes: h.MemTotalBytes, MemAvailableBytes: h.MemAvailableBytes, LogicalCPUs: h.LogicalCPUs}
		}
		st := SystemTelemetry{FS: fsys, GOOS: fx.GOOS, Host: func(context.Context) HostSample { return hs }}
		out = append(out, st.Sample(context.Background()))
	}
	return out
}

type fixtureOutcome struct {
	sum     Summary
	order   []string
	refused []string
}

func (fx fixture) run(t *testing.T) fixtureOutcome {
	t.Helper()
	w, err := ParseWorkers(fx.Resources.Workers)
	if err != nil {
		t.Fatal(err)
	}
	var reqs []Request
	for _, u := range fx.Units {
		reqs = append(reqs, Request{Unit: u.Unit, Device: u.Device, Kind: u.Kind})
	}
	ctx := context.Background()
	s, err := New(ctx, Options{Resources: fx.Resources, Workers: w, Source: &seqSource{s: fx.samples()}}, reqs)
	if err != nil {
		t.Fatal(err)
	}
	var out fixtureOutcome
	active := map[string]Request{}
	releases := slices.Clone(fx.Releases)
	pending := slices.Clone(reqs)
	rel := func(unit string) {
		for dev, r := range active {
			if r.Unit == unit {
				s.Release(r)
				delete(active, dev)
				return
			}
		}
		t.Fatalf("release of %s: not active", unit)
	}
	for guard := 0; len(pending) > 0; guard++ {
		if guard > 100 {
			t.Fatal("no progress")
		}
		idx, err := s.TryAdmit(ctx, pending)
		switch {
		case err != nil:
			out.refused = append(out.refused, pending[idx].Unit)
			pending = slices.Delete(pending, idx, idx+1)
		case idx >= 0:
			out.order = append(out.order, pending[idx].Unit)
			active[pending[idx].Device] = pending[idx]
			pending = slices.Delete(pending, idx, idx+1)
		default:
			if len(releases) == 0 {
				t.Fatal("blocked and nothing left to release")
			}
			rel(releases[0])
			releases = releases[1:]
		}
	}
	for _, u := range releases {
		for _, r := range active {
			if r.Unit == u {
				rel(u)
				break
			}
		}
	}
	for len(active) > 0 {
		for _, r := range active {
			rel(r.Unit)
			break
		}
	}
	out.sum = s.Summary()
	return out
}

func TestTelemetryFixtures(t *testing.T) {
	for _, fx := range loadFixtures(t) {
		t.Run(fx.Name, func(t *testing.T) {
			out := fx.run(t)
			p := out.sum.Telemetry
			if p.Known != fx.Want.Known || p.MemAvailableMiB != fx.Want.MemAvailableMiB || p.LogicalCPUs != fx.Want.LogicalCPUs {
				t.Errorf("planning sample = known %v avail %d cpus %d; want %v %d %d", p.Known, p.MemAvailableMiB, p.LogicalCPUs,
					fx.Want.Known, fx.Want.MemAvailableMiB, fx.Want.LogicalCPUs)
			}
			if out.sum.Slots != fx.Want.Slots {
				t.Errorf("slots = %d, want %d", out.sum.Slots, fx.Want.Slots)
			}
			if !slices.Equal(out.order, fx.Want.AdmissionOrder) {
				t.Errorf("admission order = %v, want %v", out.order, fx.Want.AdmissionOrder)
			}
			if !slices.Equal(out.refused, fx.Want.Refused) {
				t.Errorf("refused = %v, want %v", out.refused, fx.Want.Refused)
			}
			var actions []string
			for i, d := range out.sum.Decisions {
				actions = append(actions, d.Action)
				if d.Seq != i+1 || len(d.Sources) == 0 {
					t.Errorf("decision %d: seq %d sources %v", i, d.Seq, d.Sources)
				}
			}
			if !slices.Equal(actions, fx.Want.Actions) {
				t.Errorf("actions = %v, want %v", actions, fx.Want.Actions)
			}
			if !slices.Equal(p.Sources, fx.Want.Sources) {
				t.Errorf("sources = %v, want %v", p.Sources, fx.Want.Sources)
			}
		})
	}
}

func TestDeterministicAdmissionOrder(t *testing.T) {
	for _, fx := range loadFixtures(t) {
		first := fx.run(t)
		for i := 0; i < 20; i++ {
			again := fx.run(t)
			if !slices.Equal(first.order, again.order) || !slices.Equal(first.refused, again.refused) ||
				!slices.EqualFunc(first.sum.Decisions, again.sum.Decisions, func(a, b Decision) bool {
					return a.Seq == b.Seq && a.Unit == b.Unit && a.Action == b.Action && a.Reason == b.Reason &&
						a.BudgetMiB == b.BudgetMiB && a.ActiveMiB == b.ActiveMiB && slices.Equal(a.Sources, b.Sources)
				}) {
				t.Fatalf("%s: run %d differs from the first", fx.Name, i)
			}
		}
	}
}
