package api

import (
	"context"
	"net/http"
	"sort"
	"time"

	"github.com/gorilla/mux"
	"github.com/rockbears/log"
	"go.opencensus.io/stats"
	"go.opencensus.io/tag"

	"github.com/ovh/cds/engine/api/database/gorpmapping"
	"github.com/ovh/cds/engine/api/hatchery"
	"github.com/ovh/cds/engine/api/workflow_v2"
	"github.com/ovh/cds/engine/featureflipping"
	"github.com/ovh/cds/engine/service"
	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/telemetry"
)

const (
	// Leaves the hatchery time to report end reasons, see job-resource-report.md §1.1.
	jobResourceFinalizeGrace = 2 * time.Minute
)

func (api *API) jobResourceThresholds() sdk.V2JobResourceThresholds {
	percent := func(v, def int64) float64 {
		if v <= 0 {
			v = def
		}
		return float64(v) / 100
	}
	return sdk.V2JobResourceThresholds{
		OversizedRatio:        percent(api.Config.WorkflowV2.JobResourceOversizedPercent, 50),
		UndersizedMemoryRatio: percent(api.Config.WorkflowV2.JobResourceUndersizedMemoryPercent, 90),
		UndersizedPressure:    percent(api.Config.WorkflowV2.JobResourceUndersizedPressurePercent, 10),
	}
}

func (api *API) withProvisionalVerdict(r sdk.V2JobResourceReport) sdk.V2JobResourceReport {
	if r.Finalized {
		return r
	}
	now := time.Now()
	ended := r.Ended
	if ended == nil {
		ended = &now
	}
	r.ComputeDerived(r.Started, ended, api.jobResourceThresholds())
	return r
}

// jobResourceReportEnabled gates the job report, see job-resource-report.md §4.1.
func (api *API) jobResourceReportEnabled(ctx context.Context, projectKey string) error {
	if isAdmin(ctx) || isMaintainer(ctx) {
		return nil
	}
	if _, enabled := featureflipping.IsEnabled(ctx, gorpmapping.Mapper, api.mustDB(), sdk.FeatureJobResourceReport, map[string]string{"project_key": projectKey}); enabled {
		return nil
	}
	return sdk.NewErrorFrom(sdk.ErrForbidden, "the job resource report is not enabled on this project")
}

func (api *API) canSeeHatcheries(ctx context.Context) bool {
	return isAdmin(ctx) || api.globalHatcheryManage(ctx, nil) == nil
}

func (api *API) postWorkerJobResourcesHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.jobRunUpdate, api.isWorker),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			var usage sdk.V2JobResourceUsage
			if err := service.UnmarshalBody(req, &usage); err != nil {
				return err
			}
			jobRun, err := workflow_v2.LoadRunJobByID(ctx, api.mustDB(), vars["runJobID"])
			if err != nil {
				return err
			}
			if jobRun.Region != vars["regionName"] {
				return sdk.NewErrorFrom(sdk.ErrInvalidData, "unknown job %s on region %s", jobRun.ID, vars["regionName"])
			}
			return workflow_v2.UpsertJobResourceUsage(ctx, api.mustDB(), *jobRun, usage)
		}
}

func (api *API) postHatcheryJobResourcesHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.jobRunUpdate, api.isHatchery),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			var report sdk.V2JobResourceHatcheryReport
			if err := service.UnmarshalBody(req, &report); err != nil {
				return err
			}
			jobRun, err := workflow_v2.LoadRunJobByID(ctx, api.mustDB(), vars["runJobID"])
			if err != nil {
				return err
			}
			if jobRun.Region != vars["regionName"] {
				return sdk.NewErrorFrom(sdk.ErrInvalidData, "unknown job %s on region %s", jobRun.ID, vars["regionName"])
			}
			consumer := getHatcheryConsumer(ctx)
			if consumer == nil {
				return sdk.WithStack(sdk.ErrForbidden)
			}
			hatch, err := hatchery.LoadHatcheryByID(ctx, api.mustDB(), consumer.AuthConsumerHatchery.HatcheryID)
			if err != nil {
				return err
			}
			if jobRun.HatcheryName != hatch.Name {
				return sdk.WithStack(sdk.ErrForbidden)
			}
			return workflow_v2.UpsertJobResourceHatchery(ctx, api.mustDB(), *jobRun, report)
		}
}

func (api *API) postHatcheryCapacityHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.isHatchery),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			var c sdk.HatcheryCapacity
			if err := service.UnmarshalBody(req, &c); err != nil {
				return err
			}
			consumer := getHatcheryConsumer(ctx)
			if consumer == nil {
				return sdk.WithStack(sdk.ErrForbidden)
			}
			return hatchery.StoreCapacity(api.Cache, consumer.AuthConsumerHatchery.HatcheryID, c)
		}
}

func (api *API) getWorkflowRunJobResourcesHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.projectRead),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			if err := api.jobResourceReportEnabled(ctx, vars["projectKey"]); err != nil {
				return err
			}
			wr, err := workflow_v2.LoadRunByProjectKeyAndID(ctx, api.mustDB(), vars["projectKey"], vars["workflowRunID"])
			if err != nil {
				return err
			}
			runJob, err := workflow_v2.LoadRunJobByRunIDAndID(ctx, api.mustDB(), wr.ID, vars["jobRunID"])
			if err != nil {
				return err
			}
			report, err := workflow_v2.LoadJobResourceReport(ctx, api.mustDB(), runJob.ID)
			if err != nil {
				return err
			}
			if report.Started == nil {
				report.Started = runJob.Started
			}
			if report.Ended == nil && runJob.Status.IsTerminated() {
				report.Ended = runJob.Ended
			}
			r := api.withProvisionalVerdict(*report)
			if !api.canSeeHatcheries(ctx) {
				r.Allocation.Host = ""
			}
			return service.WriteJSON(w, r, http.StatusOK)
		}
}

func (api *API) getHatcheriesCapacityHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.globalHatcheryManage),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			views, err := api.loadHatcheriesCapacity(ctx)
			if err != nil {
				return err
			}
			return service.WriteJSON(w, views, http.StatusOK)
		}
}

func (api *API) loadHatcheriesCapacity(ctx context.Context) ([]sdk.HatcheryCapacityView, error) {
	hatcheries, err := hatchery.LoadHatcheries(ctx, api.mustDB())
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(hatcheries))
	for _, h := range hatcheries {
		ids = append(ids, h.ID)
	}
	capacities, err := hatchery.LoadCapacities(ctx, api.Cache, ids)
	if err != nil {
		return nil, err
	}
	reports, err := workflow_v2.LoadRunningJobResourceReports(ctx, api.mustDB())
	if err != nil {
		return nil, err
	}
	jobsByHatchery := make(map[string][]sdk.V2JobResourceReport)
	for _, r := range reports {
		jobsByHatchery[r.HatcheryName] = append(jobsByHatchery[r.HatcheryName], api.withProvisionalVerdict(r))
	}

	views := make([]sdk.HatcheryCapacityView, 0, len(hatcheries))
	for _, h := range hatcheries {
		v := sdk.HatcheryCapacityView{
			HatcheryID:   h.ID,
			HatcheryName: h.Name,
			Jobs:         jobsByHatchery[h.Name],
		}
		if v.Jobs == nil {
			v.Jobs = []sdk.V2JobResourceReport{}
		}
		if c, ok := capacities[h.ID]; ok {
			c := c
			v.Capacity = &c.Capacity
			v.Updated = &c.Updated
		}
		views = append(views, v)
	}
	sort.Slice(views, func(i, j int) bool { return views[i].HatcheryName < views[j].HatcheryName })
	return views, nil
}

// Labels never carry a project, workflow or job, see job-resource-report.md §3.3.
var jobResourceMetrics struct {
	verdicts      *stats.Int64Measure
	workers       *stats.Int64Measure
	maxWorkers    *stats.Int64Measure
	vcpu          *stats.Int64Measure
	maxVCPU       *stats.Int64Measure
	limitReached  *stats.Int64Measure
	cpuUsed       *stats.Float64Measure
	vcpuAllocated *stats.Float64Measure
	memoryUsed    *stats.Int64Measure
	memoryAlloc   *stats.Int64Measure
}

const (
	tagJobResourceHatchery  = "hatchery"
	tagJobResourceRegion    = "region"
	tagJobResourceModelType = "model_type"
	tagJobResourceVerdict   = "verdict"
	tagJobResourceLimit     = "limit"
)

func (api *API) initJobResourceMetrics(ctx context.Context) error {
	m := &jobResourceMetrics
	m.verdicts = stats.Int64("cds/api/job_resource/verdicts", "finished jobs per verdict", stats.UnitDimensionless)
	m.workers = stats.Int64("cds/api/job_resource/hatchery_workers", "workers of a hatchery", stats.UnitDimensionless)
	m.maxWorkers = stats.Int64("cds/api/job_resource/hatchery_max_workers", "maximum workers of a hatchery", stats.UnitDimensionless)
	m.vcpu = stats.Int64("cds/api/job_resource/hatchery_vcpu", "vCPU allocated by a hatchery", stats.UnitDimensionless)
	m.maxVCPU = stats.Int64("cds/api/job_resource/hatchery_max_vcpu", "maximum vCPU of a hatchery", stats.UnitDimensionless)
	m.limitReached = stats.Int64("cds/api/job_resource/hatchery_limit_reached", "1 when the limit made the hatchery decline a job", stats.UnitDimensionless)
	m.cpuUsed = stats.Float64("cds/api/job_resource/hatchery_jobs_cpu_used", "CPU cores used by the running jobs of a hatchery", stats.UnitDimensionless)
	m.vcpuAllocated = stats.Float64("cds/api/job_resource/hatchery_jobs_vcpu_allocated", "vCPU allocated to the running jobs of a hatchery", stats.UnitDimensionless)
	m.memoryUsed = stats.Int64("cds/api/job_resource/hatchery_jobs_memory_used", "memory used by the running jobs of a hatchery", stats.UnitBytes)
	m.memoryAlloc = stats.Int64("cds/api/job_resource/hatchery_jobs_memory_allocated", "memory allocated to the running jobs of a hatchery", stats.UnitBytes)

	keys := []tag.Key{
		telemetry.MustNewKey(tagJobResourceHatchery),
		telemetry.MustNewKey(tagJobResourceRegion),
		telemetry.MustNewKey(tagJobResourceModelType),
	}
	return telemetry.RegisterView(ctx,
		telemetry.NewViewCount("cds/api/job_resource/verdicts", m.verdicts, append(keys, telemetry.MustNewKey(tagJobResourceVerdict))),
		telemetry.NewViewLast("cds/api/job_resource/hatchery_workers", m.workers, keys),
		telemetry.NewViewLast("cds/api/job_resource/hatchery_max_workers", m.maxWorkers, keys),
		telemetry.NewViewLast("cds/api/job_resource/hatchery_vcpu", m.vcpu, keys),
		telemetry.NewViewLast("cds/api/job_resource/hatchery_max_vcpu", m.maxVCPU, keys),
		telemetry.NewViewLast("cds/api/job_resource/hatchery_limit_reached", m.limitReached, append(keys, telemetry.MustNewKey(tagJobResourceLimit))),
		telemetry.NewViewLastFloat64("cds/api/job_resource/hatchery_jobs_cpu_used", m.cpuUsed, keys),
		telemetry.NewViewLastFloat64("cds/api/job_resource/hatchery_jobs_vcpu_allocated", m.vcpuAllocated, keys),
		telemetry.NewViewLast("cds/api/job_resource/hatchery_jobs_memory_used", m.memoryUsed, keys),
		telemetry.NewViewLast("cds/api/job_resource/hatchery_jobs_memory_allocated", m.memoryAlloc, keys),
	)
}

func jobResourceMetricsContext(ctx context.Context, hatcheryName, regionName, modelType string) context.Context {
	return telemetry.ContextWithTag(ctx,
		tagJobResourceHatchery, hatcheryName,
		tagJobResourceRegion, regionName,
		tagJobResourceModelType, modelType)
}

func (api *API) jobResourceRoutine(ctx context.Context, delay time.Duration) {
	if err := api.initJobResourceMetrics(ctx); err != nil {
		log.ErrorWithStackTrace(ctx, err)
	}
	ticker := time.NewTicker(delay)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			api.finalizeJobResourceReports(ctx)
			if err := api.recordHatcheryCapacityMetrics(ctx); err != nil {
				log.ErrorWithStackTrace(ctx, err)
			}
		}
	}
}

func (api *API) finalizeJobResourceReports(ctx context.Context) {
	for {
		reports, processed, err := workflow_v2.FinalizeJobResourceReports(ctx, api.mustDB(), jobResourceFinalizeGrace, 100, api.jobResourceThresholds())
		if err != nil {
			log.ErrorWithStackTrace(ctx, err)
			return
		}
		for _, r := range reports {
			if jobResourceMetrics.verdicts == nil {
				break
			}
			mctx := jobResourceMetricsContext(ctx, r.HatcheryName, r.Region, r.ModelType)
			mctx = telemetry.ContextWithTag(mctx, tagJobResourceVerdict, string(r.Verdict))
			stats.Record(mctx, jobResourceMetrics.verdicts.M(1))
		}
		if processed < 100 || ctx.Err() != nil {
			return
		}
	}
}

func (api *API) recordHatcheryCapacityMetrics(ctx context.Context) error {
	m := &jobResourceMetrics
	if m.workers == nil {
		return nil
	}
	views, err := api.loadHatcheriesCapacity(ctx)
	if err != nil {
		return err
	}
	for _, v := range views {
		if v.Capacity == nil {
			continue
		}
		mctx := jobResourceMetricsContext(ctx, v.HatcheryName, v.Capacity.Region, v.Capacity.ModelType)
		var cpuUsed, vcpuAlloc float64
		var memUsed, memAlloc int64
		for _, j := range v.Jobs {
			vcpuAlloc += j.Allocation.VCPU
			memAlloc += j.MemoryAllocated()
			if j.Usage != nil {
				cpuUsed += j.Usage.CPUCurrent
				memUsed += j.Usage.MemoryCurrent
			}
		}
		stats.Record(mctx,
			m.workers.M(v.Capacity.Workers),
			m.maxWorkers.M(v.Capacity.MaxWorkers),
			m.vcpu.M(v.Capacity.VCPU),
			m.maxVCPU.M(v.Capacity.MaxVCPU),
			m.cpuUsed.M(cpuUsed),
			m.vcpuAllocated.M(vcpuAlloc),
			m.memoryUsed.M(memUsed),
			m.memoryAlloc.M(memAlloc),
		)
		reached := make(map[string]bool, len(v.Capacity.LimitReached))
		for _, l := range v.Capacity.LimitReached {
			reached[l] = true
		}
		for _, l := range []string{sdk.HatcheryLimitWorkers, sdk.HatcheryLimitVCPU, sdk.HatcheryLimitMemory, sdk.HatcheryLimitProvider} {
			var n int64
			if reached[l] {
				n = 1
			}
			stats.Record(telemetry.ContextWithTag(mctx, tagJobResourceLimit, l), m.limitReached.M(n))
		}
	}
	return nil
}
