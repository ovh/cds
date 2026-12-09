package hatchery_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/rockbears/log"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/ovh/cds/engine/service"
	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/cdsclient/mock_cdsclient"
	"github.com/ovh/cds/sdk/hatchery"
	"github.com/ovh/cds/sdk/hatchery/mock_hatchery"
)

type hatcheryWithCapacity struct {
	*mock_hatchery.MockInterfaceWithModels
	resources hatchery.ResourceCapacity
	err       error
	limits    hatchery.LimitsReached
}

func (h *hatcheryWithCapacity) ResourceCapacity(context.Context) (hatchery.ResourceCapacity, error) {
	return h.resources, h.err
}

func (h *hatcheryWithCapacity) RecordLimitReached(limit string) {
	h.limits.Add(limit)
}

func newCapacityMock(t *testing.T, maxWorker int, workers []string, workersErr error) *mock_hatchery.MockInterfaceWithModels {
	log.Factory = log.NewTestingWrapper(t)
	m := mock_hatchery.NewMockInterfaceWithModels(gomock.NewController(t))
	m.EXPECT().GetRegion().Return("region-a").AnyTimes()
	m.EXPECT().ModelType().Return(sdk.WorkerModelTypeOpenstack).AnyTimes()
	var cfg service.HatcheryCommonConfiguration
	cfg.Provision.MaxWorker = maxWorker
	m.EXPECT().Configuration().Return(cfg).AnyTimes()
	m.EXPECT().WorkersStarted(gomock.Any()).Return(workers, workersErr).AnyTimes()
	return m
}

func TestCapacity(t *testing.T) {
	m := newCapacityMock(t, 10, []string{"w1", "w2", "w3"}, nil)

	c, err := hatchery.Capacity(context.TODO(), m)
	require.NoError(t, err)
	require.Equal(t, sdk.HatcheryCapacity{Region: "region-a", ModelType: sdk.WorkerModelTypeOpenstack, Workers: 3, MaxWorkers: 10}, c)

	h := &hatcheryWithCapacity{MockInterfaceWithModels: m, resources: hatchery.ResourceCapacity{VCPU: 12, MaxVCPU: 40, Memory: 24 << 30, MaxMemory: 80 << 30}}
	c, err = hatchery.Capacity(context.TODO(), h)
	require.NoError(t, err)
	require.Equal(t, sdk.HatcheryCapacity{
		Region: "region-a", ModelType: sdk.WorkerModelTypeOpenstack, Workers: 3, MaxWorkers: 10,
		VCPU: 12, MaxVCPU: 40, Memory: 24 << 30, MaxMemory: 80 << 30,
	}, c)

	h.err = errors.New("provider unavailable")
	_, err = hatchery.Capacity(context.TODO(), h)
	require.Error(t, err)
}

func TestCapacityContainers(t *testing.T) {
	groups := []sdk.HatcheryCapacityGroup{{Name: "engine-1", Max: 4, Counts: map[string]int64{sdk.HatcheryCapacityWorker: 2, sdk.HatcheryCapacityService: 2}}}
	h := &hatcheryWithCapacity{
		MockInterfaceWithModels: newCapacityMock(t, 10, []string{"w1", "w2"}, nil),
		resources:               hatchery.ResourceCapacity{Containers: 4, MaxContainers: 4, GroupedBy: sdk.HatcheryCapacityByEngine, Groups: groups},
	}
	c, err := hatchery.Capacity(context.TODO(), h)
	require.NoError(t, err)
	// The containers never stand for the workers, see job-resource-report.md §2.
	require.Equal(t, sdk.HatcheryCapacity{
		Region: "region-a", ModelType: sdk.WorkerModelTypeOpenstack, Workers: 2, MaxWorkers: 10,
		Containers: 4, MaxContainers: 4, GroupedBy: sdk.HatcheryCapacityByEngine, Groups: groups,
	}, c)
}

func TestCapacityIncompleteWorkers(t *testing.T) {
	m := newCapacityMock(t, 0, []string{"w1"}, fmt.Errorf("%w: engine down", hatchery.ErrIncompleteWorkersStarted))
	c, err := hatchery.Capacity(context.TODO(), m)
	require.NoError(t, err)
	require.Equal(t, int64(1), c.Workers)

	m = newCapacityMock(t, 0, nil, errors.New("unable to list"))
	_, err = hatchery.Capacity(context.TODO(), m)
	require.Error(t, err)
}

func TestLimitsReached(t *testing.T) {
	var l hatchery.LimitsReached
	require.Empty(t, l.List())

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if i%2 == 0 {
				l.Add(sdk.HatcheryLimitWorkers)
			} else {
				l.Add(sdk.HatcheryLimitVCPU)
			}
		}(i)
	}
	wg.Wait()

	reported := l.List()
	require.Equal(t, []string{sdk.HatcheryLimitVCPU, sdk.HatcheryLimitWorkers}, reported)

	// A limit reached while the report is sent is kept for the next one
	l.Add(sdk.HatcheryLimitMemory)
	l.Remove(reported)
	require.Equal(t, []string{sdk.HatcheryLimitMemory}, l.List())
}

func TestRecordLimitReached(t *testing.T) {
	h := &hatcheryWithCapacity{MockInterfaceWithModels: newCapacityMock(t, 0, nil, nil)}
	hatchery.RecordLimitReached(h, sdk.HatcheryLimitProvider)
	require.Equal(t, []string{sdk.HatcheryLimitProvider}, h.limits.List())

	// Hatcheries without an accumulator are ignored
	hatchery.RecordLimitReached(h.MockInterfaceWithModels, sdk.HatcheryLimitProvider)
}

func TestSendJobAllocation(t *testing.T) {
	log.Factory = log.NewTestingWrapper(t)
	ctrl := gomock.NewController(t)
	m := mock_hatchery.NewMockInterface(ctrl)
	client := mock_cdsclient.NewMockHatcheryServiceClient(ctrl)
	m.EXPECT().CDSClientV2().Return(client).AnyTimes()
	m.EXPECT().GetRegion().Return("region-a").AnyTimes()

	runJobID := sdk.UUID()
	allocation := sdk.V2JobResourceAllocation{FlavorRequested: "large", Flavor: "medium", VCPU: 4, Memory: 15 << 30}

	// v1 jobs and register workers have no report
	hatchery.SendJobAllocation(context.TODO(), m, hatchery.SpawnArguments{JobID: "42"}, allocation)
	hatchery.SendJobAllocation(context.TODO(), m, hatchery.SpawnArguments{JobID: runJobID, RegisterOnly: true}, allocation)

	sized := sdk.WorkerStarterWorkerModel{ModelV2: &sdk.V2WorkerModel{Type: sdk.WorkerModelTypeOpenstack}, Flavor: "large"}
	client.EXPECT().V2HatcheryJobResources(gomock.Any(), "region-a", runJobID, sdk.V2JobResourceHatcheryReport{Allocation: &allocation}).Return(nil)
	hatchery.SendJobAllocation(context.TODO(), m, hatchery.SpawnArguments{JobID: runJobID, Model: sized}, allocation)

	// No size asked by the job nor its model: flagged as default
	byDefault := allocation
	byDefault.Default = true
	client.EXPECT().V2HatcheryJobResources(gomock.Any(), "region-a", runJobID, sdk.V2JobResourceHatcheryReport{Allocation: &byDefault}).Return(nil)
	hatchery.SendJobAllocation(context.TODO(), m, hatchery.SpawnArguments{JobID: runJobID}, allocation)

	// A failure is only logged
	client.EXPECT().V2HatcheryJobResources(gomock.Any(), "region-b", runJobID, gomock.Any()).Return(errors.New("api unavailable"))
	hatchery.SendJobAllocation(context.TODO(), m, hatchery.SpawnArguments{JobID: runJobID, Region: "region-b"}, allocation)
}

func TestSendJobEndReason(t *testing.T) {
	log.Factory = log.NewTestingWrapper(t)
	ctrl := gomock.NewController(t)
	m := mock_hatchery.NewMockInterface(ctrl)
	client := mock_cdsclient.NewMockHatcheryServiceClient(ctrl)
	m.EXPECT().CDSClientV2().Return(client).AnyTimes()
	m.EXPECT().GetRegion().Return("region-a").AnyTimes()

	hatchery.SendJobEndReason(context.TODO(), m, "", sdk.V2JobResourceEndReasonError)
	hatchery.SendJobEndReason(context.TODO(), m, "42", sdk.V2JobResourceEndReasonError)

	runJobID := sdk.UUID()
	client.EXPECT().V2HatcheryJobResources(gomock.Any(), "region-a", runJobID, sdk.V2JobResourceHatcheryReport{EndReason: sdk.V2JobResourceEndReasonError}).Return(nil)
	hatchery.SendJobEndReason(context.TODO(), m, runJobID, sdk.V2JobResourceEndReasonError)
}

type hatcheryWithLimits struct {
	*mock_hatchery.MockInterface
	limits hatchery.LimitsReached
}

func (h *hatcheryWithLimits) RecordLimitReached(limit string) {
	h.limits.Add(limit)
}

func TestCheckCapacitiesRecordsMaxWorker(t *testing.T) {
	mockHatchery, _ := newWorkerPoolMocks(t)
	mockHatchery.EXPECT().WorkersStarted(gomock.Any()).Return([]string{"w1", "w2"}, nil)
	var cfg service.HatcheryCommonConfiguration
	cfg.Provision.MaxWorker = 2
	mockHatchery.EXPECT().Configuration().Return(cfg).AnyTimes()
	h := &hatcheryWithLimits{MockInterface: mockHatchery}

	require.False(t, hatchery.CheckCapacities(context.TODO(), h))
	require.Equal(t, []string{sdk.HatcheryLimitWorkers}, h.limits.List())
}

func TestCheckCapacitiesCountsStartingWorkers(t *testing.T) {
	mockHatchery, mockCDSClient := newWorkerPoolMocks(t)
	mockCDSClient.EXPECT().WorkerList(gomock.Any()).Return([]sdk.Worker{
		{ID: "1", Name: "w1", Status: sdk.StatusBuilding},
		{ID: "2", Name: "w2", Status: sdk.StatusBuilding},
	}, nil)
	// The pool edits the list it is given.
	mockHatchery.EXPECT().WorkersStarted(gomock.Any()).DoAndReturn(func(context.Context) ([]string, error) {
		return []string{"w1", "w2"}, nil
	}).Times(2)
	var cfg service.HatcheryCommonConfiguration
	cfg.Provision.MaxWorker = 4
	mockHatchery.EXPECT().Configuration().Return(cfg).AnyTimes()
	h := &hatcheryWithLimits{MockInterface: mockHatchery}

	defer hatchery.StartWorker("job-a", "")()
	defer hatchery.StartWorker("job-b", "w1")()
	require.True(t, hatchery.CheckCapacities(context.TODO(), h), "w1 is listed already, job-a makes the third worker")

	defer hatchery.StartWorker("job-c", "w3")()
	require.False(t, hatchery.CheckCapacities(context.TODO(), h), "job-c makes the fourth")
	require.Equal(t, []string{sdk.HatcheryLimitWorkers}, h.limits.List())
}

func TestUsesDefaultSize(t *testing.T) {
	docker := &sdk.V2WorkerModel{Type: sdk.WorkerModelTypeDocker}
	openstack := &sdk.V2WorkerModel{Type: sdk.WorkerModelTypeOpenstack}
	for _, tc := range []struct {
		name     string
		args     hatchery.SpawnArguments
		expected bool
	}{
		{"container without memory", hatchery.SpawnArguments{Model: sdk.WorkerStarterWorkerModel{ModelV2: docker}}, true},
		{"container with the memory of the job", hatchery.SpawnArguments{Model: sdk.WorkerStarterWorkerModel{ModelV2: docker, Memory: 4096}}, false},
		{"container with a memory requirement", hatchery.SpawnArguments{Model: sdk.WorkerStarterWorkerModel{ModelV2: docker}, Requirements: []sdk.Requirement{{Type: sdk.MemoryRequirement, Value: "4096"}}}, false},
		{"virtual machine without flavor", hatchery.SpawnArguments{Model: sdk.WorkerStarterWorkerModel{ModelV2: openstack}}, true},
		{"virtual machine with the flavor of the job", hatchery.SpawnArguments{Model: sdk.WorkerStarterWorkerModel{ModelV2: openstack, Flavor: "large"}}, false},
		{"virtual machine with the flavor of its model", hatchery.SpawnArguments{Model: sdk.WorkerStarterWorkerModel{ModelV2: openstack, OpenstackSpec: sdk.V2WorkerModelOpenstackSpec{Flavor: "large"}}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.expected, hatchery.UsesDefaultSize(tc.args))
		})
	}
}
