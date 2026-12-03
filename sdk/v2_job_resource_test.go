package sdk

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestV2JobResourceReportComputeDerived(t *testing.T) {
	const gib = int64(1 << 30)
	thresholds := V2JobResourceThresholds{OversizedRatio: 0.5, UndersizedMemoryRatio: 0.9, UndersizedPressure: 0.1}
	started := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	ended := started.Add(10 * time.Minute)
	alloc := V2JobResourceAllocation{VCPU: 4, Memory: 8 * gib}

	for _, tc := range []struct {
		name     string
		report   V2JobResourceReport
		expected V2JobResourceVerdict
	}{
		{"no usage", V2JobResourceReport{Allocation: alloc}, V2JobResourceVerdictUnknown},
		{"nothing could be read", V2JobResourceReport{Allocation: alloc, Usage: &V2JobResourceUsage{}}, V2JobResourceVerdictUnknown},
		{"killed for memory by the hatchery", V2JobResourceReport{Allocation: alloc, EndReason: V2JobResourceEndReasonOOMKilled}, V2JobResourceVerdictOOM},
		{"a service killed for memory", V2JobResourceReport{Allocation: alloc, EndReason: V2JobResourceEndReasonServiceOOMKilled, Usage: &V2JobResourceUsage{CPUP95: 3, CPUMax: 3, MemoryPeak: 6 * gib}}, V2JobResourceVerdictOOM},
		{"oom kill seen by the worker", V2JobResourceReport{Allocation: alloc, Usage: &V2JobResourceUsage{CPUP95: 1, CPUMax: 1, MemoryPeak: gib, OOMKills: 1}}, V2JobResourceVerdictOOM},
		{"memory near the limit", V2JobResourceReport{Allocation: alloc, Usage: &V2JobResourceUsage{CPUP95: 1, CPUMax: 1, MemoryPeak: 15 * gib / 2}}, V2JobResourceVerdictUndersized},
		{"stalled on memory", V2JobResourceReport{Allocation: alloc, Usage: &V2JobResourceUsage{CPUP95: 2, CPUMax: 2, MemoryPeak: 6 * gib, MemoryPressure: 0.2}}, V2JobResourceVerdictUndersized},
		{"stalled on cpu is not undersized", V2JobResourceReport{Allocation: alloc, Usage: &V2JobResourceUsage{CPUP95: 4, CPUMax: 4, MemoryPeak: gib, CPUPressure: 0.2}}, V2JobResourceVerdictFits},
		{"half of everything unused", V2JobResourceReport{Allocation: alloc, Usage: &V2JobResourceUsage{CPUP95: 2, CPUMax: 2, MemoryPeak: 4 * gib}}, V2JobResourceVerdictOversized},
		{"the default size of the hatchery is never oversized", V2JobResourceReport{Allocation: V2JobResourceAllocation{VCPU: 4, Memory: 8 * gib, Default: true}, Usage: &V2JobResourceUsage{CPUP95: 1, CPUMax: 1, MemoryPeak: gib}}, V2JobResourceVerdictFits},
		{"the default size of the hatchery is never undersized", V2JobResourceReport{Allocation: V2JobResourceAllocation{VCPU: 4, Memory: 8 * gib, Default: true}, Usage: &V2JobResourceUsage{CPUP95: 1, CPUMax: 1, MemoryPeak: 15 * gib / 2, MemoryPressure: 0.2}}, V2JobResourceVerdictFits},
		{"the default size can still run out of memory", V2JobResourceReport{Allocation: V2JobResourceAllocation{VCPU: 4, Memory: 8 * gib, Default: true}, Usage: &V2JobResourceUsage{CPUP95: 1, CPUMax: 1, MemoryPeak: 8 * gib, OOMKills: 1}}, V2JobResourceVerdictOOM},
		{"cpu used, memory not", V2JobResourceReport{Allocation: alloc, Usage: &V2JobResourceUsage{CPUP95: 3.5, CPUMax: 3.5, MemoryPeak: gib}}, V2JobResourceVerdictFits},
		{"no cpu limit: memory decides", V2JobResourceReport{Allocation: V2JobResourceAllocation{Memory: 8 * gib}, Usage: &V2JobResourceUsage{CPUP95: 6, CPUMax: 6, MemoryPeak: gib}}, V2JobResourceVerdictOversized},
		{"a cpu limit that could not be measured is not oversized", V2JobResourceReport{Allocation: alloc, Usage: &V2JobResourceUsage{MemoryPeak: gib}}, V2JobResourceVerdictFits},
		{"no allocation: the limit seen by the worker", V2JobResourceReport{Usage: &V2JobResourceUsage{CPUP95: 6, CPUMax: 6, MemoryPeak: 7 * gib, MemoryLimit: 8 * gib}}, V2JobResourceVerdictFits},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.report
			r.ComputeDerived(&started, &ended, thresholds)
			require.Equal(t, tc.expected, r.Verdict)
		})
	}

	t.Run("core seconds", func(t *testing.T) {
		r := V2JobResourceReport{Allocation: alloc, Usage: &V2JobResourceUsage{CPUAvg: 1.5, CPUP95: 2, CPUMax: 2, MemoryPeak: 2 * gib}}
		r.ComputeDerived(&started, &ended, thresholds)
		require.Equal(t, 4*600.0, r.CoreSecondsAllocated)
		require.Equal(t, 1.5*600, r.CoreSecondsUsed)
		require.Equal(t, float64(8*gib)*600, r.MemorySecondsAllocated)
		require.Equal(t, float64(6*gib)*600, r.MemorySecondsUnused, "what the job was given above its peak")
		require.NotNil(t, r.CPURatio)
		require.Equal(t, 0.5, *r.CPURatio)
		require.NotNil(t, r.MemoryRatio)
		require.Equal(t, 0.25, *r.MemoryRatio)
	})

	t.Run("a cpu that could not be measured is not counted as unused", func(t *testing.T) {
		r := V2JobResourceReport{Allocation: alloc, Usage: &V2JobResourceUsage{CPUAvg: 1, MemoryPeak: 2 * gib}}
		r.ComputeDerived(&started, &ended, thresholds)
		require.Equal(t, 4*600.0, r.CoreSecondsAllocated)
		require.Zero(t, r.CoreSecondsUsed)
		require.Nil(t, r.CPURatio)
	})

	t.Run("a worker killed for memory counts once", func(t *testing.T) {
		r := V2JobResourceReport{Allocation: alloc, EndReason: V2JobResourceEndReasonOOMKilled, Usage: &V2JobResourceUsage{CPUP95: 1, CPUMax: 1, MemoryPeak: gib, OOMKills: 1}}
		r.ComputeDerived(&started, &ended, thresholds)
		require.Equal(t, int64(1), r.OOMKills)
		r.EndReason = V2JobResourceEndReasonServiceOOMKilled
		r.ComputeDerived(&started, &ended, thresholds)
		require.Equal(t, int64(2), r.OOMKills, "the worker does not measure its services")
	})

	t.Run("a job that never started has no duration", func(t *testing.T) {
		r := V2JobResourceReport{Allocation: alloc, Usage: &V2JobResourceUsage{CPUAvg: 1}}
		r.ComputeDerived(nil, &ended, thresholds)
		require.Zero(t, r.CoreSecondsAllocated)
		require.Zero(t, r.CoreSecondsUsed)
	})
}
