// Package orchestrator decides how many tests may run at once and which one starts next (SPEC §15): it samples host
// memory and CPU (gopsutil plus cgroup v1/v2 limits), reserves memory per active unit atomically, pauses admission
// under pressure and never cancels a unit that is already running.
package orchestrator

import (
	"bufio"
	"context"
	"errors"
	"io/fs"
	"math"
	"os"
	"path"
	"runtime"
	"strconv"
	"strings"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/mem"
)

const mib = 1 << 20

// Telemetry is one host sample. Known=false means no usable memory data (gopsutil failed and no cgroup limit).
type Telemetry struct {
	Known             bool     `json:"known"`
	MemTotalMiB       int64    `json:"memTotalMiB"`
	MemAvailableMiB   int64    `json:"memAvailableMiB"` // effective: min(host available, cgroup limit - cgroup usage)
	LogicalCPUs       int      `json:"logicalCpus"`     // effective: min(host logical CPUs, ceil(cgroup quota/period)); 0 = unknown
	CgroupVersion     int      `json:"cgroupVersion,omitempty"`
	CgroupMemLimitMiB int64    `json:"cgroupMemLimitMiB,omitempty"` // 0 = no limit
	CgroupCPUs        float64  `json:"cgroupCpus,omitempty"`        // quota/period; 0 = no limit
	Sources           []string `json:"sources"`
}

// HostSample is what gopsutil reports (Ok=true when usable).
type HostSample struct {
	Ok                bool
	MemTotalBytes     uint64
	MemAvailableBytes uint64
	LogicalCPUs       int
}

// Source gives one telemetry sample per call (the scheduler samples before every admission).
type Source interface {
	Sample(ctx context.Context) Telemetry
}

// CgroupLimits are the container limits found by ReadCgroup.
type CgroupLimits struct {
	Version     int   // 0, 1, 2
	MemLimitMiB int64 // 0 = unlimited
	MemUsageMiB int64
	CPUs        float64 // 0 = unlimited
	Sources     []string
}

// SystemTelemetry reads gopsutil and, on linux, cgroup files from FS (nil -> os.DirFS("/")).
type SystemTelemetry struct {
	FS   fs.FS
	GOOS string                               // "" -> runtime.GOOS
	Host func(ctx context.Context) HostSample // nil -> gopsutil
}

// Sample implements Source. It never fails: a cgroup read error drops the cgroup data and adds a source.
func (s SystemTelemetry) Sample(ctx context.Context) Telemetry {
	host := s.Host
	if host == nil {
		host = gopsutilHost
	}
	goos := s.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	h := host(ctx)
	var c CgroupLimits
	var errSource string
	if goos == "linux" {
		fsys := s.FS
		if fsys == nil {
			fsys = osRoot()
		}
		var err error
		if c, err = ReadCgroup(fsys); err != nil {
			c = CgroupLimits{}
			errSource = "cgroup-error:" + errPath(err)
		}
	}
	t := Combine(h, c)
	if errSource != "" {
		if t.Known {
			t.Sources = append(t.Sources, errSource)
		} else {
			t.Sources = []string{"unavailable", errSource}
		}
	}
	return t
}

func gopsutilHost(ctx context.Context) HostSample {
	v, err := mem.VirtualMemoryWithContext(ctx)
	if err != nil || v == nil {
		return HostSample{}
	}
	n, err := cpu.CountsWithContext(ctx, true)
	if err != nil || n < 0 {
		n = 0
	}
	return HostSample{Ok: true, MemTotalBytes: v.Total, MemAvailableBytes: v.Available, LogicalCPUs: n}
}

// Combine builds a Telemetry from a host sample and cgroup limits (pure).
func Combine(h HostSample, c CgroupLimits) Telemetry {
	t := Telemetry{
		Known: h.Ok || c.MemLimitMiB > 0, CgroupVersion: c.Version, CgroupMemLimitMiB: c.MemLimitMiB, CgroupCPUs: c.CPUs,
	}
	if h.Ok {
		t.MemTotalMiB = int64(h.MemTotalBytes / mib)
		t.MemAvailableMiB = int64(h.MemAvailableBytes / mib)
		t.LogicalCPUs = h.LogicalCPUs
	}
	if c.MemLimitMiB > 0 {
		free := max(0, c.MemLimitMiB-c.MemUsageMiB)
		if h.Ok {
			t.MemAvailableMiB = min(t.MemAvailableMiB, free)
			t.MemTotalMiB = min(t.MemTotalMiB, c.MemLimitMiB)
		} else {
			t.MemAvailableMiB = free
			t.MemTotalMiB = c.MemLimitMiB
		}
	}
	if c.CPUs > 0 {
		lim := int(math.Ceil(c.CPUs))
		if t.LogicalCPUs == 0 || lim < t.LogicalCPUs {
			t.LogicalCPUs = lim
		}
	}
	if !t.Known {
		t.Sources = []string{"unavailable"}
		return t
	}
	t.Sources = []string{}
	if h.Ok {
		t.Sources = append(t.Sources, "gopsutil:mem")
		if h.LogicalCPUs > 0 {
			t.Sources = append(t.Sources, "gopsutil:cpu")
		}
	}
	t.Sources = append(t.Sources, c.Sources...)
	return t
}

type pathError struct {
	path string
	msg  string
}

func (e *pathError) Error() string { return e.path + ": " + e.msg }

func errPath(err error) string {
	var pe *pathError
	if errors.As(err, &pe) {
		return pe.path
	}
	return "unknown"
}

// ReadCgroup reads the container limits from fsys (paths relative to "/", no leading slash). Missing files are
// "no limit", never an error; a present but malformed file is an error naming the path.
func ReadCgroup(fsys fs.FS) (CgroupLimits, error) {
	if exists(fsys, "sys/fs/cgroup/cgroup.controllers") {
		return readV2(fsys)
	}
	if exists(fsys, "sys/fs/cgroup/memory/memory.limit_in_bytes") {
		return readV1(fsys)
	}
	return CgroupLimits{}, nil
}

func exists(fsys fs.FS, p string) bool {
	_, err := fs.Stat(fsys, p)
	return err == nil
}

func readText(fsys fs.FS, p string) (string, bool) {
	b, err := fs.ReadFile(fsys, p)
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(b)), true
}

func bad(p, what string) error { return &pathError{path: p, msg: what} }

func osRoot() fs.FS { return os.DirFS("/") }

func readV2(fsys fs.FS) (CgroupLimits, error) {
	c := CgroupLimits{Version: 2}
	group := "/"
	if txt, ok := readText(fsys, "proc/self/cgroup"); ok {
		sc := bufio.NewScanner(strings.NewReader(txt))
		for sc.Scan() {
			if rest, found := strings.CutPrefix(sc.Text(), "0::"); found {
				group = rest
				break
			}
		}
	}
	dir := path.Join("sys/fs/cgroup", strings.TrimPrefix(path.Clean("/"+group), "/"))
	find := func(name string) (string, string, bool) {
		for _, p := range []string{path.Join(dir, name), path.Join("sys/fs/cgroup", name)} {
			if txt, ok := readText(fsys, p); ok {
				return p, txt, true
			}
		}
		return "", "", false
	}
	if p, txt, ok := find("memory.max"); ok {
		c.Sources = append(c.Sources, "cgroup2:"+p)
		if txt != "max" {
			n, err := strconv.ParseUint(txt, 10, 64)
			if err != nil {
				return CgroupLimits{}, bad(p, "not a byte count")
			}
			c.MemLimitMiB = int64(n / mib)
		}
	}
	if p, txt, ok := find("memory.current"); ok {
		c.Sources = append(c.Sources, "cgroup2:"+p)
		n, err := strconv.ParseUint(txt, 10, 64)
		if err != nil {
			return CgroupLimits{}, bad(p, "not a byte count")
		}
		c.MemUsageMiB = int64(n / mib)
	}
	if p, txt, ok := find("cpu.max"); ok {
		c.Sources = append(c.Sources, "cgroup2:"+p)
		f := strings.Fields(txt)
		if len(f) < 1 || len(f) > 2 {
			return CgroupLimits{}, bad(p, "expected \"<quota|max> <period>\"")
		}
		if f[0] != "max" {
			quota, err1 := strconv.ParseInt(f[0], 10, 64)
			period := int64(100000)
			var err2 error
			if len(f) == 2 {
				period, err2 = strconv.ParseInt(f[1], 10, 64)
			}
			if err1 != nil || err2 != nil || quota <= 0 || period <= 0 {
				return CgroupLimits{}, bad(p, "malformed quota or period")
			}
			c.CPUs = float64(quota) / float64(period)
		}
	}
	return c, nil
}

func readV1(fsys fs.FS) (CgroupLimits, error) {
	c := CgroupLimits{Version: 1}
	const memDir, cpuDir = "sys/fs/cgroup/memory/", "sys/fs/cgroup/cpu/"
	if txt, ok := readText(fsys, memDir+"memory.limit_in_bytes"); ok {
		c.Sources = append(c.Sources, "cgroup1:"+memDir+"memory.limit_in_bytes")
		n, err := strconv.ParseUint(txt, 10, 64)
		if err != nil {
			return CgroupLimits{}, bad(memDir+"memory.limit_in_bytes", "not a byte count")
		}
		if n < 1<<60 {
			c.MemLimitMiB = int64(n / mib)
		}
	}
	if txt, ok := readText(fsys, memDir+"memory.usage_in_bytes"); ok {
		c.Sources = append(c.Sources, "cgroup1:"+memDir+"memory.usage_in_bytes")
		n, err := strconv.ParseUint(txt, 10, 64)
		if err != nil {
			return CgroupLimits{}, bad(memDir+"memory.usage_in_bytes", "not a byte count")
		}
		c.MemUsageMiB = int64(n / mib)
	}
	var quota, period int64
	if txt, ok := readText(fsys, cpuDir+"cpu.cfs_quota_us"); ok {
		c.Sources = append(c.Sources, "cgroup1:"+cpuDir+"cpu.cfs_quota_us")
		q, err := strconv.ParseInt(txt, 10, 64)
		if err != nil {
			return CgroupLimits{}, bad(cpuDir+"cpu.cfs_quota_us", "not a number")
		}
		quota = q
	}
	if txt, ok := readText(fsys, cpuDir+"cpu.cfs_period_us"); ok {
		c.Sources = append(c.Sources, "cgroup1:"+cpuDir+"cpu.cfs_period_us")
		p, err := strconv.ParseInt(txt, 10, 64)
		if err != nil {
			return CgroupLimits{}, bad(cpuDir+"cpu.cfs_period_us", "not a number")
		}
		period = p
	}
	if quota > 0 && period > 0 {
		c.CPUs = float64(quota) / float64(period)
	}
	return c, nil
}
