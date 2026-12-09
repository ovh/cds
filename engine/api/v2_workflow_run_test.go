package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	"go.uber.org/mock/gomock"

	"github.com/ovh/cds/engine/api/authentication"
	"github.com/ovh/cds/engine/api/entity"
	"github.com/ovh/cds/engine/api/hatchery"
	"github.com/ovh/cds/engine/api/rbac"
	"github.com/ovh/cds/engine/api/region"
	"github.com/ovh/cds/engine/api/services"
	"github.com/ovh/cds/engine/api/services/mock_services"
	"github.com/ovh/cds/engine/api/test"
	"github.com/ovh/cds/engine/api/test/assets"
	"github.com/ovh/cds/engine/api/workflow_v2"
	"github.com/ovh/cds/sdk"
	"github.com/rockbears/yaml"
	"github.com/stretchr/testify/require"
)

func TestSearchAllWorkflow(t *testing.T) {
	api, db, _ := newTestAPI(t)

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wr := sdk.V2WorkflowRun{
		ProjectKey:   proj.Key,
		VCSServerID:  vcsServer.ID,
		VCSServer:    vcsServer.Name,
		RepositoryID: repo.ID,
		Repository:   repo.Name,
		WorkflowName: sdk.RandomString(10),
		WorkflowSha:  "123",
		WorkflowRef:  "master",
		RunAttempt:   0,
		RunNumber:    1,
		Started:      time.Now(),
		LastModified: time.Now(),
		Status:       sdk.StatusSuccess,
		Initiator: &sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		RunEvent: sdk.V2WorkflowRunEvent{},
		Contexts: sdk.WorkflowRunContext{
			Git: sdk.GitContext{
				Server:     "github",
				Repository: "ovh/cds",
				Ref:        "refs/heads/master",
				Sha:        "123456",
			},
		},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	uri := api.Router.GetRouteV2("GET", api.getWorkflowRunsSearchAllProjectV2Handler, map[string]string{})
	test.NotEmpty(t, uri)
	req := assets.NewAuthentifiedRequest(t, admin, pwd, "GET", uri+"?commit=123456&offset=0&limit=1", nil)
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code)

	var runs []sdk.V2WorkflowRun
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &runs))
	require.Len(t, runs, 1)
	require.Equal(t, wr.ID, runs[0].ID)

}

func TestSearchWorkflowRunsFreeTextQuery(t *testing.T) {
	api, db, _ := newTestAPI(t)

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	newRun := func(workflowName string, gitRepo, ref, author string, annotations map[string]string) sdk.V2WorkflowRun {
		wr := sdk.V2WorkflowRun{
			ProjectKey:   proj.Key,
			VCSServerID:  vcsServer.ID,
			VCSServer:    vcsServer.Name,
			RepositoryID: repo.ID,
			Repository:   repo.Name,
			WorkflowName: workflowName,
			WorkflowSha:  "123",
			WorkflowRef:  "refs/heads/master",
			RunAttempt:   0,
			RunNumber:    1,
			Started:      time.Now(),
			LastModified: time.Now(),
			Status:       sdk.V2WorkflowRunStatusSuccess,
			Initiator: &sdk.V2Initiator{
				UserID: admin.ID,
				User:   admin.Initiator(),
			},
			RunEvent: sdk.V2WorkflowRunEvent{},
			Contexts: sdk.WorkflowRunContext{
				Git: sdk.GitContext{
					Server:     "github",
					Repository: gitRepo,
					Ref:        ref,
					Sha:        "abcdef123456",
					Author:     author,
				},
			},
			Annotations:  annotations,
			WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{}},
		}
		require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))
		return wr
	}

	runAwesome := newRun("my-awesome-workflow", "ovh/cds", "refs/heads/main", "jdoe", map[string]string{"release": "1.2.3"})
	runOther := newRun("other-workflow", "ovh/other-repo", "refs/heads/dev", "asmith", nil)

	uri := api.Router.GetRouteV2("GET", api.getWorkflowRunsSearchV2Handler, map[string]string{"projectKey": proj.Key})
	test.NotEmpty(t, uri)

	search := func(t *testing.T, query string) []string {
		req := assets.NewAuthentifiedRequest(t, admin, pwd, "GET", uri+"?"+query, nil)
		w := httptest.NewRecorder()
		api.Router.Mux.ServeHTTP(w, req)
		require.Equal(t, 200, w.Code)

		var runs []sdk.V2WorkflowRun
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &runs))
		require.Equal(t, strconv.Itoa(len(runs)), w.Header().Get("X-Total-Count"))

		ids := make([]string, 0, len(runs))
		for i := range runs {
			ids = append(ids, runs[i].ID)
		}
		return ids
	}

	for _, tc := range []struct {
		name     string
		query    string
		expected []string
	}{
		{"no query returns everything", "", []string{runOther.ID, runAwesome.ID}},
		{"workflow name", "query=awesome", []string{runAwesome.ID}},
		{"workflow name is case insensitive", "query=AWESOME", []string{runAwesome.ID}},
		{"workflow path", "query=" + url.QueryEscape(vcsServer.Name+"/"+repo.Name), []string{runOther.ID, runAwesome.ID}},
		{"run number", "query=" + url.QueryEscape("other-workflow#1"), []string{runOther.ID}},
		{"git ref", "query=" + url.QueryEscape("refs/heads/dev"), []string{runOther.ID}},
		{"git repository", "query=" + url.QueryEscape("ovh/other-repo"), []string{runOther.ID}},
		{"git author", "query=jdoe", []string{runAwesome.ID}},
		{"initiator", "query=" + url.QueryEscape(admin.Username), []string{runOther.ID, runAwesome.ID}},
		{"annotation value", "query=" + url.QueryEscape("1.2.3"), []string{runAwesome.ID}},
		{"annotation filter", "release=" + url.QueryEscape("1.2.3"), []string{runAwesome.ID}},
		{"annotation filter combined with query", "release=" + url.QueryEscape("1.2.3") + "&query=awesome", []string{runAwesome.ID}},
		{"unmatched annotation filter", "release=" + url.QueryEscape("9.9.9"), []string{}},
		{"all words must match", "query=" + url.QueryEscape("awesome main"), []string{runAwesome.ID}},
		{"words can be given in any order", "query=" + url.QueryEscape("main awesome"), []string{runAwesome.ID}},
		{"unmatched word excludes the run", "query=" + url.QueryEscape("awesome dev"), []string{}},
		{"like wildcards are escaped", "query=" + url.QueryEscape("%"), []string{}},
		{"query combines with filters", "query=workflow&status=Success&ref=" + url.QueryEscape("refs/heads/main"), []string{runAwesome.ID}},
		{"workflow filter", "workflow=" + url.QueryEscape(vcsServer.Name+"/"+repo.Name+"/my-awesome-workflow"), []string{runAwesome.ID}},
		{"commit filter", "commit=abcdef123456", []string{runOther.ID, runAwesome.ID}},
		{"unmatched commit filter", "commit=999999999999", []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.ElementsMatch(t, tc.expected, search(t, tc.query))
		})
	}
}

func TestRunManualJob_WrongGateReviewer(t *testing.T) {
	api, db, _ := newTestAPI(t)

	lambda, pwd := assets.InsertLambdaUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wName := sdk.RandomString(10)
	assets.InsertRBAcWorkflow(t, db, sdk.WorkflowRoleTrigger, proj.Key, "github/"+repo.Name+"/"+wName, *lambda)

	wr := sdk.V2WorkflowRun{
		ProjectKey:   proj.Key,
		VCSServerID:  vcsServer.ID,
		VCSServer:    vcsServer.Name,
		RepositoryID: repo.ID,
		Repository:   repo.Name,
		WorkflowName: wName,
		WorkflowSha:  "123",
		WorkflowRef:  "master",
		RunAttempt:   0,
		RunNumber:    1,
		Started:      time.Now(),
		LastModified: time.Now(),
		Status:       sdk.V2WorkflowRunStatusSuccess,
		Initiator: &sdk.V2Initiator{
			UserID: lambda.ID,
			User:   lambda.Initiator(),
		},
		Contexts: sdk.WorkflowRunContext{
			CDS: sdk.CDSContext{
				WorkflowVCSServer:  vcsServer.Name,
				WorkflowRepository: repo.Name,
			},
			Git: sdk.GitContext{
				Server:     vcsServer.Name,
				Repository: repo.Name,
			},
		},
		RunEvent: sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Gates: map[string]sdk.V2JobGate{
				"preprod": {
					If: "${{gate.approve}}",
					Inputs: map[string]sdk.V2JobGateInput{
						"approve": {
							Type: "boolean",
						},
					},
					Reviewers: sdk.V2JobGateReviewers{
						Users: []string{"foo.bar"},
					},
				},
			},
			Jobs: map[string]sdk.V2Job{
				"job1": {},
				"job2": {
					Gate:  "preprod",
					Needs: []string{"job1"},
				},
				"job3": {
					Needs: []string{"job1"},
				},
				"job4": {
					Needs: []string{"job2"},
				},
				"job5": {
					Needs: []string{"job3"},
				},
				"job6": {
					Needs: []string{"job4", "job5"},
				},
				"job7": {
					Needs: []string{"job6"},
				},
			},
		}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	wrjJob1 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSuccess,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job1",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob1))

	wrjJob2 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSkipped,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job2",
		Job:           wr.WorkflowData.Workflow.Jobs["job2"],
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob2))

	wrjJob3 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSuccess,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job3",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob3))

	wrjJob4 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSuccess,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job4",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob4))

	wrjJob5 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusFail,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job5",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob5))

	wrjJob6 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusFail,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job6",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob6))

	wrjJob7 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSuccess,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job7",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob7))

	// Mock Hook
	s, _ := assets.InsertService(t, db, t.Name()+"_VCS", sdk.TypeHooks)
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	servicesClients := mock_services.NewMockClient(ctrl)
	services.NewClient = func(_ []sdk.Service) services.Client {
		return servicesClients
	}
	defer func() {
		_ = services.Delete(db, s)
		services.NewClient = services.NewDefaultClient
	}()

	servicesClients.EXPECT().
		DoJSONRequest(gomock.Any(), "POST", "/item/duplicate", gomock.Any(), gomock.Any(), gomock.Any()).MaxTimes(3)

	uri := api.Router.GetRouteV2(http.MethodPost, api.postRunJobHandler, map[string]string{
		"projectKey":    proj.Key,
		"workflowRunID": wr.ID,
		"jobIdentifier": "job2",
	})
	test.NotEmpty(t, uri)
	req := assets.NewAuthentifiedRequest(t, lambda, pwd, http.MethodPost, uri, map[string]interface{}{
		"approve": true,
	})
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 403, w.Code)

	body := w.Body.String()
	require.Contains(t, body, "Conditions are not satisfied")
}

func TestRunManualJob_WrongGateCondition(t *testing.T) {
	api, db, _ := newTestAPI(t)

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wr := sdk.V2WorkflowRun{
		ProjectKey:   proj.Key,
		VCSServerID:  vcsServer.ID,
		VCSServer:    vcsServer.Name,
		RepositoryID: repo.ID,
		Repository:   repo.Name,
		WorkflowName: sdk.RandomString(10),
		WorkflowSha:  "123",
		WorkflowRef:  "master",
		RunAttempt:   0,
		RunNumber:    1,
		Started:      time.Now(),
		LastModified: time.Now(),
		Status:       sdk.V2WorkflowRunStatusSuccess,
		Initiator: &sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		RunEvent: sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Gates: map[string]sdk.V2JobGate{
				"preprod": {
					If: "${{gate.approve}}",
					Inputs: map[string]sdk.V2JobGateInput{
						"approve": {
							Type: "boolean",
						},
					},
				},
			},
			Jobs: map[string]sdk.V2Job{
				"job1": {},
				"job2": {
					Gate:  "preprod",
					Needs: []string{"job1"},
				},
				"job3": {
					Needs: []string{"job1"},
				},
				"job4": {
					Needs: []string{"job2"},
				},
				"job5": {
					Needs: []string{"job3"},
				},
				"job6": {
					Needs: []string{"job4", "job5"},
				},
				"job7": {
					Needs: []string{"job6"},
				},
			},
		}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	wrjJob1 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSuccess,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job1",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob1))

	wrjJob2 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSkipped,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job2",
		Job:           wr.WorkflowData.Workflow.Jobs["job2"],
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob2))

	wrjJob3 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSuccess,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job3",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob3))

	wrjJob4 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSuccess,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job4",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob4))

	wrjJob5 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusFail,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job5",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob5))

	wrjJob6 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusFail,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job6",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob6))

	wrjJob7 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSuccess,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job7",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob7))

	// Mock Hook
	s, _ := assets.InsertService(t, db, t.Name()+"_VCS", sdk.TypeHooks)
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	servicesClients := mock_services.NewMockClient(ctrl)
	services.NewClient = func(_ []sdk.Service) services.Client {
		return servicesClients
	}
	defer func() {
		_ = services.Delete(db, s)
		services.NewClient = services.NewDefaultClient
	}()

	servicesClients.EXPECT().
		DoJSONRequest(gomock.Any(), "POST", "/item/duplicate", gomock.Any(), gomock.Any(), gomock.Any()).MaxTimes(3)

	uri := api.Router.GetRouteV2(http.MethodPost, api.postRunJobHandler, map[string]string{
		"projectKey":    proj.Key,
		"workflowRunID": wr.ID,
		"jobIdentifier": "job2",
	})
	test.NotEmpty(t, uri)
	req := assets.NewAuthentifiedRequest(t, admin, pwd, http.MethodPost, uri, map[string]interface{}{
		"approve": false,
	})
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 403, w.Code)
}

func TestRunManualSkippedJob(t *testing.T) {
	api, db, _ := newTestAPI(t)

	_, err := db.Exec("delete from region where name = 'build-test'")
	require.NoError(t, err)

	reg := sdk.Region{Name: "build-test"}
	require.NoError(t, region.Insert(context.TODO(), db, &reg))

	// admin, pwd := assets.InsertAdminUser(t, db)
	lambda, pwd := assets.InsertLambdaUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wName := sdk.RandomString(10)
	assets.InsertRBAcWorkflow(t, db, sdk.WorkflowRoleTrigger, proj.Key, "github/"+repo.Name+"/"+wName, *lambda)

	wr := sdk.V2WorkflowRun{
		ProjectKey:   proj.Key,
		VCSServerID:  vcsServer.ID,
		VCSServer:    vcsServer.Name,
		RepositoryID: repo.ID,
		Repository:   repo.Name,
		WorkflowName: wName,
		WorkflowSha:  "123",
		WorkflowRef:  "master",
		RunAttempt:   0,
		RunNumber:    1,
		Started:      time.Now(),
		LastModified: time.Now(),
		Status:       sdk.V2WorkflowRunStatusSuccess,
		Initiator: &sdk.V2Initiator{
			UserID: lambda.ID,
			User:   lambda.Initiator(),
		},
		Contexts: sdk.WorkflowRunContext{
			CDS: sdk.CDSContext{
				WorkflowVCSServer:  vcsServer.Name,
				WorkflowRepository: repo.Name,
			},
			Git: sdk.GitContext{
				Server:     vcsServer.Name,
				Repository: repo.Name,
			},
		},
		RunEvent: sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Gates: map[string]sdk.V2JobGate{
				"preprod": {
					If: "${{gate.approve}}",
					Inputs: map[string]sdk.V2JobGateInput{
						"approve": {
							Type: "boolean",
						},
					},
				},
			},
			Jobs: map[string]sdk.V2Job{
				"job1": {},
				"job2": {
					Gate:   "preprod",
					Region: "build-test",
					Needs:  []string{"job1"},
					Steps: []sdk.ActionStep{{
						Run: "echo hello",
					}},
				},
				"job3": {
					Needs: []string{"job1"},
				},
				"job4": {
					Needs: []string{"job2"},
				},
				"job5": {
					Needs: []string{"job3"},
				},
				"job6": {
					Needs: []string{"job4", "job5"},
				},
				"job7": {
					Needs: []string{"job6"},
				},
			},
		}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	wrjJob1 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSuccess,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job1",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob1))

	wrjJob2 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSkipped,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job2",
		Job:           wr.WorkflowData.Workflow.Jobs["job2"],
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob2))

	wrjJob3 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSuccess,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job3",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob3))

	wrjJob4 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSuccess,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job4",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob4))

	wrjJob5 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusFail,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job5",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob5))

	wrjJob6 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusFail,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job6",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob6))

	wrjJob7 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSuccess,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job7",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob7))

	// Mock Hook
	s, _ := assets.InsertService(t, db, t.Name()+"_VCS", sdk.TypeHooks)
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	servicesClients := mock_services.NewMockClient(ctrl)
	services.NewClient = func(_ []sdk.Service) services.Client {
		return servicesClients
	}
	defer func() {
		_ = services.Delete(db, s)
		services.NewClient = services.NewDefaultClient
	}()

	servicesClients.EXPECT().
		DoJSONRequest(gomock.Any(), "POST", "/item/duplicate", gomock.Any(), gomock.Any(), gomock.Any()).MaxTimes(3)

	uri := api.Router.GetRouteV2(http.MethodPost, api.postRunJobHandler, map[string]string{
		"projectKey":    proj.Key,
		"workflowRunID": wr.ID,
		"jobIdentifier": "job2",
	})
	test.NotEmpty(t, uri)
	req := assets.NewAuthentifiedRequest(t, lambda, pwd, http.MethodPost, uri, map[string]interface{}{
		"approve": true,
	})
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code)

	// trigger jobs
	require.NoError(t, api.workflowRunV2Trigger(context.TODO(), sdk.V2WorkflowRunEnqueue{
		RunID: wr.ID,
		Initiator: sdk.V2Initiator{
			UserID:         lambda.ID,
			User:           lambda.Initiator(),
			IsAdminWithMFA: true,
		},
	}))

	wrDB, err := workflow_v2.LoadRunByID(context.TODO(), db, wr.ID)
	require.NoError(t, err)
	require.Equal(t, sdk.V2WorkflowRunStatusBuilding, wrDB.Status)
	require.Equal(t, int64(2), wrDB.RunAttempt)

	runjobs, err := workflow_v2.LoadRunJobsByRunID(context.TODO(), db, wrDB.ID, wrDB.RunAttempt)
	require.NoError(t, err)
	require.Equal(t, 4, len(runjobs))

	mapJob := make(map[string]sdk.V2WorkflowRunJob)
	for _, rj := range runjobs {
		mapJob[rj.JobID] = rj
	}

	rJob1, has := mapJob["job1"]
	require.True(t, has)
	require.Equal(t, int64(2), rJob1.RunAttempt)

	rJob3, has := mapJob["job3"]
	require.True(t, has)
	require.Equal(t, int64(2), rJob3.RunAttempt)

	rJob5, has := mapJob["job5"]
	require.True(t, has)
	require.Equal(t, int64(2), rJob5.RunAttempt)

	rJob2, has := mapJob["job2"]
	require.True(t, has)
	require.Equal(t, 2, len(rJob2.GateInputs))
	v, has := rJob2.GateInputs["approve"]
	require.True(t, has)
	require.Equal(t, "true", fmt.Sprintf("%v", v))
	v, has = rJob2.GateInputs["manual"]
	require.True(t, has)
	require.Equal(t, "true", fmt.Sprintf("%v", v))
	require.True(t, rJob2.Initiator.IsAdminWithMFA)
}

func TestRunManualSuccessJob(t *testing.T) {
	api, db, _ := newTestAPI(t)

	_, err := db.Exec("delete from region where name = 'build-test'")
	require.NoError(t, err)

	reg := sdk.Region{Name: "build-test"}
	require.NoError(t, region.Insert(context.TODO(), db, &reg))

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wr := sdk.V2WorkflowRun{
		ProjectKey:   proj.Key,
		VCSServerID:  vcsServer.ID,
		VCSServer:    vcsServer.Name,
		RepositoryID: repo.ID,
		Repository:   repo.Name,
		WorkflowName: sdk.RandomString(10),
		WorkflowSha:  "123",
		WorkflowRef:  "master",
		RunAttempt:   0,
		RunNumber:    1,
		Started:      time.Now(),
		LastModified: time.Now(),
		Status:       sdk.V2WorkflowRunStatusSuccess,
		Initiator: &sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		RunEvent: sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Jobs: map[string]sdk.V2Job{
				"job1": {},
			},
		}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	wrjJob1 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSuccess,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job1",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob1))

	// Mock Hook
	s, _ := assets.InsertService(t, db, t.Name()+"_VCS", sdk.TypeHooks)
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	servicesClients := mock_services.NewMockClient(ctrl)
	services.NewClient = func(_ []sdk.Service) services.Client {
		return servicesClients
	}
	defer func() {
		_ = services.Delete(db, s)
		services.NewClient = services.NewDefaultClient
	}()

	servicesClients.EXPECT().
		DoJSONRequest(gomock.Any(), "POST", "/item/duplicate", gomock.Any(), gomock.Any(), gomock.Any()).MaxTimes(3)

	uri := api.Router.GetRouteV2(http.MethodPost, api.postRunJobHandler, map[string]string{
		"projectKey":    proj.Key,
		"workflowRunID": wr.ID,
		"jobIdentifier": "job1",
	})
	test.NotEmpty(t, uri)
	req := assets.NewAuthentifiedRequest(t, admin, pwd, http.MethodPost, uri, map[string]interface{}{
		"approve": true,
	})
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code)

	// trigger jobs
	require.NoError(t, api.workflowRunV2Trigger(context.TODO(), sdk.V2WorkflowRunEnqueue{
		RunID: wr.ID,
		Initiator: sdk.V2Initiator{
			UserID:         admin.ID,
			User:           admin.Initiator(),
			IsAdminWithMFA: true,
		},
	}))

	wrDB, err := workflow_v2.LoadRunByID(context.TODO(), db, wr.ID)
	require.NoError(t, err)
	require.Equal(t, sdk.V2WorkflowRunStatusBuilding, wrDB.Status)
	require.Equal(t, int64(2), wrDB.RunAttempt)

	runjobs, err := workflow_v2.LoadRunJobsByRunID(context.TODO(), db, wrDB.ID, wrDB.RunAttempt)
	require.NoError(t, err)
	require.Equal(t, 1, len(runjobs))

	mapJob := make(map[string]sdk.V2WorkflowRunJob)
	for _, rj := range runjobs {
		mapJob[rj.JobID] = rj
	}

	rJob1, has := mapJob["job1"]
	require.True(t, has)
	require.Equal(t, int64(2), rJob1.RunAttempt)
}

func TestRunManualFailedJob(t *testing.T) {
	api, db, _ := newTestAPI(t)

	_, err := db.Exec("delete from region where name = 'build-test'")
	require.NoError(t, err)

	reg := sdk.Region{Name: "build-test"}
	require.NoError(t, region.Insert(context.TODO(), db, &reg))

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wr := sdk.V2WorkflowRun{
		ProjectKey:   proj.Key,
		VCSServerID:  vcsServer.ID,
		VCSServer:    vcsServer.Name,
		RepositoryID: repo.ID,
		Repository:   repo.Name,
		WorkflowName: sdk.RandomString(10),
		WorkflowSha:  "123",
		WorkflowRef:  "master",
		RunAttempt:   0,
		RunNumber:    1,
		Started:      time.Now(),
		LastModified: time.Now(),
		Status:       sdk.V2WorkflowRunStatusSuccess,
		Initiator: &sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		RunEvent: sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Jobs: map[string]sdk.V2Job{
				"job1": {},
			},
		}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	wrjJob1 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusFail,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job1",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob1))

	// Mock Hook
	s, _ := assets.InsertService(t, db, t.Name()+"_VCS", sdk.TypeHooks)
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	servicesClients := mock_services.NewMockClient(ctrl)
	services.NewClient = func(_ []sdk.Service) services.Client {
		return servicesClients
	}
	defer func() {
		_ = services.Delete(db, s)
		services.NewClient = services.NewDefaultClient
	}()

	servicesClients.EXPECT().
		DoJSONRequest(gomock.Any(), "POST", "/item/duplicate", gomock.Any(), gomock.Any(), gomock.Any()).MaxTimes(3)

	uri := api.Router.GetRouteV2(http.MethodPost, api.postRunJobHandler, map[string]string{
		"projectKey":    proj.Key,
		"workflowRunID": wr.ID,
		"jobIdentifier": "job1",
	})
	test.NotEmpty(t, uri)
	req := assets.NewAuthentifiedRequest(t, admin, pwd, http.MethodPost, uri, map[string]interface{}{
		"approve": true,
	})
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code)

	// trigger jobs
	require.NoError(t, api.workflowRunV2Trigger(context.TODO(), sdk.V2WorkflowRunEnqueue{
		RunID: wr.ID,
		Initiator: sdk.V2Initiator{
			UserID:         admin.ID,
			User:           admin.Initiator(),
			IsAdminWithMFA: true,
		},
	}))

	wrDB, err := workflow_v2.LoadRunByID(context.TODO(), db, wr.ID)
	require.NoError(t, err)
	require.Equal(t, sdk.V2WorkflowRunStatusBuilding, wrDB.Status)
	require.Equal(t, int64(2), wrDB.RunAttempt)

	runjobs, err := workflow_v2.LoadRunJobsByRunID(context.TODO(), db, wrDB.ID, wrDB.RunAttempt)
	require.NoError(t, err)
	require.Equal(t, 1, len(runjobs))

	mapJob := make(map[string]sdk.V2WorkflowRunJob)
	for _, rj := range runjobs {
		mapJob[rj.JobID] = rj
	}

	rJob1, has := mapJob["job1"]
	require.True(t, has)
	require.Equal(t, int64(2), rJob1.RunAttempt)
}

func TestRunManualSkippedJobWithoutGate(t *testing.T) {
	api, db, _ := newTestAPI(t)

	_, err := db.Exec("delete from region where name = 'build-test'")
	require.NoError(t, err)

	reg := sdk.Region{Name: "build-test"}
	require.NoError(t, region.Insert(context.TODO(), db, &reg))

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wr := sdk.V2WorkflowRun{
		ProjectKey:   proj.Key,
		VCSServerID:  vcsServer.ID,
		VCSServer:    vcsServer.Name,
		RepositoryID: repo.ID,
		Repository:   repo.Name,
		WorkflowName: sdk.RandomString(10),
		WorkflowSha:  "123",
		WorkflowRef:  "master",
		RunAttempt:   0,
		RunNumber:    1,
		Started:      time.Now(),
		LastModified: time.Now(),
		Status:       sdk.V2WorkflowRunStatusSuccess,
		RunEvent:     sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Jobs: map[string]sdk.V2Job{
				"job1": {},
			},
		}},
		Initiator: &sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	wrjJob1 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSkipped,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job1",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob1))

	// Mock Hook
	s, _ := assets.InsertService(t, db, t.Name()+"_VCS", sdk.TypeHooks)
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	servicesClients := mock_services.NewMockClient(ctrl)
	services.NewClient = func(_ []sdk.Service) services.Client {
		return servicesClients
	}
	defer func() {
		_ = services.Delete(db, s)
		services.NewClient = services.NewDefaultClient
	}()

	servicesClients.EXPECT().
		DoJSONRequest(gomock.Any(), "POST", "/item/duplicate", gomock.Any(), gomock.Any(), gomock.Any()).MaxTimes(3)

	uri := api.Router.GetRouteV2(http.MethodPost, api.postRunJobHandler, map[string]string{
		"projectKey":    proj.Key,
		"workflowRunID": wr.ID,
		"jobIdentifier": "job1",
	})
	test.NotEmpty(t, uri)
	req := assets.NewAuthentifiedRequest(t, admin, pwd, http.MethodPost, uri, map[string]interface{}{
		"approve": true,
	})
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 403, w.Code)
}

func TestPutWorkflowRun(t *testing.T) {
	api, db, _ := newTestAPI(t)

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wr := sdk.V2WorkflowRun{
		ProjectKey:   proj.Key,
		VCSServerID:  vcsServer.ID,
		VCSServer:    vcsServer.Name,
		RepositoryID: repo.ID,
		Repository:   repo.Name,
		WorkflowName: sdk.RandomString(10),
		WorkflowSha:  "123",
		WorkflowRef:  "master",
		RunAttempt:   0,
		RunNumber:    1,
		Started:      time.Now(),
		LastModified: time.Now(),
		Status:       sdk.V2WorkflowRunStatusFail,
		Initiator: &sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		RunEvent: sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Jobs: map[string]sdk.V2Job{
				"job1": {},
				"job2": {
					Needs: []string{"job1"},
				},
				"job3": {
					Needs: []string{"job1"},
				},
				"job4": {
					Needs: []string{"job2"},
				},
				"job5": {
					Needs: []string{"job3"},
				},
				"job6": {
					Needs: []string{"job4", "job5"},
				},
				"job7": {
					Needs: []string{"job6"},
				},
			},
		}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	wrjJob1 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSuccess,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job1",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob1))

	wrjJob2 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusFail,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job2",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob2))

	wrjJob3 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSuccess,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job3",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob3))

	wrjJob4 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSuccess,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job4",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob4))

	wrjJob5 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusFail,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job5",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob5))

	wrjJob6 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusFail,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job6",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob6))

	wrjJob7 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSuccess,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job7",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob7))

	// Mock Hook
	s, _ := assets.InsertService(t, db, t.Name()+"_VCS", sdk.TypeHooks)
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	servicesClients := mock_services.NewMockClient(ctrl)
	services.NewClient = func(_ []sdk.Service) services.Client {
		return servicesClients
	}
	defer func() {
		_ = services.Delete(db, s)
		services.NewClient = services.NewDefaultClient
	}()

	servicesClients.EXPECT().
		DoJSONRequest(gomock.Any(), "POST", "/item/duplicate", gomock.Any(), gomock.Any(), gomock.Any()).MaxTimes(2)

	uri := api.Router.GetRouteV2(http.MethodPost, api.postRestartWorkflowRunHandler, map[string]string{
		"projectKey":    proj.Key,
		"workflowRunID": wr.ID,
		"runNumber":     strconv.FormatInt(wr.RunNumber, 10),
	})
	test.NotEmpty(t, uri)
	req := assets.NewAuthentifiedRequest(t, admin, pwd, http.MethodPost, uri, nil)
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code)

	wrDB, err := workflow_v2.LoadRunByID(context.TODO(), db, wr.ID)
	require.NoError(t, err)
	require.Equal(t, sdk.V2WorkflowRunStatusBuilding, wrDB.Status)
	require.Equal(t, int64(2), wrDB.RunAttempt)

	runjobs, err := workflow_v2.LoadRunJobsByRunID(context.TODO(), db, wrDB.ID, wrDB.RunAttempt)
	require.NoError(t, err)
	require.Equal(t, 2, len(runjobs))

	mapJob := make(map[string]sdk.V2WorkflowRunJob)
	for _, rj := range runjobs {
		mapJob[rj.JobID] = rj
	}

	rJob1, has := mapJob["job1"]
	require.True(t, has)
	require.Equal(t, int64(2), rJob1.RunAttempt)

	rJob3, has := mapJob["job3"]
	require.True(t, has)
	require.Equal(t, int64(2), rJob3.RunAttempt)
}

func TestPostRestartWorkflowRun_BuildingRun(t *testing.T) {
	api, db, _ := newTestAPI(t)

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wr := sdk.V2WorkflowRun{
		ProjectKey:   proj.Key,
		VCSServerID:  vcsServer.ID,
		VCSServer:    vcsServer.Name,
		RepositoryID: repo.ID,
		Repository:   repo.Name,
		WorkflowName: sdk.RandomString(10),
		WorkflowSha:  "123",
		WorkflowRef:  "master",
		RunAttempt:   0,
		RunNumber:    1,
		Started:      time.Now(),
		LastModified: time.Now(),
		Status:       sdk.V2WorkflowRunStatusBuilding,
		Initiator: &sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		RunEvent: sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Jobs: map[string]sdk.V2Job{
				"job1": {},
				"job2": {
					Needs: []string{"job1"},
				},
			},
		}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	uri := api.Router.GetRouteV2(http.MethodPost, api.postRestartWorkflowRunHandler, map[string]string{
		"projectKey":    proj.Key,
		"workflowRunID": wr.ID,
	})
	test.NotEmpty(t, uri)
	req := assets.NewAuthentifiedRequest(t, admin, pwd, http.MethodPost, uri, nil)
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 400, w.Code)
}

// A job kept by restarts points at the job run that ran, never at a copy.
func TestRestartWorkflowRun_KeptJobOrigin(t *testing.T) {
	api, db, _ := newTestAPI(t)
	ctx := context.TODO()

	admin, _ := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))
	wr := sdk.V2WorkflowRun{
		ProjectKey:   proj.Key,
		VCSServerID:  vcsServer.ID,
		VCSServer:    vcsServer.Name,
		RepositoryID: repo.ID,
		Repository:   repo.Name,
		WorkflowName: sdk.RandomString(10),
		WorkflowSha:  "123",
		WorkflowRef:  "master",
		RunAttempt:   1,
		RunNumber:    1,
		Started:      time.Now(),
		LastModified: time.Now(),
		Status:       sdk.V2WorkflowRunStatusFail,
		Initiator:    &sdk.V2Initiator{UserID: admin.ID, User: admin.Initiator()},
	}
	require.NoError(t, workflow_v2.InsertRun(ctx, db, &wr))
	ran := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSkipped,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job1",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(ctx, db, &ran))

	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	servicesClients := mock_services.NewMockClient(ctrl)
	services.NewClient = func(_ []sdk.Service) services.Client { return servicesClients }
	defer func() { services.NewClient = services.NewDefaultClient }()
	servicesClients.EXPECT().DoJSONRequest(gomock.Any(), "POST", "/item/duplicate", gomock.Any(), gomock.Any(), gomock.Any()).Times(2)

	kept := ran
	for attempt := int64(2); attempt <= 3; attempt++ {
		require.NoError(t, api.restartWorkflowRun(ctx, db, &wr, map[string]sdk.V2WorkflowRunJob{kept.ID: kept}))
		jobs, err := workflow_v2.LoadRunJobsByRunID(ctx, db, wr.ID, attempt)
		require.NoError(t, err)
		require.Len(t, jobs, 1)
		require.Equal(t, ran.ID, jobs[0].OriginRunJobID)
		kept = jobs[0]
	}
}

func TestPostRestartWorkflowRun_NoFailingJob(t *testing.T) {
	api, db, _ := newTestAPI(t)

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wr := sdk.V2WorkflowRun{
		ProjectKey:   proj.Key,
		VCSServerID:  vcsServer.ID,
		VCSServer:    vcsServer.Name,
		RepositoryID: repo.ID,
		Repository:   repo.Name,
		WorkflowName: sdk.RandomString(10),
		WorkflowSha:  "123",
		WorkflowRef:  "master",
		RunAttempt:   0,
		RunNumber:    1,
		Started:      time.Now(),
		LastModified: time.Now(),
		Status:       sdk.V2WorkflowRunStatusSuccess,
		Initiator: &sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		RunEvent: sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Jobs: map[string]sdk.V2Job{
				"job1": {},
				"job2": {
					Needs: []string{"job1"},
				},
			},
		}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	uri := api.Router.GetRouteV2(http.MethodPost, api.postRestartWorkflowRunHandler, map[string]string{
		"projectKey":    proj.Key,
		"workflowRunID": wr.ID,
	})
	test.NotEmpty(t, uri)
	req := assets.NewAuthentifiedRequest(t, admin, pwd, http.MethodPost, uri, nil)
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 400, w.Code)
}

func TestGetWorkflowRunInfoV2Handler(t *testing.T) {
	api, db, _ := newTestAPI(t)

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wr := sdk.V2WorkflowRun{
		ProjectKey:   proj.Key,
		VCSServerID:  vcsServer.ID,
		VCSServer:    vcsServer.Name,
		RepositoryID: repo.ID,
		Repository:   repo.Name,
		WorkflowName: sdk.RandomString(10),
		WorkflowSha:  "123",
		WorkflowRef:  "master",
		RunAttempt:   0,
		RunNumber:    1,
		Started:      time.Now(),
		LastModified: time.Now(),
		Status:       sdk.V2WorkflowRunStatusBuilding,
		Initiator: &sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		RunEvent: sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Jobs: map[string]sdk.V2Job{
				"job1": {},
				"job2": {
					Needs: []string{"job1"},
				},
			},
		}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	infos := sdk.V2WorkflowRunInfo{
		IssuedAt:      time.Now(),
		Level:         sdk.WorkflowRunInfoLevelInfo,
		Message:       "Coucou",
		WorkflowRunID: wr.ID,
	}
	require.NoError(t, workflow_v2.InsertRunInfo(context.TODO(), db, &infos))

	uri := api.Router.GetRouteV2("GET", api.getWorkflowRunInfoV2Handler, map[string]string{
		"projectKey":    proj.Key,
		"workflowRunID": wr.ID,
		"runNumber":     strconv.FormatInt(wr.RunNumber, 10),
	})
	test.NotEmpty(t, uri)
	req := assets.NewAuthentifiedRequest(t, admin, pwd, "GET", uri, nil)
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code)

	infoDB, err := workflow_v2.LoadRunInfosByRunID(context.TODO(), db, wr.ID)
	require.NoError(t, err)

	require.Equal(t, 1, len(infoDB))
	require.Equal(t, infos.ID, infoDB[0].ID)
}

func TestGetWorkflowRunJobHandler(t *testing.T) {
	api, db, _ := newTestAPI(t)

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wr := sdk.V2WorkflowRun{
		ProjectKey:   proj.Key,
		VCSServerID:  vcsServer.ID,
		VCSServer:    vcsServer.Name,
		RepositoryID: repo.ID,
		Repository:   repo.Name,
		WorkflowName: sdk.RandomString(10),
		WorkflowSha:  "123",
		WorkflowRef:  "master",
		RunAttempt:   1,
		RunNumber:    1,
		Started:      time.Now(),
		LastModified: time.Now(),
		Status:       sdk.V2WorkflowRunStatusBuilding,
		Initiator: &sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		RunEvent: sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Jobs: map[string]sdk.V2Job{
				"job1": {},
				"job2": {
					Needs: []string{"job1"},
				},
			},
		}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	wrj := sdk.V2WorkflowRunJob{
		Job:           sdk.V2Job{},
		WorkflowRunID: wr.ID,
		Initiator: sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		ProjectKey: wr.ProjectKey,
		RunAttempt: wr.RunAttempt,
		JobID:      sdk.RandomString(10),
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrj))

	uri := api.Router.GetRouteV2("GET", api.getWorkflowRunJobHandler, map[string]string{
		"projectKey":    proj.Key,
		"workflowRunID": wr.ID,
		"jobRunID":      wrj.ID,
	})
	test.NotEmpty(t, uri)
	req := assets.NewAuthentifiedRequest(t, admin, pwd, "GET", uri, nil)
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code)

	var rj sdk.V2WorkflowRunJob
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &rj))

	require.Equal(t, wrj.ID, rj.ID)
}

func TestGetWorkflowRunJobInfoHandler(t *testing.T) {
	api, db, _ := newTestAPI(t)

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wr := sdk.V2WorkflowRun{
		ProjectKey:   proj.Key,
		VCSServerID:  vcsServer.ID,
		VCSServer:    vcsServer.Name,
		RepositoryID: repo.ID,
		Repository:   repo.Name,
		WorkflowName: sdk.RandomString(10),
		WorkflowSha:  "123",
		WorkflowRef:  "master",
		RunAttempt:   1,
		RunNumber:    1,
		Started:      time.Now(),
		LastModified: time.Now(),
		Status:       sdk.V2WorkflowRunStatusBuilding,
		Initiator: &sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		RunEvent: sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Jobs: map[string]sdk.V2Job{
				"job1": {},
				"job2": {
					Needs: []string{"job1"},
				},
			},
		}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	wrj := sdk.V2WorkflowRunJob{
		Job:           sdk.V2Job{},
		WorkflowRunID: wr.ID,
		Initiator: sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		ProjectKey: wr.ProjectKey,
		RunAttempt: wr.RunAttempt,
		JobID:      sdk.RandomString(10),
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrj))

	infos := sdk.V2WorkflowRunJobInfo{
		IssuedAt:         time.Now(),
		Level:            sdk.WorkflowRunInfoLevelInfo,
		Message:          "Coucou",
		WorkflowRunJobID: wrj.ID,
		WorkflowRunID:    wrj.WorkflowRunID,
	}
	require.NoError(t, workflow_v2.InsertRunJobInfo(context.TODO(), db, &infos))

	uri := api.Router.GetRouteV2("GET", api.getWorkflowRunJobInfosHandler, map[string]string{
		"projectKey":    proj.Key,
		"workflowRunID": wr.ID,
		"jobRunID":      wrj.ID,
	})
	test.NotEmpty(t, uri)
	req := assets.NewAuthentifiedRequest(t, admin, pwd, "GET", uri, nil)
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code)

	infoDB, err := workflow_v2.LoadRunJobInfosByRunJobID(context.TODO(), db, wrj.ID)
	require.NoError(t, err)

	require.Equal(t, 1, len(infoDB))
	require.Equal(t, infos.ID, infoDB[0].ID)
}

func TestPostJobRunStepHandler(t *testing.T) {
	api, db, _ := newTestAPI(t)
	ctx := context.TODO()

	db.Exec("DELETE FROM rbac")
	db.Exec("DELETE FROM region")

	admin, _ := assets.InsertAdminUser(t, db)

	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wr := sdk.V2WorkflowRun{
		ProjectKey:   proj.Key,
		VCSServerID:  vcsServer.ID,
		VCSServer:    vcsServer.Name,
		RepositoryID: repo.ID,
		Repository:   repo.Name,
		WorkflowName: sdk.RandomString(10),
		WorkflowSha:  "123",
		WorkflowRef:  "master",
		RunAttempt:   0,
		RunNumber:    1,
		Started:      time.Now(),
		LastModified: time.Now(),
		Status:       sdk.V2WorkflowRunStatusBuilding,
		Initiator: &sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		RunEvent: sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Jobs: map[string]sdk.V2Job{
				"job1": {},
				"job2": {
					Needs: []string{"job1"},
				},
			},
		}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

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

	hatchConsumer, err := authentication.NewConsumerHatchery(ctx, db, hatch)
	require.NoError(t, err)

	wrj := sdk.V2WorkflowRunJob{
		Job:           sdk.V2Job{},
		WorkflowRunID: wr.ID,
		Initiator: sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		ProjectKey:   wr.ProjectKey,
		JobID:        sdk.RandomString(10),
		Region:       reg.Name,
		HatcheryName: hatch.Name,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrj))

	workerName := sdk.RandomString(10)
	_, jwtWorker := assets.InsertWorker(t, ctx, db, hatchConsumer, hatch, workerName, wrj)

	steps := sdk.JobStepsStatus{}
	steps["job1"] = sdk.JobStepStatus{
		Outcome:    sdk.StatusFail,
		Conclusion: sdk.StatusSuccess,
	}

	uri := api.Router.GetRouteV2("POST", api.postJobRunStepHandler, map[string]string{"regionName": "default", "runJobID": wrj.ID})
	test.NotEmpty(t, uri)
	req := assets.NewJWTAuthentifiedRequest(t, jwtWorker, "POST", uri, steps)
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 204, w.Code)

	runJobDB, err := workflow_v2.LoadRunJobByRunIDAndID(ctx, db, wr.ID, wrj.ID)
	require.NoError(t, err)
	require.Equal(t, 1, len(runJobDB.StepsStatus))
	require.Equal(t, sdk.V2WorkflowRunJobStatusSuccess, runJobDB.StepsStatus["job1"].Conclusion)
}

func TestGetWorkflowRunJobLogsLinksV2Handler(t *testing.T) {
	api, db, _ := newTestAPI(t)

	db.Exec("DELETE FROM service")

	s := sdk.Service{CanonicalService: sdk.CanonicalService{Type: "cdn", Config: map[string]interface{}{
		"public_http": "http://lolcat.io",
	}}}
	require.NoError(t, services.Insert(context.TODO(), db, &s))

	admin, pwd := assets.InsertAdminUser(t, db)

	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wr := sdk.V2WorkflowRun{
		ProjectKey:   proj.Key,
		VCSServerID:  vcsServer.ID,
		VCSServer:    vcsServer.Name,
		RepositoryID: repo.ID,
		Repository:   repo.Name,
		WorkflowName: sdk.RandomString(10),
		WorkflowSha:  "123",
		WorkflowRef:  "master",
		RunAttempt:   1,
		RunNumber:    1,
		Started:      time.Now(),
		LastModified: time.Now(),
		Status:       sdk.V2WorkflowRunStatusBuilding,
		Initiator: &sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		RunEvent: sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Jobs: map[string]sdk.V2Job{
				"job1": {},
				"job2": {
					Needs: []string{"job1"},
				},
			},
		}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	wrj := sdk.V2WorkflowRunJob{
		Job:           sdk.V2Job{},
		WorkflowRunID: wr.ID,
		Initiator: sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		ProjectKey: wr.ProjectKey,
		RunAttempt: wr.RunAttempt,
		JobID:      sdk.RandomString(10),
		StepsStatus: sdk.JobStepsStatus{
			"step1": {
				Outcome:    sdk.StatusSuccess,
				Conclusion: sdk.StatusSuccess,
			},
		},
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrj))

	uriGet := api.Router.GetRouteV2("GET", api.getWorkflowRunJobLogsLinksV2Handler, map[string]string{
		"projectKey":    proj.Key,
		"workflowRunID": wr.ID,
		"jobRunID":      wrj.ID,
	})
	test.NotEmpty(t, uriGet)
	reqGet := assets.NewAuthentifiedRequest(t, admin, pwd, "GET", uriGet, nil)
	wGet := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(wGet, reqGet)
	require.Equal(t, 200, wGet.Code)

	var links sdk.CDNLogLinks
	require.NoError(t, json.Unmarshal(wGet.Body.Bytes(), &links))
	t.Logf("%+v", links)
}

func TestGetWorkflowRunJobsV2Handler(t *testing.T) {
	api, db, _ := newTestAPI(t)

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wr := sdk.V2WorkflowRun{
		ProjectKey:   proj.Key,
		VCSServerID:  vcsServer.ID,
		VCSServer:    vcsServer.Name,
		RepositoryID: repo.ID,
		Repository:   repo.Name,
		WorkflowName: sdk.RandomString(10),
		WorkflowSha:  "123",
		WorkflowRef:  "master",
		RunAttempt:   1,
		RunNumber:    1,
		Started:      time.Now(),
		LastModified: time.Now(),
		Status:       sdk.V2WorkflowRunStatusBuilding,
		Initiator: &sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		RunEvent: sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Jobs: map[string]sdk.V2Job{
				"job1": {},
				"job2": {
					Needs: []string{"job1"},
				},
			},
		}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	wrj := sdk.V2WorkflowRunJob{
		Job:           sdk.V2Job{},
		WorkflowRunID: wr.ID,
		Initiator: sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		ProjectKey: wr.ProjectKey,
		RunAttempt: wr.RunAttempt,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrj))

	uriGet := api.Router.GetRouteV2("GET", api.getWorkflowRunJobsV2Handler, map[string]string{
		"projectKey":    proj.Key,
		"workflowRunID": wr.ID,
	})
	test.NotEmpty(t, uriGet)
	reqGet := assets.NewAuthentifiedRequest(t, admin, pwd, "GET", uriGet, nil)
	wGet := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(wGet, reqGet)
	require.Equal(t, 200, wGet.Code)

	var jobs []sdk.V2WorkflowRunJob
	require.NoError(t, json.Unmarshal(wGet.Body.Bytes(), &jobs))
	require.Equal(t, 1, len(jobs))
	require.Equal(t, wrj.ID, jobs[0].ID)
}

func TestPostStopWorkflowRunHandler(t *testing.T) {
	api, db, _ := newTestAPI(t)

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wr := sdk.V2WorkflowRun{
		ProjectKey:   proj.Key,
		VCSServerID:  vcsServer.ID,
		VCSServer:    vcsServer.Name,
		RepositoryID: repo.ID,
		Repository:   repo.Name,
		WorkflowName: sdk.RandomString(10),
		WorkflowSha:  "123",
		WorkflowRef:  "master",
		RunAttempt:   0,
		RunNumber:    1,
		Started:      time.Now(),
		LastModified: time.Now(),
		Status:       sdk.V2WorkflowRunStatusBuilding,
		Initiator: &sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		RunEvent: sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Jobs: map[string]sdk.V2Job{
				"job1": {},
				"job2": {
					Needs: []string{"job1"},
				},
			},
		}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	wrj := sdk.V2WorkflowRunJob{
		Job:           sdk.V2Job{},
		WorkflowRunID: wr.ID,
		Initiator: sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		ProjectKey: wr.ProjectKey,
		RunNumber:  wr.RunNumber,
		RunAttempt: wr.RunAttempt,
		Status:     sdk.V2WorkflowRunJobStatusBuilding,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrj))

	s, _ := assets.InsertService(t, db, t.Name()+"_VCS", sdk.TypeHooks)
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	servicesClients := mock_services.NewMockClient(ctrl)
	services.NewClient = func(_ []sdk.Service) services.Client {
		return servicesClients
	}
	defer func() {
		_ = services.Delete(db, s)
		services.NewClient = services.NewDefaultClient
	}()

	servicesClients.EXPECT().DoJSONRequest(gomock.Any(), "POST", "/v2/workflow/outgoing", gomock.Any(), gomock.Any())

	ctx, cancel := context.WithTimeout(context.TODO(), 5*time.Second)
	go api.V2WorkflowRunEngineDequeue(ctx)

	uri := api.Router.GetRouteV2("POST", api.postStopWorkflowRunHandler, map[string]string{
		"projectKey":    proj.Key,
		"workflowRunID": wr.ID,
	})
	test.NotEmpty(t, uri)
	req := assets.NewAuthentifiedRequest(t, admin, pwd, "POST", uri, nil)
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 204, w.Code)

	enqueueRequest := sdk.V2WorkflowRunEnqueue{
		RunID:     wr.ID,
		Initiator: *wr.Initiator,
		Status:    sdk.V2WorkflowRunStatusStopped,
	}
	require.NoError(t, api.workflowRunV2Trigger(context.Background(), enqueueRequest))

	nbRetry := 10
	for i := 0; i < nbRetry; i++ {
		wrDB, err := workflow_v2.LoadRunByID(context.TODO(), db, wr.ID)
		require.NoError(t, err)
		if wrDB.Status != sdk.V2WorkflowRunStatusStopped {
			if i == nbRetry-1 {
				t.Fail()
			}
			time.Sleep(1 * time.Second)
		} else {
			break
		}
	}
	cancel()

	rjDB, err := workflow_v2.LoadRunJobByRunIDAndID(context.TODO(), db, wr.ID, wrj.ID)
	require.NoError(t, err)
	require.Equal(t, sdk.V2WorkflowRunJobStatusStopped, rjDB.Status)
}

func TestPostStopJobHandler(t *testing.T) {
	api, db, _ := newTestAPI(t)

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wr := sdk.V2WorkflowRun{
		ProjectKey:   proj.Key,
		VCSServerID:  vcsServer.ID,
		VCSServer:    vcsServer.Name,
		RepositoryID: repo.ID,
		Repository:   repo.Name,
		WorkflowName: sdk.RandomString(10),
		WorkflowSha:  "123",
		WorkflowRef:  "master",
		RunAttempt:   1,
		RunNumber:    1,
		Started:      time.Now(),
		LastModified: time.Now(),
		Status:       sdk.V2WorkflowRunStatusBuilding,
		Initiator: &sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		RunEvent: sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Jobs: map[string]sdk.V2Job{
				"job1": {},
				"job2": {
					Needs: []string{"job1"},
				},
			},
		}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	wrj := sdk.V2WorkflowRunJob{
		JobID:         sdk.RandomString(10),
		Job:           sdk.V2Job{},
		WorkflowRunID: wr.ID,
		Initiator: sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		ProjectKey: wr.ProjectKey,
		Status:     sdk.V2WorkflowRunJobStatusBuilding,
		RunAttempt: wr.RunAttempt,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrj))

	uri := api.Router.GetRouteV2("POST", api.postStopJobHandler, map[string]string{
		"projectKey":    proj.Key,
		"workflowRunID": wr.ID,
		"jobIdentifier": wrj.JobID,
	})
	test.NotEmpty(t, uri)
	req := assets.NewAuthentifiedRequest(t, admin, pwd, "POST", uri, nil)
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 204, w.Code)

	// Workflow must be re-enqueued
	wrDB, err := workflow_v2.LoadRunByID(context.TODO(), db, wr.ID)
	require.NoError(t, err)
	require.Equal(t, sdk.V2WorkflowRunStatusBuilding, wrDB.Status)

	rjDB, err := workflow_v2.LoadRunJobByRunIDAndID(context.TODO(), db, wr.ID, wrj.ID)
	require.NoError(t, err)
	require.Equal(t, sdk.V2WorkflowRunJobStatusStopped, rjDB.Status)
}

func TestPostWorkflowRunHandler(t *testing.T) {
	api, db, _ := newTestAPI(t)

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	e := sdk.Entity{
		Initiator:           &sdk.V2Initiator{UserID: admin.ID, User: admin.Initiator()},
		Name:                sdk.RandomString(10),
		Type:                sdk.EntityTypeWorkflow,
		ProjectKey:          proj.Key,
		Ref:                 "refs/heads/master",
		Commit:              "HEAD",
		ProjectRepositoryID: repo.ID,
		Head:                true,
		Data: `name: MyFirstWorkflow
jobs:
  myFirstJob:
    name: This is my first job
    worker_model: buildpack-deps-buster
    region: default
    steps:
      - run: |-
          echo "It is my first step"`,
	}
	require.NoError(t, entity.Insert(context.TODO(), db, &e))

	// Mock Hook
	s, _ := assets.InsertService(t, db, t.Name()+"_HOOKS", sdk.TypeHooks)
	s2, _ := assets.InsertService(t, db, t.Name()+"_VCS", sdk.TypeVCS)
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	servicesClients := mock_services.NewMockClient(ctrl)
	services.NewClient = func(_ []sdk.Service) services.Client {
		return servicesClients
	}
	defer func() {
		_ = services.Delete(db, s)
		_ = services.Delete(db, s2)
		services.NewClient = services.NewDefaultClient
	}()

	servicesClients.EXPECT().
		DoJSONRequest(gomock.Any(), "POST", "/v2/workflow/manual", gomock.Any(), gomock.Any(), gomock.Any()).Times(1)

	servicesClients.EXPECT().
		DoJSONRequest(gomock.Any(), "GET", "/vcs/github/repos/"+repo.Name+"/branches/?branch=&default=true", gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(
			func(ctx context.Context, method, path string, in interface{}, out interface{}, _ interface{}) (http.Header, int, error) {
				b := &sdk.VCSBranch{
					Default:      true,
					DisplayID:    "master",
					ID:           "refs/heads/master",
					LatestCommit: "HEAD",
				}
				*(out.(*sdk.VCSBranch)) = *b
				return nil, 200, nil
			},
		).Times(1)

	vars := map[string]string{
		"projectKey":           proj.Key,
		"vcsIdentifier":        vcsServer.ID,
		"repositoryIdentifier": repo.ID,
		"workflow":             e.Name,
	}

	uri := api.Router.GetRouteV2("POST", api.postWorkflowRunV2Handler, vars)
	test.NotEmpty(t, uri)
	req := assets.NewAuthentifiedRequest(t, admin, pwd, "POST", uri, map[string]interface{}{
		"branch": "main",
		"sha":    "123456",
	})
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 201, w.Code)
}

func TestRunManualJob_GateArrayInput(t *testing.T) {
	api, db, _ := newTestAPI(t)

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wr := sdk.V2WorkflowRun{
		ProjectKey:         proj.Key,
		VCSServerID:        vcsServer.ID,
		VCSServer:          vcsServer.Name,
		RepositoryID:       repo.ID,
		Repository:         repo.Name,
		WorkflowName:       sdk.RandomString(10),
		WorkflowSha:        "123",
		WorkflowRef:        "master",
		RunAttempt:         0,
		RunNumber:          1,
		Started:            time.Now(),
		LastModified:       time.Now(),
		Status:             sdk.V2WorkflowRunStatusSuccess,
		DeprecatedUserID:   admin.ID,
		DeprecatedUsername: admin.Username,
		Initiator:          &sdk.V2Initiator{UserID: admin.ID, User: admin.Initiator()},
		RunEvent:           sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Gates: map[string]sdk.V2JobGate{
				"preprod": {
					If: "${{gate.approve == 'foo'}}",
					Inputs: map[string]sdk.V2JobGateInput{
						"approve": {
							Options: &sdk.V2JobGateOptions{
								Values: []interface{}{"foo", "boo"},
							},
						},
					},
				},
			},
			Jobs: map[string]sdk.V2Job{
				"job1": {
					Gate: "preprod",
				},
			},
		}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	wrjJob1 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSkipped,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job1",
		RunAttempt:    wr.RunAttempt,
		Job:           wr.WorkflowData.Workflow.Jobs["job1"],
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob1))

	// Mock Hook
	s, _ := assets.InsertService(t, db, t.Name()+"_VCS", sdk.TypeHooks)
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	servicesClients := mock_services.NewMockClient(ctrl)
	services.NewClient = func(_ []sdk.Service) services.Client {
		return servicesClients
	}
	defer func() {
		_ = services.Delete(db, s)
		services.NewClient = services.NewDefaultClient
	}()

	servicesClients.EXPECT().
		DoJSONRequest(gomock.Any(), "POST", "/item/duplicate", gomock.Any(), gomock.Any(), gomock.Any()).MaxTimes(3)

	uri := api.Router.GetRouteV2(http.MethodPost, api.postRunJobHandler, map[string]string{
		"projectKey":    proj.Key,
		"workflowRunID": wr.ID,
		"jobIdentifier": "job1",
	})
	test.NotEmpty(t, uri)
	req := assets.NewAuthentifiedRequest(t, admin, pwd, http.MethodPost, uri, map[string]interface{}{
		"approve": "foo",
	})
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code)
}

func TestRunManualJob_GateArrayWrongValue(t *testing.T) {
	api, db, _ := newTestAPI(t)

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wr := sdk.V2WorkflowRun{
		ProjectKey:         proj.Key,
		VCSServerID:        vcsServer.ID,
		VCSServer:          vcsServer.Name,
		RepositoryID:       repo.ID,
		Repository:         repo.Name,
		WorkflowName:       sdk.RandomString(10),
		WorkflowSha:        "123",
		WorkflowRef:        "master",
		RunAttempt:         0,
		RunNumber:          1,
		Started:            time.Now(),
		LastModified:       time.Now(),
		Status:             sdk.V2WorkflowRunStatusSuccess,
		DeprecatedUserID:   admin.ID,
		DeprecatedUsername: admin.Username,
		Initiator:          &sdk.V2Initiator{UserID: admin.ID, User: admin.Initiator()},
		RunEvent:           sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Gates: map[string]sdk.V2JobGate{
				"preprod": {
					If: "${{gate.approve == 'foo'}}",
					Inputs: map[string]sdk.V2JobGateInput{
						"approve": {
							Options: &sdk.V2JobGateOptions{
								Values: []interface{}{"foo", "boo"},
							},
						},
					},
				},
			},
			Jobs: map[string]sdk.V2Job{
				"job1": {
					Gate: "preprod",
				},
			},
		}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	wrjJob1 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSkipped,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job1",
		RunAttempt:    wr.RunAttempt,
		Job:           wr.WorkflowData.Workflow.Jobs["job1"],
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob1))

	// Mock Hook
	s, _ := assets.InsertService(t, db, t.Name()+"_VCS", sdk.TypeHooks)
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	servicesClients := mock_services.NewMockClient(ctrl)
	services.NewClient = func(_ []sdk.Service) services.Client {
		return servicesClients
	}
	defer func() {
		_ = services.Delete(db, s)
		services.NewClient = services.NewDefaultClient
	}()

	servicesClients.EXPECT().
		DoJSONRequest(gomock.Any(), "POST", "/item/duplicate", gomock.Any(), gomock.Any(), gomock.Any()).MaxTimes(3)

	uri := api.Router.GetRouteV2(http.MethodPost, api.postRunJobHandler, map[string]string{
		"projectKey":    proj.Key,
		"workflowRunID": wr.ID,
		"jobIdentifier": "job1",
	})
	test.NotEmpty(t, uri)
	req := assets.NewAuthentifiedRequest(t, admin, pwd, http.MethodPost, uri, map[string]interface{}{
		"approve": "toto",
	})
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 400, w.Code)
}

func TestRunManualJob_GateArrayMultipleValues(t *testing.T) {
	api, db, _ := newTestAPI(t)

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wr := sdk.V2WorkflowRun{
		ProjectKey:         proj.Key,
		VCSServerID:        vcsServer.ID,
		VCSServer:          vcsServer.Name,
		RepositoryID:       repo.ID,
		Repository:         repo.Name,
		WorkflowName:       sdk.RandomString(10),
		WorkflowSha:        "123",
		WorkflowRef:        "master",
		RunAttempt:         0,
		RunNumber:          1,
		Started:            time.Now(),
		LastModified:       time.Now(),
		Status:             sdk.V2WorkflowRunStatusSuccess,
		DeprecatedUserID:   admin.ID,
		DeprecatedUsername: admin.Username,
		Initiator:          &sdk.V2Initiator{UserID: admin.ID, User: admin.Initiator()},
		RunEvent:           sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Gates: map[string]sdk.V2JobGate{
				"preprod": {
					If: "${{gate.approve[0] == 'foo' && gate.approve[1] == 'bar'}}",
					Inputs: map[string]sdk.V2JobGateInput{
						"approve": {
							Options: &sdk.V2JobGateOptions{
								Multiple: true,
								Values:   []interface{}{"foo", "bar"},
							},
						},
					},
				},
			},
			Jobs: map[string]sdk.V2Job{
				"job1": {
					Gate: "preprod",
				},
			},
		}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	wrjJob1 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSkipped,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job1",
		RunAttempt:    wr.RunAttempt,
		Job:           wr.WorkflowData.Workflow.Jobs["job1"],
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob1))

	// Mock Hook
	s, _ := assets.InsertService(t, db, t.Name()+"_VCS", sdk.TypeHooks)
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	servicesClients := mock_services.NewMockClient(ctrl)
	services.NewClient = func(_ []sdk.Service) services.Client {
		return servicesClients
	}
	defer func() {
		_ = services.Delete(db, s)
		services.NewClient = services.NewDefaultClient
	}()

	servicesClients.EXPECT().
		DoJSONRequest(gomock.Any(), "POST", "/item/duplicate", gomock.Any(), gomock.Any(), gomock.Any()).MaxTimes(3)

	uri := api.Router.GetRouteV2(http.MethodPost, api.postRunJobHandler, map[string]string{
		"projectKey":    proj.Key,
		"workflowRunID": wr.ID,
		"jobIdentifier": "job1",
	})
	test.NotEmpty(t, uri)
	req := assets.NewAuthentifiedRequest(t, admin, pwd, http.MethodPost, uri, map[string]interface{}{
		"approve": []interface{}{"foo", "bar"},
	})
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code)
}

func TestRunManualJob_GateArrayMultipleValuesButWrong(t *testing.T) {
	api, db, _ := newTestAPI(t)

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wr := sdk.V2WorkflowRun{
		ProjectKey:         proj.Key,
		VCSServerID:        vcsServer.ID,
		VCSServer:          vcsServer.Name,
		RepositoryID:       repo.ID,
		Repository:         repo.Name,
		WorkflowName:       sdk.RandomString(10),
		WorkflowSha:        "123",
		WorkflowRef:        "master",
		RunAttempt:         0,
		RunNumber:          1,
		Started:            time.Now(),
		LastModified:       time.Now(),
		Status:             sdk.V2WorkflowRunStatusSuccess,
		DeprecatedUserID:   admin.ID,
		DeprecatedUsername: admin.Username,
		Initiator:          &sdk.V2Initiator{UserID: admin.ID, User: admin.Initiator()},
		RunEvent:           sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Gates: map[string]sdk.V2JobGate{
				"preprod": {
					If: "${{gate.approve[0] == 'foo' && gate.approve[1] == 'bar'}}",
					Inputs: map[string]sdk.V2JobGateInput{
						"approve": {
							Options: &sdk.V2JobGateOptions{
								Multiple: true,
								Values:   []interface{}{"foo", "bar"},
							},
						},
					},
				},
			},
			Jobs: map[string]sdk.V2Job{
				"job1": {
					Gate: "preprod",
				},
			},
		}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	wrjJob1 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSkipped,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job1",
		RunAttempt:    wr.RunAttempt,
		Job:           wr.WorkflowData.Workflow.Jobs["job1"],
		Initiator:     sdk.V2Initiator{UserID: admin.ID, User: admin.Initiator()},
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob1))

	// Mock Hook
	s, _ := assets.InsertService(t, db, t.Name()+"_VCS", sdk.TypeHooks)
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	servicesClients := mock_services.NewMockClient(ctrl)
	services.NewClient = func(_ []sdk.Service) services.Client {
		return servicesClients
	}
	defer func() {
		_ = services.Delete(db, s)
		services.NewClient = services.NewDefaultClient
	}()

	servicesClients.EXPECT().
		DoJSONRequest(gomock.Any(), "POST", "/item/duplicate", gomock.Any(), gomock.Any(), gomock.Any()).MaxTimes(3)

	uri := api.Router.GetRouteV2(http.MethodPost, api.postRunJobHandler, map[string]string{
		"projectKey":    proj.Key,
		"workflowRunID": wr.ID,
		"jobIdentifier": "job1",
	})
	test.NotEmpty(t, uri)
	req := assets.NewAuthentifiedRequest(t, admin, pwd, http.MethodPost, uri, map[string]interface{}{
		"approve": []interface{}{"foo", "bar", "boo"},
	})
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 400, w.Code)
}

func TestPostWorkflowRunHandler_JobInputs(t *testing.T) {
	api, db, _ := newTestAPI(t)

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	e := sdk.Entity{
		Initiator:           &sdk.V2Initiator{UserID: admin.ID, User: admin.Initiator()},
		Name:                sdk.RandomString(10),
		Type:                sdk.EntityTypeWorkflow,
		ProjectKey:          proj.Key,
		Ref:                 "refs/heads/master",
		Commit:              "HEAD",
		ProjectRepositoryID: repo.ID,
		Head:                true,
		Data: `name: MyFirstWorkflow
gates:
  mygate:
    if: gate.zone != ''
    inputs:
      zone:
        type: string
jobs:
  jobNoGate:
    name: This is my first job
    worker_model: buildpack-deps-buster
    region: default
    steps:
      - run: |-
          echo "It is my first step"
  jobWithGate:
    gate: mygate
    name: This is my first job
    worker_model: buildpack-deps-buster
    region: default
    steps:
      - run: |-
          echo "It is my first step"
  jobWithNeeds:
    gate: mygate
    needs: [jobWithGate]
    name: This is my first job
    worker_model: buildpack-deps-buster
    region: default
    steps:
      - run: |-
          echo "It is my first step"`,
	}
	require.NoError(t, entity.Insert(context.TODO(), db, &e))

	// Mock Hook
	s, _ := assets.InsertService(t, db, t.Name()+"_HOOKS", sdk.TypeHooks)
	s2, _ := assets.InsertService(t, db, t.Name()+"_VCS", sdk.TypeVCS)
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	servicesClients := mock_services.NewMockClient(ctrl)
	services.NewClient = func(_ []sdk.Service) services.Client {
		return servicesClients
	}
	defer func() {
		_ = services.Delete(db, s)
		_ = services.Delete(db, s2)
		services.NewClient = services.NewDefaultClient
	}()

	servicesClients.EXPECT().
		DoJSONRequest(gomock.Any(), "POST", "/v2/workflow/manual", gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes()

	servicesClients.EXPECT().
		DoJSONRequest(gomock.Any(), "GET", "/vcs/github/repos/"+repo.Name+"/branches/?branch=&default=true", gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(
			func(ctx context.Context, method, path string, in interface{}, out interface{}, _ interface{}) (http.Header, int, error) {
				b := &sdk.VCSBranch{
					Default:      true,
					DisplayID:    "master",
					ID:           "refs/heads/master",
					LatestCommit: "HEAD",
				}
				*(out.(*sdk.VCSBranch)) = *b
				return nil, 200, nil
			},
		).AnyTimes()

	vars := map[string]string{
		"projectKey":           proj.Key,
		"vcsIdentifier":        vcsServer.ID,
		"repositoryIdentifier": repo.ID,
		"workflow":             e.Name,
	}

	payload := sdk.V2WorkflowRunManualRequest{
		Branch: "main",
		Sha:    "123456",
	}

	tests := []struct {
		name   string
		inputs map[string]sdk.GateInputs
		err    string
	}{
		{
			name: "Job with no gate",
			inputs: map[string]sdk.GateInputs{
				"jobNoGate": {
					"zone": "zone1",
				},
			},
			err: `unable to send input to a job without a gate \"jobNoGate\"`,
		},
		{
			name: "Non root job",
			inputs: map[string]sdk.GateInputs{
				"jobWithNeeds": {
					"zone": "zone1",
				},
			},
			err: `unable to send input to a non root job \"jobWithNeeds\"`,
		},
		{
			name: "Non existing job",
			inputs: map[string]sdk.GateInputs{
				"unknown": {
					"zone": "zone1",
				},
			},
			err: `job \"unknown\" not found in workflow`,
		},
		{
			name: "wrong inputs",
			inputs: map[string]sdk.GateInputs{
				"jobWithGate": {
					"zaune": "zone1",
				},
			},
			err: `input \"zaune\" not found in gate \"mygate\" of job \"jobWithGate\"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			payload.JobInputs = tt.inputs

			uri := api.Router.GetRouteV2("POST", api.postWorkflowRunV2Handler, vars)
			test.NotEmpty(t, uri)
			payload.JobInputs = tt.inputs
			req := assets.NewAuthentifiedRequest(t, admin, pwd, "POST", uri, payload)
			w := httptest.NewRecorder()
			api.Router.Mux.ServeHTTP(w, req)
			require.Equal(t, 400, w.Code)
			require.Contains(t, w.Body.String(), tt.err)
		})
	}
}

func TestPostStartJobWorkflowRunHandler_RunningWorkflow(t *testing.T) {
	api, db, _ := newTestAPI(t)

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wr := sdk.V2WorkflowRun{
		ProjectKey:   proj.Key,
		VCSServerID:  vcsServer.ID,
		VCSServer:    vcsServer.Name,
		RepositoryID: repo.ID,
		Repository:   repo.Name,
		WorkflowName: sdk.RandomString(10),
		WorkflowSha:  "123",
		WorkflowRef:  "master",
		RunAttempt:   0,
		RunNumber:    1,
		Started:      time.Now(),
		LastModified: time.Now(),
		Status:       sdk.V2WorkflowRunStatusBuilding,
		Initiator: &sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		RunEvent: sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Jobs: map[string]sdk.V2Job{
				"job1": {},
			},
		}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	uri := api.Router.GetRouteV2(http.MethodPost, api.postStartJobWorkflowRunHandler, map[string]string{
		"projectKey":    proj.Key,
		"workflowRunID": wr.ID,
	})
	test.NotEmpty(t, uri)
	payload := sdk.V2WorkflowRunTriggerJobsRequest{
		JobInputs: map[string]sdk.GateInputs{
			"job1": {},
		},
	}
	req := assets.NewAuthentifiedRequest(t, admin, pwd, http.MethodPost, uri, payload)
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 400, w.Code)
	require.Contains(t, w.Body.String(), "unable to start jobs on a running workflow")
}

func TestPostStartJobWorkflowRunHandler_NoJobProvided(t *testing.T) {
	api, db, _ := newTestAPI(t)

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wr := sdk.V2WorkflowRun{
		ProjectKey:   proj.Key,
		VCSServerID:  vcsServer.ID,
		VCSServer:    vcsServer.Name,
		RepositoryID: repo.ID,
		Repository:   repo.Name,
		WorkflowName: sdk.RandomString(10),
		WorkflowSha:  "123",
		WorkflowRef:  "master",
		RunAttempt:   0,
		RunNumber:    1,
		Started:      time.Now(),
		LastModified: time.Now(),
		Status:       sdk.V2WorkflowRunStatusFail,
		Initiator: &sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		RunEvent: sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Jobs: map[string]sdk.V2Job{
				"job1": {},
			},
		}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	uri := api.Router.GetRouteV2(http.MethodPost, api.postStartJobWorkflowRunHandler, map[string]string{
		"projectKey":    proj.Key,
		"workflowRunID": wr.ID,
	})
	test.NotEmpty(t, uri)

	payload := sdk.V2WorkflowRunTriggerJobsRequest{
		JobInputs: map[string]sdk.GateInputs{},
	}
	req := assets.NewAuthentifiedRequest(t, admin, pwd, http.MethodPost, uri, payload)
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 400, w.Code)
	require.Contains(t, w.Body.String(), "no job provided")
}

func TestPostStartJobWorkflowRunHandler_NoTerminatedRunJobs(t *testing.T) {
	api, db, _ := newTestAPI(t)

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wr := sdk.V2WorkflowRun{
		ProjectKey:   proj.Key,
		VCSServerID:  vcsServer.ID,
		VCSServer:    vcsServer.Name,
		RepositoryID: repo.ID,
		Repository:   repo.Name,
		WorkflowName: sdk.RandomString(10),
		WorkflowSha:  "123",
		WorkflowRef:  "master",
		RunAttempt:   0,
		RunNumber:    1,
		Started:      time.Now(),
		LastModified: time.Now(),
		Status:       sdk.V2WorkflowRunStatusSuccess,
		Initiator: &sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		RunEvent: sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Gates: map[string]sdk.V2JobGate{
				"mygate": {
					Inputs: map[string]sdk.V2JobGateInput{
						"environment": {
							Type: "string",
						},
					},
				},
			},
			Jobs: map[string]sdk.V2Job{
				"job1": {
					Gate: "mygate",
				},
			},
		}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	wrjJob1 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusBuilding,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job1",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob1))

	uri := api.Router.GetRouteV2(http.MethodPost, api.postStartJobWorkflowRunHandler, map[string]string{
		"projectKey":    proj.Key,
		"workflowRunID": wr.ID,
	})
	test.NotEmpty(t, uri)
	payload := sdk.V2WorkflowRunTriggerJobsRequest{
		JobInputs: map[string]sdk.GateInputs{
			"job1": map[string]interface{}{
				"environment": "prod",
			},
		},
	}
	req := assets.NewAuthentifiedRequest(t, admin, pwd, http.MethodPost, uri, payload)
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 400, w.Code)
	require.Contains(t, w.Body.String(), "unable to find job that can be restarted")
}

func TestPostStartJobWorkflowRunHandler_Success(t *testing.T) {
	api, db, _ := newTestAPI(t)

	_, err := db.Exec("delete from region where name = 'build-test'")
	require.NoError(t, err)

	reg := sdk.Region{Name: "build-test"}
	require.NoError(t, region.Insert(context.TODO(), db, &reg))

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wr := sdk.V2WorkflowRun{
		ProjectKey:   proj.Key,
		VCSServerID:  vcsServer.ID,
		VCSServer:    vcsServer.Name,
		RepositoryID: repo.ID,
		Repository:   repo.Name,
		WorkflowName: sdk.RandomString(10),
		WorkflowSha:  "123",
		WorkflowRef:  "master",
		RunAttempt:   0,
		RunNumber:    1,
		Started:      time.Now(),
		LastModified: time.Now(),
		Status:       sdk.V2WorkflowRunStatusFail,
		Initiator: &sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		RunEvent: sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Gates: map[string]sdk.V2JobGate{
				"mygate": {
					Inputs: map[string]sdk.V2JobGateInput{
						"environment": {
							Type: "string",
						},
					},
				},
			},
			Jobs: map[string]sdk.V2Job{
				"job1": {
					Gate: "mygate",
				},
			},
		}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	wrjJob1 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSkipped,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job1",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob1))

	// Mock Hook
	s, _ := assets.InsertService(t, db, t.Name()+"_VCS", sdk.TypeHooks)
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	servicesClients := mock_services.NewMockClient(ctrl)
	services.NewClient = func(_ []sdk.Service) services.Client {
		return servicesClients
	}
	defer func() {
		_ = services.Delete(db, s)
		services.NewClient = services.NewDefaultClient
	}()

	servicesClients.EXPECT().
		DoJSONRequest(gomock.Any(), "POST", "/item/duplicate", gomock.Any(), gomock.Any(), gomock.Any()).MaxTimes(3)

	uri := api.Router.GetRouteV2(http.MethodPost, api.postStartJobWorkflowRunHandler, map[string]string{
		"projectKey":    proj.Key,
		"workflowRunID": wr.ID,
	})
	test.NotEmpty(t, uri)
	payload := sdk.V2WorkflowRunTriggerJobsRequest{
		JobInputs: map[string]sdk.GateInputs{
			"job1": map[string]interface{}{
				"environment": "prod",
			},
		},
	}
	req := assets.NewAuthentifiedRequest(t, admin, pwd, http.MethodPost, uri, payload)
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code)

	wrDB, err := workflow_v2.LoadRunByID(context.TODO(), db, wr.ID)
	require.NoError(t, err)

	require.Equal(t, int64(2), wrDB.RunAttempt)
	require.Len(t, wrDB.RunJobEvent, 1)
	require.Equal(t, "job1", wrDB.RunJobEvent[0].JobID)
	require.Equal(t, admin.ID, wrDB.RunJobEvent[0].UserID)

	runInfos, err := workflow_v2.LoadRunInfosByRunID(context.TODO(), db, wr.ID)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(runInfos), 1)

	var found bool
	for _, info := range runInfos {
		//fmt.Printf("Info: %+v\n", info)
		if info.Message == admin.Fullname+" starts jobs: [job1]" {
			found = true
			break
		}
	}
	require.True(t, found)
}

func TestPostStartJobWorkflowRunHandler_WithGate(t *testing.T) {
	api, db, _ := newTestAPI(t)

	_, err := db.Exec("delete from region where name = 'build-test'")
	require.NoError(t, err)

	reg := sdk.Region{Name: "build-test"}
	require.NoError(t, region.Insert(context.TODO(), db, &reg))

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wr := sdk.V2WorkflowRun{
		ProjectKey:   proj.Key,
		VCSServerID:  vcsServer.ID,
		VCSServer:    vcsServer.Name,
		RepositoryID: repo.ID,
		Repository:   repo.Name,
		WorkflowName: sdk.RandomString(10),
		WorkflowSha:  "123",
		WorkflowRef:  "master",
		RunAttempt:   0,
		RunNumber:    1,
		Started:      time.Now(),
		LastModified: time.Now(),
		Status:       sdk.V2WorkflowRunStatusFail,
		Initiator: &sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		RunEvent: sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Gates: map[string]sdk.V2JobGate{
				"mygate": {
					Inputs: map[string]sdk.V2JobGateInput{
						"environment": {
							Type: "string",
						},
					},
				},
			},
			Jobs: map[string]sdk.V2Job{
				"job1": {
					Gate: "mygate",
				},
			},
		}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	wrjJob1 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSkipped,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job1",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob1))

	// Mock Hook
	s, _ := assets.InsertService(t, db, t.Name()+"_VCS", sdk.TypeHooks)
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	servicesClients := mock_services.NewMockClient(ctrl)
	services.NewClient = func(_ []sdk.Service) services.Client {
		return servicesClients
	}
	defer func() {
		_ = services.Delete(db, s)
		services.NewClient = services.NewDefaultClient
	}()

	servicesClients.EXPECT().
		DoJSONRequest(gomock.Any(), "POST", "/item/duplicate", gomock.Any(), gomock.Any(), gomock.Any()).MaxTimes(3)

	uri := api.Router.GetRouteV2(http.MethodPost, api.postStartJobWorkflowRunHandler, map[string]string{
		"projectKey":    proj.Key,
		"workflowRunID": wr.ID,
	})
	test.NotEmpty(t, uri)
	payload := sdk.V2WorkflowRunTriggerJobsRequest{
		JobInputs: map[string]sdk.GateInputs{
			"job1": map[string]interface{}{
				"environment": "production",
			},
		},
	}
	req := assets.NewAuthentifiedRequest(t, admin, pwd, http.MethodPost, uri, payload)
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code)

	wrDB, err := workflow_v2.LoadRunByID(context.TODO(), db, wr.ID)
	require.NoError(t, err)
	require.Len(t, wrDB.RunJobEvent, 1)
	require.Equal(t, "job1", wrDB.RunJobEvent[0].JobID)
	require.NotNil(t, wrDB.RunJobEvent[0].Inputs)
	require.Equal(t, "production", wrDB.RunJobEvent[0].Inputs["environment"])
	require.Equal(t, true, wrDB.RunJobEvent[0].Inputs["manual"])
}

func TestPostStartJobWorkflowRunHandler_InvalidGateInput(t *testing.T) {
	api, db, _ := newTestAPI(t)

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wr := sdk.V2WorkflowRun{
		ProjectKey:   proj.Key,
		VCSServerID:  vcsServer.ID,
		VCSServer:    vcsServer.Name,
		RepositoryID: repo.ID,
		Repository:   repo.Name,
		WorkflowName: sdk.RandomString(10),
		WorkflowSha:  "123",
		WorkflowRef:  "master",
		RunAttempt:   0,
		RunNumber:    1,
		Started:      time.Now(),
		LastModified: time.Now(),
		Status:       sdk.V2WorkflowRunStatusFail,
		Initiator: &sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		RunEvent: sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Gates: map[string]sdk.V2JobGate{
				"mygate": {
					Inputs: map[string]sdk.V2JobGateInput{
						"environment": {
							Type: "string",
						},
					},
				},
			},
			Jobs: map[string]sdk.V2Job{
				"job1": {
					Gate: "mygate",
				},
			},
		}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	wrjJob1 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSkipped,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job1",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob1))

	uri := api.Router.GetRouteV2(http.MethodPost, api.postStartJobWorkflowRunHandler, map[string]string{
		"projectKey":    proj.Key,
		"workflowRunID": wr.ID,
	})
	test.NotEmpty(t, uri)

	payload := sdk.V2WorkflowRunTriggerJobsRequest{
		JobInputs: map[string]sdk.GateInputs{
			"job1": map[string]interface{}{
				"wrong_input": "production",
			},
		},
	}

	req := assets.NewAuthentifiedRequest(t, admin, pwd, http.MethodPost, uri, payload)
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 400, w.Code)
	t.Logf("Response: %s", w.Body.String())
	require.Contains(t, w.Body.String(), `\"wrong_input\" not found in gate \"mygate\" of job \"job1\"`)
}

func TestPostStartJobWorkflowRunHandler_MultipleJobs(t *testing.T) {
	api, db, _ := newTestAPI(t)

	_, err := db.Exec("delete from region where name = 'build-test'")
	require.NoError(t, err)

	reg := sdk.Region{Name: "build-test"}
	require.NoError(t, region.Insert(context.TODO(), db, &reg))

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wr := sdk.V2WorkflowRun{
		ProjectKey:   proj.Key,
		VCSServerID:  vcsServer.ID,
		VCSServer:    vcsServer.Name,
		RepositoryID: repo.ID,
		Repository:   repo.Name,
		WorkflowName: sdk.RandomString(10),
		WorkflowSha:  "123",
		WorkflowRef:  "master",
		RunAttempt:   0,
		RunNumber:    1,
		Started:      time.Now(),
		LastModified: time.Now(),
		Status:       sdk.V2WorkflowRunStatusFail,
		Initiator: &sdk.V2Initiator{
			UserID: admin.ID,
			User:   admin.Initiator(),
		},
		RunEvent: sdk.V2WorkflowRunEvent{},
		WorkflowData: sdk.V2WorkflowRunData{Workflow: sdk.V2Workflow{
			Gates: map[string]sdk.V2JobGate{
				"gate1": {
					Inputs: map[string]sdk.V2JobGateInput{
						"environment": {
							Type: "string",
						},
					},
				},
				"gate2": {
					Inputs: map[string]sdk.V2JobGateInput{
						"region": {
							Type: "string",
						},
					},
				},
			},
			Jobs: map[string]sdk.V2Job{
				"job1": {
					Gate: "gate1",
				},
				"job2": {
					Gate: "gate2",
				},
			},
		}},
	}
	require.NoError(t, workflow_v2.InsertRun(context.Background(), db, &wr))

	wrjJob1 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSkipped,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job1",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob1))

	wrjJob2 := sdk.V2WorkflowRunJob{
		Status:        sdk.V2WorkflowRunJobStatusSkipped,
		WorkflowRunID: wr.ID,
		ProjectKey:    proj.Key,
		JobID:         "job2",
		RunAttempt:    wr.RunAttempt,
		Initiator:     *wr.Initiator,
	}
	require.NoError(t, workflow_v2.InsertRunJob(context.TODO(), db, &wrjJob2))

	// Mock Hook
	s, _ := assets.InsertService(t, db, t.Name()+"_VCS", sdk.TypeHooks)
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	servicesClients := mock_services.NewMockClient(ctrl)
	services.NewClient = func(_ []sdk.Service) services.Client {
		return servicesClients
	}
	defer func() {
		_ = services.Delete(db, s)
		services.NewClient = services.NewDefaultClient
	}()

	servicesClients.EXPECT().
		DoJSONRequest(gomock.Any(), "POST", "/item/duplicate", gomock.Any(), gomock.Any(), gomock.Any()).MaxTimes(3)

	uri := api.Router.GetRouteV2(http.MethodPost, api.postStartJobWorkflowRunHandler, map[string]string{
		"projectKey":    proj.Key,
		"workflowRunID": wr.ID,
	})
	test.NotEmpty(t, uri)
	payload := sdk.V2WorkflowRunTriggerJobsRequest{
		JobInputs: map[string]sdk.GateInputs{
			"job1": map[string]interface{}{
				"environment": "prod",
			},
			"job2": map[string]interface{}{
				"region": "eu-west",
			},
		},
	}
	req := assets.NewAuthentifiedRequest(t, admin, pwd, http.MethodPost, uri, payload)
	w := httptest.NewRecorder()
	api.Router.Mux.ServeHTTP(w, req)
	require.Equal(t, 200, w.Code)

	wrDB, err := workflow_v2.LoadRunByID(context.TODO(), db, wr.ID)
	require.NoError(t, err)
	require.Len(t, wrDB.RunJobEvent, 2)

	var findJob1, findjob2 bool
	for _, event := range wrDB.RunJobEvent {
		if event.JobID == "job1" && event.Inputs["environment"] == "prod" {
			findJob1 = true
		}
		if event.JobID == "job2" && event.Inputs["region"] == "eu-west" {
			findjob2 = true
		}
	}
	require.True(t, findJob1)
	require.True(t, findjob2)
}

// The git ref and sha of the triggering event are set on the run context at
// creation, so that a run failing before crafting still belongs to its ref.
func TestStartWorkflowV2_SetsGitRefOnCreation(t *testing.T) {
	api, db, _ := newTestAPI(t)
	ctx := context.TODO()

	admin, _ := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	wk := sdk.V2Workflow{Name: sdk.RandomString(10)}
	wkEntity := sdk.Entity{
		Name:                wk.Name,
		Type:                sdk.EntityTypeWorkflow,
		ProjectKey:          proj.Key,
		Ref:                 "refs/heads/master",
		Commit:              "HEAD",
		ProjectRepositoryID: repo.ID,
	}
	initiator := sdk.V2Initiator{UserID: admin.ID, User: admin.Initiator()}

	for _, tc := range []struct{ ref, refName, refType string }{
		{"refs/heads/master", "master", sdk.GitRefTypeBranch},
		{"refs/tags/v1.0.0", "v1.0.0", sdk.GitRefTypeTag},
	} {
		runRequest := sdk.V2WorkflowRunHookRequest{HookType: sdk.WorkflowHookTypeManual, Ref: tc.ref, Sha: "123456"}
		wr, err := api.startWorkflowV2(ctx, *proj, *vcsServer, *repo, repo.Name, wkEntity, wk, runRequest, initiator)
		require.NoError(t, err)

		wrDB, err := workflow_v2.LoadRunByID(ctx, db, wr.ID)
		require.NoError(t, err)
		require.Equal(t, tc.ref, wrDB.Contexts.Git.Ref)
		require.Equal(t, tc.refName, wrDB.Contexts.Git.RefName)
		require.Equal(t, tc.refType, wrDB.Contexts.Git.RefType)
		require.Equal(t, "123456", wrDB.Contexts.Git.Sha)
	}
}

func TestPostWorkflowRunFromHookV2Handler_InsecureSkipUsesTheEntityOwner(t *testing.T) {
	api, db, _ := newTestAPI(t)

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	insertWorkflow := func(name string, owner *sdk.V2Initiator, insecureSkip bool) {
		e := sdk.Entity{
			Name:                name,
			Type:                sdk.EntityTypeWorkflow,
			ProjectKey:          proj.Key,
			ProjectRepositoryID: repo.ID,
			FilePath:            ".cds/workflows/" + name + ".yml",
			Ref:                 "refs/heads/master",
			Commit:              "123456",
			Head:                true,
			Initiator:           owner,
			Data: `name: ` + name + `
repository:
  vcs: github
  name: ` + repo.Name + `
  insecure_skip_signature_verify: ` + strconv.FormatBool(insecureSkip) + `
jobs:
  myFirstJob:
    worker_model: buildpack-deps-buster
    region: default
    steps:
      - run: echo hello`,
		}
		require.NoError(t, entity.Insert(context.TODO(), db, &e))
	}
	runFromHook := func(name string) *httptest.ResponseRecorder {
		vars := map[string]string{
			"projectKey":           proj.Key,
			"vcsIdentifier":        vcsServer.Name,
			"repositoryIdentifier": repo.Name,
			"workflow":             name,
		}
		uri := api.Router.GetRouteV2("POST", api.postWorkflowRunFromHookV2Handler, vars) + "?ref=refs/heads/master&commit=123456"
		req := assets.NewAuthentifiedRequest(t, admin, pwd, "POST", uri, sdk.V2WorkflowRunHookRequest{
			HookEventID:  sdk.UUID(),
			HookType:     sdk.WorkflowHookTypeScheduler,
			EventName:    sdk.WorkflowHookEventNameScheduler,
			Ref:          "refs/heads/master",
			Sha:          "123456",
			Cron:         "* * * * *",
			CronTimezone: "UTC",
		})
		w := httptest.NewRecorder()
		api.Router.Mux.ServeHTTP(w, req)
		return w
	}

	// The workflow committed by a VCS user runs on its behalf, without any privilege
	require.NoError(t, rbac.Insert(context.TODO(), db, &sdk.RBAC{
		Name: sdk.RandomString(10),
		Workflows: []sdk.RBACWorkflow{{
			Role:               sdk.WorkflowRoleTrigger,
			ProjectKey:         proj.Key,
			RBACWorkflowsNames: sdk.RBACWorkflowNames{vcsServer.Name + "/" + repo.Name + "/owned"},
			RBACVCSUsers:       sdk.RBACVCSUsers{{VCSServer: vcsServer.Name, VCSUsername: "octocat"}},
		}},
	}))
	insertWorkflow("owned", &sdk.V2Initiator{VCS: vcsServer.Name, VCSUsername: "octocat", IsAdminWithMFA: true}, true)

	w := runFromHook("owned")
	require.Equal(t, 200, w.Code, w.Body.String())
	var wr sdk.V2WorkflowRun
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &wr))
	require.Equal(t, vcsServer.Name, wr.Initiator.VCS)
	require.Equal(t, "octocat", wr.Initiator.VCSUsername)
	require.Empty(t, wr.Initiator.UserID)
	require.False(t, wr.Initiator.IsAdminWithMFA)

	// Nobody owns the workflow: refused
	insertWorkflow("unowned", &sdk.V2Initiator{}, true)
	w = runFromHook("unowned")
	require.Equal(t, 403, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), "unknown workflow owner")

	// Without the insecure flag the request must identify its initiator, here it sends none
	insertWorkflow("strict", &sdk.V2Initiator{VCS: vcsServer.Name, VCSUsername: "octocat"}, false)
	w = runFromHook("strict")
	require.Equal(t, 403, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), "unknown user")
}

// mockForkLookup serves the single repository lookup used to check a fork; a 404 code means the repository is unknown.
func mockForkLookup(servicesClients *mock_services.MockClient, fork, parent string, code int) {
	servicesClients.EXPECT().
		DoJSONRequest(gomock.Any(), "GET", "/vcs/github/repos/"+fork, gomock.Any(), gomock.Any(), gomock.Any()).
		DoAndReturn(func(ctx context.Context, method, path string, in interface{}, out interface{}, _ ...interface{}) (http.Header, int, error) {
			if code >= 400 {
				return nil, code, fmt.Errorf("repository %s not found", fork)
			}
			*(out.(*sdk.VCSRepo)) = sdk.VCSRepo{Fullname: fork, Parent: parent}
			return nil, 200, nil
		}).Times(1)
}

func TestPostWorkflowRunHandler_Fork(t *testing.T) {
	api, db, _ := newTestAPI(t)

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, "ovh/"+sdk.RandomString(10))

	insertWorkflow := func(repositoryDef string) string {
		e := sdk.Entity{
			Initiator:           &sdk.V2Initiator{UserID: admin.ID, User: admin.Initiator()},
			Name:                sdk.RandomString(10),
			Type:                sdk.EntityTypeWorkflow,
			ProjectKey:          proj.Key,
			Ref:                 "refs/heads/master",
			Commit:              "123456",
			ProjectRepositoryID: repo.ID,
			Head:                true,
		}
		e.Data = "name: " + e.Name + "\n" + repositoryDef + `jobs:
  myFirstJob:
    worker_model: buildpack-deps-buster
    region: default
    steps:
      - run: echo hello`
		require.NoError(t, entity.Insert(context.TODO(), db, &e))
		return e.Name
	}
	ownWorkflow := insertWorkflow("")
	// The distant repository is declared by the workflow only, not in the project
	distantWorkflow := insertWorkflow("repository:\n  vcs: github\n  name: ovh/distant\n")

	s, _ := assets.InsertService(t, db, t.Name()+"_HOOKS", sdk.TypeHooks)
	s2, _ := assets.InsertService(t, db, t.Name()+"_VCS", sdk.TypeVCS)
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	servicesClients := mock_services.NewMockClient(ctrl)
	services.NewClient = func(_ []sdk.Service) services.Client {
		return servicesClients
	}
	defer func() {
		_ = services.Delete(db, s)
		_ = services.Delete(db, s2)
		services.NewClient = services.NewDefaultClient
	}()

	run := func(workflow, fork string) *httptest.ResponseRecorder {
		uri := api.Router.GetRouteV2("POST", api.postWorkflowRunV2Handler, map[string]string{
			"projectKey":           proj.Key,
			"vcsIdentifier":        vcsServer.ID,
			"repositoryIdentifier": repo.ID,
			"workflow":             workflow,
		})
		test.NotEmpty(t, uri)
		req := assets.NewAuthentifiedRequest(t, admin, pwd, "POST", uri, sdk.V2WorkflowRunManualRequest{
			Branch:           "fix",
			WorkflowBranch:   "master",
			TargetRepository: fork,
		})
		w := httptest.NewRecorder()
		api.Router.Mux.ServeHTTP(w, req)
		return w
	}

	t.Run("fork of the workflow repository", func(t *testing.T) {
		mockForkLookup(servicesClients, "khopa/own", repo.Name, 200)
		servicesClients.EXPECT().DoJSONRequest(gomock.Any(), "POST", "/v2/workflow/manual", gomock.Any(), gomock.Any(), gomock.Any()).Times(1)
		w := run(ownWorkflow, "khopa/own")
		require.Equal(t, 201, w.Code, w.Body.String())
	})
	t.Run("fork of the distant repository", func(t *testing.T) {
		mockForkLookup(servicesClients, "khopa/distant", "OVH/Distant", 200)
		servicesClients.EXPECT().DoJSONRequest(gomock.Any(), "POST", "/v2/workflow/manual", gomock.Any(), gomock.Any(), gomock.Any()).Times(1)
		w := run(distantWorkflow, "khopa/distant")
		require.Equal(t, 201, w.Code, w.Body.String())
	})
	t.Run("not a fork", func(t *testing.T) {
		mockForkLookup(servicesClients, "khopa/standalone", "", 200)
		w := run(ownWorkflow, "khopa/standalone")
		require.Equal(t, 400, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), "khopa/standalone is not a fork of "+repo.Name)
	})
	t.Run("fork of another repository", func(t *testing.T) {
		mockForkLookup(servicesClients, "khopa/other", "ovh/other", 200)
		w := run(ownWorkflow, "khopa/other")
		require.Equal(t, 400, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), "khopa/other is not a fork of "+repo.Name)
	})
	t.Run("unknown repository", func(t *testing.T) {
		mockForkLookup(servicesClients, "khopa/unknown", "", 404)
		w := run(ownWorkflow, "khopa/unknown")
		require.Equal(t, 400, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), "fork khopa/unknown not found")
	})
}

func TestPostWorkflowRunFromHookV2Handler_Fork(t *testing.T) {
	api, db, _ := newTestAPI(t)

	admin, pwd := assets.InsertAdminUser(t, db)
	proj := assets.InsertTestProject(t, db, api.Cache, sdk.RandomString(10), sdk.RandomString(10))
	vcsServer := assets.InsertTestVCSProject(t, db, proj.ID, "github", "github")
	repo := assets.InsertTestProjectRepository(t, db, proj.Key, vcsServer.ID, sdk.RandomString(10))

	e := sdk.Entity{
		Initiator:           &sdk.V2Initiator{UserID: admin.ID, User: admin.Initiator()},
		Name:                sdk.RandomString(10),
		Type:                sdk.EntityTypeWorkflow,
		ProjectKey:          proj.Key,
		Ref:                 "refs/heads/master",
		Commit:              "123456",
		ProjectRepositoryID: repo.ID,
		Head:                true,
	}
	e.Data = "name: " + e.Name + `
repository:
  vcs: github
  name: ovh/distant
jobs:
  myFirstJob:
    worker_model: buildpack-deps-buster
    region: default
    steps:
      - run: echo hello`
	require.NoError(t, entity.Insert(context.TODO(), db, &e))

	s, _ := assets.InsertService(t, db, t.Name()+"_VCS", sdk.TypeVCS)
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	servicesClients := mock_services.NewMockClient(ctrl)
	services.NewClient = func(_ []sdk.Service) services.Client {
		return servicesClients
	}
	defer func() {
		_ = services.Delete(db, s)
		services.NewClient = services.NewDefaultClient
	}()

	runFromHook := func(fork string) *httptest.ResponseRecorder {
		uri := api.Router.GetRouteV2("POST", api.postWorkflowRunFromHookV2Handler, map[string]string{
			"projectKey":           proj.Key,
			"vcsIdentifier":        vcsServer.Name,
			"repositoryIdentifier": repo.Name,
			"workflow":             e.Name,
		}) + "?ref=refs/heads/master&commit=123456"
		req := assets.NewAuthentifiedRequest(t, admin, pwd, "POST", uri, sdk.V2WorkflowRunHookRequest{
			HookEventID:      sdk.UUID(),
			HookType:         sdk.WorkflowHookTypeManual,
			EventName:        sdk.WorkflowHookEventNameManual,
			Ref:              "refs/heads/fix",
			TargetRepository: fork,
			Initiator:        &sdk.V2Initiator{UserID: admin.ID, IsAdminWithMFA: true},
		})
		w := httptest.NewRecorder()
		api.Router.Mux.ServeHTTP(w, req)
		return w
	}

	mockForkLookup(servicesClients, "khopa/distant", "ovh/distant", 200)
	w := runFromHook("khopa/distant")
	require.Equal(t, 200, w.Code, w.Body.String())
	var wr sdk.V2WorkflowRun
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &wr))
	require.Equal(t, "khopa/distant", wr.WorkflowData.Workflow.Repository.Name)
	require.Equal(t, "ovh/distant", wr.RunEvent.RepositoryOrigin)

	mockForkLookup(servicesClients, "khopa/other", "ovh/other", 200)
	w = runFromHook("khopa/other")
	require.Equal(t, 400, w.Code, w.Body.String())
	require.Contains(t, w.Body.String(), "khopa/other is not a fork of ovh/distant")
}
