package hooks

import (
	"context"
	"strings"

	"github.com/rockbears/log"

	"github.com/ovh/cds/sdk"
)

func (s *Service) generatePayloadFromBitbucketCloudRequest(ctx context.Context, t *sdk.TaskExecution, event string) ([]map[string]interface{}, error) {
	payloads := []map[string]interface{}{}

	var request BitbucketCloudWebHookEvent
	if err := sdk.JSONUnmarshal(t.WebHook.RequestBody, &request); err != nil {
		return nil, sdk.WrapError(err, "unable ro read bitbucket request: %s", string(t.WebHook.RequestBody))
	}

	payload := make(map[string]interface{})
	payload[GIT_EVENT] = event
	getVariableFromBitbucketCloudAuthor(payload, request.Actor)
	getVariableFromBitbucketCloudRepository(payload, request.Repository)
	getPayloadStringVariable(ctx, payload, request)

	if event == "pullrequest:created" {
		pr := request.PullRequest
		if pr == nil || pr.ID <= 0 || !pr.Source.isComplete() || !pr.Destination.isComplete() {
			return nil, sdk.NewErrorFrom(sdk.ErrWrongRequest, "incomplete Bitbucket Cloud pull request")
		}

		// Build the source revision, keeping the target distinct for pull requests from forks.
		payload[PR_ID] = pr.ID
		payload[PR_TITLE] = pr.Title
		payload[PR_STATE] = pr.State
		payload[GIT_REPOSITORY] = pr.Source.Repository.FullName
		payload[GIT_BRANCH] = pr.Source.Branch.Name
		payload[GIT_HASH] = pr.Source.Commit.Hash
		payload[GIT_HASH_SHORT] = sdk.StringFirstN(pr.Source.Commit.Hash, 7)
		payload[GIT_REPOSITORY_DEST] = pr.Destination.Repository.FullName
		payload[GIT_BRANCH_DEST] = pr.Destination.Branch.Name
		payload[GIT_HASH_DEST] = pr.Destination.Commit.Hash
		return []map[string]interface{}{payload}, nil
	}

	for _, pushChange := range request.Push.Changes {
		if pushChange.Closed {
			continue
		}

		payloadChange := make(map[string]interface{})
		for k, v := range payload {
			payloadChange[k] = v
		}

		getVariableFromBitbucketCloudChange(ctx, payloadChange, pushChange)
		payloads = append(payloads, payloadChange)
	}

	return payloads, nil
}

func getVariableFromBitbucketCloudChange(ctx context.Context, payload map[string]interface{}, change BitbucketCloudChange) {
	if change.New.Type == "branch" {
		branch := strings.TrimPrefix(change.New.Name, sdk.GitRefBranchPrefix)
		payload[GIT_BRANCH] = branch
	} else if change.New.Type == "tag" {
		payload[GIT_TAG] = strings.TrimPrefix(change.New.Name, sdk.GitRefTagPrefix)
	} else {
		log.Warn(ctx, "unknown push type: %s", change.New.Type)
		return
	}
	payload[GIT_HASH_BEFORE] = change.Old.Target.Hash
	payload[GIT_HASH] = change.New.Target.Hash
	payload[GIT_HASH_SHORT] = sdk.StringFirstN(change.New.Target.Hash, 7)
}

func getVariableFromBitbucketCloudRepository(payload map[string]interface{}, repo *BitbucketCloudRepository) {
	if repo == nil {
		return
	}
	payload[GIT_REPOSITORY] = repo.FullName
}

func getVariableFromBitbucketCloudAuthor(payload map[string]interface{}, actor *BitbucketCloudActor) {
	if actor == nil {
		return
	}
	payload[GIT_AUTHOR] = actor.DisplayName
	payload[CDS_TRIGGERED_BY_USERNAME] = actor.Username
	payload[CDS_TRIGGERED_BY_FULLNAME] = actor.DisplayName
}
