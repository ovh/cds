package hatchery

import (
	"context"
	"errors"
	"testing"

	"github.com/rockbears/log"
	"go.uber.org/mock/gomock"

	"github.com/ovh/cds/engine/service"
	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/cdsclient/mock_cdsclient"
	"github.com/ovh/cds/sdk/hatchery/mock_hatchery"
)

func TestSendCapacity(t *testing.T) {
	log.Factory = log.NewTestingWrapper(t)
	ctrl := gomock.NewController(t)
	client := mock_cdsclient.NewMockHatcheryServiceClient(ctrl)
	h := mock_hatchery.NewMockInterfaceWithModels(ctrl)
	h.EXPECT().GetRegion().Return("region-a").AnyTimes()
	h.EXPECT().ModelType().Return(sdk.WorkerModelTypeDocker).AnyTimes()
	var cfg service.HatcheryCommonConfiguration
	cfg.Provision.MaxWorker = 5
	h.EXPECT().Configuration().Return(cfg).AnyTimes()
	h.EXPECT().WorkersStarted(gomock.Any()).Return([]string{"w1", "w2", "w3", "w4", "w5"}, nil).AnyTimes()

	c := &Common{Clientv2: client}
	// Not initialized yet: nothing is sent
	c.sendCapacity(context.TODO())

	c.capacityHatchery = h
	c.RecordLimitReached(sdk.HatcheryLimitWorkers)
	expected := sdk.HatcheryCapacity{Region: "region-a", ModelType: sdk.WorkerModelTypeDocker, Workers: 5, MaxWorkers: 5, LimitReached: []string{sdk.HatcheryLimitWorkers}}

	// The limit is kept until a report succeeds
	client.EXPECT().HatcheryCapacity(gomock.Any(), expected).Return(errors.New("api unavailable"))
	c.sendCapacity(context.TODO())
	client.EXPECT().HatcheryCapacity(gomock.Any(), expected).Return(nil)
	c.sendCapacity(context.TODO())

	expected.LimitReached = nil
	client.EXPECT().HatcheryCapacity(gomock.Any(), expected).Return(nil)
	c.sendCapacity(context.TODO())
}
