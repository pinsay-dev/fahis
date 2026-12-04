package main

import (
	"sort"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/process"
)

// rssSampler samples the resident set size of one process every 250 ms.
type rssSampler struct {
	mu      sync.Mutex
	samples []float64
	stop    chan struct{}
	done    chan struct{}
}

func startRSS(pid int32) (*rssSampler, error) {
	p, err := process.NewProcess(pid)
	if err != nil {
		return nil, err
	}
	s := &rssSampler{stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(s.done)
		t := time.NewTicker(250 * time.Millisecond)
		defer t.Stop()
		for {
			if mi, err := p.MemoryInfo(); err == nil {
				s.mu.Lock()
				s.samples = append(s.samples, float64(mi.RSS)/(1024*1024))
				s.mu.Unlock()
			}
			select {
			case <-s.stop:
				return
			case <-t.C:
			}
		}
	}()
	return s, nil
}

// finish stops sampling and returns the median and maximum in MiB.
func (s *rssSampler) finish() (median, max float64) {
	close(s.stop)
	<-s.done
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.samples) == 0 {
		return 0, 0
	}
	v := append([]float64(nil), s.samples...)
	sort.Float64s(v)
	return v[(len(v)-1)/2], v[len(v)-1]
}
