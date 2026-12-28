package tart

import (
	"context"
	"fmt"
	"time"

	"github.com/rockbears/log"

	"github.com/ovh/cds/sdk"
)

// tart-api VM states. A VM left on disk by an earlier failure has the Tart
// state, e.g. stopped.
const (
	vmStateCreating = "creating"
	vmStateBooting  = "booting"
	vmStateRunning  = "running"
	vmStateStopping = "stopping"
)

// awolDecision tells whether a VM of the hatchery must be deleted, and why.
// worker is the registered worker of the VM, nil when there is none.
func awolDecision(vm tartVM, worker sdk.PoolWorker, now time.Time, registrationTimeout time.Duration) (bool, string) {
	switch vm.State {
	case vmStateStopping:
		return false, ""
	case vmStateCreating, vmStateBooting, vmStateRunning:
	default:
		return true, fmt.Sprintf("VM left in state %q by an earlier failure", vm.State)
	}
	if worker != nil {
		if worker.GetStatus() == sdk.StatusDisabled {
			return true, "worker disabled"
		}
		return false, ""
	}
	if now.Sub(vm.CreatedAt) > registrationTimeout {
		return true, fmt.Sprintf("no registered worker %v after the creation", registrationTimeout)
	}
	return false, ""
}

// killAwolWorkers deletes the VMs of the hatchery whose worker is disabled,
// never registered, or gone. tart-api deletes a VM itself when its worker
// exits: this covers the workers that never start or never end.
func (h *HatcheryTart) killAwolWorkers(ctx context.Context) error {
	ctxList, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	workers, err := h.WorkerList(ctxList)
	if err != nil {
		return err
	}
	registered := make(map[string]sdk.PoolWorker, len(workers))
	for _, w := range workers {
		registered[w.GetName()] = w
	}

	now := time.Now()
	timeout := time.Duration(h.Config.RegistrationTimeout) * time.Second
	for _, e := range h.endpoints {
		vms, err := h.listVMs(ctx, e)
		if err != nil {
			log.Warn(ctx, "killAwolWorkers> cannot list the VMs of %s: %v", e.url, err)
			continue
		}
		for _, vm := range vms {
			toDelete, reason := awolDecision(vm, registered[vm.Name], now, timeout)
			if !toDelete {
				continue
			}
			log.Warn(ctx, "deleting VM %s on %s: %s", vm.Name, e.url, reason)
			if err := h.deleteVM(ctx, e, vm.Name); err != nil {
				log.Error(ctx, "cannot delete VM %s on %s: %v", vm.Name, e.url, err)
			}
		}
	}
	return nil
}
