package swarm

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/network"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/h2non/gock.v1"

	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/hatchery"
)

func TestHatcherySwarm_KillAwolNetwork(t *testing.T) {
	defer gock.Off()
	h := InitTestHatcherySwarm(t)
	h.Config.Name = "swarmy"

	containers := []types.Container{}
	gock.New("https://lolcat.local").Get("/v6.66/containers/json").Reply(http.StatusOK).JSON(containers)
	workers := []sdk.Worker{}
	gock.New("https://cds-api.local").Get("/worker").Reply(200).JSON(workers)

	// AWOL Network
	net := []types.NetworkResource{
		{
			ID:     "net-1",
			Driver: "coucou",
		},
		{
			ID:     "net-2",
			Driver: bridge,
		},
		{
			ID:     "net-3",
			Driver: bridge,
			Labels: map[string]string{
				"worker_net": "net-3",
			},
			Containers: map[string]types.EndpointResource{
				"id-1": {},
			},
		},
		{
			ID:     "net-4",
			Driver: bridge,
			Labels: map[string]string{
				"worker_net": "net-4",
			},
			Containers: map[string]types.EndpointResource{},
			Created:    time.Now(),
		},
		{
			ID:     "net-5",
			Driver: bridge,
			Labels: map[string]string{
				"worker_net": "net-5",
			},
			Containers: map[string]types.EndpointResource{},
			Created:    time.Now().Add(-11 * time.Minute),
		},
	}
	gock.New("https://lolcat.local").Get("/v6.66/networks").Reply(http.StatusOK).JSON(net)
	gock.New("https://lolcat.local").Get("/v6.66/networks/net-1").Reply(http.StatusOK).JSON(net[0])
	gock.New("https://lolcat.local").Get("/v6.66/networks/net-2").Reply(http.StatusOK).JSON(net[1])
	gock.New("https://lolcat.local").Get("/v6.66/networks/net-3").Reply(http.StatusOK).JSON(net[2])
	gock.New("https://lolcat.local").Get("/v6.66/networks/net-4").Reply(http.StatusOK).JSON(net[3])
	gock.New("https://lolcat.local").Get("/v6.66/networks/net-5").Reply(http.StatusOK).JSON(net[4])

	// JUJST DELETE NET-5
	gock.New("https://lolcat.local").Delete("/v6.66/networks/net-5").Reply(http.StatusOK).JSON(nil)

	err := h.killAwolWorker(context.TODO())
	require.NoError(t, err)
	require.True(t, gock.IsDone())
}

func TestHatcherySwarm_KillAwolNetworkWithUnreachableEngine(t *testing.T) {
	defer gock.Off()
	h := InitTestHatcherySwarm(t)
	h.Config.Name = "swarmy"
	addUnreachableDockerEngine(t, h, "unreachable")

	gock.New("https://lolcat.local").Get("/v6.66/containers/json").Reply(http.StatusOK).JSON([]types.Container{})
	gock.New("https://cds-api.local").Get("/worker").Reply(200).JSON([]sdk.Worker{})

	net := types.NetworkResource{
		ID:         "net-1",
		Driver:     bridge,
		Labels:     map[string]string{"worker_net": "net-1"},
		Containers: map[string]types.EndpointResource{},
		Created:    time.Now().Add(-11 * time.Minute),
	}
	gock.New("https://lolcat.local").Get("/v6.66/networks").Reply(http.StatusOK).JSON([]types.NetworkResource{net})
	gock.New("https://lolcat.local").Get("/v6.66/networks/net-1").Reply(http.StatusOK).JSON(net)
	gock.New("https://lolcat.local").Delete("/v6.66/networks/net-1").Reply(http.StatusOK).JSON(nil)

	// The reachable engine is cleaned up whatever the order in which engines are processed
	err := h.killAwolWorker(context.TODO())
	require.NoError(t, err)
	require.True(t, gock.IsDone())
}

func TestHatcherySwarm_ListAwolWorker(t *testing.T) {
	defer gock.Off()
	h := InitTestHatcherySwarm(t)
	h.Config.Name = "swarmy"

	now := time.Now()
	d1h := now.Add(-5 * time.Minute)
	containers := []types.Container{
		{
			ID:    "swarmy-model1-w1",
			Names: []string{"swarmy-model1-w1"},
			Labels: map[string]string{
				LabelHatchery:   "swarmy",
				LabelWorkerName: "swarmy-model1-w1",
			},
			Created: d1h.Unix(),
		},
		{
			ID:    "swarmy-model1-w2",
			Names: []string{"swarmy-model1-w2"},
			Labels: map[string]string{
				LabelHatchery:   "swarmy",
				LabelWorkerName: "swarmy-model1-w2",
			},
			Created: d1h.Unix(),
		},
		{
			ID:    "swarmy-model1-w3",
			Names: []string{"swarmy-model1-w3"},
			Labels: map[string]string{
				LabelHatchery:   "swarmy",
				LabelWorkerName: "swarmy-model1-w3",
			},
			Created: time.Now().Unix(),
		},
		{
			ID:    "swarmy2-model1-w4",
			Names: []string{"swarmy2-model1-w4"},
			Labels: map[string]string{
				LabelHatchery:   "swarmy2",
				LabelWorkerName: "swarmy2-model1-w4",
			},
			Created: d1h.Unix(),
		},
		{
			ID:    "swarmy-model1-w4",
			Names: []string{"swarmy-model1-w4"},
			Labels: map[string]string{
				LabelHatchery:   "swarmy",
				LabelWorkerName: "swarmy-model1-w4",
			},
			Created: d1h.Unix(),
			NetworkSettings: &types.SummaryNetworkSettings{
				Networks: map[string]*network.EndpointSettings{
					"net-1": {NetworkID: "net-1"},
					"net-2": {NetworkID: "net-2"},
				},
			},
		},
	}
	gock.New("https://lolcat.local").Get("/v6.66/containers/json").Reply(http.StatusOK).JSON(containers)

	workers := []sdk.Worker{
		{
			Name:   "swarmy-model1-w1",
			Status: sdk.StatusDisabled,
		},
		{
			Name:   "swarmy-model1-w2",
			Status: sdk.StatusSuccess,
		},
		{
			Name:   "swarmy-model1-w3",
			Status: sdk.StatusDisabled,
		},
	}
	gock.New("https://cds-api.local").Get("/worker").Reply(200).JSON(workers)

	c1 := types.ContainerJSON{
		ContainerJSONBase: &types.ContainerJSONBase{
			Name: "swarmy-model1-w1",
		},
		Config: &container.Config{
			Labels: map[string]string{
				"worker_model_path": "aa",
			},
		},
	}
	gock.New("https://lolcat.local").Get("/v6.66/containers/swarmy-model1-w1/json").Reply(http.StatusOK).JSON(c1)
	gock.New("https://lolcat.local").Post("/v6.66/containers/swarmy-model1-w1/kill").Reply(http.StatusOK).JSON(nil)
	gock.New("https://lolcat.local").Delete("/v6.66/containers/swarmy-model1-w1").Reply(http.StatusOK).JSON(nil)

	c4 := types.ContainerJSON{
		ContainerJSONBase: &types.ContainerJSONBase{
			Name: "swarmy-model1-w4",
		},
		Config: &container.Config{
			Labels: map[string]string{
				"worker_model_path": "aa",
			},
		},
		NetworkSettings: &types.NetworkSettings{
			Networks: map[string]*network.EndpointSettings{
				"net-1": {NetworkID: "net-1"},
				"net-2": {NetworkID: "net-2"},
			},
		},
	}
	gock.New("https://lolcat.local").Get("/v6.66/containers/swarmy-model1-w4/json").Reply(http.StatusOK).JSON(c4)
	gock.New("https://lolcat.local").Post("/v6.66/containers/swarmy-model1-w4/kill").Reply(http.StatusOK).JSON(nil)
	gock.New("https://lolcat.local").Delete("/v6.66/containers/swarmy-model1-w4").Reply(http.StatusOK).JSON(nil)

	// Network
	ns := []types.NetworkResource{
		{
			ID:     "net-1",
			Driver: "toto",
		},
		{
			ID:     "net-2",
			Driver: bridge,
			Containers: map[string]types.EndpointResource{
				"net-1-ctn-1": {},
				"net-1-ctn-2": {},
			},
			Labels: map[string]string{
				"worker_net": "coucou",
			},
		},
	}
	gock.New("https://lolcat.local").Get("/v6.66/networks/net-1").Reply(http.StatusOK).JSON(ns[0])
	gock.New("https://lolcat.local").Get("/v6.66/networks/net-2").Reply(http.StatusOK).JSON(ns[1])

	gock.New("https://lolcat.local").Post("/v6.66/containers/net-1-ctn-1/kill").Reply(http.StatusOK).JSON(nil)
	gock.New("https://lolcat.local").Delete("/v6.66/containers/net-1-ctn-1").Reply(http.StatusOK).JSON(nil)
	gock.New("https://lolcat.local").Post("/v6.66/containers/net-1-ctn-2/kill").Reply(http.StatusOK).JSON(nil)
	gock.New("https://lolcat.local").Delete("/v6.66/containers/net-1-ctn-2").Reply(http.StatusOK).JSON(nil)
	gock.New("https://lolcat.local").Delete("/v6.66/networks/net-2").Reply(http.StatusOK).JSON(nil)

	net := []types.NetworkResource{}
	gock.New("https://lolcat.local").Get("/v6.66/networks").Reply(http.StatusOK).JSON(net)

	// Must keep: swarmy-model1-w2, swarmy-model1-w3, swarmy2-model1-w4
	// Must delete: swarmy-model1-w1, swarmy-model1-w4
	// Must delete only network net-2 and containers
	err := h.killAwolWorker(context.TODO())
	require.NoError(t, err)
	require.True(t, gock.IsDone())
}

func TestHatcherySwarm_WorkersStarted(t *testing.T) {
	defer gock.Off()
	h := InitTestHatcherySwarm(t)
	h.Config.Name = "swarmy"
	containers := []types.Container{
		{
			Names: []string{"postgresql"},
			Labels: map[string]string{
				LabelHatchery:   "swarmy",
				LabelWorkerName: "w1",
			},
		},
		{
			Names: []string{"postgresql"},
			Labels: map[string]string{
				LabelHatchery:   "swarmy2",
				LabelWorkerName: "w3",
			},
		},
		{
			Names: []string{"postgresql"},
			Labels: map[string]string{
				LabelHatchery:   "swarmy",
				LabelWorkerName: "w2",
			},
		},
	}
	gock.New("https://lolcat.local").Get("/v6.66/containers/json").Reply(http.StatusOK).JSON(containers)

	s, err := h.WorkersStarted(context.TODO())
	require.NoError(t, err)
	require.Equal(t, 2, len(s))
	require.Equal(t, "w1", s[0])
	require.Equal(t, "w2", s[1])
	require.True(t, gock.IsDone())
}

func TestHatcherySwarm_WorkersStartedWithUnreachableEngine(t *testing.T) {
	defer gock.Off()
	h := InitTestHatcherySwarm(t)
	h.Config.Name = "swarmy"
	addUnreachableDockerEngine(t, h, "unreachable")

	containers := []types.Container{
		{
			Names:  []string{"w1"},
			Labels: map[string]string{LabelHatchery: "swarmy", LabelWorkerName: "w1"},
		},
	}
	gock.New("https://lolcat.local").Get("/v6.66/containers/json").Reply(http.StatusOK).JSON(containers)

	s, err := h.WorkersStarted(context.TODO())
	require.ErrorIs(t, err, hatchery.ErrIncompleteWorkersStarted)
	require.Equal(t, []string{"w1"}, s)
	require.True(t, gock.IsDone())
}

func TestHatcherySwarm_WorkersStartedWithoutReachableEngine(t *testing.T) {
	defer gock.Off()
	h := InitTestHatcherySwarm(t)
	delete(h.dockerClients, "default")
	addUnreachableDockerEngine(t, h, "unreachable")

	s, err := h.WorkersStarted(context.TODO())
	require.Error(t, err)
	require.NotErrorIs(t, err, hatchery.ErrIncompleteWorkersStarted)
	require.Nil(t, s)
}

func TestHatcherySwarm_Spawn(t *testing.T) {
	defer gock.Off()
	h := InitTestHatcherySwarm(t)
	h.Config.Name = "swarmy"
	h.dockerClients["default"].MaxContainers = 3

	m := sdk.Model{
		ID:   1,
		Name: "my-model",
		Group: &sdk.Group{
			ID:   1,
			Name: "mygroup",
		},
		ModelDocker: sdk.ModelDocker{
			Image: "model:9",
		},
	}

	containers := []types.Container{
		{
			Names: []string{"postgresql"},
			Labels: map[string]string{
				LabelHatchery: "swarmy",
			},
		},
	}
	gock.New("https://lolcat.local").Get("/v6.66/containers/json").Reply(http.StatusOK).JSON(containers)

	// SERVICE
	n := types.NetworkCreateResponse{
		ID: "net-666",
	}
	gock.New("https://lolcat.local").Post("/v6.66/networks/create").Reply(http.StatusOK).JSON(n)
	gock.New("https://lolcat.local").Post("/v6.66/images/create").MatchParam("fromImage", "postgresql").MatchParam("tag", "5.6.6").Reply(http.StatusOK).JSON(nil)
	cService := container.CreateResponse{
		ID: "serviceIdContainer",
	}
	gock.New("https://lolcat.local").Post("/v6.66/containers/create").MatchParam("name", "pg-*").Reply(http.StatusOK).JSON(cService)
	gock.New("https://lolcat.local").Post("/v6.66/containers/serviceIdContainer/start").Reply(http.StatusOK).JSON(nil)

	// WORKER
	gock.New("https://lolcat.local").Post("/v6.66/images/create").MatchParam("fromImage", "model").MatchParam("tag", "9").Reply(http.StatusOK).JSON(nil)
	cWorker := container.CreateResponse{
		ID: "workerIDContainer",
	}
	gock.New("https://lolcat.local").Post("/v6.66/containers/create").MatchParam("name", "swarmy-*").Reply(http.StatusOK).JSON(cWorker)
	gock.New("https://lolcat.local").Post("/v6.66/containers/workerIDContainer/start").Reply(http.StatusOK).JSON(nil)

	err := h.SpawnWorker(context.TODO(), hatchery.SpawnArguments{
		JobID:      "1",
		Model:      sdk.WorkerStarterWorkerModel{ModelV1: &m},
		WorkerName: "swarmy-worker1",
		Requirements: []sdk.Requirement{
			{
				Name:  "Mem",
				Type:  sdk.MemoryRequirement,
				Value: "4096",
			},
			{
				Name:  "pg",
				Type:  sdk.ServiceRequirement,
				Value: "postgresql:5.6.6",
			},
		},
	})
	assert.NoError(t, err)
	require.True(t, gock.IsDone())
	require.Zero(t, h.dockerClients["default"].reserved, "released once the containers exist")
}

func TestHatcherySwarm_SpawnCountsReservedContainers(t *testing.T) {
	defer gock.Off()
	h := InitTestHatcherySwarm(t)
	h.Config.Name = "swarmy"
	h.dockerClients["default"].MaxContainers = 3
	// A spawn in progress on the engine, its container not created yet.
	h.dockerClients["default"].reserved = 1

	m := sdk.Model{ID: 1, Name: "my-model", Group: &sdk.Group{ID: 1, Name: "mygroup"}}
	containers := []types.Container{{Names: []string{"worker1"}, Labels: map[string]string{LabelHatchery: "swarmy"}}}
	gock.New("https://lolcat.local").Get("/v6.66/containers/json").Reply(http.StatusOK).JSON(containers)

	err := h.SpawnWorker(context.TODO(), hatchery.SpawnArguments{
		JobID:        "1",
		Model:        sdk.WorkerStarterWorkerModel{ModelV1: &m},
		WorkerName:   "swarmy-worker1",
		Requirements: []sdk.Requirement{{Name: "pg", Type: sdk.ServiceRequirement, Value: "postgresql:5.6.6"}},
	})
	require.Error(t, err, "1 container and 1 reserved leave no room for a worker and its service")
	require.Equal(t, "no docker engine available", sdk.ExtractHTTPError(err).Error())
	require.True(t, sdk.ErrorIs(err, sdk.ErrServiceUnavailable), "full engines do not count as a failed attempt")
	require.Equal(t, 1, h.dockerClients["default"].reserved)
	require.True(t, gock.IsDone())
}

func TestHatcherySwarm_SpawnMaxContainerReached(t *testing.T) {
	defer gock.Off()
	h := InitTestHatcherySwarm(t)
	h.Config.Name = "swarmy"
	h.dockerClients["default"].MaxContainers = 1

	m := sdk.Model{
		ID:   1,
		Name: "my-model",
		Group: &sdk.Group{
			ID:   1,
			Name: "mygroup",
		},
	}

	containers := []types.Container{
		{
			Names: []string{"postgresql"},
			Labels: map[string]string{
				LabelHatchery: "swarmy",
			},
		},
	}
	gock.New("https://lolcat.local").Get("/v6.66/containers/json").Reply(http.StatusOK).JSON(containers)

	err := h.SpawnWorker(context.TODO(), hatchery.SpawnArguments{
		JobID:      "666",
		Model:      sdk.WorkerStarterWorkerModel{ModelV1: &m},
		WorkerName: "swarmy-workerReached",
	})
	assert.Error(t, err)
	require.Contains(t, err.Error(), "unable to found suitable docker engine")
	require.Equal(t, "no docker engine available", sdk.ExtractHTTPError(err).Error())
	require.True(t, gock.IsDone())
}

func TestHatcherySwarm_CanSpawn(t *testing.T) {
	defer gock.Off()
	h := InitTestHatcherySwarm(t)
	h.dockerClients["default"].MaxContainers = 1

	m := sdk.Model{
		ID:   1,
		Name: "my-model",
		Group: &sdk.Group{
			ID:   1,
			Name: "mygroup",
		},
	}

	can := h.CanSpawn(context.TODO(), sdk.WorkerStarterWorkerModel{ModelV1: &m}, "1", []sdk.Requirement{})
	assert.True(t, can)
}

func TestHatcherySwarm_CanAllocateResources(t *testing.T) {
	defer gock.Off()
	h := InitTestHatcherySwarm(t)
	h.dockerClients["default"].MaxContainers = 1

	m := sdk.Model{
		ID:   1,
		Name: "my-model",
		Group: &sdk.Group{
			ID:   1,
			Name: "mygroup",
		},
	}

	containers := []types.Container{
		{
			Names:  []string{"postgresql"},
			Labels: map[string]string{},
		},
	}
	gock.New("https://lolcat.local").Get("/v6.66/containers/json").Reply(http.StatusOK).JSON(containers)

	can, err := h.CanAllocateResources(context.TODO(), sdk.WorkerStarterWorkerModel{ModelV1: &m}, "1", []sdk.Requirement{})
	assert.True(t, can)
	require.Nil(t, err)
	assert.True(t, gock.IsDone())
}

func TestHatcherySwarm_CanAllocateResourcesMaxContainerReached(t *testing.T) {
	defer gock.Off()
	h := InitTestHatcherySwarm(t)
	h.Config.Name = "swarmy"
	h.dockerClients["default"].MaxContainers = 2
	m := sdk.Model{
		ID:   1,
		Name: "my-model",
		Group: &sdk.Group{
			ID:   1,
			Name: "mygroup",
		},
	}

	containers := []types.Container{
		{
			Names: []string{"worker1"},
			Labels: map[string]string{
				LabelHatchery: "swarmy",
			},
		},
		{
			Names: []string{"worker2"},
			Labels: map[string]string{
				LabelHatchery: "swarmy",
			},
		},
	}

	gock.New("https://lolcat.local").Get("/v6.66/containers/json").Reply(http.StatusOK).JSON(containers)
	can, err := h.CanAllocateResources(context.TODO(), sdk.WorkerStarterWorkerModel{ModelV1: &m}, "1", []sdk.Requirement{})
	assert.False(t, can)
	require.Nil(t, err)
	assert.True(t, gock.IsDone())
}

func TestHatcherySwarm_CanAllocateResourcesCountsReservedContainers(t *testing.T) {
	defer gock.Off()
	h := InitTestHatcherySwarm(t)
	h.Config.Name = "swarmy"
	h.dockerClients["default"].MaxContainers = 2
	h.dockerClients["default"].reserved = 1
	m := sdk.Model{ID: 1, Name: "my-model", Group: &sdk.Group{ID: 1, Name: "mygroup"}}

	containers := []types.Container{{Names: []string{"worker1"}, Labels: map[string]string{LabelHatchery: "swarmy"}}}
	gock.New("https://lolcat.local").Get("/v6.66/containers/json").Reply(http.StatusOK).JSON(containers)
	can, err := h.CanAllocateResources(context.TODO(), sdk.WorkerStarterWorkerModel{ModelV1: &m}, "1", []sdk.Requirement{})
	assert.False(t, can)
	require.Nil(t, err)
	assert.True(t, gock.IsDone())
}

func TestHatcherySwarm_CanAllocateResourcesCountsServices(t *testing.T) {
	defer gock.Off()
	h := InitTestHatcherySwarm(t)
	h.Config.Name = "swarmy"
	h.dockerClients["default"].MaxContainers = 3
	m := sdk.WorkerStarterWorkerModel{ModelV1: &sdk.Model{ID: 1, Name: "my-model", Group: &sdk.Group{ID: 1, Name: "mygroup"}}}
	containers := []types.Container{{Names: []string{"worker1"}, Labels: map[string]string{LabelHatchery: "swarmy"}}}
	pg := sdk.Requirement{Name: "pg", Type: sdk.ServiceRequirement}
	redis := sdk.Requirement{Name: "redis", Type: sdk.ServiceRequirement}

	gock.New("https://lolcat.local").Get("/v6.66/containers/json").Reply(http.StatusOK).JSON(containers)
	can, err := h.CanAllocateResources(context.TODO(), m, "1", []sdk.Requirement{pg})
	require.NoError(t, err)
	require.True(t, can, "room for the worker and its service")

	gock.New("https://lolcat.local").Get("/v6.66/containers/json").Reply(http.StatusOK).JSON(containers)
	can, err = h.CanAllocateResources(context.TODO(), m, "1", []sdk.Requirement{pg, redis})
	require.NoError(t, err)
	require.False(t, can, "the job stays in the queue until its services fit too")
	require.True(t, gock.IsDone())
}

func TestHatcherySwarm_JobLargerThanEveryEngine(t *testing.T) {
	defer gock.Off()
	h := InitTestHatcherySwarm(t)
	h.dockerClients["default"].MaxContainers = 2
	m := sdk.WorkerStarterWorkerModel{ModelV1: &sdk.Model{ID: 1, Name: "my-model", Group: &sdk.Group{ID: 1, Name: "mygroup"}}}
	services := []sdk.Requirement{{Name: "pg", Type: sdk.ServiceRequirement}, {Name: "redis", Type: sdk.ServiceRequirement}}

	can, err := h.CanAllocateResources(context.TODO(), m, "1", services)
	require.NoError(t, err)
	require.True(t, can, "taken for the spawn to tell why it cannot start")

	err = h.SpawnWorker(context.TODO(), hatchery.SpawnArguments{JobID: "1", Model: m, WorkerName: "worker1", Requirements: services})
	require.Error(t, err)
	require.Equal(t, "the job needs 3 containers with its services, more than any docker engine can hold", sdk.ExtractHTTPError(err).Error())
	require.False(t, sdk.ErrorIs(err, sdk.ErrServiceUnavailable), "waiting would not help: it counts as a failed attempt")
}

func TestHatcherySwarm_SpawnOnPausedEngine(t *testing.T) {
	h := InitTestHatcherySwarm(t)
	h.dockerClients["default"].MaxContainers = 2
	h.dockerClients["default"].checkAnswer(context.TODO(), context.DeadlineExceeded)
	m := sdk.WorkerStarterWorkerModel{ModelV1: &sdk.Model{ID: 1, Name: "my-model", Group: &sdk.Group{ID: 1, Name: "mygroup"}}}

	err := h.SpawnWorker(context.TODO(), hatchery.SpawnArguments{JobID: "1", Model: m, WorkerName: "worker1"})
	require.Error(t, err)
	require.Equal(t, "no docker engine available", sdk.ExtractHTTPError(err).Error())
	require.True(t, sdk.ErrorIs(err, sdk.ErrServiceUnavailable), "the engine was paused after the job was taken")
}

func TestHatcherySwarm_CanAllocateResourcesNoDockerClient(t *testing.T) {
	defer gock.Off()
	h := InitTestHatcherySwarm(t)
	h.dockerClients = nil
	m := sdk.Model{
		ID:   1,
		Name: "my-model",
		Group: &sdk.Group{
			ID:   1,
			Name: "mygroup",
		},
	}
	can, err := h.CanAllocateResources(context.TODO(), sdk.WorkerStarterWorkerModel{ModelV1: &m}, "1", []sdk.Requirement{})
	assert.False(t, can)
	require.Nil(t, err)
	assert.True(t, gock.IsDone())
}

func TestHatcherySwarm_CanAllocateResourcesClientError(t *testing.T) {
	defer gock.Off()
	h := InitTestHatcherySwarm(t)
	h.Config.Name = "swarmy"
	h.dockerClients["default"].MaxContainers = 2
	m := sdk.Model{
		ID:   1,
		Name: "my-model",
		Group: &sdk.Group{
			ID:   1,
			Name: "mygroup",
		},
	}

	gock.New("https://lolcat.local").Get("/v6.66/containers/json").Reply(http.StatusInternalServerError)
	can, err := h.CanAllocateResources(context.TODO(), sdk.WorkerStarterWorkerModel{ModelV1: &m}, "1", []sdk.Requirement{})
	assert.False(t, can)
	require.Error(t, err)
	assert.True(t, gock.IsDone())
	require.True(t, h.dockerClients["default"].available(), "an engine that answers with an error is not paused")
}

func TestHatcherySwarm_RefreshDrainedEngines(t *testing.T) {
	defer gock.Off()
	h := InitTestHatcherySwarm(t)
	addUnreachableDockerEngine(t, h, "unreachable")
	h.dockerClients["unreachable"].drained.Store(true)

	gock.New("https://lolcat.local").Get("/v6.66/info").Reply(http.StatusOK).JSON(map[string]interface{}{"Labels": []string{"foo=bar", EngineLabelDrain}})
	h.refreshDrainedEngines(context.TODO())
	require.True(t, h.dockerClients["default"].drained.Load())
	require.True(t, h.dockerClients["unreachable"].drained.Load(), "an engine that does not answer keeps its previous state")

	gock.New("https://lolcat.local").Get("/v6.66/info").Reply(http.StatusOK).JSON(map[string]interface{}{"Labels": []string{"foo=bar"}})
	h.refreshDrainedEngines(context.TODO())
	require.False(t, h.dockerClients["default"].drained.Load())
	require.True(t, gock.IsDone())
}

func TestHatcherySwarm_SpawnOnDrainedEngine(t *testing.T) {
	defer gock.Off()
	h := InitTestHatcherySwarm(t)
	gock.CleanUnmatchedRequest()
	h.Config.Name = "swarmy"
	h.dockerClients["default"].MaxContainers = 2
	h.dockerClients["default"].drained.Store(true)

	m := sdk.Model{ID: 1, Name: "my-model", Group: &sdk.Group{ID: 1, Name: "mygroup"}, ModelDocker: sdk.ModelDocker{Image: "model:9"}}
	err := h.SpawnWorker(context.TODO(), hatchery.SpawnArguments{
		JobID:      "1",
		Model:      sdk.WorkerStarterWorkerModel{ModelV1: &m},
		WorkerName: "swarmy-worker1",
	})
	require.Error(t, err)
	require.False(t, gock.HasUnmatchedRequest(), "no request is sent to a drained engine")
}

func TestHatcherySwarm_CanAllocateResourcesDrainedEngine(t *testing.T) {
	defer gock.Off()
	h := InitTestHatcherySwarm(t)
	gock.CleanUnmatchedRequest()
	h.Config.Name = "swarmy"
	h.dockerClients["default"].MaxContainers = 2
	h.dockerClients["default"].drained.Store(true)

	m := sdk.Model{ID: 1, Name: "my-model", Group: &sdk.Group{ID: 1, Name: "mygroup"}}
	can, err := h.CanAllocateResources(context.TODO(), sdk.WorkerStarterWorkerModel{ModelV1: &m}, "1", []sdk.Requirement{})
	assert.False(t, can)
	require.NoError(t, err)
	require.False(t, gock.HasUnmatchedRequest(), "no request is sent to a drained engine")
}
