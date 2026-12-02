package swarm

import (
	"context"
	"math"

	"github.com/docker/docker/api/types/container"
	"github.com/rockbears/log"

	"github.com/ovh/cds/sdk/hatchery"
)

// containerMemoryMB is the memory limit given to a container, 1GB when none or a too low one is asked.
func containerMemoryMB(memory int64) int64 {
	if memory <= 4 {
		return 1024
	}
	return memory
}

// Counts containers like CanAllocateResources does, service and exited ones included.
func (h *HatcherySwarm) ResourceCapacity(ctx context.Context) (hatchery.ResourceCapacity, error) {
	var c hatchery.ResourceCapacity
	var running int
	for _, dockerClient := range h.dockerClients {
		if dockerClient.drained.Load() {
			continue
		}
		cs, err := h.getContainers(ctx, dockerClient, container.ListOptions{All: true})
		if err != nil {
			log.Warn(ctx, "hatchery> swarm> ResourceCapacity> %v", err)
			continue
		}
		c.Workers += int64(len(cs))
		c.MaxWorkers += int64(dockerClient.MaxContainers)
		for _, w := range cs.FilterWorkers() {
			if w.State == "running" {
				running++
			}
		}
	}
	if h.Config.DefaultCPU > 0 {
		c.VCPU = int64(math.Ceil(h.Config.DefaultCPU * float64(running)))
	}
	return c, nil
}
