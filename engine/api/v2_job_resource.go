package api

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-gorp/gorp"
	"github.com/gorilla/mux"
	"github.com/rockbears/log"
	"go.opencensus.io/stats"
	"go.opencensus.io/tag"

	"github.com/ovh/cds/engine/api/database/gorpmapping"
	"github.com/ovh/cds/engine/api/hatchery"
	"github.com/ovh/cds/engine/api/rbac"
	"github.com/ovh/cds/engine/api/region"
	"github.com/ovh/cds/engine/api/workflow_v2"
	"github.com/ovh/cds/engine/cache"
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

// jobResourceReportEnabled gates the job report and the project page, see job-resource-report.md §4.1.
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
	return isAdmin(ctx) || api.globalHatcheryRead(ctx, nil) == nil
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
			// A job run copied by a restart shows the report of the one that ran, see job-resource-report.md §1.1.
			reportRunJobID := runJob.ID
			if runJob.OriginRunJobID != "" {
				reportRunJobID = runJob.OriginRunJobID
			}
			report, err := workflow_v2.LoadJobResourceReport(ctx, api.mustDB(), reportRunJobID)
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

func parseJobResourcePeriod(req *http.Request) (time.Time, time.Time, error) {
	until := time.Now()
	since := until.Add(-7 * 24 * time.Hour)
	q := req.URL.Query()
	if s := q.Get("since"); s != "" {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return since, until, sdk.NewErrorFrom(sdk.ErrWrongRequest, "invalid since date %q", s)
		}
		since = t
	}
	if s := q.Get("until"); s != "" {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return since, until, sdk.NewErrorFrom(sdk.ErrWrongRequest, "invalid until date %q", s)
		}
		until = t
	}
	if !since.Before(until) {
		return since, until, sdk.NewErrorFrom(sdk.ErrWrongRequest, "since must be before until")
	}
	return since, until, nil
}

func (api *API) getProjectJobResourcesHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.projectRead),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			if err := api.jobResourceReportEnabled(ctx, mux.Vars(req)["projectKey"]); err != nil {
				return err
			}
			since, until, err := parseJobResourcePeriod(req)
			if err != nil {
				return err
			}
			f := workflow_v2.JobResourceAggregateFilters{
				ProjectKey: mux.Vars(req)["projectKey"],
				Workflow:   req.URL.Query().Get("workflow"),
				Flavor:     req.URL.Query().Get("flavor"),
				Since:      since,
				Until:      until,
				Limit:      1000,
				All:        req.URL.Query().Get("all") == "true",
			}
			// Its own bound, whatever the connection statement timeout: a big project holds many reports.
			tx, err := api.mustDB().Begin()
			if err != nil {
				return sdk.WithStack(err)
			}
			defer tx.Rollback() // nolint
			if _, err := tx.Exec(`SET LOCAL statement_timeout = '10s'`); err != nil {
				return sdk.WithStack(err)
			}
			res, err := workflow_v2.ReportJobResources(ctx, tx, f)
			if err != nil {
				return err
			}
			return service.WriteJSON(w, res, http.StatusOK)
		}
}

const (
	jobResourceRankingCacheDuration = 5 * time.Minute
	// jobResourceProjectRankingLimit: the projects reserving the most, see job-resource-report.md §5.6.
	jobResourceProjectRankingLimit = 10
	// jobResourceOOMRankingLimit: the jobs with the most out of memory kills, see job-resource-report.md §5.6.
	jobResourceOOMRankingLimit = 10
)

func (api *API) getJobResourcesRankingHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.globalHatcheryRead),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			since, until, err := parseJobResourcePeriod(req)
			if err != nil {
				return err
			}
			limit := 100
			if s := req.URL.Query().Get("limit"); s != "" {
				limit, err = strconv.Atoi(s)
				if err != nil || limit < 1 || limit > 500 {
					return sdk.NewErrorFrom(sdk.ErrWrongRequest, "limit must be between 1 and 500")
				}
			}
			// Rounded so that nearby requests share one cache entry.
			since = since.Truncate(jobResourceRankingCacheDuration)
			until = until.Truncate(jobResourceRankingCacheDuration).Add(jobResourceRankingCacheDuration)
			byMemory := req.URL.Query().Get("waste") == "memory"
			period := []string{strconv.FormatInt(since.Unix(), 10), strconv.FormatInt(until.Unix(), 10)}

			// The totals and the out of memory kills do not depend on what the ranking is sorted on.
			summary, err := cachedFor(ctx, api.Cache, cache.Key(append([]string{"job_resource", "totals"}, period...)...), jobResourceRankingCacheDuration,
				func() (sdk.V2JobResourceSummary, error) {
					return readJobResourcesForRanking(ctx, api, func(tx gorp.SqlExecutor) (sdk.V2JobResourceSummary, error) {
						return workflow_v2.SumJobResourceReports(ctx, tx, since, until)
					})
				})
			if err != nil {
				return err
			}
			oomJobs, err := cachedFor(ctx, api.Cache, cache.Key(append([]string{"job_resource", "oom"}, period...)...), jobResourceRankingCacheDuration,
				func() ([]sdk.V2JobResourceAggregate, error) {
					return readJobResourcesForRanking(ctx, api, func(tx gorp.SqlExecutor) ([]sdk.V2JobResourceAggregate, error) {
						return workflow_v2.RankOOMJobResources(ctx, tx, since, until, jobResourceOOMRankingLimit)
					})
				})
			if err != nil {
				return err
			}
			res, err := cachedFor(ctx, api.Cache, cache.Key(append([]string{"job_resource", "ranking"}, append(period, strconv.Itoa(limit), strconv.FormatBool(byMemory))...)...), jobResourceRankingCacheDuration,
				func() (sdk.V2JobResourceProjectReport, error) {
					return readJobResourcesForRanking(ctx, api, func(tx gorp.SqlExecutor) (sdk.V2JobResourceProjectReport, error) {
						jobs, pairs, err := workflow_v2.RankJobResources(ctx, tx, since, until, limit, byMemory)
						if err != nil {
							return sdk.V2JobResourceProjectReport{}, err
						}
						projects, err := workflow_v2.RankProjectJobResources(ctx, tx, since, until, jobResourceProjectRankingLimit, byMemory)
						return sdk.V2JobResourceProjectReport{Jobs: jobs, Truncated: max(0, pairs-int64(len(jobs))), Projects: projects}, err
					})
				})
			if err != nil {
				return err
			}
			res.Summary = summary
			res.OOMJobs = oomJobs
			return service.WriteJSON(w, res, http.StatusOK)
		}
}

// readJobResourcesForRanking reads every report of the period, hence the longer statement timeout.
func readJobResourcesForRanking[T any](ctx context.Context, api *API, read func(tx gorp.SqlExecutor) (T, error)) (T, error) {
	var res T
	tx, err := api.mustDB().Begin()
	if err != nil {
		return res, sdk.WithStack(err)
	}
	defer tx.Rollback() // nolint
	if _, err := tx.Exec(`SET LOCAL statement_timeout = '30s'`); err != nil {
		return res, sdk.WithStack(err)
	}
	return read(tx)
}

func (api *API) getHatcheriesCapacityHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.globalHatcheryRead),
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

func (api *API) queueOverviewAllowed(ctx context.Context) error {
	if isAdmin(ctx) || api.Config.WorkflowV2.QueueOverviewEnabled {
		return nil
	}
	return sdk.NewErrorFrom(sdk.ErrForbidden, "the overview of the queue is not enabled")
}

// visibleRegions includes the regions the user can only execute on, see job-resource-report.md §4.
func (api *API) visibleRegions(ctx context.Context) ([]string, error) {
	consumer := getUserConsumer(ctx)
	if consumer == nil {
		return nil, sdk.WithStack(sdk.ErrForbidden)
	}
	var regions []sdk.Region
	var err error
	if isAdmin(ctx) {
		regions, err = region.LoadAllRegions(ctx, api.mustDB())
	} else {
		ids := sdk.StringSlice{}
		for _, role := range []string{sdk.RegionRoleList, sdk.RegionRoleExecute} {
			rbacRegions, err := rbac.LoadRegionIDsByRoleAndUserID(ctx, api.mustDB(), role, consumer.AuthConsumerUser.AuthentifiedUserID)
			if err != nil {
				return nil, err
			}
			for _, rr := range rbacRegions {
				ids = append(ids, rr.RegionID)
			}
		}
		ids.Unique()
		regions, err = region.LoadRegionByIDs(ctx, api.mustDB(), ids)
	}
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(regions))
	for _, r := range regions {
		names = append(names, r.Name)
	}
	return names, nil
}

func (api *API) getCapacityHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBACNone(),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			if err := api.queueOverviewAllowed(ctx); err != nil {
				return err
			}
			regions, err := api.visibleRegions(ctx)
			if err != nil {
				return err
			}
			allowed := make(map[string]bool, len(regions))
			for _, r := range regions {
				allowed[r] = true
			}

			capacities, err := cachedFor(ctx, api.Cache, cache.Key("job_resource", "region_capacities"), queueOverviewCacheDuration,
				func() ([]sdk.RegionCapacity, error) { return api.computeRegionCapacities(ctx) })
			if err != nil {
				return err
			}
			res := make([]sdk.RegionCapacity, 0, len(capacities))
			for _, c := range capacities {
				if allowed[c.Region] {
					res = append(res, c)
				}
			}
			return service.WriteJSON(w, res, http.StatusOK)
		}
}

// getQueueOverviewHandler counts every project on purpose, see job-activity.md §3.
func (api *API) getQueueOverviewHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBACNone(),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			if err := api.queueOverviewAllowed(ctx); err != nil {
				return err
			}
			regions, err := api.visibleRegions(ctx)
			if err != nil {
				return err
			}
			sorted := append([]string(nil), regions...)
			sort.Strings(sorted)
			counts, err := cachedFor(ctx, api.Cache, cache.Key("job_resource", "queue_overview", strings.Join(sorted, ",")), queueOverviewCacheDuration,
				func() ([]sdk.V2QueueCount, error) {
					return workflow_v2.CountQueuedRunJobsByStatusInRegions(ctx, api.mustDB(), regions)
				})
			if err != nil {
				return err
			}
			return service.WriteJSON(w, sdk.QueueOverview{ByStatus: counts}, http.StatusOK)
		}
}

// Every open queue page reads the overview again on each burst of job events.
const queueOverviewCacheDuration = 10 * time.Second

// cachedFor shares a result for d; a cache failure only costs a recomputation.
func cachedFor[T any](ctx context.Context, store cache.Store, key string, d time.Duration, load func() (T, error)) (T, error) {
	var res T
	if found, err := store.Get(key, &res); err != nil {
		log.ErrorWithStackTrace(ctx, err)
	} else if found {
		return res, nil
	}
	res, err := load()
	if err != nil {
		return res, err
	}
	if err := store.SetWithDuration(key, res, d); err != nil {
		log.ErrorWithStackTrace(ctx, err)
	}
	return res, nil
}

func (api *API) computeRegionCapacities(ctx context.Context) ([]sdk.RegionCapacity, error) {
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
	waiting, err := workflow_v2.CountWaitingRunJobsByRegionAndModelType(ctx, api.mustDB())
	if err != nil {
		return nil, err
	}

	type acc struct {
		sdk.RegionCapacity
		unlimitedWorkers bool
		unlimitedVCPU    bool
		limits           map[string]bool
		cpuUsed          float64
		vcpuAllocated    float64
	}
	byKey := make(map[[2]string]*acc)
	get := func(regionName, modelType string) *acc {
		k := [2]string{regionName, modelType}
		if a, ok := byKey[k]; ok {
			return a
		}
		a := &acc{RegionCapacity: sdk.RegionCapacity{Region: regionName, ModelType: modelType}, limits: map[string]bool{}}
		byKey[k] = a
		return a
	}

	for _, c := range capacities {
		a := get(c.Capacity.Region, c.Capacity.ModelType)
		a.Hatcheries++
		a.Workers += c.Capacity.Workers
		a.MaxWorkers += c.Capacity.MaxWorkers
		a.unlimitedWorkers = a.unlimitedWorkers || c.Capacity.MaxWorkers == 0
		a.VCPU += c.Capacity.VCPU
		a.MaxVCPU += c.Capacity.MaxVCPU
		a.unlimitedVCPU = a.unlimitedVCPU || c.Capacity.MaxVCPU == 0
		for _, l := range c.Capacity.LimitReached {
			a.limits[l] = true
		}
	}
	for _, r := range reports {
		if r.Usage == nil || r.Allocation.VCPU <= 0 {
			continue
		}
		a := get(r.Region, r.ModelType)
		a.cpuUsed += r.Usage.CPUCurrent
		a.vcpuAllocated += r.Allocation.VCPU
	}
	for k, n := range waiting {
		get(k[0], k[1]).JobsWaiting = n
	}

	res := make([]sdk.RegionCapacity, 0, len(byKey))
	for _, a := range byKey {
		c := a.RegionCapacity
		if a.unlimitedWorkers {
			c.MaxWorkers = 0
		}
		if a.unlimitedVCPU {
			c.MaxVCPU = 0
		}
		for l := range a.limits {
			c.LimitReached = append(c.LimitReached, l)
		}
		sort.Strings(c.LimitReached)
		if a.vcpuAllocated > 0 {
			e := a.cpuUsed / a.vcpuAllocated
			c.Efficiency = &e
		}
		res = append(res, c)
	}
	sort.Slice(res, func(i, j int) bool {
		if res[i].Region != res[j].Region {
			return res[i].Region < res[j].Region
		}
		return res[i].ModelType < res[j].ModelType
	})
	return res, nil
}

// Labels never carry a project, workflow or job, see job-resource-report.md §3.3.
var jobResourceMetrics struct {
	verdicts      *stats.Int64Measure
	workers       *stats.Int64Measure
	maxWorkers    *stats.Int64Measure
	containers    *stats.Int64Measure
	maxContainers *stats.Int64Measure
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
	m.containers = stats.Int64("cds/api/job_resource/hatchery_containers", "containers of a hatchery limiting them: workers, services and stopped ones", stats.UnitDimensionless)
	m.maxContainers = stats.Int64("cds/api/job_resource/hatchery_max_containers", "maximum containers of a hatchery", stats.UnitDimensionless)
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
		telemetry.NewViewLast("cds/api/job_resource/hatchery_containers", m.containers, keys),
		telemetry.NewViewLast("cds/api/job_resource/hatchery_max_containers", m.maxContainers, keys),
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

// postRecomputeJobResourcesHandler computes again the verdicts of the finalized reports, of a project or of all,
// after a change of their rules; it answers before it is done, see job-resource-report.md §1.5.
func (api *API) postRecomputeJobResourcesHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.isAdmin),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			projectKey := req.URL.Query().Get("project")
			lockKey := cache.Key("job_resource", "recompute")
			locked, err := api.Cache.Lock(lockKey, time.Hour, 0, 1)
			if err != nil {
				return err
			}
			if !locked {
				return sdk.NewErrorFrom(sdk.ErrLocked, "the verdicts are already being computed again")
			}
			api.GoRoutines.Exec(context.Background(), "recomputeJobResourceReports", func(ctx context.Context) {
				defer api.Cache.Unlock(lockKey) // nolint
				// A first uuid below any other.
				after := "00000000-0000-0000-0000-000000000000"
				var total int
				for after != "" {
					var changed int
					var err error
					after, changed, err = workflow_v2.RecomputeJobResourceReports(ctx, api.mustDB(), projectKey, after, 500, api.jobResourceThresholds())
					if err != nil {
						log.ErrorWithStackTrace(ctx, err)
						return
					}
					total += changed
				}
				log.Info(ctx, "job resource reports computed again for project %q: %d verdicts changed", projectKey, total)
			})
			return service.WriteJSON(w, nil, http.StatusAccepted)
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
			m.containers.M(v.Capacity.Containers),
			m.maxContainers.M(v.Capacity.MaxContainers),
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
		for _, l := range []string{sdk.HatcheryLimitWorkers, sdk.HatcheryLimitVCPU, sdk.HatcheryLimitMemory, sdk.HatcheryLimitProvider, sdk.HatcheryLimitContainers} {
			var n int64
			if reached[l] {
				n = 1
			}
			stats.Record(telemetry.ContextWithTag(mctx, tagJobResourceLimit, l), m.limitReached.M(n))
		}
	}
	return nil
}
