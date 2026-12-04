package orchestrator

import (
	"context"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func files(kv ...string) fstest.MapFS {
	m := fstest.MapFS{}
	for i := 0; i < len(kv); i += 2 {
		m[kv[i]] = &fstest.MapFile{Data: []byte(kv[i+1])}
	}
	return m
}

func TestReadCgroupV2(t *testing.T) {
	c, err := ReadCgroup(files("sys/fs/cgroup/cgroup.controllers", "cpu memory\n",
		"sys/fs/cgroup/memory.max", "3221225472\n", "sys/fs/cgroup/memory.current", "1073741824\n", "sys/fs/cgroup/cpu.max", "150000 100000\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Version != 2 || c.MemLimitMiB != 3072 || c.MemUsageMiB != 1024 || c.CPUs != 1.5 {
		t.Errorf("got %+v", c)
	}
}

func TestReadCgroupV2GroupPathFallsBackToRoot(t *testing.T) {
	c, err := ReadCgroup(files("sys/fs/cgroup/cgroup.controllers", "memory\n", "proc/self/cgroup", "1:name=x:/a\n0::/kubepods/pod1\n",
		"sys/fs/cgroup/kubepods/pod1/memory.max", "2147483648\n", "sys/fs/cgroup/memory.current", "1048576\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"cgroup2:sys/fs/cgroup/kubepods/pod1/memory.max", "cgroup2:sys/fs/cgroup/memory.current"}
	if c.MemLimitMiB != 2048 || c.MemUsageMiB != 1 || !slices.Equal(c.Sources, want) {
		t.Errorf("got %+v", c)
	}
}

func TestReadCgroupV2Unlimited(t *testing.T) {
	c, err := ReadCgroup(files("sys/fs/cgroup/cgroup.controllers", "\n", "sys/fs/cgroup/memory.max", "max\n", "sys/fs/cgroup/cpu.max", "max 100000\n"))
	if err != nil || c.MemLimitMiB != 0 || c.CPUs != 0 {
		t.Errorf("got %+v, %v", c, err)
	}
}

func TestReadCgroupV1(t *testing.T) {
	c, err := ReadCgroup(files("sys/fs/cgroup/memory/memory.limit_in_bytes", "1073741824\n", "sys/fs/cgroup/memory/memory.usage_in_bytes", "524288000\n",
		"sys/fs/cgroup/cpu/cpu.cfs_quota_us", "200000\n", "sys/fs/cgroup/cpu/cpu.cfs_period_us", "100000\n"))
	if err != nil || c.Version != 1 || c.MemLimitMiB != 1024 || c.MemUsageMiB != 500 || c.CPUs != 2 {
		t.Errorf("got %+v, %v", c, err)
	}
	c, err = ReadCgroup(files("sys/fs/cgroup/memory/memory.limit_in_bytes", "9223372036854771712\n"))
	if err != nil || c.MemLimitMiB != 0 {
		t.Errorf("unlimited v1: %+v, %v", c, err)
	}
}

func TestReadCgroupNoneAndMalformed(t *testing.T) {
	if c, err := ReadCgroup(fstest.MapFS{}); err != nil || c.Version != 0 || c.MemLimitMiB != 0 || len(c.Sources) != 0 {
		t.Errorf("none: %+v, %v", c, err)
	}
	_, err := ReadCgroup(files("sys/fs/cgroup/cgroup.controllers", "\n", "sys/fs/cgroup/memory.max", "lots\n"))
	if err == nil || !strings.Contains(err.Error(), "sys/fs/cgroup/memory.max") {
		t.Errorf("malformed: %v", err)
	}
}

func TestCombine(t *testing.T) {
	h := HostSample{Ok: true, MemTotalBytes: 8 << 30, MemAvailableBytes: 6 << 30, LogicalCPUs: 8}
	got := Combine(h, CgroupLimits{Version: 2, MemLimitMiB: 4096, MemUsageMiB: 5000, CPUs: 2.2, Sources: []string{"cgroup2:x"}})
	if got.MemAvailableMiB != 0 || got.MemTotalMiB != 4096 || got.LogicalCPUs != 3 || !got.Known {
		t.Errorf("got %+v", got)
	}
	if want := []string{"gopsutil:mem", "gopsutil:cpu", "cgroup2:x"}; !slices.Equal(got.Sources, want) {
		t.Errorf("sources %v", got.Sources)
	}
	only := Combine(HostSample{}, CgroupLimits{Version: 2, MemLimitMiB: 4096, MemUsageMiB: 1024, Sources: []string{"cgroup2:x"}})
	if !only.Known || only.MemAvailableMiB != 3072 || only.MemTotalMiB != 4096 {
		t.Errorf("cgroup only: %+v", only)
	}
	none := Combine(HostSample{}, CgroupLimits{})
	if none.Known || !slices.Equal(none.Sources, []string{"unavailable"}) {
		t.Errorf("none: %+v", none)
	}
}

func TestSampleSkipsCgroupOffLinuxAndIgnoresErrors(t *testing.T) {
	host := func(context.Context) HostSample {
		return HostSample{Ok: true, MemTotalBytes: 8 << 30, MemAvailableBytes: 4 << 30, LogicalCPUs: 4}
	}
	fsys := files("sys/fs/cgroup/cgroup.controllers", "\n", "sys/fs/cgroup/memory.max", "1073741824\n")
	if got := (SystemTelemetry{FS: fsys, GOOS: "darwin", Host: host}).Sample(context.Background()); got.MemAvailableMiB != 4096 {
		t.Errorf("darwin read cgroups: %+v", got)
	}
	bad := files("sys/fs/cgroup/cgroup.controllers", "\n", "sys/fs/cgroup/memory.max", "oops\n")
	got := (SystemTelemetry{FS: bad, GOOS: "linux", Host: host}).Sample(context.Background())
	if got.MemAvailableMiB != 4096 || got.Sources[len(got.Sources)-1] != "cgroup-error:sys/fs/cgroup/memory.max" {
		t.Errorf("cgroup error: %+v", got)
	}
}

func TestReadCgroupRejectsNonIntegerCPU(t *testing.T) {
	cases := map[string]fstest.MapFS{
		"v2 NaN quota": files("sys/fs/cgroup/cgroup.controllers", "cpu\n", "sys/fs/cgroup/cpu.max", "NaN 100000\n"),
		"v2 Inf quota": files("sys/fs/cgroup/cgroup.controllers", "cpu\n", "sys/fs/cgroup/cpu.max", "Inf 100000\n"),
		"v1 NaN quota": files("sys/fs/cgroup/memory/memory.limit_in_bytes", "1073741824\n", "sys/fs/cgroup/cpu/cpu.cfs_quota_us", "NaN\n"),
		"v1 +Inf":      files("sys/fs/cgroup/memory/memory.limit_in_bytes", "1073741824\n", "sys/fs/cgroup/cpu/cpu.cfs_quota_us", "+Inf\n"),
	}
	for name, fsys := range cases {
		c, err := ReadCgroup(fsys)
		if err == nil || c.CPUs != 0 {
			t.Errorf("%s: got %+v, %v", name, c, err)
		}
		if tel := Combine(HostSample{}, c); tel.LogicalCPUs < 0 {
			t.Errorf("%s: negative LogicalCPUs %d", name, tel.LogicalCPUs)
		}
	}
}
