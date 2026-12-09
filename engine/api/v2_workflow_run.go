package api

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/mux"
	"github.com/mitchellh/hashstructure"
	"github.com/rockbears/log"
	"github.com/rockbears/yaml"
	"go.opencensus.io/trace"

	"github.com/ovh/cds/engine/api/entity"
	"github.com/ovh/cds/engine/api/event_v2"
	"github.com/ovh/cds/engine/api/project"
	"github.com/ovh/cds/engine/api/purge"
	"github.com/ovh/cds/engine/api/rbac"
	"github.com/ovh/cds/engine/api/repositoriesmanager"
	"github.com/ovh/cds/engine/api/services"
	"github.com/ovh/cds/engine/api/user"
	"github.com/ovh/cds/engine/api/workflow_v2"
	"github.com/ovh/cds/engine/gorpmapper"
	"github.com/ovh/cds/engine/service"
	"github.com/ovh/cds/sdk"
	cdslog "github.com/ovh/cds/sdk/log"
	"github.com/ovh/cds/sdk/telemetry"
)

func (api *API) getWorkflowRunJobsV2Handler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.projectRead),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			pKey := vars["projectKey"]
			workflowRunID := vars["workflowRunID"]

			u := getUserConsumer(ctx)
			if u == nil {
				return sdk.WithStack(sdk.ErrForbidden)
			}

			proj, err := project.Load(ctx, api.mustDB(), pKey)
			if err != nil {
				return err
			}

			wr, err := workflow_v2.LoadRunByProjectKeyAndID(ctx, api.mustDB(), proj.Key, workflowRunID)
			if err != nil {
				return err
			}

			attemptS := FormString(req, "attempt")

			attempt := wr.RunAttempt
			if attemptS != "" {
				attempt, err = strconv.ParseInt(attemptS, 10, 64)
				if err != nil {
					return err
				}
			}

			runJobs, err := workflow_v2.LoadRunJobsByRunID(ctx, api.mustDB(), wr.ID, attempt)
			if err != nil {
				return err
			}

			return service.WriteJSON(w, runJobs, http.StatusOK)
		}
}

func (api *API) getWorkflowRunResultsV2Handler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.projectRead),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			pKey := vars["projectKey"]
			workflowRunID := vars["workflowRunID"]

			u := getUserConsumer(ctx)
			if u == nil {
				return sdk.WithStack(sdk.ErrForbidden)
			}

			proj, err := project.Load(ctx, api.mustDB(), pKey)
			if err != nil {
				return err
			}

			wr, err := workflow_v2.LoadRunByProjectKeyAndID(ctx, api.mustDB(), proj.Key, workflowRunID)
			if err != nil {
				return err
			}

			attemptS := FormString(req, "attempt")

			attempt := wr.RunAttempt
			if attemptS != "" {
				attempt, err = strconv.ParseInt(attemptS, 10, 64)
				if err != nil {
					return err
				}
			}

			// The jobs of the attempt asked for, not of the last one: a result belongs to the job that
			// produced it, so looking for the results of an older attempt among the jobs of the last one
			// finds nothing.
			runJobs, err := workflow_v2.LoadRunJobsByRunID(ctx, api.mustDB(), wr.ID, attempt)
			if err != nil {
				return err
			}

			runJobIds := make([]string, 0, len(runJobs))
			for _, rj := range runJobs {
				runJobIds = append(runJobIds, rj.ID)
			}

			runResults, err := workflow_v2.LoadRunResultsByRunIDAttempt(ctx, api.mustDB(), wr.ID, runJobIds, attempt)
			if err != nil {
				return err
			}

			return service.WriteJSON(w, runResults, http.StatusOK)
		}
}

func (api *API) getWorkflowRunJobInfosHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.projectRead),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			pKey := vars["projectKey"]
			workflowRunID := vars["workflowRunID"]
			jobRunID := vars["jobRunID"]

			u := getUserConsumer(ctx)
			if u == nil {
				return sdk.WithStack(sdk.ErrForbidden)
			}

			proj, err := project.Load(ctx, api.mustDB(), pKey)
			if err != nil {
				return err
			}

			wr, err := workflow_v2.LoadRunByProjectKeyAndID(ctx, api.mustDB(), proj.Key, workflowRunID)
			if err != nil {
				return err
			}

			runJob, err := workflow_v2.LoadRunJobByRunIDAndID(ctx, api.mustDB(), wr.ID, jobRunID)
			if err != nil {
				return err
			}

			infos, err := workflow_v2.LoadRunJobInfosByRunJobID(ctx, api.mustDB(), runJob.ID)
			if err != nil {
				return err
			}

			return service.WriteJSON(w, infos, http.StatusOK)
		}
}

func (api *API) getWorkflowRunJobRetryHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.projectRead),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			pKey := vars["projectKey"]
			workflowRunID := vars["workflowRunID"]
			jobRunID := vars["jobRunID"]

			u := getUserConsumer(ctx)
			if u == nil {
				return sdk.WithStack(sdk.ErrForbidden)
			}

			proj, err := project.Load(ctx, api.mustDB(), pKey)
			if err != nil {
				return err
			}

			wr, err := workflow_v2.LoadRunByProjectKeyAndID(ctx, api.mustDB(), proj.Key, workflowRunID)
			if err != nil {
				return err
			}

			runJob, err := workflow_v2.LoadRunJobByRunIDAndID(ctx, api.mustDB(), wr.ID, jobRunID)
			if err != nil {
				return err
			}

			runJobs, err := workflow_v2.LoadRunJobRetries(ctx, api.mustDB(), *runJob)
			if err != nil {
				return err
			}
			return service.WriteJSON(w, runJobs, http.StatusOK)

		}
}

func (api *API) getWorkflowRunJobHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.projectRead),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			pKey := vars["projectKey"]
			workflowRunID := vars["workflowRunID"]
			jobRunID := vars["jobRunID"]

			u := getUserConsumer(ctx)
			if u == nil {
				return sdk.WithStack(sdk.ErrForbidden)
			}

			proj, err := project.Load(ctx, api.mustDB(), pKey)
			if err != nil {
				return err
			}

			wr, err := workflow_v2.LoadRunByProjectKeyAndID(ctx, api.mustDB(), proj.Key, workflowRunID)
			if err != nil {
				return err
			}

			runJob, err := workflow_v2.LoadRunJobByRunIDAndID(ctx, api.mustDB(), wr.ID, jobRunID)
			if err != nil {
				return err
			}

			return service.WriteJSON(w, runJob, http.StatusOK)
		}
}

func (api *API) postStopJobHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.workflowTrigger),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			pKey := vars["projectKey"]
			workflowRunID := vars["workflowRunID"]
			jobIdentifier := vars["jobIdentifier"]

			u := getUserConsumer(ctx)
			if u == nil {
				return sdk.WithStack(sdk.ErrForbidden)
			}

			proj, err := project.Load(ctx, api.mustDB(), pKey)
			if err != nil {
				return err
			}

			wr, err := workflow_v2.LoadRunByProjectKeyAndID(ctx, api.mustDB(), proj.Key, workflowRunID)
			if err != nil {
				return err
			}

			attemptS := FormString(req, "attempt")

			attempt := wr.RunAttempt
			if attemptS != "" {
				attempt, err = strconv.ParseInt(attemptS, 10, 64)
				if err != nil {
					return err
				}
			}

			var runJobs []sdk.V2WorkflowRunJob
			if sdk.IsValidUUID(jobIdentifier) {
				runJob, err := workflow_v2.LoadRunJobByRunIDAndID(ctx, api.mustDB(), wr.ID, jobIdentifier)
				if err != nil {
					return err
				}
				runJobs = []sdk.V2WorkflowRunJob{*runJob}
			} else {
				runJobs, err = workflow_v2.LoadRunJobsByJobID(ctx, api.mustDB(), wr.ID, jobIdentifier, attempt)
				if err != nil {
					return err
				}
			}

			tx, err := api.mustDB().Begin()
			if err != nil {
				return sdk.WithStack(err)
			}
			defer tx.Rollback() // nolint

			for i := range runJobs {
				rj := &runJobs[i]
				if rj.Status.IsTerminated() {
					continue
				}
				rj.Status = sdk.V2WorkflowRunJobStatusStopped
				now := time.Now()
				rj.Ended = &now

				for k, ss := range rj.StepsStatus {
					if !ss.Conclusion.IsTerminated() {
						ss.Conclusion = sdk.V2WorkflowRunJobStatusStopped
						ss.Ended = time.Now()
						rj.StepsStatus[k] = ss
					}
				}

				if err := workflow_v2.UpdateJobRun(ctx, tx, &runJobs[i]); err != nil {
					return err
				}
			}

			if err := tx.Commit(); err != nil {
				return sdk.WithStack(err)
			}

			for i := range runJobs {
				rj := runJobs[i]
				event_v2.PublishRunJobEvent(ctx, api.Cache, sdk.EventRunJobEnded, *wr, rj)
				api.manageEndConcurrency(rj.ProjectKey, rj.VCSServer, rj.Repository, rj.WorkflowName, rj.WorkflowRunID, rj.ID, rj.Concurrency)
			}

			initiator := sdk.V2Initiator{
				UserID:         u.AuthConsumerUser.AuthentifiedUserID,
				IsAdminWithMFA: isAdmin(ctx),
			}
			usr, err := user.LoadByID(ctx, api.mustDB(), u.AuthConsumerUser.AuthentifiedUserID, user.LoadOptions.WithContacts)
			if err != nil {
				return sdk.WithStack(err)
			}
			initiator.User = usr.Initiator()

			api.EnqueueWorkflowRun(ctx, wr.ID, initiator, wr.WorkflowName, wr.RunNumber)
			return nil
		}
}

func (api *API) getWorkflowRunJobLogsLinksV2Handler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.projectRead),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			pKey := vars["projectKey"]
			workflowRunID := vars["workflowRunID"]
			jobRunID := vars["jobRunID"]

			u := getUserConsumer(ctx)
			if u == nil {
				return sdk.WithStack(sdk.ErrForbidden)
			}

			proj, err := project.Load(ctx, api.mustDB(), pKey)
			if err != nil {
				return err
			}

			wr, err := workflow_v2.LoadRunByProjectKeyAndID(ctx, api.mustDB(), proj.Key, workflowRunID)
			if err != nil {
				return err
			}

			runJob, err := workflow_v2.LoadRunJobByRunIDAndID(ctx, api.mustDB(), wr.ID, jobRunID)
			if err != nil {
				return err
			}

			// Prepare common apiRef data
			apiRef := sdk.CDNLogAPIRefV2{
				ProjectKey:   proj.Key,
				WorkflowName: wr.WorkflowName,
				RunID:        wr.ID,
				RunJobName:   runJob.JobID,
				RunJobID:     runJob.ID,
				RunNumber:    runJob.RunNumber,
				RunAttempt:   runJob.RunAttempt,
			}

			refs := make([]sdk.CDNLogAPIRefV2, 0)

			// Foreach step create a ref if a step status exists
			for i, s := range runJob.Job.Steps {
				stepName := sdk.GetJobStepName(s.ID, i)
				if _, ok := runJob.StepsStatus[stepName]; ok {
					ref := apiRef
					ref.StepName = stepName
					ref.StepOrder = int64(i)
					ref.ItemType = sdk.CDNTypeItemJobStepLog
					refs = append(refs, ref)
				}
			}

			// Foreach step create a ref if a post step status exists
			for i := len(runJob.Job.Steps) - 1; i >= 0; i-- {
				stepName := sdk.GetJobStepName(runJob.Job.Steps[i].ID, i)
				if _, ok := runJob.StepsStatus["Post-"+stepName]; ok {
					ref := apiRef
					ref.StepName = "Post-" + stepName
					ref.StepOrder = int64(len(refs))
					ref.ItemType = sdk.CDNTypeItemJobStepLog
					refs = append(refs, ref)
				}
			}

			// Convert refs to link data list
			datas := make([]sdk.CDNLogLink, 0, len(refs))
			for _, r := range refs {
				apiRefHashU, err := hashstructure.Hash(r, nil)
				if err != nil {
					return sdk.WithStack(err)
				}
				apiRefHash := strconv.FormatUint(apiRefHashU, 10)
				datas = append(datas, sdk.CDNLogLink{
					APIRef:   apiRefHash,
					ItemType: r.ItemType,
				})
			}

			httpURL, err := services.GetCDNPublicHTTPAdress(ctx, api.mustDB())
			if err != nil {
				return err
			}

			return service.WriteJSON(w, sdk.CDNLogLinks{
				CDNURL: httpURL,
				Data:   datas,
			}, http.StatusOK)
		}
}

func (api *API) getWorkflowRunJobServiceLogsLinkV2Handler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.projectRead),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			pKey := vars["projectKey"]
			workflowRunID := vars["workflowRunID"]
			jobRunID := vars["jobRunID"]
			serviceName := vars["serviceName"]

			u := getUserConsumer(ctx)
			if u == nil {
				return sdk.WithStack(sdk.ErrForbidden)
			}

			proj, err := project.Load(ctx, api.mustDB(), pKey)
			if err != nil {
				return err
			}

			wr, err := workflow_v2.LoadRunByProjectKeyAndID(ctx, api.mustDB(), proj.Key, workflowRunID)
			if err != nil {
				return err
			}

			runJob, err := workflow_v2.LoadRunJobByRunIDAndID(ctx, api.mustDB(), wr.ID, jobRunID)
			if err != nil {
				return err
			}

			var found bool
			for name := range runJob.Job.Services {
				if serviceName == name {
					found = true
					break
				}
			}
			if !found {
				return sdk.NewErrorFrom(sdk.ErrNotFound, "no service found for job with given name %q", serviceName)
			}

			apiRefHashU, err := hashstructure.Hash(sdk.CDNLogAPIRefV2{
				ProjectKey:   proj.Key,
				WorkflowName: wr.WorkflowName,
				RunID:        wr.ID,
				RunJobName:   runJob.JobID,
				RunJobID:     runJob.ID,
				RunNumber:    runJob.RunNumber,
				RunAttempt:   runJob.RunAttempt,
				ItemType:     sdk.CDNTypeItemServiceLogV2,
				ServiceName:  serviceName,
			}, nil)
			if err != nil {
				return sdk.WithStack(err)
			}

			return service.WriteJSON(w, sdk.CDNLogLink{
				APIRef:   strconv.FormatUint(apiRefHashU, 10),
				ItemType: sdk.CDNTypeItemServiceLogV2,
			}, http.StatusOK)
		}
}

func (api *API) getWorkflowRunInfoV2Handler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.projectRead),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			pKey := vars["projectKey"]
			workflowRunID := vars["workflowRunID"]

			u := getUserConsumer(ctx)
			if u == nil {
				return sdk.WithStack(sdk.ErrForbidden)
			}

			proj, err := project.Load(ctx, api.mustDB(), pKey)
			if err != nil {
				return err
			}

			wr, err := workflow_v2.LoadRunByProjectKeyAndID(ctx, api.mustDB(), proj.Key, workflowRunID)
			if err != nil {
				return err
			}

			infos, err := workflow_v2.LoadRunInfosByRunID(ctx, api.mustDB(), wr.ID)
			if err != nil {
				return err
			}
			return service.WriteJSON(w, infos, http.StatusOK)
		}
}

func (api *API) getWorkflowRunV2Handler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.projectRead),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			pKey := vars["projectKey"]
			workflowRunID := vars["workflowRunID"]

			proj, err := project.Load(ctx, api.mustDB(), pKey)
			if err != nil {
				return err
			}

			wr, err := workflow_v2.LoadRunByProjectKeyAndID(ctx, api.mustDB(), proj.Key, workflowRunID)
			if err != nil {
				return err
			}

			return service.WriteJSON(w, wr, http.StatusOK)
		}
}

func (api *API) deleteWorkflowRunV2Handler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.projectManage),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			pKey := vars["projectKey"]
			workflowRunID := vars["workflowRunID"]

			proj, err := project.Load(ctx, api.mustDB(), pKey)
			if err != nil {
				return err
			}

			wr, err := workflow_v2.LoadRunByProjectKeyAndID(ctx, api.mustDB(), proj.Key, workflowRunID)
			if err != nil {
				return err
			}

			if err := purge.RemoveWorkflowRunV2(ctx, api.mustDB(), wr.ID, api.GoRoutines); err != nil {
				return err
			}

			return service.WriteJSON(w, wr, http.StatusOK)
		}
}

func (api *API) getWorkflowRunsFiltersV2Handler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.projectRead),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			pKey := vars["projectKey"]

			consumer := getUserConsumer(ctx)

			proj, err := project.Load(ctx, api.mustDB(), pKey)
			if err != nil {
				return err
			}

			actors, err := workflow_v2.LoadRunsActors(ctx, api.mustDB(), proj.Key)
			if err != nil {
				return err
			}

			authors, err := workflow_v2.LoadRunsAuthors(ctx, api.mustDB(), proj.Key)
			if err != nil {
				return err
			}

			workflowNames, err := workflow_v2.LoadRunsWorkflowNames(ctx, api.mustDB(), proj.Key)
			if err != nil {
				return err
			}

			workflowRefs, err := workflow_v2.LoadRunsWorkflowRefs(ctx, api.mustDB(), proj.Key)
			if err != nil {
				return err
			}

			refs, err := workflow_v2.LoadRunsGitRefs(ctx, api.mustDB(), proj.Key)
			if err != nil {
				return err
			}

			repositories, err := workflow_v2.LoadRunsGitRepositories(ctx, api.mustDB(), proj.Key)
			if err != nil {
				return err
			}

			workflowRepositories, err := workflow_v2.LoadRunsWorkflowRepositories(ctx, api.mustDB(), proj.Key)
			if err != nil {
				return err
			}

			templates, err := workflow_v2.LoadRunsTemplates(ctx, api.mustDB(), proj.Key)
			if err != nil {
				return err
			}

			annotations, err := workflow_v2.LoadRunsAnnotations(ctx, api.mustDB(), proj.Key)
			if err != nil {
				return err
			}

			filters := []sdk.SearchFilter{
				{
					Key:     "actor",
					Options: actors,
					Example: consumer.GetUsername(),
				},
				{
					Key:     "author",
					Options: authors,
					Example: consumer.GetUsername(),
				},
				{
					Key:     "workflow",
					Options: workflowNames,
					Example: "vcs_server/repository/workflow-name",
				},
				{
					Key:     "ref",
					Options: refs,
					Example: "ref/heads/main",
				},
				{
					Key:     "workflow_ref",
					Options: workflowRefs,
					Example: "ref/heads/main",
				},
				{
					Key:     "status",
					Options: []string{sdk.StatusFail, sdk.StatusSuccess, sdk.StatusBuilding, sdk.StatusStopped},
					Example: "Success, Failure, etc.",
				},
				{
					Key:     "repository",
					Options: repositories,
					Example: "vcs_server/repository",
				},
				{
					Key:     "workflow_repository",
					Options: workflowRepositories,
					Example: "vcs_server/repository",
				},
				{
					Key:     "template",
					Options: templates,
					Example: "vcs_server/repository/template-name",
				},
			}

			for _, x := range annotations {
				filters = append(filters, sdk.SearchFilter{
					Key:     x.Key,
					Options: sdk.Unique(x.Values),
					Example: "Annotation value.",
				})
			}

			return service.WriteJSON(w, filters, http.StatusOK)
		}
}

func parseWorkflowRunsSearchV2Query(query url.Values) (workflow_v2.SearchRunsFilters, uint, uint, string) {
	var filters workflow_v2.SearchRunsFilters
	var offset, limit uint = 0, 10
	var sort string

	for k, v := range query {
		switch k {
		case "workflow":
			filters.Workflows = v
		case "actor":
			filters.Actors = v
		case "author":
			filters.Authors = v
		case "status":
			filters.Status = v
		case "ref":
			filters.Refs = v
		case "workflow_ref":
			filters.WorkflowRefs = v
		case "repository":
			filters.Repositories = v
		case "workflow_repository":
			filters.WorkflowRepositories = v
		case "commit":
			filters.Commits = v
		case "template":
			filters.Templates = v
		case "query":
			filters.Query = strings.Join(v, " ")
		case "offset":
			value, _ := strconv.ParseUint(v[0], 10, 0)
			offset = uint(value)
		case "limit":
			value, _ := strconv.ParseUint(v[0], 10, 0)
			limit = uint(value)
		case "sort":
			sort = v[0]
		default:
			for i := range v {
				filters.Annotations = append(filters.Annotations, k+":"+v[i])
			}
		}
	}

	filters.Lower()

	if limit > 100 {
		limit = 100
	}

	return filters, offset, limit, sort
}

func (api *API) getWorkflowRunsSearchAllProjectV2Handler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.isAdmin),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			filters, offset, limit, sort := parseWorkflowRunsSearchV2Query(req.URL.Query())

			count, err := workflow_v2.CountAllRuns(ctx, api.mustDB(), filters)
			if err != nil {
				return sdk.WrapError(err, "unable to count all runs")
			}
			if count == 0 {
				return service.WriteJSON(w, []sdk.V2WorkflowRun{}, http.StatusOK)
			}

			runs, err := workflow_v2.SearchAllRuns(ctx, api.mustDB(), filters, offset, limit, sort)
			if err != nil {
				return sdk.WrapError(err, "unable to search all runs")
			}

			w.Header().Add("X-Total-Count", fmt.Sprintf("%d", count))

			return writeRunsJSON(w, req, runs)
		}
}

// Runs are returned without the definition they ran when the caller asked for the summary media
// type, see sdk.ContentTypeWorkflowRunSummary.
func writeRunsJSON(w http.ResponseWriter, req *http.Request, runs []sdk.V2WorkflowRun) error {
	if service.Accepts(req, sdk.ContentTypeWorkflowRunSummary) {
		for i := range runs {
			runs[i].WorkflowData = sdk.V2WorkflowRunData{}
		}
	}
	return service.WriteJSON(w, runs, http.StatusOK)
}

func (api *API) getWorkflowRunsSearchV2Handler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.projectRead),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			pKey := vars["projectKey"]

			filters, offset, limit, sort := parseWorkflowRunsSearchV2Query(req.URL.Query())

			proj, err := project.Load(ctx, api.mustDB(), pKey)
			if err != nil {
				return err
			}

			count, err := workflow_v2.CountRuns(ctx, api.mustDB(), proj.Key, filters)
			if err != nil {
				return sdk.WrapError(err, "unable to count runs")
			}

			runs, err := workflow_v2.SearchRuns(ctx, api.mustDB(), proj.Key, filters, offset, limit, sort)
			if err != nil {
				return sdk.WrapError(err, "unable to search runs")
			}

			w.Header().Add("X-Total-Count", fmt.Sprintf("%d", count))

			return writeRunsJSON(w, req, runs)
		}
}

func (api *API) postStopWorkflowRunHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.workflowTrigger),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			pKey := vars["projectKey"]
			workflowRunID := vars["workflowRunID"]

			u := getUserConsumer(ctx)
			if u == nil {
				return sdk.WithStack(sdk.ErrForbidden)
			}

			proj, err := project.Load(ctx, api.mustDB(), pKey)
			if err != nil {
				return err
			}

			wr, err := workflow_v2.LoadRunByProjectKeyAndID(ctx, api.mustDB(), proj.Key, workflowRunID)
			if err != nil {
				return err
			}
			api.EnqueueWorkflowRunWithStatus(ctx, wr.ID, sdk.V2Initiator{UserID: u.AuthConsumerUser.AuthentifiedUserID, User: u.AuthConsumerUser.AuthentifiedUser.Initiator()}, wr.WorkflowName, wr.RunNumber, sdk.V2WorkflowRunStatusStopped)
			return nil
		}
}

func (api *API) postWorkflowRunFromHookV2Handler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.isHookService),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			pKey := vars["projectKey"]
			vcsIdentifier, err := url.PathUnescape(vars["vcsIdentifier"])
			if err != nil {
				return sdk.NewError(sdk.ErrWrongRequest, err)
			}
			repositoryIdentifier, err := url.PathUnescape(vars["repositoryIdentifier"])
			if err != nil {
				return sdk.WithStack(err)
			}
			workflowName := vars["workflow"]

			var runRequest sdk.V2WorkflowRunHookRequest
			if err := service.UnmarshalRequest(ctx, req, &runRequest); err != nil {
				return err
			}
			log.Debug(ctx, "postWorkflowRunFromHookV2Handler - Run Request initiator: %+v", runRequest.Initiator)

			ctx = context.WithValue(ctx, cdslog.HookEventID, runRequest.HookEventID)

			proj, err := project.Load(ctx, api.mustDB(), pKey)
			if err != nil {
				return err
			}

			vcsProject, err := api.getVCSByIdentifier(ctx, pKey, vcsIdentifier)
			if err != nil {
				return err
			}

			repo, err := api.getRepositoryByIdentifier(ctx, vcsProject.ID, repositoryIdentifier)
			if err != nil {
				return err
			}

			ref, commit, err := api.getEntityRefFromQueryParams(ctx, req, pKey, vcsProject.Name, repo.Name)
			if err != nil {
				return err
			}
			if commit == "HEAD" && strings.HasPrefix(ref, sdk.GitRefTagPrefix) {
				client, err := repositoriesmanager.AuthorizedClient(ctx, api.mustDB(), api.Cache, proj.Key, vcsProject.Name)
				if err != nil {
					return err
				}
				if strings.HasPrefix(ref, sdk.GitRefTagPrefix) {
					tag, err := client.Tag(ctx, repo.Name, strings.TrimPrefix(ref, sdk.GitRefTagPrefix))
					if err != nil {
						return err
					}
					commit = tag.Hash
				}
			}

			var workflowEntity *sdk.Entity
			if commit == "HEAD" {
				// Keep the log to identify non migrated workflow entities
				log.Info(ctx, "entity %s loaded with commit HEAD from repository %s", workflowName, repo.ID)
				workflowEntity, err = entity.LoadHeadEntityByRefTypeName(ctx, api.mustDB(), repo.ID, ref, sdk.EntityTypeWorkflow, workflowName)
				if err != nil {
					return sdk.NewErrorFrom(err, "unable to get workflow %s for ref %s and commit %s", workflowName, ref, commit)
				}
			} else {
				workflowEntity, err = entity.LoadByRefTypeNameCommit(ctx, api.mustDB(), repo.ID, ref, sdk.EntityTypeWorkflow, workflowName, commit)
				if err != nil {
					return sdk.NewErrorFrom(err, "unable to get workflow %s for ref %s and commit %s", workflowName, ref, commit)
				}
			}

			var wk sdk.V2Workflow
			if err := yaml.Unmarshal([]byte(workflowEntity.Data), &wk); err != nil {
				return err
			}

			log.Debug(ctx, "postWorkflowRunFromHookV2Handler - workflowEntity: entity_id: %s name: %s owner: %+v", workflowEntity.ID, workflowEntity.Name, workflowEntity.Initiator)
			log.Debug(ctx, "postWorkflowRunFromHookV2Handler - wk.Repository: %+v", wk.Repository)

			if wk.Repository != nil && wk.Repository.InsecureSkipSignatureVerify {
				// Use entity owner as user fallback
				if workflowEntity.Initiator.IsUnknown() {
					return sdk.NewErrorFrom(sdk.ErrForbidden, "unknown workflow owner. Please analyse your repository.")
				}
				runRequest.Initiator = workflowEntity.Initiator
			}
			if runRequest.Initiator.IsUnknown() {
				return sdk.NewErrorFrom(sdk.ErrForbidden, "unknown user")
			}

			var (
				theOneWhoTriggers = runRequest.Initiator
				hasRole           bool
			)

			log.Debug(ctx, "theOneWhoTriggers = %+v", theOneWhoTriggers)

			if !theOneWhoTriggers.IsUser() {
				hasRole, err = rbac.HasRoleOnWorkflowAndVCSUsername(ctx, api.mustDB(), sdk.WorkflowRoleTrigger, sdk.RBACVCSUser{VCSServer: runRequest.Initiator.VCS, VCSUsername: runRequest.Initiator.VCSUsername}, proj.Key, vcsProject.Name, repo.Name, wk.Name)
				if err != nil {
					return err
				}
			} else {
				log.Debug(ctx, "Loading initiator user %s", runRequest.Initiator.UserID)
				u, err := user.LoadByID(ctx, api.mustDB(), runRequest.Initiator.UserID, user.LoadOptions.WithContacts)
				if err != nil {
					return err
				}
				theOneWhoTriggers.User = u.Initiator()
				hasRole, err = rbac.HasRoleOnWorkflowAndUserID(ctx, api.mustDB(), sdk.WorkflowRoleTrigger, u.ID, proj.Key, vcsProject.Name, repo.Name, wk.Name)
				if err != nil {
					return err
				}
				if !hasRole {
					log.Debug(ctx, "user %s doesn't have role", u.ID)
				}
			}

			if theOneWhoTriggers.IsUser() && !hasRole && theOneWhoTriggers.IsAdminWithMFA && theOneWhoTriggers.User.Ring == sdk.UserRingAdmin {
				hasRole = true
				trackSudo(ctx, w)
			}
			if !hasRole {
				return sdk.NewErrorFrom(sdk.ErrForbidden, "user %s has no right to trigger this workflow", theOneWhoTriggers.Username())
			}

			originVCS, originRepo := workflowOriginRepository(wk, vcsProject.Name, repo.Name)
			if runRequest.TargetRepository != "" && runRequest.TargetRepository != originRepo {
				if err := api.checkForkRepository(ctx, proj.Key, originVCS, originRepo, runRequest.TargetRepository); err != nil {
					return err
				}

				// Running a fork's code is sensitive: keep a dedicated field to monitor it
				ctx = context.WithValue(ctx, cdslog.Project, proj.Key)
				ctx = context.WithValue(ctx, cdslog.VCSServer, originVCS)
				ctx = context.WithValue(ctx, cdslog.Repository, originRepo)
				ctx = context.WithValue(ctx, cdslog.Workflow, wk.Name)
				ctx = context.WithValue(ctx, cdslog.ForkRepository, runRequest.TargetRepository)
				log.Info(ctx, "workflow %s/%s/%s/%s triggered by %s on fork %s (ref %q, sha %q)", proj.Key, vcsProject.Name, repo.Name, wk.Name,
					theOneWhoTriggers.Username(), runRequest.TargetRepository, runRequest.Ref, runRequest.Sha)

				if wk.Repository == nil {
					wk.Repository = &sdk.WorkflowRepository{}
				}
				wk.Repository.VCSServer = originVCS
				wk.Repository.Name = runRequest.TargetRepository
			}

			wr, err := api.startWorkflowV2(ctx, *proj, *vcsProject, *repo, originRepo, *workflowEntity, wk, runRequest, *theOneWhoTriggers)
			if err != nil {
				return err
			}
			return service.WriteJSON(w, wr, http.StatusOK)
		}
}

// workflowOriginRepository returns the repository whose code the workflow runs: the one it declares, else its own.
func workflowOriginRepository(wk sdk.V2Workflow, vcsName, repoName string) (string, string) {
	if wk.Repository != nil && wk.Repository.Name != "" {
		return wk.Repository.VCSServer, wk.Repository.Name
	}
	return vcsName, repoName
}

// checkForkRepository checks with a single repository lookup, not a listing of all forks, that fork is a direct
// fork of originRepo.
func (api *API) checkForkRepository(ctx context.Context, projKey, originVCS, originRepo, fork string) error {
	client, err := repositoriesmanager.AuthorizedClient(ctx, api.mustDB(), api.Cache, projKey, originVCS)
	if err != nil {
		return err
	}
	forkRepo, err := client.RepoByFullname(ctx, fork)
	if err != nil {
		if sdk.ErrorIs(err, sdk.ErrNotFound) {
			return sdk.NewErrorFrom(sdk.ErrWrongRequest, "fork %s not found", fork)
		}
		return err
	}
	if !strings.EqualFold(forkRepo.Parent, originRepo) {
		return sdk.NewErrorFrom(sdk.ErrWrongRequest, "%s is not a fork of %s", fork, originRepo)
	}
	return nil
}

func (api *API) postStartJobWorkflowRunHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.workflowTrigger),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			pKey := vars["projectKey"]
			workflowRunID := vars["workflowRunID"]

			u := getUserConsumer(ctx)
			if u == nil {
				return sdk.WithStack(sdk.ErrForbidden)
			}

			proj, err := project.Load(ctx, api.mustDB(), pKey)
			if err != nil {
				return err
			}

			wr, err := workflow_v2.LoadRunByProjectKeyAndID(ctx, api.mustDB(), proj.Key, workflowRunID)
			if err != nil {
				return err
			}

			if !wr.Status.IsTerminated() {
				return sdk.NewErrorFrom(sdk.ErrWrongRequest, "unable to start jobs on a running workflow")
			}

			var jobsRequest sdk.V2WorkflowRunTriggerJobsRequest
			if err := service.UnmarshalRequest(ctx, req, &jobsRequest); err != nil {
				return err
			}
			if len(jobsRequest.JobInputs) == 0 {
				return sdk.NewErrorFrom(sdk.ErrInvalidData, "no job provided")
			}

			runJobs, err := workflow_v2.LoadRunJobsByRunID(ctx, api.mustDB(), wr.ID, wr.RunAttempt)
			if err != nil {
				return err
			}

			runJobsMap := make(map[string]sdk.V2WorkflowRunJob)
			for _, rj := range runJobs {
				runJobsMap[rj.ID] = rj
			}

			// Resolve each key in JobInputs.
			// - UUID key  → restart that single run job, ignore gate inputs (reuse previous event inputs).
			// - job_id key → restart all run jobs with that JobID (all matrix variants), apply gate inputs.
			runJobToRestart := make(map[string]sdk.V2WorkflowRunJob)

			for key := range jobsRequest.JobInputs {
				if sdk.IsValidUUID(key) {
					// Key is a run-job UUID: restart only that specific run job.
					rj, ok := runJobsMap[key]
					if !ok || !rj.Status.IsTerminated() {
						return sdk.NewErrorFrom(sdk.ErrInvalidData, "run job %q not found or not terminated", key)
					}
					runJobToRestart[rj.ID] = rj
				} else {
					// Key is a job_id (workflow definition name): restart all matching run jobs
					// (includes every matrix variant).
					for _, rj := range runJobs {
						if rj.JobID == key && rj.Status.IsTerminated() {
							runJobToRestart[rj.ID] = rj
						}
					}
				}
			}
			if len(runJobToRestart) == 0 {
				return sdk.NewErrorFrom(sdk.ErrInvalidData, "unable to find job that can be restarted")
			}

			runJobsToKeep := workflow_v2.RetrieveJobToKeep(ctx, wr.WorkflowData.Workflow, runJobsMap, runJobToRestart)

			startJobs := make([]string, 0)

			// Validate inputs and build run-job events.
			for key := range jobsRequest.JobInputs {

				// Skip jobs that ended up in the "keep" set (ancestor constraints).
				var skipJob bool
				for _, rj := range runJobsToKeep {
					if sdk.IsValidUUID(key) {
						if rj.ID == key {
							skipJob = true
							break
						}
					} else {
						if rj.JobID == key {
							skipJob = true
							break
						}
					}
				}
				if skipJob {
					continue
				}

				var inputs map[string]interface{}
				if sdk.IsValidUUID(key) {
					// UUID-identified job: ignore request gate inputs.
					// Reuse inputs from the previous run job.
					inputs = runJobsMap[key].GateInputs
				} else {
					// job_id-identified job: validate and apply gate inputs from the request.
					inputs = jobsRequest.JobInputs[key]
					if inputs == nil {
						inputs = make(map[string]interface{})
					}
					// Only validate gate inputs when the job actually defines a gate.
					jobDef := wr.WorkflowData.Workflow.Jobs[key]
					if jobDef.Gate != "" {
						if err := sdk.CheckJobInputWithGate(wr.WorkflowData.Workflow, key, inputs); err != nil {
							return err
						}
						sdk.MergeGateDefaultInputs(wr.WorkflowData.Workflow.Gates[jobDef.Gate], inputs)
					}
				}
				if inputs == nil {
					inputs = make(map[string]interface{})
				}
				inputs["manual"] = true

				jobID := key
				if sdk.IsValidUUID(key) {
					jobID = runJobsMap[key].JobID
				}

				// Add run job event
				wr.RunJobEvent = append(wr.RunJobEvent, sdk.V2WorkflowRunJobEvent{
					JobID:      jobID,
					Inputs:     inputs,
					UserID:     u.AuthConsumerUser.AuthentifiedUserID,
					Username:   u.GetUsername(),
					RunAttempt: wr.RunAttempt + 1,
				})
				startJobs = append(startJobs, jobID)
			}

			tx, err := api.mustDB().Begin()
			if err != nil {
				return sdk.WithStack(err)
			}
			defer tx.Rollback() // nolint

			if err := api.restartWorkflowRun(ctx, tx, wr, runJobsToKeep); err != nil {
				return err
			}

			runInfo := sdk.V2WorkflowRunInfo{
				WorkflowRunID: wr.ID,
				IssuedAt:      time.Now(),
				Level:         sdk.WorkflowRunInfoLevelInfo,
				Message:       fmt.Sprintf("%s starts jobs: %v", u.GetFullname(), startJobs),
			}
			if err := workflow_v2.InsertRunInfo(ctx, tx, &runInfo); err != nil {
				return err
			}

			if err := tx.Commit(); err != nil {
				return sdk.WithStack(err)
			}

			runJobIds := make([]string, 0, len(runJobs))
			for _, rj := range runJobs {
				runJobIds = append(runJobIds, rj.ID)
			}

			runResults, err := workflow_v2.LoadRunResultsByRunIDAttempt(ctx, api.mustDB(), wr.ID, runJobIds, wr.RunAttempt)
			if err != nil {
				log.ErrorWithStackTrace(ctx, err)
			}

			initiator := sdk.V2Initiator{
				UserID:         u.AuthConsumerUser.AuthentifiedUserID,
				IsAdminWithMFA: isAdmin(ctx),
			}
			usr, err := user.LoadByID(ctx, api.mustDB(), u.AuthConsumerUser.AuthentifiedUserID, user.LoadOptions.WithContacts)
			if err != nil {
				return sdk.WithStack(err)
			}
			initiator.User = usr.Initiator()

			event_v2.PublishRunEvent(ctx, api.Cache, sdk.EventRunRestart, *wr, runJobsMap, runResults, &initiator)

			// Then continue the workflow
			api.EnqueueWorkflowRun(ctx, wr.ID, initiator, wr.WorkflowName, wr.RunNumber)
			return service.WriteJSON(w, wr, http.StatusOK)
		}
}

func (api *API) postRestartWorkflowRunHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.workflowTrigger),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			pKey := vars["projectKey"]
			workflowRunID := vars["workflowRunID"]

			u := getUserConsumer(ctx)
			if u == nil {
				return sdk.WithStack(sdk.ErrForbidden)
			}

			proj, err := project.Load(ctx, api.mustDB(), pKey)
			if err != nil {
				return err
			}

			wr, err := workflow_v2.LoadRunByProjectKeyAndID(ctx, api.mustDB(), proj.Key, workflowRunID)
			if err != nil {
				return err
			}

			if !wr.Status.IsTerminated() {
				return sdk.NewErrorFrom(sdk.ErrWrongRequest, "unable to rerun a running workflow")
			}

			runJobs, err := workflow_v2.LoadRunJobsByRunID(ctx, api.mustDB(), wr.ID, wr.RunAttempt)
			if err != nil {
				return err
			}

			runJobsMap := make(map[string]sdk.V2WorkflowRunJob)
			failedRunJob := make(map[string]sdk.V2WorkflowRunJob)
			for _, rj := range runJobs {
				runJobsMap[rj.ID] = rj
				if rj.Status == sdk.V2WorkflowRunJobStatusFail || rj.Status == sdk.V2WorkflowRunJobStatusStopped {
					failedRunJob[rj.ID] = rj
				}
			}
			if len(failedRunJob) == 0 {
				return sdk.NewErrorFrom(sdk.ErrInvalidData, "workflow doesn't contains failed or stopped jobs")
			}

			runJobsToKeep := workflow_v2.RetrieveJobToKeep(ctx, wr.WorkflowData.Workflow, runJobsMap, failedRunJob)

			// Only retrieve parent failed job to restart
			runJobToRestart := make(map[string]sdk.V2WorkflowRunJob)
			for _, rj := range failedRunJob {
				if _, has := runJobsToKeep[rj.JobID]; has {
					continue
				}

				// Retrieve parents
				parentJobs := sdk.WorkflowJobParents(wr.WorkflowData.Workflow, rj.JobID)
				// Check if there is a parent in the failed job list
				keepJob := true
				for _, rjParent := range failedRunJob {
					if rjParent.JobID == rj.JobID {
						continue
					}
					if slices.Contains(parentJobs, rjParent.JobID) {
						keepJob = false
						break
					}
				}
				if keepJob {
					runJobToRestart[rj.JobID] = rj
				}
			}

			tx, err := api.mustDB().Begin()
			if err != nil {
				return sdk.WithStack(err)
			}
			defer tx.Rollback() // nolint

			if err := api.restartWorkflowRun(ctx, tx, wr, runJobsToKeep); err != nil {
				return err
			}

			runInfo := sdk.V2WorkflowRunInfo{
				WorkflowRunID: wr.ID,
				IssuedAt:      time.Now(),
				Level:         sdk.WorkflowRunInfoLevelInfo,
				Message:       u.GetFullname() + " restarted all failed and stopped jobs",
			}
			if err := workflow_v2.InsertRunInfo(ctx, tx, &runInfo); err != nil {
				return err
			}

			// For each job to restart that has a gate, reuse the previous GateInputs as-is
			// (they are already complete) and just ensure manual=true.
			updateRun := false
			for _, rj := range runJobToRestart {
				if rj.Job.Gate != "" {
					updateRun = true
					inputs := make(map[string]interface{})
					for k, v := range rj.GateInputs {
						inputs[k] = v
					}
					inputs["manual"] = true
					runJobEvent := sdk.V2WorkflowRunJobEvent{
						Inputs:     inputs,
						UserID:     u.AuthConsumerUser.AuthentifiedUserID,
						Username:   u.GetUsername(),
						JobID:      rj.JobID,
						RunAttempt: wr.RunAttempt,
					}
					wr.RunJobEvent = append(wr.RunJobEvent, runJobEvent)
				}
			}
			if updateRun {
				if err := workflow_v2.UpdateRun(ctx, tx, wr); err != nil {
					return err
				}
			}

			if err := tx.Commit(); err != nil {
				return sdk.WithStack(err)
			}

			runJobIds := make([]string, 0, len(runJobs))
			for _, rj := range runJobs {
				runJobIds = append(runJobIds, rj.ID)
			}

			runResults, err := workflow_v2.LoadRunResultsByRunIDAttempt(ctx, api.mustDB(), wr.ID, runJobIds, wr.RunAttempt)
			if err != nil {
				log.ErrorWithStackTrace(ctx, err)
			}

			initiator := sdk.V2Initiator{
				UserID:         u.AuthConsumerUser.AuthentifiedUserID,
				IsAdminWithMFA: isAdmin(ctx),
			}
			usr, err := user.LoadByID(ctx, api.mustDB(), u.AuthConsumerUser.AuthentifiedUserID, user.LoadOptions.WithContacts)
			if err != nil {
				return sdk.WithStack(err)
			}
			initiator.User = usr.Initiator()

			event_v2.PublishRunEvent(ctx, api.Cache, sdk.EventRunRestart, *wr, runJobsMap, runResults, &initiator)

			// Then continue the workflow
			api.EnqueueWorkflowRun(ctx, wr.ID, initiator, wr.WorkflowName, wr.RunNumber)
			return service.WriteJSON(w, wr, http.StatusOK)
		}
}

func (api *API) restartWorkflowRun(ctx context.Context, tx gorpmapper.SqlExecutorWithTx, wr *sdk.V2WorkflowRun, runJobsToKeep map[string]sdk.V2WorkflowRunJob) error {
	wr.RunAttempt++
	wr.Status = sdk.V2WorkflowRunStatusBuilding
	wr.Contexts.CDS.RunAttempt = wr.RunAttempt

	srvs, err := services.LoadAllByType(ctx, tx, sdk.TypeCDN)
	if err != nil {
		return err
	}

	wg := new(sync.WaitGroup)
	chanErr := make(chan error, len(runJobsToKeep))

	// Duplicate runJob to keep
	for _, rj := range runJobsToKeep {
		duplicatedRJ := rj
		duplicatedRJ.ID = ""
		duplicatedRJ.RunAttempt = wr.RunAttempt
		if duplicatedRJ.OriginRunJobID == "" {
			duplicatedRJ.OriginRunJobID = rj.ID
		}
		if err := workflow_v2.InsertRunJob(ctx, tx, &duplicatedRJ); err != nil {
			return err
		}

		infos, err := workflow_v2.LoadRunJobInfosByRunJobID(ctx, tx, rj.ID)
		if err != nil {
			return err
		}
		for _, i := range infos {
			i.WorkflowRunJobID = duplicatedRJ.ID
			if err := workflow_v2.InsertRunJobInfo(ctx, tx, &i); err != nil {
				return err
			}
		}

		runResults, err := workflow_v2.LoadRunResultsByRunJobID(ctx, tx, rj.ID)
		if err != nil {
			return err
		}
		for _, r := range runResults {
			duplicatedRunResult := r
			duplicatedRunResult.ID = sdk.UUID()
			duplicatedRunResult.WorkflowRunJobID = duplicatedRJ.ID
			duplicatedRunResult.RunAttempt = duplicatedRJ.RunAttempt
			if err := workflow_v2.InsertRunResult(ctx, tx, &duplicatedRunResult); err != nil {
				return err
			}
		}

		wg.Add(1)
		api.GoRoutines.Exec(ctx, "CDNDuplicateItem-"+rj.ID, func(ctx context.Context) {
			defer wg.Done()
			req := sdk.CDNDuplicateItemRequest{FromJob: rj.ID, ToJob: duplicatedRJ.ID}
			_, code, err := services.NewClient(srvs).DoJSONRequest(ctx, http.MethodPost, "/item/duplicate", req, nil)
			if err != nil || code >= 400 {
				log.ErrorWithStackTrace(ctx, err)
				chanErr <- fmt.Errorf("unable to duplicate cdn item for runjob %s. Code result %d: %v", rj.ID, code, err)
			}
		})
	}
	wg.Wait()
	close(chanErr)

	for err := range chanErr {
		if err != nil {
			return err
		}
	}

	if err := workflow_v2.UpdateRun(ctx, tx, wr); err != nil {
		return err
	}

	return nil
}

func (api *API) postRunJobHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.workflowTrigger),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			vars := mux.Vars(req)
			pKey := vars["projectKey"]
			workflowRunID := vars["workflowRunID"]
			jobIdentifier := vars["jobIdentifier"]

			u := getUserConsumer(ctx)
			if u == nil {
				return sdk.WithStack(sdk.ErrForbidden)
			}

			proj, err := project.Load(ctx, api.mustDB(), pKey)
			if err != nil {
				return err
			}

			wr, err := workflow_v2.LoadRunByProjectKeyAndID(ctx, api.mustDB(), proj.Key, workflowRunID)
			if err != nil {
				return err
			}

			// Load current job and runresult
			runJobs, err := workflow_v2.LoadRunJobsByRunID(ctx, api.mustDB(), wr.ID, wr.RunAttempt)
			if err != nil {
				return err
			}

			runJobIds := make([]string, 0, len(runJobs))
			for _, rj := range runJobs {
				runJobIds = append(runJobIds, rj.ID)
			}

			runResults, err := workflow_v2.LoadRunResultsByRunIDAttempt(ctx, api.mustDB(), wr.ID, runJobIds, wr.RunAttempt)
			if err != nil {
				return err
			}

			if !wr.Status.IsTerminated() {
				return sdk.NewErrorFrom(sdk.ErrWrongRequest, "unable to start a job on a running workflow")
			}

			var jobToRuns []sdk.V2WorkflowRunJob
			if sdk.IsValidUUID(jobIdentifier) {
				jobToRun, err := workflow_v2.LoadRunJobByRunIDAndID(ctx, api.mustDB(), wr.ID, jobIdentifier)
				if err != nil {
					return err
				}
				jobToRuns = []sdk.V2WorkflowRunJob{*jobToRun}
			} else {
				jobToRuns, err = workflow_v2.LoadRunJobsByJobID(ctx, api.mustDB(), wr.ID, jobIdentifier, wr.RunAttempt)
				if err != nil {
					return err
				}
			}
			if len(jobToRuns) == 0 {
				return sdk.NewErrorFrom(sdk.ErrNotFound, "no job found for given identifier %q", jobIdentifier)
			}

			for _, jtr := range jobToRuns {
				if jtr.Status == sdk.V2WorkflowRunJobStatusSkipped && jtr.Job.Gate == "" {
					return sdk.NewErrorFrom(sdk.ErrForbidden, "unable to start a skipped job without a gate")
				}
			}

			// For job matrix, make sure that all job run contains the same gate definition
			if jobToRuns[0].Job.Gate != "" {
				var gateName string
				for _, j := range jobToRuns {
					if gateName == "" {
						gateName = j.Job.Gate
						continue
					}
					if j.Job.Gate != gateName {
						return sdk.NewErrorFrom(sdk.ErrWrongRequest, "invalid gate condition detected on job matrix")
					}
				}
			}

			var inputs map[string]interface{}
			if err := service.UnmarshalBody(req, &inputs); err != nil {
				return err
			}
			if inputs == nil {
				inputs = jobToRuns[0].GateInputs
			}
			if inputs == nil {
				inputs = make(map[string]interface{})
			}
			if jobToRuns[0].Job.Gate != "" {
				sdk.MergeGateDefaultInputs(wr.WorkflowData.Workflow.Gates[jobToRuns[0].Job.Gate], inputs)
			}
			inputs["manual"] = true

			stages := wr.GetStages()
			if len(stages) > 0 {
				for _, rj := range runJobs {
					stageName := wr.WorkflowData.Workflow.Jobs[rj.JobID].Stage
					jobInStage := stages[stageName].Jobs[rj.JobID]
					jobInStage.Status = rj.Status
					stages[stageName].Jobs[rj.JobID] = jobInStage
				}
				stages.ComputeStatus()
			}
			// Skip the job in stage that cannot be run
			if len(stages) > 0 && !stages[jobToRuns[0].Job.Stage].CanBeRun {
				return sdk.NewErrorFrom(sdk.ErrForbidden, "previous stage is not ended")
			}

			runJobsContexts, _ := computeExistingRunJobContexts(ctx, runJobs, runResults)
			jobContext := buildContextForJob(ctx, wr.WorkflowData.Workflow, runJobsContexts, wr.Contexts, stages, jobToRuns[0].JobID)
			initiator := sdk.V2Initiator{
				UserID:         u.AuthConsumerUser.AuthentifiedUser.ID,
				User:           u.AuthConsumerUser.AuthentifiedUser.Initiator(),
				IsAdminWithMFA: isAdmin(ctx),
			}
			booleanResult, err := checkCanRunJob(ctx, api.mustDBWithCtx(ctx), *wr, inputs, jobToRuns[0].Job, jobContext, initiator)
			if err != nil {
				log.ErrorWithStackTrace(ctx, err)
				return err
			}
			if !booleanResult {
				return sdk.WithStack(sdk.ErrConditionNotSatisfied)
			}

			runJobsMap := make(map[string]sdk.V2WorkflowRunJob)
			for _, rj := range runJobs {
				runJobsMap[rj.ID] = rj
			}
			runJobsToKeepMap := make(map[string]sdk.V2WorkflowRunJob)
			for _, rj := range jobToRuns {
				runJobsToKeepMap[rj.ID] = rj
			}
			runJobsToKeep := workflow_v2.RetrieveJobToKeep(ctx, wr.WorkflowData.Workflow, runJobsMap, runJobsToKeepMap)

			tx, err := api.mustDB().Begin()
			if err != nil {
				return sdk.WithStack(err)
			}
			defer tx.Rollback() // nolint

			if err := api.restartWorkflowRun(ctx, tx, wr, runJobsToKeep); err != nil {
				return err
			}
			wr.RunJobEvent = append(wr.RunJobEvent, sdk.V2WorkflowRunJobEvent{
				Inputs:     inputs,
				UserID:     u.AuthConsumerUser.AuthentifiedUserID,
				Username:   u.GetUsername(),
				JobID:      jobToRuns[0].JobID,
				RunAttempt: wr.RunAttempt,
			})
			if err := workflow_v2.UpdateRun(ctx, tx, wr); err != nil {
				return err
			}

			runMsg := sdk.V2WorkflowRunInfo{
				WorkflowRunID: wr.ID,
				Level:         sdk.WorkflowRunInfoLevelInfo,
				IssuedAt:      time.Now(),
				Message:       fmt.Sprintf("%s has manually triggered the job %q", u.GetFullname(), jobToRuns[0].JobID),
			}
			if err := workflow_v2.InsertRunInfo(ctx, tx, &runMsg); err != nil {
				return err
			}

			if err := tx.Commit(); err != nil {
				return sdk.WithStack(err)
			}

			event_v2.PublishRunEvent(ctx, api.Cache, sdk.EventRunRestart, *wr, runJobsMap, runResults, &initiator)
			event_v2.PublishRunJobManualEvent(ctx, api.Cache, sdk.EventRunJobManualTriggered, *wr, jobToRuns[0].JobID, inputs)

			// Then continue the workflow
			api.EnqueueWorkflowRun(ctx, wr.ID, initiator, wr.WorkflowName, wr.RunNumber)
			return service.WriteJSON(w, wr, http.StatusOK)
		}
}

func (api *API) postWorkflowRunV2Handler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.workflowTrigger),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			u := getUserConsumer(ctx)
			if u == nil {
				return sdk.WrapError(sdk.ErrForbidden, "no user consumer")
			}

			vars := mux.Vars(req)
			pKey := vars["projectKey"]
			vcsIdentifier, err := url.PathUnescape(vars["vcsIdentifier"])
			if err != nil {
				return sdk.NewError(sdk.ErrWrongRequest, err)
			}
			repositoryIdentifier, err := url.PathUnescape(vars["repositoryIdentifier"])
			if err != nil {
				return sdk.WithStack(err)
			}
			workflowName := vars["workflow"]

			var runRequest sdk.V2WorkflowRunManualRequest
			if err := service.UnmarshalBody(req, &runRequest); err != nil {
				return err
			}

			proj, err := project.Load(ctx, api.mustDB(), pKey)
			if err != nil {
				return err
			}

			vcsProject, err := api.getVCSByIdentifier(ctx, pKey, vcsIdentifier)
			if err != nil {
				return err
			}

			repo, err := api.getRepositoryByIdentifier(ctx, vcsProject.ID, repositoryIdentifier)
			if err != nil {
				return err
			}

			vcsClient, err := repositoriesmanager.AuthorizedClient(ctx, api.mustDB(), api.Cache, pKey, vcsProject.Name)
			if err != nil {
				return err
			}

			var workflowRef, workflowCommit string
			if runRequest.WorkflowBranch != "" {
				workflowRef = sdk.GitRefBranchPrefix + runRequest.WorkflowBranch
			} else if runRequest.WorkflowTag != "" {
				workflowRef = sdk.GitRefTagPrefix + runRequest.WorkflowTag
			} else if runRequest.Branch != "" {
				workflowRef = sdk.GitRefBranchPrefix + runRequest.Branch
				workflowCommit = runRequest.Sha
			} else if runRequest.Tag != "" {
				workflowRef = sdk.GitRefTagPrefix + runRequest.Tag
				workflowCommit = runRequest.Sha
			} else {
				// Retrieve default branch
				defaultBranch, err := vcsClient.Branch(ctx, repo.Name, sdk.VCSBranchFilters{Default: true})
				if err != nil {
					return err
				}
				workflowRef = defaultBranch.ID
			}

			// Search entity on workflowCommit
			var workflowEntity *sdk.Entity
			if workflowCommit != "" {
				workflowEntity, err = entity.LoadByRefTypeNameCommit(ctx, api.mustDB(), repo.ID, workflowRef, sdk.EntityTypeWorkflow, workflowName, workflowCommit)
				if err != nil && !sdk.ErrorIs(err, sdk.ErrNotFound) {
					return err
				}
			}

			// If no entity found, search head entity on current branch
			if workflowEntity == nil {
				workflowEntity, err = entity.LoadHeadEntityByRefTypeName(ctx, api.mustDB(), repo.ID, workflowRef, sdk.EntityTypeWorkflow, workflowName)
				if err != nil && !sdk.ErrorIs(err, sdk.ErrNotFound) {
					return err
				}
				// If not found, fallback on default branch
				if sdk.ErrorIs(err, sdk.ErrNotFound) {
					defaultBranch, err := vcsClient.Branch(ctx, repo.Name, sdk.VCSBranchFilters{Default: true})
					if err != nil {
						return err
					}
					workflowEntity, err = entity.LoadHeadEntityByRefTypeName(ctx, api.mustDB(), repo.ID, defaultBranch.ID, sdk.EntityTypeWorkflow, workflowName)
					if err != nil {
						return err
					}
				}
			}

			var wk sdk.V2Workflow
			if err := yaml.Unmarshal([]byte(workflowEntity.Data), &wk); err != nil {
				return err
			}

			// Reject a wrong fork now rather than in the asynchronous hook event
			if runRequest.TargetRepository != "" {
				originVCS, originRepo := workflowOriginRepository(wk, vcsProject.Name, repo.Name)
				if runRequest.TargetRepository != originRepo {
					if err := api.checkForkRepository(ctx, proj.Key, originVCS, originRepo, runRequest.TargetRepository); err != nil {
						return err
					}
				}
			}

			// Check job inputs regarding workflow definition
			if runRequest.JobInputs != nil {
				for jobID, inputs := range runRequest.JobInputs {
					if err := sdk.CheckJobInputWithGate(wk, jobID, inputs); err != nil {
						return err
					}
					// Specific check on job
					job := wk.Jobs[jobID]
					// - Check root job
					if len(job.Needs) > 0 {
						return sdk.NewErrorFrom(sdk.ErrInvalidData, "unable to send input to a non root job %q", jobID)
					}
					// - Check job in a root stage
					if job.Stage != "" && len(wk.Stages[job.Stage].Needs) > 0 {
						return sdk.NewErrorFrom(sdk.ErrInvalidData, "unable to send input to a non root job %q", jobID)
					}
					runRequest.JobInputs[jobID]["manual"] = true
				}
			}

			hookRequest := sdk.HookManualWorkflowRun{
				UserRequest:    runRequest,
				Project:        proj.Key,
				VCSServer:      vcsProject.Name,
				Repository:     repo.Name,
				WorkflowRef:    workflowRef,
				TargetRepo:     runRequest.TargetRepository,
				WorkflowCommit: workflowEntity.Commit,
				Workflow:       workflowName,
				UserID:         u.AuthConsumerUser.AuthentifiedUserID,
				Username:       u.AuthConsumerUser.AuthentifiedUser.Username,
				AdminMFA:       isAdmin(ctx),
			}

			// Send start request to hooks
			srvs, err := services.LoadAllByType(ctx, api.mustDB(), sdk.TypeHooks)
			if err != nil {
				return err
			}
			var hookResponse sdk.HookRepositoryEvent
			_, code, err := services.NewClient(srvs).DoJSONRequest(ctx, http.MethodPost, "/v2/workflow/manual", hookRequest, &hookResponse)
			if err != nil || code >= 400 {
				return sdk.WrapError(err, "unable to start workflow")
			}

			runResponse := sdk.V2WorkflowRunManualResponse{
				HookEventUUID: hookResponse.UUID,
				UIUrl:         api.Config.URL.UI,
			}

			return service.WriteJSON(w, runResponse, http.StatusCreated)
		}
}

func (api *API) startWorkflowV2(ctx context.Context, proj sdk.Project, vcsProject sdk.VCSProject, repo sdk.ProjectRepository, repoOrigin string, wkEntity sdk.Entity, wk sdk.V2Workflow, runRequest sdk.V2WorkflowRunHookRequest, initiator sdk.V2Initiator) (*sdk.V2WorkflowRun, error) {
	log.Debug(ctx, "Start Workflow %s", wkEntity.Name)

	runEvent := sdk.V2WorkflowRunEvent{
		HookType:           runRequest.HookType,
		EventName:          runRequest.EventName,
		Ref:                runRequest.Ref,
		Sha:                runRequest.Sha,
		PullRequestID:      runRequest.PullrequestID,
		PullRequestToRef:   runRequest.PullrequestToRef,
		PullRequestFromRef: runRequest.PullrequestFromRef,
		CommitMessage:      runRequest.CommitMessage,
		CommitAuthor:       runRequest.CommitAuthor,
		CommitAuthorEmail:  runRequest.CommitAuthorEmail,
		SemverCurrent:      runRequest.SemverCurrent,
		SemverNext:         runRequest.SemverNext,
		ChangeSets:         runRequest.ChangeSets,
		EntityUpdated:      runRequest.EntityUpdated,
		Payload:            runRequest.Payload,
		Cron:               runRequest.Cron,
		CronTimezone:       runRequest.CronTimezone,
		WorkflowRun:        runRequest.WorkflowRun,
		WorkflowRunID:      runRequest.WorkflowRunID,
		WebHookID:          runRequest.WebhookID,
		RepositoryOrigin:   repoOrigin,
		HookEventID:        runRequest.HookEventID,
	}

	var msg string
	switch runEvent.HookType {
	case sdk.WorkflowHookTypeManual:
		msg = fmt.Sprintf("Workflow was manually triggered by user %s", initiator.Username())
	case sdk.WorkflowHookTypeRepository:
		msg = fmt.Sprintf("The workflow was triggered by the repository webhook event %s by user %s", runEvent.EventName, initiator.Username())
	case sdk.WorkflowHookTypeWorkflow:
		msg = fmt.Sprintf("Workflow was triggered by the workflow-update hook by user %s", initiator.Username())
	case sdk.WorkflowHookTypeWorkerModel:
		msg = fmt.Sprintf("Workflow was triggered by the model-update hook by user %s", initiator.Username())
	case sdk.WorkflowHookTypeScheduler:
		msg = fmt.Sprintf("Workflow was triggered by the scheduler %s %s", runEvent.Cron, runEvent.CronTimezone)
	case sdk.WorkflowHookTypeWorkflowRun:
		msg = fmt.Sprintf("Workflow was triggered by the workflow-run hook on workflow %s", runEvent.WorkflowRun)
	case sdk.WorkflowHookTypeWebhook:
		msg = fmt.Sprintf("Workflow was triggered by webhook %s", runEvent.WebHookID)
	default:
		return nil, sdk.WrapError(sdk.ErrNotImplemented, "event %s not implemented", runEvent.HookType)
	}

	// The git context is built while crafting; setting its ref and sha now keeps
	// a run that fails before that attached to its ref, for retention and search.
	var gitContext sdk.GitContext
	if runRequest.Ref != "" {
		gitContext.Ref = runRequest.Ref
		gitContext.RefName = strings.TrimPrefix(strings.TrimPrefix(runRequest.Ref, sdk.GitRefBranchPrefix), sdk.GitRefTagPrefix)
		gitContext.RefType = sdk.GitRefTypeBranch
		if strings.HasPrefix(runRequest.Ref, sdk.GitRefTagPrefix) {
			gitContext.RefType = sdk.GitRefTypeTag
		}
		gitContext.Sha = runRequest.Sha
	}

	wr := sdk.V2WorkflowRun{
		ProjectKey:         proj.Key,
		VCSServerID:        vcsProject.ID,
		VCSServer:          vcsProject.Name,
		RepositoryID:       repo.ID,
		Repository:         repo.Name,
		WorkflowName:       wk.Name,
		WorkflowRef:        wkEntity.Ref,
		WorkflowSha:        wkEntity.Commit,
		Status:             sdk.V2WorkflowRunStatusCrafting,
		RunAttempt:         0,
		Started:            time.Now(),
		LastModified:       time.Now(),
		ToDelete:           false,
		WorkflowData:       sdk.V2WorkflowRunData{Workflow: wk},
		RunEvent:           runEvent,
		Contexts:           sdk.WorkflowRunContext{Git: gitContext},
		Initiator:          &initiator,
		DeprecatedUserID:   initiator.UserID,         // Deprecated
		DeprecatedAdminMFA: initiator.IsAdminWithMFA, // Deprecated
		DeprecatedUsername: initiator.Username(),     // Deprecated
		RunJobEvent:        make([]sdk.V2WorkflowRunJobEvent, 0, len(runRequest.JobInputs)),
	}

	wrNumber, err := workflow_v2.WorkflowRunNextNumber(api.mustDB(), repo.ID, wk.Name)
	if err != nil {
		return nil, err
	}
	wr.RunNumber = wrNumber

	telemetry.MainSpan(ctx).AddAttributes(trace.StringAttribute(telemetry.TagWorkflowRunNumber, strconv.FormatInt(wrNumber, 10)))

	for jobID, inputs := range runRequest.JobInputs {
		if inputs == nil {
			inputs = make(map[string]interface{})
		}
		if jobDef, ok := wk.Jobs[jobID]; ok && jobDef.Gate != "" {
			if gate, ok := wk.Gates[jobDef.Gate]; ok {
				sdk.MergeGateDefaultInputs(gate, inputs)
			}
		}
		wr.RunJobEvent = append(wr.RunJobEvent, sdk.V2WorkflowRunJobEvent{
			Inputs:     inputs,
			UserID:     initiator.UserID,
			Username:   initiator.Username(),
			JobID:      jobID,
			RunAttempt: 1,
		})
	}

	tx, err := api.mustDB().Begin()
	if err != nil {
		return nil, sdk.WithStack(err)
	}
	defer tx.Rollback()

	wr.RunNumber = wrNumber
	if err := workflow_v2.InsertRun(ctx, tx, &wr); err != nil {
		return nil, err
	}

	runInfo := sdk.V2WorkflowRunInfo{
		WorkflowRunID: wr.ID,
		Level:         sdk.WorkflowRunInfoLevelInfo,
		IssuedAt:      time.Now(),
	}

	runInfo.Message = msg
	if err := workflow_v2.InsertRunInfo(ctx, tx, &runInfo); err != nil {
		return nil, err
	}

	if runEvent.HookType == sdk.WorkflowHookTypeWorkflowRun {
		runInfo := sdk.V2WorkflowRunInfo{
			WorkflowRunID: runEvent.WorkflowRunID,
			IssuedAt:      time.Now(),
			Level:         sdk.WorkflowRunInfoLevelInfo,
			Message:       fmt.Sprintf("The workflow %s/%s/%s/%s has been triggered", proj.Key, vcsProject.Name, repo.Name, wk.Name),
		}
		if err := workflow_v2.InsertRunInfo(ctx, tx, &runInfo); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, sdk.WithStack(err)
	}

	event_v2.PublishRunEvent(ctx, api.Cache, sdk.EventRunCrafted, wr, nil, nil, &initiator)

	select {
	case api.workflowRunCraftChan <- wr.ID:
		log.Debug(ctx, "postWorkflowRunV2Handler: workflow run %s %d sent into chan", wr.WorkflowName, wr.RunNumber)
	default:
		// Default behaviour is made by a goroutine that call directly the database
	}

	return &wr, nil
}
