package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/rockbears/yaml"
	"github.com/stretchr/testify/require"

	"github.com/ovh/cds/engine/api/authentication"
	"github.com/ovh/cds/engine/api/database/gorpmapping"
	"github.com/ovh/cds/engine/api/hatchery"
	"github.com/ovh/cds/engine/api/rbac"
	"github.com/ovh/cds/engine/api/region"
	"github.com/ovh/cds/engine/api/test/assets"
	"github.com/ovh/cds/engine/api/workflow_v2"
	"github.com/ovh/cds/engine/featureflipping"
	"github.com/ovh/cds/engine/gorpmapper"
	"github.com/ovh/cds/engine/service"
	"github.com/ovh/cds/sdk"
)

func insertJobResourceTestHatchery(t *testing.T, ctx context.Context, db gorpmapper.SqlExecutorWithTx, reg sdk.Region) (sdk.Hatchery, *sdk.AuthHatcheryConsumer, string) {
	hatch := sdk.Hatchery{ModelType: "docker", Name: sdk.RandomString(10)}
	require.NoError(t, hatchery.Insert(ctx, db, &hatch))
	rbacYaml := fmt.Sprintf("name: perm-%s\nhatcheries:\n- role: %s\n  region: %s\n  hatchery: %s\n", hatch.Name, sdk.HatcheryRoleSpawn, reg.Name, hatch.Name)
	var r sdk.RBAC
	require.NoError(t, yaml.Unmarshal([]byte(rbacYaml), &r))
	r.Hatcheries[0].RegionID = reg.ID
	r.Hatcheries[0].HatcheryID = hatch.ID
	require.NoError(t, rbac.Insert(ctx, db, &r))
	consumer, err := authentication.NewConsumerHatchery(ctx, db, hatch)
	require.NoError(t, err)
	session, err := authentication.NewSession(ctx, db, &consumer.AuthConsumer, time.Hour)
	require.NoError(t, err)
	jwt, err := authentication.NewSessionJWT(session, "")
	require.NoError(t, err)
	return hatch, consumer, jwt
}

func TestHatcheryCapacity(t *testing.T) {
	api, db, _ := newTestAPI(t)
	ctx := context.TODO()

	db.Exec("DELETE FROM rbac")
	db.Exec("DELETE FROM region")
	require.NoError(t, api.Cache.DeleteAll("hatchery:capacity:*"))

	admin, adminPwd := assets.InsertAdminUser(t, db)
	lambda, lambdaPwd := assets.InsertLambdaUser(t, db)
	reg := sdk.Region{Name: "default"}
	require.NoError(t, region.Insert(ctx, db, &reg))
	hatch, _, hatchJWT := insertJobResourceTestHatchery(t, ctx, db, reg)

	capacity := sdk.HatcheryCapacity{Region: "default", ModelType: "docker", Workers: 3, MaxWorkers: 10, LimitReached: []string{sdk.HatcheryLimitWorkers}}
	uri := api.Router.GetRouteV2("POST", api.postHatcheryCapacityHandler, nil)
	require.NotEmpty(t, uri)
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, assets.NewJWTAuthentifiedRequest(t, hatchJWT, "POST", uri, capacity))
	require.Equal(t, 204, w.Code)

	uri = api.Router.GetRouteV2("GET", api.getHatcheriesCapacityHandler, nil)
	require.NotEmpty(t, uri)
	w = httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, assets.NewAuthentifiedRequest(t, lambda, lambdaPwd, "GET", uri, nil))
	require.Equal(t, 403, w.Code)

	w = httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, assets.NewAuthentifiedRequest(t, admin, adminPwd, "GET", uri, nil))
	require.Equal(t, 200, w.Code)
	var views []sdk.HatcheryCapacityView
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &views))
	var found bool
	for _, v := range views {
		if v.HatcheryName == hatch.Name {
			found = true
			require.NotNil(t, v.Capacity)
			require.Equal(t, capacity, *v.Capacity)
		}
	}
	require.True(t, found)
}

func TestJobResourceReport(t *testing.T) {
	featureflipping.Init(gorpmapping.Mapper)
	api, db, _ := newTestAPI(t)
	api.Config.WorkflowV2.QueueOverviewEnabled = true
	ctx := context.TODO()

	db.Exec("DELETE FROM rbac")
	db.Exec("DELETE FROM region")
	db.Exec("DELETE FROM v2_job_resource_report")
	db.Exec("DELETE FROM v2_workflow_run_job")
	require.NoError(t, api.Cache.DeleteAll("hatchery:capacity:*"))
	require.NoError(t, api.Cache.DeleteAll("job_resource:*"))

	admin, adminPwd := assets.InsertAdminUser(t, db)
	reader, readerPwd := assets.InsertLambdaUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	assets.InsertRBAcProject(t, db, sdk.ProjectRoleRead, proj.Key, *reader)
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, "myrepo")

	reg := sdk.Region{Name: "default"}
	require.NoError(t, region.Insert(ctx, db, &reg))

	wr := sdk.V2WorkflowRun{
		Status:           sdk.V2WorkflowRunStatusBuilding,
		ProjectKey:       proj.Key,
		DeprecatedUserID: admin.ID,
		WorkflowName:     sdk.RandomString(10),
		RepositoryID:     repo.ID,
		VCSServerID:      vcsServer.ID,
		VCSServer:        vcsServer.Name,
		Repository:       repo.Name,
	}
	require.NoError(t, workflow_v2.InsertRun(ctx, db, &wr))

	hatch, hatchConsumer, hatchJWT := insertJobResourceTestHatchery(t, ctx, db, reg)
	_, _, otherHatchJWT := insertJobResourceTestHatchery(t, ctx, db, reg)

	started := time.Now().Add(-15 * time.Minute)
	jobRun := sdk.V2WorkflowRunJob{
		ProjectKey:    proj.Key,
		VCSServer:     vcsServer.Name,
		Repository:    repo.Name,
		WorkflowName:  wr.WorkflowName,
		WorkflowRunID: wr.ID,
		RunNumber:     1,
		JobID:         "build",
		Status:        sdk.V2WorkflowRunJobStatusBuilding,
		ModelType:     "docker",
		Region:        "default",
		HatcheryName:  hatch.Name,
		Started:       &started,
		Job:           sdk.V2Job{RunsOn: sdk.V2JobRunsOn{Model: "library/alpine", Flavor: "large"}},
		Initiator:     sdk.V2Initiator{UserID: admin.ID, User: admin.Initiator()},
	}
	require.NoError(t, workflow_v2.InsertRunJob(ctx, db, &jobRun))
	_, workerJWT := assets.InsertWorker(t, ctx, db, hatchConsumer, hatch, sdk.RandomString(10), jobRun)

	queueVars := map[string]string{"regionName": "default", "runJobID": jobRun.ID}
	post := func(jwt string, handler service.HandlerFuncV2, vars map[string]string, body interface{}) int {
		uri := api.Router.GetRouteV2("POST", handler, vars)
		require.NotEmpty(t, uri)
		w := httptest.NewRecorder()
		api.Router.Mux.ServeHTTP(w, assets.NewJWTAuthentifiedRequest(t, jwt, "POST", uri, body))
		return w.Code
	}
	get := func(u *sdk.AuthentifiedUser, pwd string, handler service.HandlerFuncV2, vars map[string]string, query string, out interface{}) int {
		uri := api.Router.GetRouteV2("GET", handler, vars)
		require.NotEmpty(t, uri)
		w := httptest.NewRecorder()
		api.Router.Mux.ServeHTTP(w, assets.NewAuthentifiedRequest(t, u, pwd, "GET", uri+query, nil))
		if w.Code == 200 && out != nil {
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), out))
		}
		return w.Code
	}

	const gib = int64(1 << 30)
	usage := sdk.V2JobResourceUsage{CPUAvg: 1, CPUP95: 2, CPUMax: 3, CPUCurrent: 1.5, MemoryPeak: 3 * gib, MemoryCurrent: 2 * gib, MemoryLimit: 30 * gib}
	require.Equal(t, 204, post(workerJWT, api.postWorkerJobResourcesHandler, queueVars, usage))

	alloc := sdk.V2JobResourceHatcheryReport{Allocation: &sdk.V2JobResourceAllocation{Flavor: "medium", VCPU: 8, Memory: 30 * gib, Host: "node-1"}}
	require.Equal(t, 403, post(otherHatchJWT, api.postHatcheryJobResourcesHandler, queueVars, alloc))
	require.Equal(t, 204, post(hatchJWT, api.postHatcheryJobResourcesHandler, queueVars, alloc))

	report, err := workflow_v2.LoadJobResourceReport(ctx, db, jobRun.ID)
	require.NoError(t, err)
	require.Equal(t, "medium", report.Flavor)
	require.Equal(t, "large", report.Allocation.FlavorRequested)
	require.NotNil(t, report.Usage)
	require.Equal(t, 3*gib, report.Usage.MemoryPeak)
	require.False(t, report.Finalized)

	jobVars := map[string]string{"projectKey": proj.Key, "workflowRunID": wr.ID, "jobRunID": jobRun.ID}

	// Feature off: the job report and the project page are left to maintainers, see job-resource-report.md §4.1.
	setFeature := func(rule string) {
		if f, err := featureflipping.LoadByName(ctx, gorpmapping.Mapper, db, sdk.FeatureJobResourceReport); err == nil {
			require.NoError(t, featureflipping.Delete(db, f.ID))
		}
		if rule != "" {
			require.NoError(t, featureflipping.Insert(gorpmapping.Mapper, db, &sdk.Feature{Name: sdk.FeatureJobResourceReport, Rule: rule}))
		}
		featureflipping.InvalidateCache(ctx, sdk.FeatureJobResourceReport)
	}
	setFeature("")
	defer setFeature("")
	require.Equal(t, 403, get(reader, readerPwd, api.getProjectJobResourcesHandler, map[string]string{"projectKey": proj.Key}, "", nil))
	require.Equal(t, 200, get(admin, adminPwd, api.getProjectJobResourcesHandler, map[string]string{"projectKey": proj.Key}, "", nil))
	require.Equal(t, 403, get(reader, readerPwd, api.getWorkflowRunJobResourcesHandler, jobVars, "", nil))
	maintainer, maintainerPwd := assets.InsertMaintainerUser(t, db)
	require.Equal(t, 200, get(maintainer, maintainerPwd, api.getProjectJobResourcesHandler, map[string]string{"projectKey": proj.Key}, "", nil))
	require.Equal(t, 200, get(maintainer, maintainerPwd, api.getWorkflowRunJobResourcesHandler, jobVars, "", nil))
	require.Equal(t, 200, get(reader, readerPwd, api.getQueueOverviewHandler, nil, "", nil))
	require.Equal(t, 200, get(reader, readerPwd, api.getCapacityHandler, nil, "", nil))
	setFeature("return true")
	t.Run("the host is only shown to who can see hatcheries", func(t *testing.T) {
		var r sdk.V2JobResourceReport
		require.Equal(t, 200, get(admin, adminPwd, api.getWorkflowRunJobResourcesHandler, jobVars, "", &r))
		require.Equal(t, "node-1", r.Allocation.Host)
		require.Equal(t, sdk.V2JobResourceVerdictOversized, r.Verdict, "a running job gets a provisional verdict")
		require.False(t, r.Finalized)

		r = sdk.V2JobResourceReport{}
		require.Equal(t, 200, get(reader, readerPwd, api.getWorkflowRunJobResourcesHandler, jobVars, "", &r))
		require.Empty(t, r.Allocation.Host)
		require.Equal(t, "medium", r.Allocation.Flavor)
	})

	t.Run("running jobs are listed with their hatchery", func(t *testing.T) {
		var views []sdk.HatcheryCapacityView
		require.Equal(t, 403, get(reader, readerPwd, api.getHatcheriesCapacityHandler, nil, "", nil))
		require.Equal(t, 200, get(admin, adminPwd, api.getHatcheriesCapacityHandler, nil, "", &views))
		var found bool
		for _, v := range views {
			if v.HatcheryName == hatch.Name {
				found = true
				require.Len(t, v.Jobs, 1)
				require.Equal(t, jobRun.ID, v.Jobs[0].RunJobID)
			}
		}
		require.True(t, found)
	})

	// Ended longer ago than the finalize grace.
	ended := time.Now().Add(-5 * time.Minute)
	jobRun.Status = sdk.V2WorkflowRunJobStatusSuccess
	jobRun.Ended = &ended
	require.NoError(t, workflow_v2.UpdateJobRun(ctx, db, &jobRun))

	firsts, _, err := workflow_v2.FinalizeJobResourceReports(ctx, db.DbMap, jobResourceFinalizeGrace, 100, api.jobResourceThresholds())
	require.NoError(t, err)
	require.Len(t, firsts, 1)
	report, err = workflow_v2.LoadJobResourceReport(ctx, db, jobRun.ID)
	require.NoError(t, err)
	require.True(t, report.Finalized)
	require.Equal(t, sdk.V2JobResourceVerdictOversized, report.Verdict)
	require.InDelta(t, 8*ended.Sub(started).Seconds(), report.CoreSecondsAllocated, 1)
	require.InDelta(t, 1*ended.Sub(started).Seconds(), report.CoreSecondsUsed, 1)
	require.InDelta(t, float64(30*gib)*ended.Sub(started).Seconds(), report.MemorySecondsAllocated, float64(gib))
	require.InDelta(t, float64(27*gib)*ended.Sub(started).Seconds(), report.MemorySecondsUnused, float64(gib))

	// A late end reason: finalized again, but not counted twice.
	require.Equal(t, 204, post(hatchJWT, api.postHatcheryJobResourcesHandler, queueVars, sdk.V2JobResourceHatcheryReport{EndReason: sdk.V2JobResourceEndReasonOOMKilled}))
	firsts, _, err = workflow_v2.FinalizeJobResourceReports(ctx, db.DbMap, jobResourceFinalizeGrace, 100, api.jobResourceThresholds())
	require.NoError(t, err)
	require.Empty(t, firsts)
	report, err = workflow_v2.LoadJobResourceReport(ctx, db, jobRun.ID)
	require.NoError(t, err)
	require.True(t, report.Finalized)
	require.Equal(t, sdk.V2JobResourceVerdictOOM, report.Verdict)
	require.Equal(t, "medium", report.Allocation.Flavor, "an end reason leaves the allocation untouched")

	// A later service OOM must not override the worker OOM.
	require.Equal(t, 204, post(hatchJWT, api.postHatcheryJobResourcesHandler, queueVars, sdk.V2JobResourceHatcheryReport{EndReason: sdk.V2JobResourceEndReasonServiceOOMKilled}))
	report, err = workflow_v2.LoadJobResourceReport(ctx, db, jobRun.ID)
	require.NoError(t, err)
	require.Equal(t, sdk.V2JobResourceEndReasonOOMKilled, report.EndReason)

	// Second job: well sized, so not listed.
	lint := jobRun
	lint.ID = ""
	lint.JobID = "lint"
	lint.Job = sdk.V2Job{RunsOn: sdk.V2JobRunsOn{Model: "library/alpine", Flavor: "medium"}}
	require.NoError(t, workflow_v2.InsertRunJob(ctx, db, &lint))
	require.NoError(t, workflow_v2.UpsertJobResourceHatchery(ctx, db, lint, sdk.V2JobResourceHatcheryReport{Allocation: &sdk.V2JobResourceAllocation{Flavor: "medium", VCPU: 4, Memory: 8 * gib}}))
	require.NoError(t, workflow_v2.UpsertJobResourceUsage(ctx, db, lint, sdk.V2JobResourceUsage{CPUAvg: 3, CPUP95: 3.5, CPUMax: 3.8, MemoryPeak: 6 * gib}))
	_, _, err = workflow_v2.FinalizeJobResourceReports(ctx, db.DbMap, jobResourceFinalizeGrace, 100, api.jobResourceThresholds())
	require.NoError(t, err)
	report, err = workflow_v2.LoadJobResourceReport(ctx, db, lint.ID)
	require.NoError(t, err)
	require.Equal(t, sdk.V2JobResourceVerdictFits, report.Verdict)

	// Two restarts keep the lint job: its copies show its report, which the aggregations below count once.
	lintCopy := lint
	lintCopy.ID = ""
	lintCopy.RunAttempt = 2
	lintCopy.OriginRunJobID = lint.ID
	require.NoError(t, workflow_v2.InsertRunJob(ctx, db, &lintCopy))
	lintCopyOfCopy := lintCopy
	lintCopyOfCopy.ID = ""
	lintCopyOfCopy.RunAttempt = 3
	require.NoError(t, workflow_v2.InsertRunJob(ctx, db, &lintCopyOfCopy))
	for _, id := range []string{lintCopy.ID, lintCopyOfCopy.ID} {
		var r sdk.V2JobResourceReport
		require.Equal(t, 200, get(admin, adminPwd, api.getWorkflowRunJobResourcesHandler,
			map[string]string{"projectKey": proj.Key, "workflowRunID": wr.ID, "jobRunID": id}, "", &r))
		require.Equal(t, lint.ID, r.RunJobID)
		require.Equal(t, sdk.V2JobResourceVerdictFits, r.Verdict)
	}

	// Third job: no CPU limit, on the hatchery default size.
	unlimited := jobRun
	unlimited.ID = ""
	unlimited.JobID = "unlimited"
	unlimited.Job = sdk.V2Job{RunsOn: sdk.V2JobRunsOn{Model: "library/alpine"}}
	require.NoError(t, workflow_v2.InsertRunJob(ctx, db, &unlimited))
	require.NoError(t, workflow_v2.UpsertJobResourceHatchery(ctx, db, unlimited, sdk.V2JobResourceHatcheryReport{Allocation: &sdk.V2JobResourceAllocation{Memory: gib, Default: true}}))
	require.NoError(t, workflow_v2.UpsertJobResourceUsage(ctx, db, unlimited, sdk.V2JobResourceUsage{CPUAvg: 4, CPUP95: 4, CPUMax: 4, MemoryPeak: gib / 2}))
	_, _, err = workflow_v2.FinalizeJobResourceReports(ctx, db.DbMap, jobResourceFinalizeGrace, 100, api.jobResourceThresholds())
	require.NoError(t, err)

	t.Run("verdicts computed again", func(t *testing.T) {
		uri := api.Router.GetRouteV2("POST", api.postRecomputeJobResourcesHandler, nil)
		require.NotEmpty(t, uri)
		w := httptest.NewRecorder()
		api.Router.Mux.ServeHTTP(w, assets.NewAuthentifiedRequest(t, reader, readerPwd, "POST", uri, nil))
		require.Equal(t, 403, w.Code)

		// A verdict given by former rules.
		_, err := db.Exec("UPDATE v2_job_resource_report SET verdict = 'undersized' WHERE run_job_id = $1", lint.ID)
		require.NoError(t, err)
		after, total := "00000000-0000-0000-0000-000000000000", 0
		for after != "" {
			var changed int
			after, changed, err = workflow_v2.RecomputeJobResourceReports(ctx, db.DbMap, proj.Key, after, 2, api.jobResourceThresholds())
			require.NoError(t, err)
			total += changed
		}
		require.Equal(t, 1, total)
		report, err := workflow_v2.LoadJobResourceReport(ctx, db, lint.ID)
		require.NoError(t, err)
		require.Equal(t, sdk.V2JobResourceVerdictFits, report.Verdict)
		require.True(t, report.Finalized)
	})

	t.Run("aggregations per project", func(t *testing.T) {
		var res sdk.V2JobResourceProjectReport
		require.Equal(t, 200, get(reader, readerPwd, api.getProjectJobResourcesHandler, map[string]string{"projectKey": proj.Key}, "", &res))
		require.Equal(t, int64(3), res.Summary.Runs)
		require.Equal(t, int64(1), res.Summary.OOMKills)
		require.Greater(t, res.Summary.MemorySecondsUnused, res.Jobs[0].MemorySecondsUnused-1, "the summary covers the hidden job too")
		require.Greater(t, res.Jobs[0].MemorySecondsUnused, 0.0)
		require.Equal(t, map[string]int64{"oom": 1, "fits": 2}, res.Summary.Verdicts)
		require.Equal(t, []string{vcsServer.Name + "/" + repo.Name + "/" + wr.WorkflowName}, res.Workflows, "every workflow of the period, listed or not")
		require.Equal(t, []string{"medium"}, res.Flavors)
		require.Equal(t, int64(2), res.Hidden)
		// The third job's CPU is used but not reserved.
		require.Greater(t, res.Summary.CoreSecondsUsed, res.Summary.CoreSecondsUsedReserved)
		require.LessOrEqual(t, res.Summary.CoreSecondsUsedReserved, res.Summary.CoreSecondsAllocated)
		require.Len(t, res.Jobs, 1)
		require.Equal(t, "build", res.Jobs[0].JobID)
		require.Equal(t, "medium", res.Jobs[0].Flavor)
		require.Equal(t, int64(1), res.Jobs[0].Runs)
		require.Equal(t, int64(1), res.Jobs[0].OOMKills)
		require.Equal(t, map[string]int64{"oom": 1}, res.Jobs[0].Verdicts)
		require.Equal(t, sdk.V2JobResourceVerdict("oom"), res.Jobs[0].Verdict)
		// 8 vCPU reserved, 1 used on average.
		require.InDelta(t, 7*res.Jobs[0].BuildingSeconds, res.Jobs[0].CoreSecondsUnused, 1)
		// The second job leaves 1 of its 4 vCPU unused, the third reserved none.
		require.InEpsilon(t, 7*600+600, res.Summary.CoreSecondsUnused, 0.01)
		// Ended 10 minutes after it started, every run of the fixture.
		require.InDelta(t, 600, res.Jobs[0].BuildingSeconds, 1)
		require.InDelta(t, 1800, res.Summary.BuildingSeconds, 3)
		// What the job asked for next to the most it used.
		require.Equal(t, 8.0, *res.Jobs[0].VCPU)
		require.Equal(t, 30*gib, *res.Jobs[0].Memory)
		require.Equal(t, 2.0, *res.Jobs[0].CPUP95Max)
		require.Equal(t, 3*gib, *res.Jobs[0].MemoryPeakMax)
		require.False(t, res.Jobs[0].DefaultSize)
		// Only the third job runs on the hatchery default size, with memory and no CPU reserved.
		require.Zero(t, res.Summary.CoreSecondsAllocatedDefault)
		require.Greater(t, res.Summary.MemorySecondsAllocatedDefault, 0.0)
		require.Less(t, res.Summary.MemorySecondsAllocatedDefault, res.Summary.MemorySecondsAllocated)

		res = sdk.V2JobResourceProjectReport{}
		require.Equal(t, 200, get(reader, readerPwd, api.getProjectJobResourcesHandler, map[string]string{"projectKey": proj.Key}, "?all=true", &res))
		require.Len(t, res.Jobs, 3)
		require.Zero(t, res.Hidden)

		res = sdk.V2JobResourceProjectReport{}
		require.Equal(t, 200, get(reader, readerPwd, api.getProjectJobResourcesHandler, map[string]string{"projectKey": proj.Key}, "?flavor=other", &res))
		require.Empty(t, res.Jobs)
		require.Zero(t, res.Summary.Runs)

		// A workflow is named by its path: the same name can exist in another repository.
		res = sdk.V2JobResourceProjectReport{}
		path := url.QueryEscape(vcsServer.Name + "/" + repo.Name + "/" + wr.WorkflowName)
		require.Equal(t, 200, get(reader, readerPwd, api.getProjectJobResourcesHandler, map[string]string{"projectKey": proj.Key}, "?workflow="+path, &res))
		require.Equal(t, int64(3), res.Summary.Runs)
		res = sdk.V2JobResourceProjectReport{}
		require.Equal(t, 200, get(reader, readerPwd, api.getProjectJobResourcesHandler, map[string]string{"projectKey": proj.Key}, "?workflow="+url.QueryEscape(wr.WorkflowName), &res))
		require.Zero(t, res.Summary.Runs)

		since := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
		until := time.Now().Add(-30 * time.Minute).UTC().Format(time.RFC3339)
		res = sdk.V2JobResourceProjectReport{}
		require.Equal(t, 200, get(reader, readerPwd, api.getProjectJobResourcesHandler, map[string]string{"projectKey": proj.Key}, "?since="+since+"&until="+until, &res))
		require.Empty(t, res.Jobs)

		require.Equal(t, 400, get(reader, readerPwd, api.getProjectJobResourcesHandler, map[string]string{"projectKey": proj.Key}, "?since=yesterday", nil))

		limited, err := workflow_v2.ReportJobResources(ctx, db, workflow_v2.JobResourceAggregateFilters{
			ProjectKey: proj.Key, Since: time.Now().Add(-24 * time.Hour), Until: time.Now(), Limit: 1, All: true,
		})
		require.NoError(t, err)
		require.Len(t, limited.Jobs, 1)
		require.Equal(t, int64(2), limited.Truncated)
	})

	t.Run("rankings across projects are restricted", func(t *testing.T) {
		require.Equal(t, 403, get(reader, readerPwd, api.getJobResourcesRankingHandler, nil, "", nil))
		require.Equal(t, 200, get(maintainer, maintainerPwd, api.getJobResourcesRankingHandler, nil, "", nil))
		require.Equal(t, 200, get(maintainer, maintainerPwd, api.getHatcheriesCapacityHandler, nil, "", nil))
		var ranking sdk.V2JobResourceProjectReport
		require.Equal(t, 200, get(admin, adminPwd, api.getJobResourcesRankingHandler, nil, "?limit=10", &ranking))
		// Every job is ranked, well sized or not: the default size can waste too.
		require.Len(t, ranking.Jobs, 3)
		require.Zero(t, ranking.Truncated)
		require.Equal(t, proj.Key, ranking.Jobs[0].ProjectKey)
		require.Equal(t, "build", ranking.Jobs[0].JobID)
		require.Len(t, ranking.Projects, 1, "the projects reserving the most")
		require.Equal(t, proj.Key, ranking.Projects[0].ProjectKey)
		require.Equal(t, int64(3), ranking.Projects[0].Runs)
		require.Equal(t, ranking.Summary.CoreSecondsAllocated, ranking.Projects[0].CoreSecondsAllocated)
		require.Equal(t, int64(3), ranking.Summary.Runs)
		require.Equal(t, int64(1), ranking.Summary.OOMKills)
		require.Equal(t, map[string]int64{"oom": 1, "fits": 2}, ranking.Summary.Verdicts)
		require.Len(t, ranking.OOMJobs, 1, "only the jobs with out of memory kills")
		require.Equal(t, "build", ranking.OOMJobs[0].JobID)
		require.Equal(t, int64(1), ranking.OOMJobs[0].OOMKills)
		require.Equal(t, 30*gib, *ranking.OOMJobs[0].Memory)
		require.Equal(t, 3*gib, *ranking.OOMJobs[0].MemoryPeakMax)
		ranking = sdk.V2JobResourceProjectReport{}
		require.Equal(t, 200, get(admin, adminPwd, api.getJobResourcesRankingHandler, nil, "?limit=1&waste=memory", &ranking))
		require.Len(t, ranking.Jobs, 1)
		require.Equal(t, int64(2), ranking.Truncated)
		require.Equal(t, "build", ranking.Jobs[0].JobID)
		require.Greater(t, ranking.Jobs[0].MemorySecondsUnused, 0.0)
		require.Equal(t, int64(3), ranking.Summary.Runs, "the totals cover every job of the period")
		require.Len(t, ranking.OOMJobs, 1, "whatever the waste ranked on")
	})

	t.Run("capacity per region and model type", func(t *testing.T) {
		capacity := sdk.HatcheryCapacity{Region: "default", ModelType: "docker", Workers: 3, MaxWorkers: 10, LimitReached: []string{sdk.HatcheryLimitWorkers}}
		require.Equal(t, 204, post(hatchJWT, api.postHatcheryCapacityHandler, nil, capacity))
		require.NoError(t, api.Cache.DeleteAll("job_resource:region_capacities"))

		var caps []sdk.RegionCapacity
		require.Equal(t, 200, get(admin, adminPwd, api.getCapacityHandler, nil, "", &caps))
		require.Len(t, caps, 1)
		require.Equal(t, "default", caps[0].Region)
		require.Equal(t, "docker", caps[0].ModelType)
		require.Equal(t, int64(3), caps[0].Workers)
		require.Equal(t, int64(10), caps[0].MaxWorkers)
		require.Equal(t, []string{sdk.HatcheryLimitWorkers}, caps[0].LimitReached)
		require.Equal(t, int64(1), caps[0].Hatcheries)

		// reader has no role on the region.
		caps = nil
		require.Equal(t, 200, get(reader, readerPwd, api.getCapacityHandler, nil, "", &caps))
		require.Empty(t, caps)

		// The execute role alone is enough, see job-resource-report.md §4.
		other, otherPwd := assets.InsertLambdaUser(t, db)
		assets.InsertRBAcRegion(t, db, "default", "default", sdk.RegionRoleExecute, *other)
		caps = nil
		require.Equal(t, 200, get(other, otherPwd, api.getCapacityHandler, nil, "", &caps))
		require.Len(t, caps, 1)
		var overview sdk.QueueOverview
		require.Equal(t, 200, get(other, otherPwd, api.getQueueOverviewHandler, nil, "", &overview))
	})

	t.Run("the overview counts the queue of the regions a user can list or run jobs on", func(t *testing.T) {
		building := jobRun
		building.ID = ""
		building.JobID = "deploy"
		building.Status = sdk.V2WorkflowRunJobStatusBuilding
		building.Ended = nil
		require.NoError(t, workflow_v2.InsertRunJob(ctx, db, &building))
		require.NoError(t, api.Cache.DeleteAll("job_resource:queue_overview:*"))

		var overview sdk.QueueOverview
		require.Equal(t, 200, get(admin, adminPwd, api.getQueueOverviewHandler, nil, "", &overview))
		require.Equal(t, []sdk.V2QueueCount{{Value: "Building", Count: 1}}, overview.ByStatus)

		overview = sdk.QueueOverview{}
		require.Equal(t, 200, get(reader, readerPwd, api.getQueueOverviewHandler, nil, "", &overview))
		require.Empty(t, overview.ByStatus)
	})

	t.Run("the jobs of a run marked to delete are left out", func(t *testing.T) {
		_, err := db.Exec("UPDATE v2_workflow_run SET to_delete = true WHERE id = $1", wr.ID)
		require.NoError(t, err)

		var res sdk.V2JobResourceProjectReport
		require.Equal(t, 200, get(reader, readerPwd, api.getProjectJobResourcesHandler, map[string]string{"projectKey": proj.Key}, "?all=true", &res))
		require.Empty(t, res.Jobs)
		require.Zero(t, res.Summary.Runs)
		require.NoError(t, api.Cache.DeleteAll("job_resource:*"))
		var ranking sdk.V2JobResourceProjectReport
		require.Equal(t, 200, get(admin, adminPwd, api.getJobResourcesRankingHandler, nil, "", &ranking))
		require.Empty(t, ranking.Jobs)
		require.Empty(t, ranking.OOMJobs)
		require.Zero(t, ranking.Summary.Runs)
	})

	t.Run("the feature can be enabled project by project", func(t *testing.T) {
		setFeature(`return project_key == "OTHER"`)
		require.Equal(t, 403, get(reader, readerPwd, api.getWorkflowRunJobResourcesHandler, jobVars, "", nil))
		require.Equal(t, 200, get(admin, adminPwd, api.getWorkflowRunJobResourcesHandler, jobVars, "", nil))
		require.Equal(t, 403, get(reader, readerPwd, api.getProjectJobResourcesHandler, map[string]string{"projectKey": proj.Key}, "", nil))
		require.Equal(t, 200, get(admin, adminPwd, api.getProjectJobResourcesHandler, map[string]string{"projectKey": proj.Key}, "", nil))
	})

	t.Run("the queue overview is only opened to every user by the configuration", func(t *testing.T) {
		api.Config.WorkflowV2.QueueOverviewEnabled = false
		defer func() { api.Config.WorkflowV2.QueueOverviewEnabled = true }()
		require.Equal(t, 403, get(reader, readerPwd, api.getQueueOverviewHandler, nil, "", nil))
		require.Equal(t, 403, get(reader, readerPwd, api.getCapacityHandler, nil, "", nil))
		require.Equal(t, 200, get(admin, adminPwd, api.getQueueOverviewHandler, nil, "", nil))
		require.Equal(t, 200, get(admin, adminPwd, api.getCapacityHandler, nil, "", nil))
	})
}

// The last run gives the verdict of a job: a fix shows at once.
func TestJobResourceLastRunVerdict(t *testing.T) {
	api, db, _ := newTestAPI(t)
	ctx := context.TODO()

	admin, _ := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, "myrepo")
	wr := sdk.V2WorkflowRun{
		Status:           sdk.V2WorkflowRunStatusBuilding,
		ProjectKey:       proj.Key,
		DeprecatedUserID: admin.ID,
		WorkflowName:     sdk.RandomString(10),
		RepositoryID:     repo.ID,
		VCSServerID:      vcsServer.ID,
	}
	require.NoError(t, workflow_v2.InsertRun(ctx, db, &wr))

	const gib = int64(1 << 30)
	run := func(jobID string, minutesAgo int, usage sdk.V2JobResourceUsage) {
		started := time.Now().Add(-time.Duration(minutesAgo+10) * time.Minute)
		ended := time.Now().Add(-time.Duration(minutesAgo) * time.Minute)
		jobRun := sdk.V2WorkflowRunJob{
			ProjectKey:    proj.Key,
			WorkflowName:  wr.WorkflowName,
			WorkflowRunID: wr.ID,
			RunNumber:     int64(minutesAgo),
			JobID:         jobID,
			Status:        sdk.V2WorkflowRunJobStatusSuccess,
			Started:       &started,
			Ended:         &ended,
			Job:           sdk.V2Job{RunsOn: sdk.V2JobRunsOn{Model: "library/alpine", Flavor: "medium"}},
			Initiator:     sdk.V2Initiator{UserID: admin.ID, User: admin.Initiator()},
		}
		require.NoError(t, workflow_v2.InsertRunJob(ctx, db, &jobRun))
		require.NoError(t, workflow_v2.UpsertJobResourceHatchery(ctx, db, jobRun, sdk.V2JobResourceHatcheryReport{Allocation: &sdk.V2JobResourceAllocation{Flavor: "medium", VCPU: 4, Memory: 8 * gib}}))
		require.NoError(t, workflow_v2.UpsertJobResourceUsage(ctx, db, jobRun, usage))
	}
	run("build", 30, sdk.V2JobResourceUsage{CPUAvg: 3, CPUP95: 3.5, CPUMax: 3.8, MemoryPeak: 7 * gib, OOMKills: 1})
	run("build", 10, sdk.V2JobResourceUsage{CPUAvg: 3, CPUP95: 3.5, CPUMax: 3.8, MemoryPeak: 6 * gib})
	_, _, err := workflow_v2.FinalizeJobResourceReports(ctx, db.DbMap, jobResourceFinalizeGrace, 100, api.jobResourceThresholds())
	require.NoError(t, err)

	f := workflow_v2.JobResourceAggregateFilters{ProjectKey: proj.Key, Since: time.Now().Add(-time.Hour), Until: time.Now(), Limit: 10}
	res, err := workflow_v2.ReportJobResources(ctx, db, f)
	require.NoError(t, err)
	require.Empty(t, res.Jobs, "fixed by its last run")
	require.Equal(t, int64(1), res.Hidden)

	f.All = true
	res, err = workflow_v2.ReportJobResources(ctx, db, f)
	require.NoError(t, err)
	require.Len(t, res.Jobs, 1)
	require.Equal(t, sdk.V2JobResourceVerdict("fits"), res.Jobs[0].Verdict)
	require.Equal(t, map[string]int64{"oom": 1, "fits": 1}, res.Jobs[0].Verdicts, "every run still counted")

	run("test", 20, sdk.V2JobResourceUsage{CPUAvg: 3, CPUP95: 3.5, CPUMax: 3.8, MemoryPeak: 8 * gib, OOMKills: 5})
	run("lint", 20, sdk.V2JobResourceUsage{CPUAvg: 3, CPUP95: 3.5, CPUMax: 3.8, MemoryPeak: 6 * gib})
	_, _, err = workflow_v2.FinalizeJobResourceReports(ctx, db.DbMap, jobResourceFinalizeGrace, 100, api.jobResourceThresholds())
	require.NoError(t, err)

	all, err := workflow_v2.RankOOMJobResources(ctx, db, f.Since, time.Now(), 1000)
	require.NoError(t, err)
	var ranked []sdk.V2JobResourceAggregate
	for _, j := range all {
		if j.ProjectKey == proj.Key {
			ranked = append(ranked, j)
		}
	}
	require.Len(t, ranked, 2, "a job without out of memory kills is not ranked")
	require.Equal(t, "test", ranked[0].JobID)
	require.Equal(t, int64(5), ranked[0].OOMKills)
	require.Equal(t, sdk.V2JobResourceVerdict("oom"), ranked[0].Verdict)
	require.Equal(t, "build", ranked[1].JobID)
	require.Equal(t, int64(2), ranked[1].Runs, "its runs without kills are counted too")
	require.Equal(t, map[string]int64{"oom": 1, "fits": 1}, ranked[1].Verdicts)
	require.Equal(t, sdk.V2JobResourceVerdict("fits"), ranked[1].Verdict, "fixed by its last run")
}
