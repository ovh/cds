package vsphere

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vmware/govmomi/vim25/mo"
	"github.com/vmware/govmomi/vim25/types"

	"github.com/ovh/cds/sdk"
)

func TestVMAllocation(t *testing.T) {
	vm := mo.VirtualMachine{
		Summary: types.VirtualMachineSummary{Config: types.VirtualMachineConfigSummary{NumCpu: 2, MemorySizeMB: 4096}},
		Config: &types.VirtualMachineConfigInfo{Hardware: types.VirtualHardware{Device: []types.BaseVirtualDevice{
			&types.VirtualDisk{CapacityInKB: 20 * 1024 * 1024},
		}}},
	}

	require.Equal(t, sdk.V2JobResourceAllocation{VCPU: 2, Memory: 4096 << 20, Disk: 20 << 30}, vmAllocation("", nil, vm))

	flavor := &VSphereFlavorConfig{Name: "large", CPUs: 8, MemoryMB: 16384}
	require.Equal(t, sdk.V2JobResourceAllocation{FlavorRequested: "LARGE", Flavor: "large", VCPU: 8, Memory: 16384 << 20, Disk: 20 << 30}, vmAllocation("LARGE", flavor, vm))

	flavor.DiskSizeGB = 50
	require.Equal(t, int64(50<<30), vmAllocation("large", flavor, vm).Disk)
}
