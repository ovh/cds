package hooks

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/gpg"
)

// Three commits of one push: shared.go is touched three times, new.go twice.
const testPushCommits = `[
    {"id": "aaaa", "added": ["new.go"], "modified": ["shared.go"], "removed": []},
    {"id": "bbbb", "added": [], "modified": ["shared.go", "new.go"], "removed": ["old.go"]},
    {"id": "cccc", "added": [], "modified": [], "removed": ["shared.go"]}
  ]`

var testPushExpectedPaths = []string{"new.go", "old.go", "shared.go"}

func Test_sortedUniquePaths(t *testing.T) {
	require.Equal(t, []string{}, sortedUniquePaths([]string{}))
	require.Nil(t, sortedUniquePaths(nil))
	require.Equal(t,
		[]string{"a/x.go", "b.go", "c.go"},
		sortedUniquePaths([]string{"c.go", "b.go", "c.go", "a/x.go", "b.go", "c.go"}),
	)
}

func Test_extractDataFromGithubRequest_PathsAreSortedAndUnique(t *testing.T) {
	body := `{
  "ref": "refs/heads/my-branch",
  "before": "1111111111111111111111111111111111111111",
  "after": "2222222222222222222222222222222222222222",
  "repository": {"full_name": "ovh/cds"},
  "commits": ` + testPushCommits + `
}`

	s := &Service{}
	repoName, data, err := s.extractDataFromGithubRequest([]byte(body), "push")
	require.NoError(t, err)
	require.Equal(t, "ovh/cds", repoName)
	require.Equal(t, sdk.WorkflowHookEventNamePush, data.CDSEventName)
	require.Equal(t, "2222222222222222222222222222222222222222", data.Commit)
	require.Equal(t, "1111111111111111111111111111111111111111", data.CommitFrom)
	require.Equal(t, testPushExpectedPaths, data.Paths)
}

func Test_extractDataFromGitlabRequest_PathsAreSortedAndUnique(t *testing.T) {
	body := `{
  "object_kind": "push",
  "ref": "refs/heads/my-branch",
  "before": "1111111111111111111111111111111111111111",
  "after": "2222222222222222222222222222222222222222",
  "project": {"path_with_namespace": "ovh/cds"},
  "commits": ` + testPushCommits + `
}`

	s := &Service{}
	repoName, data, err := s.extractDataFromGitlabRequest([]byte(body), "Push Hook")
	require.NoError(t, err)
	require.Equal(t, "ovh/cds", repoName)
	require.Equal(t, sdk.WorkflowHookEventNamePush, data.CDSEventName)
	require.Equal(t, "2222222222222222222222222222222222222222", data.Commit)
	require.Equal(t, "1111111111111111111111111111111111111111", data.CommitFrom)
	require.Equal(t, testPushExpectedPaths, data.Paths)
}

func Test_extractDataFromGiteaRequest_PathsAreSortedAndUnique(t *testing.T) {
	body := `{
  "ref": "refs/heads/my-branch",
  "before": "1111111111111111111111111111111111111111",
  "after": "2222222222222222222222222222222222222222",
  "repository": {"full_name": "ovh/cds"},
  "commits": ` + testPushCommits + `
}`

	s := &Service{}
	repoName, data, err := s.extractDataFromGiteaRequest([]byte(body), "push")
	require.NoError(t, err)
	require.Equal(t, "ovh/cds", repoName)
	require.Equal(t, sdk.WorkflowHookEventNamePush, data.CDSEventName)
	require.Equal(t, "2222222222222222222222222222222222222222", data.Commit)
	require.Equal(t, "1111111111111111111111111111111111111111", data.CommitFrom)
	require.Equal(t, testPushExpectedPaths, data.Paths)
}

func Test_extractDataFromForgejoPushEvent_PathsAreSortedAndUnique(t *testing.T) {
	body := `{
  "ref": "refs/heads/my-branch",
  "before": "1111111111111111111111111111111111111111",
  "after": "2222222222222222222222222222222222222222",
  "repository": {"full_name": "ovh/cds"},
  "head_commit": {"id": "cccc"},
  "commits": ` + testPushCommits + `
}`

	s := &Service{}
	repoName, data, err := s.extractDataFromForgejoPushEvent(context.TODO(), []byte(body))
	require.NoError(t, err)
	require.Equal(t, "ovh/cds", repoName)
	require.Equal(t, sdk.WorkflowHookEventNamePush, data.CDSEventName)
	require.Equal(t, "2222222222222222222222222222222222222222", data.Commit)
	require.Equal(t, "1111111111111111111111111111111111111111", data.CommitFrom)
	require.Equal(t, testPushExpectedPaths, data.Paths)
}

func Test_isRefDeletion(t *testing.T) {
	s := &Service{}

	githubBody := `{"ref": "refs/heads/my-branch", "before": "1111111111111111111111111111111111111111", "after": "0000000000000000000000000000000000000000", "deleted": true, "repository": {"full_name": "ovh/cds"}, "commits": []}`
	_, data, err := s.extractDataFromGithubRequest([]byte(githubBody), "push")
	require.NoError(t, err)
	require.True(t, isRefDeletion(data))

	gitlabBody := `{"ref": "refs/heads/my-branch", "before": "1111111111111111111111111111111111111111", "after": "0000000000000000000000000000000000000000", "project": {"path_with_namespace": "ovh/cds"}, "commits": []}`
	_, data, err = s.extractDataFromGitlabRequest([]byte(gitlabBody), "Push Hook")
	require.NoError(t, err)
	require.True(t, isRefDeletion(data))

	bitbucketBody := `{"eventKey": "repo:refs_changed", "repository": {"slug": "cds", "project": {"key": "OVH"}}, "changes": [{"refId": "refs/heads/my-branch", "fromHash": "1111111111111111111111111111111111111111", "toHash": "0000000000000000000000000000000000000000", "type": "DELETE"}]}`
	_, data, err = s.extractDataFromBitbucketRequest([]byte(bitbucketBody))
	require.NoError(t, err)
	require.True(t, isRefDeletion(data))

	require.False(t, isRefDeletion(sdk.HookRepositoryEventExtractData{CDSEventName: sdk.WorkflowHookEventNamePush, Commit: "2222222222222222222222222222222222222222"}))
	require.False(t, isRefDeletion(sdk.HookRepositoryEventExtractData{CDSEventName: sdk.WorkflowHookEventNamePullRequest, Commit: NoCommit}))
}

func Test_extractDataFromForgejoPushEvent_NoHeadCommit(t *testing.T) {
	body := `{"ref": "refs/heads/my-branch", "before": "0000000000000000000000000000000000000000", "after": "2222222222222222222222222222222222222222", "repository": {"full_name": "ovh/cds"}, "commits": [], "head_commit": null}`

	s := &Service{}
	repoName, data, err := s.extractDataFromForgejoPushEvent(context.TODO(), []byte(body))
	require.NoError(t, err)
	require.Equal(t, "ovh/cds", repoName)
	require.Equal(t, "2222222222222222222222222222222222222222", data.Commit)
	require.False(t, data.CommitVerified)
}

const testForgejoCommitSignature = "-----BEGIN PGP SIGNATURE-----\n\niQIzBAABCAAdFiEEfYJxMHx+E0DPuqaA80S93OFfF9cFAmME7aIACgkQ80S93OFf\nF9eFWBAAq5hOcZIx/A+8J6/NwRtXMs5OW+TJxzJb5siXdRC8Mjrm+fqwpTPPHqtB\nbb7iuiRnmY/HqCegULiw4qVxDyA3sswyDHPLcyUcfG4drJGylPW9ZYg3YeRslX2B\niQykYZyd4h3R/euYAuBKA9vMGoWnaU/Vh22A11Po1pXpPq623FTkiFOSAZrD8Hql\nEvmlhw26qHSPlhsdSKsR+/FPvpLUXlNUiYB5oq7W9qy0yOOafgwZ9r3vvxshzvkt\nvW5zG+R05thQ8icCyrWfEfIWp+TTtQX3asOopnQG9dFs2LRODLXXaHTRVRB/MWPa\nNVvUD/dIzBVyNimpik+2Uqq5jWNiXavQmqoxyL9n4A372AIH7Hu78NnfmAz7VnYo\nyVHRNBryiCcYNj5g0x/WnGsDuhQr7170ODw7QfEYJdCPxGgYuhdYovHdjcMcgWpF\ncWEtayj8bhuLTjjxEsqXTv+psxwB55N5OUvyXmNAaFLhJSEI+l1VHW14L3gZFdPT\n+VgPQtT9a1+GEjPqLvZ6wLVTcSI9uogK6NHowmyM261FtFQqLVdkOdUU8RCR8qLC\nekZWQaJutqicIZTolAQyBPBw8aQz0i+uBUgdWkoiHf/zEEudu0b06IpDq2oYFFVH\nVmCuZ3/AcXrW6T3XXcE5pu+Rvsi57O7iR8i7TIP0CaDTr2FfQWc=\n=/H7t\n-----END PGP SIGNATURE-----"

func Test_extractDataFromForgejoPushEvent_SigningKey(t *testing.T) {
	commitKeyID, err := gpg.GetKeyIdFromSignature(testForgejoCommitSignature)
	require.NoError(t, err)

	tests := []struct {
		name         string
		ref          string
		wantKeyID    string
		wantVerified bool
	}{
		{name: "branch push keeps the head commit key", ref: "refs/heads/master", wantKeyID: commitKeyID, wantVerified: true},
		{name: "tag push ignores the tagged commit key", ref: "refs/tags/v1.0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body, err := json.Marshal(map[string]any{
				"ref":        tt.ref,
				"before":     NoCommit,
				"after":      "2222222222222222222222222222222222222222",
				"repository": map[string]any{"full_name": "ovh/cds"},
				"commits":    []any{},
				"head_commit": map[string]any{
					"id":           "2222222222222222222222222222222222222222",
					"verification": map[string]any{"verified": true, "signature": testForgejoCommitSignature},
				},
			})
			require.NoError(t, err)

			s := &Service{}
			_, data, err := s.extractDataFromForgejoPushEvent(context.TODO(), body)
			require.NoError(t, err)
			require.Equal(t, tt.ref, data.Ref)
			require.Equal(t, tt.wantKeyID, data.CommitGpgKeyID)
			require.Equal(t, tt.wantVerified, data.CommitVerified)
		})
	}
}

// Forgejo PR fixture whose database id (4242) differs from its number (7).
const testForgejoPR = `{
    "id": 4242,
    "number": 7,
    "head": {"ref": "my-feature", "sha": "2222222222222222222222222222222222222222"},
    "base": {"ref": "master", "sha": "1111111111111111111111111111111111111111"}
  }`

func Test_extractDataFromForgejoIssueCommentPREvent(t *testing.T) {
	s := &Service{}
	for action, eventType := range map[HookIssueCommentAction]sdk.WorkflowHookEventType{
		HookIssueCommentCreated: sdk.WorkflowHookEventTypePullRequestCommentCreated,
		HookIssueCommentEdited:  sdk.WorkflowHookEventTypePullRequestCommentEdited,
		HookIssueCommentDeleted: sdk.WorkflowHookEventTypePullRequestCommentDeleted,
	} {
		body := `{
  "action": "` + string(action) + `",
  "is_pull": true,
  "issue": {"id": 4241, "number": 7},
  "pull_request": ` + testForgejoPR + `,
  "comment": {"id": 99, "body": "/retest"},
  "repository": {"full_name": "ovh/cds"}
}`
		repoName, data, err := s.extractDataFromForgejoIssueCommentPREvent([]byte(body))
		require.NoError(t, err)
		require.Equal(t, "ovh/cds", repoName)
		require.Equal(t, sdk.WorkflowHookEventNamePullRequestComment, data.CDSEventName)
		require.Equal(t, eventType, data.CDSEventType)
		require.Equal(t, int64(7), data.PullRequestID)
		require.Equal(t, "refs/heads/my-feature", data.Ref)
		require.Equal(t, "2222222222222222222222222222222222222222", data.Commit)
		require.Equal(t, "refs/heads/master", data.PullRequestRefTo)
		require.Equal(t, "/retest", data.Comment)
	}
}

func Test_extractDataFromForgejoPullRequestEvents_UsePullRequestNumber(t *testing.T) {
	s := &Service{}

	prBody := `{"action": "opened", "number": 7, "pull_request": ` + testForgejoPR + `, "repository": {"full_name": "ovh/cds"}}`
	_, data, err := s.extractDataFromForgejoPullRequestEvent([]byte(prBody), string(ForgejoEventTypePullRequest))
	require.NoError(t, err)
	require.Equal(t, int64(7), data.PullRequestID)

	reviewBody := `{"action": "reviewed", "number": 7, "pull_request": ` + testForgejoPR + `, "review": {"type": "pull_request_review_comment", "content": "lgtm"}, "repository": {"full_name": "ovh/cds"}}`
	_, data, err = s.extractDataFromForgejoPullRequestCommentEvent([]byte(reviewBody))
	require.NoError(t, err)
	require.Equal(t, int64(7), data.PullRequestID)
	require.Equal(t, "lgtm", data.Comment)
}

func Test_extractDataFromForgejoPullRequestEvents_MissingPullRequest(t *testing.T) {
	s := &Service{}

	_, _, err := s.extractDataFromForgejoIssueCommentPREvent([]byte(`{"action": "created", "comment": {"body": "/retest"}, "repository": {"full_name": "ovh/cds"}}`))
	require.Error(t, err)

	_, _, err = s.extractDataFromForgejoPullRequestEvent([]byte(`{"action": "opened", "repository": {"full_name": "ovh/cds"}}`), string(ForgejoEventTypePullRequest))
	require.Error(t, err)

	_, _, err = s.extractDataFromForgejoPullRequestCommentEvent([]byte(`{"action": "reviewed", "repository": {"full_name": "ovh/cds"}}`))
	require.Error(t, err)
}
