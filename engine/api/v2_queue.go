package api

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-gorp/gorp"
	"github.com/gorilla/mux"
	"github.com/rockbears/log"
	"go.opencensus.io/trace"

	"github.com/ovh/cds/engine/api/cdn"
	"github.com/ovh/cds/engine/api/event_v2"
	"github.com/ovh/cds/engine/api/hatchery"
	"github.com/ovh/cds/engine/api/project"
	"github.com/ovh/cds/engine/api/rbac"
	"github.com/ovh/cds/engine/api/region"
	"github.com/ovh/cds/engine/api/workflow_v2"
	"github.com/ovh/cds/engine/cache"
	"github.com/ovh/cds/engine/service"
	"github.com/ovh/cds/sdk"
	cdslog "github.com/ovh/cds/sdk/log"
	"github.com/ovh/cds/sdk/telemetry"
)

const (
	JobRunHatcheryTakeKey = "workflow:jobrun:hatchery:take"
)

func (api *API) postJobRunStepHandler() ([]service.RbacChecker, service.Handler) {
	return []service.RbacChecker{api.jobRunUpdate}, func(ctx context.Context, w http.ResponseWriter, r *http.Request) error {
		vars := mux.Vars(r)
		jobRunID := vars["runJobID"]

		var stepsStatus sdk.JobStepsStatus
		if err := service.UnmarshalBody(r, &stepsStatus); err != nil {
			return err
		}

		runjob, err := workflow_v2.LoadRunJobByID(ctx, api.mustDB(), jobRunID)
		if err != nil {
			return err
		}

		service.TrackActionMetadataFromFields(w, runjob)

		tx, err := api.mustDB().Begin()
		if err != nil {
			return sdk.WithStack(err)
		}

		runjob.StepsStatus = stepsStatus
		if err := workflow_v2.UpdateJobRun(ctx, tx, runjob); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return sdk.WithStack(err)
		}

		event_v2.PublishRunJobStepUpdate(ctx, api.Cache, *runjob)

		return nil
	}
}

func (api *API) postRunInfoHandler() ([]service.RbacChecker, service.Handler) {
	return []service.RbacChecker{api.jobRunUpdate}, func(ctx context.Context, w http.ResponseWriter, r *http.Request) error {
		vars := mux.Vars(r)
		jobRunID := vars["runJobID"]

		var runInfo sdk.V2WorkflowRunInfo
		if err := service.UnmarshalBody(r, &runInfo); err != nil {
			return err
		}

		runjob, err := workflow_v2.LoadRunJobByID(ctx, api.mustDB(), jobRunID)
		if err != nil {
			return err
		}

		runInfo.WorkflowRunID = runjob.WorkflowRunID

		service.TrackActionMetadataFromFields(w, runjob)

		tx, err := api.mustDB().Begin()
		if err != nil {
			return sdk.WithStack(err)
		}
		defer tx.Rollback() // nolint
		if err := workflow_v2.InsertRunInfo(ctx, tx, &runInfo); err != nil {
			return err
		}
		return sdk.WithStack(tx.Commit())
	}
}

func (api *API) postJobRunInfoHandler() ([]service.RbacChecker, service.Handler) {
	return []service.RbacChecker{api.jobRunUpdate}, func(ctx context.Context, w http.ResponseWriter, r *http.Request) error {
		vars := mux.Vars(r)
		jobRunID := vars["runJobID"]

		var jobInfo sdk.V2SendJobRunInfo
		if err := service.UnmarshalBody(r, &jobInfo); err != nil {
			return err
		}

		runjob, err := workflow_v2.LoadRunJobByID(ctx, api.mustDB(), jobRunID)
		if err != nil {
			return err
		}

		service.TrackActionMetadataFromFields(w, runjob)

		runJobInfo := &sdk.V2WorkflowRunJobInfo{
			Level:            jobInfo.Level,
			Message:          jobInfo.Message,
			WorkflowRunID:    runjob.WorkflowRunID,
			WorkflowRunJobID: runjob.ID,
			IssuedAt:         jobInfo.Time,
		}

		tx, err := api.mustDB().Begin()
		if err != nil {
			return sdk.WithStack(err)
		}
		defer tx.Rollback() // nolint
		if err := workflow_v2.InsertRunJobInfo(ctx, tx, runJobInfo); err != nil {
			return err
		}
		return sdk.WithStack(tx.Commit())
	}
}

func (api *API) getJobsQueuedRegionalizedHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.jobRunListRegionalized),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			regionName := vars["regionName"]

			osarch := FormStringSlice(req, "osarch")
			if len(osarch) == 0 {
				osarch = []string{"linux/amd64"}
			}
			hatchConsumer := getHatcheryConsumer(ctx)

			hatch, err := hatchery.LoadHatcheryByID(ctx, api.mustDB(), hatchConsumer.AuthConsumerHatchery.HatcheryID)
			if err != nil {
				return err
			}
			jobs, err := workflow_v2.LoadQueuedRunJobByModelTypeAndRegionAndModelOSArch(ctx, api.mustDB(), regionName, hatch.ModelType, osarch)
			if err != nil {
				return err
			}
			return service.WriteJSON(w, jobs, http.StatusOK)
		}
}

func parseQueueSearchQuery(query url.Values) (workflow_v2.QueueFilters, error) {
	var filters workflow_v2.QueueFilters

	for k, v := range query {
		switch k {
		case "status":
			for _, s := range v {
				jobStatus, err := sdk.NewV2WorkflowRunJobStatusFromString(s)
				if err != nil {
					return filters, sdk.NewError(sdk.ErrWrongRequest, err)
				}
				if jobStatus.IsTerminated() {
					return filters, sdk.NewErrorFrom(sdk.ErrWrongRequest, "status %q cannot be in the queue", s)
				}
				filters.Status = append(filters.Status, string(jobStatus))
			}
		case "project":
			filters.Projects = v
		case "region":
			filters.Regions = v
		case "modelType":
			filters.ModelTypes = v
		case "osArch":
			filters.OSArchs = v
		case "model":
			filters.Models = v
		case "hatchery":
			filters.Hatcheries = v
		case "initiator":
			filters.Initiators = v
		case "query":
			filters.Query = strings.Join(v, " ")
		}
	}

	return filters, nil
}

// queueScope returns false when the caller can see nothing at all, see job-queue.md §3.
func (api *API) queueScope(ctx context.Context, filters *workflow_v2.QueueFilters) (bool, error) {
	u := getUserConsumer(ctx)
	if u == nil {
		return false, sdk.WithStack(sdk.ErrForbidden)
	}
	if isMaintainer(ctx) {
		return true, nil
	}

	pKeys, err := rbac.LoadAllProjectKeysAllowed(ctx, api.mustDB(), sdk.ProjectRoleRead, u.AuthConsumerUser.AuthentifiedUserID)
	if err != nil {
		return false, err
	}
	if len(pKeys) == 0 {
		return false, nil
	}

	rbacRegions, err := rbac.LoadRegionIDsByRoleAndUserID(ctx, api.mustDB(), sdk.RegionRoleExecute, u.AuthConsumerUser.AuthentifiedUserID)
	if err != nil {
		return false, err
	}
	regionIDs := sdk.StringSlice{}
	for _, r := range rbacRegions {
		regionIDs = append(regionIDs, r.RegionID)
	}
	regionIDs.Unique()

	allowedRegions, err := region.LoadRegionByIDs(ctx, api.mustDB(), regionIDs)
	if err != nil {
		return false, err
	}
	regionNames := make([]string, 0, len(allowedRegions))
	for _, r := range allowedRegions {
		regionNames = append(regionNames, r.Name)
	}
	if len(regionNames) == 0 {
		return false, nil
	}

	filters.AllowedProjectKeys = pKeys
	filters.AllowedRegions = regionNames
	return true, nil
}

func (api *API) getJobsQueuedHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBACNone(),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			filters, err := parseQueueSearchQuery(req.URL.Query())
			if err != nil {
				return err
			}
			if len(filters.Status) == 0 {
				filters.Status = []string{string(sdk.V2WorkflowRunJobStatusBuilding), string(sdk.V2WorkflowRunJobStatusWaiting)}
			}

			offset := service.FormInt(req, "offset")
			limit := service.FormInt(req, "limit")
			if offset < 0 {
				offset = 0
			}
			if limit == 0 {
				limit = 10
			}
			if limit > 100 {
				limit = 100
			}

			allowed, err := api.queueScope(ctx, &filters)
			if err != nil {
				return err
			}
			if !allowed {
				w.Header().Set("X-Total-Count", "0")
				return service.WriteJSON(w, []sdk.V2WorkflowRunJob{}, http.StatusOK)
			}

			count, err := workflow_v2.CountQueuedRunJobs(ctx, api.mustDB(), filters)
			if err != nil {
				return err
			}

			jobs, err := workflow_v2.SearchQueuedRunJobs(ctx, api.mustDB(), filters, offset, limit)
			if err != nil {
				return err
			}

			w.Header().Set("X-Total-Count", strconv.FormatInt(count, 10))
			return service.WriteJSON(w, jobs, http.StatusOK)
		}
}

// getQueueStatsHandler ignores the search on purpose, see job-queue.md §1.5.
func (api *API) getQueueStatsHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBACNone(),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			stats := sdk.V2QueueStats{
				ByStatus:   []sdk.V2QueueCount{},
				ByProject:  []sdk.V2QueueCount{},
				ByHatchery: []sdk.V2QueueCount{},
				ByRegion:   []sdk.V2QueueCount{},
			}

			var filters workflow_v2.QueueFilters
			allowed, err := api.queueScope(ctx, &filters)
			if err != nil {
				return err
			}
			if !allowed {
				return service.WriteJSON(w, stats, http.StatusOK)
			}

			stats.ByStatus, err = workflow_v2.CountQueuedRunJobsByStatus(ctx, api.mustDB(), filters)
			if err != nil {
				return err
			}
			stats.ByProject, err = workflow_v2.CountQueuedRunJobsByProject(ctx, api.mustDB(), filters)
			if err != nil {
				return err
			}
			stats.ByHatchery, err = workflow_v2.CountQueuedRunJobsByHatchery(ctx, api.mustDB(), filters)
			if err != nil {
				return err
			}
			stats.ByRegion, err = workflow_v2.CountQueuedRunJobsByRegion(ctx, api.mustDB(), filters)
			if err != nil {
				return err
			}

			return service.WriteJSON(w, stats, http.StatusOK)
		}
}

// getQueueFiltersHandler ignores the filters in effect on purpose, see job-queue.md §2.2.
func (api *API) getQueueFiltersHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBACNone(),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			var filters workflow_v2.QueueFilters
			allowed, err := api.queueScope(ctx, &filters)
			if err != nil {
				return err
			}
			if !allowed {
				return service.WriteJSON(w, []sdk.SearchFilter{}, http.StatusOK)
			}

			values, err := workflow_v2.LoadQueueFilterValues(ctx, api.mustDB(), filters)
			if err != nil {
				return err
			}
			options := make(map[string][]string, len(values))
			for _, v := range values {
				options[v.Key] = v.Values
			}

			searchFilters := make([]sdk.SearchFilter, 0, len(queueSearchFilters))
			for _, f := range queueSearchFilters {
				if opts, ok := options[f.Key]; ok {
					f.Options = opts
				}
				searchFilters = append(searchFilters, f)
			}

			return service.WriteJSON(w, searchFilters, http.StatusOK)
		}
}

var queueSearchFilters = []sdk.SearchFilter{
	{Key: "status", Options: sdk.V2WorkflowRunJobQueuedStatuses, Example: "Waiting, Building, etc."},
	{Key: "project", Example: "project key"},
	{Key: "region", Example: "region the job runs on"},
	{Key: "modelType", Options: sdk.AvailableWorkerModelType, Example: "docker, openstack, etc."},
	{Key: "osArch", Example: "linux/amd64, etc."},
	{Key: "model", Example: "worker model the job asks for"},
	{Key: "hatchery", Example: "hatchery that took the job"},
	{Key: "initiator", Example: "user or VCS user that triggered the run"},
}

func (api *API) postJobResultHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.jobRunUpdate),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			jobRunID := vars["runJobID"]
			regionName := vars["regionName"]

			var result sdk.V2WorkflowRunJobResult
			if err := service.UnmarshalBody(req, &result); err != nil {
				return err
			}

			jobRun, err := workflow_v2.LoadRunJobByID(ctx, api.mustDB(), jobRunID)
			if err != nil {
				return err
			}
			service.TrackActionMetadataFromFields(w, jobRun)

			ctx = context.WithValue(ctx, cdslog.WorkflowRunID, jobRun.WorkflowRunID)

			if jobRun.Region != regionName {
				return sdk.NewErrorFrom(sdk.ErrInvalidData, "unknown job %s on region %s", jobRun.ID, regionName)
			}

			if jobRun.Status.IsTerminated() {
				return sdk.NewErrorFrom(sdk.ErrWrongRequest, "job %s is already in a final state %s", jobRun.JobID, jobRun.Status)
			}

			telemetry.MainSpan(ctx).AddAttributes(trace.StringAttribute(telemetry.TagJob, jobRun.JobID),
				trace.StringAttribute(telemetry.TagWorkflow, jobRun.WorkflowName),
				trace.StringAttribute(telemetry.TagProjectKey, jobRun.ProjectKey),
				trace.StringAttribute(telemetry.TagWorkflowRun, jobRun.WorkflowRunID),
				trace.StringAttribute(telemetry.TagWorkflowRunNumber, strconv.FormatInt(jobRun.RunNumber, 10)))

			hatchConsumer := getHatcheryConsumer(ctx)
			hatch, err := hatchery.LoadHatcheryByID(ctx, api.mustDB(), hatchConsumer.AuthConsumerHatchery.HatcheryID)
			if err != nil {
				return err
			}
			if jobRun.HatcheryName != hatch.Name {
				return sdk.WithStack(sdk.ErrForbidden)
			}

			jobRun.Status = result.Status
			now := time.Now()
			jobRun.Ended = &now

			var runInfo *sdk.V2WorkflowRunInfo
			if jobRun.Job.Retry > 0 {
				if jobRun.Status == sdk.V2WorkflowRunJobStatusFail && jobRun.Retry < jobRun.Job.Retry {
					jobRun.Status = sdk.V2WorkflowRunJobStatusRetrying
					runInfo = &sdk.V2WorkflowRunInfo{
						WorkflowRunID: jobRun.WorkflowRunID,
						IssuedAt:      time.Now(),
						Level:         sdk.WorkflowRunInfoLevelWarning,
						Message:       fmt.Sprintf("Job %s failed. A new attempt will be made soon (attempt %d/%d)", jobRun.JobID, jobRun.Retry, jobRun.Job.Retry),
					}
				}
				if jobRun.Status == sdk.V2WorkflowRunJobStatusFail && jobRun.Retry == jobRun.Job.Retry {
					runInfo = &sdk.V2WorkflowRunInfo{
						WorkflowRunID: jobRun.WorkflowRunID,
						IssuedAt:      time.Now(),
						Level:         sdk.WorkflowRunInfoLevelWarning,
						Message:       fmt.Sprintf("Job %s failed (attempt %d/%d).", jobRun.JobID, jobRun.Retry, jobRun.Job.Retry),
					}
				}
			}

			tx, err := api.mustDB().Begin()
			if err != nil {
				return sdk.WithStack(err)
			}
			defer tx.Rollback() // nolint

			if result.Error != "" {
				jobInfo := sdk.V2WorkflowRunJobInfo{
					WorkflowRunID:    jobRun.WorkflowRunID,
					WorkflowRunJobID: jobRun.ID,
					Level:            sdk.WorkflowRunInfoLevelError,
					Message:          result.Error,
				}
				if err := workflow_v2.InsertRunJobInfo(ctx, tx, &jobInfo); err != nil {
					return err
				}
			}

			if err := workflow_v2.UpdateJobRun(ctx, tx, jobRun); err != nil {
				return err
			}

			if runInfo != nil {
				if err := workflow_v2.InsertRunInfo(ctx, tx, runInfo); err != nil {
					return err
				}
			}

			if err := sdk.WithStack(tx.Commit()); err != nil {
				return err
			}
			api.EnqueueWorkflowRun(ctx, jobRun.WorkflowRunID, jobRun.Initiator, jobRun.WorkflowName, jobRun.RunNumber)

			if jobRun.Status.IsTerminated() {
				api.manageEndConcurrency(jobRun.ProjectKey, jobRun.VCSServer, jobRun.Repository, jobRun.WorkflowName, jobRun.WorkflowRunID, jobRun.ID, jobRun.Concurrency)
			}

			api.GoRoutines.Exec(ctx, "postJobResultHandler.event", func(ctx context.Context) {
				run, err := workflow_v2.LoadRunByID(ctx, api.mustDB(), jobRun.WorkflowRunID)
				if err != nil {
					log.ErrorWithStackTrace(ctx, err)
					return
				}
				event_v2.PublishRunJobEvent(ctx, api.Cache, sdk.EventRunJobEnded, *run, *jobRun)
			})

			return nil
		}
}

func (api *API) postJobRunResultHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.jobRunUpdate),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			jobRunID := vars["runJobID"]

			runJob, err := workflow_v2.LoadRunJobByID(ctx, api.mustDB(), jobRunID)
			if err != nil {
				return err
			}
			service.TrackActionMetadataFromFields(w, runJob)

			var runResult sdk.V2WorkflowRunResult
			if err := service.UnmarshalBody(req, &runResult); err != nil {
				return err
			}

			runResult.ID = sdk.UUID()
			runResult.WorkflowRunJobID = runJob.ID
			runResult.WorkflowRunID = runJob.WorkflowRunID
			runResult.RunAttempt = runJob.RunAttempt

			if runResult.Status == "" {
				return sdk.WithStack(sdk.ErrWrongRequest)
			}

			if err := checkRunResultVariableValueSize(&runResult); err != nil {
				return err
			}

			if err := workflow_v2.InsertRunResult(ctx, api.mustDB(), &runResult); err != nil {
				return err
			}

			api.GoRoutines.Exec(ctx, "postJobRunResultHandler-"+runResult.ID, func(ctx context.Context) {
				run, err := workflow_v2.LoadRunByID(ctx, api.mustDB(), runJob.WorkflowRunID)
				if err != nil {
					log.ErrorWithStackTrace(ctx, err)
					return
				}
				event_v2.PublishRunJobRunResult(ctx, api.Cache, sdk.EventRunJobRunResultAdded, run.Contexts.Git.Server, run.Contexts.Git.Repository, *runJob, runResult)
			})

			return service.WriteJSON(w, runResult, http.StatusCreated)
		}
}

// checkRunResultVariableValueSize enforces the maximum size of the value of a run result of type variable.
func checkRunResultVariableValueSize(runResult *sdk.V2WorkflowRunResult) error {
	switch runResult.Type {
	case sdk.V2WorkflowRunResultTypeVariable, sdk.V2WorkflowRunResultVariableDetailType:
		x, err := sdk.GetConcreteDetail[*sdk.V2WorkflowRunResultVariableDetail](runResult)
		if err != nil {
			return sdk.NewError(sdk.ErrInvalidData, err)
		}
		return x.CheckValueSize()
	}
	return nil
}

func (api *API) putJobRunResultSynchronizeHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.jobRunUpdate, api.isWorker),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			jobRunID := vars["runJobID"]

			runJob, err := workflow_v2.LoadRunJobByID(ctx, api.mustDB(), jobRunID)
			if err != nil {
				return err
			}

			if err := api.synchronizeRunResultsNoWait(ctx, api.mustDB(), runJob.WorkflowRunID); err != nil {
				return err
			}

			return nil
		}
}

func (api *API) putJobRunResultHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.jobRunUpdate),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			jobRunID := vars["runJobID"]

			runJob, err := workflow_v2.LoadRunJobByID(ctx, api.mustDB(), jobRunID)
			if err != nil {
				return err
			}

			service.TrackActionMetadataFromFields(w, runJob)

			var runResult sdk.V2WorkflowRunResult
			if err := service.UnmarshalBody(req, &runResult); err != nil {
				return err
			}

			oldRunResult, err := workflow_v2.LoadRunResult(ctx, api.mustDB(), runJob.WorkflowRunID, runResult.ID)
			if err != nil {
				return err
			}

			// Check consistency
			if oldRunResult.WorkflowRunID != runResult.WorkflowRunID {
				return sdk.WithStack(sdk.ErrWrongRequest)
			}

			if runResult.Status == "" {
				return sdk.WithStack(sdk.ErrWrongRequest)
			}

			if err := checkRunResultVariableValueSize(&runResult); err != nil {
				return err
			}

			if err := workflow_v2.UpdateRunResult(ctx, api.mustDB(), &runResult); err != nil {
				return err
			}

			api.GoRoutines.Exec(ctx, "putJobRunResultHandler-"+runResult.ID, func(ctx context.Context) {
				run, err := workflow_v2.LoadRunByID(ctx, api.mustDB(), runJob.WorkflowRunID)
				if err != nil {
					log.ErrorWithStackTrace(ctx, err)
					return
				}
				event_v2.PublishRunJobRunResult(ctx, api.Cache, sdk.EventRunJobRunResultUpdated, run.Contexts.Git.Server, run.Contexts.Git.Repository, *runJob, runResult)
			})

			return service.WriteJSON(w, runResult, http.StatusCreated)
		}
}

func (api *API) getCacheLinkHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.jobRunUpdate),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			runJobID := vars["runJobID"]

			runJob, err := workflow_v2.LoadRunJobByID(ctx, api.mustDB(), runJobID)
			if err != nil {
				return err
			}

			cacheKey, err := url.PathUnescape(vars["cacheKey"])
			if err != nil {
				return err
			}

			p, err := project.Load(ctx, api.mustDBWithCtx(ctx), runJob.ProjectKey)
			if err != nil {
				return err
			}

			itemsLinks, err := cdn.ListItems(ctx, api.mustDBWithCtx(ctx), sdk.CDNTypeItemWorkerCacheV2, map[string]string{
				cdn.ParamProjectKey: p.Key,
				cdn.ParamCacheTag:   cacheKey,
			})
			if err != nil {
				return err
			}

			return service.WriteJSON(w, itemsLinks, http.StatusOK)
		}
}

func (api *API) getJobRunResultHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.jobRunRead),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			runJobID := vars["runJobID"]

			runJob, err := workflow_v2.LoadRunJobByID(ctx, api.mustDB(), runJobID)
			if err != nil {
				return err
			}

			runResultID := vars["runResultID"]

			runResult, err := workflow_v2.LoadRunResult(ctx, api.mustDB(), runJob.WorkflowRunID, runResultID)
			if err != nil {
				return err
			}

			return service.WriteJSON(w, runResult, http.StatusCreated)
		}
}

func (api *API) getJobRunResultsHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.jobRunRead),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			runJobID := vars["runJobID"]

			runJob, err := workflow_v2.LoadRunJobByID(ctx, api.mustDB(), runJobID)
			if err != nil {
				return err
			}

			runJobs, err := workflow_v2.LoadRunJobsByRunID(ctx, api.mustDB(), runJob.WorkflowRunID, runJob.RunAttempt)
			if err != nil {
				return err
			}
			runJobIds := make([]string, 0, len(runJobs))
			for _, rj := range runJobs {
				runJobIds = append(runJobIds, rj.ID)
			}

			runResults, err := workflow_v2.LoadRunResultsByRunIDAttempt(ctx, api.mustDB(), runJob.WorkflowRunID, runJobIds, runJob.RunAttempt)
			if err != nil {
				return err
			}

			return service.WriteJSON(w, runResults, http.StatusCreated)
		}
}

func (api *API) deleteHatcheryReleaseJobRunHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.jobRunUpdate, api.isHatchery),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			jobRunID := vars["runJobID"]
			regionName := vars["regionName"]

			hatch := getHatcheryConsumer(ctx)

			jobRun, err := workflow_v2.LoadRunJobByID(ctx, api.mustDB(), jobRunID)
			if err != nil {
				return err
			}
			if jobRun.Region != regionName || jobRun.HatcheryName != hatch.Name {
				return sdk.NewErrorFrom(sdk.ErrInvalidData, "unknown job %s on region %s taken by hatchery %s", jobRun.ID, regionName, hatch.Name)
			}
			// A worker the hatchery reported as failed may have started late and taken the job
			if jobRun.Status != sdk.V2WorkflowRunJobStatusScheduling {
				return sdk.NewErrorFrom(sdk.ErrForbidden, "unable to release job %s, current status %s", jobRun.ID, jobRun.Status)
			}

			service.TrackActionMetadataFromFields(w, jobRun)

			jobRun.Status = sdk.V2WorkflowRunJobStatusWaiting
			jobRun.HatcheryName = ""

			runInfos, err := workflow_v2.LoadRunJobInfosByRunJobID(ctx, api.mustDB(), jobRun.ID)
			if err != nil {
				return err
			}
			nbHatcheryStopWarning := int64(0)
			for _, ri := range runInfos {
				if strings.Contains(ri.Message, "stops working on the job") {
					nbHatcheryStopWarning++
				}
			}

			tx, err := api.mustDB().Begin()
			if err != nil {
				return sdk.WithStack(err)
			}
			defer tx.Rollback() // nolint

			// A hatchery whose infrastructure was not available gives the job back without it counting as a failed attempt
			unavailable := service.FormBool(req, "unavailable")
			message := hatch.Name + " could not start a worker as its infrastructure was not available, the job " + jobRun.JobID + " goes back to the queue"
			if !unavailable {
				nbHatcheryStopWarning++
				message = hatch.Name + " stops working on the job " + jobRun.JobID
			}
			info := sdk.V2WorkflowRunJobInfo{
				WorkflowRunID:    jobRun.WorkflowRunID,
				IssuedAt:         time.Now(),
				Level:            sdk.WorkflowRunInfoLevelWarning,
				Message:          message,
				WorkflowRunJobID: jobRun.ID,
			}
			if err := workflow_v2.InsertRunJobInfo(ctx, tx, &info); err != nil {
				return err
			}

			if !unavailable && nbHatcheryStopWarning >= api.Config.WorkflowV2.JobSchedulingMaxErrors {
				// The job fails while being scheduled: it keeps the date of its last scheduling and ends now
				now := time.Now()
				jobRun.Status = sdk.V2WorkflowRunJobStatusFail
				jobRun.Ended = &now

				info := sdk.V2WorkflowRunJobInfo{
					WorkflowRunID:    jobRun.WorkflowRunID,
					IssuedAt:         now,
					Level:            sdk.WorkflowRunInfoLevelError,
					WorkflowRunJobID: jobRun.ID,
					Message:          "unable to start job: too many hatchery failed attempts",
				}
				if err := workflow_v2.InsertRunJobInfo(ctx, tx, &info); err != nil {
					return err
				}
			} else {
				// Back in the queue: the next hatchery that takes the job sets its own scheduling date
				jobRun.Scheduled = nil
			}

			if err := workflow_v2.UpdateJobRun(ctx, tx, jobRun); err != nil {
				return err
			}

			if err := tx.Commit(); err != nil {
				return sdk.WithStack(err)
			}

			api.manageEndConcurrency(jobRun.ProjectKey, jobRun.VCSServer, jobRun.Repository, jobRun.WorkflowName, jobRun.WorkflowRunID, jobRun.ID, jobRun.Concurrency)

			if nbHatcheryStopWarning >= 0 {
				api.EnqueueWorkflowRun(ctx, jobRun.WorkflowRunID, jobRun.Initiator, jobRun.WorkflowName, jobRun.RunNumber)
			}
			api.GoRoutines.Exec(ctx, "deleteHatcheryReleaseJobRunHandler.event", func(ctx context.Context) {
				run, err := workflow_v2.LoadRunByID(ctx, api.mustDB(), jobRun.WorkflowRunID)
				if err != nil {
					log.ErrorWithStackTrace(ctx, err)
					return
				}
				eventType := sdk.EventRunJobEnqueued
				if jobRun.Status.IsTerminated() {
					eventType = sdk.EventRunJobEnded
				}
				event_v2.PublishRunJobEvent(ctx, api.Cache, eventType, *run, *jobRun)
			})
			return nil
		}
}

func (api *API) postHatcheryTakeJobRunHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.jobRunUpdate, api.isHatchery),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			jobRunID := vars["runJobID"]
			regionName := vars["regionName"]

			_, next := telemetry.Span(ctx, "api.postHatcheryTakeJobRunHandler.lock")
			lockKey := cache.Key(JobRunHatcheryTakeKey, jobRunID)
			b, err := api.Cache.Lock(lockKey, 30*time.Second, 0, 1)
			if err != nil {
				next()
				return err
			}
			if !b {
				log.Debug(ctx, "api.postHatcheryTakeJobRunHandler> jobRun %s is locked in cache", jobRunID)
				next()
				return sdk.ErrNotFound
			}
			next()
			defer func() {
				_ = api.Cache.Unlock(lockKey)
			}()

			hatchConsumer := getHatcheryConsumer(ctx)
			hatch, err := hatchery.LoadHatcheryByID(ctx, api.mustDB(), hatchConsumer.AuthConsumerHatchery.HatcheryID)
			if err != nil {
				return err
			}

			jobRun, err := workflow_v2.LoadRunJobByID(ctx, api.mustDB(), jobRunID)
			if err != nil {
				return err
			}
			service.TrackActionMetadataFromFields(w, jobRun)

			if jobRun.Region != regionName {
				return sdk.NewErrorFrom(sdk.ErrInvalidData, "unknown job %s on region %s", jobRun.ID, regionName)
			}
			if jobRun.Status.IsTerminated() {
				return sdk.NewErrorFrom(sdk.ErrWrongRequest, "job %s is already in a final state %s", jobRun.JobID, jobRun.Status)
			}

			telemetry.MainSpan(ctx).AddAttributes(trace.StringAttribute(telemetry.TagJob, jobRun.JobID),
				trace.StringAttribute(telemetry.TagWorkflow, jobRun.WorkflowName),
				trace.StringAttribute(telemetry.TagProjectKey, jobRun.ProjectKey),
				trace.StringAttribute(telemetry.TagWorkflowRunNumber, strconv.FormatInt(jobRun.RunNumber, 10)))

			if jobRun.Status != sdk.V2WorkflowRunJobStatusWaiting {
				return sdk.WrapError(sdk.ErrNotFound, "job has already been taken by %s", jobRun.HatcheryName)
			}

			canTake, err := hatcheryCanGetJob(ctx, api.mustDB(), jobRun.Region, hatch.ID)
			if err != nil {
				return err
			}

			if !canTake {
				return sdk.WithStack(sdk.ErrForbidden)
			}

			jobRun.HatcheryName = hatch.Name
			jobRun.Status = sdk.V2WorkflowRunJobStatusScheduling
			now := time.Now()
			jobRun.Scheduled = &now

			tx, err := api.mustDB().Begin()
			if err != nil {
				return sdk.WithStack(err)
			}
			defer tx.Rollback()

			if err := workflow_v2.UpdateJobRun(ctx, tx, jobRun); err != nil {
				return err
			}

			if err := tx.Commit(); err != nil {
				return sdk.WithStack(err)
			}

			api.GoRoutines.Exec(ctx, "postHatcheryTakeJobRunHandler", func(ctx context.Context) {
				run, err := workflow_v2.LoadRunByID(ctx, api.mustDB(), jobRun.WorkflowRunID)
				if err != nil {
					log.ErrorWithStackTrace(ctx, err)
					return
				}
				event_v2.PublishRunJobEvent(ctx, api.Cache, sdk.EventRunJobScheduled, *run, *jobRun)
			})
			return service.WriteJSON(w, jobRun, http.StatusOK)
		}
}

func (api *API) getJobRunQueueInfoHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.jobRunRead),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			jobRunID := vars["runJobID"]
			regionName := vars["regionName"]

			jobRun, err := workflow_v2.LoadRunJobByID(ctx, api.mustDB(), jobRunID)
			if err != nil {
				return err
			}
			if jobRun.Region != regionName {
				return sdk.WithStack(sdk.ErrForbidden)
			}

			run, err := workflow_v2.LoadRunByID(ctx, api.mustDB(), jobRun.WorkflowRunID)
			if err != nil {
				return err
			}

			service.TrackActionMetadataFromFields(w, run)

			hatch := getHatcheryConsumer(ctx)
			switch {
			case hatch != nil:
				if jobRun.HatcheryName == "" {
					canGet, err := hatcheryCanGetJob(ctx, api.mustDB(), jobRun.Region, hatch.AuthConsumerHatchery.HatcheryID)
					if err != nil {
						return err
					}
					if !canGet {
						return sdk.WithStack(sdk.ErrForbidden)
					}
				}
			default:
				// Manage worker / user rights
				return sdk.WithStack(sdk.ErrNotImplemented)
			}

			infoJob := sdk.V2QueueJobInfo{
				RunJob: *jobRun,
				Model:  run.WorkflowData.WorkerModels[jobRun.Job.RunsOn.Model],
			}

			return service.WriteJSON(w, infoJob, http.StatusOK)
		}
}

func hatcheryCanGetJob(ctx context.Context, db gorp.SqlExecutor, regionName string, hatcheryID string) (bool, error) {
	ctx, next := telemetry.Span(ctx, "hatcheryCanGetJob")
	defer next()

	reg, err := region.LoadRegionByName(ctx, db, regionName)
	if err != nil {
		return false, err
	}

	perm, err := rbac.LoadRBACByHatcheryID(ctx, db, hatcheryID)
	if err != nil {
		return false, err
	}

	canAccessJob := false
	for _, rbacHatch := range perm.Hatcheries {
		if rbacHatch.HatcheryID != hatcheryID {
			continue
		}
		if reg.ID == rbacHatch.RegionID {
			canAccessJob = true
		}
	}
	return canAccessJob, nil
}
