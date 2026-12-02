package hatchery

import (
	"context"
	"errors"
	"sort"
	"sync"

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
