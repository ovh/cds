package resources

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

var t0 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func TestAggregatorContainer(t *testing.T) {
	first := reading{cpuBusy: 10, memCurrent: 100, memLimit: 1000, oomKills: 2, cpuStall: 1, memStall: 5}
	a := newAggregator(true, t0, first)

	busy := first.cpuBusy
	for i := 1; i <= 20; i++ {
		cores := 1.0
		if i == 7 {
			cores = 4
		}
		busy += cores
		r := reading{cpuBusy: busy, memCurrent: 100 + int64(i), memLimit: 1000, oomKills: 2, cpuStall: 1, memStall: 5}
		if i == 10 {
			r.memCurrent = 700
			r.oomKills = 3
		}
		if i == 20 {
			r.oomKills = 3
			r.cpuStall = 3
			r.memStall = 6
		}
		a.add(t0.Add(time.Duration(i)*time.Second), r)
	}

	u := a.usage()
	require.InDelta(t, 23.0/20, u.CPUAvg, 1e-9)
	require.Equal(t, 4.0, u.CPUMax)
	require.InDelta(t, 1.0, u.CPUP95, 0.05)
	require.Equal(t, 1.0, u.CPUCurrent)
	require.Equal(t, int64(700), u.MemoryPeak)
	require.Equal(t, int64(120), u.MemoryCurrent)
	require.Equal(t, int64(1000), u.MemoryLimit)
	require.Equal(t, int64(1), u.OOMKills)
	require.InDelta(t, 0.1, u.CPUPressure, 1e-9)
	require.InDelta(t, 0.05, u.MemoryPressure, 1e-9)
}

func TestAggregatorVM(t *testing.T) {
	// 4 CPUs at 100 jiffies per second: 400 total jiffies per second, busy jiffies scaled by 4.
	a := newAggregator(false, t0, reading{cpuBusy: 4000, cpuTotal: 10000})
	a.add(t0.Add(time.Second), reading{cpuBusy: 4000 + 4*200, cpuTotal: 10400})
	a.add(t0.Add(2*time.Second), reading{cpuBusy: 4800 + 4*100, cpuTotal: 10800})

	u := a.usage()
	require.True(t, a.measured())
	require.InDelta(t, 2.0, u.CPUMax, 1e-9)
	require.InDelta(t, 1.0, u.CPUCurrent, 1e-9)
	require.InDelta(t, 1.5, u.CPUAvg, 1e-9)
	require.LessOrEqual(t, u.CPUP95, u.CPUMax)
}

func TestAggregatorVMOOMKillsUnderLimit(t *testing.T) {
	a := newAggregator(false, t0, reading{oomKills: 1, limitOOMs: 4})
	a.add(t0.Add(time.Second), reading{oomKills: 3, limitOOMs: 5})
	u := a.usage()
	require.Equal(t, int64(1), u.OOMKills, "one kill no cgroup OOM explains")
	require.Equal(t, int64(1), u.OOMKillsUnderLimit)

	a.add(t0.Add(2*time.Second), reading{oomKills: 3, limitOOMs: 9})
	u = a.usage()
	require.Zero(t, u.OOMKills, "a cgroup OOM may not lead to a kill: the kills it explains are capped")
	require.Equal(t, int64(2), u.OOMKillsUnderLimit)

	a.add(t0.Add(3*time.Second), reading{})
	require.Equal(t, int64(2), a.usage().OOMKillsUnderLimit, "a failed read erases nothing")
}

func TestAggregatorSkipsFailedReads(t *testing.T) {
	a := newAggregator(true, t0, reading{cpuBusy: 10})
	a.add(t0.Add(time.Second), reading{})                // failed read
	a.add(t0.Add(2*time.Second), reading{cpuBusy: 12})   // 1 core since the last read that worked
	a.add(t0.Add(3*time.Second), reading{cpuBusy: 12.5}) // 0.5 core
	a.add(t0.Add(4*time.Second), reading{})              // failed read

	u := a.usage()
	require.Equal(t, 1.0, u.CPUMax)
	require.InDelta(t, 2.5/3, u.CPUAvg, 1e-9, "the average stops at the last read that worked")
	require.Zero(t, u.CPUPressure)
}

func TestAggregatorFirstReadFailed(t *testing.T) {
	a := newAggregator(true, t0, reading{})
	a.add(t0.Add(time.Second), reading{cpuBusy: 10})
	a.add(t0.Add(3*time.Second), reading{cpuBusy: 13})

	u := a.usage()
	require.Equal(t, 1.5, u.CPUAvg)
	require.Equal(t, 1.5, u.CPUMax)
}

func TestAggregatorKeepsWhatAFailedReadWouldErase(t *testing.T) {
	a := newAggregator(true, t0, reading{cpuBusy: 10, memCurrent: 100, memLimit: 1000})
	a.add(t0.Add(time.Second), reading{cpuBusy: 11, memCurrent: 200, memLimit: 1000, oomKills: 1, cpuStall: 0.5, memStall: 0.2})
	a.add(t0.Add(2*time.Second), reading{})

	u := a.usage()
	require.Equal(t, int64(1), u.OOMKills)
	require.Equal(t, int64(200), u.MemoryCurrent)
	require.Equal(t, int64(1000), u.MemoryLimit)
	require.InDelta(t, 0.25, u.CPUPressure, 1e-9)
	require.InDelta(t, 0.1, u.MemoryPressure, 1e-9)
}

func TestAggregatorNothingMeasured(t *testing.T) {
	a := newAggregator(false, t0, reading{})
	a.add(t0.Add(time.Second), reading{})
	require.False(t, a.measured())
}

func TestHistogramPercentile(t *testing.T) {
	var h cpuHistogram
	require.Zero(t, h.percentile(0.95))
	for i := 0; i < 90; i++ {
		h.add(0)
	}
	for i := 0; i < 10; i++ {
		h.add(8)
	}
	require.InDelta(t, 8, h.percentile(0.95), 8*0.05)
	require.Equal(t, histMin, h.percentile(0.90))
}
