package elasticsearch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/defensestation/osquery"
	"github.com/opensearch-project/opensearch-go/v4"
	"github.com/opensearch-project/opensearch-go/v4/opensearchapi"

	"github.com/ovh/cds/engine/api"
	"github.com/ovh/cds/engine/service"
	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/event"
)

const indexNotFoundException = "index_not_found_exception"

// Service is the elasticsearch service
type Service struct {
	service.Common
	Cfg      Configuration
	Router   *api.Router
	esClient ESClient
}

type ESClient interface {
	SearchDoc(ctx context.Context, index string, query *osquery.SearchRequest, sorts []string, from, size int) (*opensearchapi.SearchResp, error)
	Ping(ctx context.Context) error
	IndexDocWithoutType(ctx context.Context, index, id string, body interface{}) (*opensearchapi.DocumentCreateResp, error)
	IndexDocWithExternalVersion(ctx context.Context, index, id string, version int64, body interface{}) (*opensearchapi.DocumentCreateResp, error)
	DeleteByQuery(ctx context.Context, index string, query *osquery.SearchRequest, maxDocs, requestsPerSecond int) (string, error)
}

// errVersionConflict is returned when the stored document has a higher version than the one sent.
var errVersionConflict = errors.New("version conflict")

type esClient struct {
	client *opensearchapi.Client
}

func (c *esClient) IndexDocWithoutType(ctx context.Context, index, id string, body interface{}) (*opensearchapi.DocumentCreateResp, error) {
	return c.indexDoc(ctx, index, id, nil, body)
}

// IndexDocWithExternalVersion indexes the document unless the stored one has a higher version,
// in which case it returns errVersionConflict.
func (c *esClient) IndexDocWithExternalVersion(ctx context.Context, index, id string, version int64, body interface{}) (*opensearchapi.DocumentCreateResp, error) {
	params := map[string]string{
		"version":      strconv.FormatInt(version, 10),
		"version_type": "external_gte",
	}
	return c.indexDoc(ctx, index, id, params, body)
}

func (c *esClient) indexDoc(ctx context.Context, index, id string, params map[string]string, body interface{}) (*opensearchapi.DocumentCreateResp, error) {
	btes, err := json.Marshal(body)
	if err != nil {
		return nil, sdk.WrapError(err, "unable to prepare index body")
	}
	if id == "" {
		id = sdk.UUID()
	}

	r := opensearchapi.DocumentCreateReq{
		Index:      index,
		DocumentID: id,
		Body:       bytes.NewReader(btes),
	}

	var path strings.Builder
	// https://opensearch.org/docs/latest/api-reference/document-apis/index-document/#path-and-http-methods
	path.Grow(10 + len(r.Index) + len(r.DocumentID))
	path.WriteString("/")
	path.WriteString(r.Index)
	path.WriteString("/_doc/")
	path.WriteString(r.DocumentID)
	br, err := opensearch.BuildRequest(
		"PUT",
		path.String(),
		r.Body,
		params,
		r.Header,
	)
	if err != nil {
		return nil, sdk.WrapError(err, "error on BuildRequest")
	}

	documentResp := opensearchapi.DocumentCreateResp{}

	resp, err := c.Do(ctx, br, &documentResp)
	if err != nil {
		return nil, err
	}
	if resp != nil && resp.StatusCode == http.StatusConflict {
		return nil, errVersionConflict
	}
	if resp != nil && resp.StatusCode > 400 {
		return nil, sdk.WrapError(err, "error on create or update document")
	}
	return &documentResp, nil
}

func (c *esClient) Do(ctx context.Context, httpReq *http.Request, dataPointer interface{}) (*opensearch.Response, error) {
	httpReq = httpReq.WithContext(ctx)
	resp, err := c.client.Client.Perform(httpReq)
	if err != nil {
		return nil, err
	}

	response := &opensearch.Response{
		StatusCode: resp.StatusCode,
		Body:       resp.Body,
		Header:     resp.Header,
	}

	if dataPointer != nil && resp.Body != nil && !response.IsError() {
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			return response, sdk.WrapError(err, "error on read body")
		}

		response.Body = io.NopCloser(bytes.NewReader(data))

		if err := json.Unmarshal(data, dataPointer); err != nil {
			return response, sdk.WrapError(err, "error on json unmarshal data: %v", data)
		}
	}

	return response, nil
}

func (c *esClient) SearchDoc(ctx context.Context, index string, query *osquery.SearchRequest, sorts []string, from, size int) (*opensearchapi.SearchResp, error) {
	var body bytes.Buffer
	_ = json.NewEncoder(&body).Encode(query.Map())

	params := opensearchapi.SearchParams{
		Sort: sorts,
		Size: &size,
	}

	if from > -1 {
		params.From = &from
	}

	return c.client.Search(ctx, &opensearchapi.SearchReq{
		Indices: []string{index},
		Body:    &body,
		Params:  params,
	})
}

// DeleteByQuery starts the deletion of at most maxDocs documents matching the query, throttled to
// requestsPerSecond, without waiting for it, and returns the id of the task running it.
func (c *esClient) DeleteByQuery(ctx context.Context, index string, query *osquery.SearchRequest, maxDocs, requestsPerSecond int) (string, error) {
	var body bytes.Buffer
	if err := json.NewEncoder(&body).Encode(query.Map()); err != nil {
		return "", sdk.WrapError(err, "unable to prepare delete by query body")
	}

	waitForCompletion := false
	resp, err := c.client.Document.DeleteByQuery(ctx, opensearchapi.DocumentDeleteByQueryReq{
		Indices: []string{index},
		Body:    &body,
		Params: opensearchapi.DocumentDeleteByQueryParams{
			Conflicts:         "proceed",
			WaitForCompletion: &waitForCompletion,
			MaxDocs:           &maxDocs,
			RequestsPerSecond: &requestsPerSecond,
		},
	})
	if err != nil {
		return "", sdk.WrapError(err, "unable to delete by query on index %s", index)
	}
	return resp.Task, nil
}

func (c *esClient) Ping(ctx context.Context) error {
	_, err := c.client.Ping(ctx, &opensearchapi.PingReq{Params: opensearchapi.PingParams{}})
	return err
}

var _ ESClient = new(esClient)

// Configuration is the vcs configuration structure
type Configuration struct {
	Name          string                          `toml:"name" comment:"Name of this CDS elasticsearch Service\n Enter a name to enable this service" json:"name"`
	HTTP          service.HTTPRouterConfiguration `toml:"http" comment:"######################\n CDS Elasticsearch HTTP Configuration \n######################" json:"http"`
	URL           string                          `default:"http://localhost:8088" json:"url"`
	ElasticSearch struct {
		URL                string `toml:"url" json:"url"`
		Username           string `toml:"username" json:"username"`
		Password           string `toml:"password" json:"-"`
		IndexEventsV2      string `toml:"indexEventsV2" commented:"true" comment:"index to store CDS events v2" json:"indexEventsV2"`
		EventsV2Retention  int    `toml:"eventsV2Retention" commented:"true" comment:"number of days of events kept in indexEventsV2, 0 or unset keeps 1095 days (3 years), a negative value disables the purge" json:"eventsV2Retention"`
		IndexEvents        string `toml:"indexEvents" commented:"true" comment:"index to store CDS events" json:"indexEvents"`
		EventsRetention    int    `toml:"eventsRetention" commented:"true" comment:"number of days of events kept in indexEvents, 0 or unset keeps 1095 days (3 years), a negative value disables the purge" json:"eventsRetention"`
		PurgeMaxDocs       int    `toml:"purgeMaxDocs" commented:"true" comment:"maximum number of events deleted per index and per daily purge, 0 or unset means 1000000" json:"purgeMaxDocs"`
		PurgeDocsPerSecond int    `toml:"purgeDocsPerSecond" commented:"true" comment:"throttle of each delete in events per second, 0 or unset means 200. Keep purgeMaxDocs / purgeDocsPerSecond under 24h so a purge is over before the next one" json:"purgeDocsPerSecond"`
		IndexMetrics       string `toml:"indexMetrics" commented:"true" comment:"index to store CDS metrics" json:"indexMetrics"`
		IndexJobSummary    string `toml:"indexJobSummary" commented:"true" comment:"index to store CDS jobs summaries" json:"indexJobSummary"`
	} `toml:"elasticsearch" comment:"######################\n CDS ElasticSearch Settings \nSupport for elasticsearch 5.6\n######################" json:"elasticsearch"`
	EventBus struct {
		JobSummaryKafka event.KafkaConsumerConfig `toml:"jobSummaryKafka" json:"jobSummaryKafka" commented:"true" mapstructure:"jobSummaryKafka"`
	} `toml:"events" json:"events" commented:"true" mapstructure:"events"`
	API service.APIServiceConfiguration `toml:"api" comment:"######################\n CDS Indexes Settings \n######################" json:"api"`
}
