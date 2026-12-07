package forgejo

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ovh/cds/sdk"
)

func TestToVCSRepoParent(t *testing.T) {
	var fork, origin Repository
	require.NoError(t, json.Unmarshal([]byte(`{"id":2,"full_name":"khopa/cds","fork":true,"parent":{"id":1,"full_name":"ovh/cds"}}`), &fork))
	require.NoError(t, json.Unmarshal([]byte(`{"id":1,"full_name":"ovh/cds"}`), &origin))

	client := &forgejoClient{}
	require.Equal(t, "ovh/cds", client.ToVCSRepo(&fork).Parent)
	require.Empty(t, client.ToVCSRepo(&origin).Parent)
}

func TestRepoByFullname(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/repos/ovh/cds", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":1,"full_name":"ovh/cds"}`))
	})
	mux.HandleFunc("GET /api/v1/repos/ovh/unknown", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"The target couldn't be found."}`))
	})
	mux.HandleFunc("GET /api/v1/repos/ovh/broken", func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "internal error", http.StatusInternalServerError)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := &forgejoClient{client: newForgejoHTTPClient(srv.URL, "user", "token")}

	repo, err := client.RepoByFullname(context.TODO(), "ovh/cds")
	require.NoError(t, err)
	require.Equal(t, "ovh/cds", repo.Fullname)

	_, err = client.RepoByFullname(context.TODO(), "ovh/unknown")
	require.True(t, sdk.ErrorIs(err, sdk.ErrRepoNotFound), "%v", err)

	_, err = client.RepoByFullname(context.TODO(), "ovh/broken")
	require.Error(t, err)
	require.False(t, sdk.ErrorIs(err, sdk.ErrRepoNotFound))
}

func TestSearchRepos(t *testing.T) {
	// Forgejo answers per keyword: a plain one matches names and topics, "owner/" the owners
	results := map[string][]string{
		"secu":  {"sgu/cds-secu", "ovh/api", "secu-team/secu-lib"},
		"secu/": {"secu-team/secu-lib", "secu-team/tools"},
		"cds":   {"ovh/cds", "ovh/old-cds", "sgu/cds-secu"},
		"cds/":  {"cds-team/tools"},
		"ovh/c": {"xovh/abc", "ovh/cds"},
	}
	ids := map[string]int{}
	for _, names := range results {
		for _, name := range names {
			if _, has := ids[name]; !has {
				ids[name] = len(ids) + 1
			}
		}
	}

	var mutex sync.Mutex
	var queries []string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/repos/search", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		mutex.Lock()
		queries = append(queries, q)
		mutex.Unlock()
		data := []map[string]any{}
		for _, name := range results[q] {
			data = append(data, map[string]any{"id": ids[name], "full_name": name})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": data})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := &forgejoClient{client: newForgejoHTTPClient(srv.URL, "user", "token")}

	tests := []struct {
		query   string
		queries []string
		want    []string
	}{
		// Owner prefix matches come first; ovh/api only matched on a topic
		{query: "SECU", queries: []string{"secu", "secu/"}, want: []string{"secu-team/secu-lib", "secu-team/tools", "sgu/cds-secu"}},
		{query: "cds", queries: []string{"cds", "cds/"}, want: []string{"ovh/cds", "cds-team/tools", "sgu/cds-secu", "ovh/old-cds"}},
		{query: "ovh/c", queries: []string{"ovh/c"}, want: []string{"ovh/cds", "xovh/abc"}},
		{query: "unknown", queries: []string{"unknown", "unknown/"}, want: nil},
		{query: "unknown/x", queries: []string{"unknown/x"}, want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			queries = nil
			repos, err := client.SearchRepos(context.TODO(), tt.query)
			require.NoError(t, err)
			require.NotNil(t, repos)
			var got []string
			for _, r := range repos {
				got = append(got, r.Fullname)
			}
			require.Equal(t, tt.want, got)
			require.ElementsMatch(t, tt.queries, queries)
		})
	}
}

func TestReposStopsAtMaxResults(t *testing.T) {
	var calls int
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/repos/search", func(w http.ResponseWriter, r *http.Request) {
		calls++
		require.Empty(t, r.URL.Query().Get("q"))
		data := make([]map[string]any, 50)
		for i := range data {
			data[i] = map[string]any{"id": calls*100 + i}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": data})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := &forgejoClient{client: newForgejoHTTPClient(srv.URL, "user", "token")}

	repos, err := client.Repos(context.TODO())
	require.NoError(t, err)
	require.Len(t, repos, 200)
	require.Equal(t, 4, calls)
}
