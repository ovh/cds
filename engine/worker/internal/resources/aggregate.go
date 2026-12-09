package resources

import (
	"math"
	"time"

	"github.com/ovh/cds/sdk"
)

// The p95 is read from a log-scale histogram: bucket i > 0 holds the values in
// [histMin*histGrowth^(i-1), histMin*histGrowth^i), so the error is at most 5 % of the value.
const (
	histMin     = 0.01
	histGrowth  = 1.05
	histBuckets = 240 // up to ~1000 cores
)

type cpuHistogram struct {
	counts [histBuckets]int64
	total  int64
}

func (h *cpuHistogram) add(v float64) {
	i := 0
	if v >= histMin {
		i = 1 + int(math.Log(v/histMin)/math.Log(histGrowth))
		if i >= histBuckets {
			i = histBuckets - 1
		}
	}
	h.counts[i]++
	h.total++
}

// percentile returns the upper bound of the bucket holding the q-th quantile.
func (h *cpuHistogram) percentile(q float64) float64 {
	if h.total == 0 {
		return 0
	}
	rank := int64(math.Ceil(q * float64(h.total)))
	var seen int64
	for i, c := range h.counts {
		seen += c
		if seen >= rank {
			if i == 0 {
				return histMin
			}
			return histMin * math.Pow(histGrowth, float64(i))
		}
	}
	return 0
}

type aggregator struct {
	// wallCPU: CPU counters are seconds against elapsed time (container), else jiffies against total jiffies (VM).
	wallCPU bool

	startAt time.Time
	lastAt  time.Time
	first   reading
	// latest keeps what a failed read would zero: counters only grow, memory is never 0 for a running job.
	latest reading
	// The first and the last readings of the CPU counters, a failed read being skipped.
	cpuFirst, cpuPrev     reading
	cpuFirstAt, cpuPrevAt time.Time
	cpuRead               bool

	hist        cpuHistogram
	cpuMeasured bool
	cpuMax      float64
	cpuCurrent  float64
	memPeak     int64
}

func newAggregator(wallCPU bool, now time.Time, first reading) *aggregator {
	a := &aggregator{wallCPU: wallCPU, startAt: now, lastAt: now, first: first, latest: first}
	a.memPeak = first.memCurrent
	a.addCPU(now, first)
	return a
}

func (a *aggregator) add(now time.Time, r reading) {
	a.addCPU(now, r)
	a.memPeak = max(a.memPeak, r.memCurrent)
	a.lastAt = now
	a.latest.oomKills = max(a.latest.oomKills, r.oomKills)
	a.latest.limitOOMs = max(a.latest.limitOOMs, r.limitOOMs)
	a.latest.cpuStall = max(a.latest.cpuStall, r.cpuStall)
	a.latest.memStall = max(a.latest.memStall, r.memStall)
	if r.memCurrent > 0 {
		a.latest.memCurrent = r.memCurrent
	}
	if r.memLimit > 0 {
		a.latest.memLimit = r.memLimit
	}
}

func (a *aggregator) addCPU(now time.Time, r reading) {
	// A zero counter comes from a failed read, not a measure.
	if r.cpuBusy <= 0 || (!a.wallCPU && r.cpuTotal <= 0) {
		return
	}
	if !a.cpuRead {
		a.cpuFirst, a.cpuFirstAt, a.cpuRead = r, now, true
	} else if cores, ok := a.cores(a.cpuPrev, r, now.Sub(a.cpuPrevAt)); ok {
		a.cpuCurrent = cores
		a.cpuMax = max(a.cpuMax, cores)
		a.hist.add(cores)
		a.cpuMeasured = true
	}
	a.cpuPrev, a.cpuPrevAt = r, now
}

// measured is false until a CPU or memory value could be read: nothing is worth sending before.
func (a *aggregator) measured() bool {
	return a.cpuMeasured || a.memPeak > 0
}

func (a *aggregator) cores(from, to reading, elapsed time.Duration) (float64, bool) {
	busy := to.cpuBusy - from.cpuBusy
	total := to.cpuTotal - from.cpuTotal
	if a.wallCPU {
		total = elapsed.Seconds()
	}
	if busy < 0 || total <= 0 {
		return 0, false
	}
	return busy / total, true
}

func (a *aggregator) usage() sdk.V2JobResourceUsage {
	elapsed := a.lastAt.Sub(a.startAt)
	kills := max(0, a.latest.oomKills-a.first.oomKills)
	// A kill no cgroup OOM explains is the machine running out of memory.
	underLimit := min(kills, max(0, a.latest.limitOOMs-a.first.limitOOMs))
	u := sdk.V2JobResourceUsage{
		CPUP95:             min(a.hist.percentile(0.95), a.cpuMax),
		CPUMax:             a.cpuMax,
		CPUCurrent:         a.cpuCurrent,
		MemoryPeak:         a.memPeak,
		MemoryCurrent:      a.latest.memCurrent,
		MemoryLimit:        a.latest.memLimit,
		OOMKills:           kills - underLimit,
		OOMKillsUnderLimit: underLimit,
	}
	if avg, ok := a.cores(a.cpuFirst, a.cpuPrev, a.cpuPrevAt.Sub(a.cpuFirstAt)); ok {
		u.CPUAvg = avg
	}
	if s := elapsed.Seconds(); s > 0 {
		u.CPUPressure = share(a.latest.cpuStall-a.first.cpuStall, s)
		u.MemoryPressure = share(a.latest.memStall-a.first.memStall, s)
	}
	return u
}

func share(part, total float64) float64 {
	return min(1, max(0, part/total))
}
