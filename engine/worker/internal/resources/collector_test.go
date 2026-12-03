package resources

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/rockbears/log"
	"github.com/stretchr/testify/require"

	"github.com/ovh/cds/sdk"
)

type cgroupV2Fixture struct {
	t    *testing.T
	root string
}

func newCgroupV2Fixture(t *testing.T) *cgroupV2Fixture {
	f := &cgroupV2Fixture{t: t, root: t.TempDir()}
	require.NoError(t, os.MkdirAll(filepath.Join(f.root, "proc/self"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(f.root, "sys/fs/cgroup"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(f.root, ".dockerenv"), nil, 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(f.root, "proc/self/cgroup"), []byte("0::/\n"), 0o644))
	f.write("cgroup.controllers", "cpu memory")
	f.write("memory.max", "1000")
	return f
}

func (f *cgroupV2Fixture) write(name, content string) {
	require.NoError(f.t, os.WriteFile(filepath.Join(f.root, "sys/fs/cgroup", name), []byte(content+"\n"), 0o644))
}

// pageCache is reclaimable: with it, memory.current is at the 80 % threshold from the start.
const pageCache = 300

func (f *cgroupV2Fixture) set(cpuUsec, workingSet, oomKills int64) {
	f.write("cpu.stat", "usage_usec "+strconv.FormatInt(cpuUsec, 10))
	f.write("memory.current", strconv.FormatInt(workingSet+pageCache, 10))
	f.write("memory.stat", "anon "+strconv.FormatInt(workingSet, 10)+"\ninactive_file "+strconv.FormatInt(pageCache, 10))
	f.write("memory.events", "oom 0\noom_kill "+strconv.FormatInt(oomKills, 10))
}

type recorder struct {
	sent []sdk.V2JobResourceUsage
	err  error
}

func (r *recorder) send(_ context.Context, u sdk.V2JobResourceUsage) error {
	r.sent = append(r.sent, u)
	return r.err
}

func TestCollector(t *testing.T) {
	log.Factory = log.NewTestingWrapper(t)

	f := newCgroupV2Fixture(t)
	f.set(1_000_000, 500, 0)

	now := t0
	clock := func() time.Time { return now }
	rec := &recorder{}
	c := newCollector(newProbe(f.root, noEnv), rec.send, clock)

	// 0.5 core, working set at 50 %: nothing to send.
	for s := 1; s <= 10; s++ {
		now = at(s)
		f.set(1_000_000+int64(s)*500_000, 500, 0)
		c.step(context.Background())
	}
	require.Empty(t, rec.sent)

	// Memory crosses 80 %: sent at once.
	now = at(11)
	f.set(6_500_000, 850, 0)
	c.step(context.Background())
	require.Len(t, rec.sent, 1)
	require.Equal(t, int64(850), rec.sent[0].MemoryPeak)
	require.Equal(t, int64(1000), rec.sent[0].MemoryLimit)

	// A failing API does not stop the sampling.
	rec.err = errors.New("unavailable")
	now = at(12)
	f.set(7_000_000, 400, 1)
	c.step(context.Background())
	require.Len(t, rec.sent, 1, "rate limited")
	now = at(16)
	c.step(context.Background())
	require.Len(t, rec.sent, 2)
	require.Equal(t, int64(1), rec.sent[1].OOMKills)

	rec.err = nil
	now = at(20)
	c.Finish(context.Background())
	require.Len(t, rec.sent, 3)
	final := rec.sent[2]
	require.InDelta(t, 6.0/20, final.CPUAvg, 1e-9)
	require.Equal(t, int64(850), final.MemoryPeak)
	require.Equal(t, int64(400), final.MemoryCurrent)
	require.Equal(t, int64(1), final.OOMKills)

	c.Stop()
}

func TestCollectorSendsNothingUnmeasured(t *testing.T) {
	rec := &recorder{}
	now := t0
	c := newCollector(newProbe(t.TempDir(), noEnv), rec.send, func() time.Time { return now })
	for s := 1; s <= 40; s++ {
		now = at(s)
		c.step(context.Background())
	}
	c.Finish(context.Background())
	require.Empty(t, rec.sent, "zeros read from nothing are no usage")
}

func TestCollectorPanicNeverReachesTheJob(t *testing.T) {
	log.Factory = log.NewTestingWrapper(t)
	f := newCgroupV2Fixture(t)
	// Memory past 80 %: the first sample sends at once.
	f.set(1_000_000, 850, 0)
	panicking := func(context.Context, sdk.V2JobResourceUsage) error { panic("unexpected") }
	c := newCollector(newProbe(f.root, noEnv), panicking, time.Now)
	ctx, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	c.done = make(chan struct{})
	go c.run(ctx)
	select {
	case <-c.done:
	case <-time.After(5 * time.Second):
		t.Fatal("the sampling should stop on the panic")
	}

	c.Finish(context.Background())
	c.Stop()
}

func TestCollectorWithoutProbe(t *testing.T) {
	c := &Collector{}
	c.Finish(context.Background())
	c.Stop()
}
