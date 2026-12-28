package sdk

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"
)

// Resource report of a job, see specs/job-resource-report.md.

type V2JobResourceVerdict string

const (
	V2JobResourceVerdictOOM        V2JobResourceVerdict = "oom"
	V2JobResourceVerdictUndersized V2JobResourceVerdict = "undersized"
	V2JobResourceVerdictOversized  V2JobResourceVerdict = "oversized"
	V2JobResourceVerdictFits       V2JobResourceVerdict = "fits"
	V2JobResourceVerdictUnknown    V2JobResourceVerdict = "unknown"
)

const (
	V2JobResourceEndReasonOOMKilled        = "oom_killed"
	V2JobResourceEndReasonServiceOOMKilled = "service_oom_killed"
	V2JobResourceEndReasonError            = "error"
)

const (
	HatcheryLimitWorkers    = "workers"
	HatcheryLimitVCPU       = "vcpu"
	HatcheryLimitMemory     = "memory"
	HatcheryLimitProvider   = "provider"
	HatcheryLimitContainers = "containers"
)

// What the groups of a hatchery capacity are, and what they count, see job-resource-report.md §2.
const (
	HatcheryCapacityByEngine = "engine"
	HatcheryCapacityByFlavor = "flavor"

	HatcheryCapacityWorker      = "worker"
	HatcheryCapacityService     = "service"
	HatcheryCapacityStopped     = "stopped"
	HatcheryCapacityProvisioned = "provisioned"
	HatcheryCapacityError       = "error"
)

// V2JobResourceUsage: CPU in cores, memory in bytes, pressures as a 0-1 share of the measured duration.
type V2JobResourceUsage struct {
	CPUAvg        float64 `json:"cpu_avg"`
	CPUP95        float64 `json:"cpu_p95"`
	CPUMax        float64 `json:"cpu_max"`
	CPUCurrent    float64 `json:"cpu_current"`
	MemoryPeak    int64   `json:"memory_peak"`
	MemoryCurrent int64   `json:"memory_current"`
	MemoryLimit   int64   `json:"memory_limit,omitempty"`
	OOMKills      int64   `json:"oom_kills"`
	// OOMKillsUnderLimit: kills at a memory limit set inside a VM, not counted in OOMKills, see job-resource-report.md §1.3.
	OOMKillsUnderLimit int64   `json:"oom_kills_under_limit,omitempty"`
	CPUPressure        float64 `json:"cpu_pressure"`
	MemoryPressure     float64 `json:"memory_pressure"`
}

func (u V2JobResourceUsage) Value() (driver.Value, error) {
	j, err := json.Marshal(u)
	return j, WrapError(err, "cannot marshal V2JobResourceUsage")
}

func (u *V2JobResourceUsage) Scan(src interface{}) error {
	return scanJSON(src, u, "V2JobResourceUsage")
}

// V2JobResourceAllocation: memory and disk in bytes, a zero VCPU meaning no CPU limit.
type V2JobResourceAllocation struct {
	FlavorRequested string  `json:"flavor_requested,omitempty"`
	Flavor          string  `json:"flavor,omitempty"`
	VCPU            float64 `json:"vcpu,omitempty"`
	Memory          int64   `json:"memory,omitempty"`
	Disk            int64   `json:"disk,omitempty"`
	Host            string  `json:"host,omitempty"`
	// Default is set when the hatchery picked its default size, see job-resource-report.md §1.2.
	Default bool `json:"default,omitempty"`
}

func (a V2JobResourceAllocation) Value() (driver.Value, error) {
	j, err := json.Marshal(a)
	return j, WrapError(err, "cannot marshal V2JobResourceAllocation")
}

func (a *V2JobResourceAllocation) Scan(src interface{}) error {
	return scanJSON(src, a, "V2JobResourceAllocation")
}

// V2JobResourceHatcheryReport: empty parts leave the stored report untouched.
type V2JobResourceHatcheryReport struct {
	Allocation *V2JobResourceAllocation `json:"allocation,omitempty"`
	EndReason  string                   `json:"end_reason,omitempty"`
}

type V2JobResourceReport struct {
	RunJobID      string                  `json:"run_job_id" db:"run_job_id"`
	WorkflowRunID string                  `json:"workflow_run_id" db:"workflow_run_id"`
	ProjectKey    string                  `json:"project_key" db:"project_key"`
	VCSServer     string                  `json:"vcs_server" db:"vcs_server"`
	Repository    string                  `json:"repository" db:"repository"`
	WorkflowName  string                  `json:"workflow_name" db:"workflow_name"`
	RunNumber     int64                   `json:"run_number" db:"run_number"`
	JobID         string                  `json:"job_id" db:"job_id"`
	Region        string                  `json:"region" db:"region"`
	ModelType     string                  `json:"model_type" db:"model_type"`
	HatcheryName  string                  `json:"hatchery_name" db:"hatchery_name"`
	Flavor        string                  `json:"flavor" db:"flavor"`
	Created       time.Time               `json:"created" db:"created"`
	Started       *time.Time              `json:"started,omitempty" db:"started"`
	Ended         *time.Time              `json:"ended,omitempty" db:"ended"`
	Allocation    V2JobResourceAllocation `json:"allocation" db:"allocation"`
	Usage         *V2JobResourceUsage     `json:"usage,omitempty" db:"usage"`
	UsageUpdated  *time.Time              `json:"usage_updated,omitempty" db:"usage_updated"`
	EndReason     string                  `json:"end_reason,omitempty" db:"end_reason"`

	CoreSecondsAllocated float64 `json:"core_seconds_allocated" db:"core_seconds_allocated"`
	CoreSecondsUsed      float64 `json:"core_seconds_used" db:"core_seconds_used"`
	// In byte-seconds; Unused is the part above the memory peak.
	MemorySecondsAllocated float64  `json:"memory_seconds_allocated" db:"memory_seconds_allocated"`
	MemorySecondsUnused    float64  `json:"memory_seconds_unused" db:"memory_seconds_unused"`
	CPURatio               *float64 `json:"cpu_ratio,omitempty" db:"cpu_ratio"`
	MemoryRatio            *float64 `json:"memory_ratio,omitempty" db:"memory_ratio"`
	// OOMKills: the kills the worker saw, and the ones the hatchery saw, see job-resource-report.md §1.5.
	OOMKills  int64                `json:"oom_kills" db:"oom_kills"`
	Verdict   V2JobResourceVerdict `json:"verdict,omitempty" db:"verdict"`
	Finalized bool                 `json:"finalized" db:"finalized"`
}

// V2JobResourceThresholds: see job-resource-report.md §1.5.
type V2JobResourceThresholds struct {
	OversizedRatio        float64
	UndersizedMemoryRatio float64
	UndersizedPressure    float64
}

// MemoryAllocated falls back on the limit the worker saw.
func (r V2JobResourceReport) MemoryAllocated() int64 {
	if r.Allocation.Memory > 0 {
		return r.Allocation.Memory
	}
	if r.Usage != nil {
		return r.Usage.MemoryLimit
	}
	return 0
}

// ComputeDerived: see job-resource-report.md §1.5.
func (r *V2JobResourceReport) ComputeDerived(started, ended *time.Time, t V2JobResourceThresholds) {
	r.Started = started
	r.Ended = ended
	r.CoreSecondsAllocated, r.CoreSecondsUsed = 0, 0
	r.MemorySecondsAllocated, r.MemorySecondsUnused = 0, 0
	r.CPURatio, r.MemoryRatio = nil, nil
	r.OOMKills = 0
	if r.Usage != nil {
		r.OOMKills = r.Usage.OOMKills
	}
	// A worker killed for memory may have reported the kill before dying: it counts once.
	switch r.EndReason {
	case V2JobResourceEndReasonOOMKilled:
		r.OOMKills = max(r.OOMKills, 1)
	case V2JobResourceEndReasonServiceOOMKilled:
		r.OOMKills++
	}

	var duration float64
	if started != nil && ended != nil && ended.After(*started) {
		duration = ended.Sub(*started).Seconds()
	}
	r.CoreSecondsAllocated = r.Allocation.VCPU * duration
	mem := r.MemoryAllocated()
	r.MemorySecondsAllocated = float64(mem) * duration

	if r.Usage != nil {
		// A zero max or peak is a value the worker could not read, not a measure.
		if r.Usage.CPUMax > 0 {
			r.CoreSecondsUsed = r.Usage.CPUAvg * duration
		}
		if r.Allocation.VCPU > 0 && r.Usage.CPUMax > 0 {
			v := r.Usage.CPUP95 / r.Allocation.VCPU
			r.CPURatio = &v
		}
		if mem > 0 && r.Usage.MemoryPeak > 0 {
			v := float64(r.Usage.MemoryPeak) / float64(mem)
			r.MemoryRatio = &v
			if r.Usage.MemoryPeak < mem {
				r.MemorySecondsUnused = float64(mem-r.Usage.MemoryPeak) * duration
			}
		}
	}
	r.Verdict = r.computeVerdict(t)
}

func (r V2JobResourceReport) computeVerdict(t V2JobResourceThresholds) V2JobResourceVerdict {
	if r.EndReason == V2JobResourceEndReasonOOMKilled || r.EndReason == V2JobResourceEndReasonServiceOOMKilled {
		return V2JobResourceVerdictOOM
	}
	if r.Usage == nil || (r.Usage.CPUMax == 0 && r.Usage.MemoryPeak == 0) {
		return V2JobResourceVerdictUnknown
	}
	if r.Usage.OOMKills > 0 {
		return V2JobResourceVerdictOOM
	}
	// CPU pressure is left out: a job using every core it sees stalls on CPU whatever its size.
	if !r.Allocation.Default && ((r.MemoryRatio != nil && *r.MemoryRatio >= t.UndersizedMemoryRatio) || r.Usage.MemoryPressure >= t.UndersizedPressure) {
		return V2JobResourceVerdictUndersized
	}
	// Without a CPU limit, memory decides alone; a CPU limit with no measure is not oversized.
	cpuOversized := r.Allocation.VCPU == 0 || (r.CPURatio != nil && *r.CPURatio <= t.OversizedRatio)
	if !r.Allocation.Default && r.MemoryRatio != nil && *r.MemoryRatio <= t.OversizedRatio && cpuOversized {
		return V2JobResourceVerdictOversized
	}
	return V2JobResourceVerdictFits
}

type V2JobResourceAggregate struct {
	ProjectKey           string  `json:"project_key" db:"project_key"`
	VCSServer            string  `json:"vcs_server" db:"vcs_server"`
	Repository           string  `json:"repository" db:"repository"`
	WorkflowName         string  `json:"workflow_name" db:"workflow_name"`
	JobID                string  `json:"job_id" db:"job_id"`
	Flavor               string  `json:"flavor" db:"flavor"`
	Runs                 int64   `json:"runs" db:"runs"`
	CoreSecondsAllocated float64 `json:"core_seconds_allocated" db:"core_seconds_allocated"`
	CoreSecondsUsed      float64 `json:"core_seconds_used" db:"core_seconds_used"`
	// CoreSecondsUsedReserved only counts the runs with a CPU limit.
	CoreSecondsUsedReserved float64 `json:"core_seconds_used_reserved" db:"core_seconds_used_reserved"`
	// CoreSecondsUnused: reserved and not used, by the runs whose CPU was measured, see job-resource-report.md §3.1.
	CoreSecondsUnused      float64          `json:"core_seconds_unused" db:"core_seconds_unused"`
	MemorySecondsAllocated float64          `json:"memory_seconds_allocated" db:"memory_seconds_allocated"`
	MemorySecondsUnused    float64          `json:"memory_seconds_unused" db:"memory_seconds_unused"`
	MemoryRatioP95         *float64         `json:"memory_ratio_p95,omitempty" db:"memory_ratio_p95"`
	OOMKills               int64            `json:"oom_kills" db:"oom_kills"`
	Verdicts               map[string]int64 `json:"verdicts" db:"-"`
	// Verdict is the verdict of the last run, see job-resource-report.md §3.1.
	Verdict V2JobResourceVerdict `json:"verdict,omitempty" db:"verdict"`
	// BuildingSeconds sums the building time of the runs: core-seconds are vCPU × this time.
	BuildingSeconds float64 `json:"building_seconds" db:"building_seconds"`
	// The part of the reservation made by runs on the hatchery default size.
	CoreSecondsAllocatedDefault   float64 `json:"core_seconds_allocated_default" db:"core_seconds_allocated_default"`
	MemorySecondsAllocatedDefault float64 `json:"memory_seconds_allocated_default" db:"memory_seconds_allocated_default"`
	// Size requested and highest usage over the runs, see job-resource-report.md §3.1; absent when never known.
	VCPU          *float64 `json:"vcpu,omitempty" db:"vcpu"`
	Memory        *int64   `json:"memory,omitempty" db:"memory"`
	CPUP95Max     *float64 `json:"cpu_p95_max,omitempty" db:"cpu_p95_max"`
	MemoryPeakMax *int64   `json:"memory_peak_max,omitempty" db:"memory_peak_max"`
	DefaultSize   bool     `json:"default_size" db:"default_size"`
}

type V2JobResourceSummary struct {
	Runs                 int64   `json:"runs"`
	CoreSecondsAllocated float64 `json:"core_seconds_allocated"`
	CoreSecondsUsed      float64 `json:"core_seconds_used"`
	// CoreSecondsUsedReserved only counts the runs with a CPU limit.
	CoreSecondsUsedReserved float64          `json:"core_seconds_used_reserved"`
	CoreSecondsUnused       float64          `json:"core_seconds_unused"`
	MemorySecondsAllocated  float64          `json:"memory_seconds_allocated"`
	MemorySecondsUnused     float64          `json:"memory_seconds_unused"`
	OOMKills                int64            `json:"oom_kills"`
	Verdicts                map[string]int64 `json:"verdicts"`
	BuildingSeconds         float64          `json:"building_seconds"`
	// The part of the reservation made by runs on the hatchery default size.
	CoreSecondsAllocatedDefault   float64 `json:"core_seconds_allocated_default"`
	MemorySecondsAllocatedDefault float64 `json:"memory_seconds_allocated_default"`
}

// Add sums the figures of a job and flavor pair into the totals.
func (s *V2JobResourceSummary) Add(a V2JobResourceAggregate) {
	s.Runs += a.Runs
	s.CoreSecondsAllocated += a.CoreSecondsAllocated
	s.CoreSecondsUsed += a.CoreSecondsUsed
	s.CoreSecondsUsedReserved += a.CoreSecondsUsedReserved
	s.CoreSecondsUnused += a.CoreSecondsUnused
	s.MemorySecondsAllocated += a.MemorySecondsAllocated
	s.MemorySecondsUnused += a.MemorySecondsUnused
	s.BuildingSeconds += a.BuildingSeconds
	s.CoreSecondsAllocatedDefault += a.CoreSecondsAllocatedDefault
	s.MemorySecondsAllocatedDefault += a.MemorySecondsAllocatedDefault
	s.OOMKills += a.OOMKills
	if s.Verdicts == nil {
		s.Verdicts = map[string]int64{}
	}
	for v, n := range a.Verdicts {
		s.Verdicts[v] += n
	}
}

type V2JobResourceProjectReport struct {
	Summary V2JobResourceSummary     `json:"summary"`
	Jobs    []V2JobResourceAggregate `json:"jobs"`
	// Hidden counts the pairs left out of Jobs, their last run fitting or not measured.
	Hidden int64 `json:"hidden"`
	// Workflows, as vcs_server/repository/workflow_name, and Flavors hold every pair of the period, listed or not.
	Workflows []string `json:"workflows,omitempty"`
	Flavors   []string `json:"flavors,omitempty"`
	// Truncated counts the job and flavor pairs to list that the limit of the list left out.
	Truncated int64 `json:"truncated,omitempty"`
	// Projects ranks the projects reserving the most, across projects only; their workflow, job and flavor are empty.
	Projects []V2JobResourceAggregate `json:"projects,omitempty"`
	// OOMJobs ranks the job and flavor pairs with the most out of memory kills, across projects only.
	OOMJobs []V2JobResourceAggregate `json:"oom_jobs,omitempty"`
}

type QueueOverview struct {
	ByStatus []V2QueueCount `json:"by_status"`
}

// HatcheryCapacity: a zero maximum means no such limit; LimitReached covers the time since the previous report.
type HatcheryCapacity struct {
	Region       string   `json:"region"`
	ModelType    string   `json:"model_type"`
	Workers      int64    `json:"workers"`
	MaxWorkers   int64    `json:"max_workers"`
	VCPU         int64    `json:"vcpu"`
	MaxVCPU      int64    `json:"max_vcpu"`
	Memory       int64    `json:"memory"`
	MaxMemory    int64    `json:"max_memory"`
	LimitReached []string `json:"limit_reached,omitempty"`
	// Containers counts workers, services and stopped containers, for a hatchery limiting them.
	Containers    int64                   `json:"containers,omitempty"`
	MaxContainers int64                   `json:"max_containers,omitempty"`
	GroupedBy     string                  `json:"grouped_by,omitempty"`
	Groups        []HatcheryCapacityGroup `json:"groups,omitempty"`
}

// HatcheryCapacityGroup: a docker engine or a flavor; a zero Max means no limit of its own.
type HatcheryCapacityGroup struct {
	Name   string           `json:"name"`
	Max    int64            `json:"max,omitempty"`
	VCPU   int64            `json:"vcpu,omitempty"`
	Memory int64            `json:"memory,omitempty"`
	Counts map[string]int64 `json:"counts"`
}

type HatcheryCapacityView struct {
	HatcheryID   string                `json:"hatchery_id"`
	HatcheryName string                `json:"hatchery_name"`
	Capacity     *HatcheryCapacity     `json:"capacity,omitempty"`
	Updated      *time.Time            `json:"updated,omitempty"`
	Jobs         []V2JobResourceReport `json:"jobs"`
}

type RegionCapacity struct {
	Region    string `json:"region"`
	ModelType string `json:"model_type"`
	Workers   int64  `json:"workers"`
	// MaxWorkers is zero when one of the hatcheries has no worker limit.
	MaxWorkers   int64    `json:"max_workers"`
	VCPU         int64    `json:"vcpu"`
	MaxVCPU      int64    `json:"max_vcpu"`
	LimitReached []string `json:"limit_reached,omitempty"`
	// Hatcheries counts the hatcheries reporting a capacity: with none, the maximums mean nothing.
	Hatcheries int64 `json:"hatcheries"`
	// Efficiency is the CPU used by the running jobs over the vCPU allocated to them.
	Efficiency  *float64 `json:"efficiency,omitempty"`
	JobsWaiting int64    `json:"jobs_waiting"`
}

func scanJSON(src interface{}, dest interface{}, name string) error {
	if src == nil {
		return nil
	}
	source, ok := src.([]byte)
	if !ok {
		return WithStack(fmt.Errorf("type assertion .([]byte) failed (%T)", src))
	}
	return WrapError(json.Unmarshal(source, dest), "cannot unmarshal %s", name)
}
