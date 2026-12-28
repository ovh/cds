package hooks

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ovh/cds/sdk"
)

const bitbucketCloudPRCreated = `{
	"actor": {"display_name":"Alice"},
	"repository": {"full_name":"team/app"},
	"pullrequest": {
		"id":42, "title":"Fix build", "state":"OPEN",
		"source": {
			"repository":{"full_name":"alice/app"},
			"branch":{"name":"fix/build"},
			"commit":{"hash":"77d120bd9980621d506240832dbbd7b3a28c5717"}
		},
		"destination": {
			"repository":{"full_name":"team/app"},
			"branch":{"name":"main"},
			"commit":{"hash":"dd0456789980621d506240832dbbd7b3a28c5717"}
		}
	}
}`

func TestBitbucketCloudPullRequestCreated(t *testing.T) {
	task := &sdk.TaskExecution{
		Type:   TypeRepoManagerWebHook,
		Config: sdk.WorkflowNodeHookConfig{sdk.HookConfigEventFilter: {Value: "repo:push;pullrequest:created"}},
		WebHook: &sdk.WebHookExecution{
			RequestHeader: map[string][]string{BitbucketHeader: {"pullrequest:created"}},
			RequestBody:   []byte(bitbucketCloudPRCreated),
		},
	}
	s := new(Service)
	events, err := s.doWebHookExecution(context.Background(), task)
	require.NoError(t, err)
	require.Len(t, events, 1)
	payload := events[0].Payload
	require.Equal(t, "pullrequest:created", payload[GIT_EVENT])
	require.Equal(t, "Alice", payload[GIT_AUTHOR])
	require.Equal(t, "42", payload[PR_ID])
	require.Equal(t, "Fix build", payload[PR_TITLE])
	require.Equal(t, "OPEN", payload[PR_STATE])
	require.Equal(t, "alice/app", payload[GIT_REPOSITORY])
	require.Equal(t, "fix/build", payload[GIT_BRANCH])
	require.Equal(t, "77d120bd9980621d506240832dbbd7b3a28c5717", payload[GIT_HASH])
	require.Equal(t, "77d120b", payload[GIT_HASH_SHORT])
	require.Equal(t, "team/app", payload[GIT_REPOSITORY_DEST])
	require.Equal(t, "main", payload[GIT_BRANCH_DEST])
	require.Equal(t, "dd0456789980621d506240832dbbd7b3a28c5717", payload[GIT_HASH_DEST])

	t.Run("not enabled by default", func(t *testing.T) {
		task.Config = nil
		events, err := s.doWebHookExecution(context.Background(), task)
		require.Error(t, err)
		require.Empty(t, events)
	})
}

func TestBitbucketCloudInvalidPullRequest(t *testing.T) {
	for _, body := range []string{`{}`, `{"pullrequest":{"id":42}}`, `{`} {
		task := &sdk.TaskExecution{WebHook: &sdk.WebHookExecution{RequestBody: []byte(body)}}
		events, err := new(Service).generatePayloadFromBitbucketCloudRequest(context.Background(), task, "pullrequest:created")
		require.Error(t, err)
		require.Empty(t, events)
	}
}
