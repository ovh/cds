package hatchery

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/rockbears/log"

	"github.com/ovh/cds/sdk"
)

// ResourceCapacity: memory in bytes, a zero maximum meaning no such limit.
type ResourceCapacity struct {
	// MaxWorkers is a provider limit, reported instead of the configured one when lower.
	MaxWorkers int64
	// Workers is counted the way the provider counts against MaxWorkers.
	Workers   int64
	VCPU      int64
	MaxVCPU   int64
	Memory    int64
	MaxMemory int64
}

type InterfaceWithCapacity interface {
	ResourceCapacity(ctx context.Context) (ResourceCapacity, error)
}

type InterfaceWithLimitsReached interface {
	RecordLimitReached(limit string)
}

func RecordLimitReached(h Interface, limit string) {
	if r, ok := h.(InterfaceWithLimitsReached); ok {
		r.RecordLimitReached(limit)
	}
}

// LimitsReached accumulates the limits reached between two capacity reports.
type LimitsReached struct {
	mu     sync.Mutex
	limits map[string]struct{}
}

func (l *LimitsReached) Add(limit string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.limits == nil {
		l.limits = make(map[string]struct{})
	}
	l.limits[limit] = struct{}{}
}

func (l *LimitsReached) List() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	res := make([]string, 0, len(l.limits))
	for limit := range l.limits {
		res = append(res, limit)
	}
	sort.Strings(res)
	return res
}

// Remove keeps the limits recorded since List was called.
func (l *LimitsReached) Remove(limits []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, limit := range limits {
		delete(l.limits, limit)
	}
}

// Capacity leaves LimitReached to the caller.
func Capacity(ctx context.Context, h InterfaceWithModels) (sdk.HatcheryCapacity, error) {
	c := sdk.HatcheryCapacity{
		Region:     h.GetRegion(),
		ModelType:  h.ModelType(),
		MaxWorkers: int64(h.Configuration().Provision.MaxWorker),
	}

	workers, err := h.WorkersStarted(ctx)
	if err != nil && !errors.Is(err, ErrIncompleteWorkersStarted) {
		return c, err
	}
	c.Workers = int64(len(workers))

	if hc, ok := h.(InterfaceWithCapacity); ok {
		r, err := hc.ResourceCapacity(ctx)
		if err != nil {
			return c, err
		}
		c.VCPU, c.MaxVCPU, c.Memory, c.MaxMemory = r.VCPU, r.MaxVCPU, r.Memory, r.MaxMemory
		if r.MaxWorkers > 0 && (c.MaxWorkers == 0 || r.MaxWorkers < c.MaxWorkers) {
			c.Workers, c.MaxWorkers = r.Workers, r.MaxWorkers
		}
	}
	return c, nil
}

func IsJobV2Spawn(spawnArgs SpawnArguments) bool {
	return !spawnArgs.RegisterOnly && sdk.IsValidUUID(spawnArgs.JobID)
}

// SendJobAllocation only logs a failure: it never fails the spawn.
func SendJobAllocation(ctx context.Context, h Interface, spawnArgs SpawnArguments, allocation sdk.V2JobResourceAllocation) {
	if !IsJobV2Spawn(spawnArgs) {
		return
	}
	region := spawnArgs.Region
	if region == "" {
		region = h.GetRegion()
	}
	allocation.Default = UsesDefaultSize(spawnArgs)
	sendJobResources(ctx, h, region, spawnArgs.JobID, sdk.V2JobResourceHatcheryReport{Allocation: &allocation})
}

// UsesDefaultSize: a container is sized by its memory, a virtual machine by its flavor.
func UsesDefaultSize(spawnArgs SpawnArguments) bool {
	if spawnArgs.Model.ModelV2 != nil && spawnArgs.Model.ModelV2.Type == sdk.WorkerModelTypeDocker {
		if spawnArgs.Model.Memory != 0 {
			return false
		}
		for _, r := range spawnArgs.Requirements {
			if r.Type == sdk.MemoryRequirement && r.Value != "" {
				return false
			}
		}
		return true
	}
	return spawnArgs.Model.GetFlavor(spawnArgs.Requirements, "") == ""
}

func SendJobEndReason(ctx context.Context, h Interface, runJobID, endReason string) {
	if !sdk.IsValidUUID(runJobID) {
		return
	}
	log.Info(ctx, "job %s ended with reason %q", runJobID, endReason)
	sendJobResources(ctx, h, h.GetRegion(), runJobID, sdk.V2JobResourceHatcheryReport{EndReason: endReason})
}

func sendJobResources(ctx context.Context, h Interface, region, runJobID string, report sdk.V2JobResourceHatcheryReport) {
	if h.CDSClientV2() == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := h.CDSClientV2().V2HatcheryJobResources(ctx, region, runJobID, report); err != nil {
		log.Warn(ctx, "unable to send the resources of job %s: %v", runJobID, err)
	}
}
