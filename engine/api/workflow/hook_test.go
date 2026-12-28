package workflow

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ovh/cds/engine/gorpmapper"
	"github.com/ovh/cds/sdk"
)

// Simulate a project without a configured VCS client.
type schedulerDB struct{ gorpmapper.SqlExecutorWithTx }

func (schedulerDB) SelectOne(_ interface{}, _ string, _ ...interface{}) error {
	return sql.ErrNoRows
}

func TestUpdateSchedulerPayload(t *testing.T) {
	wf := sdk.Workflow{Applications: map[int64]sdk.Application{1: {RepositoryFullname: "org/app"}}}
	wf.WorkflowData.Node.Context = &sdk.NodeContext{ApplicationID: 1}
	defaults := map[string]interface{}{"git.branch": "main", "git.repository": "org/repo", "target": "prod", "other": "value"}

	for _, tc := range []struct {
		name           string
		defaultPayload interface{}
		payload        string
		want           string
	}{
		{"missing both", defaults, `{"target":"staging"}`, `{"target":"staging","git.branch":"main","git.repository":"org/repo"}`},
		{"explicit branch", defaults, `{"git.branch":"release"}`, `{"git.branch":"release","git.repository":"org/repo"}`},
		{"tag with node defaults", defaults, `{"git.tag":"v2.4.0","target":"prod"}`, `{"git.tag":"v2.4.0","target":"prod","git.repository":"org/repo"}`},
		{"tag with linked application", nil, `{"git.tag":"v2.4.0"}`, `{"git.tag":"v2.4.0","git.repository":"org/app"}`},
		{"explicit repository", defaults, `{"git.repository":"org/fork"}`, `{"git.branch":"main","git.repository":"org/fork"}`},
		{"both explicit", defaults, `{"git.branch":"release","git.repository":"org/fork"}`, `{"git.branch":"release","git.repository":"org/fork"}`},
		{"linked application", nil, `{"target":"staging"}`, `{"target":"staging","git.branch":"master","git.repository":"org/app"}`},
		{"structured defaults", sdk.WorkflowNodeContextDefaultPayloadVCS{GitBranch: "dev", GitRepository: "org/dev"}, `{"target":"qa"}`, `{"target":"qa","git.branch":"dev","git.repository":"org/dev"}`},
		{"branch only in defaults", map[string]string{"git.branch": "main"}, `{"target":"qa"}`, `{"target":"qa","git.branch":"main","git.repository":"org/app"}`},
		{"empty payload", defaults, "", `{"git.branch":"main","git.repository":"org/repo"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wf.WorkflowData.Node.Context.DefaultPayload = tc.defaultPayload
			h := sdk.NodeHook{HookModelName: sdk.SchedulerModelName, Config: sdk.WorkflowNodeHookConfig{"payload": {Value: tc.payload}}}
			require.NoError(t, updateSchedulerPayload(context.Background(), schedulerDB{}, nil, sdk.Project{}, &wf, &h))
			require.JSONEq(t, tc.want, h.Config["payload"].Value)
		})
	}
}

func TestUpdateSchedulerPayloadSkipped(t *testing.T) {
	const payload = `{"target":"staging"}`
	wf := sdk.Workflow{Applications: map[int64]sdk.Application{1: {RepositoryFullname: "org/app"}}}
	wf.WorkflowData.Node.Context = &sdk.NodeContext{ApplicationID: 1}
	h := sdk.NodeHook{HookModelName: sdk.WebHookModelName, Config: sdk.WorkflowNodeHookConfig{"payload": {Value: payload}}}
	require.NoError(t, updateSchedulerPayload(context.Background(), nil, nil, sdk.Project{}, &wf, &h))
	require.Equal(t, payload, h.Config["payload"].Value)

	h.HookModelName = sdk.SchedulerModelName
	wf.WorkflowData.Node.Context.ApplicationID = 0
	require.NoError(t, updateSchedulerPayload(context.Background(), nil, nil, sdk.Project{}, &wf, &h))
	require.Equal(t, payload, h.Config["payload"].Value)
}
