package swarm

import (
	"context"
	"net/http"
	"testing"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/stretchr/testify/require"
	"gopkg.in/h2non/gock.v1"

	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/hatchery"
)

func TestHatcherySwarm_ResourceCapacity(t *testing.T) {
	defer gock.Off()
	h := InitTestHatcherySwarm(t)
	h.Config.Name = "swarmy"
	h.dockerClients["default"].MaxContainers = 10
	addUnreachableDockerEngine(t, h, "drained")
	h.dockerClients["drained"].MaxContainers = 5
	h.dockerClients["drained"].drained.Store(true)

	// Same count as CanAllocateResources: exited and service containers too, not another hatchery's.
	gock.New("https://lolcat.local").Get("/v6.66/containers/json").Reply(http.StatusOK).JSON([]types.Container{
		{ID: "w1", Labels: map[string]string{LabelHatchery: "swarmy", LabelWorkerName: "swarmy-w1"}, State: "running"},
		{ID: "w2", Labels: map[string]string{LabelHatchery: "swarmy", LabelWorkerName: "swarmy-w2"}, State: "exited"},
		{ID: "s1", Labels: map[string]string{LabelHatchery: "swarmy", LabelServiceName: "pg-swarmy-w1"}, State: "running"},
		{ID: "o1", Labels: map[string]string{LabelHatchery: "other"}, State: "running"},
	})

	c, err := h.ResourceCapacity(context.TODO())
	require.NoError(t, err)
	require.Equal(t, hatchery.ResourceCapacity{Workers: 3, MaxWorkers: 10}, c)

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
