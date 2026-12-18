package elasticsearch

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/defensestation/osquery"
	"github.com/opensearch-project/opensearch-go/v4"
	"github.com/opensearch-project/opensearch-go/v4/opensearchapi"
	"github.com/rockbears/log"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/ovh/cds/engine/elasticsearch/mock_elasticsearch"
)

func requireRangeQuery(t *testing.T, expected string) gomock.Matcher {
	return gomock.Cond(func(x any) bool {
		btes, err := json.Marshal(x.(*osquery.SearchRequest).Map())
		require.NoError(t, err)
		require.JSONEq(t, expected, string(btes))
		return true
	})
}

func Test_purgeEvents(t *testing.T) {
	log.Factory = log.NewTestingWrapper(t)

	// An unset retention keeps 3 years, so an installation that never sets it does not keep its
	// events forever by accident.
	t.Run("an unset retention purges at the default", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mockESClient := mock_elasticsearch.NewMockESClient(ctrl)
		s := Service{esClient: mockESClient}
		s.Cfg.ElasticSearch.IndexEvents = "events"
		s.Cfg.ElasticSearch.IndexEventsV2 = "events-v2"

		mockESClient.EXPECT().DeleteByQuery(gomock.Any(), "events", requireRangeQuery(t, `{"query":{"range":{"timestamp":{"lt":"now-1095d"}}}}`), gomock.Any(), gomock.Any()).Return("task-1", nil)
		mockESClient.EXPECT().DeleteByQuery(gomock.Any(), "events-v2", requireRangeQuery(t, `{"query":{"range":{"timestamp":{"lt":"now-1095d"}}}}`), gomock.Any(), gomock.Any()).Return("task-2", nil)
		require.NoError(t, s.purgeEvents(context.TODO()))
	})

	// Only an explicit negative retention keeps everything: nothing is deleted, and the purge loop
	// is not started.
	t.Run("a negative retention disables the purge", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mockESClient := mock_elasticsearch.NewMockESClient(ctrl)
		s := Service{esClient: mockESClient}
		s.Cfg.ElasticSearch.IndexEvents = "events"
		s.Cfg.ElasticSearch.EventsRetention = -1
		s.Cfg.ElasticSearch.IndexEventsV2 = "events-v2"
		s.Cfg.ElasticSearch.EventsV2Retention = -1

		require.Empty(t, s.eventsIndexesToPurge())
		require.NoError(t, s.purgeEvents(context.TODO()))
	})

	// Each index keeps its own number of days, and no document younger than the retention
	// matches: the range is strictly older than now minus the retention.
	t.Run("each index is purged with its own retention", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mockESClient := mock_elasticsearch.NewMockESClient(ctrl)
		s := Service{esClient: mockESClient}
		s.Cfg.ElasticSearch.IndexEvents = "events"
		s.Cfg.ElasticSearch.EventsRetention = 365
		s.Cfg.ElasticSearch.IndexEventsV2 = "events-v2"
		s.Cfg.ElasticSearch.EventsV2Retention = 30

		mockESClient.EXPECT().DeleteByQuery(gomock.Any(), "events", requireRangeQuery(t, `{"query":{"range":{"timestamp":{"lt":"now-365d"}}}}`), gomock.Any(), gomock.Any()).Return("task-1", nil)
		mockESClient.EXPECT().DeleteByQuery(gomock.Any(), "events-v2", requireRangeQuery(t, `{"query":{"range":{"timestamp":{"lt":"now-30d"}}}}`), gomock.Any(), gomock.Any()).Return("task-2", nil)
		require.NoError(t, s.purgeEvents(context.TODO()))
	})

	// A backlog goes little by little: every delete is bounded and throttled, so a run deletes a
	// known number of documents at a pace the cluster can take.
	t.Run("every delete is bounded and throttled", func(t *testing.T) {
		for _, tt := range []struct {
			name                  string
			purgeMaxDocs          int
			purgeDocsPerSecond    int
			expectedMaxDocs       int
			expectedDocsPerSecond int
		}{
			{name: "unset", expectedMaxDocs: 1000000, expectedDocsPerSecond: 200},
			{name: "configured", purgeMaxDocs: 10000000, purgeDocsPerSecond: 500, expectedMaxDocs: 10000000, expectedDocsPerSecond: 500},
		} {
			t.Run(tt.name, func(t *testing.T) {
				ctrl := gomock.NewController(t)
				mockESClient := mock_elasticsearch.NewMockESClient(ctrl)
				s := Service{esClient: mockESClient}
				s.Cfg.ElasticSearch.IndexEvents = "events"
				s.Cfg.ElasticSearch.IndexEventsV2 = "events-v2"
				s.Cfg.ElasticSearch.PurgeMaxDocs = tt.purgeMaxDocs
				s.Cfg.ElasticSearch.PurgeDocsPerSecond = tt.purgeDocsPerSecond

				mockESClient.EXPECT().DeleteByQuery(gomock.Any(), "events", gomock.Any(), tt.expectedMaxDocs, tt.expectedDocsPerSecond).Return("task-1", nil)
				mockESClient.EXPECT().DeleteByQuery(gomock.Any(), "events-v2", gomock.Any(), tt.expectedMaxDocs, tt.expectedDocsPerSecond).Return("task-2", nil)
				require.NoError(t, s.purgeEvents(context.TODO()))
			})
		}
	})

	// A retention without an index name must not send a delete on all the indexes.
	t.Run("a retention without an index is ignored", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mockESClient := mock_elasticsearch.NewMockESClient(ctrl)
		s := Service{esClient: mockESClient}
		s.Cfg.ElasticSearch.EventsRetention = 365
		s.Cfg.ElasticSearch.EventsV2Retention = 365

		require.NoError(t, s.purgeEvents(context.TODO()))
	})

	// A purge that fails must not fail silently.
	t.Run("a delete error is returned", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mockESClient := mock_elasticsearch.NewMockESClient(ctrl)
		s := Service{esClient: mockESClient}
		s.Cfg.ElasticSearch.IndexEvents = "events"
		s.Cfg.ElasticSearch.EventsRetention = 365

		mockESClient.EXPECT().DeleteByQuery(gomock.Any(), "events", gomock.Any(), gomock.Any(), gomock.Any()).Return("", errors.New("forbidden"))
		require.Error(t, s.purgeEvents(context.TODO()))
	})

	// The indexes are independent: a missing or refused indexEvents must not stop indexEventsV2
	// from being purged, else it grows without bound while its own retention is set.
	t.Run("a failing index does not stop the next one", func(t *testing.T) {
		ctrl := gomock.NewController(t)
		mockESClient := mock_elasticsearch.NewMockESClient(ctrl)
		s := Service{esClient: mockESClient}
		s.Cfg.ElasticSearch.IndexEvents = "events"
		s.Cfg.ElasticSearch.EventsRetention = 365
		s.Cfg.ElasticSearch.IndexEventsV2 = "events-v2"
		s.Cfg.ElasticSearch.EventsV2Retention = 365

		errForbidden := errors.New("forbidden")
		mockESClient.EXPECT().DeleteByQuery(gomock.Any(), "events", gomock.Any(), gomock.Any(), gomock.Any()).Return("", errForbidden)
		mockESClient.EXPECT().DeleteByQuery(gomock.Any(), "events-v2", gomock.Any(), gomock.Any(), gomock.Any()).Return("task-2", nil)
		require.ErrorIs(t, s.purgeEvents(context.TODO()), errForbidden)
	})
}

func newTestDeleteByQueryClient(t *testing.T, status int, body string) (*esClient, *http.Request, *[]byte) {
	var received http.Request
	var receivedBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = *r
		receivedBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	client, err := opensearchapi.NewClient(opensearchapi.Config{
		Client: opensearch.Config{Addresses: []string{srv.URL}},
	})
	require.NoError(t, err)
	return &esClient{client: client}, &received, &receivedBody
}

func Test_esClient_DeleteByQuery(t *testing.T) {
	c, received, receivedBody := newTestDeleteByQueryClient(t, http.StatusOK, `{"task":"node:42"}`)

	query := osquery.Search().Query(osquery.Range("timestamp").Lt("now-365d"))
	task, err := c.DeleteByQuery(context.TODO(), "events", query, 1000000, 1000)
	require.NoError(t, err)
	require.Equal(t, "node:42", task)
	require.Equal(t, http.MethodPost, received.Method)
	require.Equal(t, "/events/_delete_by_query", received.URL.Path)
	require.Equal(t, "proceed", received.URL.Query().Get("conflicts"))
	require.Equal(t, "false", received.URL.Query().Get("wait_for_completion"))
	require.Equal(t, "1000000", received.URL.Query().Get("max_docs"))
	require.Equal(t, "1000", received.URL.Query().Get("requests_per_second"))
	require.JSONEq(t, `{"query":{"range":{"timestamp":{"lt":"now-365d"}}}}`, string(*receivedBody))
}

// Unlike the indexing of events, a refused delete must reach the caller.
func Test_esClient_DeleteByQuery_error(t *testing.T) {
	c, _, _ := newTestDeleteByQueryClient(t, http.StatusForbidden, `{"error":{"type":"security_exception","reason":"no permissions"},"status":403}`)

	query := osquery.Search().Query(osquery.Range("timestamp").Lt("now-365d"))
	_, err := c.DeleteByQuery(context.TODO(), "events", query, 1000000, 1000)
	require.Error(t, err)
}
