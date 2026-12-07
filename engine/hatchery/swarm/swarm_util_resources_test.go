package swarm

import (
	"context"
	"net/http"
	"testing"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/network"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
	"gopkg.in/h2non/gock.v1"

	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/cdsclient/mock_cdsclient"
	"github.com/ovh/cds/sdk/hatchery"
)

func TestContainerEndReason(t *testing.T) {
	runJobID := sdk.UUID()
	oom := &types.ContainerState{OOMKilled: true, ExitCode: 137}

	id, reason := containerEndReason(map[string]string{LabelJobID: runJobID, LabelWorkerName: "w1"}, oom)
	require.Equal(t, runJobID, id)
	require.Equal(t, sdk.V2JobResourceEndReasonOOMKilled, reason)

	id, reason = containerEndReason(map[string]string{LabelJobID: runJobID, LabelServiceName: "pg-w1"}, oom)
	require.Equal(t, runJobID, id)
	require.Equal(t, sdk.V2JobResourceEndReasonServiceOOMKilled, reason)

	_, reason = containerEndReason(map[string]string{LabelJobID: runJobID}, &types.ContainerState{ExitCode: 1})
	require.Empty(t, reason)
	_, reason = containerEndReason(map[string]string{LabelJobID: runJobID}, nil)
	require.Empty(t, reason)
	// v1 jobs have no report
	_, reason = containerEndReason(map[string]string{LabelJobID: "42"}, oom)
	require.Empty(t, reason)
}

func TestContainerAllocation(t *testing.T) {
	require.Equal(t, sdk.V2JobResourceAllocation{Memory: 4096 << 20, Host: "engine-1"}, containerAllocation(4096, 0, "engine-1"))
	require.Equal(t, int64(1024<<20), containerAllocation(0, 0, "engine-1").Memory)
	require.Equal(t, 1.5, containerAllocation(4096, 1.5, "engine-1").VCPU)
}

func TestHatcherySwarm_ResourceCapacity(t *testing.T) {
	defer gock.Off()
	h := InitTestHatcherySwarm(t)
	h.Config.Name = "swarmy"
	h.dockerClients["default"].MaxContainers = 10
	addUnreachableDockerEngine(t, h, "drained")
	h.dockerClients["drained"].MaxContainers = 5
	h.dockerClients["drained"].drained.Store(true)

	// Same count as CanAllocateResources: stopped and service containers too, not another hatchery's, nor a drained engine.
	gock.New("https://lolcat.local").Get("/v6.66/containers/json").Reply(http.StatusOK).JSON([]types.Container{
		{ID: "w1", Labels: map[string]string{LabelHatchery: "swarmy", LabelWorkerName: "swarmy-w1"}, State: "running"},
		{ID: "w2", Labels: map[string]string{LabelHatchery: "swarmy", LabelWorkerName: "swarmy-w2"}, State: "exited"},
		{ID: "s1", Labels: map[string]string{LabelHatchery: "swarmy", LabelServiceName: "pg-swarmy-w1"}, State: "running"},
		{ID: "o1", Labels: map[string]string{LabelHatchery: "other"}, State: "running"},
	})

	c, err := h.ResourceCapacity(context.TODO())
	require.NoError(t, err)
	require.Equal(t, hatchery.ResourceCapacity{
		Containers: 3, MaxContainers: 10, GroupedBy: sdk.HatcheryCapacityByEngine,
		Groups: []sdk.HatcheryCapacityGroup{{Name: "default", Max: 10, Counts: map[string]int64{
			sdk.HatcheryCapacityWorker: 1, sdk.HatcheryCapacityService: 1, sdk.HatcheryCapacityStopped: 1,
		}}},
	}, c)

	// With a CPU limit, the running workers hold their vCPU.
	h.Config.DefaultCPU = 1.5
	gock.New("https://lolcat.local").Get("/v6.66/containers/json").Reply(http.StatusOK).JSON([]types.Container{
		{ID: "w1", Labels: map[string]string{LabelHatchery: "swarmy", LabelWorkerName: "swarmy-w1"}, State: "running"},
		{ID: "w2", Labels: map[string]string{LabelHatchery: "swarmy", LabelWorkerName: "swarmy-w2"}, State: "exited"},
	})
	c, err = h.ResourceCapacity(context.TODO())
	require.NoError(t, err)
	require.Equal(t, int64(2), c.VCPU)
}

func TestHatcherySwarm_KillAndRemoveOOMKilled(t *testing.T) {
	defer gock.Off()
	h := InitTestHatcherySwarm(t)
	h.Config.Name = "swarmy"
	client := mock_cdsclient.NewMockHatcheryServiceClient(gomock.NewController(t))
	h.Clientv2 = client
	h.Common.Common.Region = "region-a"

	runJobID := sdk.UUID()
	worker := types.ContainerJSON{
		ContainerJSONBase: &types.ContainerJSONBase{
			ID:    "worker-1",
			Name:  "/swarmy-w1",
			State: &types.ContainerState{OOMKilled: true, ExitCode: 137},
		},
		Config: &container.Config{Labels: map[string]string{
			LabelHatchery:   "swarmy",
			LabelWorkerName: "swarmy-w1",
			LabelJobID:      runJobID,
		}},
		NetworkSettings: &types.NetworkSettings{Networks: map[string]*network.EndpointSettings{
			"swarmy-w1-net": {NetworkID: "net-1"},
		}},
	}
	serviceLabels := map[string]string{
		LabelHatchery:                   "swarmy",
		LabelServiceName:                "pg-swarmy-w1",
		LabelJobID:                      runJobID,
		hatchery.LabelServiceVersion:    hatchery.ValueLabelServiceVersion2,
		hatchery.LabelServiceJobID:      runJobID,
		hatchery.LabelServiceRunJobID:   runJobID,
		hatchery.LabelServiceRunID:      sdk.UUID(),
		hatchery.LabelServiceWorker:     "swarmy-w1",
		hatchery.LabelServiceReqName:    "pg",
		hatchery.LabelServiceJobName:    "build",
		hatchery.LabelServiceProjectKey: "PROJ",
	}
	service := types.ContainerJSON{
		ContainerJSONBase: &types.ContainerJSONBase{
			Name:  "/pg-swarmy-w1",
			State: &types.ContainerState{OOMKilled: true, ExitCode: 137},
		},
		Config: &container.Config{Labels: serviceLabels},
	}
	containers := Containers{{ID: "service-1", Names: []string{"/pg-swarmy-w1"}, Labels: serviceLabels}}

	gock.New("https://lolcat.local").Get("/v6.66/containers/worker-1/json").Reply(http.StatusOK).JSON(worker)
	gock.New("https://lolcat.local").Get("/v6.66/containers/worker-1/logs").Reply(http.StatusOK).BodyString("")
	gock.New("https://lolcat.local").Post("/v6.66/containers/worker-1/kill").Reply(http.StatusOK).JSON(nil)
	gock.New("https://lolcat.local").Delete("/v6.66/containers/worker-1").Reply(http.StatusOK).JSON(nil)
	gock.New("https://lolcat.local").Get("/v6.66/networks/net-1").Reply(http.StatusOK).JSON(types.NetworkResource{
		ID:         "net-1",
		Driver:     bridge,
		Containers: map[string]types.EndpointResource{"service-1": {}},
		Labels:     map[string]string{"worker_net": "swarmy-w1-net"},
	})
	gock.New("https://lolcat.local").Get("/v6.66/containers/service-1/json").Reply(http.StatusOK).JSON(service)
	gock.New("https://lolcat.local").Post("/v6.66/containers/service-1/kill").Reply(http.StatusOK).JSON(nil)
	gock.New("https://lolcat.local").Delete("/v6.66/containers/service-1").Reply(http.StatusOK).JSON(nil)
	gock.New("https://lolcat.local").Delete("/v6.66/networks/net-1").Reply(http.StatusOK).JSON(nil)

	client.EXPECT().V2HatcheryJobResources(gomock.Any(), "region-a", runJobID, sdk.V2JobResourceHatcheryReport{EndReason: sdk.V2JobResourceEndReasonOOMKilled}).Return(nil)
	client.EXPECT().V2HatcheryJobResources(gomock.Any(), "region-a", runJobID, sdk.V2JobResourceHatcheryReport{EndReason: sdk.V2JobResourceEndReasonServiceOOMKilled}).Return(nil)

	require.NoError(t, h.killAndRemove(context.TODO(), h.dockerClients["default"], "worker-1", containers))
	require.True(t, gock.IsDone())
}

func TestHatcherySwarm_CreateContainerCPULimit(t *testing.T) {
	m := sdk.Model{Name: "my-model", Group: &sdk.Group{ID: 1, Name: "mygroup"}, ModelDocker: sdk.ModelDocker{Image: "model:9"}}
	for _, tc := range []struct {
		name string
		cpu  float64
		body string
	}{
		{"no limit by default", 0, `"NanoCpus":0`},
		{"the limit configured", 1.5, `"NanoCpus":1500000000`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer gock.Off()
			h := InitTestHatcherySwarm(t)
			gock.New("https://lolcat.local").Post("/v6.66/images/create").MatchParam("fromImage", "model").MatchParam("tag", "9").Reply(http.StatusOK).JSON(nil)
			gock.New("https://lolcat.local").Post("/v6.66/containers/create").BodyString(tc.body).Reply(http.StatusOK).JSON(container.CreateResponse{ID: "w1"})
			gock.New("https://lolcat.local").Post("/v6.66/containers/w1/start").Reply(http.StatusOK).JSON(nil)

			err := h.createAndStartContainer(context.TODO(), h.dockerClients["default"], containerArgs{name: "swarmy-w1", image: "model:9", memory: 1024, cpu: tc.cpu},
				hatchery.SpawnArguments{Model: sdk.WorkerStarterWorkerModel{ModelV1: &m}})
			require.NoError(t, err)
			require.True(t, gock.IsDone())
		})
	}
}
