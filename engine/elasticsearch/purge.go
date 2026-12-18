package elasticsearch

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"time"

	"github.com/defensestation/osquery"
	"github.com/rockbears/log"

	"github.com/ovh/cds/sdk"
)

const (
	purgeEventsInterval = 24 * time.Hour
	// defaultEventsRetention is the number of days of events kept when the retention is not set.
	defaultEventsRetention = 1095
	// defaultPurgeMaxDocs is the number of events deleted per index and per run when it is not set.
	defaultPurgeMaxDocs = 1_000_000
	// defaultPurgeDocsPerSecond is the throttle of each delete when it is not set.
	defaultPurgeDocsPerSecond = 200
)

// purgeEventsLoop runs the purge once a day. Its first run waits a random delay, so the replicas of
// the service spread their runs over the day.
func (s *Service) purgeEventsLoop(ctx context.Context) {
	timer := time.NewTimer(time.Duration(rand.Int63n(int64(purgeEventsInterval))))
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if err := s.purgeEvents(ctx); err != nil {
				log.Error(sdk.ContextWithStacktrace(ctx, err), "purgeEvents: %v", err)
			}
			timer.Reset(purgeEventsInterval)
		}
	}
}

type eventsIndexRetention struct {
	name      string
	retention int
}

// eventsIndexesToPurge returns the events indexes to purge with their retention in days. An unset
// retention keeps the default; a negative one disables the purge of its index.
func (s *Service) eventsIndexesToPurge() []eventsIndexRetention {
	var indexes []eventsIndexRetention
	for _, index := range []eventsIndexRetention{
		{name: s.Cfg.ElasticSearch.IndexEvents, retention: s.Cfg.ElasticSearch.EventsRetention},
		{name: s.Cfg.ElasticSearch.IndexEventsV2, retention: s.Cfg.ElasticSearch.EventsV2Retention},
	} {
		if index.name == "" || index.retention < 0 {
			continue
		}
		if index.retention == 0 {
			index.retention = defaultEventsRetention
		}
		indexes = append(indexes, index)
	}
	return indexes
}

// purgeEvents deletes, in each index, at most purgeMaxDocs events older than the retention of the
// index. A backlog goes little by little, over the next runs.
func (s *Service) purgeEvents(ctx context.Context) error {
	maxDocs := s.Cfg.ElasticSearch.PurgeMaxDocs
	if maxDocs <= 0 {
		maxDocs = defaultPurgeMaxDocs
	}
	docsPerSecond := s.Cfg.ElasticSearch.PurgeDocsPerSecond
	if docsPerSecond <= 0 {
		docsPerSecond = defaultPurgeDocsPerSecond
	}
	// Each index is purged even if the previous one failed.
	var errs []error
	for _, index := range s.eventsIndexesToPurge() {
		cutoff := fmt.Sprintf("now-%dd", index.retention)
		query := osquery.Search().Query(osquery.Range("timestamp").Lt(cutoff))
		task, err := s.esClient.DeleteByQuery(ctx, index.name, query, maxDocs, docsPerSecond)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		log.Info(ctx, "purgeEvents: deleting at most %d events of index %s older than %s (task %s)", maxDocs, index.name, cutoff, task)
	}
	return errors.Join(errs...)
}
