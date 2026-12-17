package bitbucketserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ovh/cds/engine/api/test"
	"github.com/ovh/cds/sdk"
)

func TestGetBitbucketStateFromStatus(t *testing.T) {
	require.Equal(t, inProgress, getBitbucketStateFromStatus(string(sdk.V2WorkflowRunStatusCrafting)))
	require.Equal(t, inProgress, getBitbucketStateFromStatus(string(sdk.V2WorkflowRunStatusBlocked)))
	require.Equal(t, inProgress, getBitbucketStateFromStatus(string(sdk.V2WorkflowRunStatusBuilding)))
	require.Equal(t, successful, getBitbucketStateFromStatus(string(sdk.V2WorkflowRunStatusSuccess)))
	require.Equal(t, failed, getBitbucketStateFromStatus(string(sdk.V2WorkflowRunStatusFail)))
	require.Equal(t, failed, getBitbucketStateFromStatus(string(sdk.V2WorkflowRunStatusStopped)))
	require.Equal(t, cancelled, getBitbucketStateFromStatus(string(sdk.V2WorkflowRunStatusCancelled)))
	require.Equal(t, unknown, getBitbucketStateFromStatus(string(sdk.V2WorkflowRunStatusSkipped)))
}

// A server error must reach the API as an error: taken for a success, the commit was left without its status.
func TestSetStatusServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/rest/api/1.0/projects/PROJ/repos/my-repo/commits/abcdef/builds", r.URL.Path)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	client := &bitbucketClient{consumer: bitbucketConsumer{URL: srv.URL}}

	err := client.SetStatus(context.Background(), sdk.VCSBuildStatus{
		RepositoryFullname: "PROJ/my-repo",
		GitHash:            "abcdef",
		Status:             sdk.StatusSuccess,
	})
	require.Error(t, err)
	require.Equal(t, http.StatusInternalServerError, sdk.ExtractHTTPError(err).Status)
}

func TestListStatuses(t *testing.T) {
	client := getAuthorizedClient(t)
	statuses, err := client.ListStatuses(context.Background(), "CDS/tests", "0b6d50472e9b2c03d72a422ea11bf3faa570d0bd")
	test.NoError(t, err)
	t.Logf("%+v", statuses)
}
