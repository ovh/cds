package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/ovh/cds/engine/api/authentication"
	authhatch "github.com/ovh/cds/engine/api/authentication/hatchery"
	"github.com/ovh/cds/engine/api/hatchery"
	"github.com/ovh/cds/engine/api/rbac"
	"github.com/ovh/cds/engine/api/region"
	"github.com/ovh/cds/engine/api/test"
	"github.com/ovh/cds/engine/api/test/assets"
	"github.com/ovh/cds/engine/api/workflow_v2"
	"github.com/ovh/cds/engine/cache"
	"github.com/ovh/cds/sdk"
	"github.com/rockbears/yaml"
	"github.com/stretchr/testify/require"
)

// runJobEventsRecorder keeps the run job events published through the cache; everything else reaches the store.
type runJobEventsRecorder struct {
	cache.Store
	mu     sync.Mutex
	events []sdk.WorkflowRunJobEvent
}

func (r *runJobEventsRecorder) Enqueue(queueName string, value interface{}) error {
	if e, ok := value.(sdk.WorkflowRunJobEvent); ok {
		r.mu.Lock()
		r.events = append(r.events, e)
		r.mu.Unlock()
		return nil
	}
	return r.Store.Enqueue(queueName, value)
}

// waitFor blocks until an event of the given type is published for the run job; the handlers publish after answering.
func (r *runJobEventsRecorder) waitFor(t *testing.T, runJobID string, eventType sdk.EventType) {
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if r.count(runJobID, eventType) > 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("no %s event published for run job %s", eventType, runJobID)
}

func (r *runJobEventsRecorder) count(runJobID string, eventType sdk.EventType) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, e := range r.events {
		if e.RunJobID == runJobID && e.Type == eventType {
			n++
		}
	}
	return n
}

func TestPostHatcheryTakeAndReleaseJobRunHandler(t *testing.T) {
	api, db, _ := newTestAPI(t)
	ctx := context.TODO()

	api.Config.WorkflowV2.JobSchedulingMaxErrors = 2
	events := &runJobEventsRecorder{Store: api.Cache}
	api.Cache = events

	db.Exec("DELETE FROM rbac")
	db.Exec("DELETE FROM region")

	admin, _ := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, "myrepo")

	wkfName := sdk.RandomString(10)
	wr := sdk.V2WorkflowRun{
		Status:           sdk.V2WorkflowRunStatusBuilding,
		ProjectKey:       proj.Key,
		DeprecatedUserID: admin.ID,
		WorkflowName:     wkfName,
		RepositoryID:     repo.ID,
		VCSServerID:      vcsServer.ID,
		VCSServer:        vcsServer.Name,
		Repository:       repo.Name,
	}
	require.NoError(t, workflow_v2.InsertRun(ctx, db, &wr))

	jobRun := sdk.V2WorkflowRunJob{
		ProjectKey:    proj.Key,
		Status:        sdk.V2WorkflowRunJobStatusWaiting,
		ModelType:     "docker",
		ModelOSArch:   "linux/amd64",
		Region:        "default",
		WorkflowRunID: wr.ID,
		Initiator: sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
	}
	require.NoError(t, workflow_v2.InsertRunJob(ctx, db, &jobRun))

	hatch := sdk.Hatchery{
		ModelType: "docker",
		Name:      sdk.RandomString(10),
	}
	require.NoError(t, hatchery.Insert(ctx, db, &hatch))

	reg := sdk.Region{Name: "default"}
	require.NoError(t, region.Insert(ctx, db, &reg))

	rbacYaml := `name: perm-default
hatcheries:
- role: %s
  region: default
  hatchery: %s
`
	rbacYaml = fmt.Sprintf(rbacYaml, sdk.HatcheryRoleSpawn, hatch.Name)
	var r sdk.RBAC
	require.NoError(t, yaml.Unmarshal([]byte(rbacYaml), &r))
	r.Hatcheries[0].RegionID = reg.ID
	r.Hatcheries[0].HatcheryID = hatch.ID
	require.NoError(t, rbac.Insert(context.TODO(), db, &r))

	consumer, err := authentication.NewConsumerHatchery(ctx, db, hatch)
	require.NoError(t, err)

	session, err := authentication.NewSession(context.TODO(), db, &consumer.AuthConsumer, authhatch.SessionDuration)
	require.NoError(t, err)
	jwt, err := authentication.NewSessionJWT(session, "")
	require.NoError(t, err)

	// Take Job
	vars := map[string]string{"runJobID": jobRun.ID, "regionName": "default"}
	uri := api.Router.GetRouteV2("POST", api.postHatcheryTakeJobRunHandler, vars)
	test.NotEmpty(t, uri)
	req := assets.NewJWTAuthentifiedRequest(t, jwt, "POST", uri, nil)

	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code)
	var jobRunResponse sdk.V2WorkflowRunJob
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &jobRunResponse))
	require.Equal(t, sdk.V2WorkflowRunJobStatusScheduling, jobRunResponse.Status)

	// Release: the job goes back to the queue, without the trace of its scheduling
	uriRelease := api.Router.GetRouteV2("DELETE", api.deleteHatcheryReleaseJobRunHandler, vars)
	test.NotEmpty(t, uriRelease)
	reqRelease := assets.NewJWTAuthentifiedRequest(t, jwt, "DELETE", uriRelease, nil)
	wRelease := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(wRelease, reqRelease)
	require.Equal(t, 204, wRelease.Code)

	jobRunDB, err := workflow_v2.LoadRunJobByRunIDAndID(ctx, db, wr.ID, jobRun.ID)
	require.NoError(t, err)
	require.Equal(t, sdk.V2WorkflowRunJobStatusWaiting, jobRunDB.Status)
	require.Equal(t, "", jobRunDB.HatcheryName)
	require.Nil(t, jobRunDB.Scheduled)
	require.Nil(t, jobRunDB.Ended)
	events.waitFor(t, jobRun.ID, sdk.EventRunJobEnqueued)

	// Take and release because the hatchery's infrastructure did not answer: back to the queue, without counting as a failed attempt
	req = assets.NewJWTAuthentifiedRequest(t, jwt, "POST", uri, nil)
	w = httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code)

	reqRelease = assets.NewJWTAuthentifiedRequest(t, jwt, "DELETE", uriRelease+"?unavailable=true", nil)
	wRelease = httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(wRelease, reqRelease)
	require.Equal(t, 204, wRelease.Code)

	jobRunDB, err = workflow_v2.LoadRunJobByRunIDAndID(ctx, db, wr.ID, jobRun.ID)
	require.NoError(t, err)
	require.Equal(t, sdk.V2WorkflowRunJobStatusWaiting, jobRunDB.Status)
	require.Nil(t, jobRunDB.Ended)

	// Take and release again: the last allowed attempt fails the job for good
	req = assets.NewJWTAuthentifiedRequest(t, jwt, "POST", uri, nil)
	w = httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code)

	// A worker that started late took the job: the hatchery can no longer release it
	jobRunDB, err = workflow_v2.LoadRunJobByRunIDAndID(ctx, db, wr.ID, jobRun.ID)
	require.NoError(t, err)
	jobRunDB.Status = sdk.V2WorkflowRunJobStatusBuilding
	require.NoError(t, workflow_v2.UpdateJobRun(ctx, db, jobRunDB))
	reqRelease = assets.NewJWTAuthentifiedRequest(t, jwt, "DELETE", uriRelease, nil)
	wRelease = httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(wRelease, reqRelease)
	require.Equal(t, 403, wRelease.Code)
	jobRunDB, err = workflow_v2.LoadRunJobByRunIDAndID(ctx, db, wr.ID, jobRun.ID)
	require.NoError(t, err)
	require.Equal(t, sdk.V2WorkflowRunJobStatusBuilding, jobRunDB.Status)
	require.Equal(t, hatch.Name, jobRunDB.HatcheryName)
	jobRunDB.Status = sdk.V2WorkflowRunJobStatusScheduling
	require.NoError(t, workflow_v2.UpdateJobRun(ctx, db, jobRunDB))

	reqRelease = assets.NewJWTAuthentifiedRequest(t, jwt, "DELETE", uriRelease, nil)
	wRelease = httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(wRelease, reqRelease)
	require.Equal(t, 204, wRelease.Code)

	jobRunDB, err = workflow_v2.LoadRunJobByRunIDAndID(ctx, db, wr.ID, jobRun.ID)
	require.NoError(t, err)
	require.Equal(t, sdk.V2WorkflowRunJobStatusFail, jobRunDB.Status)
	require.Equal(t, "", jobRunDB.HatcheryName)
	require.NotNil(t, jobRunDB.Scheduled)
	require.NotNil(t, jobRunDB.Ended)
	events.waitFor(t, jobRun.ID, sdk.EventRunJobEnded)
	require.Eventually(t, func() bool { return events.count(jobRun.ID, sdk.EventRunJobEnqueued) == 2 }, 10*time.Second, 50*time.Millisecond)
}

func TestPostJobResultHandler(t *testing.T) {
	api, db, _ := newTestAPI(t)
	ctx := context.TODO()

	db.Exec("DELETE FROM rbac")
	db.Exec("DELETE FROM region")

	admin, _ := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, "myrepo")

	reg := sdk.Region{Name: "default"}
	require.NoError(t, region.Insert(ctx, db, &reg))

	wkfName := sdk.RandomString(10)
	wr := sdk.V2WorkflowRun{
		Status:           sdk.V2WorkflowRunStatusBuilding,
		ProjectKey:       proj.Key,
		DeprecatedUserID: admin.ID,
		WorkflowName:     wkfName,
		RepositoryID:     repo.ID,
		VCSServerID:      vcsServer.ID,
		VCSServer:        vcsServer.Name,
		Repository:       repo.Name,
	}
	require.NoError(t, workflow_v2.InsertRun(ctx, db, &wr))

	hatch := sdk.Hatchery{
		ModelType: "docker",
		Name:      sdk.RandomString(10),
	}
	require.NoError(t, hatchery.Insert(ctx, db, &hatch))

	rbacYaml := `name: perm-default
hatcheries:
- role: %s
  region: default
  hatchery: %s
`
	rbacYaml = fmt.Sprintf(rbacYaml, sdk.HatcheryRoleSpawn, hatch.Name)
	var r sdk.RBAC
	require.NoError(t, yaml.Unmarshal([]byte(rbacYaml), &r))
	r.Hatcheries[0].RegionID = reg.ID
	r.Hatcheries[0].HatcheryID = hatch.ID
	require.NoError(t, rbac.Insert(context.TODO(), db, &r))

	jobRun := sdk.V2WorkflowRunJob{
		ProjectKey:    proj.Key,
		Status:        sdk.V2WorkflowRunJobStatusScheduling,
		ModelType:     "docker",
		ModelOSArch:   "linux/amd64",
		Region:        "default",
		WorkflowRunID: wr.ID,
		HatcheryName:  hatch.Name,
		Initiator: sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
	}
	require.NoError(t, workflow_v2.InsertRunJob(ctx, db, &jobRun))

	consumer, err := authentication.NewConsumerHatchery(ctx, db, hatch)
	require.NoError(t, err)

	session, err := authentication.NewSession(context.TODO(), db, &consumer.AuthConsumer, authhatch.SessionDuration)
	require.NoError(t, err)
	jwt, err := authentication.NewSessionJWT(session, "")
	require.NoError(t, err)

	// Take Job
	jobResult := sdk.V2WorkflowRunJobResult{
		Status: sdk.V2WorkflowRunJobStatusFail,
		Error:  "unable to craft job",
	}
	vars := map[string]string{"runJobID": jobRun.ID, "regionName": "default"}
	uri := api.Router.GetRouteV2("POST", api.postJobResultHandler, vars)
	test.NotEmpty(t, uri)
	req := assets.NewJWTAuthentifiedRequest(t, jwt, "POST", uri, jobResult)
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 204, w.Code)

	jobRunDB, err := workflow_v2.LoadRunJobByRunIDAndID(ctx, db, wr.ID, jobRun.ID)
	require.NoError(t, err)
	require.Equal(t, sdk.V2WorkflowRunJobStatusFail, jobRunDB.Status)
}

func TestUserGetJobsQueuedHandler(t *testing.T) {
	api, db, _ := newTestAPI(t)
	ctx := context.TODO()

	db.Exec("DELETE FROM rbac")
	db.Exec("DELETE FROM region")
	db.Exec("DELETE FROM v2_workflow_run_job")

	admin, _ := assets.InsertAdminUser(t, db)
	lambda, pwd := assets.InsertLambdaUser(t, db)

	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	proj2 := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, "myrepo")

	wkfName := sdk.RandomString(10)
	wr := sdk.V2WorkflowRun{
		Status:           sdk.V2WorkflowRunStatusBuilding,
		ProjectKey:       proj.Key,
		DeprecatedUserID: admin.ID,
		WorkflowName:     wkfName,
		RepositoryID:     repo.ID,
		VCSServerID:      vcsServer.ID,
		VCSServer:        vcsServer.Name,
		Repository:       repo.Name,
	}
	require.NoError(t, workflow_v2.InsertRun(ctx, db, &wr))

	jobRun := sdk.V2WorkflowRunJob{
		ProjectKey:    proj.Key,
		Status:        sdk.V2WorkflowRunJobStatusWaiting,
		JobID:         "job1",
		ModelType:     "docker",
		ModelOSArch:   "linux/amd64",
		Region:        "default",
		WorkflowRunID: wr.ID,
		Initiator: sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
	}
	require.NoError(t, workflow_v2.InsertRunJob(ctx, db, &jobRun))

	jobRun2 := sdk.V2WorkflowRunJob{
		ProjectKey:    proj2.Key,
		Status:        sdk.V2WorkflowRunJobStatusWaiting,
		JobID:         "job2",
		ModelType:     "docker",
		Region:        "default",
		WorkflowRunID: wr.ID,
		Initiator: sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
	}
	require.NoError(t, workflow_v2.InsertRunJob(ctx, db, &jobRun2))

	reg := sdk.Region{Name: "default"}
	require.NoError(t, region.Insert(context.TODO(), db, &reg))

	assets.InsertRBAcProject(t, db, sdk.ProjectRoleRead, proj.Key, *lambda)
	assets.InsertRBAcRegion(t, db, "default", "default", sdk.RegionRoleExecute, *lambda)

	// Get jobs
	uri := api.Router.GetRouteV2("GET", api.getJobsQueuedHandler, map[string]string{})
	test.NotEmpty(t, uri)
	req := assets.NewAuthentifiedRequest(t, lambda, pwd, "GET", uri, nil)

	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code)
	var jobRunResponse []sdk.V2WorkflowRunJob
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &jobRunResponse))
	require.Equal(t, 1, len(jobRunResponse))
	require.Equal(t, "job1", jobRunResponse[0].JobID)
}

func TestGetJobsQueuedHandlerFilters(t *testing.T) {
	api, db, _ := newTestAPI(t)
	ctx := context.TODO()

	db.Exec("DELETE FROM rbac")
	db.Exec("DELETE FROM region")
	db.Exec("DELETE FROM v2_workflow_run_job")

	admin, pwd := assets.InsertAdminUser(t, db)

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
		VCSServer:        vcsServer.Name,
		Repository:       repo.Name,
	}
	require.NoError(t, workflow_v2.InsertRun(ctx, db, &wr))

	newJobRun := func(jobRun sdk.V2WorkflowRunJob) sdk.V2WorkflowRunJob {
		jobRun.ProjectKey = proj.Key
		jobRun.VCSServer = vcsServer.Name
		jobRun.Repository = repo.Name
		jobRun.WorkflowName = wr.WorkflowName
		jobRun.WorkflowRunID = wr.ID
		jobRun.RunNumber = 1
		jobRun.Initiator = sdk.V2Initiator{UserID: admin.ID, User: admin.Initiator()}
		require.NoError(t, workflow_v2.InsertRunJob(ctx, db, &jobRun))
		return jobRun
	}

	waiting := newJobRun(sdk.V2WorkflowRunJob{
		Status:      sdk.V2WorkflowRunJobStatusWaiting,
		JobID:       "build",
		ModelType:   "docker",
		ModelOSArch: "linux/amd64",
		Region:      "default",
		Job:         sdk.V2Job{Name: "Build", RunsOn: sdk.V2JobRunsOn{Model: "library/alpine"}},
	})
	building := newJobRun(sdk.V2WorkflowRunJob{
		Status:       sdk.V2WorkflowRunJobStatusBuilding,
		JobID:        "deploy",
		ModelType:    "openstack",
		ModelOSArch:  "linux/arm64",
		Region:       "region-b",
		HatcheryName: "hatchery-b",
		WorkerName:   "worker-1",
		Job:          sdk.V2Job{Name: "Deploy", RunsOn: sdk.V2JobRunsOn{Model: "openstack/ubuntu", Flavor: "xlarge"}},
	})
	// Terminated, so out of the queue.
	newJobRun(sdk.V2WorkflowRunJob{
		Status:    sdk.V2WorkflowRunJobStatusSuccess,
		JobID:     "done",
		ModelType: "docker",
		Region:    "default",
		Job:       sdk.V2Job{Name: "Done"},
	})

	uri := api.Router.GetRouteV2("GET", api.getJobsQueuedHandler, map[string]string{})
	test.NotEmpty(t, uri)

	search := func(t *testing.T, query string) []string {
		req := assets.NewAuthentifiedRequest(t, admin, pwd, "GET", uri+"?limit=100&"+query, nil)
		w := httptest.NewRecorder()
		api.Router.Mux.ServeHTTP(w, req)
		require.Equal(t, 200, w.Code)

		var jobs []sdk.V2WorkflowRunJob
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &jobs))
		require.Equal(t, strconv.Itoa(len(jobs)), w.Header().Get("X-Total-Count"))

		ids := make([]string, 0, len(jobs))
		for i := range jobs {
			ids = append(ids, jobs[i].ID)
		}
		return ids
	}

	allStatuses := "status=Waiting&status=Scheduling&status=Building&status=Blocked"

	for _, tc := range []struct {
		name     string
		query    string
		expected []string
	}{
		{"no filter keeps the building and waiting jobs", "", []string{waiting.ID, building.ID}},
		{"status", "status=Waiting", []string{waiting.ID}},
		{"project", allStatuses + "&project=" + proj.Key, []string{waiting.ID, building.ID}},
		{"unknown project", allStatuses + "&project=unknown", []string{}},
		{"region", allStatuses + "&region=region-b", []string{building.ID}},
		{"model type", allStatuses + "&modelType=docker", []string{waiting.ID}},
		{"model", allStatuses + "&model=" + url.QueryEscape("library/alpine"), []string{waiting.ID}},
		{"osarch", allStatuses + "&osArch=" + url.QueryEscape("linux/arm64"), []string{building.ID}},
		{"hatchery", allStatuses + "&hatchery=hatchery-b", []string{building.ID}},
		{"initiator", allStatuses + "&initiator=" + admin.Username, []string{waiting.ID, building.ID}},
		{"several values of a key are or-ed", allStatuses + "&region=region-b&region=default", []string{waiting.ID, building.ID}},
		{"different keys are and-ed", allStatuses + "&region=region-b&modelType=docker", []string{}},
		{"free text on the job", allStatuses + "&query=deploy", []string{building.ID}},
		{"free text is case insensitive", allStatuses + "&query=DEPLOY", []string{building.ID}},
		{"free text on the hatchery", allStatuses + "&query=hatchery-b", []string{building.ID}},
		{"free text on the worker model", allStatuses + "&query=alpine", []string{waiting.ID}},
		{"free text does not reach the job definition", allStatuses + "&query=xlarge", []string{}},
		{"all the words of a free text must match", allStatuses + "&query=" + url.QueryEscape("deploy alpine"), []string{}},
		{"free text combines with filters", allStatuses + "&query=deploy&region=region-b", []string{building.ID}},
		{"free text excluded by a filter", allStatuses + "&query=deploy&region=default", []string{}},
		{"like wildcards are escaped", allStatuses + "&query=" + url.QueryEscape("%"), []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.ElementsMatch(t, tc.expected, search(t, tc.query))
		})
	}

	t.Run("a terminated status is refused", func(t *testing.T) {
		req := assets.NewAuthentifiedRequest(t, admin, pwd, "GET", uri+"?status=Success", nil)
		w := httptest.NewRecorder()
		api.Router.Mux.ServeHTTP(w, req)
		require.Equal(t, 400, w.Code)
	})
}

func TestGetQueueFiltersHandler(t *testing.T) {
	api, db, _ := newTestAPI(t)
	ctx := context.TODO()

	db.Exec("DELETE FROM rbac")
	db.Exec("DELETE FROM region")
	db.Exec("DELETE FROM v2_workflow_run_job")

	admin, pwd := assets.InsertAdminUser(t, db)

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
		VCSServer:        vcsServer.Name,
		Repository:       repo.Name,
	}
	require.NoError(t, workflow_v2.InsertRun(ctx, db, &wr))

	newJobRun := func(status sdk.V2WorkflowRunJobStatus, jobID, region string) {
		jobRun := sdk.V2WorkflowRunJob{
			ProjectKey:    proj.Key,
			VCSServer:     vcsServer.Name,
			Repository:    repo.Name,
			WorkflowName:  wr.WorkflowName,
			WorkflowRunID: wr.ID,
			Status:        status,
			JobID:         jobID,
			ModelType:     "docker",
			Region:        region,
			Initiator:     sdk.V2Initiator{UserID: admin.ID, User: admin.Initiator()},
		}
		require.NoError(t, workflow_v2.InsertRunJob(ctx, db, &jobRun))
	}

	newJobRun(sdk.V2WorkflowRunJobStatusWaiting, "job1", "default")
	newJobRun(sdk.V2WorkflowRunJobStatusWaiting, "job2", "region-b")
	newJobRun(sdk.V2WorkflowRunJobStatusBuilding, "job3", "region-b")
	// Terminated, so out of the queue.
	newJobRun(sdk.V2WorkflowRunJobStatusSuccess, "job4", "region-b")

	uri := api.Router.GetRouteV2("GET", api.getQueueFiltersHandler, map[string]string{})
	test.NotEmpty(t, uri)

	filters := func(t *testing.T) []sdk.SearchFilter {
		req := assets.NewAuthentifiedRequest(t, admin, pwd, "GET", uri, nil)
		w := httptest.NewRecorder()
		api.Router.Mux.ServeHTTP(w, req)
		require.Equal(t, 200, w.Code)

		var f []sdk.SearchFilter
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &f))
		return f
	}

	optionsOf := func(fs []sdk.SearchFilter, key string) []string {
		for _, f := range fs {
			if f.Key == key {
				return f.Options
			}
		}
		return nil
	}

	t.Run("lists the values found in the queue, whatever the status", func(t *testing.T) {
		f := filters(t)
		require.ElementsMatch(t, []string{"default", "region-b"}, optionsOf(f, "region"))
		require.ElementsMatch(t, []string{proj.Key}, optionsOf(f, "project"))
		require.ElementsMatch(t, []string{admin.Username}, optionsOf(f, "initiator"))
	})

	t.Run("the enumerated filters offer every value the model knows", func(t *testing.T) {
		f := filters(t)
		require.ElementsMatch(t, sdk.V2WorkflowRunJobQueuedStatuses, optionsOf(f, "status"))
		require.ElementsMatch(t, sdk.AvailableWorkerModelType, optionsOf(f, "modelType"))
	})
}

func TestGetQueueStatsHandler(t *testing.T) {
	api, db, _ := newTestAPI(t)
	ctx := context.TODO()

	db.Exec("DELETE FROM rbac")
	db.Exec("DELETE FROM region")
	db.Exec("DELETE FROM v2_workflow_run_job")

	admin, pwd := assets.InsertAdminUser(t, db)

	projA := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	projB := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, projA.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, projA.Key, vcsServer.ID, "myrepo")

	wr := sdk.V2WorkflowRun{
		Status:           sdk.V2WorkflowRunStatusBuilding,
		ProjectKey:       projA.Key,
		DeprecatedUserID: admin.ID,
		WorkflowName:     sdk.RandomString(10),
		RepositoryID:     repo.ID,
		VCSServerID:      vcsServer.ID,
		VCSServer:        vcsServer.Name,
		Repository:       repo.Name,
	}
	require.NoError(t, workflow_v2.InsertRun(ctx, db, &wr))

	newJobRun := func(projectKey, jobID string, status sdk.V2WorkflowRunJobStatus, hatcheryName string) {
		jobRun := sdk.V2WorkflowRunJob{
			ProjectKey:    projectKey,
			HatcheryName:  hatcheryName,
			VCSServer:     vcsServer.Name,
			Repository:    repo.Name,
			WorkflowName:  wr.WorkflowName,
			WorkflowRunID: wr.ID,
			Status:        status,
			JobID:         jobID,
			ModelType:     "docker",
			Region:        "default",
			Initiator:     sdk.V2Initiator{UserID: admin.ID, User: admin.Initiator()},
		}
		require.NoError(t, workflow_v2.InsertRunJob(ctx, db, &jobRun))
	}

	newJobRun(projA.Key, "job1", sdk.V2WorkflowRunJobStatusWaiting, "")
	newJobRun(projA.Key, "job2", sdk.V2WorkflowRunJobStatusWaiting, "hatchery-a")
	newJobRun(projA.Key, "job3", sdk.V2WorkflowRunJobStatusBuilding, "hatchery-a")
	newJobRun(projB.Key, "job4", sdk.V2WorkflowRunJobStatusWaiting, "")
	// Terminated, so out of the queue.
	newJobRun(projB.Key, "job5", sdk.V2WorkflowRunJobStatusSuccess, "hatchery-a")

	uri := api.Router.GetRouteV2("GET", api.getQueueStatsHandler, map[string]string{})
	test.NotEmpty(t, uri)

	stats := func(t *testing.T, query string) sdk.V2QueueStats {
		req := assets.NewAuthentifiedRequest(t, admin, pwd, "GET", uri+"?"+query, nil)
		w := httptest.NewRecorder()
		api.Router.Mux.ServeHTTP(w, req)
		require.Equal(t, 200, w.Code)

		var s sdk.V2QueueStats
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &s))
		return s
	}

	counts := func(cs []sdk.V2QueueCount) map[string]int64 {
		m := make(map[string]int64, len(cs))
		for _, c := range cs {
			m[c.Value] = c.Count
		}
		return m
	}

	t.Run("counts the queued jobs per status, project, hatchery and region", func(t *testing.T) {
		s := stats(t, "")
		require.Equal(t, map[string]int64{"Waiting": 3, "Building": 1}, counts(s.ByStatus))
		require.Equal(t, map[string]int64{projA.Key: 3, projB.Key: 1}, counts(s.ByProject))
		// The jobs nobody took must not show up under an empty name.
		require.Equal(t, map[string]int64{"hatchery-a": 2}, counts(s.ByHatchery))
		require.Equal(t, map[string]int64{"default": 4}, counts(s.ByRegion))
		// Biggest share first.
		require.Equal(t, "Waiting", s.ByStatus[0].Value)
		require.Equal(t, projA.Key, s.ByProject[0].Value)
	})

	t.Run("the counts describe the queue, not the search", func(t *testing.T) {
		for _, query := range []string{"status=Waiting", "project=" + projA.Key, "region=nowhere"} {
			s := stats(t, query)
			require.Equal(t, map[string]int64{"Waiting": 3, "Building": 1}, counts(s.ByStatus), query)
			require.Equal(t, map[string]int64{projA.Key: 3, projB.Key: 1}, counts(s.ByProject), query)
		}
	})
}

func TestGetJobsRegionalizedQueuedHandler(t *testing.T) {
	api, db, _ := newTestAPI(t)
	ctx := context.TODO()

	db.Exec("DELETE FROM rbac")
	db.Exec("DELETE FROM region")
	db.Exec("DELETE FROM v2_workflow_run_job")

	admin, _ := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, "myrepo")

	wkfName := sdk.RandomString(10)
	wr := sdk.V2WorkflowRun{
		Status:           sdk.V2WorkflowRunStatusBuilding,
		ProjectKey:       proj.Key,
		DeprecatedUserID: admin.ID,
		WorkflowName:     wkfName,
		RepositoryID:     repo.ID,
		VCSServerID:      vcsServer.ID,
		VCSServer:        vcsServer.Name,
		Repository:       repo.Name,
	}
	require.NoError(t, workflow_v2.InsertRun(ctx, db, &wr))

	jobRun := sdk.V2WorkflowRunJob{
		ProjectKey:    proj.Key,
		Status:        sdk.V2WorkflowRunJobStatusWaiting,
		JobID:         "job1",
		ModelType:     "docker",
		ModelOSArch:   "linux/amd64",
		Region:        "default",
		WorkflowRunID: wr.ID,
		Initiator: sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
	}
	require.NoError(t, workflow_v2.InsertRunJob(ctx, db, &jobRun))

	jobRun2 := sdk.V2WorkflowRunJob{
		ProjectKey:    proj.Key,
		Status:        sdk.V2WorkflowRunJobStatusWaiting,
		JobID:         "job2",
		ModelType:     "docker",
		Region:        "default2",
		WorkflowRunID: wr.ID,
		Initiator: sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
	}
	require.NoError(t, workflow_v2.InsertRunJob(ctx, db, &jobRun2))

	jobRun3 := sdk.V2WorkflowRunJob{
		ProjectKey:    proj.Key,
		Status:        sdk.V2WorkflowRunJobStatusWaiting,
		JobID:         "job3",
		ModelType:     "openstack",
		Region:        "default",
		WorkflowRunID: wr.ID,
		Initiator: sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
	}
	require.NoError(t, workflow_v2.InsertRunJob(ctx, db, &jobRun3))

	hatch := sdk.Hatchery{
		ModelType: "docker",
		Name:      sdk.RandomString(10),
	}
	require.NoError(t, hatchery.Insert(ctx, db, &hatch))

	reg := sdk.Region{Name: "default"}
	require.NoError(t, region.Insert(ctx, db, &reg))

	reg2 := sdk.Region{Name: "default2"}
	require.NoError(t, region.Insert(ctx, db, &reg2))

	rbacYaml := `name: perm-default
hatcheries:
- role: %s
  region: default
  hatchery: %s
`
	rbacYaml = fmt.Sprintf(rbacYaml, sdk.HatcheryRoleSpawn, hatch.Name)
	var r sdk.RBAC
	require.NoError(t, yaml.Unmarshal([]byte(rbacYaml), &r))
	r.Hatcheries[0].RegionID = reg.ID
	r.Hatcheries[0].HatcheryID = hatch.ID
	require.NoError(t, rbac.Insert(context.TODO(), db, &r))

	consumer, err := authentication.NewConsumerHatchery(ctx, db, hatch)
	require.NoError(t, err)

	session, err := authentication.NewSession(context.TODO(), db, &consumer.AuthConsumer, authhatch.SessionDuration)
	require.NoError(t, err)
	jwt, err := authentication.NewSessionJWT(session, "")
	require.NoError(t, err)

	// Take Job
	uri := api.Router.GetRouteV2("GET", api.getJobsQueuedRegionalizedHandler, map[string]string{"regionName": "default"})
	test.NotEmpty(t, uri)
	req := assets.NewJWTAuthentifiedRequest(t, jwt, "GET", uri, nil)

	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code)
	var jobRunResponse []sdk.V2WorkflowRunJob
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &jobRunResponse))
	require.Equal(t, 1, len(jobRunResponse))
	require.Equal(t, "job1", jobRunResponse[0].JobID)
}

func TestGetJobHandler(t *testing.T) {
	api, db, _ := newTestAPI(t)
	ctx := context.TODO()

	db.Exec("DELETE FROM rbac")
	db.Exec("DELETE FROM region")
	db.Exec("DELETE FROM v2_workflow_run_job")
	db.Exec("DELETE FROM hatchery")

	admin, _ := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, "myrepo")

	wkfName := sdk.RandomString(10)
	wr := sdk.V2WorkflowRun{
		Status:           sdk.V2WorkflowRunStatusBuilding,
		ProjectKey:       proj.Key,
		DeprecatedUserID: admin.ID,
		WorkflowName:     wkfName,
		RepositoryID:     repo.ID,
		VCSServerID:      vcsServer.ID,
		VCSServer:        vcsServer.Name,
		Repository:       repo.Name,
	}
	require.NoError(t, workflow_v2.InsertRun(ctx, db, &wr))

	jobRun := sdk.V2WorkflowRunJob{
		ProjectKey:    proj.Key,
		Status:        sdk.V2WorkflowRunJobStatusWaiting,
		JobID:         "job1",
		ModelType:     "docker",
		ModelOSArch:   "linux/amd64",
		Region:        "default",
		WorkflowRunID: wr.ID,
		Initiator: sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
	}
	require.NoError(t, workflow_v2.InsertRunJob(ctx, db, &jobRun))

	hatch := sdk.Hatchery{
		ModelType: "docker",
		Name:      sdk.RandomString(10),
	}
	require.NoError(t, hatchery.Insert(ctx, db, &hatch))

	reg := sdk.Region{Name: "default"}
	require.NoError(t, region.Insert(ctx, db, &reg))

	rbacYaml := `name: perm-default
hatcheries:
- role: %s
  region: default
  hatchery: %s
`
	rbacYaml = fmt.Sprintf(rbacYaml, sdk.HatcheryRoleSpawn, hatch.Name)
	var r sdk.RBAC
	require.NoError(t, yaml.Unmarshal([]byte(rbacYaml), &r))
	r.Hatcheries[0].RegionID = reg.ID
	r.Hatcheries[0].HatcheryID = hatch.ID
	require.NoError(t, rbac.Insert(context.TODO(), db, &r))

	consumer, err := authentication.NewConsumerHatchery(ctx, db, hatch)
	require.NoError(t, err)

	session, err := authentication.NewSession(context.TODO(), db, &consumer.AuthConsumer, authhatch.SessionDuration)
	require.NoError(t, err)
	jwt, err := authentication.NewSessionJWT(session, "")
	require.NoError(t, err)

	// Take Job
	vars := map[string]string{
		"runJobID":   jobRun.ID,
		"regionName": "default",
	}
	uri := api.Router.GetRouteV2("GET", api.getJobRunQueueInfoHandler, vars)
	test.NotEmpty(t, uri)
	req := assets.NewJWTAuthentifiedRequest(t, jwt, "GET", uri, nil)

	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code)
	var jobRunResponse sdk.V2QueueJobInfo
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &jobRunResponse))
	require.Equal(t, "job1", jobRunResponse.RunJob.JobID)
}

func TestPostJobRunInfoHandler(t *testing.T) {
	api, db, _ := newTestAPI(t)
	ctx := context.TODO()

	db.Exec("DELETE FROM rbac")
	db.Exec("DELETE FROM region")
	db.Exec("DELETE FROM v2_workflow_run_job")
	db.Exec("DELETE FROM hatchery")

	admin, _ := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, "myrepo")

	wkfName := sdk.RandomString(10)
	wr := sdk.V2WorkflowRun{
		Status:           sdk.V2WorkflowRunStatusBuilding,
		ProjectKey:       proj.Key,
		DeprecatedUserID: admin.ID,
		WorkflowName:     wkfName,
		RepositoryID:     repo.ID,
		VCSServerID:      vcsServer.ID,
		VCSServer:        vcsServer.Name,
		Repository:       repo.Name,
	}
	require.NoError(t, workflow_v2.InsertRun(ctx, db, &wr))

	jobRun := sdk.V2WorkflowRunJob{
		ProjectKey:    proj.Key,
		Status:        sdk.V2WorkflowRunJobStatusWaiting,
		JobID:         "job1",
		ModelType:     "docker",
		ModelOSArch:   "linux/amd64",
		Region:        "default",
		WorkflowRunID: wr.ID,
		Initiator: sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
	}
	require.NoError(t, workflow_v2.InsertRunJob(ctx, db, &jobRun))

	hatch := sdk.Hatchery{
		ModelType: "docker",
		Name:      sdk.RandomString(10),
	}
	require.NoError(t, hatchery.Insert(ctx, db, &hatch))

	reg := sdk.Region{Name: "default"}
	require.NoError(t, region.Insert(ctx, db, &reg))

	rbacYaml := `name: perm-default
hatcheries:
- role: %s
  region: default
  hatchery: %s
`
	rbacYaml = fmt.Sprintf(rbacYaml, sdk.HatcheryRoleSpawn, hatch.Name)
	var r sdk.RBAC
	require.NoError(t, yaml.Unmarshal([]byte(rbacYaml), &r))
	r.Hatcheries[0].RegionID = reg.ID
	r.Hatcheries[0].HatcheryID = hatch.ID
	require.NoError(t, rbac.Insert(context.TODO(), db, &r))

	consumer, err := authentication.NewConsumerHatchery(ctx, db, hatch)
	require.NoError(t, err)

	workerName := "worker" + sdk.RandomString(10)
	_, jwtWorker := assets.InsertWorker(t, ctx, db, consumer, hatch, workerName, jobRun)

	infoToSend := sdk.V2SendJobRunInfo{
		Time:    time.Now(),
		Level:   sdk.WorkflowRunInfoLevelInfo,
		Message: "My message",
	}
	vars := map[string]string{
		"runJobID":   jobRun.ID,
		"regionName": "default",
	}
	uri := api.Router.GetRouteV2("POST", api.postJobRunInfoHandler, vars)
	test.NotEmpty(t, uri)
	req := assets.NewJWTAuthentifiedRequest(t, jwtWorker, "POST", uri, infoToSend)

	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 204, w.Code)

	// Get run info from db
	info, err := workflow_v2.LoadRunJobInfosByRunJobID(ctx, db, jobRun.ID)
	require.NoError(t, err)
	require.Len(t, info, 1)
	require.Equal(t, infoToSend.Message, info[0].Message)
}
