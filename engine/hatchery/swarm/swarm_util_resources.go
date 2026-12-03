package swarm

import (
	"context"
	"math"
	"sort"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/rockbears/log"

	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/hatchery"
)

// containerMemoryMB is the memory limit given to a container, 1GB when none or a too low one is asked.
func containerMemoryMB(memory int64) int64 {
	if memory <= 4 {
		return 1024
	}
	return memory
}

// A zero CPU means no CPU limit.
func containerAllocation(memoryMB int64, cpu float64, engine string) sdk.V2JobResourceAllocation {
	return sdk.V2JobResourceAllocation{
		VCPU:   cpu,
		Memory: containerMemoryMB(memoryMB) * 1024 * 1024,
		Host:   engine,
	}
}

func containerEndReason(labels map[string]string, state *types.ContainerState) (string, string) {
	if state == nil || !state.OOMKilled {
		return "", ""
	}
	runJobID := labels[LabelJobID]
	if !sdk.IsValidUUID(runJobID) {
		return "", ""
	}
	if labels[LabelServiceName] != "" {
		return runJobID, sdk.V2JobResourceEndReasonServiceOOMKilled
	}
	return runJobID, sdk.V2JobResourceEndReasonOOMKilled
}

func (h *HatcherySwarm) sendContainerEndReason(ctx context.Context, labels map[string]string, state *types.ContainerState) {
	if runJobID, reason := containerEndReason(labels, state); reason != "" {
		hatchery.SendJobEndReason(ctx, h, runJobID, reason)
	}
}

// sendServiceEndReason must run before the service is removed along with the worker network.
func (h *HatcherySwarm) sendServiceEndReason(ctx context.Context, dockerClient *dockerClient, c types.Container) {
	if c.Labels[LabelServiceName] == "" || !sdk.IsValidUUID(c.Labels[LabelJobID]) {
		return
	}
	ctxInspect, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	ct, err := dockerClient.ContainerInspect(ctxInspect, c.ID)
	if err != nil {
		log.Debug(ctx, "hatchery> swarm> unable to inspect service container %s on %s: %v", sdk.StringFirstN(c.ID, 12), dockerClient.name, err)
		return
	}
	if ct.ContainerJSONBase != nil {
		h.sendContainerEndReason(ctx, c.Labels, ct.State)
	}
}

// Counts containers like CanAllocateResources does, service and stopped ones included, see job-resource-report.md §2.
func (h *HatcherySwarm) ResourceCapacity(ctx context.Context) (hatchery.ResourceCapacity, error) {
	c := hatchery.ResourceCapacity{GroupedBy: sdk.HatcheryCapacityByEngine}
	var running int
	for name, dockerClient := range h.dockerClients {
		if dockerClient.drained.Load() {
			continue
		}
		cs, err := h.getContainers(ctx, dockerClient, container.ListOptions{All: true})
		if err != nil {
			log.Warn(ctx, "hatchery> swarm> ResourceCapacity> %v", err)
			continue
		}
		g := sdk.HatcheryCapacityGroup{Name: name, Max: int64(dockerClient.MaxContainers), Counts: map[string]int64{}}
		for _, ct := range cs {
			kind := containerKind(ct)
			g.Counts[kind]++
			if kind == sdk.HatcheryCapacityWorker && ct.State == "running" {
				running++
			}
		}
		c.Containers += int64(len(cs))
		c.MaxContainers += g.Max
		c.Groups = append(c.Groups, g)
	}
	sort.Slice(c.Groups, func(i, j int) bool { return c.Groups[i].Name < c.Groups[j].Name })
	if h.Config.DefaultCPU > 0 {
		c.VCPU = int64(math.Ceil(h.Config.DefaultCPU * float64(running)))
	}
	return c, nil
}

// A container being created counts as what it is about to run.
func containerKind(c types.Container) string {
	switch {
	case c.State == "exited" || c.State == "dead":
		return sdk.HatcheryCapacityStopped
	case c.Labels[LabelServiceName] != "":
		return sdk.HatcheryCapacityService
	default:
		return sdk.HatcheryCapacityWorker
	}
}
