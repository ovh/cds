package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/ovh/cds/engine/worker/pkg/workerruntime"
	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/cdsclient/mock_cdsclient"
	"github.com/ovh/cds/sdk/grpcplugin/actionplugin"
)

func TestDownloadArtifact(t *testing.T) {
	binary := sdk.V2WorkflowRunResult{
		Type:   sdk.V2WorkflowRunResultTypeGeneric,
		Status: sdk.V2WorkflowRunResultStatusCompleted,
		Detail: sdk.V2WorkflowRunResultDetail{
			Type: "V2WorkflowRunResultGenericDetail",
			Data: sdk.V2WorkflowRunResultGenericDetail{Name: "binary", Mode: 0644},
		},
		ArtifactManagerMetadata: &sdk.V2WorkflowRunResultArtifactManagerMetadata{
			"cdn_api_ref_hash": "hash", "cdn_type": "file",
		},
	}
	coverage := sdk.V2WorkflowRunResult{
		Type:   sdk.V2WorkflowRunResultTypeCoverage,
		Status: sdk.V2WorkflowRunResultStatusPending,
		Detail: sdk.V2WorkflowRunResultDetail{
			Type: "V2WorkflowRunResultGenericDetail",
			Data: sdk.V2WorkflowRunResultGenericDetail{Name: "cover.out"},
		},
	}
	cancelled := coverage
	cancelled.Status = sdk.V2WorkflowRunResultStatusCancelled
	broken := coverage
	broken.Status = sdk.V2WorkflowRunResultStatusCompleted

	for _, tc := range []struct {
		name       string
		results    []sdk.V2WorkflowRunResult
		wantBinary bool
		wantError  bool
	}{
		{"pending first", []sdk.V2WorkflowRunResult{coverage, binary}, true, false},
		{"pending last", []sdk.V2WorkflowRunResult{binary, coverage}, true, false},
		{"only pending", []sdk.V2WorkflowRunResult{coverage}, false, false},
		{"cancelled", []sdk.V2WorkflowRunResult{cancelled, binary}, true, false},
		{"missing metadata after completion", []sdk.V2WorkflowRunResult{broken}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := mock_cdsclient.NewMockHTTPClient(gomock.NewController(t))
			for path, body := range map[string]interface{}{
				"/directories":     sdk.WorkerDirectories{},
				"/v2/result":       workerruntime.V2GetResultResponse{RunResults: tc.results},
				"/v2/context":      sdk.WorkflowRunJobsContext{},
				"/v2/workerConfig": workerruntime.V2WorkerConfig{CDNEndpoint: "http://cdn"},
			} {
				rec := httptest.NewRecorder()
				require.NoError(t, json.NewEncoder(rec).Encode(body))
				client.EXPECT().Do(sdk.ReqMatcher{Method: http.MethodGet, URLPath: path}).Return(rec.Result(), nil)
			}
			if tc.wantBinary {
				rec := httptest.NewRecorder()
				rec.WriteString("contents")
				client.EXPECT().Do(sdk.ReqMatcher{Method: http.MethodGet, URLPath: "/item/file/hash/download"}).Return(rec.Result(), nil)
			}
			plugin := runActionDownloadArtifactlugin{Common: actionplugin.Common{HTTPPort: 1, HTTPClient: client}}
			dir := t.TempDir()
			err := plugin.perform(context.Background(), "*", dir)
			if tc.wantError {
				require.ErrorContains(t, err, "missing artifact manager metadata")
				return
			}
			require.NoError(t, err)
			require.NoFileExists(t, filepath.Join(dir, "cover.out"))
			if tc.wantBinary {
				data, err := os.ReadFile(filepath.Join(dir, "binary"))
				require.NoError(t, err)
				require.Equal(t, "contents", string(data))
			}
		})
	}
}
