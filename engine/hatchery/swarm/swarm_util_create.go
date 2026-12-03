package swarm

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/network"
	"github.com/docker/docker/api/types/strslice"
	"github.com/docker/go-connections/nat"
	docker "github.com/moby/moby/client"
	"github.com/rockbears/log"

	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/hatchery"
	"github.com/ovh/cds/sdk/telemetry"
)

// create the docker bridge
func (h *HatcherySwarm) createNetwork(ctx context.Context, dockerClient *dockerClient, name string) error {
	ctx, end := telemetry.Span(ctx, "swarm.createNetwork", telemetry.Tag("network", name))
	defer end()
	log.Debug(ctx, "hatchery> swarm> createNetwork> Create network %s", name)
	_, err := dockerClient.NetworkCreate(ctx, name, types.NetworkCreate{
		Driver:         "bridge",
		Internal:       false,
		CheckDuplicate: true,
		EnableIPv6:     h.Config.NetworkEnableIPv6,
		IPAM: &network.IPAM{
			Driver: "default",
		},
		Labels: map[string]string{
			"worker_net": name,
		},
	})
	if err != nil {
		dockerClient.checkAnswer(ctx, err)
		return spawnError(sdk.WrapError(err, "unable to create network %s on %s", name, dockerClient.name), "unable to create network %s", name)
	}
	return nil
}

type containerArgs struct {
	name, image, network, networkAlias string
	cmd, env                           []string
	labels                             map[string]string
	memory                             int64
	memorySwap                         int64
	// cpu is in cores, 0 meaning no limit.
	cpu        float64
	entryPoint strslice.StrSlice
}

// shortcut to create+start(=run) a container
func (h *HatcherySwarm) createAndStartContainer(ctx context.Context, dockerClient *dockerClient, cArgs containerArgs, spawnArgs hatchery.SpawnArguments) error {
	if spawnArgs.Model.ModelV1 == nil && spawnArgs.Model.ModelV2 == nil {
		return sdk.WithStack(sdk.ErrNotFound)
	}

	ctx, end := telemetry.Span(ctx, "swarm.createAndStartContainer", telemetry.Tag(telemetry.TagWorker, cArgs.name))
	defer end()

	cArgs.memory = containerMemoryMB(cArgs.memory)
	log.Info(ctx, "create container %s on %s from %s (memory=%dMB, cpu=%v)", cArgs.name, dockerClient.name, cArgs.image, cArgs.memory, cArgs.cpu)

	var exposedPorts nat.PortSet

	name := cArgs.name
	config := &container.Config{
		Image:        cArgs.image,
		Env:          cArgs.env,
		Cmd:          cArgs.cmd,
		Labels:       cArgs.labels,
		ExposedPorts: exposedPorts,
	}

	if cArgs.entryPoint != nil {
		config.Entrypoint = cArgs.entryPoint
	}

	hostConfig := &container.HostConfig{}
	hostConfig.Resources = container.Resources{
		Memory:     cArgs.memory * 1024 * 1024, //from MB to B
		MemorySwap: cArgs.memorySwap,
	}
	if cArgs.cpu > 0 {
		hostConfig.Resources.NanoCPUs = int64(cArgs.cpu * 1e9)
	}
	if len(h.Config.ExtraHosts) > 0 {
		hostConfig.ExtraHosts = h.Config.ExtraHosts
	}

	networkingConfig := &network.NetworkingConfig{
		EndpointsConfig: map[string]*network.EndpointSettings{},
	}

	if cArgs.network != "" && len(cArgs.networkAlias) > 0 {
		networkingConfig.EndpointsConfig[cArgs.network] = &network.EndpointSettings{
			Aliases: []string{cArgs.networkAlias, cArgs.name},
		}
	}

	if sdk.IsValidUUID(spawnArgs.JobID) {
		if err := h.CDSClientV2().V2QueuePushJobInfo(ctx, spawnArgs.Region, spawnArgs.JobID, sdk.V2SendJobRunInfo{
			Time:    time.Now(),
			Level:   sdk.WorkflowRunInfoLevelInfo,
			Message: fmt.Sprintf("starting docker pull %s...", cArgs.image),
		}); err != nil {
			log.Warn(ctx, "unable to send job info for job %s: %v", spawnArgs.JobID, err)
		}
	} else {
		hatchery.SendSpawnInfo(ctx, h, spawnArgs.JobID, sdk.SpawnMsgNew(*sdk.MsgSpawnInfoHatcheryStartDockerPull, h.Name(), cArgs.image))
	}

	_, next := telemetry.Span(ctx, "swarm.dockerClient.pullImage", telemetry.Tag("image", cArgs.image))
	if err := h.pullImage(dockerClient,
		cArgs.image,
		timeoutPullImage,
		spawnArgs.Model); err != nil {
		next()

		if sdk.IsValidUUID(spawnArgs.JobID) {
			if err := h.CDSClientV2().V2QueuePushJobInfo(ctx, spawnArgs.Region, spawnArgs.JobID, sdk.V2SendJobRunInfo{
				Time:    time.Now(),
				Level:   sdk.WorkflowRunInfoLevelError,
				Message: fmt.Sprintf("docker pull %s done with error: %s", cArgs.image, dockerClient.userError(err)),
			}); err != nil {
				log.Warn(ctx, "unable to send job info for job %s: %v", spawnArgs.JobID, err)
			}
		} else {
			spawnMsg := sdk.SpawnMsgNew(*sdk.MsgSpawnInfoHatcheryEndDockerPullErr, h.Name(), cArgs.image, dockerClient.userError(err))
			hatchery.SendSpawnInfo(ctx, h, spawnArgs.JobID, spawnMsg)
		}
		dockerClient.checkAnswer(ctx, err)
		return spawnError(sdk.WrapError(err, "unable to pull image %s on %s", cArgs.image, dockerClient.name), "unable to pull image %s", cArgs.image)
	}
	next()

	if sdk.IsValidUUID(spawnArgs.JobID) {
		if err := h.CDSClientV2().V2QueuePushJobInfo(ctx, spawnArgs.Region, spawnArgs.JobID, sdk.V2SendJobRunInfo{
			Time:    time.Now(),
			Level:   sdk.WorkflowRunInfoLevelInfo,
			Message: fmt.Sprintf("docker pull %s done", cArgs.image),
		}); err != nil {
			log.Warn(ctx, "unable to send job info for job %s: %v", spawnArgs.JobID, err)
		}
	} else {
		hatchery.SendSpawnInfo(ctx, h, spawnArgs.JobID, sdk.SpawnMsgNew(*sdk.MsgSpawnInfoHatcheryEndDockerPull, h.Name(), cArgs.image))
	}

	_, next = telemetry.Span(ctx, "swarm.dockerClient.ContainerCreate", telemetry.Tag(telemetry.TagWorker, cArgs.name), telemetry.Tag("network", fmt.Sprintf("%v", networkingConfig)))
	c, err := dockerClient.ContainerCreate(ctx, config, hostConfig, networkingConfig, nil, name)
	if err != nil {
		next()
		dockerClient.checkAnswer(ctx, err)
		return spawnError(sdk.WrapError(err, "unable to create container %s on %s", name, dockerClient.name), "unable to create container %s", name)
	}
	next()

	_, next = telemetry.Span(ctx, "swarm.dockerClient.ContainerStart", telemetry.Tag(telemetry.TagWorker, cArgs.name), telemetry.Tag("network", fmt.Sprintf("%v", networkingConfig)))
	if err := dockerClient.ContainerStart(ctx, c.ID, container.StartOptions{}); err != nil {
		next()
		dockerClient.checkAnswer(ctx, err)
		return spawnError(sdk.WrapError(err, "unable to start container %s on %s: %s", name, dockerClient.name, sdk.StringFirstN(c.ID, 12)), "unable to start container %s", name)
	}
	next()
	dockerClient.answered()
	return nil
}

const msgEngineNoAnswer = "the docker engine did not answer"

// spawnError keeps err for the hatchery logs and gives the job infos a message without the docker error, which can
// tell about the engine host. An engine that did not answer makes it a sdk.ErrServiceUnavailable, so that the job is
// released without counting as a failed attempt.
func spawnError(err error, format string, args ...interface{}) error {
	if engineUnresponsive(err) {
		return sdk.NewErrorWithStack(err, sdk.Error{ID: sdk.ErrServiceUnavailable.ID, Status: sdk.ErrServiceUnavailable.Status, Message: msgEngineNoAnswer})
	}
	return sdk.NewErrorWithStack(err, sdk.Error{ID: sdk.ErrUnknownError.ID, Status: sdk.ErrUnknownError.Status, Message: fmt.Sprintf(format, args...)})
}

// userError returns the message shown in job infos for an error from the docker engine. An engine that does not answer
// gets a generic message, its details (e.g. the engine address) staying in the hatchery logs.
func (c *dockerClient) userError(err error) string {
	cause := sdk.Cause(err)
	var urlErr *url.Error
	if errors.As(cause, &urlErr) || docker.IsErrConnectionFailed(cause) {
		return msgEngineNoAnswer
	}
	msg := cause.Error()
	if u, err := url.Parse(c.DaemonHost()); err == nil && u.Hostname() != "" {
		msg = strings.ReplaceAll(msg, u.Host, c.name)
		msg = strings.ReplaceAll(msg, u.Hostname(), c.name)
	}
	return msg
}
