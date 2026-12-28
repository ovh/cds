package hatchery_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/rockbears/log"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/ovh/cds/engine/service"
	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/cdsclient"
	"github.com/ovh/cds/sdk/cdsclient/mock_cdsclient"
	"github.com/ovh/cds/sdk/hatchery"
	"github.com/ovh/cds/sdk/hatchery/mock_hatchery"
	"github.com/ovh/cds/sdk/jws"
)

func TestSpawnWorkerForJobReleasesUnavailable(t *testing.T) {
	log.Factory = log.NewTestingWrapper(t)
	jobID := sdk.UUID()

	releasedUnavailable := func(mod cdsclient.RequestModifier) bool {
		req, _ := http.NewRequest(http.MethodDelete, "https://cds-api.example.com", nil)
		mod(req)
		return req.URL.Query().Get("unavailable") == "true"
	}

	for _, tc := range []struct {
		name        string
		spawnErr    error
		unavailable bool
	}{
		{name: "engine did not answer", spawnErr: sdk.NewErrorWithStack(errors.New("timeout"), sdk.ErrServiceUnavailable), unavailable: true},
		{name: "other error", spawnErr: errors.New("unable to create container")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			h := mock_hatchery.NewMockInterface(ctrl)
			clientV2 := mock_cdsclient.NewMockHatcheryServiceClient(ctrl)

			privateKey, err := jws.NewRandomRSAKey()
			require.NoError(t, err)
			pending := &sdk.HatcheryPendingWorkerCreation{}
			pending.Init()

			h.EXPECT().Name().Return("my-hatchery").AnyTimes()
			h.EXPECT().Type().Return(sdk.TypeHatchery).AnyTimes()
			h.EXPECT().Configuration().Return(service.HatcheryCommonConfiguration{}).AnyTimes()
			h.EXPECT().GetMapPendingWorkerCreation().Return(pending).AnyTimes()
			h.EXPECT().GetPrivateKey().Return(privateKey).AnyTimes()
			h.EXPECT().CDSClientV2().Return(clientV2).AnyTimes()
			clientV2.EXPECT().V2HatcheryTakeJob(gomock.Any(), "reg1", jobID).Return(&sdk.V2WorkflowRunJob{ID: jobID, Region: "reg1"}, nil)
			clientV2.EXPECT().V2QueuePushJobInfo(gomock.Any(), "reg1", jobID, gomock.Any()).Return(nil).AnyTimes()
			h.EXPECT().SpawnWorker(gomock.Any(), gomock.Any()).Return(tc.spawnErr)
			if tc.unavailable {
				clientV2.EXPECT().V2HatcheryReleaseJob(gomock.Any(), "reg1", jobID, gomock.Cond(releasedUnavailable)).Return(nil)
			} else {
				clientV2.EXPECT().V2HatcheryReleaseJob(gomock.Any(), "reg1", jobID).Return(nil)
			}

			model := sdk.WorkerStarterWorkerModel{ModelV2: &sdk.V2WorkerModel{Name: "my-model"}}
			var cancelled bool
			require.False(t, hatchery.SpawnWorkerForJob(context.TODO(), h, jobID, "reg1", model, func() { cancelled = true }))
			require.Equal(t, tc.unavailable, cancelled, "the attempt of the hatchery only counts for the failures of the job")
		})
	}
}
