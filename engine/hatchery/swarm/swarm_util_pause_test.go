package swarm

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	types "github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	docker "github.com/moby/moby/client"
	"github.com/stretchr/testify/require"
	context "golang.org/x/net/context"
	"gopkg.in/h2non/gock.v1"

	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/hatchery"
)

func TestEngineUnresponsive(t *testing.T) {
	require.True(t, engineUnresponsive(sdk.WrapError(docker.ErrorConnectionFailed("https://docker-engine.example.com"), "unable to create container")))
	require.True(t, engineUnresponsive(sdk.WithStack(&url.Error{Op: "Get", URL: "https://docker-engine.example.com/containers/json", Err: context.DeadlineExceeded})))
	require.False(t, engineUnresponsive(sdk.WithStack(&url.Error{Op: "Get", URL: "https://docker-engine.example.com/containers/json", Err: context.Canceled})), "a cancelled call is not the engine's fault")
	require.False(t, engineUnresponsive(sdk.WithStack(errors.New("Error response from daemon: Conflict"))))
}

func TestEngineUnresponsiveResponseHeaderTimeout(t *testing.T) {
	release := make(chan struct{})
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
	defer engine.Close()
	defer close(release)

	httpClient := &http.Client{Transport: &http.Transport{ResponseHeaderTimeout: 50 * time.Millisecond}}
	c, err := docker.NewClientWithOpts(docker.WithHTTPClient(httpClient), docker.WithHost(engine.URL), docker.WithVersion("1.41"))
	require.NoError(t, err)

	_, err = c.ContainerList(context.Background(), container.ListOptions{All: true})
	require.ErrorContains(t, err, "net/http: timeout awaiting response headers")
	require.True(t, engineUnresponsive(sdk.WrapError(err, "unable to list containers")))
}

func TestDockerClientPause(t *testing.T) {
	ctx := context.TODO()
	c := &dockerClient{name: "engine-1"}
	timeout := sdk.WithStack(context.DeadlineExceeded)
	endPause := func() {
		c.pause.mu.Lock()
		c.pause.until = time.Now()
		c.pause.mu.Unlock()
	}

	c.checkAnswer(ctx, sdk.WithStack(context.Canceled))
	require.True(t, c.available())

	c.checkAnswer(ctx, timeout)
	require.False(t, c.available())
	require.Equal(t, enginePauseMin, c.pause.duration)

	c.checkAnswer(ctx, timeout)
	require.Equal(t, enginePauseMin, c.pause.duration, "a paused engine is not paused again")

	endPause()
	require.True(t, c.available())
	c.checkAnswer(ctx, timeout)
	require.Equal(t, 2*enginePauseMin, c.pause.duration)

	for range 5 {
		endPause()
		c.checkAnswer(ctx, timeout)
	}
	require.Equal(t, enginePauseMax, c.pause.duration)

	endPause()
	c.answered()
	c.checkAnswer(ctx, timeout)
	require.Equal(t, enginePauseMin, c.pause.duration, "a started container resets the pause duration")
}

func TestHatcherySwarm_SpawnOnUnresponsiveEngine(t *testing.T) {
	defer gock.Off()
	h := InitTestHatcherySwarm(t)
	h.Config.Name = "swarmy"
	h.dockerClients["default"].MaxContainers = 2

	m := sdk.Model{ID: 1, Name: "my-model", Group: &sdk.Group{ID: 1, Name: "mygroup"}, ModelDocker: sdk.ModelDocker{Image: "model:9"}}
	containers := []types.Container{{Names: []string{"swarmy-worker0"}, Labels: map[string]string{LabelHatchery: "swarmy"}}}
	gock.New("https://lolcat.local").Get("/v6.66/containers/json").Reply(http.StatusOK).JSON(containers)
	gock.New("https://lolcat.local").Post("/v6.66/images/create").MatchParam("fromImage", "model").MatchParam("tag", "9").Reply(http.StatusOK).JSON(nil)
	// no mock for the container creation: the engine does not answer

	err := h.SpawnWorker(context.TODO(), hatchery.SpawnArguments{
		JobID:      "1",
		Model:      sdk.WorkerStarterWorkerModel{ModelV1: &m},
		WorkerName: "swarmy-worker1",
	})
	require.Error(t, err)
	require.Equal(t, msgEngineNoAnswer, sdk.ExtractHTTPError(err).Error())
	require.True(t, sdk.ErrorIs(err, sdk.ErrServiceUnavailable), "the job is released without counting as a failed attempt")
	require.True(t, h.dockerClients["default"].paused())

	gock.CleanUnmatchedRequest()
	can, err := h.CanAllocateResources(context.TODO(), sdk.WorkerStarterWorkerModel{ModelV1: &m}, "2", nil)
	require.NoError(t, err)
	require.False(t, can, "no job is taken for a paused engine")
	require.False(t, gock.HasUnmatchedRequest(), "no request is sent to a paused engine")
}

func TestHatcherySwarm_SpawnWithUnansweredContainerList(t *testing.T) {
	defer gock.Off()
	h := InitTestHatcherySwarm(t)
	h.Config.Name = "swarmy"
	h.dockerClients["default"].MaxContainers = 2
	// no mock for the container list: the engine does not answer

	m := sdk.Model{ID: 1, Name: "my-model", Group: &sdk.Group{ID: 1, Name: "mygroup"}, ModelDocker: sdk.ModelDocker{Image: "model:9"}}
	err := h.SpawnWorker(context.TODO(), hatchery.SpawnArguments{
		JobID:      "1",
		Model:      sdk.WorkerStarterWorkerModel{ModelV1: &m},
		WorkerName: "swarmy-worker1",
	})
	require.Error(t, err)
	require.Equal(t, msgEngineNoAnswer, sdk.ExtractHTTPError(err).Error())
	require.True(t, sdk.ErrorIs(err, sdk.ErrServiceUnavailable))
	require.True(t, h.dockerClients["default"].paused())
}

func TestHatcherySwarm_getContainersPausesUnreachableEngine(t *testing.T) {
	defer gock.Off()
	h := InitTestHatcherySwarm(t)
	addUnreachableDockerEngine(t, h, "unreachable")

	_, err := h.getContainers(context.TODO(), h.dockerClients["unreachable"], container.ListOptions{All: true})
	require.Error(t, err)
	require.True(t, h.dockerClients["unreachable"].paused())
}
