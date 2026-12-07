package openstack

import (
	"context"
	"testing"

	"github.com/gophercloud/gophercloud/openstack/compute/v2/flavors"
	"github.com/gophercloud/gophercloud/openstack/compute/v2/servers"
	"github.com/rockbears/log"
	"github.com/stretchr/testify/require"

	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/hatchery"
)

func TestFlavorAllocation(t *testing.T) {
	a := flavorAllocation("large", flavors.Flavor{Name: "medium", VCPUs: 4, RAM: 15000, Disk: 100})
	require.Equal(t, sdk.V2JobResourceAllocation{
		FlavorRequested: "large",
		Flavor:          "medium",
		VCPU:            4,
		Memory:          15000 << 20,
		Disk:            100 << 30,
	}, a)
}

func TestHatcheryOpenstack_ResourceCapacity(t *testing.T) {
	log.Factory = log.NewTestingWrapper(t)

	h := &HatcheryOpenstack{}
	h.cache = NewCache(1, 1)
	h.Config.MaxCPUs = 20
	h.flavors = []flavors.Flavor{
		{Name: "small", VCPUs: 2, RAM: 7000},
		{Name: "medium", VCPUs: 4, RAM: 15000},
	}
	h.cache.SetServers([]servers.Server{
		{Metadata: map[string]string{"flavor": "small"}, Status: "ACTIVE"},
		{Metadata: map[string]string{"flavor": "small"}, Status: "ERROR"},
		{Metadata: map[string]string{"flavor": "medium"}, Status: "BUILD"},
		{Metadata: map[string]string{"flavor": "unknown"}, Status: "ACTIVE"},
	})

	c, err := h.ResourceCapacity(context.TODO())
	require.NoError(t, err)
	require.Equal(t, hatchery.ResourceCapacity{
		VCPU: 8, MaxVCPU: 20, Memory: 29000 << 20, GroupedBy: sdk.HatcheryCapacityByFlavor,
		Groups: []sdk.HatcheryCapacityGroup{
			{Name: "medium", VCPU: 4, Memory: 15000 << 20, Counts: map[string]int64{sdk.HatcheryCapacityWorker: 1}},
			{Name: "small", VCPU: 4, Memory: 14000 << 20, Counts: map[string]int64{sdk.HatcheryCapacityWorker: 1, sdk.HatcheryCapacityError: 1}},
			{Name: "unknown", Counts: map[string]int64{sdk.HatcheryCapacityWorker: 1}},
		},
	}, c)
}
