package resources

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func noEnv(string) string { return "" }

func TestProbeVM(t *testing.T) {
	p := newProbe("testdata/vm", noEnv)
	require.Equal(t, modeVM, p.mode)

	r := p.read()
	// 1500 busy jiffies out of 10000, on 4 CPUs.
	require.Equal(t, 6000.0, r.cpuBusy)
	require.Equal(t, 10000.0, r.cpuTotal)
	require.Equal(t, int64(2000000*1024), r.memCurrent)
	require.Equal(t, int64(8000000*1024), r.memLimit)
	require.Equal(t, int64(3), r.oomKills)
	require.Equal(t, int64(2), r.limitOOMs, "from the top-level cgroups")
	require.Equal(t, 2.5, r.cpuStall)
	require.Equal(t, 1.0, r.memStall)
}

func TestProbeVMOldKernel(t *testing.T) {
	p := newProbe("testdata/vm-old-kernel", noEnv)
	require.Equal(t, modeVM, p.mode)

	r := p.read()
	require.Equal(t, 1500.0, r.cpuBusy)
	require.Equal(t, 10000.0, r.cpuTotal)
	require.Zero(t, r.memCurrent)
	require.Equal(t, int64(2000000*1024), r.memLimit)
	require.Zero(t, r.oomKills)
	require.Zero(t, r.cpuStall)
	require.Zero(t, r.memStall)
}

func TestProbeNothingReadable(t *testing.T) {
	p := newProbe(t.TempDir(), noEnv)
	require.Equal(t, modeVM, p.mode)
	require.Equal(t, reading{}, p.read())
}

func TestProbeCgroupV2(t *testing.T) {
	p := newProbe("testdata/cgroup-v2", noEnv)
	require.Equal(t, modeContainer, p.mode, "detected from the memory limit")
	require.True(t, p.cgroupV2)
	require.Equal(t, filepath.Join("testdata/cgroup-v2", "sys/fs/cgroup"), p.memDir)

	r := p.read()
	require.Equal(t, 5.0, r.cpuBusy)
	require.Zero(t, r.cpuTotal, "the host /proc/stat is never read in a container")
	require.Equal(t, int64(1073741824-268435456), r.memCurrent, "without the inactive page cache")
	require.Equal(t, int64(4294967296), r.memLimit)
	require.Equal(t, int64(1), r.oomKills)
	require.Zero(t, r.limitOOMs, "the limit of a container is its own")
	require.Equal(t, 0.3, r.cpuStall)
	require.Equal(t, 0.1, r.memStall)
}

func TestProbeCgroupV1(t *testing.T) {
	p := newProbe("testdata/cgroup-v1", noEnv)
	require.Equal(t, modeContainer, p.mode)
	require.False(t, p.cgroupV2)
	require.Equal(t, filepath.Join("testdata/cgroup-v1", "sys/fs/cgroup/memory/docker/0123abcd"), p.memDir)
	require.Equal(t, filepath.Join("testdata/cgroup-v1", "sys/fs/cgroup/cpu,cpuacct/docker/0123abcd"), p.cpuDir)

	r := p.read()
	require.Equal(t, 7.5, r.cpuBusy)
	require.Zero(t, r.cpuTotal)
	require.Equal(t, int64(536870912-134217728), r.memCurrent, "without the inactive page cache of the hierarchy")
	require.Equal(t, int64(1073741824), r.memLimit)
	require.Equal(t, int64(2), r.oomKills)
	require.Zero(t, r.cpuStall, "cgroup v1 has no pressure")
	require.Zero(t, r.memStall)
}

func TestProbeContainerFromEnvironment(t *testing.T) {
	p := newProbe("testdata/vm", func(k string) string {
		if k == "KUBERNETES_SERVICE_HOST" {
			return "kubernetes.example.com"
		}
		return ""
	})
	require.Equal(t, modeContainer, p.mode)

	r := p.read()
	require.Zero(t, r.cpuBusy)
	require.Zero(t, r.cpuTotal)
	require.Equal(t, int64(123456789), r.memCurrent)
	require.Zero(t, r.memLimit, "max is no limit")
}

func TestProbeV1NoLimit(t *testing.T) {
	root := t.TempDir()
	mem := filepath.Join(root, "sys/fs/cgroup/memory")
	require.NoError(t, os.MkdirAll(mem, 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "proc/self"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "proc/self/cgroup"), []byte("4:memory:/\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(mem, "memory.usage_in_bytes"), []byte("1024\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(mem, "memory.limit_in_bytes"), []byte("9223372036854771712\n"), 0o644))

	p := newProbe(root, noEnv)
	require.Equal(t, modeVM, p.mode, "no real limit, no container marker")
	require.Zero(t, p.cgroupMemoryLimit())
}

func TestProbeLimitAboveMachineMemory(t *testing.T) {
	root := t.TempDir()
	cg := filepath.Join(root, "sys/fs/cgroup")
	require.NoError(t, os.MkdirAll(cg, 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "proc/self"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "proc/self/cgroup"), []byte("0::/\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "proc/meminfo"), []byte("MemTotal: 1000 kB\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(cg, "cgroup.controllers"), []byte("memory\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(cg, "memory.current"), []byte("1024\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(cg, "memory.max"), []byte("2048000\n"), 0o644))

	p := newProbe(root, noEnv)
	require.Equal(t, modeVM, p.mode)
	require.Zero(t, p.cgroupMemoryLimit())
}

func TestWorkingSetNeverNegative(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "memory.current"), []byte("100\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "memory.stat"), []byte("inactive_file 200\n"), 0o644))
	require.Zero(t, workingSet(dir, "memory.current", "inactive_file"))

	require.NoError(t, os.Remove(filepath.Join(dir, "memory.stat")))
	require.Equal(t, int64(100), workingSet(dir, "memory.current", "inactive_file"), "no memory.stat, no correction")
}

func TestParsePressureSome(t *testing.T) {
	require.Equal(t, 1.5, parsePressureSome([]byte("some avg10=1.00 avg60=0.50 avg300=0.10 total=1500000\n")))
	require.Zero(t, parsePressureSome(nil))
	require.Zero(t, parsePressureSome([]byte("full avg10=0.00 avg60=0.00 avg300=0.00 total=10\n")))
}
