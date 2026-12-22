package hatchery

import (
	"context"

	"github.com/ovh/cds/sdk"
)

// CanRunJobWithModelV2ForTest exposes canRunJobWithModelV2 to the external test
// package, which cannot build the unexported request itself. The mocks import this
// package, so the tests using them cannot live in it.
func CanRunJobWithModelV2ForTest(ctx context.Context, h InterfaceWithModels, requirements []sdk.Requirement, workerModelV2 string) (*sdk.Model, *sdk.WorkerStarterWorkerModel, error) {
	return canRunJobWithModelV2(ctx, h, workerStarterRequest{
		id:           "job-id",
		requirements: requirements,
	}, workerModelV2)
}

var CheckCapacities = checkCapacities

// SpawnWorkerForJob exposes spawnWorkerForJob for a workflow v2 job.
func SpawnWorkerForJob(ctx context.Context, h Interface, jobID, region string, model sdk.WorkerStarterWorkerModel, cancelAttempt func()) bool {
	return spawnWorkerForJob(ctx, h, workerStarterRequest{id: jobID, region: region, model: model, cancelAttempt: cancelAttempt})
}

// StartWorker marks a worker as starting for a job, named once given a name; the returned func ends it.
func StartWorker(jobID, workerName string) func() {
	startingWorkers.add(jobID)
	if workerName != "" {
		startingWorkers.named(jobID, workerName)
	}
	return func() { startingWorkers.done(jobID) }
}
