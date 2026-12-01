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

func TestCapacityMaxWorkers(t *testing.T) {
	tests := []struct {
		configured, provider, expected int64
	}{
		{configured: 10, provider: 0, expected: 10},
		{configured: 10, provider: 6, expected: 6},
		{configured: 10, provider: 20, expected: 10},
		{configured: 0, provider: 20, expected: 20},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%d-%d", tt.configured, tt.provider), func(t *testing.T) {
			h := &hatcheryWithCapacity{
				MockInterfaceWithModels: newCapacityMock(t, int(tt.configured), nil, nil),
				resources:               hatchery.ResourceCapacity{MaxWorkers: tt.provider},
			}
			c, err := hatchery.Capacity(context.TODO(), h)
			require.NoError(t, err)
			require.Equal(t, tt.expected, c.MaxWorkers)
		})
	}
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
