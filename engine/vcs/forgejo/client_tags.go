package forgejo

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/ovh/cds/sdk"
)

// Tags retrieve tags
func (c *forgejoClient) Tags(ctx context.Context, fullname string) ([]sdk.VCSTag, error) {
	owner, repo, err := getRepo(fullname)
	if err != nil {
		return nil, err
	}

	const maxResults = 200
	const pageSize = 50
	basePath := fmt.Sprintf("/repos/%s/%s/tags", owner, repo)

	var allTags []*Tag
	for page := 1; ; page++ {
		var pageTags []*Tag
		apiPath := buildPaginatedPath(basePath, ListOptions{Page: page, PageSize: pageSize})
		if _, err := c.client.get(ctx, apiPath, &pageTags); err != nil {
			return nil, err
		}
		allTags = append(allTags, pageTags...)
		if len(pageTags) < pageSize || len(allTags) >= maxResults {
			break
		}
	}
	if len(allTags) > maxResults {
		allTags = allTags[:maxResults]
	}

	ret := make([]sdk.VCSTag, 0, len(allTags))
	for _, tag := range allTags {
		vcsTag := sdk.VCSTag{
			Tag: tag.Name,
			Sha: tag.ID,
		}
		if tag.Commit != nil {
			vcsTag.Hash = tag.Commit.SHA
		}
		ret = append(ret, vcsTag)
	}

	return ret, nil
}

func (c *forgejoClient) Tag(ctx context.Context, fullname string, tagName string) (sdk.VCSTag, error) {
	owner, repo, err := getRepo(fullname)
	if err != nil {
		return sdk.VCSTag{}, err
	}

	// Step 1: Get the tag to obtain its sha and commit sha
	var tag Tag
	apiPath := fmt.Sprintf("/repos/%s/%s/tags/%s", owner, repo, url.PathEscape(tagName))
	if _, err := c.client.get(ctx, apiPath, &tag); err != nil {
		return sdk.VCSTag{}, err
	}

	vcsTag := sdk.VCSTag{
		Tag:     tag.Name,
		Sha:     tag.ID,
		Message: tag.Message,
	}
	if tag.Commit != nil {
		vcsTag.Hash = tag.Commit.SHA
	}

	// Step 2: the annotated tag object carries the tagger and the tag signature
	var annotated AnnotatedTag
	gitTagPath := fmt.Sprintf("/repos/%s/%s/git/tags/%s", owner, repo, url.PathEscape(tag.ID))
	resp, err := c.client.get(ctx, gitTagPath, &annotated)
	if err != nil {
		// A lightweight tag has no tag object (Forgejo answers 400): it is unsigned
		if resp != nil && (resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusNotFound) {
			return vcsTag, nil
		}
		return sdk.VCSTag{}, err
	}

	if annotated.Tagger != nil {
		vcsTag.Tagger = sdk.VCSAuthor{
			Name:        annotated.Tagger.Name,
			Email:       annotated.Tagger.Email,
			DisplayName: annotated.Tagger.Name,
		}
	}
	if annotated.Message != "" {
		vcsTag.Message = annotated.Message
	}
	if annotated.Object != nil {
		vcsTag.Hash = annotated.Object.SHA
	}
	// Forgejo reports the commit verification for an unsigned tag: only keep the tag's own signature
	if v := annotated.Verification; v != nil && strings.HasPrefix(v.Payload, "object ") {
		vcsTag.Signature = v.Signature
		vcsTag.Verified = v.Verified
		vcsTag.VerificationReason = v.Reason
	}
	return vcsTag, nil
}
