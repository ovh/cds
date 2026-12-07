package forgejo

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"

	"github.com/ovh/cds/sdk"
)

// reposMaxResults caps a listing since an empty search matches every repository visible on the instance.
const reposMaxResults = 200

func (f *forgejoClient) Repos(ctx context.Context) ([]sdk.VCSRepo, error) {
	return f.searchRepos(ctx, "")
}

// SearchRepos returns the repositories whose fullname contains query, case ignored; "owner/name" matches the owners
// containing owner and the names containing name. Exact matches come first, then prefix ones, then the others.
func (f *forgejoClient) SearchRepos(ctx context.Context, query string) ([]sdk.VCSRepo, error) {
	query = strings.ToLower(query)
	// Never nil: no result is sent as [], not null
	repos := []sdk.VCSRepo{}
	if strings.Contains(query, "/") {
		var err error
		if repos, err = f.searchRepos(ctx, query); err != nil {
			return nil, err
		}
	} else {
		// Forgejo matches a plain keyword on the repository name only, and "keyword/" on the owner
		var byName, byOwner []sdk.VCSRepo
		var errName, errOwner error
		var wg sync.WaitGroup
		wg.Go(func() { byName, errName = f.searchRepos(ctx, query) })
		wg.Go(func() { byOwner, errOwner = f.searchRepos(ctx, query+"/") })
		wg.Wait()
		if err := errors.Join(errName, errOwner); err != nil {
			return nil, err
		}
		seen := make(map[string]struct{}, len(byName)+len(byOwner))
		for _, r := range append(byName, byOwner...) {
			// Repositories only matched on a topic are dropped
			if _, has := seen[r.ID]; has || !strings.Contains(strings.ToLower(r.Fullname), query) {
				continue
			}
			seen[r.ID] = struct{}{}
			repos = append(repos, r)
		}
	}

	slices.SortStableFunc(repos, func(a, b sdk.VCSRepo) int {
		return cmp.Or(
			cmp.Compare(searchRank(a, query), searchRank(b, query)),
			strings.Compare(strings.ToLower(a.Fullname), strings.ToLower(b.Fullname)),
		)
	})
	if len(repos) > reposMaxResults {
		repos = repos[:reposMaxResults]
	}
	return repos, nil
}

// searchRank is 0 when the fullname, owner or name equals query, 1 when one of them starts with it, 2 otherwise.
func searchRank(repo sdk.VCSRepo, query string) int {
	fullname := strings.ToLower(repo.Fullname)
	owner, name, _ := strings.Cut(fullname, "/")
	switch {
	case fullname == query || owner == query || name == query:
		return 0
	case strings.HasPrefix(fullname, query) || strings.HasPrefix(owner, query) || strings.HasPrefix(name, query):
		return 1
	}
	return 2
}

func (f *forgejoClient) searchRepos(ctx context.Context, query string) ([]sdk.VCSRepo, error) {
	const pageSize = 50
	basePath := "/repos/search"
	if query != "" {
		basePath += "?q=" + url.QueryEscape(query)
	}

	var allRepos []*Repository
	for page := 1; ; page++ {
		var searchResult struct {
			Repos []*Repository `json:"data"`
			OK    bool          `json:"ok"`
		}
		apiPath := buildPaginatedPath(basePath, ListOptions{Page: page, PageSize: pageSize})
		if _, err := f.client.get(ctx, apiPath, &searchResult); err != nil {
			return nil, err
		}
		allRepos = append(allRepos, searchResult.Repos...)
		if len(searchResult.Repos) < pageSize || len(allRepos) >= reposMaxResults {
			break
		}
	}
	if len(allRepos) > reposMaxResults {
		allRepos = allRepos[:reposMaxResults]
	}

	repositories := make([]sdk.VCSRepo, 0, len(allRepos))
	for _, r := range allRepos {
		repositories = append(repositories, f.ToVCSRepo(r))
	}
	return repositories, nil
}

func (f *forgejoClient) RepoByFullname(ctx context.Context, fullname string) (sdk.VCSRepo, error) {
	owner, repoName, err := getRepo(fullname)
	if err != nil {
		return sdk.VCSRepo{}, err
	}

	var repo Repository
	resp, err := f.client.get(ctx, fmt.Sprintf("/repos/%s/%s", owner, repoName), &repo)
	if err != nil {
		if resp != nil && resp.StatusCode == http.StatusNotFound {
			return sdk.VCSRepo{}, sdk.NewError(sdk.ErrRepoNotFound, err)
		}
		return sdk.VCSRepo{}, err
	}
	return f.ToVCSRepo(&repo), nil
}

func (f *forgejoClient) UserHasWritePermission(ctx context.Context, repo string) (bool, error) {
	return false, sdk.WithStack(sdk.ErrNotImplemented)
}

func (f *forgejoClient) ToVCSRepo(repo *Repository) sdk.VCSRepo {
	r := sdk.VCSRepo{
		URL:                  repo.HTMLURL,
		URLCommitFormat:      repo.HTMLURL + "/commit/%s",
		URLTagFormat:         repo.HTMLURL + "/commits/tag/%s",
		URLBranchFormat:      repo.HTMLURL + "/commits/branch/%s",
		URLPullRequestFormat: repo.HTMLURL + "/pulls/%d",
		Name:                 repo.Name,
		ID:                   fmt.Sprintf("%d", repo.ID),
		Fullname:             repo.FullName,
		HTTPCloneURL:         repo.CloneURL,
		SSHCloneURL:          repo.SSHURL,
		Slug:                 repo.Name,
	}
	if repo.Parent != nil {
		r.Parent = repo.Parent.FullName
	}
	return r
}
