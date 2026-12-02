package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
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

	// Feature off: the job report is left to maintainers, see job-resource-report.md §4.1.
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
	require.Equal(t, 403, get(reader, readerPwd, api.getWorkflowRunJobResourcesHandler, jobVars, "", nil))
	maintainer, maintainerPwd := assets.InsertMaintainerUser(t, db)
	require.Equal(t, 200, get(maintainer, maintainerPwd, api.getWorkflowRunJobResourcesHandler, jobVars, "", nil))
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

	// Second job: well sized.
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

	t.Run("the feature can be enabled project by project", func(t *testing.T) {
		setFeature(`return project_key == "OTHER"`)
		require.Equal(t, 403, get(reader, readerPwd, api.getWorkflowRunJobResourcesHandler, jobVars, "", nil))
		require.Equal(t, 200, get(admin, adminPwd, api.getWorkflowRunJobResourcesHandler, jobVars, "", nil))
	})
}
