package api

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ovh/cds/engine/api/authentication"
	"github.com/ovh/cds/engine/api/bootstrap"
	"github.com/ovh/cds/engine/api/test"
	"github.com/ovh/cds/engine/api/test/assets"
	"github.com/ovh/cds/engine/api/workflow"
	"github.com/ovh/cds/sdk"
)

// Read access is checked on the project of a filter when it is registered: an application, a
// pipeline or an environment of the same name in another project must not match it.
func TestWebsocketFilters_NamesAreScopedToTheirProject(t *testing.T) {
	a := &API{}

	for _, tc := range []struct {
		name   string
		filter sdk.WebsocketFilter
		event  func(projectKey string) sdk.Event
	}{
		{
			name:   "application",
			filter: sdk.WebsocketFilter{Type: sdk.WebsocketFilterTypeApplication, ProjectKey: "PROJ_A", ApplicationName: "api"},
			event: func(projectKey string) sdk.Event {
				return sdk.Event{EventType: fmt.Sprintf("%T", sdk.EventApplicationUpdate{}), ProjectKey: projectKey, ApplicationName: "api"}
			},
		},
		{
			name:   "pipeline",
			filter: sdk.WebsocketFilter{Type: sdk.WebsocketFilterTypePipeline, ProjectKey: "PROJ_A", PipelineName: "build"},
			event: func(projectKey string) sdk.Event {
				return sdk.Event{EventType: fmt.Sprintf("%T", sdk.EventPipelineUpdate{}), ProjectKey: projectKey, PipelineName: "build"}
			},
		},
		{
			name:   "environment",
			filter: sdk.WebsocketFilter{Type: sdk.WebsocketFilterTypeEnvironment, ProjectKey: "PROJ_A", EnvironmentName: "prod"},
			event: func(projectKey string) sdk.Event {
				return sdk.Event{EventType: fmt.Sprintf("%T", sdk.EventEnvironmentUpdate{}), ProjectKey: projectKey, EnvironmentName: "prod"}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			filters := webSocketFilters{tc.filter}

			found, _ := filters.HasOneKey(a.websocketComputeEventKeys(tc.event("PROJ_A"))...)
			require.True(t, found, "an event of the project of the filter matches it")

			found, _ = filters.HasOneKey(a.websocketComputeEventKeys(tc.event("PROJ_B"))...)
			require.False(t, found, "an event of another project must not match, whatever its name")
		})
	}
}

// The events of a run are sent without any post check: whether the client may read the workflow has
// to be settled when the filter is registered.
func TestWebsocketFilters_RunFiltersNeedReadOnTheWorkflow(t *testing.T) {
	db, cache := test.SetupPG(t, bootstrap.InitiliazeDB)

	key := sdk.RandomString(10)
	proj := assets.InsertTestProject(t, db, cache, key, key)
	w := sdk.Workflow{
		Name:       "workflow1",
		ProjectID:  proj.ID,
		ProjectKey: proj.Key,
		WorkflowData: sdk.WorkflowData{
			Node: sdk.Node{Name: "root", Type: sdk.NodeTypeFork},
		},
	}
	require.NoError(t, workflow.Insert(context.TODO(), db, cache, *proj, &w))

	consumerOf := func(groups ...*sdk.Group) sdk.AuthUserConsumer {
		u, _ := assets.InsertLambdaUser(t, db, groups...)
		consumer, err := authentication.LoadUserConsumerByTypeAndUserID(context.TODO(), db, sdk.ConsumerLocal, u.ID, authentication.LoadUserConsumerOptions.WithAuthentifiedUser)
		require.NoError(t, err)
		return *consumer
	}
	outsider := consumerOf()
	reader := consumerOf(&proj.ProjectGroups[0].Group)

	for _, filter := range []sdk.WebsocketFilter{
		{Type: sdk.WebsocketFilterTypeWorkflowRun, ProjectKey: key, WorkflowName: w.Name, WorkflowRunNumber: 1},
		{Type: sdk.WebsocketFilterTypeWorkflowNodeRun, ProjectKey: key, WorkflowName: w.Name, WorkflowNodeRunID: 1},
	} {
		buf, err := json.Marshal([]sdk.WebsocketFilter{filter})
		require.NoError(t, err)

		t.Run(string(filter.Type)+" refused to a user who cannot read the workflow", func(t *testing.T) {
			c := &websocketClientData{AuthConsumer: outsider}
			err := c.updateEventFilters(context.TODO(), db, buf)
			require.Error(t, err)
			require.True(t, sdk.ErrorIs(err, sdk.ErrForbidden), "got %v", err)
			require.Empty(t, c.filters, "a refused filter is not registered")
		})

		t.Run(string(filter.Type)+" accepted for a user who reads the workflow", func(t *testing.T) {
			c := &websocketClientData{AuthConsumer: reader}
			require.NoError(t, c.updateEventFilters(context.TODO(), db, buf))
			require.Len(t, c.filters, 1)
		})
	}
}
