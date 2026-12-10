package tart

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"sort"
	"text/template"
	"time"

	"github.com/rockbears/log"

	"github.com/ovh/cds/engine/worker/pkg/workerruntime"
	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/hatchery"
	"github.com/ovh/cds/sdk/telemetry"
)

// workerScriptTemplate runs in the guest through the Tart guest agent. It
// reads the worker configuration on its standard input, so that the worker
// token is not in the arguments of a process, then downloads the worker from
// the API and runs it. The worker base directory is the temporary directory
// of the guest user unless the hatchery configures one.
var workerScriptTemplate = template.Must(template.New("worker").Parse(`set -e
read -r CDS_CONFIG
export CDS_CONFIG
cd "${TMPDIR:-/tmp}"
curl -fsSL{{if .Insecure}} -k{{end}} --retry 10 --retry-delay 3 --retry-all-errors -o worker "{{.API}}/download/worker/{{.OSArch}}"
chmod +x worker
exec ./worker
`))

func workerScript(workerConfig workerruntime.WorkerConfig, osArch string) (string, error) {
	var buf bytes.Buffer
	err := workerScriptTemplate.Execute(&buf, struct {
		API      string
		Insecure bool
		OSArch   string
	}{
		API:      workerConfig.APIEndpoint,
		Insecure: workerConfig.APIEndpointInsecure,
		OSArch:   osArch,
	})
	return buf.String(), sdk.WithStack(err)
}

// SpawnWorker asks a Mac with room to run the worker in a new VM. tart-api
// answers at once: it clones and boots the VM, runs the worker, and deletes
// the VM when the worker exits.
//
// When no Mac has room or answers, the error is ErrServiceUnavailable: the job
// goes back to the queue without counting as a failed attempt. When the image
// is on none of the Macs that answered, the job counts a failed attempt, and
// fails after too many.
func (h *HatcheryTart) SpawnWorker(ctx context.Context, spawnArgs hatchery.SpawnArguments) error {
	ctx, end := telemetry.Span(ctx, "HatcheryTart.SpawnWorker",
		telemetry.Tag(telemetry.TagWorkflowNodeJobRun, spawnArgs.JobID),
		telemetry.Tag(telemetry.TagWorker, spawnArgs.WorkerName))
	defer end()

	if spawnArgs.Model.ModelV2 == nil || spawnArgs.RegisterOnly {
		return sdk.WithStack(fmt.Errorf("hatchery tart only spawns workers for v2 jobs"))
	}
	if len(spawnArgs.Services) > 0 {
		return sdk.NewErrorFrom(sdk.ErrInvalidData, "job services are not supported by the hatchery tart")
	}

	flavor, requested, fallback := h.Config.workerFlavor(spawnArgs.Model, spawnArgs.Requirements)
	if fallback {
		msg := fmt.Sprintf("Flavor %q is unknown to hatchery %s, worker %q uses the default flavor %q", requested, h.Name(), spawnArgs.WorkerName, flavor.Name)
		log.Warn(ctx, msg)
		h.pushJobInfo(ctx, spawnArgs, sdk.WorkflowRunInfoLevelWarning, msg)
	}

	workerConfig := h.GenerateWorkerConfig(ctx, h, spawnArgs)
	script, err := workerScript(workerConfig, spawnArgs.Model.ModelV2.OSArch)
	if err != nil {
		return err
	}
	req := createVMRequest{
		Name:      spawnArgs.WorkerName,
		Image:     spawnArgs.Model.VMSpec.Image,
		CPU:       flavor.CPU,
		MemoryMiB: flavor.MemoryMiB,
		Command: vmCommand{
			Argv:  []string{"/bin/sh", "-c", script},
			Stdin: base64.StdEncoding.EncodeToString([]byte(workerConfig.EncodeBase64() + "\n")),
		},
	}

	var unknownImage bool
	var lastErr error
	for _, e := range h.endpointsWithRoom(ctx) {
		err := h.createVM(ctx, e, req)
		switch {
		case err == nil:
			log.Info(ctx, "VM %s of image %s with flavor %s created on %s", req.Name, req.Image, flavor.Name, e.url)
			hatchery.SendJobAllocation(ctx, h, spawnArgs, sdk.V2JobResourceAllocation{
				FlavorRequested: requested,
				Flavor:          flavor.Name,
				VCPU:            float64(flavor.CPU),
				Memory:          int64(flavor.MemoryMiB) * 1024 * 1024,
				Host:            e.url,
			})
			return nil
		case isAPIError(err, http.StatusUnprocessableEntity):
			// The image may be on another Mac
			log.Warn(ctx, "image %s is not on %s: %v", req.Image, e.url, err)
			unknownImage = true
		default:
			// 503 when another VM took the last slot since the status
			log.Warn(ctx, "cannot create VM %s on %s: %v", req.Name, e.url, err)
			lastErr = err
		}
	}

	if unknownImage && lastErr == nil {
		return sdk.NewErrorFrom(sdk.ErrInvalidData, "image %q is not on the Macs of hatchery %s: it must be pulled on them, and allowed by tart-api", req.Image, h.Name())
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no Mac has room for one more VM")
	}
	return sdk.NewErrorFrom(sdk.ErrServiceUnavailable, "no Mac of hatchery %s could start the VM: %v", h.Name(), lastErr)
}

// endpointsWithRoom returns the endpoints with a free VM slot, the emptiest
// first
func (h *HatcheryTart) endpointsWithRoom(ctx context.Context) []*endpoint {
	type candidate struct {
		e    *endpoint
		free int
	}
	var candidates []candidate
	for _, e := range h.endpoints {
		s, err := h.status(ctx, e)
		if err != nil {
			log.Warn(ctx, "unable to get the status of %s: %v", e.url, err)
			continue
		}
		if s.free() > 0 {
			candidates = append(candidates, candidate{e: e, free: s.free()})
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].free > candidates[j].free })
	res := make([]*endpoint, 0, len(candidates))
	for _, c := range candidates {
		res = append(res, c.e)
	}
	return res
}

func (h *HatcheryTart) pushJobInfo(ctx context.Context, spawnArgs hatchery.SpawnArguments, level, message string) {
	if !sdk.IsValidUUID(spawnArgs.JobID) {
		return
	}
	info := sdk.V2SendJobRunInfo{Level: level, Time: time.Now(), Message: message}
	if err := h.CDSClientV2().V2QueuePushJobInfo(ctx, spawnArgs.Region, spawnArgs.JobID, info); err != nil {
		log.ErrorWithStackTrace(ctx, err)
	}
}
