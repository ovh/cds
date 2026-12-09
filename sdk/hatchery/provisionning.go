package hatchery

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ovh/cds/sdk/telemetry"

	"github.com/rockbears/log"

	"github.com/ovh/cds/sdk"
)

var (
	nbWorkerToStart int64
	startingWorkers = &workersStarting{names: map[string]string{}}
)

// workersStarting holds the workers requested for a job and not spawned yet, with their name once chosen:
// until listed, they are invisible to the worker pool, and every job checked meanwhile would pass the max workers.
type workersStarting struct {
	mu    sync.Mutex
	names map[string]string
}

func (s *workersStarting) add(jobID string) {
	s.mu.Lock()
	s.names[jobID] = ""
	s.mu.Unlock()
}

func (s *workersStarting) named(jobID, workerName string) {
	s.mu.Lock()
	if _, ok := s.names[jobID]; ok {
		s.names[jobID] = workerName
	}
	s.mu.Unlock()
}

func (s *workersStarting) done(jobID string) {
	s.mu.Lock()
	delete(s.names, jobID)
	s.mu.Unlock()
}

// notListed counts the workers starting that the pool does not hold yet.
func (s *workersStarting) notListed(pool []sdk.PoolWorker) int {
	listed := make(map[string]bool, len(pool))
	for _, w := range pool {
		listed[w.GetName()] = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int
	for _, name := range s.names {
		if name == "" || !listed[name] {
			n++
		}
	}
	return n
}

func checkCapacities(ctx context.Context, h Interface) bool {
	ctx, end := telemetry.Span(ctx, "hatchery.checkCapacities")
	defer end()
	t := time.Now()
	defer func() { log.Debug(ctx, "hatchery> checkCapacities> %.3f seconds elapsed", time.Since(t).Seconds()) }()

	workerPool, err := WorkerPool(ctx, h, sdk.StatusChecking, sdk.StatusWaiting, sdk.StatusBuilding, sdk.StatusWorkerPending, sdk.StatusWorkerRegistering)
	if err != nil {
		log.Error(ctx, "hatchery> checkCapacities> Pool> Error: %v", err)
		return false
	}

	starting := startingWorkers.notListed(workerPool)
	// MaxWorker=0 means unlimited (Amendment B for vSphere hatchery)
	if h.Configuration().Provision.MaxWorker > 0 && len(workerPool)+starting >= h.Configuration().Provision.MaxWorker {
		log.Debug(ctx, "hatchery> checkCapacities> %s has reached the max worker: %d + %d starting (max: %d)", h.Name(), len(workerPool), starting, h.Configuration().Provision.MaxWorker)
		if len(workerPool) > h.Configuration().Provision.MaxWorker {
			for _, w := range workerPool {
				log.Debug(ctx, "hatchery> checkCapacities> %s > pool > %s (status=%v)", h.Name(), w.GetName(), w.GetStatus())
			}
		}
		RecordLimitReached(h, sdk.HatcheryLimitWorkers)
		return false
	}

	var nbPending int
	for _, w := range workerPool {
		if w.GetStatus() == sdk.StatusWorkerPending {
			nbPending++
		}
	}

	maxProv := h.Configuration().Provision.MaxConcurrentProvisioning
	if maxProv < 1 {
		maxProv = defaultMaxProvisioning
	}

	if nbPending >= maxProv {
		log.Info(ctx, "hatchery> checkCapacities> too many pending worker in pool: %d", nbPending)
		return false
	}

	if int(atomic.LoadInt64(&nbWorkerToStart)) >= maxProv {
		log.Info(ctx, "hatchery> checkCapacities> too many starting worker in pool: %d", atomic.LoadInt64(&nbWorkerToStart))
		return false
	}

	return true
}
