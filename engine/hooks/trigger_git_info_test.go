package hooks

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ovh/cds/sdk"
)

func Test_changesetBranchTo(t *testing.T) {
	tests := []struct {
		name    string
		extract sdk.HookRepositoryEventExtractData
		want    string
	}{
		{
			name:    "push",
			extract: sdk.HookRepositoryEventExtractData{Ref: "refs/heads/master", CommitFrom: "111"},
			want:    "",
		},
		{
			name:    "pull request opened",
			extract: sdk.HookRepositoryEventExtractData{Ref: "refs/heads/my-feature", CommitFrom: "111", PullRequestRefTo: "refs/heads/master"},
			want:    "refs/heads/master",
		},
		{
			name:    "pull request merged",
			extract: sdk.HookRepositoryEventExtractData{Ref: "refs/heads/master", CommitFrom: "111", PullRequestRefTo: "refs/heads/master"},
			want:    "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, changesetBranchTo(tt.extract))
		})
	}
}

func Test_changesetBranchTo_BitbucketPRMerged(t *testing.T) {
	s := &Service{}
	_, data, err := s.extractDataFromBitbucketRequest([]byte(bitbucketPrMerged))
	require.NoError(t, err)
	require.Equal(t, "refs/heads/dest_branch", data.Ref)
	require.Equal(t, "7e48f426f0a6e47c5b5e862c31be6ca965f82c9c", data.Commit)
	require.Equal(t, "654321654321", data.CommitFrom)
	require.Empty(t, changesetBranchTo(data))
}

func Test_changesetBranchTo_GithubPRMerged(t *testing.T) {
	body := `{"action": "closed", "pull_request": {
    "id": 5689540145,
    "number": 7938,
    "state": "closed",
    "merged": true,
    "merge_commit_sha": "0e52c05cf232e1d928301b8813b376fb00df465f",
    "head": {"ref": "fix/worker-windows-path", "sha": "ab4f8b951ca8576da948180df52c393a24a5c725"},
    "base": {"ref": "master", "sha": "e71e0da53310050d1463e3e8bd864e9201ca6f9c"}
  }, "repository": {"full_name": "ovh/cds"}}`

	s := &Service{}
	_, data, err := s.extractDataFromGithubRequest([]byte(body), "pull_request")
	require.NoError(t, err)
	require.Equal(t, sdk.WorkflowHookEventTypePullRequestClosed, data.CDSEventType)
	require.Equal(t, "refs/heads/master", data.Ref)
	require.Equal(t, "0e52c05cf232e1d928301b8813b376fb00df465f", data.Commit)
	require.Equal(t, "e71e0da53310050d1463e3e8bd864e9201ca6f9c", data.CommitFrom)
	require.Empty(t, changesetBranchTo(data))
}

func Test_changesetBranchTo_ForgejoPRMerged(t *testing.T) {
	body := `{"action": "closed", "number": 7, "pull_request": {
    "id": 4242,
    "number": 7,
    "state": "closed",
    "merged": true,
    "merged_at": "2026-12-07T13:33:18Z",
    "merge_commit_sha": "3333333333333333333333333333333333333333",
    "merge_base": "1111111111111111111111111111111111111111",
    "head": {"label": "my-feature", "ref": "my-feature", "sha": "2222222222222222222222222222222222222222"},
    "base": {"label": "master", "ref": "master", "sha": "3333333333333333333333333333333333333333"}
  }, "repository": {"full_name": "ovh/cds"}}`

	s := &Service{}
	_, data, err := s.extractDataFromForgejoPullRequestEvent([]byte(body), string(ForgejoEventTypePullRequest))
	require.NoError(t, err)
	require.Equal(t, sdk.WorkflowHookEventTypePullRequestClosed, data.CDSEventType)
	require.Equal(t, "refs/heads/master", data.Ref)
	require.Equal(t, "3333333333333333333333333333333333333333", data.Commit)
	require.Equal(t, "1111111111111111111111111111111111111111", data.CommitFrom)
	require.Empty(t, changesetBranchTo(data))
}
